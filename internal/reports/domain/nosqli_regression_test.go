package domain

import "testing"

// Regresion SPEC-20 T054: GET /admin/reports?status= solo admite la enumeracion.
func TestParseStatusRejectsOperators(t *testing.T) {
	for _, v := range []string{`{"$ne":""}`, `$ne`, `{"$regex":".*"}`, "open' || '1'=='1"} {
		if _, err := ParseStatus(v); err == nil {
			t.Errorf("status=%q debe rechazarse", v)
		}
	}
}
