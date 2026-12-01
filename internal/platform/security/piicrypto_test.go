package security

import (
	"errors"
	"strings"
	"testing"
)

const (
	testPIIKey  = "llave-pii-uno-solo-para-pruebas-uno"
	testPIIKey2 = "llave-pii-dos-solo-para-pruebas-dos"
)

func TestPIICipherRoundTrip(t *testing.T) {
	c, err := NewPIICipher(testPIIKey, "")
	if err != nil {
		t.Fatal(err)
	}
	enc, err := c.Encrypt([]byte("+5255000011"), "u1|phone")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, "5255000011") || !IsPIICiphertext(enc) || !c.IsCurrent(enc) {
		t.Fatalf("texto cifrado inválido: %q", enc)
	}
	got, err := c.Decrypt(enc, "u1|phone")
	if err != nil || string(got) != "+5255000011" {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}
	enc2, _ := c.Encrypt([]byte("+5255000011"), "u1|phone")
	if enc == enc2 {
		t.Error("nonce repetido")
	}
	if IsPIICiphertext("+5255000011") {
		t.Error("un teléfono en claro no es texto cifrado")
	}
}

func TestPIICipherBindsAccountFieldAndKey(t *testing.T) {
	c, _ := NewPIICipher(testPIIKey, "")
	enc, _ := c.Encrypt([]byte("5255000011"), "u1|phone")
	for _, aad := range []string{"u2|phone", "u1|email", ""} {
		if _, err := c.Decrypt(enc, aad); !errors.Is(err, ErrPIICipher) {
			t.Errorf("descifró con aad %q: %v", aad, err)
		}
	}
	other, _ := NewPIICipher(testPIIKey2, "")
	if _, err := other.Decrypt(enc, "u1|phone"); !errors.Is(err, ErrPIICipher) {
		t.Errorf("descifró con otra llave: %v", err)
	}
	// La misma cadena usada como llave de MFA no descifra datos personales.
	mfa, _ := NewMFACipher(testPIIKey, "")
	menc, _ := mfa.Encrypt([]byte("x"), "u1|phone")
	if _, err := c.Decrypt(menc, "u1|phone"); !errors.Is(err, ErrPIICipher) {
		t.Errorf("descifró un valor de MFA: %v", err)
	}
	for _, bad := range []string{"", "v1:", "v1:aa:bb", "v2:x:y", enc[:len(enc)-2], enc + "AA", strings.Replace(enc, "v1:", "v1:00000000:", 1), "+5255000011"} {
		if _, err := c.Decrypt(bad, "u1|phone"); !errors.Is(err, ErrPIICipher) {
			t.Errorf("Decrypt(%q) = %v", bad, err)
		}
	}
}

func TestPIICipherRotation(t *testing.T) {
	old, _ := NewPIICipher(testPIIKey, "")
	enc, _ := old.Encrypt([]byte("5255000011"), "u")
	rot, err := NewPIICipher(testPIIKey2, testPIIKey)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rot.Decrypt(enc, "u"); err != nil || string(got) != "5255000011" {
		t.Fatalf("no descifró con la llave anterior: %v", err)
	}
	if rot.IsCurrent(enc) {
		t.Error("lo cifrado con la anterior no es actual")
	}
	if enc2, _ := rot.Encrypt([]byte("x"), "u"); !rot.IsCurrent(enc2) {
		t.Error("lo nuevo se cifra con la actual")
	}
}

func TestPIICipherKeyRules(t *testing.T) {
	if _, err := NewPIICipher("corta", ""); err == nil {
		t.Error("aceptó una llave corta")
	}
	if _, err := NewPIICipher(testPIIKey, testPIIKey); err == nil {
		t.Error("aceptó la anterior igual a la actual")
	}
	if _, err := NewPIICipher(testPIIKey, "corta"); err == nil {
		t.Error("aceptó una anterior corta")
	}
}
