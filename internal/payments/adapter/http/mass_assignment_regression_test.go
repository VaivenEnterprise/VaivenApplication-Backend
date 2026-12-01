package http

import (
	"net/http"
	"testing"

	bookings "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/domain"
)

// Regresion SPEC-20 T054 (logica de negocio): al reportar o confirmar un pago
// el cuerpo solo puede llevar una nota. Montos, estado, etapa o persona del
// cuerpo se ignoran: la etapa sale de la ruta y la persona de la sesion.
func TestReportPaymentIgnoresAmountsAndStateFromBody(t *testing.T) {
	e := newEnv(t)
	body := `{"note":"transferencia hecha","amountCents":1,"status":"confirmed","stage":"return",` +
		`"confirmedBy":"otro","reporterId":"otro","totalCents":1,"paidAt":"2020-01-01T00:00:00Z"}`
	rec := e.do("/bookings/"+bid+"/payments/delivery/report", "ana", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("report = %d %s", rec.Code, rec.Body)
	}
	if e.svc.stage != bookings.Stage("delivery") {
		t.Errorf("la etapa sale de la ruta, no del cuerpo: %q", e.svc.stage)
	}
	if e.svc.user != "ana" || e.svc.id != bid {
		t.Errorf("persona y reserva salen de sesion y ruta: %q %q", e.svc.user, e.svc.id)
	}
	if e.svc.note == nil || *e.svc.note != "transferencia hecha" {
		t.Errorf("nota = %v", e.svc.note)
	}
}

func TestConfirmPaymentIgnoresBody(t *testing.T) {
	e := newEnv(t)
	rec := e.do("/bookings/"+bid+"/payments/delivery/confirm", "ana", `{"amountCents":1,"status":"confirmed","stage":"return","confirmedBy":"otro"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm = %d %s", rec.Code, rec.Body)
	}
	if e.svc.stage != bookings.Stage("delivery") || e.svc.user != "ana" || e.svc.op != "confirm" {
		t.Errorf("etapa/persona/op = %q %q %q", e.svc.stage, e.svc.user, e.svc.op)
	}
}
