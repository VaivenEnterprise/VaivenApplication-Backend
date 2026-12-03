// Package mongodb crea y verifica la conexión con MongoDB (spec 002, plan §4.5).
// Es infraestructura genérica: no conoce colecciones ni reglas de negocio.
package mongodb

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// PingTimeout es el tiempo máximo de Ping, pensado para /readyz.
const PingTimeout = 2 * time.Second

// ErrInvalidParams indica que la URI o el timeout no son válidos, antes de
// intentar cualquier conexión.
var ErrInvalidParams = errors.New("parámetros de conexión inválidos")

// Option ajusta la conexión de Connect (spec 024).
type Option func(*settings)

type settings struct {
	tlsCAFile string
}

// WithTLSCAFile activa TLS y confía solo en la CA privada del archivo PEM
// indicado (spec 024, RF-01). Una ruta vacía no cambia nada: la conexión sigue
// lo que diga la URI. La verificación del certificado y del nombre del
// servidor nunca se desactiva.
func WithTLSCAFile(path string) Option {
	return func(s *settings) { s.tlsCAFile = strings.TrimSpace(path) }
}

// Client envuelve el cliente del driver para exponer solo lo que usa la API.
type Client struct {
	mc *mongo.Client
}

// Connect valida los parámetros, crea el cliente y hace ping dentro de timeout.
// Si el ping falla, cierra el cliente antes de devolver el error.
func Connect(ctx context.Context, uri string, timeout time.Duration, opts ...Option) (*Client, error) {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return nil, fmt.Errorf("mongodb: %w: URI vacía", ErrInvalidParams)
	}
	if !strings.HasPrefix(uri, "mongodb://") && !strings.HasPrefix(uri, "mongodb+srv://") {
		return nil, fmt.Errorf("mongodb: %w: la URI debe empezar con mongodb:// o mongodb+srv://", ErrInvalidParams)
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("mongodb: %w: el timeout debe ser mayor que cero", ErrInvalidParams)
	}

	var st settings
	for _, o := range opts {
		o(&st)
	}
	clientOpts := clientOptions(uri, timeout)
	if st.tlsCAFile != "" {
		cfg, err := TLSConfig(st.tlsCAFile)
		if err != nil {
			return nil, fmt.Errorf("mongodb: %w", err)
		}
		clientOpts.SetTLSConfig(cfg)
	}
	mc, err := mongo.Connect(clientOpts)
	if err != nil {
		// El driver valida la URI aquí; nunca se incluye la URI en el error
		// porque puede llevar la contraseña (Art. VI).
		return nil, fmt.Errorf("mongodb: %w: %w", ErrInvalidParams, err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := mc.Ping(pingCtx, nil); err != nil {
		_ = mc.Disconnect(context.Background())
		return nil, fmt.Errorf("mongodb: ping: %w", err)
	}
	return &Client{mc: mc}, nil
}

// Ping comprueba que MongoDB responde, con un máximo de PingTimeout.
func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, PingTimeout)
	defer cancel()
	if err := c.mc.Ping(ctx, nil); err != nil {
		return fmt.Errorf("mongodb: ping: %w", err)
	}
	return nil
}

// Database devuelve el manejador de la base indicada.
func (c *Client) Database(name string) *mongo.Database {
	return c.mc.Database(name)
}

// Disconnect cierra las conexiones; se llama en el cierre ordenado (plan §4.6).
func (c *Client) Disconnect(ctx context.Context) error {
	if err := c.mc.Disconnect(ctx); err != nil {
		return fmt.Errorf("mongodb: disconnect: %w", err)
	}
	return nil
}

// clientOptions arma las opciones del cliente. Además de la URI y el plazo de
// selección de servidor, activa NilSliceAsEmpty y NilMapAsEmpty (spec 021,
// RF-10): un slice o map nil se guarda como [] o {} y nunca como null, así la
// base no acumula valores null por descuido. Solo afectan a la escritura; la
// lectura de documentos viejos con null sigue funcionando.
func clientOptions(uri string, timeout time.Duration) *options.ClientOptions {
	return options.Client().
		ApplyURI(uri).
		SetServerSelectionTimeout(timeout).
		SetBSONOptions(&options.BSONOptions{NilSliceAsEmpty: true, NilMapAsEmpty: true}).
		// Spec 027: un span por comando dentro de las peticiones trazadas.
		SetMonitor(TracingMonitor())
}

// TLSConfig arma la configuración TLS que confía solo en la CA del archivo PEM
// dado, con TLS 1.2 como mínimo. Verifica el certificado y el nombre del
// servidor contra el host de la conexión (SAN). Lo comparten MongoDB y Redis.
func TLSConfig(caFile string) (*tls.Config, error) {
	pem, err := os.ReadFile(caFile) //nolint:gosec // ruta de la CA elegida por el operador (MONGO_TLS_CA_FILE)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo leer la CA de TLS: %w", ErrInvalidParams, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("%w: la CA de TLS no contiene certificados PEM válidos", ErrInvalidParams)
	}
	return &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, nil
}
