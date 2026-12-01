package usecase

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
)

// Spec 020, Fase 2: auditoría de la baja, del inicio de sesión de
// administradores y de la reutilización de un refresh token.

type auditStub struct {
	entries []audit.Entry
	err     error
}

func (a *auditStub) Record(_ context.Context, e audit.Entry) error {
	if a.err != nil {
		return fmt.Errorf("%w: %w", audit.ErrWrite, a.err)
	}
	a.entries = append(a.entries, e)
	return nil
}

func guard(a *auditStub, failures *[]audit.Action) func(*Deps) {
	return func(d *Deps) {
		d.Audit = audit.Guard{Rec: a, OnFailure: func(_ context.Context, act audit.Action) { *failures = append(*failures, act) }}
	}
}

func isUnavailable(err error) bool {
	var de *shared.Error
	return errors.As(err, &de) && de.Code == shared.CodeUnavailable
}

func TestAdminLoginIsAudited(t *testing.T) {
	ctx := context.Background()
	rec, failures := &auditStub{}, []audit.Action{}
	e := newEnv(t, guard(rec, &failures))
	reg := e.mustRegister(t)
	// Una persona usuaria no genera registro.
	if _, err := e.svc.Login(ctx, LoginInput{Email: "ana@example.com", Password: "una-contrasena-larga"}); err != nil {
		t.Fatal(err)
	}
	if len(rec.entries) != 0 {
		t.Fatalf("un usuario común no se audita: %+v", rec.entries)
	}
	u := e.users.byID[reg.User.ID]
	u.Role = domain.RoleAdmin
	e.users.byID[u.ID] = u
	if _, err := e.svc.Login(ctx, LoginInput{Email: "ana@example.com", Password: "una-contrasena-larga"}); err != nil {
		t.Fatal(err)
	}
	if len(rec.entries) != 1 || rec.entries[0].Action != audit.AdminLogin || rec.entries[0].Actor != u.ID ||
		rec.entries[0].Target != u.ID || rec.entries[0].Outcome != audit.Success {
		t.Fatalf("registro = %+v", rec.entries)
	}
	// Fallo cerrado: sin registro no hay sesión.
	rec.err = errors.New("mongo caído")
	before := len(e.refresh.byHash)
	_, err := e.svc.Login(ctx, LoginInput{Email: "ana@example.com", Password: "una-contrasena-larga"})
	if !isUnavailable(err) || len(e.refresh.byHash) != before || len(failures) != 1 {
		t.Fatalf("err=%v sesiones=%d→%d fallas=%v", err, before, len(e.refresh.byHash), failures)
	}
}

func TestRefreshReuseIsAuditedBestEffort(t *testing.T) {
	ctx := context.Background()
	rec, failures := &auditStub{}, []audit.Action{}
	e := newEnv(t, guard(rec, &failures))
	reg := e.mustRegister(t)
	if _, err := e.svc.Refresh(ctx, reg.Tokens.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if len(rec.entries) != 0 {
		t.Fatal("una rotación normal no se audita")
	}
	if _, err := e.svc.Refresh(ctx, reg.Tokens.RefreshToken); !domain.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("reutilizar = %v", err)
	}
	if len(rec.entries) != 1 || rec.entries[0].Action != audit.RefreshReuse || rec.entries[0].Outcome != audit.Denied ||
		rec.entries[0].Actor != reg.User.ID {
		t.Fatalf("registro = %+v", rec.entries)
	}
	// Mejor esfuerzo: si la bitácora falla, la respuesta sigue siendo 401 y se avisa.
	login, err := e.svc.Login(ctx, LoginInput{Email: "ana@example.com", Password: "una-contrasena-larga"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Refresh(ctx, login.Tokens.RefreshToken); err != nil {
		t.Fatal(err)
	}
	rec.err = errors.New("mongo caído")
	if _, err := e.svc.Refresh(ctx, login.Tokens.RefreshToken); !domain.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("con la bitácora caída debe seguir siendo 401: %v", err)
	}
	if len(failures) != 1 || failures[0] != audit.RefreshReuse {
		t.Errorf("fallas = %v", failures)
	}
}

func TestDeleteAccountIsAuditedInTransaction(t *testing.T) {
	ctx := context.Background()
	rec, failures := &auditStub{}, []audit.Action{}
	de := newDeleteEnv(t, guard(rec, &failures))
	id := de.mustRegister(t).User.ID
	if err := de.svc.DeleteAccount(ctx, id, "una-contrasena-larga"); err != nil {
		t.Fatal(err)
	}
	if len(rec.entries) != 1 || rec.entries[0].Action != audit.AccountDelete || rec.entries[0].Actor != id ||
		rec.entries[0].Target != id {
		t.Fatalf("registro = %+v", rec.entries)
	}
	if rec.entries[0].RequestID != audit.NoRequestID || rec.entries[0].At.IsZero() {
		t.Errorf("la entrada debe llevar hora y requestId: %+v", rec.entries[0])
	}
}

func TestDeleteAccountFailsClosedWhenAuditFails(t *testing.T) {
	ctx := context.Background()
	rec, failures := &auditStub{err: errors.New("mongo caído")}, []audit.Action{}
	de := newDeleteEnv(t, guard(rec, &failures))
	id := de.mustRegister(t).User.ID
	err := de.svc.DeleteAccount(ctx, id, "una-contrasena-larga")
	if !isUnavailable(err) {
		t.Fatalf("debe ser 503: %v", err)
	}
	if len(failures) != 1 || failures[0] != audit.AccountDelete {
		t.Errorf("fallas = %v", failures)
	}
}
