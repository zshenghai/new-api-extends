package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
)

func registerSalePriceRoutes(api *gin.RouterGroup) {
	read := middleware.RequirePermission(authz.ModelRatiosRead)
	write := middleware.RequirePermission(authz.ModelRatiosWrite)
	routes := api.Group("/sale-discounts", middleware.DisableCache(), middleware.AdminAuth(), read)
	routes.GET("", controller.GetSalePricing)
	routes.POST("", write, controller.SaveSalePricing)
	routes.GET("/history", controller.GetSalePriceHistory)

	ratios := api.Group("/model-ratios", middleware.DisableCache())
	ratios.GET("/self", middleware.UserAuth(), controller.GetPersonalModelRatios)
	ratios.GET("/self/history", middleware.UserAuth(), controller.GetPersonalModelRatios)
	purchase := middleware.RequirePermission(authz.PurchaseRead)
	admin := ratios.Group("", middleware.AdminAuth())
	choose := func(c *gin.Context) {
		view := c.Query("view")
		if c.FullPath() == ratios.BasePath()+"/options" {
			view = c.Query("kind")
		}
		switch view {
		case "channel", "channels":
			purchase(c)
		case "models":
			if authz.Can(c.GetInt("id"), c.GetInt("role"), authz.ModelRatiosRead) {
				c.Next()
			} else {
				purchase(c)
			}
		default:
			read(c)
		}
	}
	admin.GET("", choose, controller.GetModelRatios)
	admin.GET("/options", choose, controller.GetModelRatioOptions)
	admin.GET("/channel/history", purchase, controller.GetChannelCostHistory)
	admin.POST("/channel", purchase, middleware.RequirePermission(authz.PurchaseWrite), controller.SaveChannelCostRatio)
}
