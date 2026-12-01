package http

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
)

// Regresion SPEC-20 T054 (mass assignment): PATCH /me solo transporta
// displayName y phone; los campos de rol, estado, correo o sanciones del cuerpo
// se ignoran y nunca llegan al caso de uso.
func TestPatchMeIgnoresRoleAndStateFields(t *testing.T) {
	hs := newHarness(t, 100)
	authz := hs.bearer(t, ana.ID, "user")
	body := `{"displayName":"Ana L","role":"admin","status":"suspended","email":"otra@example.com",` +
		`"suspendedUntil":"2099-01-01T00:00:00Z","ratingCount":999,"ratingSum":999,"id":"6730f1c2a9b3e4d5f6a7b8ff","passwordHash":"x"}`
	rec := hs.do(http.MethodPatch, "/api/v1/me", body, authz)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /me = %d %s", rec.Code, rec.Body)
	}
	got := hs.svc.gotChanges
	if got.DisplayName == nil || *got.DisplayName != "Ana L" || got.Phone != nil || got.ClearPhone {
		t.Errorf("solo displayName debe pasar: %+v", got)
	}
	if hs.svc.gotUserID != ana.ID {
		t.Errorf("la cuenta editada es la de la sesion, no la del cuerpo: %q", hs.svc.gotUserID)
	}
	// Los tipos de entrada no tienen campos de rol/estado a los que asignar.
	for _, typ := range []reflect.Type{reflect.TypeOf(usecase.ProfileChanges{}), reflect.TypeOf(usecase.RegisterInput{})} {
		for i := 0; i < typ.NumField(); i++ {
			switch n := strings.ToLower(typ.Field(i).Name); n {
			case "role", "status", "suspendeduntil", "ratingcount", "ratingsum", "id", "passwordhash":
				t.Errorf("%s no debe exponer el campo %s", typ.Name(), n)
			}
		}
	}
}

// El registro no permite elegir rol: un cuerpo con role=admin crea una cuenta
// sin ese dato en la entrada del caso de uso (que fija el rol user).
func TestRegisterIgnoresRoleField(t *testing.T) {
	hs := newHarness(t, 100)
	body := strings.Replace(validRegisterBody, `{`, `{"role":"admin","status":"active","emailVerifiedAt":"2026-01-01T00:00:00Z",`, 1)
	rec := hs.do(http.MethodPost, "/api/v1/auth/register", body, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("register = %d %s", rec.Code, rec.Body)
	}
	if hs.svc.gotReg.Email == "" {
		t.Errorf("la entrada debe llevar los datos validos: %+v", hs.svc.gotReg)
	}
}

// Regresion SPEC-20 T054 (enumeracion): un id inexistente y uno mal formado
// responden igual (404 not_found, mismo mensaje); y una cuenta dada de baja se
// muestra solo con id, nombre generico y fecha: sin promedio, ni calificaciones.
func TestUserLookupDoesNotLeakBeyondContract(t *testing.T) {
	hs := newHarness(t, 100)
	authz := hs.bearer(t, ana.ID, "user")
	hs.svc.err = domain.ErrUserNotFound
	var first string
	for _, id := range []string{"6730f1c2a9b3e4d5f6a7b8c0", "nadie", "ZZZZZZZZZZZZZZZZZZZZZZZZ", "0"} {
		rec := hs.do(http.MethodGet, "/api/v1/users/"+id, "", authz)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET /users/%s = %d", id, rec.Code)
		}
		code, _ := errOf(t, rec)
		msg := rec.Body.String()
		if i := strings.Index(msg, `"requestId"`); i > 0 {
			msg = msg[:i]
		}
		if code != "not_found" {
			t.Errorf("code = %q", code)
		}
		if first == "" {
			first = msg
		} else if msg != first {
			t.Errorf("la respuesta de %q difiere: %s vs %s", id, msg, first)
		}
	}
}

func TestDeletedAccountPublicProfileHidesDetails(t *testing.T) {
	avg := domain.User{ID: ana.ID, DisplayName: "Ana", Status: domain.StatusDeactivated, RatingCount: 5, RatingSum: 25,
		Email: "ana@example.com", Phone: &phone, CreatedAt: created}
	p := avg.Public()
	if p.DisplayName != domain.DeletedDisplayName || p.RatingAverage != nil || p.RatingCount != 0 || !p.MemberSince.Equal(created) {
		t.Errorf("perfil de cuenta eliminada = %+v", p)
	}
}
