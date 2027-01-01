package model

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// The digest avoids case folding and long composite keys on MySQL.
type ChannelCostRatio struct {
	ID          int64  `json:"-" gorm:"primaryKey"`
	ChannelID   int    `json:"-" gorm:"not null;uniqueIndex:uq_eccr_start,priority:1;check:ck_eccr_channel,channel_id > 0"`
	ModelName   string `json:"-" gorm:"size:255;not null"`
	ModelKey    string `json:"-" gorm:"type:char(64);not null;uniqueIndex:uq_eccr_start,priority:2"`
	RatioScaled int64  `json:"ratio_scaled" gorm:"not null;check:ck_eccr_ratio,ratio_scaled BETWEEN 0 AND 1000000000000"`
	EffectiveAt int64  `json:"effective_at" gorm:"not null;uniqueIndex:uq_eccr_start,priority:3;check:ck_eccr_interval,effective_at > 0 AND (ends_at IS NULL OR ends_at > effective_at)"`
	EndsAt      *int64 `json:"ends_at"`
	Version     int64  `json:"-" gorm:"not null"`
	OperatorID  int    `json:"-" gorm:"not null"`
	Remark      string `json:"-" gorm:"size:255;not null"`
	CreatedAt   int64  `json:"-" gorm:"not null;autoCreateTime:false"`
	UpdatedAt   int64  `json:"-" gorm:"not null;autoUpdateTime:false"`
}

func (ChannelCostRatio) TableName() string { return "extend_channel_cost_ratios" }

// A channel's newest audit ID remains its version even after all rules are removed.
type ChannelCostAudit struct {
	ID          int64          `json:"version" gorm:"primaryKey;index:ix_ecca_history,priority:3;index:ix_ecca_version,priority:2"`
	ChannelID   int            `json:"channel_id" gorm:"not null;index:ix_ecca_history,priority:1;index:ix_ecca_version,priority:1"`
	ModelName   string         `json:"model_name" gorm:"size:255;not null"`
	ModelKey    string         `json:"-" gorm:"type:char(64);not null;index:ix_ecca_history,priority:2"`
	OperationID string         `json:"operation_id" gorm:"size:64;not null;uniqueIndex:uq_ecca_operation"`
	CommandHash string         `json:"-" gorm:"type:char(64);not null"`
	OperatorID  int            `json:"operator_id" gorm:"not null"`
	Action      string         `json:"action" gorm:"size:16;not null"`
	Remark      string         `json:"remark" gorm:"size:255;not null"`
	CreatedAt   int64          `json:"created_at" gorm:"not null;autoCreateTime:false"`
	BeforeData  []byte         `json:"-" gorm:"not null"`
	AfterData   []byte         `json:"-" gorm:"not null"`
	Before      []CostInterval `json:"before" gorm:"-"`
	After       []CostInterval `json:"after" gorm:"-"`
}

func (ChannelCostAudit) TableName() string { return "extend_channel_cost_audits" }

func (a *ChannelCostAudit) decodeIntervals() error {
	if err := common.Unmarshal(a.BeforeData, &a.Before); err != nil {
		return err
	}
	return common.Unmarshal(a.AfterData, &a.After)
}

type CostInterval struct {
	Ratio       float64 `json:"ratio"`
	EffectiveAt int64   `json:"effective_at"`
	EndsAt      int64   `json:"ends_at"`
}

func costIntervals(rows []ChannelCostRatio) []CostInterval {
	out := make([]CostInterval, 0, len(rows))
	for _, r := range rows {
		period := CostInterval{Ratio: float64(r.RatioScaled) / float64(SaleRatioOne), EffectiveAt: r.EffectiveAt}
		if r.EndsAt != nil {
			period.EndsAt = *r.EndsAt
		}
		out = append(out, period)
	}
	return out
}

type ChannelCostSnapshot map[int]map[string][]ChannelCostRatio

func LoadChannelCostSnapshot(ctx context.Context) (ChannelCostSnapshot, error) {
	return loadCostRules(DB.WithContext(ctx))
}

func loadCostRules(db *gorm.DB) (ChannelCostSnapshot, error) {
	var rows []ChannelCostRatio
	if err := db.Select("channel_id", "model_name", "model_key", "ratio_scaled", "effective_at", "ends_at").Order("effective_at").Find(&rows).Error; err != nil {
		return nil, err
	}
	snapshot := make(ChannelCostSnapshot)
	for _, r := range rows {
		if snapshot[r.ChannelID] == nil {
			snapshot[r.ChannelID] = make(map[string][]ChannelCostRatio)
		}
		versions := snapshot[r.ChannelID][r.ModelName]
		if len(versions) > 0 {
			end := versions[len(versions)-1].EndsAt
			if end == nil || *end > r.EffectiveAt {
				return nil, errors.New("overlapping channel cost intervals")
			}
		}
		if r.ChannelID <= 0 || r.ModelKey != saleKey(r.ModelName) || r.RatioScaled < 0 || r.RatioScaled > SaleRatioOne ||
			r.EffectiveAt <= 0 || r.EndsAt != nil && *r.EndsAt <= r.EffectiveAt {
			return nil, errors.New("invalid channel cost interval")
		}
		snapshot[r.ChannelID][r.ModelName] = append(versions, r)
	}
	return snapshot, nil
}

// When there is no active rule, i is the index of the next appointment.
func costRuleAt(rows []ChannelCostRatio, at int64) (i int, active bool) {
	i, exact := slices.BinarySearchFunc(rows, at, func(r ChannelCostRatio, t int64) int { return cmp.Compare(r.EffectiveAt, t) })
	if exact {
		return i, true
	}
	if i > 0 && (rows[i-1].EndsAt == nil || *rows[i-1].EndsAt > at) {
		return i - 1, true
	}
	return i, false
}

func (s ChannelCostSnapshot) Lookup(channelID int, name string, at int64) (decimal.Decimal, int64, int64) {
	models := s[channelID][name]
	index, override := costRuleAt(models, at)
	var rule ChannelCostRatio
	if override {
		rule = models[index]
	} else {
		uniform := s[channelID][""]
		i, ok := costRuleAt(uniform, at)
		if !ok {
			return decimal.NewFromInt(1), 0, 0
		}
		rule = uniform[i]
		// An override interrupts inheritance. Keep the two surrounding periods
		// separate even when their channel multiplier is the same.
		if index > 0 {
			rule.EffectiveAt = max(rule.EffectiveAt, *models[index-1].EndsAt)
		}
		if index < len(models) && (rule.EndsAt == nil || models[index].EffectiveAt < *rule.EndsAt) {
			rule.EndsAt = &models[index].EffectiveAt
		}
	}
	var end int64
	if rule.EndsAt != nil {
		end = *rule.EndsAt
	}
	return decimal.New(rule.RatioScaled, -12), rule.EffectiveAt, end
}

type ChannelCostCommand struct {
	ChannelID       int     `json:"channel_id"`
	ModelName       *string `json:"model_name"`
	OperationID     string  `json:"operation_id"`
	ExpectedVersion *int64  `json:"expected_version"`
	Action          string  `json:"action"`
	Ratio           string  `json:"ratio"`
	EffectiveAt     int64   `json:"effective_at"`
	EndsAt          int64   `json:"ends_at"`
	Remark          string  `json:"remark"`
	Preview         bool    `json:"preview"`
}

func (cmd ChannelCostCommand) validate() (int64, error) {
	if cmd.ChannelID <= 0 || cmd.ModelName == nil || *cmd.ModelName != "" && !validSaleName(*cmd.ModelName, 255) ||
		cmd.ExpectedVersion == nil || *cmd.ExpectedVersion < 0 || !saleOperationPattern.MatchString(cmd.OperationID) ||
		cmd.EffectiveAt < 0 || cmd.EffectiveAt > 253402300799 || cmd.EndsAt < 0 || cmd.EndsAt > 253402300799 ||
		!utf8.ValidString(cmd.Remark) || utf8.RuneCountInString(cmd.Remark) > 255 || strings.ContainsRune(cmd.Remark, 0) {
		return 0, ErrSaleInput
	}
	switch cmd.Action {
	case "set", "correct":
		if saleRatioPattern.MatchString(cmd.Ratio) && strings.Trim(cmd.Ratio, "0.") == "" {
			return 0, nil
		}
		return ParseSaleRatio(cmd.Ratio)
	case "clear", "delete":
		if cmd.Ratio == "" {
			return 0, nil
		}
	}
	return 0, ErrSaleInput
}

// Normal changes retire the previous rule. Only corrections preserve its tail.
func (cmd ChannelCostCommand) adjust(rows []ChannelCostRatio, scaled, now int64) ([]ChannelCostRatio, error) {
	start, end := cmd.EffectiveAt, cmd.EndsAt
	if start == 0 {
		start = now
	}
	if end != 0 && end <= start {
		return nil, ErrSaleInput
	}
	correction := cmd.Action == "correct" || cmd.Action == "delete"
	after := make([]ChannelCostRatio, 0, len(rows)+2)
	for _, r := range rows {
		if r.EndsAt != nil && *r.EndsAt <= start || end != 0 && r.EffectiveAt >= end {
			after = append(after, r)
			continue
		}
		// An appointment may only be removed or replaced by targeting it explicitly.
		if r.EffectiveAt > now && r.EffectiveAt >= start && (!correction || r.EffectiveAt != start || (r.EndsAt == nil && end != 0) || (r.EndsAt != nil && end != *r.EndsAt)) {
			return nil, ErrSaleConflict
		}
		if r.EffectiveAt < start {
			left := r
			left.ID = 0
			left.EndsAt = &start
			after = append(after, left)
		}
		if correction && end != 0 && (r.EndsAt == nil || *r.EndsAt > end) {
			r.ID = 0
			r.EffectiveAt = end
			after = append(after, r)
		}
	}
	if cmd.Action == "set" || cmd.Action == "correct" {
		rule := ChannelCostRatio{ChannelID: cmd.ChannelID, ModelName: *cmd.ModelName, ModelKey: saleKey(*cmd.ModelName), EffectiveAt: start, RatioScaled: scaled, CreatedAt: now}
		if end != 0 {
			rule.EndsAt = &end
		}
		after = append(after, rule)
	}
	slices.SortFunc(after, func(a, b ChannelCostRatio) int { return cmp.Compare(a.EffectiveAt, b.EffectiveAt) })
	return after, nil
}

func channelCostVersion(tx *gorm.DB, id int) (int64, error) {
	var latest ChannelCostAudit
	err := tx.Select("id").Where("channel_id = ?", id).Order("id DESC").Limit(1).Find(&latest).Error
	return latest.ID, err
}

// Resolve former models from the original billing evidence before locking the channel.
func validateCostTarget(ctx context.Context, id int, name string) error {
	db := DB.WithContext(ctx)
	var channel Channel
	if err := db.Select("id", "models").First(&channel, id).Error; err != nil {
		return err
	}
	if slices.Contains(channel.GetModels(), name) {
		return nil
	}
	if err := (SaleCommand{Model: name, Action: "set"}).ValidateRuleTarget(db); !errors.Is(err, ErrSaleInput) {
		return err
	}
	var prior ChannelCostAudit
	if err := db.Select("id").Where("channel_id = ? AND model_key = ?", id, saleKey(name)).Limit(1).Find(&prior).Error; err != nil {
		return err
	}
	if prior.ID != 0 {
		return nil
	}
	names, err := usedChannelModels(ctx, id)
	if err != nil {
		return err
	}
	if !names[name] {
		return ErrSaleInput
	}
	return nil
}

func (cmd ChannelCostCommand) Save(ctx context.Context, operator, role int) (audit ChannelCostAudit, err error) {
	if operator <= 0 || role < common.RoleAdminUser {
		return audit, ErrSaleForbidden
	}
	scaled, err := cmd.validate()
	if err != nil {
		return audit, err
	}
	name := *cmd.ModelName
	key := saleKey(name)
	if name != "" {
		if err := validateCostTarget(ctx, cmd.ChannelID, name); err != nil {
			return audit, err
		}
	}
	hash := saleKey(operator, cmd)
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// SQLite must enter the write transaction before reading the initial version.
		if !cmd.Preview && tx.Dialector.Name() == "sqlite" {
			if err := tx.Model(&ChannelCostRatio{}).Where("id = ?", 0).UpdateColumn("version", gorm.Expr("version")).Error; err != nil {
				return err
			}
		}
		var channel Channel
		if err := lockForUpdate(tx).Select("id").First(&channel, cmd.ChannelID).Error; err != nil {
			return err
		}
		if err := tx.Where("operation_id = ?", cmd.OperationID).Limit(1).Find(&audit).Error; err != nil {
			return err
		}
		if audit.ID != 0 {
			if audit.CommandHash != hash || audit.OperatorID != operator {
				return ErrSaleConflict
			}
			return audit.decodeIntervals()
		}
		version, err := channelCostVersion(tx, cmd.ChannelID)
		if err != nil {
			return err
		}
		if version != *cmd.ExpectedVersion {
			return ErrSaleConflict
		}
		now, err := saleDatabaseTime(tx)
		if err != nil {
			return err
		}
		var before []ChannelCostRatio
		if err := tx.Where("channel_id = ? AND model_key = ?", cmd.ChannelID, key).Order("effective_at").Find(&before).Error; err != nil {
			return err
		}
		after, err := cmd.adjust(before, scaled, now)
		if err != nil {
			return err
		}
		audit = ChannelCostAudit{
			ChannelID: cmd.ChannelID, ModelName: name, ModelKey: key,
			OperationID: cmd.OperationID, CommandHash: hash, OperatorID: operator,
			Action: cmd.Action, Remark: cmd.Remark, CreatedAt: now,
			Before: costIntervals(before), After: costIntervals(after),
		}
		if cmd.Preview {
			audit.ID = version
			return nil
		}
		if audit.BeforeData, err = common.Marshal(audit.Before); err != nil {
			return err
		}
		if audit.AfterData, err = common.Marshal(audit.After); err != nil {
			return err
		}
		if err := tx.Create(&audit).Error; err != nil {
			return err
		}

		preserved := make(map[int64]bool)
		var changed []ChannelCostRatio
		for _, row := range after {
			if row.ID != 0 {
				preserved[row.ID] = true
				continue
			}
			row.Version, row.OperatorID, row.Remark, row.UpdatedAt = audit.ID, operator, cmd.Remark, now
			changed = append(changed, row)
		}
		var remove []int64
		for _, row := range before {
			if !preserved[row.ID] {
				remove = append(remove, row.ID)
			}
		}
		for ids := range slices.Chunk(remove, 400) {
			if err := tx.Delete(&ChannelCostRatio{}, ids).Error; err != nil {
				return err
			}
		}
		if len(changed) > 0 {
			return tx.Create(&changed).Error
		}
		return nil
	})
	return audit, err
}

type ChannelCostHistory struct {
	Ratio        float64            `json:"ratio"`
	UniformRatio float64            `json:"uniform_ratio"`
	Version      int64              `json:"version"`
	Intervals    []CostInterval     `json:"intervals"`
	History      []ChannelCostAudit `json:"history"`
}

func ReadChannelCostHistory(ctx context.Context, id int, name string) (out ChannelCostHistory, err error) {
	if id <= 0 || name != "" && !validSaleName(name, 255) {
		return out, ErrSaleInput
	}
	err = withSaleSnapshot(ctx, func(tx *gorm.DB, at int64) error {
		if err := tx.Select("id").First(&Channel{}, id).Error; err != nil {
			return err
		}
		var err error
		out.Version, err = channelCostVersion(tx, id)
		if err != nil {
			return err
		}
		key := saleKey(name)
		snapshot, err := loadCostRules(tx.Where("channel_id = ? AND model_key IN ?", id, []string{key, saleKey("")}))
		if err != nil {
			return err
		}
		out.Intervals = costIntervals(snapshot[id][name])
		current, _, _ := snapshot.Lookup(id, name, at)
		uniform, _, _ := snapshot.Lookup(id, "", at)
		out.Ratio = current.InexactFloat64()
		out.UniformRatio = uniform.InexactFloat64()
		if err := tx.Where("channel_id = ? AND model_key = ?", id, key).Order("id DESC").Find(&out.History).Error; err != nil {
			return err
		}
		for i := range out.History {
			if err := out.History[i].decodeIntervals(); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

func usedChannelModels(ctx context.Context, channelID int) (map[string]bool, error) {
	names := make(map[string]bool)
	var rows []struct{ Name string }
	if err := LOG_DB.WithContext(ctx).Model(&Log{}).Select("DISTINCT "+costBillingModelExpr()+" AS name").
		Where("channel_id = ? AND type = ?", channelID, LogTypeConsume).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if validSaleName(row.Name, 255) && !strings.Contains(row.Name, "*") {
			names[row.Name] = true
		}
	}
	return names, nil
}
