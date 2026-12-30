package controller

import (
	"math"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
	"github.com/shopspring/decimal"
)

type usagePeriod struct{ Ratio, From, To string }

func historicalPeriod(prices *model.UsagePricing, evidence model.UsageEvidence, other map[string]any) usagePeriod {
	q := evidence.Quote
	if q == nil || !q.Enabled {
		if n, ok := other["group_ratio"].(float64); ok && n >= 0 {
			return usagePeriod{Ratio: decimal.NewFromFloat(n).String()}
		}
		return usagePeriod{}
	}
	if q.RatioScaled <= 0 || q.RatioScaled > model.SaleRatioOne {
		return usagePeriod{}
	}
	period := usagePeriod{Ratio: decimal.New(q.RatioScaled, -12).String()}
	from, to := prices.Period(*q)
	if from > 0 {
		period.From = time.Unix(from, 0).In(usageZone).Format(time.DateTime)
	}
	if to > 0 {
		period.To = time.Unix(to, 0).In(usageZone).Format(time.DateTime)
	}
	return period
}

func usageQuantity(value any) (int, bool) {
	n, ok := value.(float64)
	if !ok || n < 0 || n > math.MaxInt32 || math.Trunc(n) != n {
		return 0, false
	}
	return int(n), true
}

// Only the current price is evaluated. A log's expression, unit prices and
// charged quota must never substitute for missing request facts.
func currentUsageQuota(prices *model.UsagePricing, unit float64, log *model.Log, e model.UsageEvidence, other map[string]any) (int, bool) {
	name := e.BillingModel
	if name == "" {
		name = log.ModelName
	}
	if name == "" || strings.Contains(name, "*") || other["tool_surcharges"] != nil || other["fee_quota"] != nil || other["audio_input_seperate_price"] == true {
		return 0, false
	}
	v := prices.Price(name)
	task := other["is_task"] == true
	var expr string
	if v["billing_setting.billing_mode"] == billing_setting.BillingModeTieredExpr {
		expr, _ = v["billing_setting.billing_expr"].(string)
		if expr == "" {
			return 0, false
		}
	}
	if task {
		if variants, ok := v[billing_setting.PluginBillingExprOption].(map[string]any); ok {
			if e.Plugin.Key == "" {
				return 0, false
			}
			if override, ok := variants[e.Plugin.Key].(string); ok {
				expr = override
			}
		}
		if other["is_model_mapped"] == true && e.BillingModel == "" {
			return 0, false
		}
	}
	if expr == "" {
		if price, ok := v["ModelPrice"].(float64); ok {
			count := 1
			if other["image_count"] != nil {
				var valid bool
				count, valid = usageQuantity(other["image_count"])
				if !valid || count < 1 || count > dto.MaxImageN || strings.HasPrefix(name, "dall-e") {
					return 0, false
				}
			}
			if (task && other["usage_facts"] != nil) || price < 0 {
				return 0, false
			}
			quota, err := common.QuotaFromDecimalStrict(decimal.NewFromFloat(price).Mul(decimal.NewFromFloat(unit)).Mul(decimal.NewFromInt(int64(count))))
			return quota, err == nil && quota >= 0
		}
	}
	if log.PromptTokens < 0 || log.CompletionTokens < 0 || log.PromptTokens > math.MaxInt32 || log.CompletionTokens > math.MaxInt32 {
		return 0, false
	}
	u := dto.Usage{PromptTokens: log.PromptTokens, CompletionTokens: log.CompletionTokens}
	if other["usage_semantic"] == "anthropic" || other["claude"] == true {
		u.UsageSemantic = "anthropic"
	}
	d := &u.PromptTokensDetails
	var long int
	for key, target := range map[string]*int{
		"cache_tokens": &d.CachedTokens, "cache_write_tokens": &d.CacheWriteTokens,
		"cache_creation_tokens_5m": &u.ClaudeCacheCreation5mTokens, "cache_creation_tokens_1h": &u.ClaudeCacheCreation1hTokens,
		"cache_creation_tokens_12h": &long, "image_output": &d.ImageTokens,
		"audio_input": &d.AudioTokens, "audio_output": &u.CompletionTokenDetails.AudioTokens} {
		if value, ok := other[key]; ok {
			n, valid := usageQuantity(value)
			if !valid {
				return 0, false
			}
			*target = n
		}
	}
	if other["cache_write_tokens"] == nil {
		if other["cache_creation_tokens"] != nil {
			n, ok := usageQuantity(other["cache_creation_tokens"])
			if !ok {
				return 0, false
			}
			d.CacheWriteTokens = n
		} else {
			d.CacheWriteTokens = u.ClaudeCacheCreation5mTokens + u.ClaudeCacheCreation1hTokens + long
		}
	}
	if long > d.CacheWriteTokens || u.ClaudeCacheCreation5mTokens+u.ClaudeCacheCreation1hTokens > d.CacheWriteTokens {
		return 0, false
	}
	if long > 0 {
		d.CacheWriteTokensDetails = &dto.CacheWriteTokenDetails{TTL12hTokens: long}
	}
	if expr == "" {
		ratio, ok := v["ModelRatio"].(float64)
		if !ok || ratio < 0 || task || other["cache_tokens"] == nil || d.AudioTokens != 0 || u.CompletionTokenDetails.AudioTokens != 0 || u.PromptTokens+u.CompletionTokens == 0 {
			return 0, false
		}
		base := u.PromptTokens - d.ImageTokens
		if u.UsageSemantic != "anthropic" {
			base -= d.CachedTokens + d.CacheWriteTokens
		}
		total := decimal.NewFromInt(int64(max(0, base)))
		writes := decimal.NewFromInt(int64(d.CacheWriteTokens + long*(types.OpenAICacheCreation12hMultiplier-1))).Add(decimal.NewFromInt(int64(u.ClaudeCacheCreation1hTokens)).Mul(decimal.NewFromFloat(types.ClaudeCacheCreation1hMultiplier - 1)))
		for key, n := range map[string]decimal.Decimal{"CompletionRatio": decimal.NewFromInt(int64(u.CompletionTokens)), "CacheRatio": decimal.NewFromInt(int64(d.CachedTokens)), "CreateCacheRatio": writes, "ImageRatio": decimal.NewFromInt(int64(d.ImageTokens))} {
			r, ok := v[key].(float64)
			if !ok || r < 0 {
				return 0, false
			}
			total = total.Add(n.Mul(decimal.NewFromFloat(r)))
		}
		quota, err := common.QuotaFromDecimalStrict(total.Mul(decimal.NewFromFloat(ratio)))
		if ratio > 0 && quota == 0 {
			quota = 1
		}
		return quota, err == nil && quota >= 0
	}
	vars := billingexpr.UsedVars(expr)
	multiplier := 1.0
	if usesUsageProbe(vars) {
		var ok bool
		expr, multiplier, ok = tracedUsagePrice(expr, other["request_rules"])
		if !ok {
			return 0, false
		}
		vars = billingexpr.UsedVars(expr)
	}
	if vars["img_cr"] {
		cached, ok := usageQuantity(other["image_cache_tokens"])
		if !ok || cached > d.CachedTokens || cached > d.ImageTokens || d.CachedTokens > u.PromptTokens || d.ImageTokens > u.PromptTokens-(d.CachedTokens-cached) {
			return 0, false
		}
		d.CachedTokensDetails = &dto.CachedTokenDetails{ImageTokens: &cached}
	}
	if vars["img_o"] {
		tokens, _ := other["billing_tokens"].(map[string]any)
		out, ok := usageQuantity(tokens["img_o"])
		if !ok || out > u.CompletionTokens {
			return 0, false
		}
		u.CompletionTokenDetails.ImageTokens = out
	}
	var request billingexpr.RequestInput
	if task {
		if billingexpr.UsesChatQuantities(expr) {
			return 0, false
		}
		request.Usage, _ = other["usage_facts"].(map[string]any)
		keys := billingexpr.UsedUsageKeys(expr)
		if vars["u"] && len(keys) == 0 {
			return 0, false
		}
		for key := range keys {
			switch n := request.Usage[key].(type) {
			case float64:
				if n < 0 || n > math.MaxInt32 || ((key == "seconds" || key == "duration") && n > relaycommon.MaxTaskDurationSeconds) || (key == "image_count" && (n > dto.MaxImageN || math.Trunc(n) != n)) {
					return 0, false
				}
			case string, bool:
				if key == "seconds" || key == "duration" || key == "image_count" {
					return 0, false
				}
			default:
				return 0, false
			}
		}
	} else {
		needsWrites := vars["cc"] || vars["cc1h"] || vars["cc12h"]
		hasWrites := other["cache_write_tokens"] != nil || other["cache_creation_tokens"] != nil || other["cache_creation_tokens_5m"] != nil || other["cache_creation_tokens_1h"] != nil || other["cache_creation_tokens_12h"] != nil
		if vars["u"] || (needsWrites && !hasWrites) {
			return 0, false
		}
		for variable, field := range map[string]string{"cr": "cache_tokens", "ai": "audio_input", "ao": "audio_output", "img": "image_output"} {
			if vars[variable] && other[field] == nil {
				return 0, false
			}
		}
		if vars["image_count"] {
			n, ok := usageQuantity(other["image_count"])
			if !ok || n < 1 || n > dto.MaxImageN {
				return 0, false
			}
			request.ImageCount = &n
		}
		if (vars["p"] || vars["c"] || vars["len"]) && u.PromptTokens+u.CompletionTokens == 0 {
			return 0, false
		}
	}
	params := service.BuildTieredTokenParams(&u, u.UsageSemantic == "anthropic", vars)
	snap := billingexpr.BillingSnapshot{ExprString: expr, ExprHash: billingexpr.ExprHashString(expr), ExprVersion: billingexpr.ExprVersion(expr), GroupRatio: multiplier, QuotaPerUnit: unit, TaskUsageBilling: task}
	result, err := billingexpr.ComputeTieredQuotaWithRequest(&snap, params, request)
	return result.ActualQuotaAfterGroup, err == nil && result.Clamp == nil && result.ActualQuotaBeforeGroup >= 0
}

func usesUsageProbe(vars map[string]bool) bool {
	return vars["param"] || vars["header"] || vars["hour"] || vars["minute"] || vars["weekday"] || vars["month"] || vars["day"]
}

// Only an identical, positively matched condition proves a historical request
// probe. Unmatched traces may have been skipped by short-circuit evaluation.
func tracedUsagePrice(expression string, raw any) (string, float64, bool) {
	traces, _ := raw.([]any)
	if len(traces) == 0 {
		return "", 0, false
	}
	_, body := billingexpr.ParseExprVersion(expression)
	tree, err := parser.Parse(body)
	if err != nil {
		return "", 0, false
	}
	node := tree.Node
	factor := 1.0
	for {
		product, ok := node.(*ast.BinaryNode)
		if !ok || product.Operator != "*" {
			break
		}
		rule, ok := product.Right.(*ast.ConditionalNode)
		if !ok {
			break
		}
		cond := rule.Cond.String()
		matched := false
		for _, item := range traces {
			trace, _ := item.(map[string]any)
			if trace["cond"] == cond && trace["matched"] == true {
				matched = true
				break
			}
		}
		if !matched || rule.Exp2.String() != "1" {
			return "", 0, false
		}
		switch value := rule.Exp1.(type) {
		case *ast.FloatNode:
			factor *= value.Value
		case *ast.IntegerNode:
			factor *= float64(value.Value)
		default:
			return "", 0, false
		}
		node = product.Left
	}
	base := node.String()
	return base, factor, !usesUsageProbe(billingexpr.UsedVars(base)) && factor >= 0 && !math.IsInf(factor, 0)
}
