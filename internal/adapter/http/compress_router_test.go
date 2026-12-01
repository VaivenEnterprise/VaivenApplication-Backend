package http

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
)

type bigListModule struct{}

func (bigListModule) Name() string { return "biglist" }

func (bigListModule) Register(r chi.Router) {
	payload := `{"items":[` + strings.Repeat(`{"id":"aaaaaaaaaaaaaaaaaaaaaaaa","title":"Taladro"},`, 100) + `{}]}`
	write := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, payload)
	}
	r.Get("/items", write)
	r.Post("/auth/login", write)
	r.Post("/auth/refresh", write)
	r.Get("/me/mfa/status", write)
}

// TestCompressionMountedSafely verifica con el router real (spec 018, C-08)
// que las listas salen en gzip y las rutas de autenticación nunca.
func TestCompressionMountedSafely(t *testing.T) {
	cfg := middleware.DefaultCompressConfig()
	h := NewRouter(Deps{
		Log:      slog.New(slog.DiscardHandler),
		Pinger:   fakePinger{},
		Modules:  []Module{bigListModule{}},
		Compress: &cfg,
	})
	cases := []struct {
		method, path string
		gzip         bool
	}{
		{http.MethodGet, "/api/v1/items", true},
		{http.MethodPost, "/api/v1/auth/login", false},
		{http.MethodPost, "/api/v1/auth/refresh", false},
		{http.MethodGet, "/api/v1/me/mfa/status", false},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Content-Encoding") == "gzip"; got != c.gzip {
			t.Errorf("%s %s: gzip=%v, want %v", c.method, c.path, got, c.gzip)
		}
	}
	// Sin Accept-Encoding no se comprime nada.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/items", nil))
	if rec.Header().Get("Content-Encoding") != "" {
		t.Error("sin Accept-Encoding no debe comprimir")
	}
}
