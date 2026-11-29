//go:build integration

package http

import (
	"fmt"
	"testing"
)

// SPEC-20 T016: una persona ajena (no participante) no emite QR ni lee la etapa de otra reserva.
func TestIntegrationThirdPartyCannotIssueQRNorReadStage(t *testing.T) {
	f := newFlow(t)
	id := f.accepted()
	base := "/bookings/" + id

	f.expect(200, "own", "PUT", base+"/delivery/evidence", evidenceBody)
	// Un tercero no emite el QR de entrega ni el de devolución, y la respuesta no trae token.
	for _, p := range []string{"/delivery/qr", "/return/qr"} {
		code, out := f.call("otra", "POST", base+p, "")
		if code != 404 {
			t.Fatalf("POST %s como tercero = %d, quiero 404: %v", p, code, out)
		}
		if out["token"] != nil || out["qrPayload"] != nil {
			t.Errorf("POST %s como tercero filtró un QR: %v", p, out)
		}
	}
	f.expect(404, "otra", "GET", base+"/return", "")
	// No quedó ningún QR activo por culpa del tercero.
	if st := f.expect(200, "own", "GET", base+"/delivery", ""); st["qr"].(map[string]any)["state"] != "none" {
		t.Errorf("el tercero no debe dejar un QR emitido: %v", st["qr"])
	}

	// GET /bookings/{id}/return da 200 a las dos partes (etapa vacía y después con evidencia).
	for _, who := range []string{"own", "req"} {
		got := f.expect(200, who, "GET", base+"/return", "")
		if got["evidenceVersion"] != float64(0) || got["qr"].(map[string]any)["state"] != "none" {
			t.Errorf("%s ve la devolución vacía como %v", who, got)
		}
	}
	tok := f.expect(201, "own", "POST", base+"/delivery/qr", "")["token"].(string)
	f.expect(200, "req", "POST", base+"/delivery/confirm", fmt.Sprintf(`{"token":%q}`, tok))
	f.expect(200, "req", "PUT", base+"/return/evidence", `{"conditionNotes":"Devuelto igual","photos":[{"publicId":"ret/1"}]}`)
	for _, who := range []string{"own", "req"} {
		got := f.expect(200, who, "GET", base+"/return", "")
		if got["evidenceVersion"] != float64(1) || len(got["photos"].([]any)) != 1 {
			t.Errorf("%s ve la devolución como %v", who, got)
		}
	}
	f.expect(404, "otra", "GET", base+"/return", "")
}
