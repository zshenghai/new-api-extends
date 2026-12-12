package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

func registerSalePriceRoutes(api *gin.RouterGroup) {
	routes := api.Group("/sale-discounts", middleware.DisableCache(), middleware.AdminAuth())
	routes.GET("", controller.GetSalePricing)
	routes.POST("", controller.SaveSalePricing)
	routes.GET("/history", controller.GetSalePriceHistory)
}
