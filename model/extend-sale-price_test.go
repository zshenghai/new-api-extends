package model

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSalePriceRulesAndHistory(t *testing.T) {
	ctx := context.Background()
	const env = "TEST_SALES_MODEL_DISPOSABLE_DSN"
	var db *gorm.DB
	var err error
	dbType := common.DatabaseTypeSQLite
	versionQuery := "SELECT sqlite_version()"
	if os.Getenv(env) != "" {
		db, dbType, err = chooseDB(env, false)
		versionQuery = "SELECT version()"
	} else {
		db, err = gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "sales.db")+"?_pragma=busy_timeout(5000)"), &gorm.Config{})
	}
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	require.False(t, db.Migrator().HasTable(&User{}), "use a fresh disposable database")
	var version string
	require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
	t.Log(dbType, version)
	prevDB, prevSaleDB, prevType := DB, saleRuntimeDB.Load(), common.MainDatabaseType()
	DB = db
	saleRuntimeDB.Store(db)
	common.SetMainDatabaseType(dbType)
	t.Cleanup(func() { DB = prevDB; saleRuntimeDB.Store(prevSaleDB); common.SetMainDatabaseType(prevType) })

	require.NoError(t, db.AutoMigrate(&User{}, &Token{}, &Task{}))
	groupUser := User{Username: "group-client", Group: "vip", AffCode: "a1"}
	specialUser := User{Username: "special-client", Group: "vip", AffCode: "a2"}
	require.NoError(t, db.Create(&groupUser).Error)
	require.NoError(t, db.Create(&specialUser).Error)
	legacyKey := Token{UserId: specialUser.Id, Group: "old-route", Key: "test-key", ModelLimitsEnabled: true, ModelLimits: "model-B"}
	require.NoError(t, db.Create(&legacyKey).Error)
	legacyTask := Task{UserId: specialUser.Id, TaskID: "legacy-task", Quota: 68}
	require.NoError(t, db.Create(&legacyTask).Error)
	require.NoError(t, migrateSalePrices(db))
	require.NoError(t, migrateSalePrices(db))
	var savedKey Token
	var savedTask Task
	require.NoError(t, db.First(&savedKey, legacyKey.Id).Error)
	require.NoError(t, db.First(&savedTask, legacyTask.ID).Error)
	assert.Equal(t, "old-route", savedKey.Group)
	assert.Equal(t, "model-B", savedKey.ModelLimits)
	assert.Equal(t, 68, savedTask.Quota)

	save := func(cmd SaleCommand) ForkSalePrice {
		t.Helper()
		row, err := SaveSaleCommand(ctx, cmd, 99, common.RoleAdminUser, nil)
		require.NoError(t, err)
		return row
	}
	const modelName = "model-B"
	now, err := saleDatabaseTime(db)
	require.NoError(t, err)
	// Put the expiration at a UTC day boundary without waiting for wall time.
	start := (now/86400+2)*86400 - 3
	_, err = SaveSaleCommand(ctx, SaleCommand{OperationID: "invalid-auto", Group: "auto", Action: "set", Model: modelName, Ratio: "0.4"}, 99, common.RoleAdminUser, nil)
	require.ErrorIs(t, err, ErrSaleInput)
	buyer := User{Username: "default-client", Group: "default", AffCode: "a3"}
	require.NoError(t, db.Create(&buyer).Error)
	legacy := ForkSalePrice{RecordKind: saleGroupRule, RecordKey: saleKey(saleGroupRule, 0, "default", modelName, now),
		ScopeKey: new(saleKey(saleGroupRule, 0, "default")), ModelKey: new(saleKey(modelName)), OriginModelName: new(modelName),
		GroupName: new("default"), OperatorID: new(99), OperationID: new("ignored-default"), Action: new("set"), RatioScaled: new(int64(400_000_000_000)), EffectiveAt: &now}
	require.NoError(t, db.Create(&legacy).Error)
	preview, rules, err := PreviewSaleQuotes(ctx, 0, common.RoleAdminUser, "default", []string{modelName})
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Equal(t, SaleRatioOne, preview.Quotes[modelName].RatioScaled)
	discount := save(SaleCommand{OperationID: "new-default", Group: "default", Model: modelName, Action: "set", Ratio: "0.72", EffectiveAt: start, EndsAt: start + 2})
	save(SaleCommand{OperationID: "register-list-price", UserID: specialUser.Id, Model: "full", Action: "clear", OpeningOnly: true})
	initial := saleKey("test-enable", now)
	require.NoError(t, db.Create(&ForkSalePrice{RecordKind: saleActivation, RecordKey: initial, Action: new("enable"),
		OperationID: &initial, EffectiveAt: new(start + 1), CreatedAt: now}).Error)
	for _, user := range []User{groupUser, specialUser, buyer} {
		require.NoError(t, insertSaleMembership(db, user.Id, "", user.Group, 0, start+1, saleKey("initial", user.Id)))
	}
	g := save(SaleCommand{OperationID: "vip80", Group: "vip", Model: modelName, Action: "set", Ratio: "0.80", EffectiveAt: start})
	u := save(SaleCommand{OperationID: "special65", UserID: specialUser.Id, Model: modelName, Action: "set", Ratio: "0.650000000000", EffectiveAt: start, EndsAt: start + 3})
	second := SaleCommand{OperationID: "vip70", ExpectedVersion: g.ID, Group: "vip", Model: modelName, Action: "set", Ratio: "0.70", EffectiveAt: start + 2}
	g2 := save(second)
	assert.Equal(t, g2.ID, save(second).ID)
	second.Ratio = "0.71"
	_, err = SaveSaleCommand(ctx, second, 99, common.RoleAdminUser, nil)
	require.ErrorIs(t, err, ErrSaleConflict)
	for _, invalid := range []string{"0", "-0.5", "1.000000000001", "0.0000000000001", "68e-2"} {
		_, err := ParseSaleRatio(invalid)
		assert.ErrorIs(t, err, ErrSaleInput)
	}
	one, err := ParseSaleRatio("0.000000000001")
	require.NoError(t, err)
	assert.EqualValues(t, 1, one)

	for _, tc := range []struct {
		id   int
		at   int64
		want int64
	}{
		{groupUser.Id, start + 2, 700_000_000_000},
		{specialUser.Id, start + 2, 650_000_000_000},
		{specialUser.Id, start + 3, 700_000_000_000},
	} {
		quotes, err := readSaleQuotes(db, tc.id, nil, []string{modelName, "MODEL-B", "new-model"}, tc.at, false)
		require.NoError(t, err)
		assert.Equal(t, tc.want, quotes.Quotes[modelName].RatioScaled)
		assert.Equal(t, SaleRatioOne, quotes.Quotes["MODEL-B"].RatioScaled)
		assert.Equal(t, SaleRatioOne, quotes.Quotes["new-model"].RatioScaled)
	}
	replayThrough := func(cutoff int64) error {
		for {
			more, err := processSaleHistoryPage(ctx, cutoff)
			if err != nil || !more {
				return err
			}
		}
	}
	require.NoError(t, replayThrough(start+2))
	changes, _, _, err := ListSaleChanges(ctx, buyer.Id, common.RoleAdminUser, modelName, 0, 0, 0, 10)
	require.NoError(t, err)
	require.Len(t, changes, 2)
	assert.Equal(t, discount.ID, *changes[1].MatchedRuleID)
	assert.EqualValues(t, 720_000_000_000, *changes[1].RatioScaled)
	assert.Equal(t, SaleRatioOne, *changes[0].RatioScaled)
	openingRows, _, _, err := ListSaleChanges(ctx, specialUser.Id, common.RoleAdminUser, "full", 0, 0, 0, 10)
	require.NoError(t, err)
	require.Len(t, openingRows, 1)
	assert.Equal(t, SaleRatioOne, *openingRows[0].RatioScaled)
	assert.Nil(t, openingRows[0].OldRatioScaled)
	assert.Nil(t, openingRows[0].MatchedRuleID)
	// Two workers resume the same persisted history after the cross-day expiry.
	var wait sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wait.Go(func() { results <- replayThrough(start + 4) })
	}
	wait.Wait()
	for range 2 {
		require.NoError(t, <-results)
	}
	rows, total, through, err := ListSaleChanges(ctx, specialUser.Id, common.RoleAdminUser, modelName, 0, 0, 0, 10)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.EqualValues(t, 2, total)
	assert.Equal(t, start+4, through)
	assert.Equal(t, u.ID, *rows[0].SourceID)
	assert.EqualValues(t, 650_000_000_000, *rows[0].OldRatioScaled)
	assert.EqualValues(t, 700_000_000_000, *rows[0].RatioScaled)
	assert.Equal(t, "end", *rows[0].Boundary)
	assert.Equal(t, "opening", *rows[1].Boundary)
	rows, _, _, err = ListSaleChanges(ctx, groupUser.Id, common.RoleAdminUser, modelName, 0, 0, 0, 10)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.EqualValues(t, 800_000_000_000, *rows[0].OldRatioScaled)
	assert.EqualValues(t, 700_000_000_000, *rows[0].RatioScaled)

	for _, op := range []string{"race-one", "race-two"} {
		wait.Go(func() {
			_, err := SaveSaleCommand(ctx, SaleCommand{OperationID: op, ExpectedVersion: g2.ID, Group: "vip", Model: modelName,
				Action: "set", Ratio: "0.75", EffectiveAt: start + 5}, 99, common.RoleAdminUser, nil)
			results <- err
		})
	}
	wait.Wait()
	close(results)
	var passed, conflicted int
	for err := range results {
		if err == nil {
			passed++
		} else if assert.ErrorIs(t, err, ErrSaleConflict) {
			conflicted++
		}
	}
	assert.Equal(t, 1, passed)
	assert.Equal(t, 1, conflicted)

	// Explicit 1 wins under customer-first; clear and expiry are not undiscounted overrides.
	current, err := readSaleQuotes(db, specialUser.Id, nil, nil, now, true)
	require.NoError(t, err)
	policy := save(SaleCommand{OperationID: "test-policy", Policy: SaleCustomerFirst, ExpectedVersion: current.Policy.ID})
	full := save(SaleCommand{OperationID: "special-full", ExpectedVersion: u.ID, UserID: specialUser.Id, Model: modelName,
		Action: "set", Ratio: "1", EffectiveAt: start + 6, EndsAt: start + 8})
	cleared := save(SaleCommand{OperationID: "clear-special", ExpectedVersion: full.ID, UserID: specialUser.Id, Model: modelName,
		Action: "clear", EffectiveAt: start + 9})
	var lastGroupVersion int64
	for _, tc := range []struct{ at, ratio, matched int64 }{
		{start + 6, SaleRatioOne, full.ID}, {start + 8, 750_000_000_000, 0}, {start + 9, 750_000_000_000, 0},
	} {
		quotes, err := readSaleQuotes(db, specialUser.Id, nil, []string{modelName}, tc.at, false)
		require.NoError(t, err)
		quote := quotes.Quotes[modelName]
		lastGroupVersion = quote.GroupRuleID
		assert.Equal(t, policy.ID, quote.PolicyID)
		assert.Equal(t, tc.ratio, quote.RatioScaled)
		if tc.matched != 0 {
			assert.Equal(t, tc.matched, quote.MatchedRuleID)
		} else {
			assert.Equal(t, quote.GroupRuleID, quote.MatchedRuleID)
		}
	}

	// With a 0.50 group price and a 0.55 special price, policy changes the
	// effective price until cancellation. Synthetic policy facts fix the clock.
	special := save(SaleCommand{OperationID: "special55", ExpectedVersion: cleared.ID, UserID: specialUser.Id, Model: modelName,
		Action: "set", Ratio: "0.55", EffectiveAt: start + 10})
	save(SaleCommand{OperationID: "vip50", ExpectedVersion: lastGroupVersion, Group: "vip", Model: modelName,
		Action: "set", Ratio: "0.50", EffectiveAt: start + 10})
	save(SaleCommand{OperationID: "clear-55", ExpectedVersion: special.ID, UserID: specialUser.Id, Model: modelName,
		Action: "clear", EffectiveAt: start + 12})
	for i, strategy := range []string{SaleMinRatio, SaleCustomerFirst} {
		at := start + 10 + int64(i)
		key := saleKey(salePolicy, at)
		require.NoError(t, db.Create(&ForkSalePrice{RecordKind: salePolicy, RecordKey: key, Policy: &strategy,
			OperationID: &key, EffectiveAt: &at, CreatedAt: now}).Error)
	}
	for i, want := range []int64{500_000_000_000, 550_000_000_000, 500_000_000_000} {
		quotes, err := readSaleQuotes(db, specialUser.Id, nil, []string{modelName}, start+10+int64(i), false)
		require.NoError(t, err)
		assert.Equal(t, want, quotes.Quotes[modelName].RatioScaled)
	}

	// Cancelling one scheduled version leaves both the current and later rule intact.
	first := save(SaleCommand{OperationID: "active", Group: "vip", Model: "scheduled", Action: "set", Ratio: "0.8", EffectiveAt: start + 13})
	future := save(SaleCommand{OperationID: "future", Group: "vip", Model: "scheduled", Action: "set", Ratio: "0.4", EffectiveAt: start + 14, ExpectedVersion: first.ID})
	later := save(SaleCommand{OperationID: "later", Group: "vip", Model: "scheduled", Action: "set", Ratio: "0.6", EffectiveAt: start + 16, ExpectedVersion: future.ID})
	cancel := SaleCommand{OperationID: "cancel-future", Group: "vip", Model: "scheduled", Action: "clear", CancelID: future.ID, ExpectedVersion: later.ID}
	cancelled := save(cancel)
	assert.Equal(t, cancelled.ID, save(cancel).ID)
	cancel.ExpectedVersion = cancelled.ID
	cancel.OperationID = "second-cancel"
	_, err = SaveSaleCommand(ctx, cancel, 99, common.RoleAdminUser, nil)
	require.ErrorIs(t, err, ErrSaleConflict)
	for i, want := range []int64{first.ID, first.ID, first.ID, later.ID} {
		q, err := readSaleQuotes(db, groupUser.Id, nil, []string{"scheduled"}, start+13+int64(i), false)
		require.NoError(t, err)
		assert.Equal(t, want, q.Quotes["scheduled"].MatchedRuleID)
	}
	// The later inserted personal rule does not cause the actual change.
	policyAt := start + 17
	key := saleKey("min-policy", policyAt)
	require.NoError(t, db.Create(&ForkSalePrice{RecordKind: salePolicy, RecordKey: key, Policy: new(SaleMinRatio), OperationID: &key, EffectiveAt: &policyAt, CreatedAt: now}).Error)
	winner := save(SaleCommand{OperationID: "winner", Group: "vip", Model: "tie", Action: "set", Ratio: "0.6", EffectiveAt: start + 18})
	_, err = SaveSaleCommand(ctx, SaleCommand{OperationID: "ignored", UserID: specialUser.Id, Model: "tie", Action: "set", Ratio: "0.8", EffectiveAt: start + 18}, 98, common.RoleAdminUser, nil)
	require.NoError(t, err)
	require.NoError(t, replayThrough(start+18))
	changes, _, _, err = ListSaleChanges(ctx, specialUser.Id, common.RoleAdminUser, "tie", 0, 0, 0, 10)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, winner.ID, *changes[0].SourceID)
	assert.Equal(t, 99, *changes[0].OperatorID)
	changes, _, _, err = ListSaleChanges(ctx, groupUser.Id, common.RoleAdminUser, "scheduled", 0, 0, 0, 10)
	require.NoError(t, err)
	require.Len(t, changes, 2)
	assert.Equal(t, later.ID, *changes[0].SourceID)

	// A late joiner gets the effective group price even without a request.
	joined := User{Username: "joined", Group: "vip", AffCode: "joining"}
	require.NoError(t, db.Create(&joined).Error)
	require.NoError(t, insertSaleMembership(db, joined.Id, "", "vip", 0, start+19, saleKey("join", joined.Id)))
	require.NoError(t, insertSaleMembership(db, joined.Id, "vip", "", saleDeparture, start+20, saleKey("leave", joined.Id)))
	save(SaleCommand{OperationID: "after-departure", Group: "vip", Model: "tie", Action: "set", Ratio: "0.5", EffectiveAt: start + 21, ExpectedVersion: winner.ID})
	require.NoError(t, replayThrough(start+21))
	changes, _, _, err = ListSaleChanges(ctx, joined.Id, common.RoleAdminUser, "tie", 0, 0, 0, 10)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, "opening", *changes[0].Boundary)
	assert.Nil(t, changes[0].OldRatioScaled)
	assert.EqualValues(t, 600_000_000_000, *changes[0].RatioScaled)
	require.NoError(t, db.Delete(&joined).Error)
	_, err = SaveSaleCommand(ctx, SaleCommand{OperationID: "deleted-customer", UserID: joined.Id, Model: "tie", Action: "set", Ratio: "0.4"}, 99, common.RoleAdminUser, nil)
	require.ErrorIs(t, err, ErrSaleForbidden)
	changes, _, _, err = ListSaleChanges(ctx, joined.Id, common.RoleAdminUser, "tie", 0, 0, 0, 10)
	require.NoError(t, err)
	assert.Len(t, changes, 1)

	// The test cursor has advanced into the future. A personal history must still
	// stop at database time, exclude other users, and close on deactivation.
	history, err := PersonalRatioHistory(ctx, buyer.Id, modelName)
	require.NoError(t, err)
	require.Empty(t, history)
	for _, id := range []int{buyer.Id, specialUser.Id} {
		require.NoError(t, db.Create(&ForkSalePrice{
			RecordKind: salePriceChange, RecordKey: saleKey("past", id), ScopeKey: new(saleKey(salePriceChange, id, modelName)),
			UserID: &id, OriginModelName: new(modelName), RatioScaled: new(int64(300_000_000_000)), EffectiveAt: new(now - 60),
			SourceID: &discount.ID, PolicyID: &policy.ID, Boundary: new("opening"),
		}).Error)
	}
	require.NoError(t, db.Create(&ForkSalePrice{
		RecordKind: saleActivation, RecordKey: saleKey("past-disable"), Action: new("disable"),
		OperationID: new("past-disable"), EffectiveAt: new(now - 30),
	}).Error)
	history, err = PersonalRatioHistory(ctx, buyer.Id, modelName)
	require.NoError(t, err)
	require.Equal(t, []ModelRatio{{ModelName: modelName, Ratio: new(0.3), EffectiveAt: now - 60, EndsAt: now - 30}}, history)
	page := ModelRatioPage{Enabled: true, Items: []ModelRatio{{ModelName: modelName, Ratio: new(0.3), EffectiveAt: now - 120}}}
	require.NoError(t, page.applySaleStarts(db, buyer.Id, now-40))
	assert.Equal(t, now-60, page.Items[0].EffectiveAt)
}
