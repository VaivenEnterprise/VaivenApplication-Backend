package config

import (
	"net/netip"
	"time"
)

// Edge configura lo que depende de cómo llega el tráfico a la API (spec 018,
// C-08 aprobada y prototipo de balanceo). Por omisión comprime (gzip, sin las
// rutas de autenticación) y no confía en ningún proxy.
type Edge struct {
	// CompressionEnabled activa gzip en las respuestas elegibles
	// (HTTP_COMPRESSION_ENABLED, true por omisión en todos los entornos;
	// false la apaga). Excluye /auth y demás rutas con secretos (BREACH).
	CompressionEnabled bool
	// TrustedProxies son las redes (CIDR) de los proxies cuyo
	// X-Forwarded-For se acepta (TRUSTED_PROXIES). Vacío: la IP del cliente
	// es siempre la de la conexión (Art. XIV.4: hoy no hay proxy).
	TrustedProxies []netip.Prefix
	// GlobalRateLimitPerMin es el límite global por cliente
	// (RATE_LIMIT_GLOBAL_PER_MIN, 120 por omisión). Solo se puede cambiar en
	// development y test (por ejemplo, para el análisis ZAP aislado de la
	// spec 018, C-09); en staging y producción queda fijo en 120.
	GlobalRateLimitPerMin int
	// HSTSMaxAge es la vigencia de Strict-Transport-Security (HSTS_MAX_AGE,
	// spec 018, C-01). Por omisión: 1 año en producción, 1 día en staging y
	// nada en development y test. Cero la desactiva. Solo se envía si la API
	// sirve TLS; en development y test no se admite un valor distinto de cero.
	HSTSMaxAge time.Duration
	// HSTSIncludeSubDomains añade includeSubDomains; solo en producción.
	HSTSIncludeSubDomains bool
}

// Vigencias de HSTS por entorno y tope aceptado (2 años, el máximo habitual
// de la lista de precarga).
const (
	HSTSProductionMaxAge = 365 * 24 * time.Hour
	HSTSStagingMaxAge    = 24 * time.Hour
	HSTSMaxAgeLimit      = 2 * 365 * 24 * time.Hour
)

// DefaultGlobalRateLimitPerMin es el límite global del Art. XIV.2.
const DefaultGlobalRateLimitPerMin = 120

func loadEdge(r *reader, appEnv string) Edge {
	e := Edge{
		CompressionEnabled:    r.boolean("HTTP_COMPRESSION_ENABLED", true),
		GlobalRateLimitPerMin: r.positiveInt("RATE_LIMIT_GLOBAL_PER_MIN", DefaultGlobalRateLimitPerMin),
	}
	if e.GlobalRateLimitPerMin != DefaultGlobalRateLimitPerMin && appEnv != EnvDevelopment && appEnv != EnvTest {
		r.fail("RATE_LIMIT_GLOBAL_PER_MIN", "solo se puede cambiar en development y test")
		e.GlobalRateLimitPerMin = DefaultGlobalRateLimitPerMin
	}
	e.HSTSMaxAge = loadHSTSMaxAge(r, appEnv)
	e.HSTSIncludeSubDomains = appEnv == EnvProduction && e.HSTSMaxAge > 0
	for _, s := range r.list("TRUSTED_PROXIES") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			r.fail("TRUSTED_PROXIES", "cada valor debe ser una red CIDR, por ejemplo 10.0.0.0/8")
			continue
		}
		e.TrustedProxies = append(e.TrustedProxies, p.Masked())
	}
	return e
}

// loadHSTSMaxAge lee HSTS_MAX_AGE (duración Go, p. ej. 24h o 8760h; 0 la
// desactiva). Un max-age largo es difícil de revertir: en producción se puede
// arrancar con un valor corto y subirlo de forma gradual.
func loadHSTSMaxAge(r *reader, appEnv string) time.Duration {
	def := time.Duration(0)
	switch appEnv {
	case EnvProduction:
		def = HSTSProductionMaxAge
	case EnvStaging:
		def = HSTSStagingMaxAge
	}
	v, ok := r.value("HSTS_MAX_AGE")
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	switch {
	case err != nil:
		r.fail("HSTS_MAX_AGE", "duración inválida (ejemplos: 0, 24h, 8760h)")
		return def
	case d < 0 || d > HSTSMaxAgeLimit:
		r.fail("HSTS_MAX_AGE", "debe estar entre 0 y 17520h (2 años)")
		return def
	case d > 0 && !isDeployed(appEnv):
		r.fail("HSTS_MAX_AGE", "solo se puede activar en staging y production (nunca en HTTP plano)")
		return def
	}
	return d
}
