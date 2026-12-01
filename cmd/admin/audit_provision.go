package main

import (
	"context"
	"fmt"
	"io"
	"time"

	auditmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/config"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/mongodb"
)

// auditProvisionTimeout es el plazo de `admin audit-provision`.
const auditProvisionTimeout = 2 * time.Minute

// auditProvisioner crea el validador y los índices de audit_log.
type auditProvisioner func(ctx context.Context, cfg config.Config) error

// mongoAuditProvision es el auditProvisioner real: exige un usuario dbAdmin
// (collMod y createIndexes); el usuario de la API no puede hacerlo.
func mongoAuditProvision(ctx context.Context, cfg config.Config) error {
	mc, err := mongodb.Connect(ctx, cfg.MongoURI, cfg.MongoConnectTimeout, mongodb.WithTLSCAFile(cfg.MongoTLSCAFile))
	if err != nil {
		return fmt.Errorf("conectar a MongoDB: %w", err)
	}
	defer func() { _ = mc.Disconnect(context.Background()) }()
	return auditmongo.Provision(ctx, mc.Database(cfg.MongoDB))
}

// runAuditProvision es `admin audit-provision` (spec 020, T009): aplica a
// audit_log el $jsonSchema estricto y los índices únicos de seq y prevHash. Se
// ejecuta UNA vez por entorno, con un usuario dbAdmin, ANTES de desplegar la API
// que audita (docs/servicios.md §11). Es idempotente. Sale con 0 o 2.
func runAuditProvision(stdout, stderr io.Writer, load func() (config.Config, error), provision auditProvisioner) int {
	cfg, err := load()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), auditProvisionTimeout)
	defer cancel()
	if err := provision(ctx, cfg); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %s\n", redact(err.Error(), cfg.MongoURI))
		return 2
	}
	_, _ = fmt.Fprintln(stdout, "audit-provision: audit_log con validador estricto e índices únicos (seq, prevHash)")
	return 0
}
