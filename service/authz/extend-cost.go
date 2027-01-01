package authz

import "github.com/QuantumNous/new-api/model"

var (
	PurchaseRead     = Permission{"purchase_ratios", ActionRead}
	PurchaseWrite    = Permission{"purchase_ratios", ActionWrite}
	CostExport       = Permission{"cost_reports", "export"}
	ModelRatiosRead  = Permission{Resource: "model_ratios", Action: ActionRead}
	ModelRatiosWrite = Permission{Resource: "model_ratios", Action: ActionWrite}
	CostReportsRead  = Permission{Resource: "cost_reports", Action: ActionRead}
)

func init() {
	grant := func(action, label string) ActionDefinition {
		return ActionDefinition{Action: action, LabelKey: label, DescriptionKey: label, DefaultRoles: []string{BuiltInRoleAdmin}}
	}
	RegisterResource(ResourceDefinition{Resource: ModelRatiosRead.Resource, LabelKey: "Model Ratios", Actions: []ActionDefinition{grant(ActionRead, "View model ratios"), grant(ActionWrite, "Manage model ratios")}})
	RegisterResource(ResourceDefinition{Resource: PurchaseRead.Resource, LabelKey: "Purchase multipliers", Actions: []ActionDefinition{{Action: ActionRead, LabelKey: "View purchase multipliers", DescriptionKey: "View purchase multipliers"}, {Action: ActionWrite, LabelKey: "Manage purchase multipliers", DescriptionKey: "Manage purchase multipliers"}}})
	RegisterResource(ResourceDefinition{Resource: CostReportsRead.Resource, LabelKey: "Cost Reports", Actions: []ActionDefinition{{Action: ActionRead, LabelKey: "View cost reports", DescriptionKey: "View cost reports"}, {Action: CostExport.Action, LabelKey: "Export cost reports", DescriptionKey: "Export cost reports"}}})
}

// Financial data requires a live user grant even on nodes awaiting policy sync.
func financialGrant(a *gormAdapter, userID int, permission Permission) bool {
	var effects []string
	if a == nil || userID <= 0 || a.db.Model(&model.CasbinRule{}).Where("ptype = ? AND v0 = ? AND v1 = ? AND v2 = ?", "p", UserSubject(userID), permission.Resource, permission.Action).Pluck("v3", &effects).Error != nil {
		return false
	}
	return len(effects) == 1 && effects[0] == EffectAllow
}
