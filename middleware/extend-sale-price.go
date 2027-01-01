package middleware

// Register session-only routes before any router is created. A future upstream
// collision must be resolved explicitly, never by overwriting a permission.
func init() {
	for _, route := range []string{
		"GET /api/sale-discounts", "POST /api/sale-discounts", "GET /api/sale-discounts/history",
		"GET /api/model-ratios", "GET /api/model-ratios/options", "GET /api/model-ratios/self", "GET /api/model-ratios/self/history",
		"GET /api/model-ratios/channel/history", "POST /api/model-ratios/channel",
	} {
		if _, exists := accessTokenRouteRules[route]; exists {
			panic("duplicate sales route rule: " + route)
		}
		accessTokenRouteRules[route] = accessTokenSessionRule
	}
}
