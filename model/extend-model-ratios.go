package model

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

type RatioQuery struct {
	Purchase                                       bool
	View, Keyword, Filter, Scope, Group, ModelName string
	Role, UserID, ChannelID, Offset, Limit         int
}

type RatioOption struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
}

type LegacyRoute struct {
	Group string  `json:"group"`
	Ratio float64 `json:"ratio"`
}
type ModelRatio struct {
	Routes       []string      `json:"-"`
	Available    *bool         `json:"available,omitempty"`
	HasBasePrice *bool         `json:"has_base_price,omitempty"`
	LegacyRoutes []LegacyRoute `json:"legacy_routes,omitempty"`
	ModelName    string        `json:"model_name"`
	Ratio        *float64      `json:"ratio,omitempty"`
	EffectiveAt  int64         `json:"effective_at"`
	EndsAt       int64         `json:"ends_at"`
	UserID       int           `json:"user_id,omitempty"`
	Username     string        `json:"username,omitempty"`
	Group        string        `json:"group,omitempty"`
	GroupRatio   *float64      `json:"group_ratio,omitempty"`
	UserRatio    *float64      `json:"user_ratio,omitempty"`
	ChannelID    int           `json:"channel_id,omitempty"`
	ChannelName  string        `json:"channel_name,omitempty"`
	UniformRatio *float64      `json:"uniform_ratio,omitempty"`
	ModelRatio   *float64      `json:"model_ratio,omitempty"`
	Version      int64         `json:"version"`
}

type ModelRatioPage struct {
	Items        []ModelRatio `json:"items"`
	Total        int64        `json:"total"`
	Enabled      bool         `json:"enabled"`
	UniformRatio *float64     `json:"uniform_ratio,omitempty"`
	Version      int64        `json:"version"`
}

func (q RatioQuery) matches(name string) bool {
	return strings.Contains(strings.ToLower(name), strings.ToLower(q.Keyword))
}

func (q RatioQuery) modelNames(names map[string]bool) []string {
	filtered := make([]string, 0, len(names))
	for name := range names {
		if validSaleName(name, 255) && q.matches(name) {
			filtered = append(filtered, name)
		}
	}
	slices.Sort(filtered)
	return filtered
}

func (q RatioQuery) bounds(total int) (int, int) {
	return min(total, q.Offset), min(total, q.Offset+q.Limit)
}

func (q RatioQuery) CostObjects(ctx context.Context) ([]RatioOption, int64, error) {
	return q.listObjects(DB.WithContext(ctx).Unscoped(), true)
}
func (q RatioQuery) objects(tx *gorm.DB) ([]RatioOption, int64, error) {
	return q.listObjects(tx, false)
}
func (q RatioQuery) listObjects(tx *gorm.DB, cost bool) (options []RatioOption, total int64, err error) {
	options = make([]RatioOption, 0)
	var query *gorm.DB
	name := "name"
	switch q.View {
	case "users":
		name = "username"
		query = tx.Model(&User{}).Select("id, username AS name, " + commonGroupCol)
		if cost {
			query = query.Select("id, username AS name")
		} else if q.Role != common.RoleRootUser {
			query = query.Where("role < ?", q.Role)
		}
	case "channels":
		query = tx.Model(&Channel{}).Select("id", "name")
	default:
		return nil, 0, ErrSaleInput
	}
	if q.Keyword != "" {
		pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(q.Keyword)) + "%"
		id, _ := strconv.Atoi(q.Keyword)
		query = query.Where("(LOWER("+name+") LIKE ? ESCAPE '!' OR id = ?)", pattern, id)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err = query.Order("id").Offset(q.Offset).Limit(q.Limit).Find(&options).Error
	return options, total, err
}

func platformRatioModels(tx *gorm.DB) (map[string]bool, error) {
	var models, abilities []string
	if err := tx.Model(&Model{}).Pluck("model_name", &models).Error; err != nil {
		return nil, err
	}
	if err := tx.Model(&Ability{}).Pluck("model", &abilities).Error; err != nil {
		return nil, err
	}
	names := make(map[string]bool)
	for _, name := range append(models, abilities...) {
		names[name] = true
	}
	return names, nil
}

func (q RatioQuery) Options(ctx context.Context, groups map[string]float64) ([]RatioOption, int64, error) {
	db := DB.WithContext(ctx)
	if q.View == "users" || q.View == "channels" {
		return q.objects(db)
	}
	names := make(map[string]bool)
	switch q.View {
	case "groups":
		for group := range groups {
			if group != "auto" {
				names[group] = true
			}
		}
	case "models":
		var err error
		names, err = platformRatioModels(db)
		if err != nil {
			return nil, 0, err
		}
		if !q.Purchase {
			break
		}
		var archived []ChannelCostAudit
		if err := db.Distinct("model_key", "model_name").Find(&archived).Error; err != nil {
			return nil, 0, err
		}
		for _, row := range archived {
			names[row.ModelName] = true
		}
	default:
		return nil, 0, ErrSaleInput
	}
	filtered := q.modelNames(names)
	from, to := q.bounds(len(filtered))
	options := make([]RatioOption, 0, to-from)
	for _, name := range filtered[from:to] {
		options = append(options, RatioOption{Name: name})
	}
	return options, int64(len(filtered)), nil
}

func (q RatioQuery) ChannelPage(ctx context.Context) (page ModelRatioPage, err error) {
	var names map[string]bool
	if q.View == "channel" {
		if q.ChannelID <= 0 {
			return page, ErrSaleInput
		}
		if q.Scope == "history" {
			names, err = usedChannelModels(ctx, q.ChannelID)
			if err != nil {
				return page, err
			}
		}
	} else if q.View != "channels" || !validSaleName(q.ModelName, 255) {
		return page, ErrSaleInput
	}
	err = withSaleSnapshot(ctx, func(tx *gorm.DB, now int64) error {
		page.Items = make([]ModelRatio, 0)
		page.Enabled = true
		var channelIDs []int
		if q.View == "channel" {
			var channel Channel
			if err := tx.Select("id", "name", "models").First(&channel, q.ChannelID).Error; err != nil {
				return err
			}
			switch q.Scope {
			case "current":
				names = make(map[string]bool)
				for _, name := range channel.GetModels() {
					names[name] = true
				}
			case "history":
			case "all":
				var err error
				names, err = platformRatioModels(tx)
				if err != nil {
					return err
				}
				for _, name := range channel.GetModels() {
					names[name] = true
				}
				if !q.Purchase {
					break
				}
				var archived []ChannelCostAudit
				if err := tx.Distinct("model_name", "model_key").Where("channel_id = ?", q.ChannelID).Find(&archived).Error; err != nil {
					return err
				}
				for _, row := range archived {
					names[row.ModelName] = true
				}
			default:
				return ErrSaleInput
			}
			filtered := q.modelNames(names)
			page.Total = int64(len(filtered))
			from, to := q.bounds(len(filtered))
			for _, name := range filtered[from:to] {
				page.Items = append(page.Items, ModelRatio{ChannelID: channel.Id, ChannelName: channel.Name, ModelName: name})
			}
			channelIDs = []int{q.ChannelID}
		} else {
			options, total, err := q.objects(tx)
			if err != nil {
				return err
			}
			page.Total = total
			for _, o := range options {
				channelIDs = append(channelIDs, o.ID)
				page.Items = append(page.Items, ModelRatio{ChannelID: o.ID, ChannelName: o.Name, ModelName: q.ModelName})
			}
		}
		var versions []struct {
			ChannelID int
			Version   int64
		}
		if err := tx.Model(&ChannelCostAudit{}).Select("channel_id, MAX(id) AS version").Where("channel_id IN ?", channelIDs).Group("channel_id").Scan(&versions).Error; err != nil {
			return err
		}
		latest := make(map[int]int64)
		for _, v := range versions {
			latest[v.ChannelID] = v.Version
		}
		keys := []string{saleKey("")}
		if q.View == "channels" {
			keys = append(keys, saleKey(q.ModelName))
		} else {
			for _, row := range page.Items {
				keys = append(keys, saleKey(row.ModelName))
			}
		}
		snapshot, err := loadCostRules(tx.Where("channel_id IN ? AND model_key IN ?", channelIDs, keys))
		if err != nil {
			return err
		}
		if q.View == "channel" {
			uniform, _, _ := snapshot.Lookup(q.ChannelID, "", now)
			page.UniformRatio = new(uniform.InexactFloat64())
			page.Version = latest[q.ChannelID]
		}
		for i := range page.Items {
			row := &page.Items[i]
			row.Version = latest[row.ChannelID]
			uniform, _, _ := snapshot.Lookup(row.ChannelID, "", now)
			ratio, from, to := snapshot.Lookup(row.ChannelID, row.ModelName, now)
			row.UniformRatio = new(uniform.InexactFloat64())
			row.Ratio, row.EffectiveAt, row.EndsAt = new(ratio.InexactFloat64()), from, to
			if _, active := costRuleAt(snapshot[row.ChannelID][row.ModelName], now); active {
				row.ModelRatio = row.Ratio
			}
		}
		return nil
	})
	return page, err
}

func (row *ModelRatio) applySale(quote SaleQuote, rule ForkSalePrice, activation ForkSalePrice, personal bool) {
	row.Ratio = new(quote.Ratio())
	if rule.EffectiveAt != nil {
		row.EffectiveAt = *rule.EffectiveAt
	}
	if activation.EffectiveAt != nil && activation.Action != nil && *activation.Action == "enable" {
		row.EffectiveAt = max(row.EffectiveAt, *activation.EffectiveAt)
	}
	if rule.EndsAt != nil {
		row.EndsAt = *rule.EndsAt
	}
	if personal {
		return
	}
	row.GroupRatio = new(1.0)
	if quote.GroupRatio != nil {
		row.GroupRatio = new(float64(*quote.GroupRatio) / float64(SaleRatioOne))
	}
	if quote.CustomerRatio != nil {
		row.UserRatio = new(float64(*quote.CustomerRatio) / float64(SaleRatioOne))
	}
}

// A price can revert to an older rule after expiry, cancellation or a group change.
// Use the last committed change for the start of this effective period.
func (page ModelRatioPage) applySaleStarts(tx *gorm.DB, personalID int, at int64) error {
	if !page.Enabled || len(page.Items) == 0 {
		return nil
	}
	scopes := make(map[string]int, len(page.Items))
	for i, row := range page.Items {
		id := row.UserID
		if personalID > 0 {
			id = personalID
		}
		if id > 0 && row.Ratio != nil {
			scopes[saleKey(salePriceChange, id, row.ModelName)] = i
		}
	}
	if len(scopes) == 0 {
		return nil
	}
	cursor, err := readSaleCursor(tx)
	if err != nil {
		return err
	}
	var starts []struct {
		ScopeKey    string
		EffectiveAt int64
	}
	if err := tx.Model(&ForkSalePrice{}).Select("scope_key, MAX(effective_at) AS effective_at").
		Where("record_kind = ? AND scope_key IN ? AND effective_at <= ?", salePriceChange, slices.Collect(maps.Keys(scopes)), min(at, cursor.Through)).
		Group("scope_key").Scan(&starts).Error; err != nil {
		return err
	}
	for _, start := range starts {
		row := &page.Items[scopes[start.ScopeKey]]
		row.EffectiveAt = max(row.EffectiveAt, start.EffectiveAt)
	}
	return nil
}

func (q RatioQuery) UsersPage(ctx context.Context) (page ModelRatioPage, err error) {
	if !validSaleName(q.ModelName, 255) {
		return page, ErrSaleInput
	}
	err = withSaleSnapshot(ctx, func(tx *gorm.DB, at int64) error {
		options, total, err := q.objects(tx)
		if err != nil {
			return err
		}
		page.Total = total
		state, err := readSaleQuotes(tx, 0, nil, nil, at, true)
		if err != nil {
			return err
		}
		page.Enabled = state.Enabled
		page.Items = make([]ModelRatio, 0, len(options))
		scopes := make(map[string]bool)
		for _, u := range options {
			group := u.Group
			if group == "" {
				group = SaleDefaultRoute
			}
			scopes[saleScope(saleUserRule, u.ID, "")] = true
			scopes[saleScope(saleGroupRule, 0, group)] = true
			page.Items = append(page.Items, ModelRatio{UserID: u.ID, Username: u.Name, Group: group, ModelName: q.ModelName})
		}
		var rows []ForkSalePrice
		if err := tx.Where("record_kind IN ? AND scope_key IN ? AND model_key = ? AND effective_at <= ?", saleRuleKinds, slices.Collect(maps.Keys(scopes)), saleKey(q.ModelName), at).
			Where(activeSaleVersions, at, at).Order("effective_at, id").Find(&rows).Error; err != nil {
			return err
		}
		active := make(map[string]ForkSalePrice)
		for _, r := range rows {
			if *r.OriginModelName == q.ModelName && (r.GroupName == nil || *r.GroupName != "auto") {
				active[*r.ScopeKey] = r
			}
		}
		for i := range page.Items {
			row := &page.Items[i]
			group := active[saleScope(saleGroupRule, 0, row.Group)]
			user := active[saleScope(saleUserRule, row.UserID, "")]
			quote := selectSaleQuote(q.ModelName, at, state.Activation, state.Policy, group, user)
			var matched ForkSalePrice
			if quote.MatchedRuleID == group.ID {
				matched = group
			}
			if quote.MatchedRuleID == user.ID {
				matched = user
			}
			row.applySale(quote, matched, state.Activation, false)
		}
		return page.applySaleStarts(tx, 0, at)
	})
	return page, err
}

func (q RatioQuery) SalePage(ctx context.Context, visible map[string]bool, usableGroups func(string) []string) (page ModelRatioPage, err error) {
	var quotes SaleQuotes
	var routes map[string][]string
	var names []string
	switch q.View {
	case "user":
		if q.UserID <= 0 {
			return page, ErrSaleInput
		}
		quotes, routes, err = PreviewCustomerSaleModels(ctx, q.UserID, q.Role, usableGroups)
		if err != nil {
			return page, err
		}
		for name := range routes {
			if !q.matches(name) {
				continue
			}
			set := quotes.Quotes[name].CustomerRatio != nil
			if q.Filter == "set" && !set || q.Filter == "unset" && set {
				continue
			}
			names = append(names, name)
		}
		slices.Sort(names)
	case "group":
		if q.Group == "auto" || !validSaleName(q.Group, 64) {
			return page, ErrSaleInput
		}
		err = withSaleSnapshot(ctx, func(tx *gorm.DB, now int64) error {
			models, err := platformRatioModels(tx)
			if err != nil {
				return err
			}
			var old []ForkSalePrice
			if err := tx.Select("origin_model_name", "model_key").Distinct().Where("record_kind = ? AND scope_key = ?", saleGroupRule, saleScope(saleGroupRule, 0, q.Group)).Find(&old).Error; err != nil {
				return err
			}
			for _, r := range old {
				models[*r.OriginModelName] = true
			}
			names = q.modelNames(models)
			from, to := q.bounds(len(names))
			quotes, err = readSaleQuotes(tx, 0, &q.Group, names[from:to], now, true)
			return err
		})
	case "self":
		if q.UserID <= 0 {
			return page, ErrSaleForbidden
		}
		names = q.modelNames(visible)
		from, to := q.bounds(len(names))
		quotes, err = CurrentSaleQuotes(ctx, q.UserID, names[from:to])
	default:
		return page, ErrSaleInput
	}
	if err != nil {
		return page, err
	}
	page.Enabled = quotes.Enabled
	page.Total = int64(len(names))
	from, to := q.bounds(len(names))
	names = names[from:to]
	ids := make([]int64, 0, len(names))
	for _, name := range names {
		if id := quotes.Quotes[name].MatchedRuleID; id != 0 {
			ids = append(ids, id)
		}
	}
	// Rules are immutable. Resolve dates for this page only, without returning future versions.
	matched := make(map[int64]ForkSalePrice)
	if len(ids) > 0 {
		var rows []ForkSalePrice
		if err := DB.WithContext(ctx).Select("id", "effective_at", "ends_at").Find(&rows, ids).Error; err != nil {
			return page, err
		}
		for _, row := range rows {
			matched[row.ID] = row
		}
	}
	page.Items = make([]ModelRatio, 0, len(names))
	for _, name := range names {
		row := ModelRatio{ModelName: name}
		if q.View != "self" {
			row.UserID, row.Group = q.UserID, quotes.Group
			row.Routes = routes[name]
		}
		if q.View != "self" || quotes.Enabled && visible[name] {
			quote := quotes.Quotes[name]
			row.applySale(quote, matched[quote.MatchedRuleID], quotes.Activation, q.View == "self")
		}
		page.Items = append(page.Items, row)
	}
	return page, page.applySaleStarts(DB.WithContext(ctx), q.UserID, quotes.At)
}

// Only committed final prices may leave the user's history endpoint. A deactivation
// closes the preceding period even if the same discount is enabled again later.
func PersonalRatioHistory(ctx context.Context, userID int, name string) (out []ModelRatio, err error) {
	if userID <= 0 || !validSaleName(name, 255) {
		return nil, ErrSaleInput
	}
	out = make([]ModelRatio, 0)
	err = withSaleSnapshot(ctx, func(tx *gorm.DB, at int64) error {
		cursor, err := readSaleCursor(tx)
		if err != nil {
			return err
		}
		var events []ForkSalePrice
		if err := tx.Select("effective_at", "ratio_scaled", "record_kind").
			Where("effective_at > 0 AND effective_at <= ?", min(at, cursor.Through)).
			Where("(record_kind = ? AND user_id = ? AND scope_key = ?) OR (record_kind = ? AND action = ?) OR (record_kind = ? AND user_id = ? AND boundary = ?)", salePriceChange, userID, saleKey(salePriceChange, userID, name), saleActivation, "disable", saleMembership, userID, "end").
			Order("effective_at DESC, id DESC").Find(&events).Error; err != nil {
			return err
		}
		var end int64
		for _, event := range events {
			if event.RecordKind == salePriceChange {
				out = append(out, ModelRatio{ModelName: name, Ratio: new(float64(*event.RatioScaled) / float64(SaleRatioOne)), EffectiveAt: *event.EffectiveAt, EndsAt: end})
			}
			end = *event.EffectiveAt
		}
		return nil
	})
	return out, err
}
