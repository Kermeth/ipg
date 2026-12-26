package prompt

import (
	"slices"
	"strings"
	"unicode"
)

// Small models name one place several ways ("the Old Mill", "Abandoned Mill"). PlaceKey joins
// the spellings that are surely one name; MatchPlace finds the ones that only may be, which
// the user is asked about and nothing decides alone.

var placeAccents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u")

// PlaceKey is a place's name for comparing: lower case, without accents, punctuation or a
// leading article ("The Old Mill." is "old mill").
func PlaceKey(s string) string {
	f := strings.FieldsFunc(placeAccents.Replace(strings.ToLower(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(f) > 1 && slices.Contains([]string{"the", "a", "an", "el", "la", "los", "las", "un", "una"}, f[0]) {
		f = f[1:]
	}
	return strings.Join(f, " ")
}

// placeFiller are words that never tell two places apart: articles, joining words, and the
// describing words a model adds or changes freely.
var placeFiller = placeWordSet(`the a an of in at on by and s el la los las un una de del en y
	old ancient abandoned ruined derelict deserted forgotten disused crumbling
	viejo vieja antiguo antigua abandonado abandonada olvidado olvidada derruido derruida`)

// placeKinds are the words for one kind of place, each under the first of its line.
var placeKinds = func() map[string]string {
	out := map[string]string{}
	for _, line := range []string{
		"inn tavern pub alehouse taproom posada taberna meson cantina",
		"forest wood woodland bosque",
		"shop store tienda",
		"castle keep fortress stronghold castillo fortaleza",
		"dock harbour harbor port wharf muelle puerto",
		"cemetery graveyard cementerio camposanto",
	} {
		f := strings.Fields(line)
		for _, w := range f {
			out[w] = f[0]
		}
	}
	return out
}()

// placeApart are words that make another place of the name they are added to: a part of it
// ("mill cellar"), a building in it ("Giran temple"), or its counterpart ("new bridge").
var placeApart = placeWordSet(`cellar basement attic roof kitchen room hall yard courtyard garden stable door gate wall
	tower bridge road street square market dock temple church shrine castle library shop camp cave mine farm
	cemetery ruin district quarter outskirt river lake
	new upper lower north south east west northern southern eastern western
	sotano bodega atico tejado cocina sala salon patio jardin establo puerta muralla muro torre puente
	camino calle plaza mercado templo iglesia santuario biblioteca campamento cueva mina granja ruina barrio
	afuera rio lago nuevo nueva alto alta bajo baja norte sur este oeste`)

func placeWordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// placeCore are the words that identify a place: no filler, the singular, one word per kind.
// A name of nothing but filler keeps its words.
func placeCore(s string) []string {
	var core []string
	words := strings.Fields(PlaceKey(s))
	for _, w := range words {
		if placeFiller[w] {
			continue
		}
		if len(w) > 3 && !strings.HasSuffix(w, "ss") {
			w = strings.TrimSuffix(w, "s")
		}
		if k, ok := placeKinds[w]; ok {
			w = k
		}
		if !slices.Contains(core, w) {
			core = append(core, w)
		}
	}
	if len(core) == 0 {
		return words
	}
	slices.Sort(core)
	return core
}

// MatchPlace is the index in names of the place name may be another name for, or -1. The
// same name wins over one that is only close.
func MatchPlace(name string, names []string) int {
	key := PlaceKey(name)
	if key == "" {
		return -1
	}
	if i := slices.IndexFunc(names, func(n string) bool { return PlaceKey(n) == key }); i >= 0 {
		return i
	}
	core := placeCore(name)
	return slices.IndexFunc(names, func(n string) bool { return maybeSamePlace(core, placeCore(n)) })
}

// maybeSamePlace compares two cores: equal, one letter apart, or one saying up to two words
// more, none of which makes it another place.
func maybeSamePlace(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if slices.Equal(a, b) || oneLetterApart(strings.Join(a, ""), strings.Join(b, "")) {
		return true
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 2 {
		return false
	}
	for _, w := range a {
		if !slices.Contains(b, w) {
			return false
		}
	}
	return !slices.ContainsFunc(b, func(w string) bool {
		return !slices.Contains(a, w) && (placeApart[w] || strings.ContainsFunc(w, unicode.IsDigit))
	})
}

// oneLetterApart says two names of six letters or more differ by one letter added, dropped
// or changed. A digit is never a slip: "Pier 1" is not "Pier 2".
func oneLetterApart(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(x) < 6 || len(y)-len(x) > 1 || strings.ContainsFunc(a+b, unicode.IsDigit) {
		return false
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if len(x) == len(y) {
		return i == len(x) || slices.Equal(x[i+1:], y[i+1:])
	}
	return slices.Equal(x[i:], y[i+1:])
}
