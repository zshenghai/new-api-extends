package service

import (
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const VerificationScopeAdminSalesPricing = "admin.sales_pricing.update"

type AdminSalesPricingContext struct {
	Change          string `json:"change"`
	ExpectedVersion int64  `json:"expected_version"`
}

func salesVerificationContext(operation VerificationOperation, fields map[string]json.RawMessage) (AdminSalesPricingContext, error) {
	var context AdminSalesPricingContext
	if len(fields) != 2 || common.GetJsonType(fields["expected_version"]) != "number" || common.Unmarshal(operation.Context, &context) != nil || context.ExpectedVersion < 0 {
		return AdminSalesPricingContext{}, ErrVerificationContextInvalid
	}
	switch context.Change {
	case "enable", "disable", model.SaleMinRatio, model.SaleCustomerFirst:
	default:
		return AdminSalesPricingContext{}, ErrVerificationContextInvalid
	}
	return context, nil
}

// Only authenticated dashboard sessions may obtain a sales pricing proof.
func init() {
	if _, exists := accessTokenVerificationScopes[VerificationScopeAdminSalesPricing]; exists {
		panic("duplicate sales verification scope")
	}
	accessTokenVerificationScopes[VerificationScopeAdminSalesPricing] = ""
}
