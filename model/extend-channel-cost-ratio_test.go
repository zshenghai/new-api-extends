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

func TestChannelCostRatios(t *testing.T) {
	ctx := context.Background()
	const env = "TEST_COST_RATIO_DISPOSABLE_DSN"
	oldDB, oldLog, oldType, oldLogType := DB, LOG_DB, common.MainDatabaseType(), common.LogDatabaseType()
	t.Cleanup(func() { DB, LOG_DB = oldDB, oldLog; common.SetDatabaseTypes(oldType, oldLogType); initCol() })
	var err error
	dbType := common.DatabaseTypeSQLite
	versionSQL := "SELECT sqlite_version()"
	if os.Getenv(env) != "" {
		DB, dbType, err = chooseDB(env, false)
		versionSQL = "SELECT version()"
	} else {
		DB, err = gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "ratios.db")+"?_pragma=busy_timeout(5000)"), &gorm.Config{})
	}
	require.NoError(t, err)
	LOG_DB, err = gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "logs.db")), &gorm.Config{})
	require.NoError(t, err)
	common.SetDatabaseTypes(dbType, common.DatabaseTypeSQLite)
	initCol()
	for _, db := range []*gorm.DB{DB, LOG_DB} {
		pool, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, pool.Close()) })
	}
	var version string
	require.NoError(t, DB.Raw(versionSQL).Scan(&version).Error)
	t.Log(dbType, version)
	require.False(t, DB.Migrator().HasTable(&Channel{}), "use a fresh disposable database")
	require.NoError(t, DB.AutoMigrate(&Channel{}, &Model{}, &Ability{}))
	require.NoError(t, LOG_DB.AutoMigrate(&Log{}))
	channel := Channel{Name: "synthetic", Models: "A,a,B", Key: "synthetic"}
	require.NoError(t, DB.Create(&channel).Error)
	require.NoError(t, LOG_DB.Create(&Log{Type: LogTypeConsume, ChannelId: channel.Id, ModelName: "alias", Other: `{"admin_info":{"billing_model":"archived"}}`}).Error)
	migrate := func() {
		t.Helper()
		require.NoError(t, DB.AutoMigrate(&ChannelCostRatio{}, &ChannelCostAudit{}))
		require.True(t, DB.Migrator().HasIndex(&ChannelCostRatio{}, "uq_eccr_start"))
		require.True(t, DB.Migrator().HasIndex(&ChannelCostAudit{}, "uq_ecca_operation"))
	}
	migrate()
	cmd := ChannelCostCommand{ChannelID: channel.Id, ModelName: new(""), ExpectedVersion: new(int64(0)), OperationID: "first", Action: "set", EffectiveAt: 1, Ratio: "0.6"}
	for _, ratio := range []string{"", "-0.1", "1.000000000001", "0.0000000000001", "2", "NaN", "1e-1"} {
		invalid := cmd
		invalid.Ratio = ratio
		_, err := invalid.Save(ctx, 9, common.RoleAdminUser)
		require.ErrorIs(t, err, ErrSaleInput)
	}
	for _, name := range []*string{nil, new(" "), new("alias")} {
		invalid := cmd
		invalid.ModelName = name
		_, err := invalid.Save(ctx, 9, common.RoleAdminUser)
		require.ErrorIs(t, err, ErrSaleInput)
	}
	_, err = cmd.Save(ctx, 9, common.RoleCommonUser)
	require.ErrorIs(t, err, ErrSaleForbidden)
	race := func(command ChannelCostCommand) {
		t.Helper()
		var wg sync.WaitGroup
		results := make(chan error, 2)
		for _, suffix := range []string{"-one", "-two"} {
			wg.Go(func() {
				c := command
				c.OperationID += suffix
				_, err := c.Save(ctx, 9, common.RoleAdminUser)
				results <- err
			})
		}
		wg.Wait()
		close(results)
		successes := 0
		for err := range results {
			if err == nil {
				successes++
			} else {
				require.ErrorIs(t, err, ErrSaleConflict)
			}
		}
		require.Equal(t, 1, successes)
	}
	race(cmd)
	latest, err := channelCostVersion(DB, channel.Id)
	require.NoError(t, err)
	save := func(op, name, action, ratio string, from, to int64) ChannelCostAudit {
		t.Helper()
		c := ChannelCostCommand{ChannelID: channel.Id, ModelName: &name, OperationID: op, ExpectedVersion: new(latest), Action: action, Ratio: ratio, EffectiveAt: from, EndsAt: to, Remark: "test", Preview: true}
		preview, err := c.Save(ctx, 9, common.RoleAdminUser)
		require.NoError(t, err)
		require.Equal(t, latest, preview.ID)
		c.Preview = false
		audit, err := c.Save(ctx, 9, common.RoleAdminUser)
		require.NoError(t, err)
		require.Equal(t, preview.After, audit.After)
		replay, err := c.Save(ctx, 9, common.RoleAdminUser)
		require.NoError(t, err)
		require.Equal(t, audit.ID, replay.ID)
		latest = audit.ID
		return audit
	}
	save("original", "A", "set", "0.50", 1, 0)
	save("lowercase", "a", "set", "0.50", 1, 0)
	save("adjust", "A", "set", "0.30", 10, 20)
	corrected := save("correct", "a", "correct", "0.30", 10, 20)
	require.Equal(t, []CostInterval{{0.5, 1, 10}, {0.3, 10, 20}, {0.5, 20, 0}}, corrected.After)
	save("free", "B", "set", "0.000000000000", 10, 20)
	save("override", "B", "set", "0.80", 20, 0)
	save("archived", "archived", "set", "1", 1, 0)
	migrate()
	snapshot, err := LoadChannelCostSnapshot(ctx)
	require.NoError(t, err)
	data, err := common.Marshal(snapshot)
	require.NoError(t, err)
	var restored ChannelCostSnapshot
	require.NoError(t, common.Unmarshal(data, &restored))
	for _, tc := range []struct {
		name     string
		at       int64
		ratio    string
		from, to int64
	}{
		{"A", 0, "1", 0, 0}, {"A", 9, "0.5", 1, 10}, {"A", 10, "0.3", 10, 20}, {"A", 20, "0.6", 20, 0}, {"B", 9, "0.6", 1, 10},
		{"a", 20, "0.5", 20, 0}, {"B", 19, "0", 10, 20}, {"B", 20, "0.8", 20, 0}, {"new", 20, "0.6", 1, 0},
	} {
		got, from, to := restored.Lookup(channel.Id, tc.name, tc.at)
		assert.Equal(t, tc.ratio, got.String())
		assert.Equal(t, tc.from, from)
		assert.Equal(t, tc.to, to)
	}
	q := RatioQuery{View: "channel", Scope: "history", ChannelID: channel.Id, Limit: 20}
	page, err := q.ChannelPage(ctx)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.Equal(t, "archived", page.Items[0].ModelName)
	assert.Equal(t, latest, page.Version)
	assert.Equal(t, 1.0, *page.Items[0].ModelRatio)
	q.View, q.ModelName = "channels", "A"
	page, err = q.ChannelPage(ctx)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.Nil(t, page.Items[0].ModelRatio)
	assert.Equal(t, 0.6, *page.Items[0].Ratio)
	assert.EqualValues(t, 20, page.Items[0].EffectiveAt)
	save("delete", "a", "delete", "", 10, 20)
	history, err := ReadChannelCostHistory(ctx, channel.Id, "a")
	require.NoError(t, err)
	require.Len(t, history.History, 3)
	assert.Equal(t, latest, history.Version)
	assert.Equal(t, 0.5, history.Ratio)
	assert.Equal(t, 0.6, history.UniformRatio)
	assert.Equal(t, corrected.After, history.History[0].Before)
	assert.Equal(t, history.Intervals, history.History[0].After)
	assert.Equal(t, []CostInterval{{0.5, 1, 10}, {0.5, 20, 0}}, history.Intervals)
	now, err := saleDatabaseTime(DB)
	require.NoError(t, err)
	save("schedule", "B", "set", "0.1", now+60, 0)
	cmd.ModelName, cmd.OperationID, cmd.ExpectedVersion = new("B"), "conflict", new(latest)
	_, err = cmd.Save(ctx, 9, common.RoleAdminUser)
	require.ErrorIs(t, err, ErrSaleConflict)
	save("cancel", "B", "delete", "", now+60, 0)
	save("inherit", "B", "clear", "", 30, 0)
	nowSnapshot, err := LoadChannelCostSnapshot(ctx)
	require.NoError(t, err)
	got, _, _ := nowSnapshot.Lookup(channel.Id, "B", 31)
	assert.Equal(t, "0.6", got.String())
	before, _, _ := restored.Lookup(channel.Id, "B", 31)
	assert.Equal(t, "0.8", before.String())
	save("scheduled-again", "B", "set", "0.1", now+180, 0)
	q.ModelName = "B"
	page, err = q.ChannelPage(ctx)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.Nil(t, page.Items[0].ModelRatio)
	assert.EqualValues(t, 30, page.Items[0].EffectiveAt)
	assert.Equal(t, now+180, page.Items[0].EndsAt)
	// Both writers saw the same version of the model. Only one correction may survive.
	race(ChannelCostCommand{ChannelID: channel.Id, ModelName: new("B"), OperationID: "same-model", ExpectedVersion: new(latest), Action: "correct", Ratio: "0.25", EffectiveAt: 22, EndsAt: 25})
	history, err = ReadChannelCostHistory(ctx, channel.Id, "B")
	require.NoError(t, err)
	require.Equal(t, []CostInterval{{0, 10, 20}, {0.8, 20, 22}, {0.25, 22, 25}, {0.8, 25, 30}, {0.1, now + 180, 0}}, history.Intervals)
}
