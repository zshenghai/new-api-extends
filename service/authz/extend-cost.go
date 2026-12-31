package authz

var (
	ModelRatiosRead  = Permission{Resource: "model_ratios", Action: ActionRead}
	ModelRatiosWrite = Permission{Resource: "model_ratios", Action: ActionWrite}
	CostReportsRead  = Permission{Resource: "cost_reports", Action: ActionRead}
)

func init() {
	grant := func(action, label string) ActionDefinition {
		return ActionDefinition{Action: action, LabelKey: label, DescriptionKey: label, DefaultRoles: []string{BuiltInRoleAdmin}}
	}
	RegisterResource(ResourceDefinition{Resource: ModelRatiosRead.Resource, LabelKey: "Model Ratios", Actions: []ActionDefinition{grant(ActionRead, "View model ratios"), grant(ActionWrite, "Manage model ratios")}})
	RegisterResource(ResourceDefinition{Resource: CostReportsRead.Resource, LabelKey: "Cost Reports", Actions: []ActionDefinition{grant(ActionRead, "View and export cost reports")}})
}
