package config

import (
	"strings"
	"testing"
)

func TestDataTLSPolicy(t *testing.T) {
	const (
		mongoVM2   = "mongodb://vaiven_app:p@10.20.1.10:27017/vaiven_staging?directConnection=true&authSource=vaiven_staging"
		mongoLocal = "mongodb://vaiven_app:p@mongo:27017/vaiven_staging?replicaSet=rs0&authSource=vaiven_staging"
		redisVM2   = "redis://u:p@10.20.1.10:6379/0"
		rediss     = "rediss://vaiven_staging:p@10.20.1.10:6379/0"
	)
	tests := []struct {
		name string
		edit func(env)
		vars []string // variables que el error debe nombrar; vacío = sin error
	}{
		{"servicios internos en claro (VM1 antes de migrar)", func(e env) { e["MONGO_URI"] = mongoLocal }, nil},
		{"localhost en claro", func(_ env) {}, nil},
		{"Mongo por IP privada sin TLS", func(e env) { e["MONGO_URI"] = mongoVM2 }, []string{"MONGO_URI"}},
		{"Mongo por IP privada con CA", func(e env) { e["MONGO_URI"] = mongoVM2; e["MONGO_TLS_CA_FILE"] = "/tls/ca.crt" }, nil},
		{"Mongo por IP privada con tls=true", func(e env) { e["MONGO_URI"] = mongoVM2 + "&tls=true" }, nil},
		{"Mongo con varios hosts, uno externo", func(e env) {
			e["MONGO_URI"] = "mongodb://u:p@mongo:27017,10.0.0.5:27017/db?replicaSet=rs0"
		}, []string{"MONGO_URI"}},
		{"Redis por IP privada sin TLS", func(e env) { e["REDIS_URL"] = redisVM2 }, []string{"REDIS_URL"}},
		{"Redis por IP privada con rediss", func(e env) { e["REDIS_URL"] = rediss }, nil},
		{"CA de Redis con redis:// plano", func(e env) { e["REDIS_TLS_CA_FILE"] = "/tls/ca.crt" }, []string{"REDIS_TLS_CA_FILE"}},
		{"excepción temporal explícita", func(e env) {
			e["MONGO_URI"] = mongoVM2
			e["REDIS_URL"] = redisVM2
			e["DATA_TLS_ALLOW_PLAINTEXT"] = "true"
		}, nil},
		{"TLS completo (VM2 migrada)", func(e env) {
			e["MONGO_URI"] = mongoVM2
			e["MONGO_TLS_CA_FILE"] = "/tls/ca.crt"
			e["REDIS_URL"] = rediss
			e["REDIS_TLS_CA_FILE"] = "/tls/ca.crt"
		}, nil},
	}
	for _, appEnv := range []string{"staging", "production"} {
		for _, tt := range tests {
			t.Run(appEnv+"/"+tt.name, func(t *testing.T) {
				e := deployed()
				e["APP_ENV"] = appEnv
				tt.edit(e)
				_, err := load(e.lookup)
				if len(tt.vars) == 0 {
					if err != nil {
						t.Fatalf("load: error inesperado: %v", err)
					}
					return
				}
				if err == nil {
					t.Fatalf("load: se esperaba error por %v", tt.vars)
				}
				for _, v := range tt.vars {
					if !strings.Contains(err.Error(), v) {
						t.Errorf("el error no nombra %s: %v", v, err)
					}
				}
				if strings.Contains(err.Error(), "10.20.1.10") || strings.Contains(err.Error(), ":p@") {
					t.Errorf("el error no debe repetir la URI: %v", err)
				}
			})
		}
	}
}

func TestDataTLSNotEnforcedInDevelopment(t *testing.T) {
	e := valid()
	e["MONGO_URI"] = "mongodb://10.20.1.10:27017/?directConnection=true"
	e["REDIS_URL"] = "redis://:p@10.20.1.10:6379/0"
	if _, err := load(e.lookup); err != nil {
		t.Fatalf("development no exige TLS: %v", err)
	}
}

func TestDataTLSLoadsFiles(t *testing.T) {
	e := deployed()
	e["MONGO_URI"] = "mongodb://u:p@10.20.1.10:27017/db?directConnection=true"
	e["MONGO_TLS_CA_FILE"] = "/tls/ca.crt"
	e["REDIS_URL"] = "rediss://u:p@10.20.1.10:6379/0"
	e["REDIS_TLS_CA_FILE"] = "/tls/ca.crt"
	cfg, err := load(e.lookup)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.MongoTLSCAFile != "/tls/ca.crt" || cfg.Redis.TLSCAFile != "/tls/ca.crt" {
		t.Errorf("CA = %q / %q", cfg.MongoTLSCAFile, cfg.Redis.TLSCAFile)
	}
	if cfg.DataTLSAllowPlaintext {
		t.Error("DataTLSAllowPlaintext debe ser falso por omisión")
	}
}

func TestMongoHosts(t *testing.T) {
	tests := map[string][]string{
		"mongodb://u:p@a:1,b:2/db?x=1": {"a", "b"},
		"mongodb://[::1]:27017/":       {"::1"},
		"mongodb://localhost/":         {"localhost"},
		"mongodb://u:p%40x@h:1?x=1":    {"h"},
	}
	for uri, want := range tests {
		got := mongoHosts(uri)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("mongoHosts(%q) = %v, quiero %v", uri, got, want)
		}
	}
}
