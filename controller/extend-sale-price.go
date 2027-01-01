package controller

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Register only the fork's audit action. Never override a future upstream definition.
func init() {
	const action = "sale_pricing.update"
	if _, exists := auditContentTemplates[action]; exists {
		panic("duplicate sales audit action")
	}
	auditContentTemplates[action] = "Changed sales pricing configuration"
}

func salePricingError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrSaleInput):
		common.ApiErrorStatus(c, http.StatusBadRequest, model.ErrSaleInput)
	case errors.Is(err, model.ErrSaleConflict):
		common.ApiErrorStatus(c, http.StatusConflict, model.ErrSaleConflict)
	case errors.Is(err, model.ErrSaleForbidden):
		common.ApiErrorStatus(c, http.StatusForbidden, model.ErrSaleForbidden)
	default:
		logger.LogError(c, fmt.Sprintf("sales pricing: %v", err))
		common.ApiErrorStatus(c, http.StatusServiceUnavailable, errors.New("Sales pricing is temporarily unavailable"))
	}
}

func GetSalePricing(c *gin.Context) {
	if policy := c.Query("compare_policy"); policy != "" {
		example, err := model.PreviewSalePolicy(c.Request.Context(), c.GetInt("role"), policy)
		if err != nil {
			salePricingError(c, err)
			return
		}
		common.ApiSuccess(c, example)
		return
	}
	id, err := strconv.Atoi(c.DefaultQuery("user_id", "0"))
	name, group := c.Query("model"), c.Query("group")
	if err != nil || id < 0 || (id > 0 && group != "") {
		salePricingError(c, model.ErrSaleInput)
		return
	}
	if c.Query("view") == "customer_models" {
		if id == 0 || name != "" {
			salePricingError(c, model.ErrSaleInput)
			return
		}
		getCustomerSaleModels(c, id)
		return
	}
	if id == 0 && group == "" {
		group = "vip"
	}
	var names []string
	if name != "" {
		names = []string{name}
	}
	preview, rules, err := model.PreviewSaleQuotes(c.Request.Context(), id, c.GetInt("role"), group, names)
	if err != nil {
		salePricingError(c, err)
		return
	}
	var groups []string
	for group := range ratio_setting.GetGroupRatioCopy() {
		if group != "auto" {
			groups = append(groups, group)
		}
	}
	slices.Sort(groups)
	common.ApiSuccess(c, gin.H{"preview": preview, "rules": rules, "groups": groups})
}

func legacySaleRoutes(group string, groups []string) []model.LegacyRoute {
	slices.Sort(groups)
	var routes []model.LegacyRoute
	for _, g := range groups {
		routes = append(routes, model.LegacyRoute{Group: g, Ratio: service.GetUserGroupRatio(group, g)})
	}
	return routes
}

type customerSaleModel struct {
	Model            string              `json:"model"`
	Available        bool                `json:"available"`
	HasBasePrice     bool                `json:"has_base_price"`
	RatioScaled      *int64              `json:"ratio_scaled,omitempty"`
	HasCustomerPrice bool                `json:"has_customer_price,omitempty"`
	LegacyRoutes     []model.LegacyRoute `json:"legacy_routes,omitempty"`
}

func saleCustomerGroups(group string) []string {
	groups := []string{group} // inherited route also works without a GroupRatio entry
	for name := range service.GetUserUsableGroups(group) {
		if name != group && name != "auto" && ratio_setting.ContainsGroupRatio(name) {
			groups = append(groups, name)
		}
	}
	return groups
}

func getCustomerSaleModels(c *gin.Context, id int) {
	quotes, routes, err := model.PreviewCustomerSaleModels(c.Request.Context(), id, c.GetInt("role"), saleCustomerGroups)
	if err != nil {
		salePricingError(c, err)
		return
	}
	pricing := make(map[string]model.Pricing)
	for _, item := range model.GetPricing() {
		pricing[item.ModelName] = item
	}
	rows := make([]customerSaleModel, 0, len(routes))
	for name, groups := range routes {
		row := customerSaleModel{Model: name, Available: len(groups) > 0, HasCustomerPrice: quotes.Quotes[name].CustomerRatio != nil}
		if row.Available {
			item := pricing[name]
			item.ModelName = name
			row.HasBasePrice = helper.HasConfiguredSaleBasePrice(item)
			if quotes.Enabled {
				row.RatioScaled = new(quotes.Quotes[name].RatioScaled)
			} else {
				row.LegacyRoutes = legacySaleRoutes(quotes.Group, groups)
			}
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b customerSaleModel) int { return strings.Compare(a.Model, b.Model) })
	common.ApiSuccess(c, gin.H{"enabled": quotes.Enabled, "models": rows})
}

func SaveSalePricing(c *gin.Context) {
	var cmd model.SaleCommand
	if err := common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10), &cmd); err != nil {
		salePricingError(c, model.ErrSaleInput)
		return
	}
	change := cmd.Policy
	if change == "" && (cmd.Action == "enable" || cmd.Action == "disable") {
		change = cmd.Action
	}
	var verification *model.AuthFlowAuthorization
	if change != "" {
		payload, err := common.Marshal(service.AdminSalesPricingContext{Change: change, ExpectedVersion: cmd.ExpectedVersion})
		if err != nil {
			salePricingError(c, err)
			return
		}
		verification = middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeAdminSalesPricing, Context: payload})
		if verification == nil {
			return
		}
	}
	row, err := model.SaveSaleCommand(c.Request.Context(), cmd, c.GetInt("id"), c.GetInt("role"), func(tx *gorm.DB) error {
		if cmd.Group != "" && cmd.Action == "set" {
			if _, ok := ratio_setting.GetGroupRatioCopy()[cmd.Group]; !ok {
				return model.ErrSaleInput
			}
		}
		return cmd.ValidateRuleTarget(tx)
	})
	if err != nil {
		salePricingError(c, err)
		return
	}
	if verification != nil {
		recordManageAudit(c, "sale_pricing.update", map[string]any{"version": row.ID, "change": change, "verification_method": verification.Method})
	}
	common.ApiSuccess(c, row)
}

func GetSalePriceHistory(c *gin.Context) {
	id, err := strconv.Atoi(c.Query("user_id"))
	if err != nil {
		salePricingError(c, model.ErrSaleInput)
		return
	}
	start, startErr := strconv.ParseInt(c.DefaultQuery("start", "0"), 10, 64)
	end, endErr := strconv.ParseInt(c.DefaultQuery("end", "0"), 10, 64)
	if startErr != nil || endErr != nil {
		salePricingError(c, model.ErrSaleInput)
		return
	}
	page := common.GetPageQuery(c)
	rows, total, processed, err := model.ListSaleChanges(c.Request.Context(), id, c.GetInt("role"), c.Query("model"), start, end, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		salePricingError(c, err)
		return
	}
	page.SetItems(rows)
	page.SetTotal(int(total))
	common.ApiSuccess(c, gin.H{"page": page, "processed_through": processed})
}

func attachPersonalQuote(c *gin.Context, pricing []model.Pricing, response gin.H) bool {
	if id := c.GetInt("id"); id > 0 && c.Query("view") == "personal" {
		names := make([]string, 0, len(pricing))
		unconfigured := make([]string, 0)
		for _, item := range pricing {
			if !helper.HasConfiguredSaleBasePrice(item) {
				unconfigured = append(unconfigured, item.ModelName)
				continue
			}
			names = append(names, item.ModelName)
		}
		quotes, err := model.CurrentSaleQuotes(c.Request.Context(), id, names)
		if err != nil {
			salePricingError(c, err)
			return false
		}
		if quotes.Enabled {
			ratios := make(map[string]float64, len(names))
			for name, quote := range quotes.Quotes {
				ratios[name] = quote.Ratio()
			}
			response["personal_quote"] = gin.H{"user_id": id, "at": quotes.At, "next_boundary": quotes.NextBoundary, "ratios": ratios, "unconfigured": unconfigured}
		}
	}
	return true
}
