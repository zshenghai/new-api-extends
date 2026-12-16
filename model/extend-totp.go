package model

import (
	"crypto/hmac"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pquerna/otp/totp"
	"gorm.io/gorm"
)

// One claim per factor and server time step, shared by enrollment and verification.
// Only a hashed identifier is stored, never the OTP or the authenticator secret.
func (t *TwoFA) claimTOTP(tx *gorm.DB, code string, now time.Time) error {
	expected, err := totp.GenerateCode(t.Secret, now)
	if err != nil || !hmac.Equal([]byte(expected), []byte(strings.ReplaceAll(code, " ", ""))) {
		return ErrTwoFACodeInvalid
	}
	step := now.Unix() / 30
	err = ClaimExternalAuthAssertionWithTx(tx, "totp", fmt.Sprintf("%d:%d:%d", t.UserId, t.Id, step), time.Unix((step+1)*30, 0))
	if errors.Is(err, ErrAuthFlowConsumed) || errors.Is(err, ErrAuthFlowInvalid) {
		return ErrTwoFACodeInvalid
	}
	return err
}

func (t *TwoFA) consumeTOTP(code string) (bool, error) {
	var now time.Time
	err := DB.Transaction(func(tx *gorm.DB) error {
		var current TwoFA
		if err := lockForUpdate(tx).First(&current, t.Id).Error; err != nil {
			return err
		}
		if !current.IsEnabled || current.UserId != t.UserId || current.Secret != t.Secret || current.IsLocked() {
			return ErrTwoFANotEnabled
		}
		now = time.Now()
		if err := current.claimTOTP(tx, code, now); err != nil {
			return err
		}
		return tx.Model(&current).Updates(map[string]any{"failed_attempts": 0, "locked_until": nil, "last_used_at": now}).Error
	})
	if errors.Is(err, ErrTwoFACodeInvalid) {
		return false, t.IncrementFailedAttempts()
	}
	if err != nil {
		return false, err
	}
	t.FailedAttempts, t.LockedUntil, t.LastUsedAt = 0, nil, &now
	return true, nil
}
