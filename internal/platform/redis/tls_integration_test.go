//go:build integration

package redis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/tlstest"
)

const tlsUser, tlsPassword = "vaiven_test", "clave-de-prueba-0123456789"

// aclFor produce el mismo archivo ACL que deploy/ha/tls-init.sh (subcomando
// acl): `default` apagado y un usuario por entorno limitado a sus claves
// vaiven:<entorno>: y a los comandos que usa la API. Si cambias uno, cambia el
// otro: esta prueba es la que demuestra que la lista alcanza.
func aclFor(appEnv, user, password string) string {
	sum := sha256.Sum256([]byte(password))
	return strings.Join([]string{
		"user default off",
		fmt.Sprintf("user %s on #%s ~vaiven:%s:* resetchannels -@all +@read +@write +@keyspace +@scripting +@connection +ping -@dangerous",
			user, hex.EncodeToString(sum[:]), appEnv),
	}, "\n") + "\n"
}

// startTLSRedis levanta Redis 7 como en deploy/base: solo `tls-port`, `port 0`
// y ACL sin usuario default. Devuelve el puerto publicado en la máquina.
func startTLSRedis(t *testing.T, b tlstest.Bundle, acl string) string {
	t.Helper()
	ctx := context.Background()
	aclFile := filepath.Join(t.TempDir(), "users.acl")
	if err := os.WriteFile(aclFile, []byte(acl), 0o644); err != nil { //nolint:gosec // solo pruebas
		t.Fatal(err)
	}
	req := testcontainers.ContainerRequest{
		Image:        "redis:7",
		ExposedPorts: []string{"6379/tcp"},
		Cmd: []string{
			"redis-server", "--port", "0", "--tls-port", "6379",
			"--tls-cert-file", "/tls/server.crt", "--tls-key-file", "/tls/server.key",
			"--tls-ca-cert-file", "/tls/ca.crt", "--tls-auth-clients", "no",
			"--aclfile", "/tls/users.acl",
		},
		Files: []testcontainers.ContainerFile{
			{HostFilePath: b.CertFile, ContainerFilePath: "/tls/server.crt", FileMode: 0o644},
			{HostFilePath: b.KeyFile, ContainerFilePath: "/tls/server.key", FileMode: 0o644},
			{HostFilePath: b.CAFile, ContainerFilePath: "/tls/ca.crt", FileMode: 0o644},
			{HostFilePath: aclFile, ContainerFilePath: "/tls/users.acl", FileMode: 0o644},
		},
		WaitingFor: wait.ForLog("Ready to accept connections").WithStartupTimeout(time.Minute),
	}
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: req, Started: true})
	if err != nil {
		t.Fatalf("no se pudo iniciar Redis con TLS: %v", err)
	}
	t.Cleanup(func() { _ = c.Terminate(context.Background()) })
	port, err := c.MappedPort(ctx, "6379/tcp")
	if err != nil {
		t.Fatalf("MappedPort: %v", err)
	}
	return port.Port()
}

// TestIntegrationTLSAndACL comprueba la spec 024 (CA-03 a CA-05): con la CA y
// el usuario del entorno el límite, la caché y la revocación funcionan; en
// claro, sin usuario o con `default` no se entra; el usuario no toca claves de
// otro entorno.
func TestIntegrationTLSAndACL(t *testing.T) {
	names, ips := tlstest.Local()
	b := tlstest.Generate(t, t.TempDir(), names, ips)
	port := startTLSRedis(t, b, aclFor("test", tlsUser, tlsPassword))
	ctx := context.Background()
	tlsURL := fmt.Sprintf("rediss://%s:%s@localhost:%s/0", tlsUser, tlsPassword, port)

	t.Run("TLS y usuario del entorno: limiter, caché y revocación", func(t *testing.T) {
		c, err := NewClient(tlsURL, "test", WithTLSCAFile(b.CAFile))
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		defer func() { _ = c.Close() }()
		if err := c.Ping(ctx); err != nil {
			t.Fatalf("Ping: %v", err)
		}
		l := NewLimiter(c)
		for i := 1; i <= 2; i++ {
			if ok, err := l.Allow(ctx, "ip:9", 2, time.Minute); err != nil || !ok {
				t.Fatalf("Allow %d: ok=%v err=%v", i, ok, err)
			}
		}
		if ok, err := l.Allow(ctx, "ip:9", 2, time.Minute); err != nil || ok {
			t.Errorf("la tercera debía rechazarse: ok=%v err=%v", ok, err)
		}
		cache := NewCache(c)
		if err := cache.Set(ctx, "k", []byte("v"), time.Minute); err != nil {
			t.Fatalf("Set: %v", err)
		}
		if v, ok, err := cache.Get(ctx, "k"); err != nil || !ok || string(v) != "v" {
			t.Errorf("Get = %q %v %v", v, ok, err)
		}
		rev := NewRevocations(c)
		if err := rev.RevokeToken(ctx, "j1", time.Now().Add(time.Minute)); err != nil {
			t.Fatalf("RevokeToken: %v", err)
		}
		if err := rev.RevokeUserBefore(ctx, "u1", time.Now(), time.Minute); err != nil {
			t.Fatalf("RevokeUserBefore (script Lua): %v", err)
		}
		if got, err := rev.IsRevoked(ctx, "u1", "j1", time.Now().Add(-time.Hour)); err != nil || !got {
			t.Errorf("IsRevoked = %v %v, quiero true", got, err)
		}
	})

	t.Run("el usuario no toca claves de otro entorno", func(t *testing.T) {
		c, err := NewClient(tlsURL, "test", WithTLSCAFile(b.CAFile))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		err = c.rdb.Set(ctx, "vaiven:production:cache:k", "x", time.Minute).Err()
		if err == nil || !strings.Contains(err.Error(), "NOPERM") {
			t.Errorf("escribir fuera del prefijo debía dar NOPERM, dio: %v", err)
		}
		if err := c.rdb.FlushAll(ctx).Err(); err == nil {
			t.Error("FLUSHALL debía estar prohibido")
		}
	})

	t.Run("sin usuario o con default no se entra", func(t *testing.T) {
		for name, url := range map[string]string{
			"default sin contraseña": fmt.Sprintf("rediss://localhost:%s/0", port),
			"default con contraseña": fmt.Sprintf("rediss://:%s@localhost:%s/0", tlsPassword, port),
			"contraseña errónea":     fmt.Sprintf("rediss://%s:otra@localhost:%s/0", tlsUser, port),
		} {
			c, err := NewClient(url, "test", WithTLSCAFile(b.CAFile))
			if err != nil {
				t.Fatalf("%s: NewClient: %v", name, err)
			}
			if err := c.Ping(ctx); err == nil {
				t.Errorf("%s: Ping debía fallar", name)
			}
			_ = c.Close()
		}
	})

	t.Run("conexión en claro falla", func(t *testing.T) {
		c, err := NewClient(fmt.Sprintf("redis://%s:%s@localhost:%s/0", tlsUser, tlsPassword, port), "test")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		if err := c.Ping(ctx); err == nil {
			t.Error("Ping en claro debía fallar contra tls-port")
		}
	})

	t.Run("otra CA falla", func(t *testing.T) {
		other := tlstest.Generate(t, t.TempDir(), names, ips)
		c, err := NewClient(tlsURL, "test", WithTLSCAFile(other.CAFile))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		if err := c.Ping(ctx); err == nil {
			t.Error("Ping con una CA ajena debía fallar")
		}
	})
}
