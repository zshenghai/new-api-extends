package model

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	SaleRatioOne      = types.SaleRatioOne
	SaleDefaultRoute  = "default"
	SaleMinRatio      = "min_ratio"
	SaleCustomerFirst = "customer_first"
	saleUserRule      = "user_rule"
	saleGroupRule     = "group_rule"
	salePolicy        = "policy"
	saleActivation    = "activation"
	saleMembership    = "membership"
	salePriceChange   = "price_change"
	saleControl       = "write_control"
	saleCursor        = "history_cursor"
)

var (
	ErrSaleInput         = errors.New("Invalid sales pricing parameters")
	ErrSaleConflict      = errors.New("Sales pricing was changed or the operation ID was reused")
	ErrSaleForbidden     = errors.New("No permission to manage this customer's prices")
	saleRatioPattern     = regexp.MustCompile(`^(0|1)(\.[0-9]{1,12})?$`)
	saleOperationPattern = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	// Bound when the gateway starts serving, including on non-migrating nodes.
	// An unavailable catalog is then an error, not a legacy price.
	saleRuntimeDB atomic.Pointer[gorm.DB]
)

// ForkSalePrice holds immutable pricing facts and two mutable coordination rows.
// Scope digests keep the MySQL indexes below even the 767-byte InnoDB limit.
type ForkSalePrice struct {
	ID              int64   `json:"id" gorm:"primaryKey;index:ix_fsp_user,priority:4;index:ix_fsp_scope,priority:4;index:ix_fsp_start,priority:3;index:ix_fsp_end,priority:3"`
	RecordKind      string  `json:"record_kind" gorm:"size:16;not null;index:ix_fsp_user,priority:1;index:ix_fsp_scope,priority:1;index:ix_fsp_rule,priority:1;index:ix_fsp_start,priority:1;index:ix_fsp_end,priority:1;check:ck_fsp_kind,record_kind IN ('user_rule','group_rule','policy','activation','membership','price_change','write_control','history_cursor')"`
	RecordKey       string  `json:"-" gorm:"type:char(64);not null;uniqueIndex:uq_fsp_record;check:ck_fsp_key,length(record_key) = 64"`
	ScopeKey        *string `json:"-" gorm:"type:char(64);index:ix_fsp_scope,priority:2;index:ix_fsp_rule,priority:2"`
	ModelKey        *string `json:"-" gorm:"type:char(64);index:ix_fsp_rule,priority:3"`
	OperationID     *string `json:"operation_id,omitempty" gorm:"size:64;uniqueIndex:uq_fsp_operation;check:ck_fsp_operation,operation_id IS NULL OR (length(operation_id) BETWEEN 1 AND 64)"`
	CommandHash     *string `json:"-" gorm:"type:char(64)"`
	UserID          *int    `json:"user_id,omitempty" gorm:"index:ix_fsp_user,priority:2;check:ck_fsp_user,user_id IS NULL OR user_id > 0"`
	GroupName       *string `json:"group_name,omitempty" gorm:"size:64;check:ck_fsp_group,group_name IS NULL OR length(group_name) BETWEEN 1 AND 64"`
	PreviousGroup   *string `json:"previous_group,omitempty" gorm:"size:64;check:ck_fsp_prev_group,previous_group IS NULL OR length(previous_group) BETWEEN 1 AND 64"`
	OriginModelName *string `json:"origin_model_name,omitempty" gorm:"size:255;check:ck_fsp_model,origin_model_name IS NULL OR length(origin_model_name) BETWEEN 1 AND 255"`
	Action          *string `json:"action,omitempty" gorm:"size:16;check:ck_fsp_action,action IS NULL OR action IN ('set','clear','enable','disable')"`
	Policy          *string `json:"policy,omitempty" gorm:"size:16;check:ck_fsp_policy,policy IS NULL OR policy IN ('min_ratio','customer_first')"`
	RatioScaled     *int64  `json:"ratio_scaled,omitempty" gorm:"check:ck_fsp_ratio,ratio_scaled IS NULL OR ratio_scaled BETWEEN 1 AND 1000000000000"`
	OldRatioScaled  *int64  `json:"old_ratio_scaled,omitempty" gorm:"check:ck_fsp_old_ratio,old_ratio_scaled IS NULL OR old_ratio_scaled BETWEEN 1 AND 1000000000000"`
	EffectiveAt     *int64  `json:"effective_at,omitempty" gorm:"index:ix_fsp_user,priority:3;index:ix_fsp_scope,priority:3;index:ix_fsp_rule,priority:4;index:ix_fsp_start,priority:2"`
	EndsAt          *int64  `json:"ends_at,omitempty" gorm:"index:ix_fsp_end,priority:2;check:ck_fsp_interval,ends_at IS NULL OR (effective_at IS NOT NULL AND ends_at > effective_at)"`
	CreatedAt       int64   `json:"created_at" gorm:"not null;autoCreateTime:false"`
	OperatorID      *int    `json:"operator_id,omitempty"`
	SourceID        *int64  `json:"source_id,omitempty"`
	SourceKind      string  `json:"source_kind,omitempty" gorm:"-"`
	MatchedRuleID   *int64  `json:"matched_rule_id,omitempty"`
	PolicyID        *int64  `json:"policy_id,omitempty"`
	Boundary        *string `json:"boundary,omitempty" gorm:"size:16;check:ck_fsp_boundary,boundary IS NULL OR boundary IN ('opening','start','end')"`
	StateVersion    *int64  `json:"-" gorm:"check:ck_fsp_state,state_version IS NULL OR state_version >= 0"`
	CursorData      *string `json:"-" gorm:"type:text;check:ck_fsp_shape,(record_kind IN ('write_control','history_cursor') AND state_version IS NOT NULL AND effective_at IS NULL OR record_kind NOT IN ('write_control','history_cursor') AND state_version IS NULL AND effective_at IS NOT NULL) AND (cursor_data IS NULL OR record_kind = 'history_cursor') AND (record_kind NOT IN ('user_rule','group_rule') OR (origin_model_name IS NOT NULL AND scope_key IS NOT NULL AND model_key IS NOT NULL AND operator_id IS NOT NULL AND operation_id IS NOT NULL AND action IS NOT NULL AND ((action = 'set' AND ratio_scaled IS NOT NULL) OR (action = 'clear' AND ratio_scaled IS NULL AND ends_at IS NULL)))) AND (record_kind <> 'user_rule' OR (user_id IS NOT NULL AND group_name IS NULL)) AND (record_kind <> 'group_rule' OR (group_name IS NOT NULL AND user_id IS NULL)) AND (record_kind <> 'policy' OR (policy IS NOT NULL AND operation_id IS NOT NULL)) AND (record_kind <> 'activation' OR (action IS NOT NULL AND action IN ('enable','disable') AND operation_id IS NOT NULL)) AND (record_kind <> 'membership' OR (user_id IS NOT NULL AND group_name IS NOT NULL AND operation_id IS NOT NULL)) AND (record_kind <> 'price_change' OR (user_id IS NOT NULL AND origin_model_name IS NOT NULL AND ratio_scaled IS NOT NULL AND source_id IS NOT NULL AND policy_id IS NOT NULL AND boundary IS NOT NULL AND ((boundary = 'opening' AND old_ratio_scaled IS NULL) OR (boundary <> 'opening' AND old_ratio_scaled IS NOT NULL AND old_ratio_scaled <> ratio_scaled))))"`
}

func (ForkSalePrice) TableName() string { return "fork_sale_prices" }

func BindSalePricingDB() (restore func()) {
	db := DB
	previous := saleRuntimeDB.Swap(db)
	return func() { saleRuntimeDB.CompareAndSwap(db, previous) }
}

func saleKey(parts ...any) string {
	// All parts are JSON scalars or typed commands; JSON framing preserves type and boundaries.
	data, err := common.Marshal(parts)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func ParseSaleRatio(value string) (int64, error) {
	if !saleRatioPattern.MatchString(value) {
		return 0, ErrSaleInput
	}
	whole, fraction, _ := strings.Cut(value, ".")
	scaled, err := strconv.ParseInt(whole+fraction+strings.Repeat("0", 12-len(fraction)), 10, 64)
	if err != nil || scaled <= 0 || scaled > SaleRatioOne {
		return 0, ErrSaleInput
	}
	return scaled, nil
}

func migrateSalePrices(db *gorm.DB) error {
	if err := db.AutoMigrate(&ForkSalePrice{}); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, row := range []ForkSalePrice{
			{RecordKind: saleControl, RecordKey: saleKey(saleControl), StateVersion: new(int64)},
			{RecordKind: saleCursor, RecordKey: saleKey(saleCursor), StateVersion: new(int64)},
			{RecordKind: salePolicy, RecordKey: saleKey(salePolicy, int64(0)), EffectiveAt: new(int64), Policy: new(SaleMinRatio), OperationID: new("init-min-ratio")},
		} {
			row.CreatedAt = common.GetTimestamp()
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func saleDatabaseTime(tx *gorm.DB) (int64, error) {
	query := "SELECT UNIX_TIMESTAMP()"
	switch tx.Dialector.Name() {
	case "postgres":
		query = "SELECT FLOOR(EXTRACT(EPOCH FROM clock_timestamp()))::bigint"
	case "sqlite":
		query = "SELECT CAST(strftime('%s','now') AS INTEGER)"
	}
	var now int64
	err := tx.Raw(query).Scan(&now).Error
	return now, err
}

func lockSaleState(tx *gorm.DB, kind string) error {
	// The update acquires a real write lock even before the first rule is inserted,
	// and makes SQLite start writing before reading a snapshot it cannot upgrade.
	result := tx.Model(&ForkSalePrice{}).Where("record_key = ?", saleKey(kind)).
		UpdateColumn("state_version", gorm.Expr("state_version + 1"))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("missing sales pricing state: %s", kind)
	}
	return nil
}

type SaleQuote = types.SaleQuote

type SaleQuotes struct {
	Enabled      bool                 `json:"enabled"`
	At           int64                `json:"at"`
	NextBoundary int64                `json:"next_boundary,omitempty"`
	Group        string               `json:"group"`
	Policy       ForkSalePrice        `json:"policy"`
	Activation   ForkSalePrice        `json:"activation"`
	Quotes       map[string]SaleQuote `json:"quotes"`
}

func saleScope(kind string, userID int, group string) string {
	// Previously ignored default rules must stay outside pricing and history replay.
	if kind == saleGroupRule && group == SaleDefaultRoute {
		return saleKey(kind, userID, group, "v2")
	}
	return saleKey(kind, userID, group)
}

func activeSaleRatio(row ForkSalePrice, at int64) *int64 {
	if row.EndsAt != nil && *row.EndsAt <= at {
		return nil
	}
	return row.RatioScaled // clear and expired versions never revive earlier rules
}

func selectSaleQuote(modelName string, at int64, activation, policy, group, customer ForkSalePrice) SaleQuote {
	q := SaleQuote{Enabled: activation.Action != nil && *activation.Action == "enable", AcceptedAt: at, Model: modelName,
		RatioScaled: SaleRatioOne, PolicyID: policy.ID, Policy: *policy.Policy,
		GroupRuleID: group.ID, GroupRatio: activeSaleRatio(group, at), CustomerRuleID: customer.ID, CustomerRatio: activeSaleRatio(customer, at)}
	if q.GroupRatio != nil {
		q.RatioScaled, q.MatchedRuleID = *q.GroupRatio, group.ID
	}
	if q.CustomerRatio != nil && (q.GroupRatio == nil || q.Policy == SaleCustomerFirst || *q.CustomerRatio < q.RatioScaled) {
		q.RatioScaled, q.MatchedRuleID = *q.CustomerRatio, customer.ID
	}
	return q
}

// Markers and revoked versions must not hide the preceding active price.
// Future versions are returned to schedule the next refresh.
const activeSaleVersions = `boundary IS NULL
AND NOT EXISTS (SELECT 1 FROM fork_sale_prices revoked
 WHERE revoked.record_kind=fork_sale_prices.record_kind AND revoked.scope_key=fork_sale_prices.scope_key
 AND revoked.model_key=fork_sale_prices.model_key AND revoked.source_id=fork_sale_prices.id)
AND (effective_at > ? OR NOT EXISTS (SELECT 1 FROM fork_sale_prices newer
 WHERE newer.record_kind=fork_sale_prices.record_kind AND newer.scope_key=fork_sale_prices.scope_key
 AND newer.model_key=fork_sale_prices.model_key AND newer.effective_at > fork_sale_prices.effective_at
 AND newer.effective_at <= ? AND newer.boundary IS NULL
 AND NOT EXISTS (SELECT 1 FROM fork_sale_prices revoked WHERE revoked.record_kind=newer.record_kind
 AND revoked.scope_key=newer.scope_key AND revoked.model_key=newer.model_key AND revoked.source_id=newer.id)))`

// readSaleQuotes reads group, policy and rule versions from one database snapshot.
// Passing a historical group bypasses the current user's row for history replay.
func readSaleQuotes(tx *gorm.DB, id int, historicalGroup *string, models []string, at int64, preview bool) (SaleQuotes, error) {
	out := SaleQuotes{At: at, Quotes: make(map[string]SaleQuote, len(models))}
	if err := tx.Where("record_kind = ? AND effective_at <= ?", saleActivation, at).Order("effective_at DESC, id DESC").Limit(1).Find(&out.Activation).Error; err != nil {
		return out, err
	}
	out.Enabled = out.Activation.Action != nil && *out.Activation.Action == "enable"
	if historicalGroup != nil {
		out.Group = *historicalGroup
	}
	if !out.Enabled && !preview {
		return out, nil
	}
	if historicalGroup == nil && id > 0 {
		var user User
		if err := tx.Select("id", "group").First(&user, id).Error; err != nil {
			return out, err
		}
		out.Group = user.Group
		if out.Group == "" {
			out.Group = SaleDefaultRoute
		}
	}
	if err := tx.Where("record_kind = ? AND effective_at <= ?", salePolicy, at).Order("effective_at DESC, id DESC").Limit(1).Find(&out.Policy).Error; err != nil {
		return out, err
	}
	if out.Policy.Policy == nil {
		return out, errors.New("missing sales pricing policy")
	}
	if len(models) == 0 {
		return out, nil
	}
	groupScope, userScope := saleScope(saleGroupRule, 0, out.Group), saleScope(saleUserRule, id, "")
	var rows []ForkSalePrice
	wanted := make(map[string]bool, len(models))
	keys := make([]string, 0, len(models))
	for _, name := range models {
		if !wanted[name] {
			wanted[name] = true
			keys = append(keys, saleKey(name))
		}
	}
	// The index uses exact, short digests regardless of the database collation.
	// Branches retain only the current version and scheduled versions, not years
	// of replaced rules. The earlier version stays replaced even after expiry.
	for page := range slices.Chunk(keys, 400) {
		var batch []ForkSalePrice
		if err := tx.Where("record_kind IN ? AND scope_key IN ? AND model_key IN ?", saleRuleKinds, []string{groupScope, userScope}, page).
			Where(activeSaleVersions, at, at).
			Order("effective_at DESC, id DESC").Find(&batch).Error; err != nil {
			return out, err
		}
		rows = append(rows, batch...)
	}
	groups, customers := map[string]ForkSalePrice{}, map[string]ForkSalePrice{}
	for _, row := range rows {
		name := *row.OriginModelName
		if !wanted[name] {
			continue
		}
		switch row.RecordKind {
		case saleGroupRule:
			if out.Group == "auto" || row.GroupName == nil || *row.GroupName != out.Group {
				continue
			}
		case saleUserRule:
			if row.UserID == nil || *row.UserID != id {
				continue
			}
		}
		if *row.EffectiveAt > at {
			out.noteBoundary(*row.EffectiveAt)
			continue
		}
		byModel := groups
		if row.RecordKind == saleUserRule {
			byModel = customers
		}
		if byModel[name].ID == 0 {
			byModel[name] = row
			if row.EndsAt != nil && *row.EndsAt > at {
				out.noteBoundary(*row.EndsAt)
			}
		}
	}
	for _, name := range models {
		out.Quotes[name] = selectSaleQuote(name, at, out.Activation, out.Policy, groups[name], customers[name])
	}
	return out, nil
}

func (q *SaleQuotes) noteBoundary(at int64) {
	if q.NextBoundary == 0 || at < q.NextBoundary {
		q.NextBoundary = at
	}
}

func withSaleSnapshot(ctx context.Context, run func(*gorm.DB, int64) error) error {
	db := DB.WithContext(ctx)
	var options *sql.TxOptions
	if db.Dialector.Name() != "sqlite" {
		options = &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		now, err := saleDatabaseTime(tx)
		if err != nil {
			return err
		}
		return run(tx, now)
	}, options)
}

func CurrentSaleQuotes(ctx context.Context, id int, models []string) (quotes SaleQuotes, err error) {
	if saleRuntimeDB.Load() != DB || DB == nil {
		return quotes, nil
	}
	err = withSaleSnapshot(ctx, func(tx *gorm.DB, now int64) error {
		quotes, err = readSaleQuotes(tx, id, nil, models, now, false)
		return err
	})
	return quotes, err
}

func SalePricingEnabled(ctx context.Context) (bool, error) {
	if DB == nil || saleRuntimeDB.Load() != DB {
		return false, nil
	}
	var activation ForkSalePrice
	err := DB.WithContext(ctx).Select("action").Where("record_kind = ?", saleActivation).
		Order("effective_at DESC, id DESC").Limit(1).Find(&activation).Error
	return activation.Action != nil && *activation.Action == "enable", err
}

func validSaleName(value string, limit int) bool {
	return value != "" && strings.TrimSpace(value) == value && !strings.ContainsRune(value, 0) &&
		utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}
