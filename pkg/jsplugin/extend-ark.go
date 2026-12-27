package jsplugin

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

const ArkTaskHeader = "X-Ark-Upstream-Task-Id"

func IsArkVideoPath(value string) bool {
	const path = "/api/v3/contents/generations/tasks"
	return value == path || value == "/doubao"+path
}

func IsArkVideoCreate(c *gin.Context) bool {
	if c == nil || c.Request == nil || c.Request.Method != http.MethodPost || !IsArkVideoPath(c.Request.URL.Path) {
		return false
	}
	p, ok := common.GetContextKeyType[PinnedRoute](c, ContextKeyPinnedRoute)
	return ok && p.Plugin != nil && p.Plugin.Meta.Key == "doubao" && p.Route.Type == RouteTypeSubmit && p.Route.Decode == "createTask"
}
