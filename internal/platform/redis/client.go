// Package redis implementa los puertos ratelimit.Limiter y cache.Cache con
// Redis y en memoria (RF-S5, plan P-S5). Es el único paquete que importa
// go-redis (Art. XIV.3). Redis nunca es fuente de verdad.
package redis

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// PingTimeout es el tiempo máximo de Ping, pensado para /readyz.
const PingTimeout = 2 * time.Second

// ErrInvalidURL indica una REDIS_URL que no se puede interpretar.
var ErrInvalidURL = errors.New("REDIS_URL inválida")

// ErrInvalidTLS indica una CA de TLS ilegible o incompatible con la URL.
var ErrInvalidTLS = errors.New("CA de TLS inválida")

// Option ajusta NewClient (spec 024).
type Option func(*settings)

type settings struct {
	tlsCAFile string
}

// WithTLSCAFile hace que la conexión confíe solo en la CA privada del archivo
// PEM indicado (spec 024, RF-02). Exige una URL rediss://; una ruta vacía no
// cambia nada. El certificado y el nombre del servidor siempre se verifican.
func WithTLSCAFile(path string) Option {
	return func(s *settings) { s.tlsCAFile = strings.TrimSpace(path) }
}

// Client envuelve la conexión y antepone el prefijo vaiven:<APP_ENV>: a las claves.
type Client struct {
	rdb    *goredis.Client
	prefix string
}

// NewClient crea el cliente sin conectarse todavía (go-redis conecta a demanda).
// El error nunca incluye la URL porque lleva la contraseña.
func NewClient(url, appEnv string, options ...Option) (*Client, error) {
	opts, err := goredis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("redis: %w", ErrInvalidURL)
	}
	var st settings
	for _, o := range options {
		o(&st)
	}
	if st.tlsCAFile != "" {
		if opts.TLSConfig == nil {
			return nil, fmt.Errorf("redis: %w: REDIS_TLS_CA_FILE exige una URL rediss://", ErrInvalidTLS)
		}
		pem, err := os.ReadFile(st.tlsCAFile) //nolint:gosec // ruta de la CA elegida por el operador (REDIS_TLS_CA_FILE)
		if err != nil {
			return nil, fmt.Errorf("redis: %w: no se pudo leer el archivo", ErrInvalidTLS)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("redis: %w: sin certificados PEM válidos", ErrInvalidTLS)
		}
		// go-redis ya fijó ServerName con el host de la URL: se conserva.
		opts.TLSConfig.RootCAs = pool
		opts.TLSConfig.MinVersion = tls.VersionTLS12
	}
	rdb := goredis.NewClient(opts)
	// Spec 027: un span por comando dentro de las peticiones trazadas.
	rdb.AddHook(tracingHook{})
	return &Client{rdb: rdb, prefix: Prefix(appEnv)}, nil
}

// Prefix devuelve el prefijo de claves de un entorno: vaiven:<APP_ENV>:.
func Prefix(appEnv string) string {
	return "vaiven:" + appEnv + ":"
}

// Ping comprueba que Redis responde, con un máximo de PingTimeout.
func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, PingTimeout)
	defer cancel()
	if err := c.rdb.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("redis: ping: %w", err)
	}
	return nil
}

// Close libera las conexiones.
func (c *Client) Close() error {
	return c.rdb.Close()
}

func (c *Client) key(k string) string {
	return c.prefix + k
}
