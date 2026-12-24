package identity

import (
	"context"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// What the tests in package identity_test need from inside the package.

// StaffRolesLock is the advisory lock a change of staff roles takes.
const StaffRolesLock = staffRolesLock

// Limits the tests drive requests up to.
const (
	LockoutThreshold = lockoutThreshold
	MaxTokenAttempts = maxTokenAttempts
	MaxPasskeys      = maxPasskeys
	RecoveryCodes    = recoveryCodeCount
	JobRecoveryEmail = jobRecoveryEmail
)

// HashPassword hashes a password as the application would with cfg.
func HashPassword(cfg config.Config, password string) (string, error) {
	hasher, err := newPasswordHasher(cfg)
	if err != nil {
		return "", err
	}
	return hasher.Hash(context.Background(), password)
}

// PasswordProblem returns the field code a new password is refused with, or "".
func PasswordProblem(password string) string {
	fieldErr, ok := checkNewPassword("password", password)
	if ok {
		return ""
	}
	return fieldErr.Code
}

// CommonPasswordCount is the size of the embedded list.
func CommonPasswordCount() int { return len(commonPasswords) }

// MatchTOTP exposes the code check with its time step.
func MatchTOTP(secret, code string, now time.Time) (int64, bool) { return matchTOTP(secret, code, now) }

var (
	ValidReturnPath = validReturnPath
	DescribeDevice  = describeDevice
	NormalizeEmail  = normalizeEmail
	Summarize       = summarize
	NewRecoveryCode = newRecoveryCode
	NewDigits       = newDigits
)
