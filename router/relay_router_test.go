package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	appconstant "github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestListModelsSupportsOpenAIAndGeminiAuthentication(t *testing.T) {
	setupRelayRouterTestDB(t)

	user := model.User{
		Username: "models-user",
		Status:   common.UserStatusEnabled,
		Group:    "default",
		Quota:    100,
	}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId:         user.Id,
		Key:            "modelstestkey",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}).Error)

	engine := gin.New()
	SetRelayRouter(engine)

	tests := []struct {
		name           string
		path           string
		headerName     string
		expectedObject string
		expectedField  string
	}{
		{
			name:           "OpenAI bearer token",
			path:           "/v1/models",
			headerName:     "Authorization",
			expectedObject: "list",
			expectedField:  "data",
		},
		{
			name:          "Gemini API key header",
			path:          "/v1/models",
			headerName:    "x-goog-api-key",
			expectedField: "models",
		},
		{
			name:          "Gemini API key query",
			path:          "/v1/models?key=modelstestkey",
			expectedField: "models",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, test.path, nil)
			if test.headerName != "" {
				value := "modelstestkey"
				if test.headerName == "Authorization" {
					value = "Bearer " + value
				}
				request.Header.Set(test.headerName, value)
			}

			engine.ServeHTTP(recorder, request)

			require.Equal(t, http.StatusOK, recorder.Code)
			var payload map[string]any
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
			assert.Contains(t, payload, test.expectedField)
			assert.NotContains(t, payload, "error")
			if test.expectedObject != "" {
				assert.Equal(t, test.expectedObject, payload["object"])
			}
		})
	}
}

func TestGeminiRelayHandsLongRunningPredictionToPluginRoute(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	user := model.User{Username: "veo-user", Status: common.UserStatusEnabled, Group: "default", Quota: 100}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "veotestkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)

	engine := gin.New()
	SetRelayRouter(engine)
	source, err := plugins.Source("google")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	_, err = registry.RegisterFactory(source, jsplugin.Options{Key: "google"})
	require.NoError(t, err)
	// The plugin route authenticates as in production, then names itself.
	handlers := func(generation *jsplugin.RoutingGeneration, group jsplugin.RouteGroup) []gin.HandlerFunc {
		production := productionPluginRouteHandlers(generation, group)
		return []gin.HandlerFunc{production[0], production[1], production[2], func(c *gin.Context) {
			c.String(http.StatusOK, "plugin %s for user %d", group.Bindings[0].Plugin.Meta.Key, c.GetInt("id"))
		}}
	}
	require.NoError(t, registry.SetGenerationPreparer(newPluginGenerationBuilder(engine.Routes(), nil, handlers).prepare))
	require.Empty(t, registry.RoutingErrors())
	previousRegistry := defaultPluginDispatcher.registry
	defaultPluginDispatcher.registry = registry
	t.Cleanup(func() { defaultPluginDispatcher.registry = previousRegistry })
	engine.NoRoute(defaultPluginDispatcher.dispatch)

	for _, testCase := range []struct {
		method   string
		path     string
		toPlugin bool
	}{
		{method: http.MethodPost, path: "/v1beta/models/veo-3.1-generate-preview:predictLongRunning", toPlugin: true},
		{method: http.MethodGet, path: "/v1beta/models/veo-3.1-generate-preview/operations/task_sample", toPlugin: true},
		{method: http.MethodPost, path: "/v1beta/models/gemini-2.5-flash:generateContent"},
	} {
		t.Run(testCase.path, func(t *testing.T) {
			request := httptest.NewRequest(testCase.method, testCase.path, strings.NewReader(`{}`))
			request.Header.Set("x-goog-api-key", "veotestkey")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			if testCase.toPlugin {
				assert.Equal(t, fmt.Sprintf("plugin google for user %d", user.Id), recorder.Body.String())
				return
			}
			// The relay looks for a Gemini channel serving the model; there is none.
			assert.Equal(t, http.StatusNotFound, recorder.Code)
			assert.Contains(t, recorder.Body.String(), `"code":"model_not_found"`)
		})
	}
}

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
		model.InvalidatePricingCache()
	})
	common.IsMasterNode, common.RedisEnabled, common.MemoryCacheEnabled = true, false, false
	common.SQLitePath = "file:gateway-sales?mode=memory&cache=shared"
	common.LogConsumeEnabled, common.RetryTimes = true, 1
	t.Setenv("SQL_DSN", "local")
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitDB())
	require.NoError(t, model.InitLogDB())
	t.Cleanup(model.BindSalePricingDB())
	service.InitHttpClient()
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"sale-model":100,"test-A":100,"test-B":100,"test-C":100,"test-policy":100}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":0.68,"old-route":0.68}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP","old-route":"Old"}`))
	unit := int(common.QuotaPerUnit)
	user := model.User{Username: "customer", AffCode: "buyer", Group: "vip", Quota: 1000 * unit, Status: common.UserStatusEnabled}
	admin := model.User{Username: "sales-admin", AffCode: "staff", Group: "default", Role: common.RoleAdminUser, Status: common.UserStatusEnabled}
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
	model.InvalidatePricingCache()
	engine := gin.New()
	SetRelayRouter(engine)
	SetApiRouter(engine)
	request := func(method, path, credential, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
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
	save := func(body string) {
		t.Helper()
		rec := request(http.MethodPost, "/api/sale-discounts", adminSession.AccessToken, body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), `"success":true`)
	}
	save(`{"operation_id":"group-68","group":"vip","model":"sale-model","action":"set","ratio":"0.68"}`)
	call(legacy.Key, 68) // Legacy route before activation, with preconfiguration already saved.
	save(`{"operation_id":"enable-sales","action":"enable"}`)
	call(legacy.Key, 68)
	price := request(http.MethodGet, "/api/pricing?view=personal", customerSession.AccessToken, "")
	require.Equal(t, http.StatusOK, price.Code, price.Body.String())
	assert.Contains(t, price.Body.String(), `"sale-model":0.68`)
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
	charge(user.Id, policyKey.Key, "test-policy", 70)
	preview, _, err := model.PreviewSaleQuotes(context.Background(), user.Id, admin.Role, "", nil)
	require.NoError(t, err)
	save(fmt.Sprintf(`{"operation_id":"customer-first","policy":"customer_first","expected_version":%d}`, preview.Policy.ID))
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
	save(`{"operation_id":"plan-a","group":"vip","model":"test-A","action":"set","ratio":"0.8"}`)
	save(`{"operation_id":"plan-b","group":"vip","model":"test-B","action":"set","ratio":"0.6"}`)
	save(fmt.Sprintf(`{"operation_id":"plan-special","user_id":%d,"model":"test-B","action":"set","ratio":"0.55"}`, user.Id))
	for _, tc := range []struct {
		buyer model.User
		a, b  int
	}{{ordinary, 100, 100}, {vip, 80, 60}, {user, 80, 55}} {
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

	var before, after model.User
	require.NoError(t, model.DB.First(&before, user.Id).Error)
	require.NoError(t, model.DB.Migrator().DropTable(&model.ForkSalePrice{}))
	assert.Equal(t, http.StatusServiceUnavailable, request(http.MethodPost, "/v1/chat/completions", policyKey.Key, `{"model":"test-C","messages":[{"role":"user","content":"ok"}]}`).Code)
	assert.Equal(t, http.StatusServiceUnavailable, request(http.MethodGet, "/api/pricing?view=personal", customerSession.AccessToken, "").Code)
	require.NoError(t, model.DB.First(&after, user.Id).Error)
	assert.Equal(t, before.Quota, after.Quota)
}

func setupRelayRouterTestDB(t *testing.T) {
	t.Helper()

	gin.SetMode(gin.TestMode)
	originalIsMasterNode := common.IsMasterNode
	originalRedisEnabled := common.RedisEnabled
	originalSQLitePath := common.SQLitePath
	originalMainDatabaseType := common.MainDatabaseType()
	originalLogDatabaseType := common.LogDatabaseType()
	originalSQLDSN, hadSQLDSN := os.LookupEnv("SQL_DSN")

	common.IsMasterNode = false
	common.RedisEnabled = false
	common.SQLitePath = fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, os.Setenv("SQL_DSN", "local"))
	require.NoError(t, model.InitDB())
	model.LOG_DB = model.DB
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Token{}, &model.Ability{}))

	t.Cleanup(func() {
		if sqlDB, err := model.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		common.IsMasterNode = originalIsMasterNode
		common.RedisEnabled = originalRedisEnabled
		common.SQLitePath = originalSQLitePath
		common.SetDatabaseTypes(originalMainDatabaseType, originalLogDatabaseType)
		if hadSQLDSN {
			require.NoError(t, os.Setenv("SQL_DSN", originalSQLDSN))
		} else {
			require.NoError(t, os.Unsetenv("SQL_DSN"))
		}
	})
}
