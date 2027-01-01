package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
)

func registerCostReportRoutes(api *gin.RouterGroup) {
	g := api.Group("/cost-reports", middleware.DisableCache(), middleware.AdminAuth())
	handlePermissionRoute(g, "POST", "", authz.CostReportsRead, middleware.CriticalRateLimit(), controller.CreateCostReport)
	handlePermissionRoute(g, "GET", "/options", authz.CostReportsRead, controller.CostReportOptions)
	handlePermissionRoute(g, "GET", "/latest", authz.CostReportsRead, controller.GetCostReport)
	handlePermissionRoute(g, "GET", "/:id", authz.CostReportsRead, controller.GetCostReport)
	handlePermissionRoute(g, "POST", "/:id/retry", authz.CostReportsRead, middleware.CriticalRateLimit(), controller.RetryCostReport)
	handlePermissionRoute(g, "GET", "/:id/rows", authz.CostReportsRead, func(c *gin.Context) {
		switch c.Query("dimension") {
		case "csv", "token_csv":
			middleware.RequirePermission(authz.CostExport)(c)
		}
	}, controller.CostReportRows)
}
