package model

import (
	"context"
	"maps"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type saleHistoryCursor struct {
	Through int64 `json:"through"`
	Second  int64 `json:"second"`
	UserID  int   `json:"user_id"`
}

func readSaleCursor(tx *gorm.DB) (saleHistoryCursor, error) {
	var row ForkSalePrice
	var cursor saleHistoryCursor
	if err := tx.Where("record_key = ?", saleKey(saleCursor)).Take(&row).Error; err != nil {
		return cursor, err
	}
	if row.CursorData != nil {
		return cursor, common.UnmarshalJsonStr(*row.CursorData, &cursor)
	}
	return cursor, nil
}

type saleBoundary struct {
	Fact ForkSalePrice
	Kind string
}

// ProcessSaleHistory commits one page. A short writer barrier seals the
// processed seconds; the history transaction locks only the cursor row.
func ProcessSaleHistory(ctx context.Context) (bool, error) {
	// No history or cursor writes are needed before the first activation.
	var activation ForkSalePrice
	if err := DB.WithContext(ctx).Select("id", "action", "effective_at").Where("record_kind = ?", saleActivation).Order("effective_at DESC, id DESC").Limit(1).Find(&activation).Error; err != nil || activation.ID == 0 {
		return false, err
	}
	if activation.Action != nil && *activation.Action == "disable" {
		cursor, err := readSaleCursor(DB.WithContext(ctx))
		if err != nil || cursor.Through >= *activation.EffectiveAt {
			return false, err
		}
	}
	var cutoff int64
	if err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockSaleState(tx, saleControl); err != nil {
			return err
		}
		now, err := saleDatabaseTime(tx)
		cutoff = now - 1
		return err
	}); err != nil {
		return false, err
	}
	return processSaleHistoryPage(ctx, cutoff)
}

func processSaleHistoryPage(ctx context.Context, cutoff int64) (bool, error) {
	more := false
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockSaleState(tx, saleCursor); err != nil {
			return err
		}
		cursor, err := readSaleCursor(tx)
		if err != nil || cursor.Through >= cutoff {
			return err
		}
		if cursor.Second == 0 {
			cursor.Second, err = nextSaleBoundary(tx, cursor.Through, cutoff)
			if err != nil {
				return err
			}
		}
		if cursor.Second == 0 {
			cursor.Through = cutoff
		} else {
			more = true
			if err := replaySaleBoundary(tx, &cursor); err != nil {
				return err
			}
		}
		data, err := common.Marshal(cursor)
		if err != nil {
			return err
		}
		return tx.Model(&ForkSalePrice{}).Where("record_key = ?", saleKey(saleCursor)).UpdateColumn("cursor_data", string(data)).Error
	})
	return more, err
}

var saleStartKinds = []string{saleUserRule, saleGroupRule, salePolicy, saleActivation, saleMembership}
var saleRuleKinds = []string{saleUserRule, saleGroupRule}

func nextSaleBoundary(tx *gorm.DB, after, through int64) (int64, error) {
	var start, end ForkSalePrice
	if err := tx.Select("effective_at").Where("record_kind IN ? AND effective_at > ? AND effective_at <= ?", saleStartKinds, after, through).
		Order("effective_at ASC").Limit(1).Find(&start).Error; err != nil {
		return 0, err
	}
	if err := tx.Select("ends_at").Where("record_kind IN ? AND ends_at > ? AND ends_at <= ?", saleRuleKinds, after, through).
		Order("ends_at ASC").Limit(1).Find(&end).Error; err != nil {
		return 0, err
	}
	if end.EndsAt != nil && (start.EffectiveAt == nil || *end.EndsAt < *start.EffectiveAt) {
		return *end.EndsAt, nil
	}
	if start.EffectiveAt != nil {
		return *start.EffectiveAt, nil
	}
	return 0, nil
}

func replaySaleBoundary(tx *gorm.DB, cursor *saleHistoryCursor) error {
	at := cursor.Second
	state, err := readSaleQuotes(tx, 0, nil, nil, at, false)
	if err != nil {
		return err
	}
	if !state.Enabled {
		*cursor = saleHistoryCursor{Through: at}
		return nil
	}
	opening := *state.Activation.EffectiveAt == at
	var facts []ForkSalePrice
	if !opening {
		if err := tx.Where("(record_kind IN ? AND effective_at = ?) OR (record_kind IN ? AND ends_at = ?)", saleStartKinds, at, saleRuleKinds, at).
			Where("(boundary IS NULL OR record_kind = ?) AND NOT EXISTS (SELECT 1 FROM fork_sale_prices revoked WHERE revoked.record_kind=fork_sale_prices.record_kind AND revoked.scope_key=fork_sale_prices.scope_key AND revoked.model_key=fork_sale_prices.model_key AND revoked.source_id=fork_sale_prices.id)", saleMembership).
			Order("id DESC").Find(&facts).Error; err != nil {
			return err
		}
	}
	var directUsers []int
	var groupScopes []string
	var policyChange bool
	for _, fact := range facts {
		switch fact.RecordKind {
		case saleMembership, saleUserRule:
			directUsers = append(directUsers, *fact.UserID)
		case saleGroupRule:
			groupScopes = append(groupScopes, saleKey(saleMembership, *fact.GroupName))
		case salePolicy:
			policyChange = true
		}
	}
	const pageSize = 100
	var ids []int
	if opening {
		err = tx.Model(&ForkSalePrice{}).Where("record_kind = ? AND effective_at = ? AND user_id > ?", saleMembership, at, cursor.UserID).
			Distinct("user_id").Order("user_id").Limit(pageSize).Pluck("user_id", &ids).Error
	} else {
		q := tx.Model(&ForkSalePrice{}).Where("user_id > ? AND effective_at <= ?", cursor.UserID, at)
		q = q.Where(tx.Where("record_kind = ? AND scope_key IN ?", saleMembership, groupScopes).
			Or("user_id IN ? AND record_kind = ?", directUsers, saleMembership).
			Or("? = ? AND record_kind = ?", policyChange, true, saleUserRule))
		err = q.Distinct("user_id").Order("user_id").Limit(pageSize).Pluck("user_id", &ids).Error
	}
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := replayCustomerSaleBoundary(tx, id, at, opening, state.Activation, facts); err != nil {
			return err
		}
		cursor.UserID = id
	}
	if len(ids) < pageSize {
		*cursor = saleHistoryCursor{Through: at}
	}
	return nil
}

func replayCustomerSaleBoundary(tx *gorm.DB, id int, at int64, opening bool, activation ForkSalePrice, facts []ForkSalePrice) error {
	var before, after ForkSalePrice
	for i, target := range []*ForkSalePrice{&before, &after} {
		if err := tx.Where("record_kind = ? AND user_id = ? AND effective_at <= ?", saleMembership, id, at-1+int64(i)).
			Order("effective_at DESC, id DESC").Limit(1).Find(target).Error; err != nil {
			return err
		}
	}
	if after.GroupName == nil || (after.Boundary != nil && *after.Boundary == "end") {
		return nil
	}
	newGroup := *after.GroupName
	oldGroup := newGroup
	if before.GroupName != nil {
		oldGroup = *before.GroupName
	}
	scopes := []string{saleScope(saleGroupRule, 0, oldGroup), saleScope(saleGroupRule, 0, newGroup), saleScope(saleUserRule, id, "")}
	var policy, membership *ForkSalePrice
	direct := make(map[string]saleBoundary)
	byID := make(map[int64]ForkSalePrice)
	for _, fact := range facts {
		switch fact.RecordKind {
		case salePolicy:
			policy = &fact
		case saleMembership:
			if *fact.UserID == id && fact.ID == after.ID {
				membership = &fact
			}
		case saleUserRule, saleGroupRule:
			if slices.Contains(scopes, *fact.ScopeKey) {
				byID[fact.ID] = fact
				name := *fact.OriginModelName
				if _, found := direct[name]; !found {
					kind := "start"
					if fact.EndsAt != nil && *fact.EndsAt == at {
						kind = "end"
					}
					direct[name] = saleBoundary{fact, kind}
				}
			}
		}
	}
	if before.ID == 0 && membership != nil {
		opening = true
		activation = *membership
	}
	if opening || membership != nil || policy != nil {
		search := scopes
		if !opening && membership == nil {
			search = scopes[2:]
		}
		var names []string
		// Do not SELECT DISTINCT on a potentially case-insensitive MySQL column.
		if err := tx.Model(&ForkSalePrice{}).Where("record_kind IN ? AND scope_key IN ? AND effective_at <= ?", saleRuleKinds, search, at).Where("boundary IS NULL OR boundary = ?", "opening").
			Pluck("origin_model_name", &names).Error; err != nil {
			return err
		}
		for _, name := range names {
			if opening {
				direct[name] = saleBoundary{activation, "opening"}
			} else if _, found := direct[name]; !found {
				source := membership
				if source == nil {
					source = policy
				}
				direct[name] = saleBoundary{*source, "start"}
			}
		}
	}
	names := slices.Sorted(maps.Keys(direct))
	for page := range slices.Chunk(names, 200) {
		var old SaleQuotes
		if !opening {
			previous, err := readSaleQuotes(tx, id, &oldGroup, page, at-1, true)
			if err != nil {
				return err
			}
			old = previous
		}
		current, err := readSaleQuotes(tx, id, &newGroup, page, at, true)
		if err != nil {
			return err
		}
		for _, name := range page {
			previous, next := old.Quotes[name], current.Quotes[name]
			boundary := direct[name]
			// Same-second events can have different operators. Prefer the rule that actually changed the price.
			if !opening {
				if fact, ok := byID[next.MatchedRuleID]; ok && *fact.EffectiveAt == at {
					boundary = saleBoundary{fact, "start"}
				} else if fact, ok := byID[previous.MatchedRuleID]; ok && fact.EndsAt != nil && *fact.EndsAt == at {
					boundary = saleBoundary{fact, "end"}
				} else if membership != nil && oldGroup != newGroup && next.MatchedRuleID == next.GroupRuleID {
					boundary = saleBoundary{*membership, "start"}
				} else if policy != nil && next.CustomerRatio != nil && next.GroupRatio != nil && previous.GroupRuleID == next.GroupRuleID && previous.CustomerRuleID == next.CustomerRuleID {
					boundary = saleBoundary{*policy, "start"}
				}
			}
			var oldRatio *int64
			if !opening {
				if previous.RatioScaled == next.RatioScaled || before.ID == 0 {
					continue
				}
				oldRatio = &previous.RatioScaled
			} else {
				boundary = saleBoundary{activation, "opening"}
			}
			row := ForkSalePrice{RecordKind: salePriceChange, RecordKey: saleKey(salePriceChange, boundary.Fact.ID, boundary.Kind, id, name),
				ScopeKey: new(saleKey(salePriceChange, id, name)), UserID: &id, OriginModelName: &name, RatioScaled: &next.RatioScaled,
				OldRatioScaled: oldRatio, EffectiveAt: &at, CreatedAt: common.GetTimestamp(), SourceID: &boundary.Fact.ID,
				PolicyID: &next.PolicyID, OperatorID: boundary.Fact.OperatorID, Boundary: &boundary.Kind}
			if next.MatchedRuleID > 0 {
				row.MatchedRuleID = &next.MatchedRuleID
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
