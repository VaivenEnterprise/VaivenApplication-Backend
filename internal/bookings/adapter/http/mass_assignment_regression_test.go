package http

import "testing"

// Regresion SPEC-20 T054 (logica de negocio): POST /bookings solo transporta
// los 5 campos del contrato. Precio, total, estado, dueño o pagos del cuerpo no
// llegan al caso de uso; el cliente solo CONFIRMA acceptedTotalCents.
func TestCreateIgnoresPriceAndStateFields(t *testing.T) {
	e := newTenv(t)
	body := `{"itemId":"item1","startDate":"2026-11-10","endDate":"2026-11-12","paymentMode":"split_50_50","acceptedTotalCents":9000,` +
		`"status":"accepted","ownerId":"yo","requesterId":"otro","pricePerDayCents":1,"totalCents":1,` +
		`"payments":[{"amountCents":1,"status":"confirmed"}],"id":"6731a0000000000000000099"}`
	code, out := e.do(t, "POST", "/bookings", body)
	if code != 201 {
		t.Fatalf("create = %d %v", code, out)
	}
	in := e.svc.createIn
	if in.ItemID != "item1" || in.Start != "2026-11-10" || in.End != "2026-11-12" || in.AcceptedTotalCents != 9000 {
		t.Errorf("entrada = %+v", in)
	}
	if out["status"] != "pending" {
		t.Errorf("el estado inicial es pending, no el del cuerpo: %v", out["status"])
	}
}
