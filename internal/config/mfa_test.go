package config

import (
	"fmt"
	"strings"
	"testing"
)

// mfaDeployedEnv es un entorno staging o production válido.
func mfaDeployedEnv(appEnv string) env {
	e := valid()
	e["APP_ENV"] = appEnv
	e["REDIS_URL"] = "rediss://r:6379" // spec 024: staging y producción exigen TLS hacia Redis
	e["TLS_CERT_FILE"], e["TLS_KEY_FILE"] = "c", "k"
	return e
}

func TestMFARequiredForAdminDefaults(t *testing.T) {
	for appEnv, want := range map[string]bool{"development": false, "test": false, "staging": true, "production": true} {
		t.Run(appEnv, func(t *testing.T) {
			e := mfaDeployedEnv(appEnv)
			if appEnv == "development" || appEnv == "test" {
				e = valid()
				e["APP_ENV"] = appEnv
			}
			cfg, err := load(e.lookup)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if cfg.Auth.MFARequiredForAdmin != want {
				t.Errorf("MFARequiredForAdmin = %v, quería %v", cfg.Auth.MFARequiredForAdmin, want)
			}
		})
	}
}

func TestMFARequiredForAdminOverride(t *testing.T) {
	e := mfaDeployedEnv("staging")
	e["MFA_REQUIRED_FOR_ADMIN"] = "false"
	cfg, err := load(e.lookup)
	if err != nil || cfg.Auth.MFARequiredForAdmin {
		t.Fatalf("staging con la bandera apagada: %v, %+v", err, cfg.Auth)
	}
	e = valid()
	e["MFA_REQUIRED_FOR_ADMIN"] = "true"
	if cfg, err = load(e.lookup); err != nil || !cfg.Auth.MFARequiredForAdmin {
		t.Fatalf("development con la bandera encendida: %v", err)
	}
	e["MFA_REQUIRED_FOR_ADMIN"] = "quizá"
	if _, err = load(e.lookup); err == nil || !strings.Contains(err.Error(), "MFA_REQUIRED_FOR_ADMIN") {
		t.Errorf("valor inválido: %v", err)
	}
}

func TestMFAKeyRules(t *testing.T) {
	short := strings.Repeat("k", 31)
	prev := strings.Repeat("p", 32)
	tests := []struct {
		name  string
		edit  func(env)
		field string // vacío = debe cargar
	}{
		{"development sin llave es opcional", func(e env) { delete(e, "MFA_ENCRYPTION_KEY") }, ""},
		{"staging sin llave", func(e env) { e["APP_ENV"] = "staging"; delete(e, "MFA_ENCRYPTION_KEY") }, "MFA_ENCRYPTION_KEY: obligatoria"},
		{"production sin llave", func(e env) { e["APP_ENV"] = "production"; delete(e, "MFA_ENCRYPTION_KEY") }, "MFA_ENCRYPTION_KEY: obligatoria"},
		{"bandera sin llave", func(e env) { delete(e, "MFA_ENCRYPTION_KEY"); e["MFA_REQUIRED_FOR_ADMIN"] = "true" }, "MFA_ENCRYPTION_KEY: obligatoria"},
		{"llave de 31", func(e env) { e["MFA_ENCRYPTION_KEY"] = short }, "MFA_ENCRYPTION_KEY: debe tener al menos 32"},
		{"igual al secreto JWT", func(e env) { e["MFA_ENCRYPTION_KEY"] = jwtSecret }, "MFA_ENCRYPTION_KEY: debe ser distinta"},
		{"anterior sin actual", func(e env) { delete(e, "MFA_ENCRYPTION_KEY"); e["MFA_ENCRYPTION_KEY_PREVIOUS"] = prev }, "MFA_ENCRYPTION_KEY_PREVIOUS: requiere"},
		{"anterior corta", func(e env) { e["MFA_ENCRYPTION_KEY_PREVIOUS"] = short }, "MFA_ENCRYPTION_KEY_PREVIOUS: debe tener al menos 32"},
		{"anterior igual", func(e env) { e["MFA_ENCRYPTION_KEY_PREVIOUS"] = mfaKey }, "MFA_ENCRYPTION_KEY_PREVIOUS: debe ser distinta"},
		{"rotación válida", func(e env) { e["MFA_ENCRYPTION_KEY_PREVIOUS"] = prev }, ""},
		{"intentos inválidos", func(e env) { e["MFA_ATTEMPTS_PER_ACCOUNT"] = "0" }, "MFA_ATTEMPTS_PER_ACCOUNT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := valid()
			tt.edit(e)
			cfg, err := load(e.lookup)
			if tt.field == "" {
				if err != nil {
					t.Fatalf("load: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.field) {
				t.Fatalf("error = %v, quería que mencione %q", err, tt.field)
			}
			for _, secret := range []string{short, prev, mfaKey} {
				if strings.Contains(err.Error(), secret) {
					t.Error("el error revela una llave")
				}
			}
			_ = cfg
		})
	}
}

func TestMFAKeysAreMasked(t *testing.T) {
	e := valid()
	e["MFA_ENCRYPTION_KEY_PREVIOUS"] = strings.Repeat("p", 32)
	cfg, err := load(e.lookup)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	out := fmt.Sprintf("%+v %v", cfg, cfg.Auth)
	if strings.Contains(out, mfaKey) || strings.Contains(out, strings.Repeat("p", 32)) {
		t.Errorf("la configuración impresa revela una llave de MFA: %s", out)
	}
	if !cfg.Auth.MFAEnabled() {
		t.Error("MFAEnabled debe ser true con llave")
	}
}
