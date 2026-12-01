package mongo

import (
	"regexp"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/search/domain"
)

// Regresion SPEC-20 T054: los valores del usuario entran a los filtros de
// MongoDB como escalares (cadenas) o como regex escapada y anclada, nunca como
// documentos con operadores.
func TestBaseFilterTreatsUserInputAsLiteral(t *testing.T) {
	hostile := []string{`{"$ne":""}`, `$ne`, `.*`, `^.*$`, `(a+)+$`, `a|b`, "x\n$where"}
	for _, in := range hostile {
		f := baseFilter(domain.Query{ViewerID: "u1", Category: in, Modality: in, Municipality: in})
		for _, e := range f {
			switch e.Key {
			case "category", "modality":
				if s, ok := e.Value.(string); !ok || s != in {
					t.Errorf("%s debe ser la cadena literal %q, es %#v", e.Key, in, e.Value)
				}
			case "zone.municipality":
				rx, ok := e.Value.(bson.Regex)
				if !ok {
					t.Fatalf("municipio debe ser regex escapada, es %#v", e.Value)
				}
				if rx.Pattern[0] != '^' || rx.Pattern[len(rx.Pattern)-1] != '$' {
					t.Errorf("la regex debe ir anclada: %q", rx.Pattern)
				}
				re, err := regexp.Compile(rx.Pattern)
				if err != nil {
					t.Fatalf("regex invalida %q: %v", rx.Pattern, err)
				}
				// Escapada: solo coincide con el texto literal (sin acentos ni mayusculas).
				if !re.MatchString(lowerASCII(in)) {
					t.Errorf("la regex %q debe coincidir con el literal %q", rx.Pattern, in)
				}
				if in == ".*" && re.MatchString("cualquier cosa") {
					t.Errorf("«.*» no debe actuar como comodin: %q", rx.Pattern)
				}
				if in == "a|b" && (re.MatchString("a") || re.MatchString("b")) {
					t.Errorf("«a|b» no debe actuar como alternancia: %q", rx.Pattern)
				}
			}
		}
	}
}

func TestTextStageSearchIsString(t *testing.T) {
	q := domain.Query{ViewerID: "u1", Text: `{"$regex":".*"}`}
	st := textStages(q)
	m, ok := st[0][0].Value.(bson.D)
	if !ok || len(m) == 0 {
		t.Fatalf("primera etapa = %#v", st[0])
	}
	text := m[0] // $text
	if text.Key != "$text" {
		t.Fatalf("clave = %v", text.Key)
	}
	search := text.Value.(bson.D)[0]
	if s, ok := search.Value.(string); !ok || s != q.Text {
		t.Errorf("$search debe ser la cadena literal, es %#v", search.Value)
	}
}

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
