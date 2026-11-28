package http

import (
	"net/http"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/reco/domain"
)

// SPEC-20 T018: GET /recommendations y DELETE /recommendations/history comparten un
// límite de lecturas por persona (la petición 61 en un minuto recibe 429 con Retry-After).
func TestReadRateLimit(t *testing.T) {
	h, _ := newRouter(t, &fakeSvc{enabled: true})
	for i := range domain.EventsPerMinute {
		if rec := do(h, http.MethodGet, "/api/v1/recommendations", "", "u1"); rec.Code != http.StatusOK {
			t.Fatalf("petición %d: %d", i+1, rec.Code)
		}
	}
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/recommendations"},
		{http.MethodDelete, "/api/v1/recommendations/history"},
	} {
		rec := do(h, c.method, c.path, "", "u1")
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || decodeError(t, rec).Error.Code != "rate_limited" {
			t.Errorf("%s %s tras agotar el límite: %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
	// El límite es por persona y no afecta al de eventos.
	if rec := do(h, http.MethodGet, "/api/v1/recommendations", "", "otra"); rec.Code != http.StatusOK {
		t.Errorf("el límite es por persona: %d", rec.Code)
	}
	body := `{"itemId":"` + itemID + `","type":"view"}`
	if rec := do(h, http.MethodPost, "/api/v1/recommendations/events", body, "u1"); rec.Code != http.StatusNoContent {
		t.Errorf("los eventos tienen su propio límite: %d", rec.Code)
	}
	// Sin sesión no se consume el límite de nadie.
	if rec := do(h, http.MethodGet, "/api/v1/recommendations", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("sin sesión: %d", rec.Code)
	}
}
