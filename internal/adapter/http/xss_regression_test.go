package http

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/handler"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/respond"
	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
)

var xssPayloads = []string{
	`<script>alert(1)</script>`,
	`"><img src=x onerror=alert(1)>`,
	`<svg/onload=alert(1)>`,
	`javascript:alert(1)`,
	`</script><script>alert(document.cookie)</script>`,
}

// xssModule responde como lo haria un modulo que devuelve texto guardado por
// una persona (titulo de objeto, mensaje de chat, descripcion de reporte) y
// un error de validacion que repite el texto del cliente.
type xssModule struct{}

func (xssModule) Name() string { return "xss" }

func (xssModule) Register(r chi.Router) {
	r.Get("/stored", func(w http.ResponseWriter, r *http.Request) {
		payload := r.URL.Query().Get("p")
		respond.JSON(w, http.StatusOK, map[string]any{
			"title":   payload,
			"message": map[string]string{"body": payload},
			"report":  []string{payload},
		})
	})
	r.Get("/echo-error", func(w http.ResponseWriter, r *http.Request) {
		respond.Error(w, r, shared.NewValidation("dato invalido: "+r.URL.Query().Get("p"),
			shared.Detail{Field: "title", Issue: r.URL.Query().Get("p")}))
	})
}

// Regresion SPEC-20 T054 (pentest interno 6, XSS almacenado): el texto con HTML
// o scripts se devuelve como dato inerte: JSON, sin sniffing, con CSP que no
// permite cargar nada y con los signos < > & escapados dentro del JSON.
func TestStoredTextIsReturnedInertAsJSON(t *testing.T) {
	h := NewRouter(Deps{
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Pinger:  fakePinger{},
		Meta:    handler.MetaInfo{Name: "vaiven-backend"},
		Modules: []Module{xssModule{}},
	})
	for _, p := range xssPayloads {
		for _, path := range []string{"/api/v1/stored", "/api/v1/echo-error"} {
			t.Run(path+"/"+p, func(t *testing.T) {
				rec := do(h, http.MethodGet, path+"?p="+urlEscape(p), nil)
				if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
					t.Errorf("Content-Type = %q, quiero application/json", ct)
				}
				if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
					t.Errorf("X-Content-Type-Options = %q", got)
				}
				csp := rec.Header().Get("Content-Security-Policy")
				if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
					t.Errorf("CSP = %q", csp)
				}
				raw := rec.Body.String()
				for _, bad := range []string{"<script", "<img", "<svg", "</script"} {
					if strings.Contains(strings.ToLower(raw), bad) {
						t.Errorf("el cuerpo contiene %q sin escapar: %s", bad, raw)
					}
				}
				// El dato conserva el texto exacto al decodificar (no se pierde ni se altera).
				var v map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
					t.Fatalf("JSON invalido: %v", err)
				}
				if path == "/api/v1/stored" && v["title"] != p {
					t.Errorf("title = %v, quiero el literal %q", v["title"], p)
				}
			})
		}
	}
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
			continue
		}
		b.WriteString("%" + strings.ToUpper(string("0123456789abcdef"[c>>4])+string("0123456789abcdef"[c&15])))
	}
	return b.String()
}
