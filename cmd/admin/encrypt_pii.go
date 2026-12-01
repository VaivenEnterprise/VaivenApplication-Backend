package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	authmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/config"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/mongodb"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
)

// encryptPIITimeout es el plazo total de `admin encrypt-pii`.
const encryptPIITimeout = 30 * time.Minute

// Códigos de salida de `admin encrypt-pii` (spec 024, T031).
const (
	encryptPIIOK      = 0 // terminó (o el dry-run se mostró) sin teléfonos ilegibles
	encryptPIIPartial = 1 // hay teléfonos que no se pudieron descifrar (no se tocan)
	encryptPIIFailure = 2 // uso, configuración, conexión, plazo o escritura
)

// phoneReencryptor cifra (o cuenta) los teléfonos de users.
type phoneReencryptor interface {
	ReencryptPhones(ctx context.Context, apply bool) (authmongo.PhoneReport, error)
}

// piiFactory abre el re-cifrador; closeFn cierra la conexión.
type piiFactory func(ctx context.Context, cfg config.Config) (phoneReencryptor, func(), error)

// mongoPII es la piiFactory real. Necesita un usuario con rol readWrite y
// PII_ENCRYPTION_KEY (con PII_ENCRYPTION_KEY_PREVIOUS al rotar).
func mongoPII(ctx context.Context, cfg config.Config) (phoneReencryptor, func(), error) {
	if cfg.Auth.PIIEncryptionKey == "" {
		return nil, nil, errors.New("falta PII_ENCRYPTION_KEY")
	}
	c, err := security.NewPIICipher(cfg.Auth.PIIEncryptionKey.Reveal(), cfg.Auth.PIIEncryptionKeyPrevious.Reveal())
	if err != nil {
		return nil, nil, fmt.Errorf("configurar el cifrado de datos personales: %w", err)
	}
	mc, err := mongodb.Connect(ctx, cfg.MongoURI, cfg.MongoConnectTimeout, mongodb.WithTLSCAFile(cfg.MongoTLSCAFile))
	if err != nil {
		return nil, nil, fmt.Errorf("conectar a MongoDB: %w", err)
	}
	repo := authmongo.NewUserRepo(mc.Database(cfg.MongoDB)).WithPIICipher(c, true)
	return repo, func() { _ = mc.Disconnect(context.Background()) }, nil
}

type piiOptions struct {
	apply, yesProduction bool
	backupRef            string
}

func parsePIIArgs(args []string, stderr io.Writer) (piiOptions, bool) {
	var o piiOptions
	fs := flag.NewFlagSet("encrypt-pii", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&o.apply, "apply", false, "")
	fs.BoolVar(&o.yesProduction, "yes-production", false, "")
	fs.StringVar(&o.backupRef, "backup-ref", "", "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		_, _ = fmt.Fprint(stderr, "uso: admin encrypt-pii [--apply --backup-ref <texto> [--yes-production]]\n")
		return o, false
	}
	return o, true
}

// runEncryptPII cifra los teléfonos en claro de users con la llave actual y
// re-cifra los de la llave anterior. Dry-run por omisión; --apply exige
// --backup-ref y, en producción, --yes-production. Idempotente. Imprime solo
// conteos: nunca teléfonos ni ids.
func runEncryptPII(args []string, stdout, stderr io.Writer, load func() (config.Config, error), open piiFactory) int {
	o, ok := parsePIIArgs(args, stderr)
	if !ok {
		return encryptPIIFailure
	}
	ref := strings.TrimSpace(o.backupRef)
	if o.apply {
		if ref == "" {
			_, _ = fmt.Fprintln(stderr, "error: --apply exige --backup-ref <texto> con la referencia del respaldo previo (docs/respaldos.md)")
			return encryptPIIFailure
		}
		if len(ref) > 200 {
			_, _ = fmt.Fprintln(stderr, "error: --backup-ref es demasiado largo (máximo 200 caracteres)")
			return encryptPIIFailure
		}
	}
	cfg, err := load()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return encryptPIIFailure
	}
	if o.apply && cfg.IsProduction() && !o.yesProduction {
		_, _ = fmt.Fprintln(stderr, "error: con APP_ENV=production, --apply exige además --yes-production")
		return encryptPIIFailure
	}
	ctx, cancel := context.WithTimeout(context.Background(), encryptPIITimeout)
	defer cancel()
	re, closeFn, err := open(ctx, cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %s\n", redact(err.Error(), cfg.MongoURI))
		return encryptPIIFailure
	}
	defer closeFn()
	mode := "DRY-RUN (no se escribe nada)"
	if o.apply {
		mode = "APPLY, backup-ref=" + strconv.Quote(ref)
	}
	_, _ = fmt.Fprintf(stdout, "encrypt-pii: %s\n", mode)
	rep, err := re.ReencryptPhones(ctx, o.apply)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %s\n", redact(err.Error(), cfg.MongoURI))
		return encryptPIIFailure
	}
	verb, n := "cifraría", rep.Plain+rep.OldKey
	if o.apply {
		verb, n = "cifró", rep.Updated
	}
	_, _ = fmt.Fprintf(stdout, "users.phone revisados=%d en_claro=%d llave_anterior=%d llave_actual=%d ilegibles=%d %s=%d\n",
		rep.Scanned, rep.Plain, rep.OldKey, rep.Current, rep.Unreadable, verb, n)
	if rep.Unreadable > 0 {
		_, _ = fmt.Fprintf(stdout, "hay %d teléfonos que no se pueden descifrar con las llaves configuradas; no se tocaron\n", rep.Unreadable)
		return encryptPIIPartial
	}
	return encryptPIIOK
}
