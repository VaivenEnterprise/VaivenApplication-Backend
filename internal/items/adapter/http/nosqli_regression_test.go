package http

import (
	"net/http/httptest"
	"net/url"
	"testing"
)

// Regresion SPEC-20 T054: filtros de listado con operadores de MongoDB.
func TestParseListQueryRejectsOperatorStatus(t *testing.T) {
	for _, v := range []string{`{"$ne":""}`, `$ne`, `{"$regex":".*"}`, `active'||'1'=='1`} {
		r := httptest.NewRequest("GET", "/me/items?status="+url.QueryEscape(v), nil)
		if _, err := parseListQuery(r); err == nil {
			t.Errorf("status=%q debe ser 400", v)
		}
	}
	// Sintaxis de corchetes: no se interpreta, el filtro no se aplica.
	r := httptest.NewRequest("GET", "/me/items?status[$ne]=active&limit[$gt]=0", nil)
	lq, err := parseListQuery(r)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if lq.Status != nil || lq.Limit != 0 || lq.After != nil {
		t.Errorf("no debe aplicarse ningun filtro: %+v", lq)
	}
}
