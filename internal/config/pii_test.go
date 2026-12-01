package config

import (
	"strings"
	"testing"
)

func TestPIIKeyRules(t *testing.T) {
	key := strings.Repeat("a", 32)
	prev := strings.Repeat("b", 32)
	short := strings.Repeat("k", 31)
	tests := []struct {
		name  string
		edit  func(env)
		field string // vacío = debe cargar
	}{
		{"sin llave y sin bandera", func(_ env) {}, ""},
		{"bandera sin llave", func(e env) { e["PII_ENCRYPTION_ENABLED"] = "true" }, "PII_ENCRYPTION_KEY: obligatoria"},
		{"bandera con llave", func(e env) { e["PII_ENCRYPTION_ENABLED"] = "true"; e["PII_ENCRYPTION_KEY"] = key }, ""},
		{"llave sin bandera (solo lectura)", func(e env) { e["PII_ENCRYPTION_KEY"] = key }, ""},
		{"llave corta", func(e env) { e["PII_ENCRYPTION_KEY"] = short }, "PII_ENCRYPTION_KEY: debe tener al menos 32"},
		{"igual al JWT", func(e env) { e["PII_ENCRYPTION_KEY"] = jwtSecret }, "PII_ENCRYPTION_KEY: debe ser distinta de JWT"},
		{"igual a la de MFA", func(e env) { e["PII_ENCRYPTION_KEY"] = mfaKey }, "PII_ENCRYPTION_KEY: debe ser distinta de MFA"},
		{"anterior sin actual", func(e env) { e["PII_ENCRYPTION_KEY_PREVIOUS"] = prev }, "PII_ENCRYPTION_KEY_PREVIOUS: requiere"},
		{"anterior corta", func(e env) { e["PII_ENCRYPTION_KEY"] = key; e["PII_ENCRYPTION_KEY_PREVIOUS"] = short }, "PII_ENCRYPTION_KEY_PREVIOUS: debe tener al menos 32"},
		{"anterior igual", func(e env) { e["PII_ENCRYPTION_KEY"] = key; e["PII_ENCRYPTION_KEY_PREVIOUS"] = key }, "PII_ENCRYPTION_KEY_PREVIOUS: debe ser distinta"},
		{"rotación válida", func(e env) { e["PII_ENCRYPTION_KEY"] = key; e["PII_ENCRYPTION_KEY_PREVIOUS"] = prev }, ""},
		{"bandera inválida", func(e env) { e["PII_ENCRYPTION_ENABLED"] = "quizá" }, "PII_ENCRYPTION_ENABLED"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := valid()
			tt.edit(e)
			_, err := load(e.lookup)
			if tt.field == "" {
				if err != nil {
					t.Fatalf("load: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.field) {
				t.Fatalf("error = %v, quería que mencione %q", err, tt.field)
			}
			for _, secret := range []string{key, prev, short} {
				if strings.Contains(err.Error(), secret) {
					t.Error("el error revela una llave")
				}
			}
		})
	}
}

func TestPIIKeysAreMasked(t *testing.T) {
	e := valid()
	e["PII_ENCRYPTION_KEY"] = strings.Repeat("a", 32)
	e["PII_ENCRYPTION_KEY_PREVIOUS"] = strings.Repeat("b", 32)
	cfg, err := load(e.lookup)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	out := cfg.Auth.PIIEncryptionKey.String() + cfg.Auth.PIIEncryptionKeyPrevious.String()
	if strings.Contains(out, "aaaa") || strings.Contains(out, "bbbb") {
		t.Errorf("la configuración revela una llave: %s", out)
	}
}
