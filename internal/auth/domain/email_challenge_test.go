package domain

import (
	"testing"
	"time"
)

func TestEmailEligibility(t *testing.T) {
	verifiedAt := time.Now()
	for _, tc := range []struct {
		name          string
		user          User
		verify, reset bool
	}{
		{"active user", User{Status: StatusActive, Role: RoleUser}, true, true},
		{"verified user", User{Status: StatusActive, Role: RoleUser, EmailVerifiedAt: &verifiedAt}, false, true},
		{"administrator", User{Status: StatusActive, Role: RoleAdmin}, true, false},
		{"deactivated user", User{Status: StatusDeactivated, Role: RoleUser}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.user.EmailEligible(PurposeEmailVerification) != tc.verify ||
				tc.user.EmailEligible(PurposePasswordReset) != tc.reset || tc.user.EmailEligible("other") {
				t.Fatal("unexpected eligibility")
			}
		})
	}
}

func TestValidEmailCode(t *testing.T) {
	if !ValidEmailCode("00001234") {
		t.Fatal("must accept leading zeros")
	}
	for _, code := range []string{"", "1234567", "123456789", "0123456x", " 1234567", "1234567\n", "１２３４"} {
		if ValidEmailCode(code) {
			t.Errorf("accepted invalid code %q", code)
		}
	}
}
