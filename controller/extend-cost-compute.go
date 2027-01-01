package controller

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
)

type costFilter = model.CostLogFilter

type costSnapshot struct {
	model.CostSource
	Unit         string
	QuotaPerUnit float64
	Exchange     float64
}

func newCostSnapshot(ctx context.Context) (*costSnapshot, error) {
	s := &costSnapshot{Unit: operation_setting.GetQuotaDisplayType(), QuotaPerUnit: common.QuotaPerUnit, Exchange: operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)}
	if !(s.QuotaPerUnit > 0 && s.QuotaPerUnit <= math.MaxFloat64 && s.Exchange > 0 && s.Exchange <= math.MaxFloat64) {
		return nil, errors.New("invalid cost currency")
	}
	switch s.Unit {
	case operation_setting.QuotaDisplayTypeCustom:
		s.Unit = operation_setting.GetCurrencySymbol()
	case operation_setting.QuotaDisplayTypeTokens:
		s.Unit = operation_setting.QuotaDisplayTypeUSD
	}
	var err error
	s.CostSource, err = model.LoadCostSource(ctx)
	return s, err
}

func (s *costSnapshot) Amount(quota decimal.Decimal) string {
	// Preserve the procurement ratio's twelve fractional places in CSV amounts.
	return quota.Mul(decimal.NewFromFloat(s.Exchange)).DivRound(decimal.NewFromFloat(s.QuotaPerUnit), 28).String()
}

type costKey struct {
	Date        string `json:"date"`
	ChannelID   int    `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	UserID      int    `json:"user_id"`
	Username    string `json:"username"`
	TokenID     int    `json:"token_id"`
	TokenName   string `json:"token_name"`
	Model       string `json:"model"`
	Ratio       string `json:"ratio"`
	EffectiveAt int64  `json:"effective_at"`
	EndsAt      int64  `json:"ends_at"`
	BillingUnit string `json:"billing_unit"`
}

type costTotals struct {
	Count      int              `json:"count"`
	Fallback   int              `json:"fallback"`
	Incomplete int              `json:"incomplete"`
	Warnings   int              `json:"warnings"`
	Input      *int64           `json:"input"`
	Output     *int64           `json:"output"`
	CacheRead  *int64           `json:"cache_read"`
	CacheWrite *int64           `json:"cache_write"`
	Quantity   *decimal.Decimal `json:"quantity"`
	List       decimal.Decimal  `json:"list"`
	Actual     decimal.Decimal  `json:"actual"`
	Cost       decimal.Decimal  `json:"cost"`
}

type costRow struct {
	costKey
	costTotals
}

func (t *costTotals) Add(other costTotals) {
	t.Count += other.Count
	t.Fallback += other.Fallback
	t.Warnings += other.Warnings
	t.Incomplete += other.Incomplete
	t.List = t.List.Add(other.List)
	t.Actual = t.Actual.Add(other.Actual)
	t.Cost = t.Cost.Add(other.Cost)
	// Grouping copies totals by value. Never change a shared input pointer.
	add := func(dst **int64, n *int64) {
		if n != nil {
			value := *n
			if *dst != nil {
				value += **dst
			}
			*dst = &value
		}
	}
	add(&t.Input, other.Input)
	add(&t.Output, other.Output)
	add(&t.CacheRead, other.CacheRead)
	add(&t.CacheWrite, other.CacheWrite)
	if other.Quantity != nil {
		q := *other.Quantity
		if t.Quantity != nil {
			q = q.Add(*t.Quantity)
		}
		t.Quantity = &q
	}
}

type costTask struct {
	finalQuota       *int
	submitted        int64
	evidence         *model.Log
	invalid          bool
	initial, final   *model.Log
	actual, previous int
	warning          bool
}

func (t *costTask) record(l *model.Log) error {
	var m struct {
		Before *int `json:"pre_consumed_quota"`
		After  *int `json:"actual_quota"`
	}
	if common.UnmarshalJsonStr(l.Other, &m) != nil || l.Quota < 0 || l.Quota > math.MaxInt32 {
		return errors.New("invalid task billing log")
	}
	if m.Before == nil && m.After == nil {
		if l.Type == model.LogTypeRefund {
			return nil
		}
		if t.initial != nil {
			return errors.New("ambiguous task charge")
		}
		t.initial, t.actual = l, l.Quota
		return nil
	}
	if m.Before == nil || m.After == nil || *m.Before < 0 || *m.Before > math.MaxInt32 || *m.After < 0 || *m.After > math.MaxInt32 {
		return errors.New("invalid settlement evidence")
	}
	delta := l.Quota
	if l.Type == model.LogTypeRefund {
		delta = -delta
	}
	if *m.After-*m.Before != delta {
		return errors.New("inconsistent task settlement")
	}
	if t.initial == nil {
		return errors.New("missing initial task charge")
	}
	if *m.Before != t.actual {
		if t.final != nil && *m.Before == t.previous && *m.After == t.actual {
			t.warning = true
			return nil
		}
		return errors.New("discontinuous task settlement")
	}
	t.previous, t.actual, t.final = t.actual, *m.After, l
	return nil
}

func matchesCost(f costFilter, l *model.Log) bool {
	return (f.ChannelID == 0 || l.ChannelId == f.ChannelID) && (f.UserID == 0 || l.UserId == f.UserID) && (f.TokenID == 0 || f.TokenID < 0 && l.TokenId <= 0 || f.TokenID == l.TokenId) && (f.Model == "" || f.Model == model.CostBillingModel(l))
}
func (s *costSnapshot) charge(prices *model.UsagePricing, f costFilter, task costTask, groups map[costKey]*costTotals) error {
	l := task.initial
	if l.Quota < 0 || l.Quota > math.MaxInt32 {
		return errors.New("invalid log quota")
	}
	if !matchesCost(f, l) {
		return nil
	}
	name := model.CostBillingModel(l)

	at := task.submitted
	if at == 0 {
		at = l.CreatedAt
	}
	ratio, from, to := s.Ratios.Lookup(l.ChannelId, name, at)
	key := costKey{Date: time.Unix(at, 0).In(usageZone).Format(time.DateOnly), ChannelID: l.ChannelId, ChannelName: s.Channels[l.ChannelId], UserID: l.UserId, Username: l.Username, Model: name, Ratio: ratio.String(), EffectiveAt: from, EndsAt: to}
	if l.TokenId > 0 {
		key.TokenID, key.TokenName = l.TokenId, l.TokenName
	}
	var meta struct {
		Admin model.UsageEvidence `json:"admin_info"`
	}
	_ = common.UnmarshalJsonStr(l.Other, &meta)
	meta.Admin.BillingModel = name
	amount := decimal.NewFromInt(int64(task.actual))
	totals := costTotals{Count: 1, Actual: amount}
	facts := l
	if task.final != nil {
		facts = task.final
	}
	var other map[string]any
	malformed := facts.Other != "" && common.UnmarshalJsonStr(facts.Other, &other) != nil
	// A historical per-request charge has a known quantity even when no
	// settlement was emitted. Submission usage facts may still be estimates.
	oldPrice, perCall := other["model_price"].(float64)
	perCall = perCall && oldPrice > 0 && other["usage_facts"] == nil && other["image_count"] == nil && other["billing_mode"] == nil
	async := other["is_task"] == true && other["task_sync"] != true && task.final == nil && !perCall
	if task.warning || malformed || name == "" || l.ChannelId <= 0 || l.UserId <= 0 || async || l.TokenId <= 0 {
		totals.Warnings++
	}
	var price int
	var priced bool
	if !malformed && name != "" && !async {
		price, priced = currentUsageQuota(prices, s.QuotaPerUnit, facts, meta.Admin, other)
	}
	if priced {
		totals.List = decimal.NewFromInt(int64(price))
	} else {
		totals.Fallback = 1
		totals.List = amount
	}
	totals.Cost = totals.List.Mul(ratio)
	unit, q := billedUsage(facts, other, meta.Admin.LocalCount, task.final != nil || perCall)
	key.BillingUnit = unit
	if unit != "" {
		totals.Quantity = &q
	}
	if other["is_task"] != true || facts.PromptTokens != 0 || facts.CompletionTokens != 0 {
		addUsage(&totals.Input, float64(facts.PromptTokens))
		addUsage(&totals.Output, float64(facts.CompletionTokens))
	}
	addUsage(&totals.CacheRead, other["cache_tokens"])
	switch {
	case other["cache_write_tokens"] != nil:
		addUsage(&totals.CacheWrite, other["cache_write_tokens"])
	case other["cache_creation_tokens"] != nil:
		addUsage(&totals.CacheWrite, other["cache_creation_tokens"])
	default:
		for _, k := range []string{"cache_creation_tokens_5m", "cache_creation_tokens_1h", "cache_creation_tokens_12h"} {
			addUsage(&totals.CacheWrite, other[k])
		}
	}
	if groups[key] == nil {
		groups[key] = &totals
	} else {
		groups[key].Add(totals)
	}
	return nil
}

func computeCostSegment(ctx context.Context, s *costSnapshot, f costFilter, after model.CostCursor, limit int) ([]costRow, model.CostCursor, bool, error) {
	if limit <= 0 || s == nil {
		return nil, after, false, errors.New("invalid cost segment")
	}
	prices, err := s.UsagePricing()
	if err != nil {
		return nil, after, false, err
	}
	groups := make(map[costKey]*costTotals)
	tasks := make(map[model.CostTaskKey]*costTask)
	candidates := make(map[model.CostCursor]bool)
	var next model.CostCursor
	var done bool
	remaining := limit
	missing := 0
	if after.Tasks {
		var page []model.Task
		page, next, done, err = s.CostTaskPage(ctx, f, after, limit)
		if err != nil {
			return nil, after, false, err
		}
		for _, t := range page {
			task := &costTask{submitted: t.SubmitTime}
			if t.Status == model.TaskStatusSuccess && t.FinishTime <= s.Cutoff {
				task.finalQuota = new(t.Quota)
			}
			if t.Quota > 0 || t.Status == model.TaskStatusSuccess {
				task.evidence = &model.Log{ChannelId: t.ChannelId, UserId: t.UserId, TokenId: t.PrivateData.TokenId, ModelName: t.Properties.OriginModelName}
			}
			if t.TaskID == "" || t.UserId <= 0 {
				if task.evidence != nil && matchesCost(f, task.evidence) {
					missing++
				}
				continue
			}
			tasks[model.CostTaskKey{UserID: t.UserId, TaskID: t.TaskID}] = task
		}
	} else {
		expected := after.ExpectedAt != 0
		next, done, err = s.CostLogPage(ctx, f, after, limit, func(l *model.Log) error {
			if remaining == limit && expected && after.ExpectedAt == l.CreatedAt && after.ExpectedID == l.Id && after.ExpectedRequest == l.RequestId {
				expected = false
			}
			remaining--
			if key := model.CostTaskOf(l); key.TaskID != "" {
				tasks[key] = &costTask{}
				candidates[model.CostCursor{At: l.CreatedAt, ID: l.Id, RequestID: l.RequestId}] = true
				return nil
			}
			var m struct {
				Task   bool `json:"is_task"`
				Before any  `json:"pre_consumed_quota"`
				After  any  `json:"actual_quota"`
			}
			_ = common.UnmarshalJsonStr(l.Other, &m)
			if m.Before != nil || m.After != nil {
				if matchesCost(f, l) {
					missing++
				}
				return nil
			}
			if l.Type == model.LogTypeRefund {
				return nil
			}
			return s.charge(prices, f, costTask{initial: l, actual: l.Quota, warning: m.Task}, groups)
		})
		if err != nil {
			return nil, after, false, err
		}
		if expected {
			missing++
		}
	}
	starts, err := s.CostTaskStarts(ctx, slices.Collect(maps.Keys(tasks)))
	if err != nil {
		return nil, after, false, err
	}
	// Tasks without a table row are anchored exclusively by their initial log.
	// Known tasks are handled once in the submit-time pass, including late logs.
	if !after.Tasks {
		maps.DeleteFunc(tasks, func(key model.CostTaskKey, _ *costTask) bool { return starts[key] > 0 })
	}
	start := int64(0)
	// One task scan per segment. Supported SQLite builds allow 32766 variables.
	if after.Tasks && len(tasks) > 0 {
		start = math.MaxInt64
		for _, task := range tasks {
			start = min(start, task.submitted)
		}
	}
	for batch := range slices.Chunk(slices.Collect(maps.Keys(tasks)), 2048) {
		selected := make(map[model.CostTaskKey]*costTask, len(batch))
		users := make([]int, 0, len(batch))
		names := make([]string, 0, len(batch))
		for _, key := range batch {
			selected[key] = tasks[key]
			users = append(users, key.UserID)
			names = append(names, key.TaskID)
		}
		err = s.StreamCostTaskLogs(ctx, names, users, start, func(l *model.Log) error {
			if t := selected[model.CostTaskOf(l)]; t != nil {
				if err := t.record(l); err != nil {
					t.invalid = true
					if t.evidence == nil && (after.Tasks || l.CreatedAt >= f.Start && l.CreatedAt <= f.End && matchesCost(f, l)) {
						t.evidence = l
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, after, false, err
		}
		// Check a copy so post-cutoff settlements cannot change the frozen amounts or usage.
		later := make(map[model.CostTaskKey]*costTask)
		names, users = names[:0], users[:0]
		for key, t := range selected {
			if t.finalQuota == nil || t.initial == nil || t.invalid || t.actual == *t.finalQuota || !matchesCost(f, t.initial) {
				continue
			}
			copyTask := *t
			later[key] = &copyTask
			names = append(names, key.TaskID)
			users = append(users, key.UserID)
		}
		if len(later) > 0 {
			err = s.StreamLaterSettlements(ctx, names, users, func(l *model.Log) error {
				if t := later[model.CostTaskOf(l)]; t != nil && t.record(l) != nil {
					t.invalid = true
				}
				return nil
			})
			if err != nil {
				return nil, after, false, err
			}
			for key, t := range later {
				selected[key].invalid = t.invalid || t.actual != *t.finalQuota
			}
		}
	}
	for _, task := range tasks {
		l := task.initial
		if l == nil {
			if e := task.evidence; e != nil && matchesCost(f, e) && (after.Tasks || candidates[model.CostCursor{At: e.CreatedAt, ID: e.Id, RequestID: e.RequestId}]) {
				missing++
			}
			continue
		}
		if !after.Tasks && !candidates[model.CostCursor{At: l.CreatedAt, ID: l.Id, RequestID: l.RequestId}] {
			continue
		}
		if task.invalid {
			if matchesCost(f, l) {
				missing++
			}
			continue
		}
		if err = s.charge(prices, f, *task, groups); err != nil {
			return nil, after, false, err
		}
	}
	rows := make([]costRow, 0, len(groups))
	if missing > 0 {
		rows = append(rows, costRow{costTotals: costTotals{Incomplete: missing, Warnings: missing}})
	}
	for key, t := range groups {
		rows = append(rows, costRow{key, *t})
	}
	// The final log page can also cover a small task page in the same request.
	if !after.Tasks && next.Tasks && !done && remaining > 0 {
		tail, cursor, complete, err := computeCostSegment(ctx, s, f, next, remaining)
		if err != nil {
			return nil, after, false, err
		}
		return append(rows, tail...), cursor, complete, nil
	}
	return rows, next, done, ctx.Err()
}
