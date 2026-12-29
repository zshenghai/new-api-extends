package model

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// SaleCommand appends a version. Zero effective_at means database time; the
// operation hash retains that intent so a retry across seconds is idempotent.
type SaleCommand struct {
	OpeningOnly     bool   `json:"opening_only,omitempty"`
	CancelID        int64  `json:"cancel_id,omitempty"`
	OperationID     string `json:"operation_id"`
	ExpectedVersion int64  `json:"expected_version"`
	UserID          int    `json:"user_id"`
	Group           string `json:"group"`
	Model           string `json:"model"`
	Action          string `json:"action"`
	Ratio           string `json:"ratio"`
	Policy          string `json:"policy"`
	EffectiveAt     int64  `json:"effective_at"`
	EndsAt          int64  `json:"ends_at"`
}

func (cmd SaleCommand) record() (ForkSalePrice, error) {
	row := ForkSalePrice{OperationID: &cmd.OperationID}
	if cmd.OpeningOnly && (cmd.UserID <= 0 || cmd.CancelID != 0) {
		return row, ErrSaleInput
	}
	if cmd.CancelID < 0 || ((cmd.CancelID != 0 || cmd.OpeningOnly) && (cmd.Model == "" || cmd.Action != "clear" || cmd.EffectiveAt != 0)) {
		return row, ErrSaleInput
	}
	if !saleOperationPattern.MatchString(cmd.OperationID) || cmd.ExpectedVersion < 0 || cmd.EffectiveAt < 0 || cmd.EndsAt < 0 || cmd.UserID < 0 {
		return row, ErrSaleInput
	}
	switch {
	case cmd.Model != "":
		if !validSaleName(cmd.Model, 255) || (cmd.UserID > 0) == (cmd.Group != "") || cmd.Policy != "" {
			return row, ErrSaleInput
		}
		row.OriginModelName, row.Action = &cmd.Model, &cmd.Action
		row.ModelKey = new(saleKey(cmd.Model))
		if cmd.UserID > 0 {
			row.RecordKind, row.UserID = saleUserRule, &cmd.UserID
		} else {
			if !validSaleName(cmd.Group, 64) || cmd.Group == "auto" {
				return row, ErrSaleInput
			}
			row.RecordKind, row.GroupName = saleGroupRule, &cmd.Group
		}
		row.ScopeKey = new(saleScope(row.RecordKind, cmd.UserID, cmd.Group))
		switch cmd.Action {
		case "set":
			ratio, err := ParseSaleRatio(cmd.Ratio)
			if err != nil {
				return row, err
			}
			row.RatioScaled = &ratio
			if cmd.EndsAt != 0 {
				row.EndsAt = &cmd.EndsAt
			}
		case "clear":
			if cmd.Ratio != "" || cmd.EndsAt != 0 {
				return row, ErrSaleInput
			}
		default:
			return row, ErrSaleInput
		}
	case cmd.UserID != 0 || cmd.Group != "" || cmd.Ratio != "" || cmd.EndsAt != 0 || cmd.EffectiveAt != 0:
		return row, ErrSaleInput
	case cmd.Action == "" && (cmd.Policy == SaleMinRatio || cmd.Policy == SaleCustomerFirst):
		row.RecordKind, row.Policy = salePolicy, &cmd.Policy
	case cmd.Policy == "" && (cmd.Action == "enable" || cmd.Action == "disable"):
		row.RecordKind, row.Action = saleActivation, &cmd.Action
	default:
		return row, ErrSaleInput
	}
	return row, nil
}

func CheckSaleCustomer(tx *gorm.DB, id, role int) error {
	var user User
	// Preserve the host role boundary even when looking up a former customer's history.
	if err := tx.Select("id", "role").First(&user, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSaleForbidden
		}
		return err
	}
	if role <= user.Role && role != common.RoleRootUser {
		return ErrSaleForbidden
	}
	return nil
}

func saleRuleScope(tx *gorm.DB, row ForkSalePrice) *gorm.DB {
	query := tx.Where("record_kind = ?", row.RecordKind)
	if row.OriginModelName == nil {
		return query
	}
	return query.Where("scope_key = ? AND model_key = ?", *row.ScopeKey, *row.ModelKey)
}

func SaveSaleCommand(ctx context.Context, cmd SaleCommand, operator, role int, validate func(*gorm.DB) error) (ForkSalePrice, error) {
	row, err := cmd.record()
	if err != nil {
		return row, err
	}
	if operator <= 0 || role < common.RoleAdminUser {
		return row, ErrSaleForbidden
	}
	row.OperatorID = &operator
	hash := saleKey(operator, cmd)
	row.CommandHash = &hash
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockSaleState(tx, saleControl); err != nil {
			return err
		}
		if cmd.UserID != 0 {
			if err := CheckSaleCustomer(tx, cmd.UserID, role); err != nil {
				return err
			}
		}
		var replay ForkSalePrice
		if err := tx.Where("operation_id = ?", cmd.OperationID).Limit(1).Find(&replay).Error; err != nil {
			return err
		}
		if replay.ID != 0 {
			if replay.CommandHash == nil || *replay.CommandHash != hash || replay.OperatorID == nil || *replay.OperatorID != operator {
				return ErrSaleConflict
			}
			row = replay
			return nil
		}
		if validate != nil {
			if err := validate(tx); err != nil {
				return err
			}
		}
		var versions []ForkSalePrice
		q := saleRuleScope(tx, row).Order("id DESC")
		if row.OriginModelName == nil {
			q = q.Limit(1)
		}
		if err := q.Find(&versions).Error; err != nil {
			return err
		}
		var latest ForkSalePrice
		for _, version := range versions {
			if row.OriginModelName == nil || *version.OriginModelName == cmd.Model {
				latest = version
				break
			}
		}
		if latest.ID != cmd.ExpectedVersion {
			return ErrSaleConflict
		}
		if row.RecordKind == saleActivation && latest.Action != nil && *latest.Action == cmd.Action {
			return ErrSaleConflict
		}
		now, err := saleDatabaseTime(tx)
		if err != nil {
			return err
		}
		at := cmd.EffectiveAt
		if at == 0 {
			at = now
		}
		if at < now || (row.EndsAt != nil && *row.EndsAt <= at) {
			return ErrSaleInput
		}
		row.CreatedAt, row.EffectiveAt = now, &at
		if cmd.OpeningOnly {
			// Mark an approved customer/model pair without setting a price or changing inheritance.
			var state ForkSalePrice
			if err := tx.Where("record_kind = ?", saleActivation).Where("effective_at <= ?", now).Order("effective_at DESC, id DESC").Limit(1).Find(&state).Error; err != nil {
				return err
			}
			if state.Action != nil && *state.Action == "enable" {
				return ErrSaleConflict
			}
			row.Boundary = new("opening")
			row.RecordKey = saleKey("baseline", cmd.UserID, cmd.Model)
		} else if cmd.CancelID != 0 {
			// An immutable cancellation references one future version. It must never clear the current price.
			target := slices.IndexFunc(versions, func(v ForkSalePrice) bool { return v.ID == cmd.CancelID && *v.OriginModelName == cmd.Model })
			if target < 0 || *versions[target].EffectiveAt <= now || versions[target].SourceID != nil {
				return ErrSaleConflict
			}
			row.SourceID = &cmd.CancelID
			row.Boundary = new("end")
			row.RecordKey = saleKey("cancel", cmd.CancelID)
		} else if row.OriginModelName != nil {
			row.RecordKey = saleKey(row.RecordKind, cmd.UserID, cmd.Group, cmd.Model, at)
			if cmd.Group == SaleDefaultRoute {
				row.RecordKey = saleKey(*row.ScopeKey, cmd.Model, at)
			}
		} else {
			row.RecordKey = saleKey(row.RecordKind, at)
		}
		var duplicate int64
		if err := tx.Model(&ForkSalePrice{}).Where("record_key = ?", row.RecordKey).Count(&duplicate).Error; err != nil {
			return err
		}
		if duplicate != 0 {
			return ErrSaleConflict
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if row.RecordKind == saleActivation && cmd.Action == "enable" {
			// Record the audited cutover population in the same commit. Creation
			// and group changes acquire this same control lock before commit.
			var users []User
			return tx.Select("id", "group").FindInBatches(&users, 200, func(batch *gorm.DB, _ int) error {
				for _, user := range users {
					if err := insertSaleMembership(tx, user.Id, "", user.Group, 0, now, saleKey("opening", row.ID, user.Id)); err != nil {
						return err
					}
				}
				return nil
			}).Error
		}
		return nil
	})
	return row, err
}

func insertSaleMembership(tx *gorm.DB, id int, previous, group string, operator int, at int64, operation string) error {
	if group == "" {
		group = SaleDefaultRoute
	}
	row := ForkSalePrice{RecordKind: saleMembership, RecordKey: saleKey(saleMembership, id, operation), OperationID: &operation,
		UserID: &id, GroupName: &group, ScopeKey: new(saleKey(saleMembership, group)), EffectiveAt: &at, CreatedAt: at}
	if operator == saleDeparture {
		row.Boundary = new("end")
	}
	if previous != "" {
		row.PreviousGroup = &previous
	}
	if operator > 0 {
		row.OperatorID = &operator
	}
	return tx.Create(&row).Error
}

func recordSaleMembership(tx *gorm.DB, id int, previous, group string, operator int) error {
	if DB == nil || saleRuntimeDB.Load() != DB {
		return nil
	}
	if err := lockSaleState(tx, saleControl); err != nil {
		return err
	}
	now, err := saleDatabaseTime(tx)
	if err != nil {
		return err
	}
	var control ForkSalePrice
	if err := tx.Select("state_version").Where("record_key = ?", saleKey(saleControl)).Take(&control).Error; err != nil {
		return err
	}
	return insertSaleMembership(tx, id, previous, group, operator, now, saleKey("membership", id, *control.StateVersion))
}

type SalePolicyExample struct {
	Customers int `json:"customers"`
	Higher    int `json:"higher"`
	Lower     int `json:"lower"`

	Model  string `json:"model"`
	Before int64  `json:"before"`
	After  int64  `json:"after"`
}

func PreviewSalePolicy(ctx context.Context, role int, policy string) (example *SalePolicyExample, err error) {
	if policy != SaleMinRatio && policy != SaleCustomerFirst {
		return nil, ErrSaleInput
	}
	err = withSaleSnapshot(ctx, func(tx *gorm.DB, at int64) error {
		var offset int
		customers := make(map[int]bool)
		for {
			var candidates []ForkSalePrice
			if err := tx.Where("record_kind = ? AND effective_at <= ? AND ratio_scaled IS NOT NULL AND (ends_at IS NULL OR ends_at > ?)", saleUserRule, at, at).
				Where(activeSaleVersions, at, at).Order("id DESC").Offset(offset).Limit(100).Find(&candidates).Error; err != nil {
				return err
			}
			for _, row := range candidates {
				if err := CheckSaleCustomer(tx, *row.UserID, role); err != nil {
					if errors.Is(err, ErrSaleForbidden) {
						continue
					}
					return err
				}
				name := *row.OriginModelName
				quotes, err := readSaleQuotes(tx, *row.UserID, nil, []string{name}, at, true)
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				quote := quotes.Quotes[name]
				if quote.CustomerRuleID != row.ID || quote.CustomerRatio == nil || quote.GroupRatio == nil {
					continue
				}
				next := *quote.CustomerRatio
				if policy == SaleMinRatio {
					next = min(next, *quote.GroupRatio)
				}
				if quote.RatioScaled != next {
					if example == nil {
						example = &SalePolicyExample{Model: name, Before: quote.RatioScaled, After: next}
					}
					if !customers[*row.UserID] {
						customers[*row.UserID] = true
						example.Customers++
					}
					if next > quote.RatioScaled {
						example.Higher++
					} else {
						example.Lower++
					}
				}
			}
			if len(candidates) < 100 {
				return nil
			}
			offset += len(candidates)
		}
	})
	return example, err
}

func PreviewSaleQuotes(ctx context.Context, id, role int, group string, names []string) (quotes SaleQuotes, rules []ForkSalePrice, err error) {
	err = withSaleSnapshot(ctx, func(tx *gorm.DB, at int64) error {
		var scope *string
		if id > 0 {
			if err := CheckSaleCustomer(tx, id, role); err != nil {
				return err
			}
		} else {
			scope = &group
		}
		quotes, err = readSaleQuotes(tx, id, scope, names, at, true)
		if err != nil || len(names) == 0 {
			return err
		}
		if len(names) != 1 || !validSaleName(names[0], 255) {
			return ErrSaleInput
		}
		var rows []ForkSalePrice
		if err := tx.Where("record_kind IN ? AND scope_key IN ? AND model_key = ?", saleRuleKinds, []string{saleScope(saleGroupRule, 0, quotes.Group), saleScope(saleUserRule, id, "")}, saleKey(names[0])).
			Order("id DESC").Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			if *row.OriginModelName == names[0] && ((row.GroupName != nil && *row.GroupName == quotes.Group) || (row.UserID != nil && *row.UserID == id)) {
				rules = append(rules, row)
			}
		}
		return nil
	})
	return quotes, rules, err
}

// PreviewCustomerSaleModels returns one quote per model for the customer's
// available routes, plus previously configured or priced models for traceability.
func PreviewCustomerSaleModels(ctx context.Context, id, role int, usableGroups func(string) []string) (quotes SaleQuotes, routes map[string][]string, err error) {
	routes = make(map[string][]string)
	err = withSaleSnapshot(ctx, func(tx *gorm.DB, at int64) error {
		if err := CheckSaleCustomer(tx, id, role); err != nil {
			return err
		}
		var user User
		if err := tx.Select("group").First(&user, id).Error; err != nil {
			return err
		}
		group := user.Group
		if group == "" {
			group = SaleDefaultRoute
		}
		groups := usableGroups(group)
		var abilities []Ability
		if err := tx.Select("group", "model").Where(map[string]any{"group": groups, "enabled": true}).
			Where("channel_id IN (?)", tx.Model(&Channel{}).Select("id").Where("status = ?", common.ChannelStatusEnabled)).Find(&abilities).Error; err != nil {
			return err
		}
		for _, ability := range abilities {
			// Keep group and model names exact even under case-insensitive collations.
			if !slices.Contains(groups, ability.Group) || slices.Contains(routes[ability.Model], ability.Group) {
				continue
			}
			routes[ability.Model] = append(routes[ability.Model], ability.Group)
		}
		// Digests preserve distinct request names even under case-insensitive collations.
		var recorded []ForkSalePrice
		if err := tx.Select("origin_model_name", "scope_key", "model_key").Distinct().
			Where("user_id = ? AND record_kind IN ?", id, []string{saleUserRule, salePriceChange}).Find(&recorded).Error; err != nil {
			return err
		}
		for _, row := range recorded {
			if _, ok := routes[*row.OriginModelName]; !ok {
				routes[*row.OriginModelName] = nil
			}
		}
		names := make([]string, 0, len(routes))
		for name := range routes {
			names = append(names, name)
		}
		quotes, err = readSaleQuotes(tx, id, &group, names, at, true)
		return err
	})
	return quotes, routes, err
}

func ListSaleChanges(ctx context.Context, userID, role int, name string, start, end int64, offset, limit int) (rows []ForkSalePrice, total, processed int64, err error) {
	if userID <= 0 || (name != "" && !validSaleName(name, 255)) || start < 0 || end < 0 || (end > 0 && end <= start) || offset < 0 || limit < 1 || limit > 100 {
		return nil, 0, 0, ErrSaleInput
	}
	err = withSaleSnapshot(ctx, func(tx *gorm.DB, _ int64) error {
		if err := CheckSaleCustomer(tx.Unscoped(), userID, role); err != nil {
			return err
		}
		cursor, err := readSaleCursor(tx)
		if err != nil {
			return err
		}
		processed = cursor.Through
		q := tx.Model(&ForkSalePrice{}).Where("record_kind = ? AND user_id = ? AND effective_at > ? AND effective_at <= ?", salePriceChange, userID, int64(0), processed)
		if name != "" {
			q = q.Where("scope_key = ? AND origin_model_name = ?", saleKey(salePriceChange, userID, name), name)
		}
		if start > 0 {
			q = q.Where("effective_at >= ?", start)
		}
		if end > 0 {
			q = q.Where("effective_at < ?", end)
		}
		if err := q.Count(&total).Error; err != nil {
			return err
		}
		if err := q.Order("effective_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil || len(rows) == 0 {
			return err
		}
		ids := make([]int64, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, *row.SourceID)
		}
		var sources []ForkSalePrice
		if err := tx.Select("id", "record_kind").Find(&sources, ids).Error; err != nil {
			return err
		}
		kinds := make(map[int64]string, len(sources))
		for _, src := range sources {
			kinds[src.ID] = src.RecordKind
		}
		for i := range rows {
			rows[i].SourceKind = kinds[*rows[i].SourceID]
		}
		return nil
	})
	return rows, total, processed, err
}

func (c SaleCommand) ValidateRuleTarget(tx *gorm.DB) error {
	if c.Model == "" || (c.Action == "clear" && !c.OpeningOnly) {
		return nil
	}
	var abilities []Ability
	if err := tx.Select("model").Where("model = ?", c.Model).Find(&abilities).Error; err != nil {
		return err
	}
	for _, ability := range abilities {
		if ability.Model == c.Model {
			return nil
		}
	}
	var models []Model
	if err := tx.Select("model_name").Where("model_name = ?", c.Model).Find(&models).Error; err != nil {
		return err
	}
	for _, model := range models {
		if model.ModelName == c.Model {
			return nil
		}
	}
	return fmt.Errorf("%w: model does not exist", ErrSaleInput)
}

func (user *User) createWithSaleMembership(tx *gorm.DB) error {
	if err := tx.Create(user).Error; err != nil {
		return err
	}
	return recordSaleMembership(tx, user.Id, "", user.Group, 0)
}

const saleDeparture = -1

func recordSaleDeparture(tx *gorm.DB, id int) error {
	return recordSaleMembership(tx, id, "", "", saleDeparture)
}
