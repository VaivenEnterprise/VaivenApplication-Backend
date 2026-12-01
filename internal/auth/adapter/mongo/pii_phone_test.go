package mongo

import (
	"errors"
	"strings"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
)

const (
	piiTestKey  = "llave-pii-uno-solo-para-pruebas-uno"
	piiTestKey2 = "llave-pii-dos-solo-para-pruebas-dos"
)

func newPIITestRepo(t *testing.T, key, prev string, writes bool) *UserRepo {
	t.Helper()
	c, err := security.NewPIICipher(key, prev)
	if err != nil {
		t.Fatal(err)
	}
	return (&UserRepo{}).WithPIICipher(c, writes)
}

func ptr(s string) *string { return &s }

func TestPhoneSealOpenRoundTrip(t *testing.T) {
	r := newPIITestRepo(t, piiTestKey, "", true)
	sealed, err := r.sealPhone("u1", ptr("+5255000011"))
	if err != nil || sealed == nil || strings.Contains(*sealed, "5255000011") || !strings.HasPrefix(*sealed, "v1:") {
		t.Fatalf("sealPhone = %v, %v", sealed, err)
	}
	got, err := r.openPhone("u1", sealed)
	if err != nil || got == nil || *got != "+5255000011" {
		t.Fatalf("openPhone = %v, %v", got, err)
	}
}

func TestPhoneAADBindsAccount(t *testing.T) {
	r := newPIITestRepo(t, piiTestKey, "", true)
	sealed, _ := r.sealPhone("u1", ptr("5255000011"))
	if _, err := r.openPhone("u2", sealed); !errors.Is(err, ErrPhoneUnreadable) {
		t.Errorf("descifró el teléfono de otra cuenta: %v", err)
	}
}

func TestPhoneLegacyPlainIsReturned(t *testing.T) {
	r := newPIITestRepo(t, piiTestKey, "", true)
	got, err := r.openPhone("u1", ptr("5255000011"))
	if err != nil || got == nil || *got != "5255000011" {
		t.Fatalf("legado en claro = %v, %v", got, err)
	}
	if got, err := r.openPhone("u1", nil); got != nil || err != nil {
		t.Errorf("sin teléfono = %v, %v", got, err)
	}
}

func TestPhoneWritesDisabledStoreClear(t *testing.T) {
	r := newPIITestRepo(t, piiTestKey, "", false)
	sealed, err := r.sealPhone("u1", ptr("5255000011"))
	if err != nil || *sealed != "5255000011" {
		t.Fatalf("con la bandera apagada se guarda en claro: %v, %v", sealed, err)
	}
	// Aun así lee lo ya cifrado.
	on := newPIITestRepo(t, piiTestKey, "", true)
	enc, _ := on.sealPhone("u1", ptr("5255000011"))
	if got, err := r.openPhone("u1", enc); err != nil || *got != "5255000011" {
		t.Fatalf("no leyó lo cifrado: %v", err)
	}
}

func TestPhoneNoCipherCannotReadCiphertext(t *testing.T) {
	on := newPIITestRepo(t, piiTestKey, "", true)
	enc, _ := on.sealPhone("u1", ptr("5255000011"))
	r := &UserRepo{}
	if _, err := r.openPhone("u1", enc); !errors.Is(err, ErrPhoneUnreadable) {
		t.Errorf("sin cifrador = %v", err)
	}
	if got, _ := r.sealPhone("u1", ptr("5255000011")); *got != "5255000011" {
		t.Error("sin cifrador se guarda en claro")
	}
}

func TestPhoneRotationAndTamperedValues(t *testing.T) {
	old := newPIITestRepo(t, piiTestKey, "", true)
	enc, _ := old.sealPhone("u1", ptr("5255000011"))
	rot := newPIITestRepo(t, piiTestKey2, piiTestKey, true)
	if got, err := rot.openPhone("u1", enc); err != nil || *got != "5255000011" {
		t.Fatalf("rotación: %v", err)
	}
	for _, bad := range []string{"v1:", "v1:aa:bb", *enc + "AA", "v1:00000000:AAAA", "v9:x:y"} {
		if _, err := rot.openPhone("u1", ptr(bad)); bad != "v9:x:y" && !errors.Is(err, ErrPhoneUnreadable) {
			t.Errorf("valor manipulado %q: %v", bad, err)
		}
	}
}
