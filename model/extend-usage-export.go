package model

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/QuantumNous/new-api/common"
)

// UsagePricing belongs to one export. Only materialized changes are authoritative,
// irrespective of which version of the default group rules produced them.
type UsagePricing struct {
	prices  map[string]map[string]any
	cache   map[string]PricingValues
	through int64
	changes map[string][]ForkSalePrice
	stops   []int64
}

func LoadUsagePricing(ctx context.Context, userID int) (*UsagePricing, error) {
	if userID <= 0 {
		return nil, ErrSaleForbidden
	}
	db := DB.WithContext(ctx)
	prices, _, duplicates, err := readModelPricingMaps(db)
	if err != nil {
		return nil, err
	}
	if len(duplicates) > 0 {
		return nil, errors.New("ambiguous price configuration")
	}
	p := &UsagePricing{prices: prices, cache: make(map[string]PricingValues), changes: make(map[string][]ForkSalePrice)}
	cursor, err := readSaleCursor(db)
	if err != nil {
		return nil, err
	}
	p.through = min(cursor.Through, common.GetTimestamp())
	if p.through <= 0 {
		return p, nil
	}
	var events []ForkSalePrice
	err = db.Select("record_kind, origin_model_name, effective_at, ratio_scaled, old_ratio_scaled").
		Where("effective_at <= ? AND ((user_id = ? AND (record_kind = ? OR (record_kind = ? AND boundary = ?))) OR (record_kind = ? AND action = ?))", p.through, userID, salePriceChange, saleMembership, "end", saleActivation, "disable").
		Order("effective_at, id").Limit(100001).Find(&events).Error
	if err != nil {
		return nil, err
	}
	// Never infer intervals from truncated history.
	if len(events) > 100000 {
		return p, nil
	}
	for _, e := range events {
		if e.RecordKind != salePriceChange {
			p.stops = append(p.stops, *e.EffectiveAt)
			continue
		}
		name := *e.OriginModelName
		p.changes[name] = append(p.changes[name], e)
	}
	return p, nil
}

func (p *UsagePricing) Price(name string) PricingValues {
	if v, ok := p.cache[name]; ok {
		return v
	}
	if name == "" || len(p.cache) >= 50000 {
		return nil
	}
	v := effectiveModelPricing(p.prices, name)
	p.cache[name] = v
	return v
}

func (p *UsagePricing) Period(q SaleQuote) (int64, int64) {
	if q.AcceptedAt <= 0 || q.AcceptedAt > p.through {
		return 0, 0
	}
	events := p.changes[q.Model]
	i, _ := slices.BinarySearchFunc(events, q.AcceptedAt+1, func(e ForkSalePrice, at int64) int { return cmp.Compare(*e.EffectiveAt, at) })
	j, _ := slices.BinarySearch(p.stops, q.AcceptedAt+1)
	var from, to int64
	if i > 0 {
		e := events[i-1]
		if j == 0 || p.stops[j-1] < *e.EffectiveAt {
			if *e.RatioScaled != q.RatioScaled {
				return 0, 0
			}
			from = *e.EffectiveAt
		}
	}
	if j < len(p.stops) {
		to = p.stops[j]
	}
	if i < len(events) && (to == 0 || *events[i].EffectiveAt < to) {
		e := events[i]
		if e.OldRatioScaled == nil || *e.OldRatioScaled != q.RatioScaled {
			return from, 0
		}
		to = *e.EffectiveAt
	}
	return from, to
}

// UsageEvidence is never serialized into the user log or export response.
type UsageEvidence struct {
	LocalCount   bool       `json:"local_count_tokens"`
	Quote        *SaleQuote `json:"sale_quote"`
	BillingModel string     `json:"billing_model"`
	Plugin       struct {
		Key string `json:"key"`
	} `json:"task_plugin"`
}

func StreamUsageLogs(ctx context.Context, userID int, filter LogFilter, fn func(*Log, UsageEvidence) error) error {
	if userID <= 0 {
		return ErrSaleForbidden
	}
	tx, err := filter.apply(LOG_DB.WithContext(ctx).Where("logs.user_id = ?", userID))
	if err != nil {
		return err
	}
	return streamLogs(tx, "logs.id desc", func(log *Log) error {
		var meta struct {
			Admin UsageEvidence `json:"admin_info"`
		}
		if common.UnmarshalJsonStr(log.Other, &meta) != nil {
			meta.Admin = UsageEvidence{}
		}
		log.formatForViewer(logOtherVisibilityUser)
		return fn(log, meta.Admin)
	})
}
