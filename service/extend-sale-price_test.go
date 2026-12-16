package service

import (
	"context"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFrozenSaleTaskTokenSettlementAndRefund(t *testing.T) {
	truncate(t)
	const userID, tokenID, channelID = 1, 1, 1
	const wallet, reserve = 1000, 50
	seedUser(t, userID, wallet-reserve)
	seedToken(t, tokenID, userID, "sk-sale-test", wallet-reserve)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, tokenID, reserve, 1)

	previousRatios := ratio_setting.ModelRatio2JSONString()
	previousGroups := ratio_setting.GroupRatio2JSONString()
	t.Cleanup(func() {
		assert.NoError(t, ratio_setting.UpdateModelRatioByJSONString(previousRatios))
		assert.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousGroups))
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"test-model":1}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"old-route":0.75}`))
	task := makeTask(userID, channelID, reserve, tokenID, BillingSourceWallet, 0)
	task.Group = "old-route"
	task.CreatedAt = time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC).Unix()
	task.FinishTime = task.CreatedAt + 120
	task.PrivateData.BillingContext.ModelRatio = 1
	task.PrivateData.BillingContext.GroupRatio = .68
	task.PrivateData.BillingContext.SaleQuote = &model.SaleQuote{Enabled: true, Model: "test-model", RatioScaled: 680_000_000_000, MatchedRuleID: 41, AcceptedAt: task.CreatedAt}
	require.NoError(t, model.DB.Create(task).Error)
	var restored model.Task
	require.NoError(t, model.DB.First(&restored, task.ID).Error)
	require.True(t, RecalculateTaskQuotaByTokens(context.Background(), &restored, 100))
	assert.Equal(t, 68, getTaskQuota(t, task.ID))
	assert.Equal(t, wallet-68, getUserQuota(t, userID))
	assert.Equal(t, 18, getLastLog(t).Quota)
	require.True(t, RefundTaskQuota(context.Background(), &restored, "upstream failed"))
	assert.Equal(t, wallet, getUserQuota(t, userID))
	assert.Equal(t, wallet, getTokenRemainQuota(t, tokenID))
	assert.Equal(t, 68, getLastLog(t).Quota)
	assert.Zero(t, getTaskQuota(t, task.ID))
}
