// Package audit define los datos y el puerto de escritura de la bitácora.
package audit

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// Action identifica una acción incluida en el catálogo de auditoría.
type Action string

// Acciones previstas en el catálogo de auditoría.
const (
	AdminAddIncidentNote  Action = "admin.incident.note.add"
	AdminResolveReport    Action = "admin.report.resolve"
	AdminAccessData       Action = "admin.personal_data.read"
	SanctionApply         Action = "sanction.apply"
	SanctionLift          Action = "sanction.lift"
	IncidentClose         Action = "incident.close"
	PaymentReport         Action = "payment.report"
	PaymentConfirm        Action = "payment.confirm"
	AccountChangeEmail    Action = "account.email.change"
	AccountChangePassword Action = "account.password.change"
	AccountChangeMFA      Action = "account.mfa.change"
	AccountDelete         Action = "account.delete"
	// Eventos de seguridad críticos (spec 020, Fase 2).
	AdminLogin   Action = "auth.admin_login"   // inicio de sesión de un administrador
	RefreshReuse Action = "auth.refresh_reuse" // reutilización de un refresh token
)

// Outcome es el resultado de la acción auditada.
type Outcome string

// Resultados que puede registrar la bitácora.
const (
	Success Outcome = "success"
	Denied  Outcome = "denied"
	Failure Outcome = "error"
)

// Recorder agrega una entrada sin exponer operaciones de modificación o borrado.
type Recorder interface {
	Record(ctx context.Context, entry Entry) error
}

// Entry guarda referencias internas y campos de auditoría con formato acotado.
type Entry struct {
	Actor     string
	Action    Action
	Target    string
	At        time.Time
	RequestID string
	Outcome   Outcome
}

// NewEntry construye una entrada usando identificadores internos de recursos y de correlación.
func NewEntry(actor string, action Action, target string, at time.Time, requestID string, outcome Outcome) (Entry, error) {
	entry := Entry{
		Actor: actor, Action: action, Target: target,
		At: at.UTC().Truncate(time.Millisecond), RequestID: requestID, Outcome: outcome,
	}
	if err := entry.Validate(); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// Validate comprueba los campos sin incluir sus valores en los errores.
func (e Entry) Validate() error {
	if !resourceID(e.Actor) || !resourceID(e.Target) {
		return errors.New("identificador de recurso de auditoría inválido")
	}
	switch e.Action {
	case AdminAddIncidentNote, AdminResolveReport, AdminAccessData, SanctionApply,
		SanctionLift, IncidentClose, PaymentReport, PaymentConfirm,
		AccountChangeEmail, AccountChangePassword, AccountChangeMFA, AccountDelete,
		AdminLogin, RefreshReuse:
	default:
		return errors.New("acción de auditoría inválida")
	}
	if e.Outcome != Success && e.Outcome != Denied && e.Outcome != Failure {
		return errors.New("resultado de auditoría inválido")
	}
	if e.At.IsZero() {
		return errors.New("fecha de auditoría inválida")
	}
	if !validRequestID(e.RequestID) {
		return errors.New("identificador de petición de auditoría inválido")
	}
	return nil
}

func resourceID(id string) bool {
	if len(id) != 24 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func validRequestID(id string) bool {
	const allowed = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-"
	return len(id) > 0 && len(id) <= 64 && strings.IndexFunc(id, func(c rune) bool {
		return !strings.ContainsRune(allowed, c)
	}) == -1
}
