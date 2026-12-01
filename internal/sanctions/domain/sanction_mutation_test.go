package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
)

// Pruebas que fijan los límites y las ramas que las pruebas de mutación
// (gremlins) encontraron sin cubrir (spec 020, T021).

// Límites exactos del motivo (RF-09): 5 y 500 caracteres son válidos; 4 y 501
// no. Se cuentan runas, no bytes.
func TestNewReasonBoundaries(t *testing.T) {
	tests := []struct {
		name   string
		reason string
		ok     bool
	}{
		{"4 caracteres", "abcd", false},
		{"5 caracteres", "abcde", true},
		{"500 caracteres", strings.Repeat("x", 500), true},
		{"501 caracteres", strings.Repeat("x", 501), false},
		{"500 runas multibyte", strings.Repeat("ñ", 500), true},
		{"501 runas multibyte", strings.Repeat("ñ", 501), false},
		{"5 runas multibyte", "ñññññ", true},
		{"los espacios laterales no cuentan", "  abcd  ", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New("s1", "u", TypeWarning, tt.reason, nil, nil, "a", now)
			if (err == nil) != tt.ok {
				t.Errorf("err = %v, want ok = %v", err, tt.ok)
			}
		})
	}
}

// Los extremos de cada rango de caracteres hexadecimales son válidos y los
// vecinos inmediatos fuera del rango no.
func TestIsObjectIDCharBoundaries(t *testing.T) {
	const pad = "00000000000000000000000" // 23 caracteres
	for c, want := range map[string]bool{
		"0": true, "9": true, "a": true, "f": true,
		"/": false, ":": false, "`": false, "g": false, "@": false, "A": false, "F": false,
	} {
		if got := IsObjectID(pad + c); got != want {
			t.Errorf("IsObjectID(...%q) = %v, want %v", c, got, want)
		}
		if got := IsObjectID(c + pad); got != want {
			t.Errorf("IsObjectID(%q...) = %v, want %v", c, got, want)
		}
	}
	if IsObjectID(pad+"00") || IsObjectID(pad[:22]+"0") {
		t.Error("la longitud distinta de 24 debe rechazarse")
	}
}

// Cada rama de la validación de fechas produce exactamente su mensaje.
func TestNewEndsAtIssues(t *testing.T) {
	future := now.Add(time.Nanosecond)
	issue := func(err error) string {
		var de *shared.Error
		if !errors.As(err, &de) || len(de.Details) != 1 {
			t.Fatalf("se esperaba un único detalle: %v", err)
		}
		return de.Details[0].Field + ": " + de.Details[0].Issue
	}
	_, err := New("s", "u", TypeSuspension, "Motivo suficiente.", nil, nil, "a", now)
	if got := issue(err); got != "endsAt: es obligatorio en una suspensión" {
		t.Errorf("got %q", got)
	}
	_, err = New("s", "u", TypeSuspension, "Motivo suficiente.", ptr(now), nil, "a", now)
	if got := issue(err); got != "endsAt: debe ser una fecha futura" {
		t.Errorf("got %q", got)
	}
	_, err = New("s", "u", TypeWarning, "Motivo suficiente.", &future, nil, "a", now)
	if got := issue(err); got != "endsAt: una advertencia no lleva fecha fin" {
		t.Errorf("got %q", got)
	}
	// Un instante apenas posterior a now ya es válido en una suspensión.
	if _, err = New("s", "u", TypeSuspension, "Motivo suficiente.", &future, nil, "a", now); err != nil {
		t.Errorf("err = %v", err)
	}
	// Tipo inválido con fecha: no dispara ninguna regla de fecha.
	if _, err = New("s", "u", Type("ban"), "Motivo suficiente.", &future, nil, "a", now); len(fields(err)) != 1 {
		t.Errorf("campos = %v", fields(err))
	}
}

// Las fechas se normalizan a UTC y el valor de entrada no se comparte.
func TestNewNormalizesUTC(t *testing.T) {
	loc := time.FixedZone("CST", -6*3600)
	local := now.In(loc)
	ends := now.Add(48 * time.Hour).In(loc)
	incident := "6731c0000000000000000001"
	s, err := New("s", "u", TypeSuspension, "Motivo suficiente.", &ends, &incident, "a", local)
	if err != nil {
		t.Fatal(err)
	}
	if s.CreatedAt.Location() != time.UTC || s.EndsAt.Location() != time.UTC {
		t.Errorf("fechas no están en UTC: %v %v", s.CreatedAt.Location(), s.EndsAt.Location())
	}
	if !s.EndsAt.Equal(ends) || s.EndsAt == &ends {
		t.Errorf("EndsAt = %v", s.EndsAt)
	}
	if s.IncidentID == nil || *s.IncidentID != incident || s.Type != TypeSuspension {
		t.Errorf("sanción mal armada: %+v", s)
	}
}

func TestTypeValid(t *testing.T) {
	for typ, want := range map[Type]bool{TypeWarning: true, TypeSuspension: true, "": false, "ban": false} {
		if typ.Valid() != want {
			t.Errorf("Type(%q).Valid() = %v", typ, !want)
		}
	}
}
