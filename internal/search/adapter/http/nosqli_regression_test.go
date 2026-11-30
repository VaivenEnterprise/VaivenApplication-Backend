package http

import (
	"bytes"
	"context"
	"log/slog"
	"net/url"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/search/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/search/usecase"
)

// parsingService valida con el dominio real (domain.Parse) y recuerda la
// consulta resultante: asi la prueba cubre la ruta HTTP -> validacion real.
type parsingService struct {
	parsed *domain.Query
}

func (p *parsingService) Search(_ context.Context, viewer string, raw domain.RawQuery) (usecase.Result, error) {
	q, err := domain.Parse(raw, viewer, "2026-11-08")
	if err != nil {
		return usecase.Result{}, err
	}
	p.parsed = &q
	return usecase.Result{}, nil
}

func newParsingRouter(t *testing.T) (*chi.Mux, *parsingService) {
	t.Helper()
	svc := &parsingService{}
	m, err := NewModule(ModuleDeps{Service: svc, Authenticate: testAuth, Log: slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))})
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	m.Register(r)
	return r, svc
}

// Regresion SPEC-20 T054 (pentest interno 6): operadores de MongoDB en los
// filtros de GET /items no se interpretan nunca.
func TestSearchNoSQLInjectionOperatorsAreNotInterpreted(t *testing.T) {
	// Campos enumerados: cualquier valor con forma de operador es 400.
	enumerated := []struct{ field, value string }{
		{"category", `{"$ne":""}`},
		{"category", `$ne`},
		{"category", `{"$regex":".*"}`},
		{"modality", `{"$gt":""}`},
		{"modality", `$where`},
		{"modality", `rent'||'1'=='1`},
	}
	for _, c := range enumerated {
		t.Run(c.field+"="+c.value, func(t *testing.T) {
			h, svc := newParsingRouter(t)
			rec, _ := get(t, h, "/items?"+c.field+"="+url.QueryEscape(c.value), "u1")
			if rec.Code != 400 {
				t.Fatalf("status = %d, quiero 400: %s", rec.Code, rec.Body)
			}
			if svc.parsed != nil {
				t.Fatalf("no debio llegar a la consulta: %+v", svc.parsed)
			}
		})
	}

	// Texto libre: se trata como literal (cadena); nunca como documento/operador.
	literals := []struct{ field, value string }{
		{"q", `{"$regex":".*"}`},
		{"q", `$where: sleep(1000)`},
		{"municipality", `{"$ne":null}`},
		{"municipality", `.*`},
	}
	for _, c := range literals {
		t.Run(c.field+"="+c.value, func(t *testing.T) {
			h, svc := newParsingRouter(t)
			rec, _ := get(t, h, "/items?"+c.field+"="+url.QueryEscape(c.value), "u1")
			if rec.Code != 200 && rec.Code != 400 {
				t.Fatalf("status = %d, quiero 200 (literal) o 400: %s", rec.Code, rec.Body)
			}
			if rec.Code == 200 {
				got := svc.parsed.Text
				if c.field == "municipality" {
					got = svc.parsed.Municipality
				}
				if got != c.value {
					t.Errorf("el valor debe conservarse literal: %q != %q", got, c.value)
				}
			}
		})
	}

	// Sintaxis de corchetes (category[$ne]=x, q[$regex]=.*): el servidor lee
	// solo la clave plana; la variante con operador no se interpreta.
	bracket := []string{
		"/items?category[$ne]=hogar",
		"/items?modality[$gt]=",
		"/items?q[$regex]=.*",
		"/items?municipality[$ne]=x&limit[$gt]=0",
		"/items?category%5B%24ne%5D=hogar",
	}
	for _, u := range bracket {
		t.Run(u, func(t *testing.T) {
			h, svc := newParsingRouter(t)
			rec, _ := get(t, h, u, "u1")
			if rec.Code != 200 {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body)
			}
			q := svc.parsed
			if q.Category != "" || q.Modality != "" || q.Text != "" || q.Municipality != "" {
				t.Errorf("un filtro con operador no debe aplicarse: %+v", q)
			}
		})
	}
}
