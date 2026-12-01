package security

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	testMFAKey  = "llave-uno-solo-para-pruebas-llave-uno"
	testMFAKey2 = "llave-dos-solo-para-pruebas-llave-dos"
)

func TestMFACipherRoundTrip(t *testing.T) {
	c, err := NewMFACipher(testMFAKey, "")
	if err != nil {
		t.Fatal(err)
	}
	secret := []byte("12345678901234567890")
	enc, err := c.Encrypt(secret, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, "12345678901234567890") || strings.Contains(enc, "MTIzNDU2Nzg5MDEyMzQ1Njc4OTA") {
		t.Errorf("el texto cifrado contiene el secreto: %q", enc)
	}
	got, err := c.Decrypt(enc, "user-1")
	if err != nil || string(got) != string(secret) {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}
	enc2, _ := c.Encrypt(secret, "user-1")
	if enc == enc2 {
		t.Error("dos cifrados del mismo secreto son idénticos (nonce repetido)")
	}
}

func TestMFACipherBindsAccountAndKey(t *testing.T) {
	c, _ := NewMFACipher(testMFAKey, "")
	enc, _ := c.Encrypt([]byte("secreto"), "user-1")
	if _, err := c.Decrypt(enc, "user-2"); !errors.Is(err, ErrMFACipher) {
		t.Errorf("descifró con otra cuenta: %v", err)
	}
	other, _ := NewMFACipher(testMFAKey2, "")
	if _, err := other.Decrypt(enc, "user-1"); !errors.Is(err, ErrMFACipher) {
		t.Errorf("descifró con otra llave: %v", err)
	}
	for _, bad := range []string{"", "v1:", "v1:aa:bb", "v2:x:y", enc[:len(enc)-2], enc + "AA", strings.Replace(enc, "v1:", "v1:00000000:", 1)} {
		if _, err := c.Decrypt(bad, "user-1"); !errors.Is(err, ErrMFACipher) {
			t.Errorf("Decrypt(%q) = %v", bad, err)
		}
	}
}

func TestMFACipherRotation(t *testing.T) {
	old, _ := NewMFACipher(testMFAKey, "")
	enc, _ := old.Encrypt([]byte("secreto"), "u")
	rotated, err := NewMFACipher(testMFAKey2, testMFAKey)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rotated.Decrypt(enc, "u"); err != nil || string(got) != "secreto" {
		t.Fatalf("con la llave anterior: %q, %v", got, err)
	}
	fresh, _ := rotated.Encrypt([]byte("nuevo"), "u")
	if _, err := old.Decrypt(fresh, "u"); err == nil {
		t.Error("la llave vieja no debe descifrar lo nuevo")
	}
}

func TestMFACipherRejectsBadKeys(t *testing.T) {
	if _, err := NewMFACipher("corta", ""); err == nil {
		t.Error("aceptó una llave corta")
	}
	if _, err := NewMFACipher(testMFAKey, "corta"); err == nil {
		t.Error("aceptó una llave anterior corta")
	}
	if _, err := NewMFACipher(testMFAKey, testMFAKey); err == nil {
		t.Error("aceptó la misma llave como anterior")
	}
	_, err := NewMFACipher("corta-secreta", "")
	if err != nil && strings.Contains(err.Error(), "corta-secreta") {
		t.Error("el error revela la llave")
	}
}

func TestJWTAMRClaim(t *testing.T) {
	j, err := NewJWT(strings.Repeat("s", 40), 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	pwd, _ := j.IssueSession("u1", "admin", "fam")
	c, err := j.Parse(pwd)
	if err != nil || !c.HasAMR(AMRPassword) || c.HasAMR(AMROTP) {
		t.Fatalf("sesión solo con contraseña: %+v, %v", c, err)
	}
	otp, _ := j.IssueSessionAMR("u1", "admin", "fam", 0, []string{AMRPassword, AMROTP})
	c, err = j.Parse(otp)
	if err != nil || !c.HasAMR(AMRPassword) || !c.HasAMR(AMROTP) {
		t.Fatalf("sesión con otp: %+v, %v", c, err)
	}
	// Un token anterior a la 019 (sin amr) no cuenta como otp.
	if (AccessClaims{}).HasAMR(AMROTP) {
		t.Error("claims vacíos no tienen otp")
	}
}
