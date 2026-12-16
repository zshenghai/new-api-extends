package model

import "github.com/QuantumNous/new-api/common"

// UpdateSaleKeyFields uses the same pre-write cache fence as Token.Update.
// The caller derives the field list from typed input, never from client column names.
func (token *Token) UpdateSaleKeyFields(fields []string) error {
	if len(fields) == 0 {
		return ErrSaleInput
	}
	if cacheErr := invalidateTokenCacheForMutation(token.Key); cacheErr != nil {
		common.SysLog(common.LogText("failed to invalidate token cache before update: %s", cacheErr.Error()))
	}
	return DB.Model(token).Select(fields).Updates(token).Error
}
