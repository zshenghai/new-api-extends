package controller

import (
	"fmt"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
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
			require.NoError(t, db.AutoMigrate(&model.SystemTask{}, &model.SystemTaskLock{}))
			require.NoError(t, db.AutoMigrate(&model.CostReport{}, &model.CostReportGroup{}, &model.ChannelCostRatio{}, &model.Channel{}, &model.Option{}, &model.Task{}, &model.Log{}))
			day := time.Date(2026, 1, 1, 0, 0, 0, 0, usageZone).Unix()
			entries := []model.Log{}
			for i := range 520 {
				entries = append(entries, model.Log{Type: 2, CreatedAt: day + int64(i), UserId: 2, ChannelId: 9, ModelName: "unknown", Username: []string{"before", "after"}[i/260], TokenName: []string{"a", "b"}[i%2], TokenId: 7, Quota: 5, Other: "{}"})
			}
			require.NoError(t, db.CreateInBatches(entries, 25).Error)
			snap, err := newCostSnapshot(t.Context())
			require.NoError(t, err)
			snap.QuotaPerUnit = 100
			snap.Exchange = 1
			f := costFilter{Start: day, End: day + 86399, UserID: 2}
			job := model.CostReport{ID: "private", OwnerID: 3, Status: "running", CreatedAt: common.GetTimestamp() - 3600, ExpiresAt: common.GetTimestamp() + 82800}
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
			require.NoError(t, db.Model(&job).Update("status", "failed").Error)
			assert.Equal(t, false, request(RetryCostReport, 4, "")["success"])
			require.Equal(t, true, request(RetryCostReport, 3, "")["success"])
			require.NoError(t, db.Where("id = ?", job.ID).Take(&job).Error)
			require.Equal(t, "running", job.Status)
			for i := 0; i < 10 && job.Status == "running"; i++ {
				var resumed model.CostReport
				require.NoError(t, db.Where("id = ?", job.ID).Take(&resumed).Error)
				require.NoError(t, advanceCostReport(t.Context(), &resumed, 100))
				job = resumed
			}
			require.Equal(t, "done", job.Status)
			assert.Equal(t, stale.ExpiresAt, job.ExpiresAt)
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
			require.NoError(t, db.Model(&job).Update("expires_at", common.GetTimestamp()).Error)
			assert.Equal(t, false, request(GetCostReport, 3, "")["success"])
			for _, dim := range []string{"user", "csv", "token_csv"} {
				assert.Equal(t, false, request(CostReportRows, 3, "dimension="+dim)["success"])
			}
			active, err := model.GetActiveSystemTask((costRunner{}).Type())
			require.NoError(t, err)
			require.NotNil(t, active)
			claimed, won, err := model.ClaimSystemTask(active.ID, active.Type, "review", common.GetTimestamp()+60)
			require.NoError(t, err)
			require.True(t, won)
			(costRunner{}).Run(t.Context(), claimed, "review")
			for _, table := range []any{&model.CostReport{}, &model.CostReportGroup{}} {
				var left int64
				require.NoError(t, db.Model(table).Count(&left).Error)
				assert.Zero(t, left)
			}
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

func TestCostIntegrity(t *testing.T) {
	db, _ := newAuditTestDatabase(t, "sqlite", "")
	useLogExportDatabases(t, db, db, common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
	require.NoError(t, db.AutoMigrate(&model.ChannelCostRatio{}, &model.Channel{}, &model.Option{}, &model.Task{}, &model.Log{}, &model.CostReport{}, &model.CostReportGroup{}))
	ctx := t.Context()
	day := int64(1704038400)
	a := model.Task{TaskID: "broken", UserId: 2, ChannelId: 8, SubmitTime: day, Quota: 100, Status: model.TaskStatusSuccess, Properties: model.Properties{OriginModelName: "b"}}
	a.PrivateData.TokenId = 4
	require.NoError(t, db.Create(&a).Error)
	f := costFilter{Start: day, End: day + 86399}
	check := func(f costFilter, n, w int, amount string) {
		t.Helper()
		snap, err := newCostSnapshot(ctx)
		require.NoError(t, err)
		var sum costTotals
		for _, row := range costCharges(t, snap, f, 1) {
			sum.Add(row.costTotals)
		}
		assert.Equal(t, n, sum.Count)
		assert.Equal(t, w, sum.Warnings)
		assert.Equal(t, amount, sum.Actual.String())
	}
	check(f, 0, 1, "0")
	for _, amt := range []int{5, 8} {
		require.NoError(t, db.Create(&model.Log{Type: 2, UserId: 2, ChannelId: 7, CreatedAt: day, ModelName: "a", TokenId: 3, Quota: amt, Other: "{}"}).Error)
	}
	check(f, 2, 1, "13")
	onlyBroken := f
	onlyBroken.ChannelID = 8
	check(onlyBroken, 0, 1, "0")
	initial := model.Log{Type: 2, UserId: 2, ChannelId: 8, CreatedAt: day, ModelName: "b", TokenId: 4, Quota: 100, Other: `{"is_task":true,"task_id":"broken","model_price":1}`}
	require.NoError(t, db.Create(&initial).Error)
	check(f, 3, 0, "113")
	check(onlyBroken, 1, 0, "100")
	snap, err := newCostSnapshot(ctx)
	require.NoError(t, err)
	require.NoError(t, db.Delete(&initial).Error)
	rows, _, _, err := computeCostSegment(ctx, snap, f, model.CostCursor{Tasks: true}, 4)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, 1, rows[0].Incomplete)
	require.NoError(t, db.Create(&model.Log{Type: 2, UserId: 2, ChannelId: 8, CreatedAt: day + 3, ModelName: "b", TokenId: 55, Quota: 20, Other: `{"is_task":true,"task_id":"broken","pre_consumed_quota":100,"actual_quota":120}`}).Error)
	for _, scope := range []costFilter{{ChannelID: 7}, {Model: "a"}, {TokenID: 3, UserID: 2}} {
		scope.Start, scope.End = f.Start, f.End
		check(scope, 2, 0, "13")
	}
	check(f, 2, 1, "13")
	f.UserID = 2
	snap, err = newCostSnapshot(ctx)
	require.NoError(t, err)
	j := model.CostReport{ID: "partial", OwnerID: 3, ExpiresAt: common.GetTimestamp() + 600, Status: "running"}
	j.Filter, err = common.Marshal(f)
	require.NoError(t, err)
	j.Snapshot, err = common.Marshal(snap)
	require.NoError(t, err)
	require.NoError(t, db.Create(&j).Error)
	require.NoError(t, advanceCostReport(ctx, &j, 100))
	for _, dim := range []string{"user", "csv", "token_csv"} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest("GET", "/rows?dimension="+dim, nil)
		c.Params = gin.Params{{Key: "id", Value: "partial"}}
		c.Set("id", 3)
		CostReportRows(c)
		if dim == "user" {
			assert.Contains(t, rec.Body.String(), `"incomplete":1`)
		} else {
			assert.Contains(t, rec.Body.String(), `"success":false`)
		}
	}
	require.NoError(t, db.Delete(&a).Error)
	require.NoError(t, db.Create(&model.Log{Type: 2, UserId: 2, ChannelId: 8, CreatedAt: day + 4, ModelName: "b", TokenId: 55, Quota: 5, Other: `{"is_task":true,"task_id":"broken","pre_consumed_quota":120,"actual_quota":125}`}).Error)
	check(f, 2, 1, "13")
	f.ChannelID = 7
	snap, err = newCostSnapshot(ctx)
	require.NoError(t, err)
	_, cursor, done, err := computeCostSegment(ctx, snap, f, model.CostCursor{}, 1)
	require.NoError(t, err)
	require.False(t, done)
	require.NoError(t, db.Where("channel_id = ? AND id > ?", 7, cursor.ID).Delete(&model.Log{}).Error)
	tail, _, _, err := computeCostSegment(ctx, snap, f, cursor, 1)
	require.NoError(t, err)
	require.Len(t, tail, 1)
	require.Equal(t, 1, tail[0].Incomplete)

	// Same name, different accounts. One account changed names between charges.
	for i, uid := range []int{2, 2, 3} {
		require.NoError(t, db.Create(&model.Log{Type: 2, ChannelId: 9, TokenId: 3, UserId: uid, Username: []string{"old", "same", "same"}[i], ModelName: "demo", CreatedAt: day, Quota: []int{5, 8, 7}[i], Other: "{}"}).Error)
	}
	snap, err = newCostSnapshot(ctx)
	require.NoError(t, err)
	f.ChannelID = 9
	f.UserID = 0
	j = model.CostReport{ID: "names", OwnerID: 3, ExpiresAt: common.GetTimestamp() + 600, Status: "running"}
	j.Filter, err = common.Marshal(f)
	require.NoError(t, err)
	j.Snapshot, err = common.Marshal(snap)
	require.NoError(t, err)
	require.NoError(t, db.Create(&j).Error)
	require.NoError(t, advanceCostReport(ctx, &j, 100))
	for _, dim := range []string{"user", "user_day", "csv"} {
		var groups []model.CostReportGroup
		require.NoError(t, db.Where("report_id = ? AND dimension = ?", j.ID, dim).Find(&groups).Error)
		require.Len(t, groups, 2)
		amounts := map[int]string{}
		for _, g := range groups {
			var row costRow
			require.NoError(t, common.Unmarshal(g.Payload, &row))
			amounts[row.UserID] = row.Actual.String()
		}
		require.Equal(t, map[int]string{2: "13", 3: "7"}, amounts)
	}
	f.UserID = 2
	check(f, 2, 0, "13")
}

func TestCostLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("cost load")
	}
	db, _ := newAuditTestDatabase(t, "sqlite", "")
	useLogExportDatabases(t, db, db, common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
	require.NoError(t, db.AutoMigrate(&model.ChannelCostRatio{}, &model.Channel{}, &model.Option{}, &model.Task{}, &model.Log{}, &model.User{}, &model.Token{}, &model.Ability{}, &model.Model{}, &model.Vendor{}, &model.SystemTask{}, &model.SystemTaskLock{}, &model.CostReport{}, &model.CostReportGroup{}))
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	require.NoError(t, db.Exec("WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<5000) INSERT INTO users (id,password,username,aff_code) SELECT i,'disabled','user'||i,'a'||i FROM n").Error)
	require.NoError(t, db.Exec("INSERT INTO channels(id,key,name) SELECT id,'','same' FROM users WHERE id<=500").Error)
	day := int64(1767110400)
	recent := day + 300*86400
	for _, at := range []int64{day, recent} {
		var tasks []model.Task
		var logs []model.Log
		for i := range 1200 {
			id := fmt.Sprintf("%d-%d", at, i)
			tasks = append(tasks, model.Task{TaskID: id, UserId: 2, ChannelId: 1, SubmitTime: at})
			l := model.Log{Type: 2, UserId: 2, ChannelId: 1, TokenId: 1, CreatedAt: at, ModelName: id, Quota: 100, Other: fmt.Sprintf(`{"is_task":true,"task_id":"%s","model_price":1}`, id)}
			logs = append(logs, l)
			l.CreatedAt += 86401
			l.Type = model.LogTypeRefund
			l.Quota = 20
			l.Other = fmt.Sprintf(`{"is_task":true,"task_id":"%s","pre_consumed_quota":100,"actual_quota":80}`, id)
			logs = append(logs, l)
		}
		require.NoError(t, db.CreateInBatches(tasks, 40).Error)
		require.NoError(t, db.CreateInBatches(logs, 25).Error)
	}
	require.NoError(t, db.Exec("INSERT INTO logs(user_id,created_at,type,other) SELECT 2,?,2,'{}' FROM users", day+86400*100).Error)
	sample := func(name string, run func() int) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		base := m.HeapAlloc
		stop := make(chan struct{})
		done := make(chan uint64)
		go func() {
			peak := base
			for {
				runtime.ReadMemStats(&m)
				peak = max(peak, m.HeapAlloc)
				select {
				case <-stop:
					done <- peak
					return
				case <-time.After(time.Millisecond):
				}
			}
		}()
		start := time.Now()
		var peak uint64
		n := func() int {
			defer func() { close(stop); peak = <-done }()
			return run()
		}()
		t.Logf("sample=%s elapsed=%v rows=%d peakKiB=%d", name, time.Since(start), n, (peak-base)/1024)
	}
	sample("options", func() int {
		n := 0
		for _, q := range []string{"kind=users&p=1", "kind=channels&p=1", "user_id=2", "user_id=3"} {
			r := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(r)
			c.Request = httptest.NewRequest("GET", "/options?"+q, nil)
			CostReportOptions(c)
			var res struct {
				Success bool
				Data    struct{ Users, Channels, Items []struct{ ID int } }
			}
			require.NoError(t, common.Unmarshal(r.Body.Bytes(), &res))
			require.True(t, res.Success)
			n += len(res.Data.Users) + len(res.Data.Channels) + len(res.Data.Items)
		}
		assert.Equal(t, 40, n)
		return n
	})
	require.NoError(t, db.Delete(&model.User{}, 102).Error)
	for _, q := range []model.RatioQuery{{View: "users", Keyword: "user102", Limit: 1}, {View: "channels", Keyword: "same", Offset: 101, Limit: 1}} {
		opts, total, err := q.CostObjects(t.Context())
		require.NoError(t, err)
		require.Len(t, opts, 1)
		assert.Equal(t, 102, opts[0].ID)
		assert.Greater(t, total, int64(1))
	}
	for _, at := range []int64{day, recent} {
		f := costFilter{UserID: 2, Start: at, End: at + 86399}
		snap, err := newCostSnapshot(t.Context())
		require.NoError(t, err)
		sample(fmt.Sprint(at), func() int {
			var sum costTotals
			for _, row := range costCharges(t, snap, f, 2048) {
				sum.Add(row.costTotals)
			}
			require.Equal(t, 1200, sum.Count)
			require.Equal(t, "96000", sum.Actual.String())
			return sum.Count
		})
	}
	// Smaller pages force multiple settlement batches for the same window.
	snap, err := newCostSnapshot(t.Context())
	require.NoError(t, err)
	var combined costTotals
	for _, row := range costCharges(t, snap, costFilter{UserID: 2, Start: day, End: day + 86399}, 512) {
		combined.Add(row.costTotals)
	}
	require.Equal(t, 1200, combined.Count)
	require.Equal(t, "96000", combined.Actual.String())
	sample("concurrent", func() int {
		var wg sync.WaitGroup
		for _, owner := range []int{1, 1, 2, 2} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(r)
				c.Set("id", owner)
				c.Request = httptest.NewRequest("POST", "/cost-reports", strings.NewReader(fmt.Sprintf(`{"user_id":2,"start":%d,"end":%d}`, day, day+86399)))
				CreateCostReport(c)
				assert.Contains(t, r.Body.String(), `"success":true`)
			}()
		}
		// A regular filter lookup must still work while reports are being submitted.
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		c.Request = httptest.NewRequest("GET", "/options?kind=channels&p=1", nil)
		CostReportOptions(c)
		assert.Contains(t, r.Body.String(), `"success":true`)
		wg.Wait()
		var n int64
		require.NoError(t, db.Model(&model.CostReport{}).Count(&n).Error)
		assert.EqualValues(t, 2, n)
		return int(n)
	})
	active, err := model.GetActiveSystemTask((costRunner{}).Type())
	require.NoError(t, err)
	require.NotNil(t, active)
	claimed, won, err := model.ClaimSystemTask(active.ID, active.Type, "load", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, won)
	(costRunner{}).Run(t.Context(), claimed, "load")
	var jobs []model.CostReport
	require.NoError(t, db.Order("owner_id").Find(&jobs).Error)
	require.Len(t, jobs, 2)
	for i, job := range jobs {
		require.Equal(t, i+1, job.OwnerID)
		require.Equal(t, "done", job.Status)
		require.Nil(t, job.ActiveKey)
		var total costTotals
		require.NoError(t, common.Unmarshal(job.Summary, &total))
		require.Equal(t, 1200, total.Count)
		require.Equal(t, "96000", total.Actual.String())
		for _, dim := range []string{"csv", "token_csv"} {
			var n int64
			require.NoError(t, db.Model(&model.CostReportGroup{}).Where("report_id = ? AND dimension = ?", job.ID, dim).Count(&n).Error)
			require.EqualValues(t, 1200, n)
		}
	}
}

func verifyFinalSettlement(t *testing.T) {
	ctx := t.Context()
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.CostReport{}, &model.CostReportGroup{}))
	const day int64 = 1735660800
	for i, tc := range []struct {
		name                    string
		status                  model.TaskStatus
		quota                   int
		finish                  int64
		extra, refund, ordinary bool
		want                    string
	}{
		{"missing-last", model.TaskStatusSuccess, 80, day + 3, true, false, false, ""},
		{"missing-only", model.TaskStatusSuccess, 80, day + 3, false, false, false, ""},
		{"complete", model.TaskStatusSuccess, 80, day + 3, true, true, false, "80"},
		{"no-delta", model.TaskStatusSuccess, 100, day + 3, false, false, false, "100"},
		{"running", model.TaskStatusInProgress, 80, 0, false, false, false, "100"},
		{"ordinary", model.TaskStatusFailure, 0, day + 3, false, false, true, "100"},
		{"later", model.TaskStatusSuccess, 80, day + 30, false, true, false, "100"},
		{"late-log", model.TaskStatusSuccess, 80, day + 2, false, true, false, "100"},
		{"zero", model.TaskStatusSuccess, 0, day + 3, false, false, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uid := 100 + i
			task := model.Task{TaskID: tc.name, UserId: uid, ChannelId: 9, SubmitTime: day, FinishTime: tc.finish, Quota: tc.quota, Status: tc.status}
			require.NoError(t, db.Create(&task).Error)
			write := func(at int64, kind, amount int, meta string) {
				l := model.Log{CreatedAt: day + at, Type: kind, UserId: uid, ChannelId: 9, TokenId: 7, ModelName: "fixed", Quota: amount, RequestId: fmt.Sprintf("final-%d-%d", uid, at), Other: fmt.Sprintf(`{"is_task":true,"task_id":"%s"%s}`, tc.name, meta)}
				require.NoError(t, model.LOG_DB.Create(&l).Error)
			}
			write(0, model.LogTypeConsume, 100, `,"model_price":1`)
			before := 100
			if tc.extra {
				write(1, model.LogTypeConsume, 20, `,"pre_consumed_quota":100,"actual_quota":120`)
				before = 120
			}
			if tc.ordinary {
				write(2, model.LogTypeRefund, 100, `,"reason":"ordinary"`)
			}
			if tc.refund {
				at := int64(3)
				if tc.want == "100" {
					at = 30
				}
				write(at, model.LogTypeRefund, before-80, fmt.Sprintf(`,"pre_consumed_quota":%d,"actual_quota":80`, before))
			}
			snap, err := newCostSnapshot(ctx)
			require.NoError(t, err)
			snap.Cutoff = day + 10
			f := costFilter{UserID: uid, Start: day, End: day + 86399}
			var totals costTotals
			for _, r := range costCharges(t, snap, f, 1) {
				totals.Add(r.costTotals)
			}
			if tc.name == "complete" && !common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
				// Remove the final delta after the log pass, before the task pass.
				_, cursor, done, err := computeCostSegment(ctx, snap, f, model.CostCursor{}, 3)
				require.NoError(t, err)
				require.False(t, done)
				require.True(t, cursor.Tasks)
				require.NoError(t, model.LOG_DB.Where("user_id = ? AND type = ?", uid, model.LogTypeRefund).Delete(&model.Log{}).Error)
				tail, _, _, err := computeCostSegment(ctx, snap, f, cursor, 1)
				require.NoError(t, err)
				require.Len(t, tail, 1)
				require.Equal(t, 1, tail[0].Incomplete)
				write(3, model.LogTypeRefund, 40, `,"pre_consumed_quota":120,"actual_quota":80`)
				// Reinserted ID is outside this snapshot even with the original timestamp.
				oldRows := costCharges(t, snap, f, 1)
				require.Len(t, oldRows, 1)
				assert.Equal(t, 1, oldRows[0].Incomplete)
				// A genuine same-second write beyond the ID watermark is a later settlement.
				snap.Cutoff = day + 3
				sameSecond := costCharges(t, snap, f, 1)
				require.Len(t, sameSecond, 1)
				assert.Equal(t, "120", sameSecond[0].Actual.String())
				assert.Zero(t, sameSecond[0].Incomplete)
				fresh, err := newCostSnapshot(ctx)
				require.NoError(t, err)
				restored := costCharges(t, fresh, f, 1)
				require.Len(t, restored, 1)
				assert.Equal(t, "80", restored[0].Actual.String())
			}
			if tc.want != "" {
				assert.Zero(t, totals.Incomplete)
				assert.Equal(t, tc.want, totals.Actual.String())
				return
			}
			assert.Equal(t, 1, totals.Incomplete)
			assert.Zero(t, totals.Count)
			j := model.CostReport{ID: tc.name, OwnerID: 3, ExpiresAt: common.GetTimestamp() + 600, Status: "running"}
			j.Filter, err = common.Marshal(f)
			require.NoError(t, err)
			j.Snapshot, err = common.Marshal(snap)
			require.NoError(t, err)
			require.NoError(t, db.Create(&j).Error)
			require.NoError(t, advanceCostReport(ctx, &j, 100))
			for _, dim := range []string{"csv", "token_csv"} {
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest("GET", "/rows?dimension="+dim, nil)
				c.Params = gin.Params{{Key: "id", Value: j.ID}}
				c.Set("id", 3)
				CostReportRows(c)
				assert.Contains(t, rec.Body.String(), `"success":false`)
			}
		})
	}
}
