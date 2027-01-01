package controller

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Only the wake-up is a generic system task. Never put private filters,
// snapshots or customer data in the shared system task history.
type costRunner struct{}

func init()                                { service.RegisterSystemTaskHandler(costRunner{}) }
func (costRunner) Type() string            { return "extend_cost_reports" }
func (costRunner) NewPayload() any         { return nil }
func (costRunner) Interval() time.Duration { return 15 * time.Second }
func (costRunner) Enabled() bool {
	var id []string
	return model.DB.Model(&model.CostReport{}).Where("status = ? OR expires_at <= ?", "running", common.GetTimestamp()).Limit(1).Pluck("id", &id).RowsAffected > 0
}

func (costRunner) Run(ctx context.Context, task *model.SystemTask, runner string) {
	status := model.SystemTaskStatusSucceeded
	defer func() {
		if err := model.FinishSystemTask(task.TaskID, runner, status, nil, ""); err != nil && ctx.Err() == nil {
			common.SysError("cost runner lease lost")
		}
	}()
	db := model.DB.WithContext(ctx)
	now := common.GetTimestamp()
	var expired []string
	if err := db.Model(&model.CostReport{}).Where("expires_at <= ?", now).Limit(20).Pluck("id", &expired).Error; err != nil {
		status = model.SystemTaskStatusFailed
		return
	}
	for _, id := range expired {
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("id = ?", id).Delete(&model.CostReport{}).Error; err != nil {
				return err
			}
			return tx.Where("report_id = ?", id).Delete(&model.CostReportGroup{}).Error
		}); err != nil {
			status = model.SystemTaskStatusFailed
			return
		}
	}
	for ctx.Err() == nil {
		var job model.CostReport
		err := db.Where("status = ? AND expires_at > ?", "running", common.GetTimestamp()).Order("segments, created_at, id").Take(&job).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return
		}
		if err != nil {
			status = model.SystemTaskStatusFailed
			return
		}
		if err = advanceCostReport(ctx, &job, 2048); err != nil {
			if errors.Is(err, errStaleSegment) {
				continue
			}
			status = model.SystemTaskStatusFailed
			if ctx.Err() == nil {
				common.SysError(fmt.Sprintf("cost segment failed (%T)", err))
				db.Model(&model.CostReport{}).Where("id = ? AND status = ? AND segments = ? AND expires_at > ?", job.ID, "running", job.Segments, common.GetTimestamp()).Updates(map[string]any{"status": "failed", "active_key": nil})
			}
			return
		}
	}
}

var errStaleSegment = errors.New("cost cursor moved")

func advanceCostReport(ctx context.Context, job *model.CostReport, limit int) error {
	var snap costSnapshot
	var cursor model.CostCursor
	var filter costFilter
	var summary costTotals
	for _, part := range []struct {
		data []byte
		dst  any
	}{{job.Snapshot, &snap}, {job.Filter, &filter}, {job.Cursor, &cursor}, {job.Summary, &summary}} {
		if len(part.data) > 0 {
			if err := common.Unmarshal(part.data, part.dst); err != nil {
				return err
			}
		}
	}
	rows, next, done, err := computeCostSegment(ctx, &snap, filter, cursor, limit)
	if err != nil {
		return err
	}
	if !done && next == cursor {
		return errors.New("cost scan made no progress")
	}
	buckets := make(map[string]*costRow)
	kinds := make(map[string]string)
	add := func(kind string, key costKey, totals costTotals) error {
		// A display name is not an account identifier.
		identity := key
		if identity.UserID > 0 {
			identity.Username = ""
		}
		raw, err := common.Marshal(identity)
		if err != nil {
			return err
		}
		bucket := hex.EncodeToString(common.Sha256Raw(append([]byte(kind+"|"), raw...)))
		if buckets[bucket] == nil {
			buckets[bucket] = &costRow{costKey: key}
			kinds[bucket] = kind
		}
		if key.Username != "" && (buckets[bucket].Username == "" || key.Username < buckets[bucket].Username) {
			buckets[bucket].Username = key.Username
		}
		buckets[bucket].Add(totals)
		return nil
	}
	for _, r := range rows {
		summary.Add(r.costTotals)
		if r.Incomplete > 0 {
			continue
		}
		key := r.costKey
		if filter.UserID > 0 {
			if err := add("token_csv", key, r.costTotals); err != nil {
				return err
			}
		}
		key.TokenID = 0
		key.TokenName = ""
		if err := add("csv", key, r.costTotals); err != nil {
			return err
		}
		for _, day := range []string{"", r.Date} {
			suffix := ""
			if day != "" {
				suffix = "_day"
			}
			if err := add("channel"+suffix, costKey{Date: day, ChannelID: r.ChannelID, ChannelName: r.ChannelName}, r.costTotals); err != nil {
				return err
			}
			if err := add("user"+suffix, costKey{Date: day, UserID: r.UserID, Username: r.Username}, r.costTotals); err != nil {
				return err
			}
			if err := add("model"+suffix, costKey{Date: day, Model: r.Model}, r.costTotals); err != nil {
				return err
			}
		}
	}
	cursorData, err := common.Marshal(next)
	if err != nil {
		return err
	}
	summaryData, err := common.Marshal(summary)
	if err != nil {
		return err
	}
	status := "running"
	if done {
		status = "done"
	}
	updates := map[string]any{"cursor": cursorData, "segments": job.Segments + 1, "summary": summaryData, "status": status}
	if done {
		updates["active_key"] = nil
	}
	err = model.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		claim := tx.Model(&model.CostReport{}).Where("id = ? AND status = ? AND segments = ? AND expires_at > ?", job.ID, "running", job.Segments, common.GetTimestamp()).Updates(updates)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return errStaleSegment
		}
		ids := make([]string, 0, len(buckets))
		for key := range buckets {
			ids = append(ids, key)
		}
		for len(ids) > 0 {
			batch := ids[:min(100, len(ids))]
			ids = ids[len(batch):]
			var old []model.CostReportGroup
			if err := tx.Where("report_id = ? AND bucket IN ?", job.ID, batch).Find(&old).Error; err != nil {
				return err
			}
			for _, saved := range old {
				var row costRow
				if err := common.Unmarshal(saved.Payload, &row); err != nil {
					return err
				}
				if row.Username != "" && (buckets[saved.Bucket].Username == "" || row.Username < buckets[saved.Bucket].Username) {
					buckets[saved.Bucket].Username = row.Username
				}
				buckets[saved.Bucket].Add(row.costTotals)
			}
			values := make([]model.CostReportGroup, 0, len(batch))
			for _, key := range batch {
				r := buckets[key]
				payload, err := common.Marshal(r)
				if err != nil {
					return err
				}
				values = append(values, model.CostReportGroup{ReportID: job.ID, Bucket: key, Dimension: kinds[key], Day: r.Date, Payload: payload})
			}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "report_id"}, {Name: "bucket"}}, DoUpdates: clause.AssignmentColumns([]string{"payload"})}).Create(&values).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		job.Segments++
		job.Status = status
		job.Cursor = cursorData
		job.Summary = summaryData
	}
	return err
}
