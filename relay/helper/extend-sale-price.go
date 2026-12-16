package helper

import (
	"errors"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

var ErrSalePriceUnavailable = errors.New("Sales pricing is temporarily unavailable")

func HasConfiguredSaleBasePrice(item model.Pricing) bool {
	if item.BillingMode == billing_setting.BillingModeTieredExpr && item.BillingExpr != "" {
		return true
	}
	for _, variant := range item.BillingPluginVariants {
		if variant.BillingExpr != "" {
			return true
		}
	}
	name := item.ModelName
	if matched := resolveBillingModelName(name); matched != "" {
		name = matched
	}
	if billing_setting.GetBillingMode(name) == billing_setting.BillingModeTieredExpr {
		expr, ok := billing_setting.GetBillingExpr(name)
		return ok && expr != ""
	}
	_, fixedPrice := ratio_setting.GetModelPrice(name, false)
	return fixedPrice || ratio_setting.HasConfiguredModelRatio(name)
}

func FreezeSalePrice(c *gin.Context, info *relaycommon.RelayInfo) error {
	if info.SaleQuote != nil || info.UserId <= 0 {
		return nil
	}
	name := info.GetOriginModelName()
	quotes, err := model.CurrentSaleQuotes(c.Request.Context(), info.UserId, []string{name})
	if err != nil {
		logger.LogWarn(c, "sales pricing lookup failed: %v", err)
		return ErrSalePriceUnavailable
	}
	quote := quotes.Quotes[name]
	if !quotes.Enabled {
		quote = model.SaleQuote{AcceptedAt: quotes.At, Model: name, RatioScaled: model.SaleRatioOne}
	}
	info.SaleQuote = &quote
	return nil
}

// Only use the action name for sales pricing. Preserve the legacy billing identity when disabled.
func MidjourneySalePrice(c *gin.Context, info *relaycommon.RelayInfo, name string) (hosttypes.PriceData, error) {
	original := info.OriginModelName
	info.OriginModelName = name
	err := FreezeSalePrice(c, info)
	if err != nil || info.SaleQuote == nil || !info.SaleQuote.Enabled {
		info.OriginModelName = original
	}
	if err != nil {
		return hosttypes.PriceData{}, err
	}
	return ModelPriceHelperPerCall(c, info)
}
