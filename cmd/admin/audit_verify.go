package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	auditmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/config"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/mongodb"
)

// auditVerifyTimeout es el plazo total de `admin audit-verify`.
const auditVerifyTimeout = 10 * time.Minute

// Códigos de salida de `admin audit-verify` (spec 020, T011).
const (
	auditVerifyOK       = 0 // la cadena es íntegra (y contiene el ancla, si se dio)
	auditVerifyTampered = 1 // hay manipulación: registro roto o ancla no encontrada
	auditVerifyFailure  = 2 // uso, configuración, conexión o lectura
)

// auditFactory abre el lector de la cadena; closeFn cierra la conexión.
type auditFactory func(ctx context.Context, cfg config.Config) (r audit.Reader, closeFn func(), err error)

// mongoAudit es la auditFactory real: solo lee (rol read basta).
func mongoAudit(ctx context.Context, cfg config.Config) (audit.Reader, func(), error) {
	mc, err := mongodb.Connect(ctx, cfg.MongoURI, cfg.MongoConnectTimeout, mongodb.WithTLSCAFile(cfg.MongoTLSCAFile))
	if err != nil {
		return nil, nil, fmt.Errorf("conectar a MongoDB: %w", err)
	}
	return auditmongo.NewReader(mc.Database(cfg.MongoDB)), func() { _ = mc.Disconnect(context.Background()) }, nil
}

// runAuditVerify es `admin audit-verify [--head HASH] [--export-head]` (spec
// 020, RF-06, RF-08): recorre audit_log en orden de seq, recalcula la cadena de
// hash y detecta un registro modificado, eliminado, duplicado, reordenado o
// insertado a mano. Solo lee y solo imprime la posición (seq), el identificador
// del documento y el tipo de ruptura: nunca valores del registro.
//
//   - Sale con 0 si la cadena es íntegra e informa el total y el hash de cabeza.
//   - Sale con 1 si detecta manipulación (primer punto de ruptura) o si --head
//     (un hash de cabeza anclado fuera de la base) no aparece en la cadena: se
//     borró la cola o se reescribió.
//   - Sale con 2 ante un error de uso, configuración, conexión o lectura.
//   - --export-head imprime solo «total hash» (sin datos) para anclarlo fuera de
//     la base: en el issue de la revisión, en el repositorio o en un correo.
func runAuditVerify(args []string, stdout, stderr io.Writer, load func() (config.Config, error), open auditFactory) int {
	fs := flag.NewFlagSet("audit-verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	head := fs.String("head", "", "hash de cabeza anclado fuera de la base (64 hexadecimales)")
	export := fs.Bool("export-head", false, "imprimir solo «total hash» de la cabeza para anclarlo")
	if err := fs.Parse(args); err != nil {
		return auditVerifyFailure
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "audit-verify: argumentos de más")
		return auditVerifyFailure
	}
	v, ok := audit.NewVerifier(strings.ToLower(strings.TrimSpace(*head)))
	if !ok {
		_, _ = fmt.Fprintln(stderr, "audit-verify: --head debe ser un hash SHA-256 de 64 caracteres hexadecimales")
		return auditVerifyFailure
	}
	cfg, err := load()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return auditVerifyFailure
	}
	ctx, cancel := context.WithTimeout(context.Background(), auditVerifyTimeout)
	defer cancel()
	reader, closeFn, err := open(ctx, cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %s\n", redact(err.Error(), cfg.MongoURI))
		return auditVerifyFailure
	}
	defer closeFn()

	err = reader.Scan(ctx, func(r audit.Record) (bool, error) { return v.Add(r) != nil, nil })
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %s\n", redact(err.Error(), cfg.MongoURI))
		return auditVerifyFailure
	}
	if b := v.Broken(); b != nil {
		_, _ = fmt.Fprintf(stderr, "audit-verify: MANIPULACIÓN detectada en seq=%d id=%q: %s\n", b.Seq, b.ID, b.Kind)
		return auditVerifyTampered
	}
	res := v.Result()
	if res.AnchorChecked && !res.AnchorFound {
		_, _ = fmt.Fprintln(stderr, "audit-verify: el hash anclado no aparece en la cadena: se borró la cola o se reescribió la cadena")
		return auditVerifyTampered
	}
	if *export {
		_, _ = fmt.Fprintf(stdout, "%d %s\n", res.Count, res.Head)
		return auditVerifyOK
	}
	_, _ = fmt.Fprintf(stdout, "audit-verify: cadena íntegra\nregistros: %d\ncabeza: %s\n", res.Count, res.Head)
	if res.AnchorChecked {
		_, _ = fmt.Fprintln(stdout, "ancla: encontrada en la cadena")
	}
	return auditVerifyOK
}
