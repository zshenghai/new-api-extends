package controller

import (
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCostComputeDatabaseMatrix(t *testing.T) {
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
				t.Skip("no isolated " + tc.kind + " instance")
			}
			logs, isolated := newAuditTestDatabase(t, tc.kind, dsn)
			mainDB, mainType := logs, tc.typ
			if tc.kind == "clickhouse" || tc.kind == "sqlite" {
				mainDB, _ = newAuditTestDatabase(t, "sqlite", "")
				mainType = common.DatabaseTypeSQLite
			}
			useLogExportDatabases(t, mainDB, logs, mainType, tc.typ)
			require.NoError(t, mainDB.AutoMigrate(&model.Channel{}, &model.Option{}, &model.ChannelCostRatio{}, &model.Task{}))
			old, oldPath := common.IsMasterNode, common.SQLitePath
			common.IsMasterNode = true
			t.Cleanup(func() { common.IsMasterNode, common.SQLitePath = old, oldPath })
			if tc.kind == "sqlite" {
				common.SQLitePath, isolated = isolated, "local"
			}
			t.Setenv("LOG_SQL_DSN", isolated)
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
			t.Logf("log database %s %s", tc.kind, version)
			verifyCostCharges(t)
			verifyFinalSettlement(t)
		})
	}
}

func verifyCostCharges(t *testing.T) {
	ctx := t.Context()
	midnight := time.Date(2026, 1, 1, 0, 0, 0, 0, usageZone).Unix()
	day := midnight - 86400
	old := common.QuotaPerUnit
	common.QuotaPerUnit = 100
	t.Cleanup(func() { common.QuotaPerUnit = old })
	require.NoError(t, model.DB.Create(&model.Channel{Id: 9, Name: "test"}).Error)
	require.NoError(t, model.DB.Create(&[]model.Option{
		{Key: "ModelPrice", Value: `{"fixed":1,"free":0}`},
		{Key: "billing_setting.billing_mode", Value: `{"video":"tiered_expr","text":"tiered_expr"}`},
		{Key: "billing_setting.billing_expr", Value: `{"video":"tier(\"video\", u(\"seconds\") * 0.1)","text":"tier(\"token\", p*10000+cr*5000+cc*20000+c*20000)"}`},
	}).Error)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(`[""]`)))
	require.NoError(t, model.DB.Create(&[]model.ChannelCostRatio{
		{ChannelID: 9, ModelKey: digest, RatioScaled: 600000000000, EffectiveAt: day, EndsAt: &midnight},
		{ChannelID: 9, ModelKey: digest, RatioScaled: 400000000000, EffectiveAt: midnight},
		{ChannelID: 9, ModelKey: fmt.Sprintf("%x", sha256.Sum256([]byte(`["fixed"]`))), ModelName: "fixed", RatioScaled: 0, EffectiveAt: day + 2},
	}).Error)
	require.NoError(t, model.DB.Create(&model.Task{TaskID: "one", SubmitTime: midnight - 60, UserId: 1, ChannelId: 9}).Error)
	entries := []model.Log{
		{CreatedAt: midnight, ModelName: "video", TokenId: 7, TokenName: "at-submit", Quota: 100, Other: `{"is_task":true,"task_id":"one","usage_facts":{"seconds":8}}`},
		{CreatedAt: midnight + 30, ModelName: "video", TokenId: 77, TokenName: "changed", Quota: 20, Other: `{"is_task":true,"task_id":"one","pre_consumed_quota":100,"actual_quota":120,"usage_facts":{"seconds":11}}`},
		{CreatedAt: midnight + 60, ModelName: "video", Type: model.LogTypeRefund, Quota: 40, Other: `{"is_task":true,"task_id":"one","pre_consumed_quota":120,"actual_quota":80,"usage_facts":{"seconds":10}}`},
		{CreatedAt: midnight + 90, Type: model.LogTypeRefund, Quota: 80, Other: `{"is_task":true,"task_id":"one","reason":"ordinary"}`},
		{CreatedAt: midnight, UserId: 2, ModelName: "video", Quota: 33, Other: `{"is_task":true,"task_id":"one","task_sync":true,"usage_facts":{"seconds":1}}`},
		{CreatedAt: day, ModelName: "alias", TokenId: 7, TokenName: "same", Quota: 60, Other: `{"billing_unit":"request","admin_info":{"billing_model":"fixed"}}`},
		{CreatedAt: day + 2, ModelName: "fixed", TokenId: 8, TokenName: "same", Quota: 30, Other: `{"billing_unit":"request"}`},
		{CreatedAt: day + 3, ModelName: "missing", TokenName: "same", Quota: 10, Other: `{}`},
		{CreatedAt: day + 4, ModelName: "free", Quota: 60, Other: `{}`},
		{CreatedAt: day + 5, ModelName: "text", PromptTokens: 100, CompletionTokens: 10, Other: `{"cache_tokens":20,"cache_write_tokens":5}`},
		{CreatedAt: day + 6, ModelName: "video", Quota: 55, Other: `{"is_task":true,"task_id":"no-delta","usage_facts":{"seconds":4}}`},
		{CreatedAt: day + 7, ModelName: "video", TokenId: 8, Quota: 100, Other: `{"is_task":true,"task_id":"legacy"}`},
		{CreatedAt: midnight + 120, Type: model.LogTypeRefund, ModelName: "video", Quota: 20, Other: `{"is_task":true,"task_id":"legacy","pre_consumed_quota":100,"actual_quota":80,"usage_facts":{"seconds":10}}`},
		{CreatedAt: day + 9, UserId: 2, ModelName: "fixed", Quota: 60, Other: `{"is_task":true,"task_id":"per-call","model_price":2}`},
		{CreatedAt: day + 10, UserId: 2, ModelName: "other", TokenId: 12, Quota: 10, Other: `{broken`},
		{CreatedAt: day + 11, UserId: 2, ModelName: "other", TokenId: 12, Quota: 20},
		{CreatedAt: day + 12, UserId: 3, ModelName: "other", Quota: 20, Other: `{"is_task":true,"pre_consumed_quota":5,"actual_quota":25}`},
	}
	for i := range entries {
		l := &entries[i]
		if l.UserId == 0 {
			l.UserId = 1
		}
		if l.Type == 0 {
			l.Type = model.LogTypeConsume
		}
		l.ChannelId = 9
		l.RequestId = fmt.Sprintf("test-%03d", i)
	}
	require.NoError(t, model.LOG_DB.Create(&entries).Error)
	// Log drill-down must match the billing name, including aliases, exactly.
	found, n, err := model.GetAllLogs(model.LogFilter{UserID: 1, TokenID: 7, BillingModel: "fixed"}, 0, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Len(t, found, 1)
	assert.Equal(t, "alias", found[0].ModelName)
	_, n, err = model.GetAllLogs(model.LogFilter{UserID: 1, BillingModel: "FIXED"}, 0, 20)
	require.NoError(t, err)
	assert.Zero(t, n)
	initial, err := newCostSnapshot(ctx)
	require.NoError(t, err)
	data, err := common.Marshal(initial)
	require.NoError(t, err)
	var s costSnapshot
	require.NoError(t, common.Unmarshal(data, &s))
	require.NoError(t, model.DB.Model(&model.Option{}).Where(&model.Option{Key: "ModelPrice"}).Update("value", `{"fixed":0.8,"free":0}`).Error)
	require.NoError(t, model.DB.Model(&model.ChannelCostRatio{}).Where("effective_at = ?", day).Update("ratio_scaled", 300000000000).Error)
	if !common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		require.NoError(t, model.LOG_DB.Create(&model.Log{CreatedAt: day, UserId: 1, ChannelId: 9, ModelName: "fixed", Quota: 25, Type: model.LogTypeConsume, TokenId: 7}).Error)
	}
	f := costFilter{UserID: 1, Start: day, End: midnight - 1}
	f.TokenID = 7
	f.Model = "video"
	rows := costCharges(t, &s, f, 1)
	require.Len(t, rows, 1)
	r := rows[0]
	assert.Equal(t, "2025-12-31", r.Date)
	assert.Equal(t, "at-submit", r.TokenName)
	assert.Equal(t, 1, r.Count)
	assert.Equal(t, "seconds", r.BillingUnit)
	require.NotNil(t, r.Quantity)
	assert.Equal(t, "10", r.Quantity.String())
	assert.Equal(t, "100", r.List.String())
	assert.Equal(t, "80", r.Actual.String())
	assert.Equal(t, "60", r.Cost.String())
	assert.Equal(t, "20", r.Actual.Sub(r.Cost).String())
	assert.Equal(t, midnight, r.EndsAt)
	f.Start, f.End = midnight, midnight+86399
	f.TokenID = 0
	assert.Empty(t, costCharges(t, &s, f, 1))
	f.Start = day
	all := costCharges(t, &s, f, 1)
	single, _, done, err := computeCostSegment(ctx, &s, f, model.CostCursor{}, 256)
	require.NoError(t, err)
	require.True(t, done)
	var combined costTotals
	for _, row := range single {
		combined.Add(row.costTotals)
	}
	var totals costTotals
	for _, row := range all {
		totals.Add(row.costTotals)
	}
	assert.Equal(t, 3, totals.Count)
	assert.Equal(t, "215", totals.Actual.String())
	assert.Equal(t, "153", totals.Cost.String())
	assert.Equal(t, totals.Actual.String(), combined.Actual.String())
	assert.Equal(t, totals.Cost.String(), combined.Cost.String())
	assert.Equal(t, 1, totals.Fallback)
	require.NotNil(t, totals.Quantity)
	assert.Equal(t, "20", totals.Quantity.String())
	assert.Equal(t, 1, totals.Warnings)
	f.Model = "text"
	rows = costCharges(t, &s, f, 50)
	require.Len(t, rows, 1)
	assert.Equal(t, "115", rows[0].List.String())
	assert.EqualValues(t, 20, *rows[0].CacheRead)
	assert.EqualValues(t, 5, *rows[0].CacheWrite)
	f.Model = "free"
	rows = costCharges(t, &s, f, 2)
	require.Len(t, rows, 1)
	assert.Zero(t, rows[0].Fallback)
	assert.True(t, rows[0].List.IsZero())
	f.Model = "fixed"
	f.TokenID = 7
	rows = costCharges(t, &s, f, 3)
	require.Len(t, rows, 1)
	assert.Equal(t, "60", rows[0].Cost.String())
	assert.Equal(t, "100", rows[0].List.String())
	f.TokenID = 8
	rows = costCharges(t, &s, f, 1)
	require.Len(t, rows, 1)
	assert.Equal(t, "30", rows[0].Actual.String())
	assert.Equal(t, "0", rows[0].Cost.String())
	f.Model = "missing"
	f.TokenID = -1
	rows = costCharges(t, &s, f, 2)
	require.Len(t, rows, 1)
	assert.Equal(t, "", rows[0].TokenName)
	assert.Equal(t, 1, rows[0].Fallback)
	assert.Equal(t, "6", rows[0].Cost.String())
	assert.Equal(t, 1, rows[0].Warnings)
	rows = costCharges(t, &s, costFilter{UserID: 2, Start: day, End: midnight - 1, Model: "fixed"}, 100)
	require.Len(t, rows, 1)
	assert.Equal(t, "request", rows[0].BillingUnit)
	assert.Equal(t, "100", rows[0].List.String())
	rows = costCharges(t, &s, costFilter{UserID: 2, Start: day, End: midnight - 1, Model: "other"}, 100)
	require.Len(t, rows, 1)
	assert.Equal(t, "30", rows[0].Actual.String())
	assert.Equal(t, 1, rows[0].Warnings)
	missing, _, _, err := computeCostSegment(ctx, &s, costFilter{UserID: 3, Start: day, End: midnight - 1}, model.CostCursor{}, 100)
	require.NoError(t, err)
	require.Len(t, missing, 1)
	assert.Equal(t, 1, missing[0].Incomplete)
	changed, err := newCostSnapshot(ctx)
	require.NoError(t, err)
	f.Model = "fixed"
	f.TokenID = 7
	rows = costCharges(t, changed, f, 2)
	var fresh costTotals
	for _, row := range rows {
		fresh.Add(row.costTotals)
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		assert.Equal(t, "24", fresh.Cost.String())
	} else {
		assert.Equal(t, "48", fresh.Cost.String())
	}
}

func costCharges(t *testing.T, s *costSnapshot, f costFilter, limit int) []costRow {
	t.Helper()
	var cursor model.CostCursor
	var rows []costRow
	for {
		segment, next, done, err := computeCostSegment(t.Context(), s, f, cursor, limit)
		require.NoError(t, err)
		payload, err := common.Marshal(segment)
		require.NoError(t, err)
		var decoded []costRow
		require.NoError(t, common.Unmarshal(payload, &decoded))
		rows = append(rows, decoded...)
		if done {
			return rows
		}
		require.NotEqual(t, cursor, next)
		cursor = next
	}
}

func TestCostComputeCorrections(t *testing.T) {
	var task costTask
	initial := model.Log{Type: model.LogTypeConsume, Quota: 100, Other: `{"is_task":true,"task_id":"task"}`}
	charge := model.Log{Type: model.LogTypeConsume, Quota: 20, Other: `{"is_task":true,"task_id":"task","pre_consumed_quota":100,"actual_quota":120}`}
	refund := model.Log{Type: model.LogTypeRefund, Quota: 20, Other: `{"is_task":true,"task_id":"task","pre_consumed_quota":120,"actual_quota":100}`}
	require.Error(t, task.record(&charge))
	require.NoError(t, task.record(&initial))
	require.NoError(t, task.record(&charge))
	require.NoError(t, task.record(&refund))
	// Repeating the same correction after an intervening refund is a new posting.
	require.NoError(t, task.record(&charge))
	assert.Equal(t, 120, task.actual)
	assert.False(t, task.warning)
	require.NoError(t, task.record(&charge))
	assert.True(t, task.warning)
	assert.Equal(t, 120, task.actual)
	refund.Quota = 35
	require.Error(t, task.record(&refund))
}
