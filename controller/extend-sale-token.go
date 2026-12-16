package controller

import (
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// Only the edit endpoint needs to distinguish missing fields from explicit zero values.
type saleTokenEdit struct {
	tokenRequest
	ModelLimitsEnabled *bool           `json:"model_limits_enabled"`
	ModelLimits        *string         `json:"model_limits"`
	ExpiredTime        *int64          `json:"expired_time"`
	RemainQuota        *int            `json:"remain_quota"`
	UnlimitedQuota     *bool           `json:"unlimited_quota"`
	AllowIPsInput      json.RawMessage `json:"allow_ips"`
}

func applyNewKeyRoute(c *gin.Context, token *model.Token, request *tokenRequest) bool {
	fixedRoute, err := model.SalePricingEnabled(c.Request.Context())
	if err != nil {
		salePricingError(c, err)
		return false
	}
	if fixedRoute {
		if (token.Group != "" && token.Group != model.SaleDefaultRoute) || token.CrossGroupRetry || len(request.AutoGroups.Groups) != 0 {
			common.ApiErrorT(c, "New API keys must use the default route")
			return false
		}
		token.Group = model.SaleDefaultRoute
	}
	return true
}

// Never write stale route, quota or restriction fields from a partial edit.
func (request saleTokenEdit) apply(c *gin.Context, cleanToken *model.Token) ([]string, bool) {
	fields := []string{"name"}

	cleanToken.Name = request.Name
	if request.ExpiredTime != nil {
		cleanToken.ExpiredTime = *request.ExpiredTime
		fields = append(fields, "expired_time")
	}
	if request.RemainQuota != nil {
		cleanToken.RemainQuota = *request.RemainQuota
		fields = append(fields, "remain_quota")
	}
	if request.UnlimitedQuota != nil {
		cleanToken.UnlimitedQuota = *request.UnlimitedQuota
		fields = append(fields, "unlimited_quota")
	}
	if request.ModelLimitsEnabled != nil {
		cleanToken.ModelLimitsEnabled = *request.ModelLimitsEnabled
		fields = append(fields, "model_limits_enabled")
	}
	if request.ModelLimits != nil {
		cleanToken.ModelLimits = *request.ModelLimits
		fields = append(fields, "model_limits")
	}
	if !cleanToken.UnlimitedQuota && (request.RemainQuota != nil || request.UnlimitedQuota != nil) {
		if cleanToken.RemainQuota < 0 {
			common.ApiErrorT(c, "Quota value cannot be negative")
			return nil, false
		}
		if maxQuotaValue := maxTokenQuota(); cleanToken.RemainQuota > maxQuotaValue {
			common.ApiErrorT(c, "Quota value exceeds valid range, maximum is {{max}}", map[string]any{"max": logger.FormatQuota(maxQuotaValue)})
			return nil, false
		}
	}
	if len(request.AllowIPsInput) > 0 {
		fields = append(fields, "allow_ips")
		if err := common.Unmarshal(request.AllowIPsInput, &cleanToken.AllowIps); err != nil {
			common.ApiError(c, err)
			return nil, false
		}
	}
	if request.AllowUserQuotaQuery != nil {
		cleanToken.AllowUserQuotaQuery = *request.AllowUserQuotaQuery
		fields = append(fields, "allow_user_quota_query")
	}
	return fields, true
}
