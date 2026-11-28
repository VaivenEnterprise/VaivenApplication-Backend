package http

import (
	"net/http"
	"strings"
	"testing"
	"time"

	bookings "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/handover/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/handover/usecase"
)

// SPEC-20 T016: POST /bookings/{id}/return/qr con prueba propia (antes solo tenía el 401).
func TestIssueQRReturn(t *testing.T) {
	e := newEnv(t)
	e.svc.qr = usecase.QRIssued{Token: "tok-devolucion", Payload: "vaiven://qr?b=" + bid + "&s=return&t=tok-devolucion", ExpiresAt: t0.Add(15 * time.Minute)}
	rec := e.do("POST", "/bookings/"+bid+"/return/qr", "req", "")
	if rec.Code != http.StatusCreated || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("estado %d, cache-control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if e.svc.op != "qr" || e.svc.kind != domain.KindReturn || e.svc.user != "req" || e.svc.id != bid {
		t.Errorf("el caso de uso recibió %+v", e.svc)
	}
	body := decodeBody(t, rec)
	if body["token"] != "tok-devolucion" || body["qrPayload"] != e.svc.qr.Payload {
		t.Errorf("respuesta = %s", rec.Body)
	}
	if strings.Contains(e.logs.String(), "tok-devolucion") {
		t.Error("RNF-01: el token no puede aparecer en los logs")
	}

	// Una persona ajena (el caso de uso responde no encontrada) recibe 404 sin token.
	e = newEnv(t)
	e.svc.err = bookings.ErrNotFound
	rec = e.do("POST", "/bookings/"+bid+"/return/qr", "otra", "")
	if rec.Code != http.StatusNotFound || errCode(t, rec) != "not_found" || strings.Contains(rec.Body.String(), "token") {
		t.Errorf("ajena: estado %d (%s)", rec.Code, rec.Body)
	}
	// Un rol equivocado recibe 403.
	e = newEnv(t)
	e.svc.err = domain.ErrForbidden
	if rec := e.do("POST", "/bookings/"+bid+"/return/qr", "own", ""); rec.Code != http.StatusForbidden || errCode(t, rec) != "forbidden" {
		t.Errorf("rol equivocado: estado %d (%s)", rec.Code, rec.Body)
	}
}
