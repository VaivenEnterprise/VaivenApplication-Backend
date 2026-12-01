package main

import (
	"context"
	"log/slog"
	"time"

	drv "go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/respond"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	auditmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit/adapter/mongo"
)

// newAuditGuard arma la bitácora de auditoría inmutable (spec 020, Fase 2): el
// escritor de solo anexar de audit_log y el Guard que usan los casos de uso para
// auditar dentro de la transacción de la acción (fallo cerrado, RF-05).
//
// El usuario de la API tiene en audit_log un rol de solo insert y find
// (docs/servicios.md §11): no crea la colección, el validador ni los índices.
// Eso lo hace una vez un usuario dbAdmin con `admin audit-provision`. Si la
// colección no estuviera aprovisionada, cada acción auditada falla con 503
// (fallo cerrado), nunca sin registro.
func newAuditGuard(db *drv.Database, tx audit.Tx, log *slog.Logger) audit.Guard {
	return audit.Guard{
		Rec:       auditmongo.New(db),
		Tx:        tx,
		Now:       time.Now,
		RequestID: respond.RequestID,
		OnFailure: func(ctx context.Context, a audit.Action) {
			// Evento de seguridad (spec 018, C-02): la bitácora no pudo escribir.
			middleware.LogSecurityEvent(ctx, log, "audit.write_failed", "error", "high", "audit", "action:"+string(a))
		},
	}
}
