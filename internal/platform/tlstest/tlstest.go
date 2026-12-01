// Package tlstest genera una CA privada y un certificado de servidor en
// archivos temporales para las pruebas de TLS hacia MongoDB y Redis (spec 024).
// Solo lo importan archivos _test.go: nunca entra en un binario de producción.
package tlstest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Bundle son los archivos PEM generados. Todos viven en el directorio dado.
type Bundle struct {
	// CAFile es el certificado público de la CA (lo que confía el cliente).
	CAFile string
	// CertFile y KeyFile son el certificado y la clave del servidor.
	CertFile, KeyFile string
	// CombinedFile es certificado + clave en un solo PEM (mongod).
	CombinedFile string
}

// Generate crea una CA nueva y un certificado de servidor firmado por ella con
// los nombres DNS y las IP dados como SAN. Los archivos quedan con modo 0644
// porque el usuario del contenedor de prueba no es el dueño.
func Generate(tb testing.TB, dir string, dnsNames []string, ips []net.IP) Bundle {
	tb.Helper()
	caKey := newKey(tb)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "vaiven-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		tb.Fatalf("tlstest: CA: %v", err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		tb.Fatalf("tlstest: CA: %v", err)
	}

	srvKey := newKey(tb)
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "vaiven-test-server"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		tb.Fatalf("tlstest: servidor: %v", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(srvKey)
	if err != nil {
		tb.Fatalf("tlstest: clave: %v", err)
	}

	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	b := Bundle{
		CAFile:       filepath.Join(dir, "ca.crt"),
		CertFile:     filepath.Join(dir, "server.crt"),
		KeyFile:      filepath.Join(dir, "server.key"),
		CombinedFile: filepath.Join(dir, "server.pem"),
	}
	write(tb, b.CAFile, caPEM)
	write(tb, b.CertFile, certPEM)
	write(tb, b.KeyFile, keyPEM)
	write(tb, b.CombinedFile, append(append([]byte{}, certPEM...), keyPEM...))
	return b
}

// Local son los nombres que usan las pruebas contra contenedores publicados
// en la máquina.
func Local() ([]string, []net.IP) {
	return []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
}

func newKey(tb testing.TB) *rsa.PrivateKey {
	tb.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		tb.Fatalf("tlstest: clave RSA: %v", err)
	}
	return k
}

func write(tb testing.TB, path string, data []byte) {
	tb.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // solo pruebas
		tb.Fatalf("tlstest: %v", err)
	}
}
