package http

import (
	"net/http"
	"testing"

	bookings "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/payments/domain"
)

// SPEC-20 T016: entrada directa de POST /bookings/{id}/payments/{stage}/confirm.
// El parámetro {stage} llega crudo al caso de uso, que responde 404 si no existe
// esa etapa; el cuerpo se ignora (el contrato no lo define).
func TestConfirmInputValidation(t *testing.T) {
	for _, stage := range []string{"bogus", "DELIVERY", "0", "..", "deliveryreturn"} {
		e := newEnv(t)
		e.svc.err = bookings.ErrNotFound // lo que responde el caso de uso real a una etapa inválida
		rec := e.do("/bookings/"+bid+"/payments/"+stage+"/confirm", "owner", "")
		if rec.Code != http.StatusNotFound || errCode(t, rec) != "not_found" || e.written != "" {
			t.Errorf("etapa %q: estado %d %s (escrita %q)", stage, rec.Code, errCode(t, rec), e.written)
		}
		if e.svc.op != "confirm" || string(e.svc.stage) != stage {
			t.Errorf("etapa %q: el caso de uso recibió %+v", stage, e.svc)
		}
	}

	// Un cuerpo basura no cambia el resultado: confirm no lee el cuerpo.
	for name, body := range map[string]string{"no JSON": `{`, "basura": `\x00\xff`, "objeto con campos": `{"stage":"return","amountCents":1}`} {
		e := newEnv(t)
		rec := e.do("/bookings/"+bid+"/payments/delivery/confirm", "owner", body)
		if rec.Code != http.StatusOK || e.written != bid || e.svc.stage != bookings.StageDelivery {
			t.Errorf("%s: estado %d, escrita %q, etapa %q", name, rec.Code, e.written, e.svc.stage)
		}
	}

	// Los errores de dominio de la confirmación se traducen sin escribir la reserva.
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrNotReported, 409, "conflict"},
		{domain.ErrForbidden, 403, "forbidden"},
		{domain.ErrNoPayment, 404, "not_found"},
	} {
		e := newEnv(t)
		e.svc.err = c.err
		rec := e.do("/bookings/"+bid+"/payments/return/confirm", "owner", "")
		if rec.Code != c.status || errCode(t, rec) != c.code || e.written != "" || e.svc.stage != bookings.StageReturn {
			t.Errorf("%v: estado %d %s (escrita %q)", c.err, rec.Code, errCode(t, rec), e.written)
		}
	}
}
