package moderation

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Filter es el Checker real (spec 011, RF-07, POL-16): normaliza el texto
// (minúsculas y sin acentos) y busca términos y frases prohibidos por palabra
// completa. En las categorías de lenguaje ofensivo y discriminatorio (spec 025,
// fase 2) busca además variantes ofuscadas en una segunda pasada (canonical).
// No usa red ni dependencias externas; es seguro para uso concurrente (solo
// lee sus tablas).
type Filter struct {
	strict matcher // texto normalizado, todas las categorías
	loose  matcher // forma canónica, solo las categorías de obfuscatable
}

// matcher busca palabras y frases en una lista de palabras ya normalizadas.
type matcher struct {
	single     map[string]string  // palabra → categoría
	phrases    map[string][]entry // primera palabra → frases que empiezan con ella
	exceptions map[string][][]string
}

type entry struct {
	category string
	words    []string
}

// NewFilter crea el filtro con la lista de blocklist.go.
func NewFilter() *Filter { return newFilter(blocklist, exceptions) }

func newFilter(lists map[string][]string, allowed []string) *Filter {
	f := &Filter{strict: newMatcher(), loose: newMatcher()}
	for cat, terms := range lists {
		for _, t := range terms {
			f.strict.add(cat, tokenize(t))
			if obfuscatable[cat] {
				f.loose.add(cat, canonical(tokenize(t)))
			}
		}
	}
	for _, e := range allowed {
		f.strict.allow(tokenize(e))
		f.loose.allow(canonical(tokenize(e)))
	}
	return f
}

func newMatcher() matcher {
	return matcher{single: map[string]string{}, phrases: map[string][]entry{}, exceptions: map[string][][]string{}}
}

func (m matcher) add(cat string, words []string) {
	switch len(words) {
	case 0:
	case 1:
		m.single[words[0]] = cat
	default:
		m.phrases[words[0]] = append(m.phrases[words[0]], entry{cat, words})
	}
}

func (m matcher) allow(words []string) {
	if len(words) > 0 {
		m.exceptions[words[0]] = append(m.exceptions[words[0]], words)
	}
}

var _ Checker = (*Filter)(nil)

// Check devuelve Allowed=false con la categoría y el motivo en es-MX si el
// texto contiene algo de la lista. Un texto vacío se permite (otras reglas
// exigen que no lo esté).
func (f *Filter) Check(_ context.Context, text string) (Result, error) {
	words := tokenize(text)
	if cat, ok := f.strict.find(words); ok {
		return blocked(cat), nil
	}
	loose, runs := looseTokenize(text)
	if cat, ok := f.loose.find(canonical(loose)); ok {
		return blocked(cat), nil
	}
	for _, run := range runs {
		if cat, ok := f.loose.spelledOut(run); ok {
			return blocked(cat), nil
		}
	}
	return Result{Allowed: true}, nil
}

// find devuelve la categoría del primer término prohibido de words que no
// forme parte de una frase permitida.
func (m matcher) find(words []string) (string, bool) {
	skip := m.maskExceptions(words)
	for i, w := range words {
		if skip[i] {
			continue
		}
		if cat, ok := m.single[w]; ok {
			return cat, true
		}
		for _, p := range m.phrases[w] {
			if matchAt(words, skip, i, p.words) {
				return p.category, true
			}
		}
	}
	return "", false
}

func blocked(category string) Result {
	return Result{
		Allowed:  false,
		Category: category,
		Reason:   "Contiene contenido no permitido: " + categoryLabel[category] + ".",
	}
}

// maskExceptions marca las palabras que forman parte de una frase permitida.
func (m matcher) maskExceptions(words []string) []bool {
	skip := make([]bool, len(words))
	if len(m.exceptions) == 0 {
		return skip
	}
	for i, w := range words {
		for _, e := range m.exceptions[w] {
			if matchAt(words, nil, i, e) {
				for j := range e {
					skip[i+j] = true
				}
			}
		}
	}
	return skip
}

// matchAt indica si phrase aparece en words desde i sin tocar palabras
// marcadas en skip (que puede ser nil).
func matchAt(words []string, skip []bool, i int, phrase []string) bool {
	if i+len(phrase) > len(words) {
		return false
	}
	for j, p := range phrase {
		if words[i+j] != p || (skip != nil && skip[i+j]) {
			return false
		}
	}
	return true
}

// tokenize pasa el texto a minúsculas, le quita los acentos del español (la ñ
// se conserva: "año" no es "ano") y lo separa en palabras de letras y dígitos.
func tokenize(text string) []string {
	var words []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			words = append(words, b.String())
			b.Reset()
		}
	}
	for _, r := range text {
		r = unicode.ToLower(r)
		if plain, ok := accents[r]; ok {
			r = plain
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return words
}

var accents = map[rune]rune{
	'á': 'a', 'à': 'a', 'ä': 'a', 'â': 'a',
	'é': 'e', 'è': 'e', 'ë': 'e', 'ê': 'e',
	'í': 'i', 'ì': 'i', 'ï': 'i', 'î': 'i',
	'ó': 'o', 'ò': 'o', 'ö': 'o', 'ô': 'o',
	'ú': 'u', 'ù': 'u', 'ü': 'u', 'û': 'u',
}

// leet son los números y símbolos que suelen sustituir letras para evadir el
// filtro (spec 025, RF-27). «!» y «|» no se incluyen: también cierran o
// separan frases normales.
var leet = map[rune]rune{'0': 'o', '1': 'i', '3': 'e', '4': 'a', '5': 's', '7': 't', '@': 'a', '$': 's'}

// looseTokenize es tokenize con las sustituciones de leet. Devuelve además
// las rachas de tres o más letras sueltas unidas («p.e.n.d.e.j.o»,
// «p e n d e j o» → «pendejo»), que se revisan aparte con spelledOut.
func looseTokenize(text string) (words, runs []string) {
	var b strings.Builder
	for _, r := range text {
		if plain, ok := leet[unicode.ToLower(r)]; ok {
			r = plain
		}
		b.WriteRune(r)
	}
	words = tokenize(b.String())
	for i := 0; i < len(words); {
		j := i
		for j < len(words) && utf8.RuneCountInString(words[j]) == 1 {
			j++
		}
		if j-i >= 3 {
			runs = append(runs, strings.Join(words[i:j], ""))
		}
		if j == i {
			j++
		}
		i = j
	}
	return words, runs
}

// spelledOut busca una palabra prohibida deletreada dentro de una racha de
// letras sueltas: «p e n d e j o y» contiene «pendejo». Solo palabras de 3 o
// más letras (las rachas son cortas, así que el costo es pequeño).
func (m matcher) spelledOut(run string) (string, bool) {
	letters := []rune(run)
	if len(letters) > 64 {
		letters = letters[:64]
	}
	for i := 0; i < len(letters); i++ {
		for j := i + 3; j <= len(letters); j++ {
			if cat, ok := m.single[canonical([]string{string(letters[i:j])})[0]]; ok {
				return cat, true
			}
		}
	}
	return "", false
}

// canonical reduce las letras repetidas a una («pendejooo» → «pendejo»); se
// aplica igual a la lista y al texto, así que «gilipollas» se compara como
// «gilipolas» en ambos lados.
func canonical(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		var b strings.Builder
		var prev rune
		for j, r := range w {
			if j > 0 && r == prev {
				continue
			}
			b.WriteRune(r)
			prev = r
		}
		out[i] = b.String()
	}
	return out
}
