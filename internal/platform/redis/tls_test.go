package redis

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/tlstest"
)

func TestNewClientWithTLSCA(t *testing.T) {
	names, ips := tlstest.Local()
	b := tlstest.Generate(t, t.TempDir(), names, ips)

	c, err := NewClient("rediss://vaiven_test:clave@localhost:6379/0", "test", WithTLSCAFile(b.CAFile))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer func() { _ = c.Close() }()
	cfg := c.rdb.Options().TLSConfig
	if cfg == nil || cfg.RootCAs == nil {
		t.Fatal("la conexión debe usar TLS con la CA dada")
	}
	if cfg.InsecureSkipVerify {
		t.Error("nunca se desactiva la verificación")
	}
	if cfg.ServerName != "localhost" {
		t.Errorf("ServerName = %q, quiero el host de la URL", cfg.ServerName)
	}
	if cfg.MinVersion < 0x0303 {
		t.Errorf("MinVersion = %#x, quiero TLS 1.2 o más", cfg.MinVersion)
	}
}

func TestNewClientTLSCAErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.pem")
	if err := os.WriteFile(bad, []byte("no es un certificado"), 0o600); err != nil {
		t.Fatal(err)
	}
	names, ips := tlstest.Local()
	good := tlstest.Generate(t, dir, names, ips).CAFile

	tests := []struct {
		name string
		url  string
		ca   string
	}{
		{"CA con redis:// plano", "redis://:clave@localhost:6379/0", good},
		{"archivo inexistente", "rediss://:clave@localhost:6379/0", filepath.Join(dir, "no-existe.pem")},
		{"PEM inválido", "rediss://:clave@localhost:6379/0", bad},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := NewClient(tt.url, "test", WithTLSCAFile(tt.ca))
			if err == nil {
				_ = c.Close()
				t.Fatal("NewClient: se esperaba error")
			}
			if !errors.Is(err, ErrInvalidTLS) {
				t.Errorf("NewClient: %v no envuelve ErrInvalidTLS", err)
			}
		})
	}
}

func TestNewClientWithoutCAKeepsURLBehaviour(t *testing.T) {
	c, err := NewClient("redis://:clave@localhost:6379/0", "test", WithTLSCAFile(""))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer func() { _ = c.Close() }()
	if c.rdb.Options().TLSConfig != nil {
		t.Error("redis:// sin CA no debe activar TLS")
	}
}
