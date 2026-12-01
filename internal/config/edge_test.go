package config

import (
	"strings"
	"testing"
	"time"
)

func TestHSTSMaxAgeDefaultsPerEnvironment(t *testing.T) {
	cases := []struct {
		env     string
		want    time.Duration
		subdoms bool
	}{
		{EnvDevelopment, 0, false},
		{EnvTest, 0, false},
		{EnvStaging, 24 * time.Hour, false},
		{EnvProduction, 365 * 24 * time.Hour, true},
	}
	for _, c := range cases {
		cfg, err := load(deployedEnv(c.env).lookup)
		if err != nil {
			t.Fatalf("%s: %v", c.env, err)
		}
		if cfg.Edge.HSTSMaxAge != c.want || cfg.Edge.HSTSIncludeSubDomains != c.subdoms {
			t.Errorf("%s: HSTS = %v/%v", c.env, cfg.Edge.HSTSMaxAge, cfg.Edge.HSTSIncludeSubDomains)
		}
	}
}

func TestHSTSMaxAgeOverride(t *testing.T) {
	e := deployedEnv(EnvProduction)
	e["HSTS_MAX_AGE"] = "24h"
	cfg, err := load(e.lookup)
	if err != nil || cfg.Edge.HSTSMaxAge != 24*time.Hour || !cfg.Edge.HSTSIncludeSubDomains {
		t.Errorf("arranque gradual: %v %+v", err, cfg.Edge)
	}
	e["HSTS_MAX_AGE"] = "0"
	cfg, err = load(e.lookup)
	if err != nil || cfg.Edge.HSTSMaxAge != 0 || cfg.Edge.HSTSIncludeSubDomains {
		t.Errorf("0 desactiva: %v %+v", err, cfg.Edge)
	}
}

func TestHSTSMaxAgeRejectsInvalid(t *testing.T) {
	for name, tc := range map[string]struct{ env, val string }{
		"texto":         {EnvProduction, "mucho"},
		"negativo":      {EnvProduction, "-1h"},
		"más de 2 años": {EnvProduction, "17521h"},
		"development":   {EnvDevelopment, "24h"},
		"test":          {EnvTest, "1h"},
	} {
		e := deployedEnv(tc.env)
		e["HSTS_MAX_AGE"] = tc.val
		if _, err := load(e.lookup); err == nil || !strings.Contains(err.Error(), "HSTS_MAX_AGE") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestEdgeDefaultsAreOff(t *testing.T) {
	cfg, err := load(valid().lookup)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Edge.CompressionEnabled || len(cfg.Edge.TrustedProxies) != 0 {
		t.Errorf("por omisión comprime y no confía en proxies: %+v", cfg.Edge)
	}
}

func TestEdgeCompressionCanBeDisabled(t *testing.T) {
	cfg, err := load(with(map[string]string{"HTTP_COMPRESSION_ENABLED": "false"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Edge.CompressionEnabled {
		t.Error("HTTP_COMPRESSION_ENABLED=false debe apagarla")
	}
}

func TestEdgeParses(t *testing.T) {
	cfg, err := load(with(map[string]string{"HTTP_COMPRESSION_ENABLED": "true", "TRUSTED_PROXIES": "172.30.0.0/16, 10.1.2.3/32"}))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Edge.CompressionEnabled || len(cfg.Edge.TrustedProxies) != 2 || cfg.Edge.TrustedProxies[0].String() != "172.30.0.0/16" {
		t.Errorf("edge = %+v", cfg.Edge)
	}
}

func TestEdgeRejectsBadCIDR(t *testing.T) {
	_, err := load(with(map[string]string{"TRUSTED_PROXIES": "10.0.0.1"}))
	if err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXIES") {
		t.Errorf("err = %v", err)
	}
}

// with agrega variables al mínimo válido.
func with(extra map[string]string) lookupFunc {
	e := valid()
	for k, v := range extra {
		e[k] = v
	}
	return e.lookup
}

func TestEdgeGlobalRateLimitOnlyInDevelopment(t *testing.T) {
	cfg, err := load(valid().lookup)
	if err != nil || cfg.Edge.GlobalRateLimitPerMin != DefaultGlobalRateLimitPerMin {
		t.Fatalf("por omisión 120: %v %v", cfg.Edge.GlobalRateLimitPerMin, err)
	}
	cfg, err = load(with(map[string]string{"RATE_LIMIT_GLOBAL_PER_MIN": "100000"}))
	if err != nil || cfg.Edge.GlobalRateLimitPerMin != 100000 {
		t.Fatalf("development permite cambiarlo: %v %v", cfg.Edge.GlobalRateLimitPerMin, err)
	}
	_, err = load(with(map[string]string{"APP_ENV": "staging", "RATE_LIMIT_GLOBAL_PER_MIN": "100000", "REDIS_URL": "redis://r:6379", "TLS_CERT_FILE": "c", "TLS_KEY_FILE": "k"}))
	if err == nil || !strings.Contains(err.Error(), "RATE_LIMIT_GLOBAL_PER_MIN") {
		t.Errorf("staging no permite cambiarlo: %v", err)
	}
}
