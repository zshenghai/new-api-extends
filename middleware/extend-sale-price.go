package middleware

// Register session-only routes before any router is created. A future upstream
// collision must be resolved explicitly, never by overwriting a permission.
func init() {
	for _, route := range []string{"GET /api/sale-discounts", "POST /api/sale-discounts", "GET /api/sale-discounts/history"} {
		if _, exists := accessTokenRouteRules[route]; exists {
			panic("duplicate sales route rule: " + route)
		}
		accessTokenRouteRules[route] = accessTokenSessionRule
	}
}
