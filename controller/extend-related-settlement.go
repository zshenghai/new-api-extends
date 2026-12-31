package controller

import (
	"errors"
	"math"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// A task name alone is not an identity. Verify the source log as well, and
// expose only ledger fields needed to reconcile this one task across dates.
func RelatedSettlement(c *gin.Context) {
	uid, err := strconv.Atoi(c.Query("user_id"))
	req, id := c.Query("request_id"), c.Query("task_id")
	if err != nil || uid <= 0 || req == "" || len(req) > 64 || id == "" || len(id) > 256 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	source := model.CostSource{Cutoff: common.GetTimestamp(), MaxID: math.MaxInt}
	type posting struct {
		Request string `json:"request"`
		At      int64  `json:"at"`
		Quota   int    `json:"quota"`
	}
	entries := []posting{}
	var task costTask
	matched := false
	err = source.StreamCostTaskLogs(c.Request.Context(), []string{id}, []int{uid}, 0, func(l *model.Log) error {
		if model.CostTaskOf(l) != (model.CostTaskKey{UserID: uid, TaskID: id}) {
			return nil
		}
		if len(entries) >= 1000 {
			return errors.New("too many task settlements")
		}
		if err := task.record(l); err != nil {
			return err
		}
		if task.initial != l && task.final != l {
			return nil
		}
		matched = matched || l.RequestId == req
		quota := l.Quota
		if l.Type == model.LogTypeRefund {
			quota = -quota
		}
		entries = append(entries, posting{l.RequestId, l.CreatedAt, quota})
		return nil
	})
	if err != nil || !matched || task.initial == nil || task.warning {
		costError(c)
		return
	}
	common.ApiSuccess(c, gin.H{"items": entries, "actual": task.actual})
}
