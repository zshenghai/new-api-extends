package controller

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

const beijingOffset = 8 * 60 * 60

var usageZone = time.FixedZone("Asia/Shanghai", beijingOffset)

type usageKey struct {
	BillingUnit string      `json:"billing_unit"`
	Period      usagePeriod `json:"-"`
	Date        string      `json:"date"`
	Token       string      `json:"token,omitempty"`
	Model       string      `json:"model,omitempty"`
}

type usageRow struct {
	Ratio        string `json:"ratio,omitempty"`
	From         string `json:"valid_from,omitempty"`
	To           string `json:"valid_to,omitempty"`
	ListAmount   string `json:"list_amount,omitempty"`
	listQuota    int64
	missingPrice bool
	hasPeriod    bool
	unknownRatio bool

	usageKey
	Count        int              `json:"count"`
	Input        *int64           `json:"input"`
	Output       *int64           `json:"output"`
	CacheRead    *int64           `json:"cache_read"`
	CacheWrite   *int64           `json:"cache_write"`
	Quantity     *decimal.Decimal `json:"quantity"`
	Charge       int64            `json:"charge,string"`
	Refund       int64            `json:"refund,string"`
	Net          int64            `json:"net,string"`
	ChargeAmount string           `json:"charge_amount"`
	RefundAmount string           `json:"refund_amount"`
	NetAmount    string           `json:"net_amount"`
}

func addUsage(total **int64, value any) {
	n, ok := value.(float64)
	if !ok || n < 0 || n > math.MaxInt32 || math.Trunc(n) != n {
		return
	}
	mergeUsage(total, new(int64(n)))
}

func mergeUsage(total **int64, value *int64) {
	if value == nil {
		return
	}
	if *total == nil {
		*total = new(int64)
	}
	**total += *value
}

// Only use historical billing evidence. An asynchronous submission can
// contain estimates even when no adjustment was logged in this window.
func billedUsage(log *model.Log, other map[string]any, local, delta bool) (string, decimal.Decimal) {
	task := other["is_task"] == true
	if task && !delta && other["task_sync"] != true {
		return "", decimal.Zero
	}
	encoded, _ := other["expr_b64"].(string)
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || (encoded == "" && other["billing_mode"] == "tiered_expr") {
		return "", decimal.Zero
	}
	expr := string(raw)
	facts, _ := other["usage_facts"].(map[string]any)
	if task && len(facts) > 0 {
		keys := billingexpr.UsedUsageKeys(expr)
		if expr != "" && len(keys) == 0 {
			return "", decimal.Zero
		}
		var unit string
		var amount float64
		// Legacy settlements can carry a single explicit quantity without a rule.
		if expr == "" {
			keys = map[string]bool{}
			for k := range facts {
				keys[k] = true
			}
		}
		for k := range keys {
			v, ok := facts[k].(float64)
			switch k {
			case "input_images":
				// Reference inputs never contribute to generated image counts.
				continue
			case "images_up_to_1_5k", "images_above_1_5k":
				if !ok || v < 0 || math.Trunc(v) != v || (unit != "" && unit != "image") {
					return "", decimal.Zero
				}
				unit = "image"
				amount += v
			case "image_count", "seconds", "tokens", "units", "characters":
				if !ok || unit != "" {
					return "", decimal.Zero
				}
				unit = k
				amount = v
			default:
				// Enum conditions do not add a quantity. Unknown numeric terms
				// cannot be combined safely.
				switch facts[k].(type) {
				case string, bool:
				default:
					if !ok || v != 0 {
						return "", decimal.Zero
					}
				}
			}
		}
		if amount <= 0 || amount > math.MaxInt32 {
			return "", decimal.Zero
		}
		switch unit {
		case "image", "image_count":
			if amount > dto.MaxImageN || math.Trunc(amount) != amount {
				return "", decimal.Zero
			}
			unit = "image"
		case "seconds":
			if amount > relaycommon.MaxTaskDurationSeconds {
				return "", decimal.Zero
			}
		case "tokens", "characters":
			if math.Trunc(amount) != amount {
				return "", decimal.Zero
			}
		case "units":
		default:
			return "", decimal.Zero
		}
		return unit, decimal.NewFromFloat(amount)
	}
	billing, _ := other["billing_unit"].(string)
	var vars map[string]bool
	if expr != "" {
		vars = billingexpr.UsedVars(expr)
	}
	if expr != "" && (vars == nil || vars["u"] || (billing == "" && vars["fixed"])) {
		return "", decimal.Zero
	}
	price, fixed := other["model_price"].(float64)
	if billing == "request" || (billing == "" && expr == "" && fixed && price > 0) {
		if expr != "" && !vars["image_count"] {
			return "request", decimal.NewFromInt(1)
		}
		if other["image_count"] == nil && expr == "" {
			return "request", decimal.NewFromInt(1)
		}
	}
	if billing != "token" && (other["image_count"] != nil || vars["image_count"]) {
		if n, ok := usageQuantity(other["image_count"]); ok && n > 0 && n <= dto.MaxImageN {
			return "image", decimal.NewFromInt(int64(n))
		}
		return "", decimal.Zero
	}
	if task || local || (billing != "" && billing != "token") || log.PromptTokens < 0 || log.CompletionTokens < 0 || log.PromptTokens > math.MaxInt32 || log.CompletionTokens > math.MaxInt32 {
		return "", decimal.Zero
	}
	n := int64(log.PromptTokens) + int64(log.CompletionTokens)
	if n <= 0 {
		return "", decimal.Zero
	}
	return "tokens", decimal.NewFromInt(n)
}

type usageEntry struct {
	key                        usageKey
	period                     usagePeriod
	charge, refund             int64
	initial                    bool
	input, output, read, write *int64
	quantity                   decimal.Decimal
	price                      int
	priced                     bool
}

type usageTask struct {
	initial    *usageEntry
	settlement *usageEntry
}

type usagePosting struct {
	id            string
	kind, quota   int
	delta         bool
	before, after float64
}

func exportCustomerUsage(c *gin.Context, userID int, dimension string, filter model.LogFilter) {
	c.Header("Cache-Control", "no-store")
	start, end := filter.StartTimestamp, filter.EndTimestamp
	byToken := dimension == "date_token" || dimension == "date_token_model"
	byModel := dimension == "date_model" || dimension == "date_token_model"
	const daySeconds = 24 * 60 * 60

	if userID <= 0 || c.Query("start_timestamp") == "" || (dimension != "date" && !byModel && !byToken) ||
		start <= 0 || end < start || start > common.GetTimestamp() ||
		start%daySeconds != daySeconds-beijingOffset || end%daySeconds != daySeconds-beijingOffset-1 ||
		end-start >= operation_setting.GetLogSetting().MaxRangeSeconds() {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	rows := map[usageKey]*usageRow{}
	tasks := map[string]*usageTask{}
	seen := map[usagePosting]bool{}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	tooLarge := errors.New("usage export limit")
	scanned := 0
	window := model.LogFilter{StartTimestamp: start, EndTimestamp: end}
	quotaPerUnit := common.QuotaPerUnit
	exchange := operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)
	unit := operation_setting.GetQuotaDisplayType()
	if unit == operation_setting.QuotaDisplayTypeCustom {
		unit = operation_setting.GetCurrencySymbol()
	} else if unit == operation_setting.QuotaDisplayTypeTokens {
		unit = operation_setting.QuotaDisplayTypeUSD
	}
	prices, err := model.LoadUsagePricing(ctx, userID)
	if err != nil || !(quotaPerUnit > 0 && quotaPerUnit <= math.MaxFloat64 && exchange > 0 && exchange <= math.MaxFloat64) {
		common.ApiErrorT(c, "Failed to export logs")
		return
	}
	add := func(entry *usageEntry) error {
		key, period := entry.key, entry.period
		row := rows[key]
		if row == nil {
			if len(rows) >= 50000 || len(key.Model)+len(key.Token) > 1024 {
				return tooLarge
			}
			row = &usageRow{usageKey: key}
			rows[key] = row
		}
		if !row.hasPeriod {
			row.hasPeriod = true
			row.From, row.To = period.From, period.To
		} else if row.From != period.From || row.To != period.To {
			row.From, row.To = "", ""
		}
		if period.Ratio == "" {
			row.unknownRatio = true
		} else if row.Ratio == "" {
			row.Ratio = period.Ratio
		} else if row.Ratio != period.Ratio {
			row.Ratio = "mixed"
			row.From, row.To = "", ""
		}

		row.Charge += entry.charge
		row.Refund += entry.refund
		if !entry.initial {
			return nil
		}
		row.Count++
		row.listQuota += int64(entry.price)
		row.missingPrice = row.missingPrice || !entry.priced
		if key.BillingUnit != "" {
			if row.Quantity == nil {
				row.Quantity = new(decimal.Decimal)
			}
			*row.Quantity = row.Quantity.Add(entry.quantity)
		}
		mergeUsage(&row.Input, entry.input)
		mergeUsage(&row.Output, entry.output)
		mergeUsage(&row.CacheRead, entry.read)
		mergeUsage(&row.CacheWrite, entry.write)
		return nil
	}
	err = model.StreamUsageLogs(ctx, userID, window, func(log *model.Log, evidence model.UsageEvidence) error {
		scanned++
		if scanned > 500000 {
			return tooLarge
		}
		if log.Type != model.LogTypeConsume && log.Type != model.LogTypeRefund {
			return nil
		}
		if log.Quota < 0 || log.Quota > math.MaxInt32 {
			return errors.New("invalid log quota")
		}
		var other map[string]any
		if common.UnmarshalJsonStr(log.Other, &other) != nil {
			other = nil
		}
		id, _ := other["task_id"].(string)
		before, hasBefore := other["pre_consumed_quota"].(float64)
		after, hasAfter := other["actual_quota"].(float64)
		delta := hasBefore && hasAfter
		var task *usageTask
		if other["is_task"] == true && id != "" {
			if len(id) > 256 {
				return tooLarge
			}
			posting := usagePosting{id, log.Type, log.Quota, delta, before, after}
			if seen[posting] {
				return nil
			}
			if len(seen) >= 100000 {
				return tooLarge
			}
			seen[posting] = true
			task = tasks[id]
			if task == nil {
				task = &usageTask{}
				tasks[id] = task
			}
		}
		period := historicalPeriod(prices, evidence, other)
		key := usageKey{Date: time.Unix(log.CreatedAt, 0).In(usageZone).Format(time.DateOnly)}
		if byModel {
			key.Model = log.ModelName
			key.Period = period
		}
		if byToken {
			key.Token = log.TokenName
		}

		entry := &usageEntry{key: key, period: period}
		if log.Type == model.LogTypeRefund {
			entry.refund = int64(log.Quota)
		} else {
			entry.charge = int64(log.Quota)
		}
		if log.Type == model.LogTypeRefund && !delta {
			return add(entry)
		}
		entry.key.BillingUnit, entry.quantity = billedUsage(log, other, evidence.LocalCount, delta)
		if delta {
			if task != nil && task.settlement == nil {
				task.settlement = entry
				entry.price, entry.priced = currentUsageQuota(prices, quotaPerUnit, log, evidence, other)
			}
			return add(entry)
		}
		if task != nil && task.initial != nil {
			return add(entry)
		}
		entry.initial = true
		if other["is_task"] != true || other["task_sync"] == true {
			entry.price, entry.priced = currentUsageQuota(prices, quotaPerUnit, log, evidence, other)
		}
		if other["is_task"] != true || log.PromptTokens != 0 || log.CompletionTokens != 0 {
			addUsage(&entry.input, float64(log.PromptTokens))
			addUsage(&entry.output, float64(log.CompletionTokens))
		}
		addUsage(&entry.read, other["cache_tokens"])
		switch {
		case other["cache_write_tokens"] != nil:
			addUsage(&entry.write, other["cache_write_tokens"])
		case other["cache_creation_tokens"] != nil:
			addUsage(&entry.write, other["cache_creation_tokens"])
		default:
			addUsage(&entry.write, other["cache_creation_tokens_5m"])
			addUsage(&entry.write, other["cache_creation_tokens_1h"])
		}
		if task != nil {
			task.initial = entry
			return nil
		}
		return add(entry)
	})
	if err == nil {
		for _, task := range tasks {
			initial := task.initial
			if initial == nil {
				continue
			}
			if final := task.settlement; final != nil {
				initial.key.BillingUnit, initial.quantity = final.key.BillingUnit, final.quantity
				initial.price, initial.priced = final.price, final.priced
			}
			if err = add(initial); err != nil {
				break
			}
		}
	}

	if errors.Is(err, tooLarge) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		common.ApiErrorT(c, "Too many logs. Select a shorter date range.")
		return
	}
	if err != nil {
		common.ApiErrorT(c, "Failed to export logs")
		return
	}
	divisor := decimal.NewFromFloat(quotaPerUnit)
	rate := decimal.NewFromFloat(exchange)
	amount := func(quota int64) string { return decimal.NewFromInt(quota).Mul(rate).DivRound(divisor, 16).String() }
	result := make([]*usageRow, 0, len(rows))
	for _, row := range rows {
		if row.unknownRatio && row.Ratio != "mixed" {
			row.Ratio = ""
		}
		if !row.missingPrice && row.Count > 0 {
			row.ListAmount = amount(row.listQuota)
		}
		row.Net = row.Charge - row.Refund
		row.ChargeAmount = amount(row.Charge)
		row.RefundAmount = amount(row.Refund)
		row.NetAmount = amount(row.Net)
		result = append(result, row)
	}
	slices.SortFunc(result, func(a, b *usageRow) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.Token, b.Token), cmp.Compare(a.Model, b.Model), cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(a.Ratio, b.Ratio), cmp.Compare(a.BillingUnit, b.BillingUnit))
	})
	common.ApiSuccess(c, gin.H{"unit": unit, "rows": result})
}
