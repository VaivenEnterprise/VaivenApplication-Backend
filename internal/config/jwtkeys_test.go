package config

import (
	"strings"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
)

// Spec 024, fase 4: JWT ES256 con kid y rotación. Las claves se generan en la
// prueba; no hay PEM versionados.

func es256Env(t *testing.T) (env, security.GeneratedKey) {
	t.Helper()
	k, err := security.GenerateES256Key()
	if err != nil {
		t.Fatal(err)
	}
	e := valid()
	e["JWT_SIGNING_KEY"] = security.EncodeOneLine(k.PrivatePEM)
	e["JWT_SIGNING_KID"] = k.KID
	return e, k
}

func TestJWTES256Default(t *testing.T) {
	e, k := es256Env(t)
	cfg, err := load(e.lookup)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	a := cfg.Auth
	if a.AccessAlg != "ES256" || a.SigningKID != k.KID || a.AcceptHS256 || a.SigningKey == "" {
		t.Errorf("Auth = %+v", a)
	}
	j, err := security.NewJWTWithKeys(a.JWTKeys(), a.AccessTTL)
	if err != nil || j.Alg() != "ES256" {
		t.Fatalf("NewJWTWithKeys: %v", err)
	}
}

func TestJWTES256WithoutHMACSecretInStaging(t *testing.T) {
	e, _ := es256Env(t)
	delete(e, "JWT_ACCESS_SECRET")
	e["APP_ENV"] = "staging"
	// Staging exige otras variables (Redis, TLS...): aquí basta con comprobar
	// que JWT no se queja de la ausencia del secreto HMAC.
	_, err := load(e.lookup)
	if err != nil && strings.Contains(err.Error(), "JWT_ACCESS_SECRET") {
		t.Errorf("ES256 puro no debe exigir JWT_ACCESS_SECRET: %v", err)
	}
	// Con la transición, el secreto vuelve a ser obligatorio.
	e["JWT_ACCEPT_HS256"] = "true"
	_, err = load(e.lookup)
	if err == nil || !strings.Contains(err.Error(), "JWT_ACCESS_SECRET: obligatoria") {
		t.Errorf("con JWT_ACCEPT_HS256 falta el secreto: %v", err)
	}
}

func TestJWTES256Rotation(t *testing.T) {
	e, _ := es256Env(t)
	old, _ := security.GenerateES256Key()
	e["JWT_VERIFY_KEYS"] = security.FormatVerifyKey(old.KID, old.PublicPEM)
	e["JWT_ACCEPT_HS256"] = "true"
	cfg, err := load(e.lookup)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.Auth.VerifyKeys) != 1 || cfg.Auth.VerifyKeys[0].KID != old.KID || !cfg.Auth.AcceptHS256 {
		t.Errorf("Auth = %+v", cfg.Auth)
	}
	if _, err := security.NewJWTWithKeys(cfg.Auth.JWTKeys(), cfg.Auth.AccessTTL); err != nil {
		t.Fatalf("NewJWTWithKeys: %v", err)
	}
}

func TestJWTKeysInvalid(t *testing.T) {
	other, _ := security.GenerateES256Key()
	tests := []struct {
		name string
		edit func(env, security.GeneratedKey)
		want string
	}{
		{"sin kid", func(e env, _ security.GeneratedKey) { delete(e, "JWT_SIGNING_KID") }, "JWT_SIGNING_KID"},
		{"kid inválido", func(e env, _ security.GeneratedKey) { e["JWT_SIGNING_KID"] = "a b" }, "JWT_SIGNING_KID"},
		{"clave inválida", func(e env, _ security.GeneratedKey) { e["JWT_SIGNING_KEY"] = "basura" }, "JWT_SIGNING_KEY"},
		{"ES256 sin clave", func(e env, _ security.GeneratedKey) { delete(e, "JWT_SIGNING_KEY"); e["JWT_ACCESS_ALG"] = "ES256" }, "JWT_SIGNING_KEY: obligatoria"},
		{"clave con HS256", func(e env, _ security.GeneratedKey) { e["JWT_ACCESS_ALG"] = "HS256" }, "JWT_SIGNING_KEY: solo aplica"},
		{"algoritmo desconocido", func(e env, _ security.GeneratedKey) { e["JWT_ACCESS_ALG"] = "none" }, "JWT_ACCESS_ALG"},
		{"verify mal formada", func(e env, _ security.GeneratedKey) { e["JWT_VERIFY_KEYS"] = "sinigual" }, "JWT_VERIFY_KEYS"},
		{"verify no es pública", func(e env, _ security.GeneratedKey) {
			e["JWT_VERIFY_KEYS"] = "viejo=" + security.EncodeOneLine(other.PrivatePEM)
		}, "JWT_VERIFY_KEYS"},
		{"verify kid repetido", func(e env, k security.GeneratedKey) {
			e["JWT_VERIFY_KEYS"] = security.FormatVerifyKey(k.KID, other.PublicPEM)
		}, "kid repetido"},
		{"booleano inválido", func(e env, _ security.GeneratedKey) { e["JWT_ACCEPT_HS256"] = "tal vez" }, "JWT_ACCEPT_HS256"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, k := es256Env(t)
			priv := e["JWT_SIGNING_KEY"]
			tt.edit(e, k)
			_, err := load(e.lookup)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if strings.Contains(err.Error(), priv) || strings.Contains(err.Error(), "PRIVATE") {
				t.Error("el error revela la clave privada")
			}
		})
	}
}

func TestJWTHS256VerifyKeysRejected(t *testing.T) {
	e := valid()
	k, _ := security.GenerateES256Key()
	e["JWT_VERIFY_KEYS"] = security.FormatVerifyKey(k.KID, k.PublicPEM)
	if _, err := load(e.lookup); err == nil || !strings.Contains(err.Error(), "JWT_VERIFY_KEYS: solo aplica") {
		t.Errorf("err = %v", err)
	}
}

func TestJWTSigningKeyMasked(t *testing.T) {
	e, _ := es256Env(t)
	cfg, err := load(e.lookup)
	if err != nil {
		t.Fatal(err)
	}
	if out := cfg.Auth.SigningKey.String(); out != "***" {
		t.Errorf("SigningKey = %q", out)
	}
}
