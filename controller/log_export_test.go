package controller

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// callLogHandler runs a log handler as the given user and returns the JSON
// lines of the response.
func callLogHandler(t *testing.T, handler gin.HandlerFunc, userId int, role int, query string) []map[string]any {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/log?"+query, nil)
	ctx.Set("id", userId)
	ctx.Set("role", role)
	handler(ctx)
	var lines []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(recorder.Body.String()), "\n") {
		var value map[string]any
		require.NoError(t, common.UnmarshalJsonStr(line, &value))
		lines = append(lines, value)
	}
	return lines
}

func exportedRequestIds(lines []map[string]any) []any {
	ids := make([]any, 0, len(lines))
	for _, line := range lines[:len(lines)-1] {
		ids = append(ids, line["request_id"])
	}
	return ids
}

// seedExportLogs stores logs of two users: three in the last hour and one
// from 400 days ago.
func seedExportLogs(t *testing.T, mainDB *gorm.DB, logDB *gorm.DB, now int64) {
	t.Helper()
	require.NoError(t, mainDB.Create(&model.Channel{Id: 9, Name: "primary"}).Error)
	logs := []model.Log{
		{UserId: 1, Username: "alice", CreatedAt: now - 3600, Type: model.LogTypeConsume, ModelName: "gpt-a", ChannelId: 9, Quota: 10, RequestId: "a-1", UpstreamRequestId: "shared-vendor-id", Other: `{"admin_info":{"use_channel":["9"]}}`},
		{UserId: 2, Username: "bob", CreatedAt: now - 1800, Type: model.LogTypeConsume, ModelName: "gpt-b", ChannelId: 9, Quota: 20, RequestId: "b-1", UpstreamRequestId: "shared-vendor-id"},
		{UserId: 1, Username: "alice", CreatedAt: now - 60, Type: model.LogTypeError, ModelName: "gpt-a", RequestId: "a-2"},
		{UserId: 1, Username: "alice", CreatedAt: now - 400*24*3600, Type: model.LogTypeConsume, ModelName: "gpt-a", RequestId: "a-old"},
	}
	for i := range logs {
		require.NoError(t, logDB.Create(&logs[i]).Error)
	}
}

func useLogExportDatabases(t *testing.T, mainDB *gorm.DB, logDB *gorm.DB, mainType common.DatabaseType, logType common.DatabaseType) {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousMemory := common.RedisEnabled, common.MemoryCacheEnabled
	model.DB, model.LOG_DB = mainDB, logDB
	common.SetDatabaseTypes(mainType, logType)
	common.RedisEnabled, common.MemoryCacheEnabled = false, false
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.RedisEnabled, common.MemoryCacheEnabled = previousRedis, previousMemory
	})
}

func TestLogExportDatabaseMatrix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousMaster := common.IsMasterNode
	common.IsMasterNode = true
	t.Cleanup(func() { common.IsMasterNode = previousMaster })
	for _, tc := range []struct {
		kind, env string
		typ       common.DatabaseType
	}{
		{"sqlite", "", common.DatabaseTypeSQLite},
		{"mysql", "AUDIT_MYSQL_DSN", common.DatabaseTypeMySQL},
		{"postgres", "AUDIT_POSTGRES_DSN", common.DatabaseTypePostgreSQL},
		{"clickhouse", "AUDIT_CLICKHOUSE_DSN", common.DatabaseTypeClickHouse},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if tc.env != "" && dsn == "" {
				t.Skip(tc.env + " is not configured")
			}
			db, isolatedDSN := newAuditTestDatabase(t, tc.kind, dsn)
			mainDB, mainType := db, tc.typ
			if tc.kind == "clickhouse" {
				mainDB, _ = newAuditTestDatabase(t, "sqlite", "")
				mainType = common.DatabaseTypeSQLite
			}
			useLogExportDatabases(t, mainDB, db, mainType, tc.typ)
			require.NoError(t, mainDB.AutoMigrate(&model.Channel{}))
			if tc.kind == "sqlite" {
				previousPath := common.SQLitePath
				t.Cleanup(func() { common.SQLitePath = previousPath })
				common.SQLitePath, isolatedDSN = isolatedDSN, "local"
			}
			t.Setenv("LOG_SQL_DSN", isolatedDSN)
			require.NoError(t, model.InitLogDB())
			pool, err := model.LOG_DB.DB()
			require.NoError(t, err)
			t.Cleanup(func() { _ = pool.Close() })
			versionSQL := "SELECT version()"
			if tc.kind == "sqlite" {
				versionSQL = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, model.LOG_DB.Raw(versionSQL).Scan(&version).Error)
			t.Logf("log database: %s %s", tc.kind, version)
			now := time.Now().Unix()
			seedExportLogs(t, mainDB, model.LOG_DB, now)
			query := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-2*24*3600, now+3600)

			listed := callLogHandler(t, GetUserLogs, 1, common.RoleCommonUser, query)[0]
			require.Equal(t, true, listed["success"])
			assert.EqualValues(t, 2, listed["data"].(map[string]any)["total"])
			listed = callLogHandler(t, GetAllLogs, 3, common.RoleAdminUser, query+"&username=alice")[0]
			require.Equal(t, true, listed["success"])
			assert.EqualValues(t, 2, listed["data"].(map[string]any)["total"])

			own := callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, query)
			require.Len(t, own, 3)
			assert.Equal(t, []any{"a-2", "a-1"}, exportedRequestIds(own))
			assert.Equal(t, map[string]any{"success": true, "message": "", "data": map[string]any{"count": float64(2)}}, own[2])
			assert.Equal(t, float64(1), own[0]["id"], "user exports carry list positions, not row ids")
			assert.Empty(t, own[1]["channel_name"])
			assert.NotContains(t, own[1]["other"], "admin_info")

			all := callLogHandler(t, ExportAllLogs, 3, common.RoleAdminUser, query+"&model_name=gpt-%25")
			require.Len(t, all, 4)
			assert.Equal(t, []any{"a-2", "b-1", "a-1"}, exportedRequestIds(all))
			assert.Equal(t, "primary", all[2]["channel_name"])
			assert.Contains(t, all[2]["other"], "admin_info")
			assert.Equal(t, true, all[3]["success"])

			upstreamQuery := query + "&upstream_request_id=shared-vendor-id"
			listed = callLogHandler(t, GetUserLogs, 1, common.RoleCommonUser, upstreamQuery+"&username=bob")[0]
			require.Equal(t, true, listed["success"])
			listedItems := listed["data"].(map[string]any)["items"].([]any)
			require.Len(t, listedItems, 1)
			assert.Equal(t, "a-1", listedItems[0].(map[string]any)["request_id"])
			assert.Equal(t, "shared-vendor-id", listedItems[0].(map[string]any)["upstream_request_id"])
			assert.Equal(t, []any{"a-1"}, exportedRequestIds(callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, upstreamQuery)))
			assert.Equal(t, []any{"b-1", "a-1"}, exportedRequestIds(callLogHandler(t, ExportAllLogs, 3, common.RoleAdminUser, upstreamQuery)))

			t.Run("usage statistics", verifyLogStatsUserScope)
			t.Run("customer usage export", verifyCustomerUsageExport)

			t.Run("database outage", func(t *testing.T) {
				verifyDatabaseOutageResponses(t, query)
			})
		})
	}
}

func verifyLogStatsUserScope(t *testing.T) {
	const username = "usage%"
	now := time.Now().Unix()
	logs := []model.Log{
		{UserId: 41, Username: "before-rename", Type: model.LogTypeConsume, CreatedAt: now - 300, Quota: 11},
		{UserId: 41, Username: username, Type: model.LogTypeConsume, CreatedAt: now, Quota: 2, PromptTokens: 3, CompletionTokens: 4},
		{UserId: 42, Username: "usage-team", Type: model.LogTypeConsume, CreatedAt: now - 300, Quota: 23},
		{UserId: 42, Username: "usage-team", Type: model.LogTypeConsume, CreatedAt: now, Quota: 5, PromptTokens: 8, CompletionTokens: 2},
	}
	require.NoError(t, model.LOG_DB.Create(&logs).Error)

	selfStat := func(c *gin.Context) {
		c.Set("username", username)
		GetLogsSelfStat(c)
	}
	historical := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-600, now-120)
	own := callLogHandler(t, selfStat, 41, common.RoleCommonUser, historical)[0]
	require.Equal(t, true, own["success"])
	assert.Equal(t, map[string]any{"quota": 11.0, "rpm": 1.0, "tpm": 7.0}, own["data"])

	missingID := callLogHandler(t, selfStat, 0, common.RoleCommonUser, "")[0]
	assert.Equal(t, false, missingID["success"])

	admin := callLogHandler(t, GetLogsStat, 3, common.RoleAdminUser, "username=usage%25")[0]
	require.Equal(t, true, admin["success"])
	assert.Equal(t, map[string]any{"quota": 30.0, "rpm": 2.0, "tpm": 17.0}, admin["data"])
}

// Return the same transport error a driver reports during an outage, including
// for the raw Rows path used by Scan. The other pool operations stay available.
type unavailableQueryPool struct {
	gorm.ConnPool
	cause error
}

func (p unavailableQueryPool) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, p.cause
}

func verifyDatabaseOutageResponses(t *testing.T, query string) {
	t.Helper()
	mainDB, logDB := model.DB, model.LOG_DB
	t.Cleanup(func() { model.DB, model.LOG_DB = mainDB, logDB })
	outage := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(10, 23, 47, 81), Port: 5900}, Err: os.ErrDeadlineExceeded}
	unavailable := logDB.Session(&gorm.Session{Context: t.Context()})
	unavailable.Statement.ConnPool = unavailableQueryPool{unavailable.Statement.ConnPool, outage}

	const message = "Database error, please contact the administrator"
	want := map[string]any{"success": false, "message": message, "message_key": message}
	if !common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		model.DB = unavailable
		// The log query succeeds, then reading the channel names fails.
		assert.Equal(t, want, callLogHandler(t, GetAllLogs, 3, common.RoleAdminUser, query)[0])
		assert.Equal(t, want, callLogHandler(t, GetUserQuotaDates, 1, common.RoleCommonUser, query)[0])
		assert.Equal(t, want, callLogHandler(t, GetDashboardPerfMetricsSummary, 3, common.RoleAdminUser, query)[0])
	}
	model.DB, model.LOG_DB = mainDB, unavailable
	assert.Equal(t, want, callLogHandler(t, GetAllLogs, 3, common.RoleAdminUser, query)[0])
	invalid := callLogHandler(t, GetAllLogs, 3, common.RoleAdminUser, "model_name=%25%25")[0]
	assert.Equal(t, "The search pattern cannot contain consecutive % wildcards", invalid["message_key"])

	var count int
	err := unavailable.Raw("SELECT 1").Scan(&count).Error
	require.ErrorIs(t, err, outage)
	assert.EqualError(t, err, message)
}

func TestLogExportRules(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, _ := newAuditTestDatabase(t, "sqlite", "")
	useLogExportDatabases(t, db, db, common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Log{}, &model.QuotaData{}))
	now := time.Now().Unix()
	seedExportLogs(t, db, db, now)
	logSetting := operation_setting.GetLogSetting()
	previousSetting := *logSetting
	t.Cleanup(func() { *logSetting = previousSetting })
	recent := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-2*24*3600, now)
	tooLong := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-366*24*3600, now)

	t.Run("time range", func(t *testing.T) {
		rejected := callLogHandler(t, ExportAllLogs, 3, common.RoleAdminUser, tooLong)
		require.Len(t, rejected, 1)
		assert.Equal(t, false, rejected[0]["success"])
		assert.Equal(t, "The time range cannot exceed {{days}} days", rejected[0]["message_key"])
		assert.Equal(t, map[string]any{"days": float64(365)}, rejected[0]["message_params"])

		assert.Equal(t, false, callLogHandler(t, GetUserLogs, 1, common.RoleCommonUser, tooLong)[0]["success"])
		assert.Equal(t, false, callLogHandler(t, GetLogsSelfStat, 1, common.RoleCommonUser, tooLong)[0]["success"])
		assert.Equal(t, true, callLogHandler(t, GetUserLogs, 3, common.RoleAdminUser, tooLong)[0]["success"], "administrators search their own logs without a limit")

		// The dashboard follows the same range instead of its old one-month limit.
		fortyDays := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-40*24*3600, now)
		for _, handler := range []gin.HandlerFunc{GetUserQuotaDates, GetUserFlowQuotaDates} {
			assert.Equal(t, "The time range cannot exceed {{days}} days", callLogHandler(t, handler, 1, common.RoleCommonUser, tooLong)[0]["message_key"])
			assert.Equal(t, true, callLogHandler(t, handler, 1, common.RoleCommonUser, fortyDays)[0]["success"])
		}

		// Without a start, a user's search reaches back the whole range.
		listed := callLogHandler(t, GetUserLogs, 1, common.RoleCommonUser, "")[0]
		assert.Equal(t, true, listed["success"])
		assert.EqualValues(t, 2, listed["data"].(map[string]any)["total"])

		logSetting.MaxRangeDays = 400
		assert.Equal(t, true, callLogHandler(t, GetUserLogs, 1, common.RoleCommonUser, tooLong)[0]["success"])
		logSetting.MaxRangeDays = previousSetting.MaxRangeDays
	})

	t.Run("user export switch", func(t *testing.T) {
		logSetting.UserExportEnabled = false
		t.Cleanup(func() { logSetting.UserExportEnabled = previousSetting.UserExportEnabled })
		disabled := callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, recent)
		assert.Equal(t, "Log export is disabled", callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, recent+"&usage_dimension=date")[0]["message_key"])
		require.Len(t, disabled, 1)
		assert.Equal(t, "Log export is disabled", disabled[0]["message_key"])
		assert.Equal(t, true, callLogHandler(t, ExportUserLogs, 3, common.RoleAdminUser, recent)[0]["success"], "administrators export their own logs even when users cannot")
	})

	t.Run("one export per user", func(t *testing.T) {
		release, ok, err := service.AcquireLogExportLock(1)
		require.NoError(t, err)
		require.True(t, ok)
		busy := callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, recent)
		require.Len(t, busy, 1)
		assert.Equal(t, busy, callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, recent+"&usage_dimension=date"))
		assert.Equal(t, "Another log export is running. Try again after it finishes.", busy[0]["message_key"])
		other := callLogHandler(t, ExportUserLogs, 2, common.RoleCommonUser, recent)
		assert.Equal(t, true, other[len(other)-1]["success"], "other users are not blocked")
		release()
		assert.Len(t, callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, recent), 3)
	})
}

func TestAcquireLogExportLock(t *testing.T) {
	for _, useRedis := range []bool{false, true} {
		t.Run(fmt.Sprintf("redis=%v", useRedis), func(t *testing.T) {
			previousRedis, previousClient := common.RedisEnabled, common.RDB
			common.RedisEnabled = useRedis
			if useRedis {
				server := miniredis.RunT(t)
				common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr()})
				require.NoError(t, common.RDB.Ping(context.Background()).Err())
			}
			t.Cleanup(func() { common.RedisEnabled, common.RDB = previousRedis, previousClient })

			release, ok, err := service.AcquireLogExportLock(1)
			require.NoError(t, err)
			require.True(t, ok)
			_, ok, err = service.AcquireLogExportLock(1)
			require.NoError(t, err)
			assert.False(t, ok, "a second export of the same user must wait")
			releaseOther, ok, err := service.AcquireLogExportLock(2)
			require.NoError(t, err)
			assert.True(t, ok)
			releaseOther()
			release()
			releaseAgain, ok, err := service.AcquireLogExportLock(1)
			require.NoError(t, err)
			assert.True(t, ok, "a finished export frees the user")
			releaseAgain()
		})
	}
}

func verifyCustomerUsageExport(t *testing.T) {
	require.NoError(t, model.DB.AutoMigrate(&model.Option{}, &model.ForkSalePrice{}))
	require.NoError(t, model.DB.Create(&model.ForkSalePrice{RecordKind: "history_cursor", RecordKey: fmt.Sprintf("%x", sha256.Sum256([]byte(`["history_cursor"]`))), StateVersion: new(int64), CursorData: new(`{"through":1767455999}`)}).Error)
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, usageZone).Unix()
	const task = `{"is_task":true,"task_id":"internal","usage_facts":{"seconds":8}}`
	const delta = `{"is_task":true,"task_id":"internal","pre_consumed_quota":7,"actual_quota":14,"usage_facts":{"seconds":4.5}}`
	logs := []model.Log{
		{UserId: 51, CreatedAt: day - 1, Type: model.LogTypeConsume, Quota: 999},
		{UserId: 51, CreatedAt: day, Type: model.LogTypeConsume, Quota: 10, PromptTokens: 10, CompletionTokens: 2, TokenName: "=1+1", ModelName: "alpha", Other: `{"cache_tokens":3,"cache_write_tokens":4,"cache_creation_tokens_1h":4,"admin_info":{"trace":"private"}}`},
		{UserId: 51, CreatedAt: day + 86399, Type: model.LogTypeConsume, Quota: 7, Other: task, ModelName: "beta"},
		{UserId: 51, CreatedAt: day + 86400, Type: model.LogTypeConsume, Quota: 7, Other: delta, ModelName: "beta"},
		{UserId: 51, CreatedAt: day + 86401, Type: model.LogTypeConsume, Quota: 7, Other: delta, ModelName: "beta"},
		{UserId: 51, CreatedAt: day + 172799, Type: model.LogTypeRefund, Quota: 12, ModelName: "beta"},
		{UserId: 51, CreatedAt: day + 172800, Type: model.LogTypeConsume, Quota: 999},
		{UserId: 52, CreatedAt: day, Type: model.LogTypeConsume, Quota: 999, ModelName: "private"},
	}
	for i := range logs {
		require.NoError(t, model.LOG_DB.Create(&logs[i]).Error)
	}
	previous := common.QuotaPerUnit
	common.QuotaPerUnit = 10000000
	prevDisplay := operation_setting.GetGeneralSetting().QuotaDisplayType
	operation_setting.GetGeneralSetting().QuotaDisplayType = "USD"
	t.Cleanup(func() {
		common.QuotaPerUnit = previous
		operation_setting.GetGeneralSetting().QuotaDisplayType = prevDisplay
	})
	query := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d&user_id=52&username=other&usage_dimension=", day, day+172799)
	for _, dimension := range []string{"date", "date_token", "date_model", "date_token_model"} {
		res := callLogHandler(t, ExportUserLogs, 51, common.RoleCommonUser, query+dimension)[0]
		require.Equal(t, true, res["success"])
		assert.NotContains(t, fmt.Sprint(res), "private")
		assert.NotContains(t, fmt.Sprint(res), "internal")
		rows := res["data"].(map[string]any)["rows"].([]any)
		require.NotEmpty(t, rows)
		require.Len(t, rows, 4)
		var charge, refund, count int
		for _, v := range rows {
			row := v.(map[string]any)
			assert.NotContains(t, row, "images")
			assert.NotContains(t, row, "seconds")
			c, err := strconv.Atoi(row["charge"].(string))
			require.NoError(t, err)
			r, err := strconv.Atoi(row["refund"].(string))
			require.NoError(t, err)
			charge += c
			refund += r
			count += int(row["count"].(float64))
			if row["date"] == "2026-01-02" {
				assert.Zero(t, row["count"])
				assert.Nil(t, row["quantity"])
				continue
			}
			assert.Equal(t, "2026-01-01", row["date"])
			switch row["billing_unit"] {
			case "tokens":
				assert.Equal(t, "12", row["quantity"])
				assert.EqualValues(t, 4, row["cache_write"])
				assert.EqualValues(t, 3, row["cache_read"])
				assert.EqualValues(t, 10, row["input"])
				assert.EqualValues(t, 2, row["output"])
			case "seconds":
				assert.Equal(t, "4.5", row["quantity"])
			default:
				t.Fatal("unexpected usage unit")
			}
		}
		assert.Equal(t, 24, charge)
		assert.Equal(t, 12, refund)
		assert.Equal(t, 2, count)
		assert.Equal(t, strings.Contains(dimension, "token"), strings.Contains(fmt.Sprint(rows), "=1+1"))
		assert.Equal(t, strings.Contains(dimension, "model"), strings.Contains(fmt.Sprint(rows), "alpha"))
	}
	verifyUsageRepricing(t, day, query)
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeTokens
	res := callLogHandler(t, ExportUserLogs, 51, common.RoleCommonUser, query+"date")[0]
	require.Equal(t, true, res["success"])
	data := res["data"].(map[string]any)
	assert.Equal(t, "USD", data["unit"])
	refundRow := data["rows"].([]any)[2].(map[string]any)
	assert.Equal(t, "0.0000012", refundRow["refund_amount"])
	assert.Equal(t, "-0.0000012", refundRow["net_amount"])
	assert.Equal(t, "0.0000007", data["rows"].([]any)[3].(map[string]any)["charge_amount"])

	for _, invalid := range []string{
		fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", day+1, day+86399),
		fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", day, day+366*86400-1),
		fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", day+86400, day+86399),
		fmt.Sprintf("end_timestamp=%d", day+86399),
	} {
		assert.Equal(t, false, callLogHandler(t, ExportUserLogs, 51, common.RoleCommonUser, invalid+"&usage_dimension=date")[0]["success"])
	}
	assert.Equal(t, false, callLogHandler(t, ExportUserLogs, 0, common.RoleCommonUser, query+"date")[0]["success"])
	assert.Equal(t, false, callLogHandler(t, ExportUserLogs, 51, common.RoleCommonUser, query+"other")[0]["success"])
	assert.Empty(t, callLogHandler(t, ExportUserLogs, 53, common.RoleCommonUser, query+"date")[0]["data"].(map[string]any)["rows"])
}

func verifyUsageRepricing(t *testing.T, day int64, query string) {
	const name = "sample"
	require.NoError(t, model.DB.Create(&[]model.Option{
		{Key: "billing_setting.billing_mode", Value: `{"sample":"tiered_expr","incomplete":"tiered_expr","video":"tiered_expr"}`},
		{Key: "billing_setting.billing_expr", Value: `{"sample":"tier(\"now\",p*2+c*5)","incomplete":"tier(\"x\",p)*(header(\"mode\")==\"fast\"?2:1)","video":"tier(\"video\",u(\"seconds\")*0.1)"}`},
		{Key: "ModelPrice", Value: `{"legacy":0.5}`},
	}).Error)
	for i, start := range []int64{day - 600, day + 3600, day + 7200, day + 2*86400} {
		ratio := int64(800000000000)
		if i%2 != 0 {
			ratio = 600000000000
		}
		change := model.ForkSalePrice{RecordKind: "price_change", RecordKey: fmt.Sprintf("%064d", i+1), UserID: new(61), OriginModelName: new(name), EffectiveAt: &start, RatioScaled: &ratio, Boundary: new("opening"), SourceID: new(int64(11)), PolicyID: new(int64(33))}
		if i != 0 {
			change.Boundary = new("start")
			change.OldRatioScaled = new(int64(1400000000000) - ratio)
		}
		require.NoError(t, model.DB.Create(&change).Error)
		if i == 3 {
			break
		}
		at := day + int64(i*3600)
		other := fmt.Sprintf(`{"cache_tokens":0,"model_price":999,"admin_info":{"sale_quote":{"enabled":true,"model":"sample","accepted_at":%d,"ratio_scaled":%d,"policy":"private"}}}`, at, ratio)
		require.NoError(t, model.LOG_DB.Create(&model.Log{UserId: 61, CreatedAt: at + 10, Type: model.LogTypeConsume, ModelName: name, TokenName: "one", Quota: 100 + i, PromptTokens: 100, CompletionTokens: 20, Other: other}).Error)
		if i == 1 {
			require.NoError(t, model.LOG_DB.Create(&model.Log{UserId: 61, CreatedAt: day + 86400, Type: model.LogTypeRefund, ModelName: name, TokenName: "one", Quota: 10, Other: other}).Error)
		}
	}
	export := func(id int, dim string) []any {
		res := callLogHandler(t, ExportUserLogs, id, common.RoleCommonUser, query+dim)[0]
		require.Equal(t, true, res["success"])
		assert.NotContains(t, fmt.Sprint(res), "private")
		return res["data"].(map[string]any)["rows"].([]any)
	}
	for _, dim := range []string{"date", "date_token", "date_model", "date_token_model"} {
		rows := export(61, dim)
		if strings.Contains(dim, "model") {
			require.Len(t, rows, 4)
			for i, ratio := range []string{"0.8", "0.6", "0.8"} {
				row := rows[i].(map[string]any)
				assert.Equal(t, ratio, row["ratio"])
				assert.Equal(t, "0.0003", row["list_amount"])
				assert.Equal(t, fmt.Sprint(100+i), row["net"])
			}
			assert.Equal(t, "2025-12-31 23:50:00", rows[0].(map[string]any)["valid_from"])
			assert.Equal(t, "2026-01-03 00:00:00", rows[2].(map[string]any)["valid_to"])
		} else {
			require.Len(t, rows, 2)
			row := rows[0].(map[string]any)
			assert.Equal(t, "mixed", row["ratio"])
			assert.NotContains(t, row, "valid_from")
			assert.Equal(t, "0.0009", row["list_amount"])
			assert.Equal(t, "303", row["net"])
		}
		refund := rows[len(rows)-1].(map[string]any)
		assert.Equal(t, "2026-01-01 01:00:00", refund["valid_from"])
		assert.Equal(t, "2026-01-01 02:00:00", refund["valid_to"])
		assert.Equal(t, "-10", refund["net"])
		assert.NotContains(t, refund, "list_amount")
	}
	for _, l := range []model.Log{
		{ModelName: "legacy", Other: `{"group_ratio":0.75}`},
		{ModelName: "incomplete", PromptTokens: 1, Other: `{}`},
		{ModelName: "video", Other: `{"is_task":true,"task_id":"job","task_sync":true,"usage_facts":{"seconds":4}}`},
	} {
		l.UserId = 62
		l.CreatedAt = day
		l.Type = model.LogTypeConsume
		l.Quota = 50
		require.NoError(t, model.LOG_DB.Create(&l).Error)
	}
	rows := export(62, "date_model")
	require.Len(t, rows, 3)
	assert.NotContains(t, rows[0], "list_amount")
	assert.NotContains(t, rows[0], "ratio")
	assert.Equal(t, "0.75", rows[1].(map[string]any)["ratio"])
	assert.Equal(t, "0.5", rows[1].(map[string]any)["list_amount"])
	assert.Equal(t, "0.4", rows[2].(map[string]any)["list_amount"])
	for _, v := range export(62, "date") {
		if v.(map[string]any)["billing_unit"] == "tokens" {
			assert.NotContains(t, v, "list_amount")
		}
	}
	require.NoError(t, model.LOG_DB.Create(&model.Log{UserId: 63, CreatedAt: day, Type: model.LogTypeConsume, ModelName: "incomplete", PromptTokens: 100, Quota: 5, Other: `{"request_rules":[{"cond":"header(\"mode\") == \"fast\"","matched":true,"multiplier":9}]}`}).Error)
	traced := export(63, "date")[0].(map[string]any)
	assert.Equal(t, "0.0002", traced["list_amount"])
	assert.Equal(t, "5", traced["charge"])
	require.NoError(t, model.DB.Model(&model.Option{}).Where(&model.Option{Key: "ModelPrice"}).Update("value", `{"legacy":0.75}`).Error)
	recalibrated := export(62, "date_model")[1].(map[string]any)
	assert.Equal(t, "0.75", recalibrated["list_amount"])
	assert.Equal(t, "50", recalibrated["charge"])

	// A single model and token name can still have multiple historical units.
	for i, other := range []string{
		fmt.Sprintf(`{"is_task":true,"task_sync":true,"expr_b64":"%s","usage_facts":{"images_up_to_1_5k":2,"images_above_1_5k":1,"input_images":5}}`, base64.StdEncoding.EncodeToString([]byte(`tier("x",u("images_up_to_1_5k")*1+u("images_above_1_5k")*2+u("input_images")*0.1)`))),
		`{"is_task":true,"task_id":"media","usage_facts":{"tokens":100}}`,
		`{"is_task":true,"task_id":"media","pre_consumed_quota":10,"actual_quota":4,"usage_facts":{"tokens":40}}`,
		`{"is_task":true,"task_sync":true,"usage_facts":{"units":2.25}}`,
		`{"is_task":true,"task_sync":true,"usage_facts":{"seconds":2,"tokens":1}}`,
		`{"is_task":true,"task_id":"pending","usage_facts":{"tokens":99}}`,
		`{"billing_unit":"request"}`,
		`{"is_task":true,"task_sync":true,"usage_facts":{"characters":25}}`,
		`{"is_task":true,"task_sync":true,"usage_facts":{"seconds":2.5}}`,
		`{"admin_info":{"local_count_tokens":true}}`,
		`{"is_task":true,"task_sync":true,"usage_facts":{"duration":12}}`,
		`{"image_count":129}`,
		`{"is_task":true,"task_sync":true,"usage_facts":{"seconds":3601}}`,
	} {
		l := model.Log{UserId: 64, CreatedAt: day + int64(i), Type: model.LogTypeConsume, ModelName: "media", Quota: 10, Other: other}
		if i == 9 {
			l.PromptTokens = 22
		}
		if i == 2 {
			l.Type = model.LogTypeRefund
			l.Quota = 6
		}
		require.NoError(t, model.LOG_DB.Create(&l).Error)
	}
	for _, dim := range []string{"date", "date_model", "date_token", "date_token_model"} {
		rows := export(64, dim)
		expected := map[string]any{"image": "3", "tokens": "40", "units": "2.25", "seconds": "2.5", "characters": "25", "request": "1", "": nil}
		require.Len(t, rows, len(expected))
		for _, v := range rows {
			row := v.(map[string]any)
			unit := row["billing_unit"].(string)
			require.Contains(t, expected, unit)
			assert.Equal(t, expected[unit], row["quantity"])
			delete(expected, unit)
			if unit == "" {
				assert.EqualValues(t, 6, row["count"])
				assert.Equal(t, "60", row["net"])
			} else if unit == "tokens" {
				assert.EqualValues(t, 1, row["count"])
				assert.Equal(t, "4", row["net"])
				assert.Equal(t, "6", row["refund"])
			} else {
				assert.EqualValues(t, 1, row["count"])
				assert.Equal(t, "10", row["net"])
			}
		}
	}
}
