package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	appconstant "github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSalesPricingAcrossKeysAndRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	previousDB, previousLogDB := model.DB, model.LOG_DB
	oldMaster, oldRedis, oldCache, oldPath := common.IsMasterNode, common.RedisEnabled, common.MemoryCacheEnabled, common.SQLitePath
	oldLog, oldRetry := common.LogConsumeEnabled, common.RetryTimes
	quotaSetting := operation_setting.GetQuotaSetting()
	oldTrust := quotaSetting.TrustQuotaUSD
	quotaSetting.TrustQuotaUSD = 0
	t.Cleanup(func() { quotaSetting.TrustQuotaUSD = oldTrust })
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	oldPrice, oldGroups, oldRatios := ratio_setting.ModelPrice2JSONString(), setting.UserUsableGroups2JSONString(), ratio_setting.GroupRatio2JSONString()
	oldOverrides := ratio_setting.GroupGroupRatio2JSONString()
	oldPasswordLogin, oldPasswordEncryption := common.PasswordLoginEnabled, common.PasswordLoginEncryptionEnabled
	t.Cleanup(func() {
		if pool, ok := model.DB.ConnPool.(*gorm.PreparedStmtDB); ok {
			pool.Close()
		}
		if sqlDB, err := model.DB.DB(); err == nil {
			assert.NoError(t, sqlDB.Close())
		}
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.IsMasterNode, common.RedisEnabled, common.MemoryCacheEnabled, common.SQLitePath = oldMaster, oldRedis, oldCache, oldPath
		common.LogConsumeEnabled, common.RetryTimes = oldLog, oldRetry
		common.SetDatabaseTypes(oldMainType, oldLogType)
		assert.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrice))
		assert.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldGroups))
		assert.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		assert.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(oldOverrides))
		common.PasswordLoginEnabled, common.PasswordLoginEncryptionEnabled = oldPasswordLogin, oldPasswordEncryption
		model.InvalidatePricingCache()
	})
	common.IsMasterNode, common.RedisEnabled, common.MemoryCacheEnabled = true, false, false
	common.SQLitePath = "file:gateway-sales?mode=memory&cache=shared"
	common.LogConsumeEnabled, common.RetryTimes = true, 1
	// Only point this destructive integration test at a disposable database.
	dsn := os.Getenv("TEST_SALES_DISPOSABLE_DSN")
	if dsn == "" {
		dsn = "local"
	}
	t.Setenv("SQL_DSN", dsn)
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitDB())
	require.NoError(t, model.InitLogDB())
	require.NoError(t, authz.Init(model.DB))
	t.Cleanup(model.BindSalePricingDB())
	service.InitHttpClient()
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"sale-model":100,"test-A":100,"test-B":100,"test-C":100,"test-policy":100,"test-ws":100,"test-stream":100}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":0.68,"old-route":0.68,"private":0.4}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"vip":{"default":0.84}}`))
	common.PasswordLoginEnabled, common.PasswordLoginEncryptionEnabled = true, false
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP","old-route":"Old"}`))
	unit := int(common.QuotaPerUnit)
	user := model.User{Username: "customer", AffCode: "buyer", Group: "vip", Quota: 1000 * unit, Status: common.UserStatusEnabled}
	const adminPassword = "sales-test-admin-password"
	passwordHash, err := common.Password2Hash(adminPassword)
	require.NoError(t, err)
	admin := model.User{Username: "sales-admin", Password: passwordHash, AffCode: "staff", Group: "default", Role: common.RoleAdminUser, Status: common.UserStatusEnabled}
	for _, account := range []*model.User{&user, &admin} {
		require.NoError(t, model.DB.Create(account).Error)
	}
	customerSession, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "sale-test")
	require.NoError(t, err)
	adminSession, err := service.CreateLoginSession(admin.Id, "password", "127.0.0.1", "sale-test")
	require.NoError(t, err)
	legacy := model.Token{UserId: user.Id, Group: "old-route", Key: "saleslegacytest", Name: "old", ExpiredTime: -1, UnlimitedQuota: true, ModelLimitsEnabled: true, ModelLimits: "sale-model"}
	require.NoError(t, model.DB.Create(&legacy).Error)
	var attempts atomic.Int32
	var changed atomic.Bool
	success := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if !assert.NoError(t, common.DecodeJson(r.Body, &payload)) {
			return
		}
		assert.Contains(t, []any{"sale-model", "upstream-alias", "test-A", "test-B", "test-C", "test-policy"}, payload["model"])
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"sale-test","object":"chat.completion","model":"upstream-alias","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer success.Close()
	failure := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		if changed.CompareAndSwap(false, true) {
			_, err := model.SaveSaleCommand(context.Background(), model.SaleCommand{OperationID: "new-75", UserID: user.Id, Model: "sale-model", Action: "set", Ratio: "0.75"}, admin.Id, admin.Role, nil)
			assert.NoError(t, err)
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":{"message":"retry the request","type":"server_error"}}`))
	}))
	defer failure.Close()
	for _, channel := range []model.Channel{
		{Name: "legacy", Group: "old-route", BaseURL: &success.URL, Priority: new(int64(1))},
		{Name: "retry", Group: "default", BaseURL: &failure.URL, Priority: new(int64(5))},
		{Name: "next", Group: "default", BaseURL: &success.URL, Priority: new(int64(1)), ModelMapping: new(`{"sale-model":"upstream-alias"}`)},
	} {
		channel.Key, channel.Models, channel.Type, channel.Status = "test-vendor-key", "sale-model", constant.ChannelTypeOpenAI, common.ChannelStatusEnabled
		if channel.Name == "next" {
			channel.Models += ",test-A,test-B,test-C,test-policy"
		}
		require.NoError(t, channel.Insert())
	}
	private := model.Channel{Name: "private", Group: "private", BaseURL: &success.URL, Models: "private-model", Key: "test-vendor-key", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled}
	require.NoError(t, private.Insert())
	model.InvalidatePricingCache()
	engine := gin.New()
	SetRelayRouter(engine)
	SetApiRouter(engine)
	request := func(method, path, credential, body string, proof ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
		}
		if len(proof) > 0 {
			req.Header.Set("X-Security-Proof", proof[0])
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}
	charge := func(id int, key, name string, want int) {
		t.Helper()
		var before, after model.User
		require.NoError(t, model.DB.First(&before, id).Error)
		body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"ok"}]}`, name)
		rec := request(http.MethodPost, "/v1/chat/completions", key, body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NoError(t, model.DB.First(&after, id).Error)
		assert.Equal(t, want*unit, before.Quota-after.Quota)
		var log model.Log
		require.NoError(t, model.LOG_DB.Where("type = ?", model.LogTypeConsume).Order("id DESC").First(&log).Error)
		assert.Equal(t, want*unit, log.Quota)
		assert.Equal(t, name, log.ModelName)
	}
	call := func(key string, want int) { t.Helper(); charge(user.Id, key, "sale-model", want) }
	const saleAPI = "/api/sale-discounts"
	save := func(body string, proof ...string) {
		t.Helper()
		rec := request(http.MethodPost, saleAPI, adminSession.AccessToken, body, proof...)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), `"success":true`)
	}
	verify := func(credential, change string, version int64, password string) *httptest.ResponseRecorder {
		t.Helper()
		body := fmt.Sprintf(`{"method":"password","scope":%q,"context":{"change":%q,"expected_version":%d},"password":%q}`, service.VerificationScopeAdminSalesPricing, change, version, password)
		return request(http.MethodPost, "/api/verify", credential, body)
	}
	proofFor := func(change string, version int64) string {
		t.Helper()
		rec := verify(adminSession.AccessToken, change, version, adminPassword)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var result struct{ Data service.SecurityProof }
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &result))
		require.NotEmpty(t, result.Data.ProofToken)
		return result.Data.ProofToken
	}
	listModels := func() string {
		t.Helper()
		rec := request(http.MethodGet, saleAPI+"?view=customer_models&user_id="+fmt.Sprint(user.Id), adminSession.AccessToken, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), `"model":"private-model"`)
		return rec.Body.String()
	}
	save(`{"operation_id":"group-68","group":"vip","model":"sale-model","action":"set","ratio":"0.68"}`)
	call(legacy.Key, 68) // Legacy route before activation, with preconfiguration already saved.
	const ratios = "/api/model-ratios"
	require.NoError(t, model.EnsureLegacyAccessTokenRetireAt(common.GetTimestamp()))
	oldToken := common.GetUUID()
	require.NoError(t, model.DB.Model(&admin).Update("access_token", oldToken).Error)
	require.NoError(t, authz.SetUserPermissions(admin.Id, authz.PermissionsMap{"cost_reports": {"read": true}, "purchase_ratios": {"read": true}}))
	for _, credential := range []string{adminSession.AccessToken, oldToken} {
		for _, path := range []string{"/api/cost-reports/latest", ratios + "/channel/history?channel_id=" + strconv.Itoa(private.Id) + "&model_name="} {
			expected := 200
			if credential == oldToken && strings.Contains(path, "channel/history") {
				expected = 403
			}
			require.Equal(t, expected, request("GET", path, credential, "").Code, path)
		}
		for _, dim := range []string{"csv", "token_csv"} {
			require.Equal(t, 403, request("GET", "/api/cost-reports/private/rows?dimension="+dim, credential, "").Code)
		}
	}
	require.NoError(t, authz.ClearUserPermissionsInTx(model.DB, admin.Id))
	for _, credential := range []string{adminSession.AccessToken, oldToken} {
		for _, path := range []string{"/api/cost-reports/latest", ratios + "/channel/history?channel_id=" + strconv.Itoa(private.Id) + "&model_name=", "/api/cost-reports/private/rows?dimension=channel"} {
			require.Equal(t, 403, request("GET", path, credential, "").Code, path)
		}
	}
	require.NoError(t, authz.ReloadPolicy())
	personal := func() string {
		rec := request(http.MethodGet, ratios+"/self?keyword=sale-model", customerSession.AccessToken, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "group_ratio")
		assert.NotContains(t, rec.Body.String(), "user_ratio")
		assert.NotContains(t, rec.Body.String(), "uniform_ratio")
		assert.NotContains(t, rec.Body.String(), "private-model")
		return rec.Body.String()
	}
	assert.NotContains(t, personal(), `"ratio":`)
	func() {
		common.OptionMapRWMutex.Lock()
		old, ok := common.OptionMap["HeaderNavModules"]
		if common.OptionMap == nil {
			common.OptionMap = map[string]string{}
		}
		common.OptionMap["HeaderNavModules"] = `{"pricing":{"enabled":false}}`
		common.OptionMapRWMutex.Unlock()
		defer func() {
			common.OptionMapRWMutex.Lock()
			defer common.OptionMapRWMutex.Unlock()
			if ok {
				common.OptionMap["HeaderNavModules"] = old
			} else {
				delete(common.OptionMap, "HeaderNavModules")
			}
		}()
		assert.Contains(t, personal(), "sale-model")
		assert.Equal(t, 200, request("GET", ratios+"/self/history?model_name=sale-model", customerSession.AccessToken, "").Code)
	}()
	for _, path := range []string{"?view=group&group=vip", "/self?user_id=1", "/self/history?model_name=private-model", "/channel/history?channel_id=1&model_name=", "/options?kind=channels"} {
		assert.Equal(t, http.StatusForbidden, request(http.MethodGet, ratios+path, customerSession.AccessToken, "").Code, path)
	}
	for _, path := range []string{ratios + "?view=channels&model_name=sale-model", ratios + "/channel/history?channel_id=1&model_name=", "/api/cost-reports/latest", "/api/cost-reports/private/rows?dimension=csv"} {
		assert.Equal(t, 403, request("GET", path, adminSession.AccessToken, "").Code, path)
	}
	require.NoError(t, authz.SetUserPermissions(admin.Id, authz.PermissionsMap{"purchase_ratios": {"read": true}}))
	for _, path := range []string{"?view=users&model_name=sale-model", "?view=group&group=vip", "?view=user&user_id=" + strconv.Itoa(user.Id), "/options?kind=users", "?view=channels&model_name=sale-model", "?view=channel&channel_id=" + strconv.Itoa(private.Id), "/channel/history?channel_id=" + strconv.Itoa(private.Id) + "&model_name="} {
		rec := request(http.MethodGet, ratios+path, adminSession.AccessToken, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), admin.Username)
		assert.NotContains(t, rec.Body.String(), "test-vendor-key")
		if strings.Contains(path, "view=user") || strings.Contains(path, "view=group") {
			assert.Contains(t, rec.Body.String(), `"ratio":0.68`)
			if strings.Contains(path, "view=user&") {
				assert.Contains(t, rec.Body.String(), `"legacy_routes"`)
				assert.Contains(t, rec.Body.String(), `"ratio":0.84`)
			}
		}
	}
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, ratios+"?view=user&user_id="+strconv.Itoa(admin.Id), adminSession.AccessToken, "").Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodPost, saleAPI, adminSession.AccessToken, fmt.Sprintf(`{"user_id":%d,"operation_id":"peer","model":"sale-model","ratio":"0.5","action":"set"}`, admin.Id)).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodPost, ratios+"/channel", customerSession.AccessToken, "{}").Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, ratios+"/self/history?model_name=sale-model&user_id="+strconv.Itoa(admin.Id), customerSession.AccessToken, "").Code)
	read, write := authz.ModelRatiosRead, authz.ModelRatiosWrite
	for _, canRead := range []bool{false, true} {
		require.NoError(t, authz.SetUserPermissions(admin.Id, authz.PermissionsMap{read.Resource: {read.Action: canRead, write.Action: !canRead}, "purchase_ratios": {"read": canRead, "write": !canRead}}))
		for _, path := range []string{saleAPI, ratios + "/channel"} {
			assert.Equal(t, http.StatusForbidden, request(http.MethodPost, path, adminSession.AccessToken, "{}").Code)
		}
		for _, path := range []string{saleAPI, saleAPI + "/history?user_id=" + strconv.Itoa(user.Id), ratios + "/channel/history?channel_id=" + strconv.Itoa(private.Id) + "&model_name=", ratios + "/options?kind=channels"} {
			rec := request(http.MethodGet, path, adminSession.AccessToken, "")
			if canRead {
				assert.Equal(t, http.StatusOK, rec.Code)
			} else {
				assert.Equal(t, http.StatusForbidden, rec.Code)
			}
		}
	}
	require.NoError(t, authz.ClearUserPermissions(admin.Id))
	require.NoError(t, authz.SetUserPermissions(admin.Id, authz.PermissionsMap{"purchase_ratios": {"read": true, "write": true}}))
	// A missing model must never turn a malformed request into a channel-wide change.
	purchase := func(fields string, status int) string {
		rec := request(http.MethodPost, ratios+"/channel", adminSession.AccessToken, fmt.Sprintf(`{"channel_id":%d,"operation_id":"purchase-1","action":"set","ratio":"0","expected_version":0%s}`, private.Id, fields))
		require.Equal(t, status, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	purchase("", http.StatusBadRequest)
	assert.Contains(t, purchase(`,"model_name":"","preview":true`, http.StatusOK), `"version":0`)
	assert.Contains(t, purchase(`,"model_name":"","preview":false`, http.StatusOK), `"ratio":0`)
	purchase(`,"model_name":"private-model"`, http.StatusConflict)
	rec := request(http.MethodGet, ratios+"?view=channel&channel_id="+strconv.Itoa(private.Id), adminSession.AccessToken, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"uniform_ratio":0`)
	archived := model.Channel{Name: "archive", Models: "retired-only", Group: "private", Key: "synthetic"}
	require.NoError(t, model.DB.Create(&archived).Error)
	ability := model.Ability{ChannelId: archived.Id, Model: archived.Models, Group: archived.Group, Enabled: true}
	require.NoError(t, model.DB.Create(&ability).Error)
	cmd := model.ChannelCostCommand{ChannelID: archived.Id, ModelName: new("retired-only"), OperationID: "archived", ExpectedVersion: new(int64(0)), Action: "set", EffectiveAt: 1, Ratio: "0.5"}
	_, err = cmd.Save(t.Context(), admin.Id, common.RoleAdminUser)
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(&archived).Update("models", "").Error)
	require.NoError(t, model.DB.Delete(&ability).Error)
	path := ratios + "?view=channel&keyword=retired-only&channel_id=" + strconv.Itoa(archived.Id) + "&scope="
	require.NoError(t, authz.SetUserPermissions(admin.Id, authz.PermissionsMap{"purchase_ratios": {"read": true}}))
	assert.Contains(t, request("GET", path+"current", adminSession.AccessToken, "").Body.String(), `"total":0`)
	assert.Contains(t, request("GET", ratios+"/options?kind=models&keyword=retired-only", adminSession.AccessToken, "").Body.String(), "retired-only")
	assert.Contains(t, request("GET", ratios+"/channel/history?channel_id="+strconv.Itoa(archived.Id)+"&model_name=retired-only", adminSession.AccessToken, "").Body.String(), `"ratio":0.5`)
	assert.Contains(t, request("GET", path+"all", adminSession.AccessToken, "").Body.String(), `"model_ratio":0.5`)
	require.NoError(t, authz.ClearUserPermissions(admin.Id))
	assert.Equal(t, 403, request("GET", path+"all", adminSession.AccessToken, "").Code)
	assert.NotContains(t, request("GET", ratios+"/options?kind=models&keyword=retired-only", adminSession.AccessToken, "").Body.String(), "retired-only")
	assert.JSONEq(t, `{"success":true,"message":"","data":{"enabled":false,"models":[
		{"model":"sale-model","available":true,"has_base_price":true,"legacy_routes":[{"group":"default","ratio":0.84},{"group":"old-route","ratio":0.68}]},
		{"model":"test-A","available":true,"has_base_price":true,"legacy_routes":[{"group":"default","ratio":0.84}]},
		{"model":"test-B","available":true,"has_base_price":true,"legacy_routes":[{"group":"default","ratio":0.84}]},
		{"model":"test-C","available":true,"has_base_price":true,"legacy_routes":[{"group":"default","ratio":0.84}]},
		{"model":"test-policy","available":true,"has_base_price":true,"legacy_routes":[{"group":"default","ratio":0.84}]}]}}`, listModels())
	initial, _, err := model.PreviewSaleQuotes(context.Background(), 0, admin.Role, "vip", nil)
	require.NoError(t, err)
	version := initial.Activation.ID
	enableBody := fmt.Sprintf(`{"operation_id":"enable-sales","action":"enable","expected_version":%d}`, version)
	reject := func(body, proof, code string) {
		t.Helper()
		rec := request(http.MethodPost, saleAPI, adminSession.AccessToken, body, proof)
		assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), code)
	}
	reject(enableBody, "", "SECURITY_PROOF_REQUIRED")
	badPassword := verify(adminSession.AccessToken, "enable", version, "wrong-password")
	assert.Contains(t, badPassword.Body.String(), `"code":"SECURITY_VERIFICATION_FAILED"`)
	assert.NotContains(t, badPassword.Body.String(), `"proof_token"`)
	assert.Equal(t, http.StatusForbidden, verify(customerSession.AccessToken, "enable", version, "wrong-password").Code)
	expired := proofFor("enable", version)
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("purpose = ?", model.AuthFlowPurposeSecurityProof).Update("expires_at", time.Now().Add(-time.Minute)).Error)
	reject(enableBody, expired, "SECURITY_PROOF_EXPIRED")
	proof := proofFor("enable", version)
	reject(fmt.Sprintf(`{"operation_id":"disable-sales","action":"disable","expected_version":%d}`, version), proof, "SECURITY_PROOF_CONTEXT_MISMATCH")
	reject(fmt.Sprintf(`{"operation_id":"enable-sales","action":"enable","expected_version":%d}`, version+1), proof, "SECURITY_PROOF_CONTEXT_MISMATCH")
	save(enableBody, proof)
	activeSales := request("GET", ratios+"?view=user&user_id="+strconv.Itoa(user.Id), adminSession.AccessToken, "")
	require.Equal(t, 200, activeSales.Code)
	assert.Contains(t, activeSales.Body.String(), `"ratio":0.68`)
	assert.NotContains(t, activeSales.Body.String(), `"legacy_routes"`)
	reject(enableBody, proof, "SECURITY_PROOF_CONSUMED")
	assert.Contains(t, listModels(), `"model":"sale-model","available":true,"has_base_price":true,"ratio_scaled":680000000000`)
	assert.Contains(t, listModels(), `"model":"test-A","available":true,"has_base_price":true,"ratio_scaled":1000000000000`)
	call(legacy.Key, 68)
	price := request(http.MethodGet, "/api/pricing?view=personal", customerSession.AccessToken, "")
	require.Equal(t, http.StatusOK, price.Code, price.Body.String())
	assert.Contains(t, price.Body.String(), `"sale-model":0.68`)
	assert.Contains(t, personal(), `"ratio":0.68`)
	assert.NotContains(t, request(http.MethodGet, "/api/pricing?view=personal", "", "").Body.String(), `"personal_quote"`)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/api/sale-discounts/history?user_id=1", customerSession.AccessToken, "").Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/api/sale-discounts?user_id="+fmt.Sprint(admin.Id), adminSession.AccessToken, "").Code)
	assert.NotContains(t, request(http.MethodPost, "/api/token/", customerSession.AccessToken, `{"name":"bad","group":"auto"}`).Body.String(), `"success":true`)
	require.Contains(t, request(http.MethodPost, "/api/token/", customerSession.AccessToken, `{"name":"new","unlimited_quota":true,"expired_time":-1,"model_limits_enabled":true,"model_limits":"sale-model"}`).Body.String(), `"success":true`)
	var fresh model.Token
	require.NoError(t, model.DB.Where("name = ?", "new").Take(&fresh).Error)
	assert.Equal(t, "default", fresh.Group)
	assert.False(t, fresh.CrossGroupRetry)
	policyKey := model.Token{UserId: user.Id, Group: "default", Key: "policykeytest", ExpiredTime: -1, UnlimitedQuota: true}
	require.NoError(t, model.DB.Create(&policyKey).Error)
	save(`{"operation_id":"policy-group","group":"vip","model":"test-policy","action":"set","ratio":"0.70"}`)
	save(fmt.Sprintf(`{"operation_id":"policy-user","user_id":%d,"model":"test-policy","action":"set","ratio":"0.82"}`, user.Id))
	assert.Contains(t, listModels(), `"has_customer_price":true`)
	impact, err := model.PreviewSalePolicy(context.Background(), admin.Role, model.SaleCustomerFirst)
	require.NoError(t, err)
	require.NotNil(t, impact)
	assert.Equal(t, 1, impact.Customers)
	assert.Equal(t, 1, impact.Higher)
	assert.Zero(t, impact.Lower)
	charge(user.Id, policyKey.Key, "test-policy", 70)
	preview, _, err := model.PreviewSaleQuotes(context.Background(), user.Id, admin.Role, "", nil)
	require.NoError(t, err)
	policyBody := fmt.Sprintf(`{"operation_id":"customer-first","policy":"customer_first","expected_version":%d}`, preview.Policy.ID)
	reject(policyBody, "", "SECURITY_PROOF_REQUIRED")
	save(policyBody, proofFor("customer_first", preview.Policy.ID))
	charge(user.Id, policyKey.Key, "test-policy", 82)
	call(fresh.Key, 68) // First attempt changes the sales rule; retry still charges 68.
	assert.Positive(t, attempts.Load())
	call(legacy.Key, 75)
	assert.Contains(t, request(http.MethodGet, "/api/pricing?view=personal", customerSession.AccessToken, "").Body.String(), `"sale-model":0.75`)
	require.Contains(t, request(http.MethodPut, "/api/token/", customerSession.AccessToken, fmt.Sprintf(`{"id":%d,"name":"renamed"}`, legacy.Id)).Body.String(), `"success":true`)
	require.NoError(t, model.DB.First(&legacy, legacy.Id).Error)
	assert.Equal(t, "old-route", legacy.Group)
	assert.True(t, legacy.ModelLimitsEnabled)
	assert.Equal(t, "sale-model", legacy.ModelLimits)
	restricted := `{"model":"test-C","messages":[{"role":"user","content":"ok"}]}`
	assert.Equal(t, http.StatusForbidden, request(http.MethodPost, "/v1/chat/completions", fresh.Key, restricted).Code)

	ordinary := model.User{Username: "ordinary", AffCode: "std", Group: "default", Quota: 1000 * unit, Status: common.UserStatusEnabled}
	vip := model.User{Username: "vip", AffCode: "vip", Group: "vip", Quota: 1000 * unit, Status: common.UserStatusEnabled}
	for _, buyer := range []*model.User{&ordinary, &vip} {
		require.NoError(t, model.DB.Create(buyer).Error)
	}
	save(`{"operation_id":"default-a","group":"default","model":"test-A","action":"set","ratio":"0.73"}`)
	assert.Contains(t, request(http.MethodGet, saleAPI+"?group=default&model=test-A", adminSession.AccessToken, "").Body.String(), `"group_ratio_scaled":730000000000`)
	save(`{"operation_id":"plan-a","group":"vip","model":"test-A","action":"set","ratio":"0.8"}`)
	save(`{"operation_id":"plan-b","group":"vip","model":"test-B","action":"set","ratio":"0.6"}`)
	save(fmt.Sprintf(`{"operation_id":"plan-special","user_id":%d,"model":"test-B","action":"set","ratio":"0.55"}`, user.Id))
	for _, tc := range []struct {
		buyer model.User
		a, b  int
	}{{ordinary, 73, 100}, {vip, 80, 60}, {user, 80, 55}} {
		key := model.Token{UserId: tc.buyer.Id, Group: "default", Name: tc.buyer.Username, Key: "plantest" + tc.buyer.Username, ExpiredTime: -1, UnlimitedQuota: true}
		require.NoError(t, model.DB.Create(&key).Error)
		charge(tc.buyer.Id, key.Key, "test-A", tc.a)
		charge(tc.buyer.Id, key.Key, "test-B", tc.b)
	}
	charge(vip.Id, "plantestvip", "test-C", 100)
	save(`{"operation_id":"plan-c","group":"vip","model":"test-C","action":"set","ratio":"0.9"}`)
	charge(vip.Id, "plantestvip", "test-C", 90)
	res := request(http.MethodGet, "/api/pricing?view=personal", customerSession.AccessToken, "")
	assert.Contains(t, res.Body.String(), `"test-A":0.8,"test-B":0.55,"test-C":0.9`)
	t.Run("registration gift uses default even when auto is configured", func(t *testing.T) {
		oldGift, oldAuto := appconstant.GenerateDefaultToken, setting.DefaultUseAutoGroup
		oldRegister, oldPassword, oldEmail := common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled
		appconstant.GenerateDefaultToken, setting.DefaultUseAutoGroup = true, true
		common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled = true, true, false
		t.Cleanup(func() {
			appconstant.GenerateDefaultToken, setting.DefaultUseAutoGroup = oldGift, oldAuto
			common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled = oldRegister, oldPassword, oldEmail
		})
		rec := request(http.MethodPost, "/api/user/register", "", `{"username":"gift-fixture","password":"Fixture-only-20x!"}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"success":true`)
		var registered model.User
		require.NoError(t, model.DB.Where("username = ?", "gift-fixture").Take(&registered).Error)
		var gift model.Token
		require.NoError(t, model.DB.Where("user_id = ?", registered.Id).Take(&gift).Error)
		assert.Equal(t, "default", gift.Group)
		assert.False(t, gift.CrossGroupRetry)
	})

	t.Run("Responses WebSocket freezes each create independently", func(t *testing.T) {
		vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			upgrader := websocket.Upgrader{}
			conn, err := upgrader.Upgrade(w, r, nil)
			if !assert.NoError(t, err) {
				return
			}
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			for i := range 2 {
				_, body, err := conn.ReadMessage()
				if !assert.NoError(t, err) || !assert.Contains(t, string(body), `"model":"test-ws"`) {
					return
				}
				if i == 0 {
					if !assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.output_text.delta","delta":"first"}`))) {
						return
					}
					_, err := model.SaveSaleCommand(r.Context(), model.SaleCommand{OperationID: "ws-customer-60", UserID: user.Id, Model: "test-ws", Action: "set", Ratio: "0.60"}, admin.Id, admin.Role, nil)
					if !assert.NoError(t, err) {
						return
					}
				}
				terminal := fmt.Sprintf(`{"type":"response.completed","response":{"id":"resp_%d","status":"completed","usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}`, i)
				if !assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(terminal))) {
					return
				}
			}
		}))
		defer vendor.Close()
		channel := model.Channel{Name: "responses-ws", Models: "test-ws", Group: "default", Key: "test-vendor-key", BaseURL: &vendor.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled}
		channel.SetSetting(dto.ChannelSettings{ResponsesWebSocketEnabled: true})
		require.NoError(t, channel.Insert())
		save(`{"operation_id":"ws-group-80","group":"vip","model":"test-ws","action":"set","ratio":"0.80"}`)
		gateway := httptest.NewServer(engine)
		defer gateway.Close()
		dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
		ws, _, err := dialer.Dial("ws"+strings.TrimPrefix(gateway.URL, "http")+"/v1/responses", http.Header{"Authorization": {"Bearer " + policyKey.Key}})
		require.NoError(t, err)
		defer ws.Close()
		for i, want := range []int{80, 60} {
			var before, after model.User
			require.NoError(t, model.DB.First(&before, user.Id).Error)
			require.NoError(t, ws.SetReadDeadline(time.Now().Add(5*time.Second)))
			require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","model":"test-ws","input":"hello"}`)))
			if i == 0 {
				_, delta, err := ws.ReadMessage()
				require.NoError(t, err)
				require.Contains(t, string(delta), `"type":"response.output_text.delta"`)
			}
			_, terminal, err := ws.ReadMessage()
			require.NoError(t, err)
			require.Contains(t, string(terminal), `"type":"response.completed"`)
			require.NoError(t, model.DB.First(&after, user.Id).Error)
			assert.Equal(t, want*unit, before.Quota-after.Quota)
			var log model.Log
			require.NoError(t, model.LOG_DB.Where("type = ? AND model_name = ?", model.LogTypeConsume, "test-ws").Last(&log).Error)
			assert.Equal(t, want*unit, log.Quota)
		}
	})

	t.Run("SSE settles the accepted sales price against the subscription", func(t *testing.T) {
		oldTimeout := appconstant.StreamingTimeout
		appconstant.StreamingTimeout = 5
		t.Cleanup(func() { appconstant.StreamingTimeout = oldTimeout })
		var changed atomic.Bool
		vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"id\":\"sse-test\",\"object\":\"chat.completion.chunk\",\"model\":\"test-stream\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\n")
			w.(http.Flusher).Flush()
			if changed.CompareAndSwap(false, true) {
				_, err := model.SaveSaleCommand(r.Context(), model.SaleCommand{OperationID: "sse-customer-65", UserID: user.Id, Model: "test-stream", Action: "set", Ratio: "0.65"}, admin.Id, admin.Role, nil)
				assert.NoError(t, err)
			}
			_, _ = fmt.Fprint(w, "data: {\"id\":\"sse-test\",\"object\":\"chat.completion.chunk\",\"model\":\"test-stream\",\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\ndata: [DONE]\n\n")
		}))
		defer vendor.Close()
		channel := model.Channel{Name: "chat-sse", Models: "test-stream", Group: "default", Key: "test-vendor-key", BaseURL: &vendor.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled}
		require.NoError(t, channel.Insert())
		save(`{"operation_id":"sse-group-70","group":"vip","model":"test-stream","action":"set","ratio":"0.70"}`)
		plan := model.SubscriptionPlan{Title: "Streaming fixture", DurationUnit: model.SubscriptionDurationMonth, DurationValue: 1, TotalAmount: int64(500 * unit), Enabled: true}
		require.NoError(t, model.DB.Create(&plan).Error)
		sub, err := model.CreateUserSubscriptionFromPlanTx(model.DB, user.Id, &plan, "test")
		require.NoError(t, err)
		require.NoError(t, model.DB.Model(&user).Update("setting", `{"billing_preference":"subscription_only"}`).Error)
		var before, after model.User
		require.NoError(t, model.DB.First(&before, user.Id).Error)
		var used int64
		for _, want := range []int{70, 65} {
			rec := request(http.MethodPost, "/v1/chat/completions", policyKey.Key, `{"model":"test-stream","messages":[{"role":"user","content":"hello"}],"stream":true,"stream_options":{"include_usage":true}}`)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "data: [DONE]")
			require.NoError(t, model.DB.First(sub, sub.Id).Error)
			used += int64(want * unit)
			assert.Equal(t, used, sub.AmountUsed)
			var log model.Log
			require.NoError(t, model.LOG_DB.Where("type = ? AND model_name = ?", model.LogTypeConsume, "test-stream").Last(&log).Error)
			assert.Equal(t, want*unit, log.Quota)
		}
		require.NoError(t, model.DB.First(&after, user.Id).Error)
		assert.Equal(t, before.Quota, after.Quota)
	})

	disableBody := fmt.Sprintf(`{"operation_id":"disable-sales","action":"disable","expected_version":%d}`, preview.Activation.ID)
	reject(disableBody, "", "SECURITY_PROOF_REQUIRED")

	const pat = model.AccessTokenPrefix + "sales-test-pat"
	accessToken := model.UserAccessToken{TokenHash: model.AccessTokenFingerprint(pat)}
	require.NoError(t, accessToken.SetScopes([]string{"user:write"}))
	require.NoError(t, model.CreateUserAccessToken(admin.Id, &accessToken, 5))
	patResponse := verify(pat, "disable", preview.Activation.ID, adminPassword)
	assert.Equal(t, http.StatusForbidden, patResponse.Code, patResponse.Body.String())
	assert.NotContains(t, patResponse.Body.String(), `"proof_token"`)

	factor := model.TwoFA{UserId: admin.Id, Secret: "JBSWY3DPEHPK3PXP", IsEnabled: true}
	require.NoError(t, model.DB.Create(&factor).Error)
	passwordResponse := verify(adminSession.AccessToken, "disable", preview.Activation.ID, adminPassword)
	assert.Contains(t, passwordResponse.Body.String(), `"code":"SECURITY_PROOF_METHOD_MISMATCH"`)
	assert.NotContains(t, passwordResponse.Body.String(), `"proof_token"`)
	code, err := totp.GenerateCode(factor.Secret, time.Now())
	require.NoError(t, err)
	verified := request(http.MethodPost, "/api/verify", adminSession.AccessToken, fmt.Sprintf(`{"method":"2fa","scope":%q,"context":{"change":"disable","expected_version":%d},"code":%q}`, service.VerificationScopeAdminSalesPricing, preview.Activation.ID, code))
	assert.Contains(t, verified.Body.String(), `"proof_token"`)
	repeated := request(http.MethodPost, "/api/verify", adminSession.AccessToken, fmt.Sprintf(`{"method":"2fa","scope":%q,"context":{"change":"disable","expected_version":%d},"code":%q}`, service.VerificationScopeAdminSalesPricing, preview.Activation.ID, code))
	assert.NotContains(t, repeated.Body.String(), `"proof_token"`)

	var audit model.AuditLog
	require.NoError(t, model.LOG_DB.Where("action = ?", "sale_pricing.update").First(&audit).Error)
	assert.Equal(t, admin.Id, audit.UserId)
	auditJSON, err := common.Marshal(audit)
	require.NoError(t, err)
	assert.NotContains(t, string(auditJSON), adminPassword)
	assert.NotContains(t, string(auditJSON), proof)

	var before, after model.User
	require.NoError(t, model.DB.First(&before, user.Id).Error)
	require.NoError(t, model.DB.Migrator().DropTable(&model.ForkSalePrice{}))
	assert.Equal(t, http.StatusServiceUnavailable, request(http.MethodPost, "/v1/chat/completions", policyKey.Key, `{"model":"test-C","messages":[{"role":"user","content":"ok"}]}`).Code)
	assert.Equal(t, http.StatusServiceUnavailable, request(http.MethodGet, "/api/pricing?view=personal", customerSession.AccessToken, "").Code)
	require.NoError(t, model.DB.First(&after, user.Id).Error)
	assert.Equal(t, before.Quota, after.Quota)
}
