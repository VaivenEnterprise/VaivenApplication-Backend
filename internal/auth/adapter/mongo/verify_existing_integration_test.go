//go:build integration

package mongo

import (
	"context"
	"testing"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// TestIntegrationVerifyExistingBefore cubre spec 026, RF-10 y CA-10.
func TestIntegrationVerifyExistingBefore(t *testing.T) {
	ctx := context.Background()
	db := newSchemaDB(t)
	repo := NewUserRepo(db)
	cutoff := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	create := func(email string, created time.Time) domain.User {
		t.Helper()
		u := newUser(email)
		u.CreatedAt, u.UpdatedAt = created, created
		got, err := repo.Create(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	old := create("vieja@example.com", cutoff.Add(-48*time.Hour))
	nueva := create("nueva@example.com", cutoff.Add(time.Hour))
	yaVerificada := create("ya@example.com", cutoff.Add(-time.Hour))
	before := cutoff.Add(-24 * time.Hour)
	if ok, err := repo.VerifyEmail(ctx, yaVerificada.ID, yaVerificada.Email, before); err != nil || !ok {
		t.Fatal(ok, err)
	}
	baja := create("baja@example.com", cutoff.Add(-time.Hour))
	if err := repo.Deactivate(ctx, baja.ID, domain.AnonymizedEmail(baja.ID), cutoff); err != nil {
		t.Fatal(err)
	}

	now := cutoff.Add(2 * time.Hour)
	n, err := repo.VerifyExistingBefore(ctx, cutoff, now)
	if err != nil || n != 1 {
		t.Fatalf("modificadas = %d, %v; want 1", n, err)
	}
	check := func(id string, want *time.Time) {
		t.Helper()
		u, err := repo.ByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case want == nil && u.EmailVerifiedAt != nil:
			t.Errorf("%s no debía verificarse", id)
		case want != nil && (u.EmailVerifiedAt == nil || !u.EmailVerifiedAt.Equal(*want)):
			t.Errorf("%s emailVerifiedAt = %v, want %v", id, u.EmailVerifiedAt, want)
		}
	}
	check(old.ID, &now)
	check(nueva.ID, nil)
	check(yaVerificada.ID, &before) // no se pisa la fecha original
	check(baja.ID, nil)

	// Idempotente: un segundo arranque no cambia nada.
	if n, err := repo.VerifyExistingBefore(ctx, cutoff, now.Add(time.Hour)); err != nil || n != 0 {
		t.Fatalf("segunda pasada = %d, %v", n, err)
	}
}
