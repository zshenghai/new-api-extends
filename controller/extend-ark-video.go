package controller

import (
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
)

var arkTaskID = regexp.MustCompile(`^cgt-[0-9]{14}-[a-z0-9]{5}$`)

func setArkTaskHeader(c *gin.Context, outcome *taskSubmissionOutcome, body any) {
	if !jsplugin.IsArkVideoCreate(c) || !system_setting.ArkVideoSnapshot().TaskHeader {
		return
	}
	task := outcome.Task
	if body != nil {
		obj, ok := body.(map[string]any)
		if _, wrapper := obj["__status"]; !ok || wrapper || obj["id"] != task.TaskID {
			return
		}
	}
	id := task.PrivateData.UpstreamTaskID
	if task.Platform != "doubao" || task.Status == model.TaskStatusFailure || outcome.RelayInfo.ChannelType == constant.ChannelTypeNewAPI {
		return
	}
	if task.TaskID == "" || task.TaskID == id || outcome.Result.UpstreamTaskID != id || !arkTaskID.MatchString(id) {
		return
	}
	h := c.Writer.Header()
	h.Set(jsplugin.ArkTaskHeader, id)
	const expose = "Access-Control-Expose-Headers"
	var fields []string
	for _, line := range h.Values(expose) {
		for part := range strings.SplitSeq(line, ",") {
			name := strings.TrimSpace(part)
			if name != "" && !strings.EqualFold(name, jsplugin.ArkTaskHeader) {
				fields = append(fields, name)
			}
		}
	}
	h.Set(expose, strings.Join(append(fields, jsplugin.ArkTaskHeader), ", "))
}
