package usecase

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/sanctions/domain"
)

type recorderStub struct {
	entries []audit.Entry
	err     error
}

func (r *recorderStub) Record(_ context.Context, e audit.Entry) error {
	if r.err != nil {
		return fmt.Errorf("%w: %w", audit.ErrWrite, r.err)
	}
	r.entries = append(r.entries, e)
	return nil
}

// Spec 020, RF-03, RF-04: aplicar una sanción deja su registro (actor, acción,
// objetivo y resultado) sin el motivo.
func TestApplyWritesAuditEntry(t *testing.T) {
	e := newEnv(t)
	rec := &recorderStub{}
	e.d.Audit = audit.Guard{Rec: rec}
	e.rebuild(t)
	if _, err := e.svc.Apply(context.Background(), adminID, userID, Input{Type: domain.TypeWarning, Reason: "Motivo privado."}); err != nil {
		t.Fatal(err)
	}
	if len(rec.entries) != 1 {
		t.Fatalf("registros = %d", len(rec.entries))
	}
	got := rec.entries[0]
	if got.Actor != adminID || got.Action != audit.SanctionApply || got.Target != userID || got.Outcome != audit.Success {
		t.Errorf("registro = %+v", got)
	}
	if err := got.Validate(); err != nil {
		t.Errorf("el registro debe ser válido: %v", err)
	}
}

// RF-05: si la bitácora falla, la operación responde 503 y avisa de la falla.
func TestApplyFailsClosedWhenAuditFails(t *testing.T) {
	e := newEnv(t)
	var failed []audit.Action
	e.d.Audit = audit.Guard{Rec: &recorderStub{err: errors.New("mongo caído")}, OnFailure: func(_ context.Context, a audit.Action) { failed = append(failed, a) }}
	e.rebuild(t)
	_, err := e.svc.Apply(context.Background(), adminID, userID, Input{Type: domain.TypeWarning, Reason: "Motivo privado."})
	var de *shared.Error
	if !errors.As(err, &de) || de.Code != shared.CodeUnavailable {
		t.Fatalf("debe ser 503: %v", err)
	}
	if len(failed) != 1 || failed[0] != audit.SanctionApply {
		t.Errorf("OnFailure = %v", failed)
	}
	if len(e.not.sent) != 0 {
		t.Error("sin registro no hay aviso")
	}
}
