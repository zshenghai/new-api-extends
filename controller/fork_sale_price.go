package controller

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func salePricingError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrSaleInput):
		common.ApiErrorStatus(c, http.StatusBadRequest, model.ErrSaleInput)
	case errors.Is(err, model.ErrSaleConflict):
		common.ApiErrorStatus(c, http.StatusConflict, model.ErrSaleConflict)
	case errors.Is(err, model.ErrSaleForbidden):
		common.ApiErrorStatus(c, http.StatusForbidden, model.ErrSaleForbidden)
	default:
		logger.LogError(c, fmt.Sprintf("sales pricing: %v", err))
		common.ApiErrorStatus(c, http.StatusServiceUnavailable, errors.New("Sales pricing is temporarily unavailable"))
	}
}

func GetSalePricing(c *gin.Context) {
	if policy := c.Query("compare_policy"); policy != "" {
		example, err := model.PreviewSalePolicy(c.Request.Context(), c.GetInt("role"), policy)
		if err != nil {
			salePricingError(c, err)
			return
		}
		common.ApiSuccess(c, example)
		return
	}
	id, err := strconv.Atoi(c.DefaultQuery("user_id", "0"))
	name, group := c.Query("model"), c.Query("group")
	if err != nil || id < 0 || (id > 0 && group != "") {
		salePricingError(c, model.ErrSaleInput)
		return
	}
	if id == 0 && group == "" {
		group = "vip"
	}
	var names []string
	if name != "" {
		names = []string{name}
	}
	preview, rules, err := model.PreviewSaleQuotes(c.Request.Context(), id, c.GetInt("role"), group, names)
	if err != nil {
		salePricingError(c, err)
		return
	}
	var groups []string
	for group := range ratio_setting.GetGroupRatioCopy() {
		if group != "auto" {
			groups = append(groups, group)
		}
	}
	slices.Sort(groups)
	common.ApiSuccess(c, gin.H{"preview": preview, "rules": rules, "groups": groups})
}

func SaveSalePricing(c *gin.Context) {
	var cmd model.SaleCommand
	if err := common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10), &cmd); err != nil {
		salePricingError(c, model.ErrSaleInput)
		return
	}
	row, err := model.SaveSaleCommand(c.Request.Context(), cmd, c.GetInt("id"), c.GetInt("role"), func(tx *gorm.DB) error {
		if cmd.Group != "" && cmd.Action == "set" {
			if _, ok := ratio_setting.GetGroupRatioCopy()[cmd.Group]; !ok {
				return model.ErrSaleInput
			}
		}
		return cmd.ValidateRuleTarget(tx)
	})
	if err != nil {
		salePricingError(c, err)
		return
	}
	common.ApiSuccess(c, row)
}

func GetSalePriceHistory(c *gin.Context) {
	id, err := strconv.Atoi(c.Query("user_id"))
	if err != nil {
		salePricingError(c, model.ErrSaleInput)
		return
	}
	start, startErr := strconv.ParseInt(c.DefaultQuery("start", "0"), 10, 64)
	end, endErr := strconv.ParseInt(c.DefaultQuery("end", "0"), 10, 64)
	if startErr != nil || endErr != nil {
		salePricingError(c, model.ErrSaleInput)
		return
	}
	page := common.GetPageQuery(c)
	rows, total, processed, err := model.ListSaleChanges(c.Request.Context(), id, c.GetInt("role"), c.Query("model"), start, end, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		salePricingError(c, err)
		return
	}
	page.SetItems(rows)
	page.SetTotal(int(total))
	common.ApiSuccess(c, gin.H{"page": page, "processed_through": processed})
}
