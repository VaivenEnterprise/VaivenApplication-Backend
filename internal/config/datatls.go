package config

import (
	"net"
	"net/url"
	"strings"
)

// internalDataHosts son los hosts que no salen de la máquina o de la red de
// Compose del propio entorno: ahí la política de TLS hacia las bases no obliga
// a cifrar (spec 024, RF-03). Cualquier otro host en staging o production
// (p. ej. la IP privada de VM1 vista desde VM2) exige TLS.
var internalDataHosts = map[string]bool{
	"localhost": true,
	"127.0.0.1": true,
	"::1":       true,
	"mongo":     true,
	"redis":     true,
}

// validateDataTLS aplica la política de la spec 024: en staging y production,
// MongoDB y Redis solo se alcanzan sin TLS si el host es local o un servicio
// interno de Compose. DATA_TLS_ALLOW_PLAINTEXT=true es una excepción temporal
// y explícita para la ventana de migración (docs/seguridad/tls-interno-runbook.md);
// la API la anuncia en el arranque (Config.DataTLSAllowPlaintext).
func validateDataTLS(r *reader, cfg Config) {
	if cfg.Redis.TLSCAFile != "" && !strings.HasPrefix(cfg.Redis.URL.Reveal(), "rediss://") {
		r.fail("REDIS_TLS_CA_FILE", "exige REDIS_URL con rediss://")
	}
	if !isDeployed(cfg.AppEnv) || cfg.DataTLSAllowPlaintext {
		return
	}
	if cfg.MongoURI != "" && !mongoTLSRequested(cfg.MongoURI) && cfg.MongoTLSCAFile == "" && !allInternal(mongoHosts(cfg.MongoURI)) {
		r.fail("MONGO_URI", "en "+cfg.AppEnv+" un host que no es local ni un servicio interno exige TLS (MONGO_TLS_CA_FILE o tls=true)")
	}
	if rawURL := cfg.Redis.URL.Reveal(); rawURL != "" && !strings.HasPrefix(rawURL, "rediss://") && !allInternal(redisHosts(rawURL)) {
		// No se muestra el valor: puede llevar la contraseña.
		r.fail("REDIS_URL", "en "+cfg.AppEnv+" un host que no es local ni un servicio interno exige rediss://")
	}
}

func allInternal(hosts []string) bool {
	if len(hosts) == 0 {
		return false
	}
	for _, h := range hosts {
		if !internalDataHosts[strings.ToLower(h)] {
			return false
		}
	}
	return true
}

// mongoTLSRequested indica si la URI pide TLS (tls=true o ssl=true) o es
// mongodb+srv, que lo activa por omisión.
func mongoTLSRequested(uri string) bool {
	if strings.HasPrefix(uri, "mongodb+srv://") {
		return true
	}
	_, query, _ := strings.Cut(uri, "?")
	values, err := url.ParseQuery(query)
	if err != nil {
		return false
	}
	for k, v := range values {
		if (strings.EqualFold(k, "tls") || strings.EqualFold(k, "ssl")) && len(v) > 0 && strings.EqualFold(v[0], "true") {
			return true
		}
	}
	return false
}

// mongoHosts extrae los hosts (sin puerto) de una URI mongodb://, que puede
// llevar varios separados por comas y por eso no se puede leer con net/url.
func mongoHosts(uri string) []string {
	rest := strings.TrimPrefix(strings.TrimPrefix(uri, "mongodb+srv://"), "mongodb://")
	authority, _, _ := strings.Cut(rest, "/")
	authority, _, _ = strings.Cut(authority, "?")
	if i := strings.LastIndex(authority, "@"); i >= 0 {
		authority = authority[i+1:]
	}
	var hosts []string
	for _, hp := range strings.Split(authority, ",") {
		if hp = strings.TrimSpace(hp); hp != "" {
			hosts = append(hosts, hostOnly(hp))
		}
	}
	return hosts
}

func redisHosts(rawURL string) []string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	return []string{u.Hostname()}
}

// hostOnly quita el puerto de «host», «host:puerto» o «[::1]:puerto».
func hostOnly(hp string) string {
	if h, _, err := net.SplitHostPort(hp); err == nil {
		return h
	}
	return strings.Trim(hp, "[]")
}
