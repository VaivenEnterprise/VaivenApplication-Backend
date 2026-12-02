package moderation

import (
	"strings"
	"testing"
)

// TestFilterBlocksOffensiveLanguage cubre spec 025, fase 2 (RF-26, RF-27, CA-24).
func TestFilterBlocksOffensiveLanguage(t *testing.T) {
	f := NewFilter()
	cases := map[string]string{
		"Eres un pendejo":          CategoryOffensive,
		"PINCHE taladro no sirve":  CategoryOffensive,
		"vete a la verga":          CategoryOffensive,
		"Qué cabrón":               CategoryOffensive,
		"hijo de puta":             CategoryOffensive,
		"chinga tu madre":          CategoryOffensive,
		"no seas mamón":            CategoryOffensive,
		"esto es una mierda":       CategoryOffensive,
		"ptm ya llegué":            CategoryOffensive,
		"pinche maricón":           CategoryOffensive, // la primera coincidencia gana
		"eres un maricón":          CategoryDiscriminatory,
		"pinches nacos":            CategoryOffensive,
		"puro naco aquí":           CategoryDiscriminatory,
		"muerto de hambre":         CategoryDiscriminatory,
		"pareces retrasado mental": CategoryDiscriminatory,
		// Variantes ofuscadas (RF-27).
		"pendejooooo":      CategoryOffensive,
		"PENDEJOOO!!!":     CategoryOffensive,
		"p3nd3j0":          CategoryOffensive,
		"p.e.n.d.e.j.o":    CategoryOffensive,
		"p e n d e j o":    CategoryOffensive,
		"p-u-t-o":          CategoryOffensive,
		"c@br0n":           CategoryOffensive,
		"m4ric0n":          CategoryDiscriminatory,
		"hijo de put4":     CategoryOffensive,
		"Eres un idiotaaa": CategoryOffensive,
	}
	for text, cat := range cases {
		res := check(t, f, text)
		if res.Allowed || res.Category != cat {
			t.Errorf("Check(%q) = %+v, quiero bloqueado como %q", text, res, cat)
		}
	}
	if r := check(t, f, "pendejo").Reason; r != "Contiene contenido no permitido: lenguaje ofensivo." {
		t.Errorf("motivo = %q", r)
	}
	if r := check(t, f, "joto").Reason; r != "Contiene contenido no permitido: lenguaje discriminatorio." {
		t.Errorf("motivo = %q", r)
	}
}

// TestFilterAllowsLegitimateText cubre RF-28 y CA-25: palabras con uso
// legítimo, palabras que contienen un término y textos con números.
func TestFilterAllowsLegitimateText(t *testing.T) {
	f := NewFilter()
	for _, text := range []string{
		"Busco pinche de cocina para evento",
		"Lentes de culo de botella",
		"Rento jaula para perra mediana",
		"Disfraz de zorra para niña",
		"Pito de árbitro",
		"Computadora portátil en buen estado",
		"Camioneta 4x4 con 100 km",
		"Disputa resuelta, todo bien",
		"Calculadora científica",
		"Cabrestante para remolque",
		"Pendiente de entrega mañana",
		"Lámpara de mesa a 350 pesos",
		"El taladro está a 5 min del metro",
		"Ok, nos vemos a las 7",
		"a y o son vocales",
		"Vendo carro rojo",
		"Muerto de risa con este juego de mesa",
	} {
		if res := check(t, f, text); !res.Allowed {
			t.Errorf("Check(%q) = %+v, quiero permitido", text, res)
		}
	}
}

func TestCanonicalAndLooseTokenize(t *testing.T) {
	if got := canonical([]string{"pendejooo", "gilipollas", "", "ñandú"}); got[0] != "pendejo" || got[1] != "gilipolas" || got[2] != "" || got[3] != "ñandú" {
		t.Errorf("canonical = %q", got)
	}
	words, runs := looseTokenize("p.e.n.d.e.j.o y yo c4br0n")
	if len(runs) != 1 || runs[0] != "pendejoy" || words[len(words)-1] != "cabron" {
		t.Errorf("looseTokenize = %q, %q", words, runs)
	}
	if _, runs := looseTokenize("a b"); len(runs) != 0 {
		t.Errorf("dos letras sueltas no forman racha: %q", runs)
	}
	f := NewFilter()
	for _, text := range []string{"p.e.n.d.e.j.o y ya", "dije p u t o", "x p e n d e j o"} {
		if check(t, f, text).Allowed {
			t.Errorf("deletreado %q debe bloquearse", text)
		}
	}
	long := strings.Repeat("a ", 200)
	if !check(t, f, long).Allowed {
		t.Error("una racha larga sin groserías se permite")
	}
}
