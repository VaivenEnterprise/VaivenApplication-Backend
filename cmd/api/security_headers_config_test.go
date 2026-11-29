package main

import (
	"testing"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/config"
)

func TestSecurityHeadersConfigByEnvironment(t *testing.T) {
	tlsCfg := config.TLS{CertFile: "c", KeyFile: "k"}
	prod := config.Edge{HSTSMaxAge: 365 * 24 * time.Hour, HSTSIncludeSubDomains: true}
	stg := config.Edge{HSTSMaxAge: 24 * time.Hour}

	if got := securityHeadersConfig(config.Config{AppEnv: config.EnvProduction, TLS: tlsCfg, Edge: prod}); got.HSTSMaxAge != 365*24*time.Hour || !got.HSTSIncludeSubDomains {
		t.Errorf("producción: %+v", got)
	}
	if got := securityHeadersConfig(config.Config{AppEnv: config.EnvStaging, TLS: tlsCfg, Edge: stg}); got.HSTSMaxAge != 24*time.Hour || got.HSTSIncludeSubDomains {
		t.Errorf("staging: %+v", got)
	}
	if got := securityHeadersConfig(config.Config{AppEnv: config.EnvProduction, Edge: prod}); got.HSTSMaxAge != 0 {
		t.Errorf("producción sin TLS: %+v", got)
	}
	for _, env := range []string{config.EnvDevelopment, config.EnvTest} {
		if got := securityHeadersConfig(config.Config{AppEnv: env, TLS: tlsCfg, Edge: prod}); got.HSTSMaxAge != 0 {
			t.Errorf("%s: %+v", env, got)
		}
	}
}
