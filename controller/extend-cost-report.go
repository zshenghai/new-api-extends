package controller

import (
	"context"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func costError(c *gin.Context) { common.ApiErrorT(c, "Cost report unavailable") }

func reportForOwner(c *gin.Context) (model.CostReport, error) {
	var job model.CostReport
	db := model.DB.WithContext(c.Request.Context()).Where("owner_id = ? AND expires_at > ?", c.GetInt("id"), common.GetTimestamp())
	if id := c.Param("id"); id != "" {
		db = db.Where("id = ?", id)
	}
	err := db.Order("created_at desc, id desc").Take(&job).Error
	return job, err
}

func sendReport(c *gin.Context, job *model.CostReport) {
	var meta struct {
		Unit   string
		Cutoff int64
	}
	if common.Unmarshal(job.Snapshot, &meta) != nil {
		costError(c)
		return
	}
	common.ApiSuccess(c, gin.H{"id": job.ID, "filter": common.RawMessage(job.Filter), "segments": job.Segments, "status": job.Status, "cutoff": meta.Cutoff, "unit": meta.Unit})
}

func GetCostReport(c *gin.Context) {
	job, err := reportForOwner(c)
	if errors.Is(err, gorm.ErrRecordNotFound) && c.Param("id") == "" {
		common.ApiSuccess(c, nil)
		return
	}
	if err != nil {
		costError(c)
		return
	}
	sendReport(c, &job)
}

func RetryCostReport(c *gin.Context) {
	job, err := reportForOwner(c)
	if err != nil || job.Status != "failed" {
		costError(c)
		return
	}
	res := model.DB.Model(&job).Where("status = ? AND expires_at > ?", "failed", common.GetTimestamp()).Updates(map[string]any{"status": "running", "active_key": costActiveKey(job.OwnerID, job.Filter)})
	if res.Error != nil || res.RowsAffected != 1 {
		costError(c)
		return
	}
	job.Status = "running"
	wakeCostRunner()
	sendReport(c, &job)
}

func wakeCostRunner() {
	if _, _, err := service.EnqueueSystemTask((costRunner{}).Type(), nil); err != nil {
		// The scheduler also recovers committed jobs after a restart.
		common.SysError("could not wake cost report runner")
	}
}

func validCostFilter(ctx context.Context, f costFilter) bool {
	const day = 86400
	if f.Start <= 0 || f.Start > common.GetTimestamp() || f.End < f.Start || f.End-f.Start >= operation_setting.GetLogSetting().MaxRangeSeconds() ||
		f.Start%day != day-beijingOffset || f.End%day != day-beijingOffset-1 || f.ChannelID < 0 || f.UserID < 0 || f.TokenID < -1 || len(f.Model) > 512 || strings.TrimSpace(f.Model) != f.Model {
		return false
	}
	if f.TokenID == 0 {
		return true
	}
	if f.UserID <= 0 {
		return false
	}
	if f.TokenID < 0 {
		return true
	}
	var id []int
	if err := model.DB.WithContext(ctx).Unscoped().Model(&model.Token{}).Where("user_id = ? AND id = ?", f.UserID, f.TokenID).Pluck("id", &id).Error; err != nil {
		return false
	}
	if len(id) > 0 {
		return true
	}
	return model.LOG_DB.WithContext(ctx).Model(&model.Log{}).Where("user_id = ? AND token_id = ?", f.UserID, f.TokenID).Limit(1).Pluck("token_id", &id).Error == nil && len(id) > 0
}

var quickReports = make(chan struct{}, 2)

func costActiveKey(owner int, filter []byte) string {
	return hex.EncodeToString(common.Sha256Raw(append([]byte(strconv.Itoa(owner)+"|"), filter...)))
}
func CreateCostReport(c *gin.Context) {
	ctx := c.Request.Context()
	var f costFilter
	if c.ShouldBindJSON(&f) != nil || !validCostFilter(ctx, f) {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	snap, err := newCostSnapshot(ctx)
	if err != nil {
		costError(c)
		return
	}
	id, err := common.GenerateRandomCharsKey(32)
	if err != nil {
		costError(c)
		return
	}
	now := common.GetTimestamp()
	job := model.CostReport{ID: id, OwnerID: c.GetInt("id"), CreatedAt: now, ExpiresAt: now + 86400, Status: "running"}
	job.Snapshot, err = common.Marshal(snap)
	if err != nil {
		costError(c)
		return
	}
	job.Filter, err = common.Marshal(f)
	if err != nil {
		costError(c)
		return
	}
	key := costActiveKey(job.OwnerID, job.Filter)
	job.ActiveKey = &key
	db := model.DB.WithContext(ctx)
	if err := db.Where("active_key = ? AND expires_at <= ?", key, now).Model(&model.CostReport{}).Update("active_key", nil).Error; err != nil {
		costError(c)
		return
	}
	insert := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&job)
	if insert.Error != nil {
		costError(c)
		return
	}
	if insert.RowsAffected == 0 {
		var existing model.CostReport
		if db.Where("active_key = ? AND owner_id = ? AND expires_at > ? AND status = ?", key, job.OwnerID, now, "running").Take(&existing).Error != nil {
			costError(c)
			return
		}
		sendReport(c, &existing)
		return
	}
	select {
	case quickReports <- struct{}{}:
		defer func() { <-quickReports }()
	default:
		wakeCostRunner()
		sendReport(c, &job)
		return
	}
	// One short attempt; larger windows and timed-out segments continue off the request path.
	quick, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	if err := advanceCostReport(quick, &job, 256); err != nil || job.Status == "running" {
		wakeCostRunner()
	}
	sendReport(c, &job)
}

func costValues(s *costSnapshot, r costRow) gin.H {
	profit := r.Actual.Sub(r.Cost)
	margin := ""
	if !r.Actual.IsZero() {
		margin = profit.Mul(decimal.NewFromInt(100)).DivRound(r.Actual, 6).String()
	}
	return gin.H{"date": r.Date, "channel_id": r.ChannelID, "channel_name": r.ChannelName, "user_id": r.UserID, "username": r.Username, "model": r.Model, "token_id": r.TokenID, "token_name": r.TokenName, "ratio": r.Ratio, "billing_unit": r.BillingUnit, "effective_at": r.EffectiveAt, "ends_at": r.EndsAt, "count": r.Count, "fallback": r.Fallback, "warnings": r.Warnings, "incomplete": r.Incomplete, "input": r.Input, "output": r.Output, "cache_read": r.CacheRead, "cache_write": r.CacheWrite, "quantity": r.Quantity, "list": s.Amount(r.List), "actual": s.Amount(r.Actual), "cost": s.Amount(r.Cost), "profit": s.Amount(profit), "margin": margin}
}

func CostReportRows(c *gin.Context) {
	job, err := reportForOwner(c)
	if err != nil || job.Status != "done" {
		costError(c)
		return
	}
	var snap costSnapshot
	var sum costRow
	var filter costFilter
	if common.Unmarshal(job.Snapshot, &snap) != nil || common.Unmarshal(job.Summary, &sum.costTotals) != nil || common.Unmarshal(job.Filter, &filter) != nil {
		costError(c)
		return
	}
	dim := c.Query("dimension")
	if sum.Incomplete > 0 && (dim == "csv" || dim == "token_csv") {
		costError(c)
		return
	}
	switch dim {
	case "channel", "user", "model":
		if c.Query("daily") == "true" {
			dim += "_day"
		}
	case "token_csv":
		if filter.UserID <= 0 {
			costError(c)
			return
		}
	case "csv":
	default:
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if size < 1 || size > 1000 || page < 1 || page > 10000000 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	q := model.DB.WithContext(c.Request.Context()).Model(&model.CostReportGroup{}).Where("report_id = ? AND dimension = ?", job.ID, dim)
	var total int64
	var groups []model.CostReportGroup
	if q.Count(&total).Error != nil || q.Order("day, id").Offset((page-1)*size).Limit(size).Find(&groups).Error != nil {
		costError(c)
		return
	}
	items := make([]gin.H, 0, len(groups))
	for _, g := range groups {
		var row costRow
		if common.Unmarshal(g.Payload, &row) != nil {
			costError(c)
			return
		}
		items = append(items, costValues(&snap, row))
	}
	common.ApiSuccess(c, gin.H{"items": items, "total": total, "summary": costValues(&snap, sum)})
}

func CostReportOptions(c *gin.Context) {
	type option struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	uid, err := strconv.Atoi(c.DefaultQuery("user_id", "0"))
	if err != nil || uid < 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	models, tokens := []option{}, []option{}
	ctx := c.Request.Context()
	db := model.DB.WithContext(ctx).Unscoped()
	if kind := c.Query("kind"); kind != "" {
		q, ok := ratioQuery(c)
		if !ok {
			return
		}
		q.View = kind
		items, total, err := q.CostObjects(ctx)
		if err != nil {
			costError(c)
			return
		}
		common.ApiSuccess(c, gin.H{"items": items, "total": total})
		return
	}
	if uid > 0 {
		if db.Session(&gorm.Session{}).Model(&model.Token{}).Select("id,name").Where("user_id = ?", uid).Order("id").Find(&tokens).Error != nil {
			costError(c)
			return
		}
	}
	for i, p := range model.GetPricing() {
		models = append(models, option{i + 1, p.ModelName})
	}
	// Add archived identifiers from a completed private result. Opening the
	// filter panel must not trigger an unbounded scan of the shared log store.
	if id := c.Query("job_id"); id != "" {
		var report model.CostReport
		if model.DB.WithContext(ctx).Select("id, filter").Where("id = ? AND owner_id = ? AND status = ? AND expires_at > ?", id, c.GetInt("id"), "done", common.GetTimestamp()).Take(&report).Error != nil {
			costError(c)
			return
		}
		var f costFilter
		if common.Unmarshal(report.Filter, &f) != nil {
			costError(c)
			return
		}
		knownModels := map[string]bool{}
		knownTokens := map[int]bool{}
		for _, opt := range models {
			knownModels[opt.Name] = true
		}
		for _, opt := range tokens {
			knownTokens[opt.ID] = true
		}
		dims := []string{"model"}
		if uid > 0 && f.UserID == uid {
			dims = append(dims, "token_csv")
		}
		var batch []model.CostReportGroup
		err := model.DB.WithContext(ctx).Where("report_id = ? AND dimension IN ?", id, dims).FindInBatches(&batch, 500, func(_ *gorm.DB, _ int) error {
			for _, g := range batch {
				var k costKey
				if err := common.Unmarshal(g.Payload, &k); err != nil {
					return err
				}
				if k.Model != "" && !knownModels[k.Model] {
					models = append(models, option{len(models) + 1, k.Model})
					knownModels[k.Model] = true
				}
				if k.UserID == uid && k.TokenID > 0 && !knownTokens[k.TokenID] {
					tokens = append(tokens, option{k.TokenID, k.TokenName})
					knownTokens[k.TokenID] = true
				}
			}
			return nil
		}).Error
		if err != nil {
			costError(c)
			return
		}
	}
	common.ApiSuccess(c, gin.H{"models": models, "tokens": tokens})
}
