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
	admin := ratios.Group("", middleware.AdminAuth(), read)
	admin.GET("", controller.GetModelRatios)
	admin.GET("/options", controller.GetModelRatioOptions)
	admin.GET("/channel/history", controller.GetChannelCostHistory)
	admin.POST("/channel", write, controller.SaveChannelCostRatio)
}
