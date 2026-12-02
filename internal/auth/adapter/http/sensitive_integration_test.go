//go:build integration

package http

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/adapter/contentsafety"
)

// Spec 025, fase 2 (T014): imágenes sensibles y lenguaje ofensivo de punta a
// punta, con Azure AI Content Safety simulado.

// fakeSafety simula la entrega de Cloudinary (GET de la copia reducida) y
// Content Safety: una imagen cuyo publicId contiene «sensible» sale con
// gravedad 6 en Sexual.
type fakeSafety struct {
	mu      sync.Mutex
	down    bool
	calls   int
	gotURLs []string
}

func (f *fakeSafety) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.gotURLs = append(f.gotURLs, r.URL.Path)
		f.mu.Unlock()
		_, _ = w.Write([]byte("jpeg:" + r.URL.Path)) // los bytes llevan la ruta
	})
	mux.HandleFunc("POST /contentsafety/image:analyze", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls++
		down := f.down
		f.mu.Unlock()
		if down || r.Header.Get("Ocp-Apim-Subscription-Key") != "llave-falsa" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		var req struct {
			Image struct {
				Content string `json:"content"`
			} `json:"image"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		raw, _ := base64.StdEncoding.DecodeString(req.Image.Content)
		sev := 0
		if strings.Contains(string(raw), "sensible") {
			sev = 6
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"categoriesAnalysis": []map[string]any{
			{"category": "Hate", "severity": 0}, {"category": "Sexual", "severity": sev},
		}})
	})
	return mux
}

// rewriteTransport manda toda petición al servidor de prueba (la copia
// reducida apunta a res.cloudinary.com).
type rewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (t rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = t.target.Scheme, t.target.Host
	return t.base.RoundTrip(r)
}

func newSensitiveIT(t *testing.T) (*profileIT, *fakeSafety) {
	t.Helper()
	fs := &fakeSafety{}
	srv := httptest.NewTLSServer(fs.handler())
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	client := &http.Client{Transport: rewriteTransport{target: target, base: srv.Client().Transport}}
	e := newProfileIT(t, func(c *images.Config) {
		c.ContentSafety = &images.ContentSafetyConfig{
			Endpoint: "https://vaiven-cs.cognitiveservices.azure.com", Key: "llave-falsa", MinSeverity: 4,
			Options: []contentsafety.Option{contentsafety.WithHTTPClient(client)},
		}
	})
	return e, fs
}

func TestIntegrationSensitiveAvatarIsRejected(t *testing.T) { // CA-20, CA-21
	e, fs := newSensitiveIT(t)
	ana := e.register("ana@example.com")

	bad := e.avatar(ana.id, "sensible")
	st, code, _ := e.patch(ana, `{"avatar":{"publicId":"`+bad+`"},"bio":"no se guarda"}`)
	if st != http.StatusBadRequest || code != "validation_failed" {
		t.Fatalf("foto sensible = %d %s", st, code)
	}
	if raw := e.rawUser(ana.id); raw["avatar"] != nil || raw["bio"] != nil {
		t.Errorf("nada debe guardarse: %v", raw)
	}
	e.cloud.mu.Lock()
	deleted := append([]string(nil), e.cloud.deleted...)
	e.cloud.mu.Unlock()
	if len(deleted) != 1 || deleted[0] != "upload:"+bad {
		t.Errorf("la foto sensible debe borrarse de Cloudinary: %v", deleted)
	}
	if len(fs.gotURLs) != 1 || !strings.Contains(fs.gotURLs[0], "/"+pfCloud+"/image/upload/c_limit,w_1024,h_1024,f_jpg,q_80/") {
		t.Errorf("debe revisarse la copia reducida: %v", fs.gotURLs)
	}

	good := e.avatar(ana.id, "normal")
	if st, _, me := e.patch(ana, `{"avatar":{"publicId":"`+good+`"}}`); st != http.StatusOK || me.Avatar == nil {
		t.Errorf("foto normal = %d %+v", st, me)
	}

	// Content Safety caído o sin cuota: 503 y no cambia nada (falla cerrada).
	fs.mu.Lock()
	fs.down = true
	fs.mu.Unlock()
	other := e.avatar(ana.id, "otra")
	if st, code, _ := e.patch(ana, `{"avatar":{"publicId":"`+other+`"}}`); st != http.StatusServiceUnavailable || code != "service_unavailable" {
		t.Errorf("Content Safety caído = %d %s", st, code)
	}
	var me meBody
	e.api.call(http.MethodGet, "/api/v1/me", "", ana.access, &me)
	if me.Avatar == nil || me.Avatar.PublicID != good {
		t.Errorf("la foto vigente no cambia: %+v", me.Avatar)
	}
}

func TestIntegrationOffensiveProfileText(t *testing.T) { // CA-24 (con el filtro real)
	e := newProfileIT(t)
	ana := e.register("ana@example.com")
	for _, body := range []string{`{"bio":"eres un pendejo"}`, `{"bio":"p3nd3j0"}`, `{"displayName":"El Culero"}`, `{"bio":"maricón"}`} {
		if st, code, _ := e.patch(ana, body); st != http.StatusBadRequest || code != "validation_failed" {
			t.Errorf("%s = %d %s", body, st, code)
		}
	}
	if st, _, _ := e.patch(ana, `{"bio":"Busco pinche de cocina y presto mi batidora"}`); st != http.StatusOK {
		t.Errorf("texto legítimo = %d", st)
	}
	var reg authBody
	if st, _ := e.api.call(http.MethodPost, "/api/v1/auth/register",
		`{"email":"x@example.com","password":"`+delPass+`","displayName":"Pinche Naco","acceptTerms":true,"isAdult":true}`, "", &reg); st != http.StatusBadRequest {
		t.Errorf("registro con nombre ofensivo = %d", st)
	}
}
