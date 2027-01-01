package model

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
)

// CostBillingModel mirrors the historical evidence accepted for usage exports.
// A mapped task without a billing model cannot be identified from today's mapping.
func CostBillingModel(log *Log) string {
	var meta struct {
		Admin  UsageEvidence `json:"admin_info"`
		Task   bool          `json:"is_task"`
		Mapped bool          `json:"is_model_mapped"`
	}
	_ = common.UnmarshalJsonStr(log.Other, &meta)
	name := meta.Admin.BillingModel
	if name == "" {
		if meta.Task && meta.Mapped {
			return ""
		}
		name = log.ModelName
	}
	if strings.Contains(name, "*") {
		return ""
	}
	return name
}

// Only constant metadata paths are passed here. The other column stores JSON
// as text, including empty strings on legacy logs.
func costJSONText(path string, boolean bool) string {
	switch common.LogDatabaseType() {
	case common.DatabaseTypeClickHouse:
		args := "(other, '" + strings.ReplaceAll(path, ".", "', '") + "')"
		if boolean {
			return "JSONExtractBool" + args
		}
		return "JSONExtractString" + args
	case common.DatabaseTypePostgreSQL:
		field := path[strings.LastIndex(path, ".")+1:]
		return "(CASE WHEN btrim(other) LIKE '{%\"" + field + "\"%}' THEN CAST(other AS json) #>> '{" + strings.ReplaceAll(path, ".", ",") + "}' END)"
	case common.DatabaseTypeMySQL:
		return "(CASE WHEN JSON_VALID(other) THEN JSON_UNQUOTE(JSON_EXTRACT(other, '$." + path + "')) END)"
	default:
		return "(CASE WHEN json_valid(other) THEN json_extract(other, '$." + path + "') END)"
	}
}

func costBillingModelExpr() string {
	truth := "'true'"
	if common.UsingLogDatabase(common.DatabaseTypeSQLite) || common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		truth = "1"
	}
	mappedTask := costJSONText("is_task", true) + " = " + truth + " AND " + costJSONText("is_model_mapped", true) + " = " + truth
	expr := "COALESCE(NULLIF(" + costJSONText("admin_info.billing_model", false) + ", ''), CASE WHEN " + mappedTask + " THEN '' ELSE model_name END)"
	if common.UsingLogDatabase(common.DatabaseTypeMySQL) {
		expr = "BINARY " + expr
	}
	return expr
}

func filterCostBillingModel(tx *gorm.DB, name string) *gorm.DB {
	if strings.Contains(name, "*") {
		return tx.Where("1=0")
	}
	return tx.Where(costBillingModelExpr()+" = ?", name)
}

func filterCostTaskIDs(tx *gorm.DB, ids []string) *gorm.DB {
	return tx.Where(costJSONText("task_id", false)+" IN ?", ids)
}

type CostCursor struct {
	ExpectedAt      int64  `json:"expected_at,omitempty"`
	ExpectedID      int    `json:"expected_id,omitempty"`
	ExpectedRequest string `json:"expected_request,omitempty"`
	At              int64  `json:"at"`
	ID              int    `json:"id"`
	RequestID       string `json:"request_id"`
	Tasks           bool   `json:"tasks"`
	TaskID          int64  `json:"task_id"`
}

type CostSource struct {
	Cutoff    int64
	MaxID     int
	MaxTaskID int64
	Prices    map[string]map[string]any
	Builtins  map[string]string
	SelfUse   bool
	Channels  map[int]string
	Ratios    ChannelCostSnapshot
}

func LoadCostSource(ctx context.Context) (CostSource, error) {
	s := CostSource{Cutoff: common.GetTimestamp(), Channels: map[int]string{}}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// MergeTree has no auto-increment id. Exclude the open second.
		s.Cutoff--
	} else if err := LOG_DB.WithContext(ctx).Model(&Log{}).Select("COALESCE(MAX(id), 0)").Scan(&s.MaxID).Error; err != nil {
		return s, err
	}
	db := DB.WithContext(ctx)
	prices, _, duplicates, err := readModelPricingMaps(db)
	if err != nil {
		return s, err
	}
	if len(duplicates) > 0 {
		return s, errors.New("ambiguous price configuration")
	}
	s.Prices = prices
	s.Builtins = billing_setting.GetBuiltinBillingExprCopy()
	s.SelfUse = operation_setting.SelfUseModeEnabled
	if err = db.Model(&Task{}).Select("COALESCE(MAX(id), 0)").Scan(&s.MaxTaskID).Error; err != nil {
		return s, err
	}
	var channels []struct {
		ID   int
		Name string
	}
	if err = db.Model(&Channel{}).Select("id, name").Find(&channels).Error; err != nil {
		return s, err
	}
	for _, ch := range channels {
		s.Channels[ch.ID] = ch.Name
	}
	s.Ratios, err = LoadChannelCostSnapshot(ctx)
	return s, err
}

func (s *CostSource) UsagePricing() (*UsagePricing, error) {
	// The shared price resolver also uses binary defaults and self-use mode.
	// Fail closed on incompatible restarts instead of mixing pricing versions.
	if s.Prices == nil || s.Ratios == nil || !maps.Equal(s.Builtins, billing_setting.GetBuiltinBillingExprCopy()) || s.SelfUse != operation_setting.SelfUseModeEnabled {
		return nil, errors.New("cost pricing snapshot unavailable")
	}
	return &UsagePricing{prices: s.Prices, cache: make(map[string]PricingValues)}, nil
}

type CostLogFilter struct {
	Start     int64  `json:"start"`
	End       int64  `json:"end"`
	ChannelID int    `json:"channel_id"`
	UserID    int    `json:"user_id"`
	TokenID   int    `json:"token_id"`
	Model     string `json:"model"`
}

type CostTaskKey struct {
	UserID int
	TaskID string
}

func CostTaskOf(log *Log) CostTaskKey {
	var m struct {
		Task bool   `json:"is_task"`
		ID   string `json:"task_id"`
	}
	if common.UnmarshalJsonStr(log.Other, &m) != nil || !m.Task || m.ID == "" || len(m.ID) > 256 || log.UserId <= 0 {
		return CostTaskKey{}
	}
	return CostTaskKey{log.UserId, m.ID}
}

func (s *CostSource) logs(ctx context.Context) *gorm.DB {
	db := LOG_DB.WithContext(ctx).Model(&Log{}).
		Select("id,user_id,created_at,type,username,token_name,model_name,quota,prompt_tokens,completion_tokens,channel_id,token_id,request_id,other").
		Where("created_at <= ? AND type IN ?", s.Cutoff, []int{LogTypeConsume, LogTypeRefund})
	if !common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		db = db.Where("id <= ?", s.MaxID)
	}
	return db
}

// CostLogPage uses the physical log key. ClickHouse assigns synthetic row
// numbers in the normal log viewer, which cannot be persisted as cursors.
func (s *CostSource) CostLogPage(ctx context.Context, f CostLogFilter, after CostCursor, limit int, fn func(*Log) error) (CostCursor, bool, error) {
	db := s.logs(ctx).Where("created_at BETWEEN ? AND ?", f.Start, f.End)
	if f.UserID > 0 {
		db = db.Where("user_id = ?", f.UserID)
	}
	if f.ChannelID > 0 {
		db = db.Where("channel_id = ?", f.ChannelID)
	}
	if f.TokenID > 0 {
		db = db.Where("token_id = ?", f.TokenID)
	}
	if f.TokenID < 0 {
		db = db.Where("token_id <= 0 OR token_id IS NULL")
	}
	click := common.UsingLogDatabase(common.DatabaseTypeClickHouse)
	if click {
		db = db.Where("created_at > ? OR (created_at = ? AND request_id > ?)", after.At, after.At, after.RequestID).Order("created_at, request_id")
	} else {
		db = db.Where("created_at > ? OR (created_at = ? AND id > ?)", after.At, after.At, after.ID).Order("created_at, id")
	}
	next := after
	seen := 0
	err := streamLogs(db.Limit(limit+1), "created_at, id", func(l *Log) error {
		if click && (l.RequestId == "" || next.At == l.CreatedAt && next.RequestID == l.RequestId) {
			return errors.New("ambiguous cost log identity")
		}
		seen++
		if seen > limit {
			// Remember the next synchronous charge so retention between pages cannot silently drop it.
			if l.Type == LogTypeConsume && CostTaskOf(l).TaskID == "" && (f.Model == "" || CostBillingModel(l) == f.Model) {
				next.ExpectedAt, next.ExpectedID, next.ExpectedRequest = l.CreatedAt, l.Id, l.RequestId
			}
			return nil
		}
		next = CostCursor{At: l.CreatedAt, ID: l.Id, RequestID: l.RequestId}
		return fn(l)
	})
	if err != nil {
		return after, false, err
	}
	if seen > limit {
		return next, false, nil
	}
	// A submit can precede its initial log, even across a date boundary.
	// Process tasks by submit time in a separate pass, independent of log DB.
	return CostCursor{Tasks: true}, s.MaxTaskID == 0, nil
}

func (s *CostSource) CostTaskPage(ctx context.Context, f CostLogFilter, after CostCursor, limit int) ([]Task, CostCursor, bool, error) {
	db := DB.WithContext(ctx).Select("id, user_id, task_id, submit_time, finish_time, quota, status, channel_id, properties, private_data").
		Where("id <= ? AND submit_time BETWEEN ? AND ?", s.MaxTaskID, f.Start, min(f.End, s.Cutoff))
	if f.UserID > 0 {
		db = db.Where("user_id = ?", f.UserID)
	}
	var tasks []Task
	err := db.Where("submit_time > ? OR (submit_time = ? AND id > ?)", after.At, after.At, after.TaskID).
		Order("submit_time, id").Limit(limit + 1).Find(&tasks).Error
	if err != nil {
		return nil, after, false, err
	}
	if len(tasks) > limit {
		t := tasks[limit-1]
		return tasks[:limit], CostCursor{At: t.SubmitTime, TaskID: t.ID, Tasks: true}, false, nil
	}
	return tasks, after, true, nil
}

// Match on both the public task ID and its owner. Re-check exact strings in Go
// because MySQL may use a case-insensitive collation.
func (s *CostSource) CostTaskStarts(ctx context.Context, keys []CostTaskKey) (map[CostTaskKey]int64, error) {
	starts := make(map[CostTaskKey]int64)
	for batch := range slices.Chunk(keys, 2048) {
		ids := make([]string, 0, len(batch))
		users := make([]int, 0, len(batch))
		wanted := make(map[CostTaskKey]bool, len(batch))
		for _, k := range batch {
			wanted[k] = true
			ids = append(ids, k.TaskID)
			users = append(users, k.UserID)
		}
		var tasks []Task
		if err := DB.WithContext(ctx).Select("user_id,task_id,submit_time").Where("id <= ? AND task_id IN ? AND user_id IN ? AND submit_time > 0", s.MaxTaskID, ids, users).Find(&tasks).Error; err != nil {
			return nil, err
		}
		for _, task := range tasks {
			key := CostTaskKey{task.UserId, task.TaskID}
			if !wanted[key] {
				continue
			}
			if _, exists := starts[key]; exists {
				return nil, errors.New("ambiguous cost task identity")
			}
			starts[key] = task.SubmitTime
		}
	}
	return starts, nil
}

func (s *CostSource) StreamCostTaskLogs(ctx context.Context, ids []string, users []int, start int64, fn func(*Log) error) error {
	tx := s.logs(ctx).Where("created_at >= ? AND user_id IN ?", start, users)
	return streamCostTaskRows(tx, ids, fn)
}

// Later records may explain a changed task quota but never enter the report.
func (s *CostSource) StreamLaterSettlements(ctx context.Context, ids []string, users []int, fn func(*Log) error) error {
	tx := LOG_DB.WithContext(ctx).Model(&Log{}).Select("id,user_id,created_at,type,quota,request_id,other").
		Where("user_id IN ? AND type IN ?", users, []int{LogTypeConsume, LogTypeRefund})
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		tx = tx.Where("created_at > ?", s.Cutoff)
	} else {
		// A backfilled older log cannot establish when it disappeared from this snapshot.
		tx = tx.Where("created_at > ? OR (created_at = ? AND id > ?)", s.Cutoff, s.Cutoff, s.MaxID)
	}
	return streamCostTaskRows(tx, ids, fn)
}

func streamCostTaskRows(tx *gorm.DB, ids []string, fn func(*Log) error) error {
	tx = filterCostTaskIDs(tx, ids)
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		tx = tx.Order("created_at, request_id")
	}
	return streamLogs(tx, "created_at, id", fn)
}
