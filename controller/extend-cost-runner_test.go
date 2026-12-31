package controller

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCostReportRecovery(t *testing.T) {
	for _, tc := range []struct {
		kind, env string
		dialect   common.DatabaseType
	}{
		{"sqlite", "", common.DatabaseTypeSQLite}, {"mysql", "AUDIT_MYSQL_DSN", common.DatabaseTypeMySQL}, {"postgres", "AUDIT_POSTGRES_DSN", common.DatabaseTypePostgreSQL},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if tc.env != "" && dsn == "" {
				t.Skip("no isolated database")
			}
			db, _ := newAuditTestDatabase(t, tc.kind, dsn)
			useLogExportDatabases(t, db, db, tc.dialect, tc.dialect)
			t.Setenv("LOG_SQL_DSN", "")
			require.NoError(t, model.InitLogDB())
			require.NoError(t, db.AutoMigrate(&model.CostReport{}, &model.CostReportGroup{}, &model.ChannelCostRatio{}, &model.Channel{}, &model.Option{}, &model.Task{}, &model.Log{}))
			day := time.Date(2026, 1, 1, 0, 0, 0, 0, usageZone).Unix()
			entries := []model.Log{}
			for i := range 520 {
				entries = append(entries, model.Log{Type: 2, CreatedAt: day + int64(i), UserId: 2, ChannelId: 9, ModelName: "unknown", Username: "example", TokenName: []string{"a", "b"}[i%2], TokenId: 7, Quota: 5, Other: "{}"})
			}
			require.NoError(t, db.CreateInBatches(entries, 25).Error)
			snap, err := newCostSnapshot(t.Context())
			require.NoError(t, err)
			snap.QuotaPerUnit = 100
			snap.Exchange = 1
			f := costFilter{Start: day, End: day + 86399, UserID: 2}
			job := model.CostReport{ID: "private", OwnerID: 3, Status: "running", CreatedAt: common.GetTimestamp(), ExpiresAt: common.GetTimestamp() + 600}
			job.Filter, err = common.Marshal(f)
			require.NoError(t, err)
			job.Snapshot, err = common.Marshal(snap)
			require.NoError(t, err)
			require.NoError(t, db.Create(&job).Error)
			stale := job
			require.True(t, (costRunner{}).Enabled())
			require.NoError(t, advanceCostReport(t.Context(), &job, 100))
			require.ErrorIs(t, advanceCostReport(t.Context(), &stale, 100), errStaleSegment)
			request := func(handler gin.HandlerFunc, owner int, query string) map[string]any {
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest("GET", "/api/cost-reports/private/rows?"+query, nil)
				c.Set("id", owner)
				c.Params = gin.Params{{Key: "id", Value: "private"}}
				handler(c)
				var res map[string]any
				require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &res))
				return res
			}
			assert.Equal(t, false, request(CostReportRows, 3, "dimension=user")["success"])
			for i := 0; i < 10 && job.Status == "running"; i++ {
				var resumed model.CostReport
				require.NoError(t, db.Where("id = ?", job.ID).Take(&resumed).Error)
				require.NoError(t, advanceCostReport(t.Context(), &resumed, 100))
				job = resumed
			}
			require.Equal(t, "done", job.Status)
			require.False(t, (costRunner{}).Enabled())
			assert.Equal(t, false, request(CostReportRows, 4, "dimension=user")["success"])
			for dim, n := range map[string]int{"channel": 1, "model": 1, "user": 1, "csv": 1, "token_csv": 2} {
				res := request(CostReportRows, 3, "daily=true&dimension="+dim)
				require.Equal(t, true, res["success"])
				data := res["data"].(map[string]any)
				assert.Equal(t, float64(n), data["total"])
				sum := data["summary"].(map[string]any)
				assert.Equal(t, "26", sum["actual"])
				assert.Equal(t, float64(520), sum["fallback"])
				row := data["items"].([]any)[0].(map[string]any)
				assert.Equal(t, float64(520/n), row["count"])
				assert.Equal(t, fmt.Sprint(26/n), row["cost"])
				assert.Equal(t, "0", row["profit"])
			}
			res := request(GetCostReport, 3, "")
			require.Equal(t, true, res["success"])
			assert.Equal(t, float64(snap.Cutoff), res["data"].(map[string]any)["cutoff"])
			// Verify the exact submitted log, not just a user-supplied task id.
			for i, other := range []string{`{"is_task":true,"task_id":"local"}`, `{"is_task":true,"task_id":"local","pre_consumed_quota":100,"actual_quota":80}`} {
				require.NoError(t, db.Create(&model.Log{UserId: 2, Type: []int{2, 6}[i], Quota: []int{100, 20}[i], RequestId: fmt.Sprintf("trace%d", i), Other: other, CreatedAt: day + 86399 + int64(i)}).Error)
			}
			q := "user_id=2&task_id=local&request_id=trace0"
			result := request(RelatedSettlement, 3, q)
			require.Equal(t, true, result["success"])
			assert.Equal(t, float64(80), result["data"].(map[string]any)["actual"])
			assert.Equal(t, false, request(RelatedSettlement, 3, strings.Replace(q, "trace0", "wrong", 1))["success"])
		})
	}
}
