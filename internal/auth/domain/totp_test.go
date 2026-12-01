package domain

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// Vectores de prueba de RFC 6238, apéndice B (SHA-1, secreto ASCII
// «12345678901234567890», 8 dígitos). El código de 6 dígitos es el mismo
// truncamiento módulo 10^6, o sea, los últimos 6 dígitos del de 8.
var rfc6238SHA1 = []struct {
	unix int64
	code string
}{
	{59, "94287082"},
	{1111111109, "07081804"},
	{1111111111, "14050471"},
	{1234567890, "89005924"},
	{2000000000, "69279037"},
	{20000000000, "65353130"},
}

var rfcSecret = []byte("12345678901234567890")

func TestTOTPRFC6238Vectors(t *testing.T) {
	for _, v := range rfc6238SHA1 {
		step := TOTPStep(time.Unix(v.unix, 0))
		if got := hotp(rfcSecret, uint64(step), 8); got != v.code {
			t.Errorf("T=%d: 8 dígitos = %s, quería %s", v.unix, got, v.code)
		}
		if got, want := TOTPCode(rfcSecret, step), v.code[2:]; got != want {
			t.Errorf("T=%d: 6 dígitos = %s, quería %s", v.unix, got, want)
		}
	}
}

func TestMatchTOTPWindow(t *testing.T) {
	now := time.Unix(1234567890, 0)
	cur := TOTPStep(now)
	for d, wantOK := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		code := TOTPCode(rfcSecret, cur+d)
		step, ok := MatchTOTP(rfcSecret, code, now)
		if ok != wantOK {
			t.Errorf("desfase %+d pasos: ok = %v, quería %v", d, ok, wantOK)
		}
		if ok && step != cur+d {
			t.Errorf("desfase %+d: paso = %d, quería %d", d, step, cur+d)
		}
	}
}

func TestMatchTOTPRejectsMalformed(t *testing.T) {
	now := time.Unix(1234567890, 0)
	good := TOTPCode(rfcSecret, TOTPStep(now))
	for _, bad := range []string{"", "12345", "1234567", "abcdef", good + " ", " " + good, "٠١٢٣٤٥"} {
		if _, ok := MatchTOTP(rfcSecret, bad, now); ok {
			t.Errorf("aceptó %q", bad)
		}
	}
	if _, ok := MatchTOTP([]byte("otro-secreto-distinto"), good, now); ok {
		t.Error("aceptó un código de otro secreto")
	}
}

func TestGenerateTOTPSecret(t *testing.T) {
	a, err := GenerateTOTPSecret()
	if err != nil || len(a) != TOTPSecretLen {
		t.Fatalf("secreto = %d bytes, %v", len(a), err)
	}
	b, _ := GenerateTOTPSecret()
	if string(a) == string(b) {
		t.Error("dos secretos iguales")
	}
}

func TestTOTPURI(t *testing.T) {
	uri := TOTPURI("ana@example.com", rfcSecret)
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" {
		t.Errorf("uri = %s", uri)
	}
	q := u.Query()
	if q.Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" || q.Get("issuer") != "VAIVEN" ||
		q.Get("algorithm") != "SHA1" || q.Get("digits") != "6" || q.Get("period") != "30" {
		t.Errorf("parámetros = %v", q)
	}
	if !strings.Contains(u.Path, "ana@example.com") {
		t.Errorf("etiqueta = %q", u.Path)
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, err := GenerateRecoveryCodes()
	if err != nil || len(codes) != RecoveryCodeCount {
		t.Fatalf("códigos = %d, %v", len(codes), err)
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 19 || strings.Count(c, "-") != 3 || !IsRecoveryCode(c) {
			t.Errorf("formato inválido: %q", c)
		}
		if seen[c] {
			t.Errorf("repetido: %q", c)
		}
		seen[c] = true
		if IsTOTPCode(c) {
			t.Errorf("un código de recuperación se confunde con TOTP: %q", c)
		}
	}
	c := codes[0]
	if HashRecoveryCode(strings.ToLower(c)) != HashRecoveryCode(c) ||
		HashRecoveryCode(strings.ReplaceAll(c, "-", "")) != HashRecoveryCode(c) {
		t.Error("el hash debe ignorar mayúsculas y guiones")
	}
	if HashRecoveryCode(c) == HashRecoveryCode(codes[1]) {
		t.Error("hashes iguales para códigos distintos")
	}
	if strings.Contains(HashRecoveryCode(c), strings.ReplaceAll(c, "-", "")) {
		t.Error("el hash contiene el código")
	}
	for _, bad := range []string{"", "ABCD", "0000-0000-0000-0000", "ABCD-EFGH-IJKL-MNO!"} {
		if IsRecoveryCode(bad) {
			t.Errorf("aceptó %q", bad)
		}
	}
}

func TestMFAState(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	earlier := now.Add(-time.Minute)
	if (MFA{}).Enabled() {
		t.Error("el valor cero no tiene factor")
	}
	if !(MFA{Secret: "x", EnabledAt: &now}).Enabled() {
		t.Error("con secreto y fecha está activo")
	}
	m := MFA{Pending: "p", PendingAt: &earlier}
	if !m.PendingValid(now) {
		t.Error("el pendiente de hace 1 min es válido")
	}
	if m.PendingValid(now.Add(MFAPendingTTL)) {
		t.Error("el pendiente vence")
	}
	if (MFA{}).PendingValid(now) {
		t.Error("sin pendiente no es válido")
	}
}

func TestNewMFARequired(t *testing.T) {
	for enroll, issue := range map[bool]string{true: "enrollment_required", false: "required"} {
		e := NewMFARequired(enroll)
		if string(e.Code) != "forbidden" || len(e.Details) != 1 || e.Details[0].Field != "mfa" || e.Details[0].Issue != issue {
			t.Errorf("enroll=%v: %+v", enroll, e)
		}
	}
}
