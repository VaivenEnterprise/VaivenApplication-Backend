package domain

import "time"

// EmailPurpose keeps verification and recovery codes in independent namespaces.
type EmailPurpose string

const (
	// PurposeEmailVerification confirms control of the email on the profile.
	PurposeEmailVerification EmailPurpose = "email_verification"
	// PurposePasswordReset authorizes a password reset for an eligible account.
	PurposePasswordReset EmailPurpose = "password_reset"
	// EmailCodeLength includes leading zeros.
	EmailCodeLength = 8
	// EmailCodeAttempts bounds guesses against one issuance across all replicas.
	EmailCodeAttempts = 5
	// EmailCodeTTL includes any time the request spends waiting to send.
	EmailCodeTTL = 15 * time.Minute
	// EmailResendInterval bounds how frequently a new code replaces the last one.
	EmailResendInterval = time.Minute
)

// EmailEligible reports whether the account may receive a code for purpose.
func (u User) EmailEligible(purpose EmailPurpose) bool {
	if !u.IsActive() {
		return false
	}
	switch purpose {
	case PurposeEmailVerification:
		return u.EmailVerifiedAt == nil
	case PurposePasswordReset:
		return u.Role == RoleUser
	default:
		return false
	}
}

// ValidEmailCode validates the exact ASCII representation of a code.
func ValidEmailCode(code string) bool {
	if len(code) != EmailCodeLength {
		return false
	}
	for i := range len(code) {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}
