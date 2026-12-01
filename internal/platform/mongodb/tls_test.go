package mongodb

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/tlstest"
)

func TestTLSConfigLoadsCA(t *testing.T) {
	names, ips := tlstest.Local()
	b := tlstest.Generate(t, t.TempDir(), names, ips)

	cfg, err := TLSConfig(b.CAFile)
	if err != nil {
		t.Fatalf("TLSConfig: %v", err)
	}
	if cfg.RootCAs == nil {
		t.Fatal("RootCAs debe contener la CA dada")
	}
	if cfg.InsecureSkipVerify {
		t.Error("nunca se desactiva la verificación")
	}
	if cfg.MinVersion < 0x0303 {
		t.Errorf("MinVersion = %#x, quiero TLS 1.2 o más", cfg.MinVersion)
	}
}

func TestTLSConfigRejectsBadCA(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.pem")
	if err := os.WriteFile(bad, []byte("no es un certificado"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		"archivo inexistente": filepath.Join(dir, "no-existe.pem"),
		"PEM inválido":        bad,
	}
	for name, path := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := TLSConfig(path); !errors.Is(err, ErrInvalidParams) {
				t.Fatalf("TLSConfig = %v, quiero ErrInvalidParams", err)
			}
		})
	}
}

func TestConnectWithBadTLSCAFailsBeforeConnecting(t *testing.T) {
	start := time.Now()
	c, err := Connect(context.Background(), "mongodb://127.0.0.1:1/?directConnection=true", 5*time.Second,
		WithTLSCAFile(filepath.Join(t.TempDir(), "no-existe.pem")))
	if err == nil {
		_ = c.Disconnect(context.Background())
		t.Fatal("Connect: se esperaba error por la CA")
	}
	if !errors.Is(err, ErrInvalidParams) {
		t.Errorf("Connect: %v no envuelve ErrInvalidParams", err)
	}
	if time.Since(start) > time.Second {
		t.Error("el error de CA debe ser inmediato, sin esperar la selección de servidor")
	}
}

func TestWithTLSCAFileEmptyKeepsURIBehaviour(t *testing.T) {
	var st settings
	WithTLSCAFile("   ")(&st)
	if st.tlsCAFile != "" {
		t.Errorf("tlsCAFile = %q, quiero vacío", st.tlsCAFile)
	}
}
