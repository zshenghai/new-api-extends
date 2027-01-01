package controller

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func modelRatioResponse(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		common.ApiSuccess(c, data)
	case errors.Is(err, model.ErrSaleForbidden):
		common.ApiErrorStatus(c, http.StatusForbidden, common.NewMessage("Unauthorized, insufficient privileges"))
	case errors.Is(err, model.ErrSaleInput), errors.Is(err, gorm.ErrRecordNotFound):
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid model ratio parameters"))
	case errors.Is(err, model.ErrSaleConflict):
		common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("Model ratios changed or a scheduled rule overlaps. Refresh and retry."))
	default:
		common.ApiErrorStatus(c, http.StatusServiceUnavailable, common.NewMessage("Model ratios are temporarily unavailable"))
	}
}

func ratioQuery(c *gin.Context) (model.RatioQuery, bool) {
	q := model.RatioQuery{
		View: c.Query("view"), Role: c.GetInt("role"), Group: c.Query("group"), ModelName: c.Query("model_name"),
		Keyword: strings.TrimSpace(c.Query("keyword")), Filter: c.DefaultQuery("filter", "all"), Scope: c.DefaultQuery("scope", "current"),
	}
	var uerr, cerr error
	q.UserID, uerr = strconv.Atoi(c.DefaultQuery("user_id", "0"))
	q.ChannelID, cerr = strconv.Atoi(c.DefaultQuery("channel_id", "0"))
	p, perr := strconv.ParseInt(c.DefaultQuery("p", "1"), 10, 32)
	limit, lerr := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if uerr != nil || cerr != nil || perr != nil || lerr != nil || q.UserID < 0 || q.ChannelID < 0 || p < 1 || p > 10_000_000 ||
		limit <= 0 || limit > 100 || len(q.Keyword) > 1024 || q.Filter != "all" && q.Filter != "set" && q.Filter != "unset" {
		modelRatioResponse(c, nil, model.ErrSaleInput)
		return q, false
	}
	q.Offset, q.Limit = (int(p)-1)*limit, limit
	return q, true
}

func GetModelRatioOptions(c *gin.Context) {
	q, ok := ratioQuery(c)
	if !ok {
		return
	}
	q.View = c.Query("kind")
	q.Purchase = q.View == "models" && authz.Can(c.GetInt("id"), c.GetInt("role"), authz.PurchaseRead)
	items, total, err := q.Options(c.Request.Context(), ratio_setting.GetGroupRatioCopy())
	modelRatioResponse(c, gin.H{"items": items, "total": total}, err)
}

func GetModelRatios(c *gin.Context) {
	q, ok := ratioQuery(c)
	if !ok {
		return
	}
	var page model.ModelRatioPage
	var err error
	switch q.View {
	case "channel", "channels":
		q.Purchase = true // Both views require PurchaseRead at the route.
		page, err = q.ChannelPage(c.Request.Context())
	case "users":
		page, err = q.UsersPage(c.Request.Context())
	case "user", "group":
		if q.View == "group" {
			if !ratio_setting.ContainsGroupRatio(q.Group) {
				modelRatioResponse(c, nil, model.ErrSaleInput)
				return
			}
			q.UserID = 0
		}
		page, err = q.SalePage(c.Request.Context(), nil, saleCustomerGroups)
	default:
		err = model.ErrSaleInput
	}
	if err == nil && (q.View == "user" || q.View == "users") {
		pricing := map[string]model.Pricing{}
		for _, p := range model.GetPricing() {
			pricing[p.ModelName] = p
		}
		for i := range page.Items {
			r := &page.Items[i]
			item := pricing[r.ModelName]
			item.ModelName = r.ModelName
			groups := r.Routes
			if q.View == "users" {
				for _, g := range saleCustomerGroups(r.Group) {
					if slices.Contains(item.EnableGroup, g) {
						groups = append(groups, g)
					}
				}
			}
			available := len(groups) > 0
			priced := available && helper.HasConfiguredSaleBasePrice(item)
			r.Available = &available
			r.HasBasePrice = &priced
			if !page.Enabled && priced {
				r.LegacyRoutes = legacySaleRoutes(r.Group, groups)
			}
		}
	}
	modelRatioResponse(c, page, err)
}

func GetPersonalModelRatios(c *gin.Context) {
	if c.Request.URL.Query().Has("user_id") {
		modelRatioResponse(c, nil, model.ErrSaleForbidden)
		return
	}
	q, ok := ratioQuery(c)
	if !ok {
		return
	}
	q.View, q.UserID = "self", c.GetInt("id")
	group := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	pricing := filterPricingByUsableGroups(model.GetPricing(), service.GetUserUsableGroups(group))
	visible := make(map[string]bool, len(pricing))
	for _, item := range pricing {
		visible[item.ModelName] = helper.HasConfiguredSaleBasePrice(item)
	}
	if strings.HasSuffix(c.FullPath(), "/history") {
		if _, ok := visible[q.ModelName]; !ok {
			modelRatioResponse(c, nil, model.ErrSaleForbidden)
			return
		}
		rows, err := model.PersonalRatioHistory(c.Request.Context(), q.UserID, q.ModelName)
		modelRatioResponse(c, rows, err)
		return
	}
	page, err := q.SalePage(c.Request.Context(), visible, nil)
	modelRatioResponse(c, page, err)
}

func GetChannelCostHistory(c *gin.Context) {
	id, err := strconv.Atoi(c.Query("channel_id"))
	name, provided := c.GetQuery("model_name")
	if err != nil || !provided {
		modelRatioResponse(c, nil, model.ErrSaleInput)
		return
	}
	history, err := model.ReadChannelCostHistory(c.Request.Context(), id, name)
	modelRatioResponse(c, history, err)
}

func SaveChannelCostRatio(c *gin.Context) {
	var command model.ChannelCostCommand
	if err := common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10), &command); err != nil {
		modelRatioResponse(c, nil, model.ErrSaleInput)
		return
	}
	audit, err := command.Save(c.Request.Context(), c.GetInt("id"), c.GetInt("role"))
	modelRatioResponse(c, audit, err)
}
