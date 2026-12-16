package types

const SaleRatioOne = int64(1_000_000_000_000)

// SaleQuote is the sales decision captured before charging or sending upstream.
// Nil means unpriced (or an older task); Enabled distinguishes legacy pricing
// from an explicit sales multiplier of one.
type SaleQuote struct {
	Enabled        bool   `json:"enabled"`
	AcceptedAt     int64  `json:"accepted_at"`
	Model          string `json:"model"`
	RatioScaled    int64  `json:"ratio_scaled"`
	GroupRuleID    int64  `json:"group_rule_id,omitempty"`
	GroupRatio     *int64 `json:"group_ratio_scaled,omitempty"`
	CustomerRuleID int64  `json:"customer_rule_id,omitempty"`
	CustomerRatio  *int64 `json:"customer_ratio_scaled,omitempty"`
	MatchedRuleID  int64  `json:"matched_rule_id,omitempty"`
	PolicyID       int64  `json:"policy_id"`
	Policy         string `json:"policy"`
}

func (q SaleQuote) Ratio() float64 { return float64(q.RatioScaled) / float64(SaleRatioOne) }
