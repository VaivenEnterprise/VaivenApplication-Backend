package http

import (
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/domain"
)

// Regresion SPEC-20 T054: el listado de reservas conserva rol y estado como
// cadenas; el caso de uso los valida contra la enumeracion (Status.Valid y
// Role), asi que un operador de MongoDB nunca llega al repositorio.
func TestParseListQueryKeepsOperatorsAsInertStrings(t *testing.T) {
	for _, v := range []string{`{"$ne":""}`, `$ne`, `{"$regex":".*"}`} {
		r := httptest.NewRequest("GET", "/bookings?role="+url.QueryEscape(v)+"&status="+url.QueryEscape(v), nil)
		lq, err := parseListQuery(r)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if lq.Status == nil || string(*lq.Status) != v || string(lq.Role) != v {
			t.Fatalf("debe conservarse como cadena literal: %+v", lq)
		}
		if lq.Status.Valid() || lq.Role == domain.RoleOwner || lq.Role == domain.RoleRequester {
			t.Errorf("%q no debe ser un valor valido de rol/estado", v)
		}
	}
	r := httptest.NewRequest("GET", "/bookings?role[$ne]=owner&status[$ne]=pending", nil)
	lq, err := parseListQuery(r)
	if err != nil || lq.Status != nil || lq.Role != "" {
		t.Errorf("la sintaxis de corchetes no debe aplicarse: %+v %v", lq, err)
	}
}
