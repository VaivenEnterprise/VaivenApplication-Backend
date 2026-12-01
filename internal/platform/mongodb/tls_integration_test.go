//go:build integration

package mongodb

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/tlstest"
)

// startTLSMongo levanta un MongoDB 7 con `--tlsMode requireTLS`, igual que
// deploy/base y deploy/production (spec 024), con un certificado cuyo SAN son
// los dns e ip dados. Devuelve el puerto publicado en la máquina.
func startTLSMongo(t *testing.T, b tlstest.Bundle) string {
	t.Helper()
	ctx := context.Background()
	req := testcontainers.ContainerRequest{
		Image:        "mongo:7",
		ExposedPorts: []string{"27017/tcp"},
		Cmd: []string{
			"mongod", "--bind_ip_all",
			"--tlsMode", "requireTLS",
			"--tlsCertificateKeyFile", "/tls/server.pem",
			"--tlsCAFile", "/tls/ca.crt",
			"--tlsAllowConnectionsWithoutCertificates",
		},
		Files: []testcontainers.ContainerFile{
			{HostFilePath: b.CombinedFile, ContainerFilePath: "/tls/server.pem", FileMode: 0o644},
			{HostFilePath: b.CAFile, ContainerFilePath: "/tls/ca.crt", FileMode: 0o644},
		},
		WaitingFor: wait.ForLog("Waiting for connections").WithStartupTimeout(2 * time.Minute),
	}
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: req, Started: true})
	if err != nil {
		t.Fatalf("no se pudo iniciar MongoDB con TLS: %v", err)
	}
	t.Cleanup(func() { _ = c.Terminate(context.Background()) })
	port, err := c.MappedPort(ctx, "27017/tcp")
	if err != nil {
		t.Fatalf("MappedPort: %v", err)
	}
	return port.Port()
}

func tlsURI(host, port string) string {
	return fmt.Sprintf("mongodb://%s/?directConnection=true", net.JoinHostPort(host, port))
}

// TestIntegrationTLSRequired comprueba lo que exige la spec 024 (CA-01, CA-02):
// con la CA correcta la conexión TLS funciona; en claro, con otra CA o con un
// nombre que no está en el SAN, falla.
func TestIntegrationTLSRequired(t *testing.T) {
	names, ips := tlstest.Local()
	good := tlstest.Generate(t, t.TempDir(), names, ips)
	port := startTLSMongo(t, good)
	ctx := context.Background()

	t.Run("TLS con la CA correcta funciona", func(t *testing.T) {
		c, err := Connect(ctx, tlsURI("localhost", port), 30*time.Second, WithTLSCAFile(good.CAFile))
		if err != nil {
			t.Fatalf("Connect con TLS: %v", err)
		}
		defer func() { _ = c.Disconnect(ctx) }()
		if err := c.Ping(ctx); err != nil {
			t.Errorf("Ping: %v", err)
		}
	})

	t.Run("tlsCAFile en la URI también funciona", func(t *testing.T) {
		uri := tlsURI("localhost", port) + "&tls=true&tlsCAFile=" + good.CAFile
		c, err := Connect(ctx, uri, 30*time.Second)
		if err != nil {
			t.Fatalf("Connect con tlsCAFile en la URI: %v", err)
		}
		_ = c.Disconnect(ctx)
	})

	t.Run("conexión en claro falla", func(t *testing.T) {
		c, err := Connect(ctx, tlsURI("localhost", port), 3*time.Second)
		if err == nil {
			_ = c.Disconnect(ctx)
			t.Fatal("Connect en claro debía fallar contra requireTLS")
		}
	})

	t.Run("otra CA falla", func(t *testing.T) {
		other := tlstest.Generate(t, t.TempDir(), names, ips)
		c, err := Connect(ctx, tlsURI("localhost", port), 3*time.Second, WithTLSCAFile(other.CAFile))
		if err == nil {
			_ = c.Disconnect(ctx)
			t.Fatal("Connect con una CA ajena debía fallar")
		}
	})
}

// TestIntegrationTLSHostnameMustMatchSAN: un certificado válido pero emitido
// para otro nombre (aquí solo «mongo») se rechaza al conectar por «localhost».
func TestIntegrationTLSHostnameMustMatchSAN(t *testing.T) {
	b := tlstest.Generate(t, t.TempDir(), []string{"mongo"}, nil)
	port := startTLSMongo(t, b)
	c, err := Connect(context.Background(), tlsURI("localhost", port), 3*time.Second, WithTLSCAFile(b.CAFile))
	if err == nil {
		_ = c.Disconnect(context.Background())
		t.Fatal("Connect debía fallar: «localhost» no está en el SAN")
	}
}
