package agents

import (
	"strings"
	"testing"

	"ipg/internal/rules"
)

func placeConds() []string { return rules.PlaceConditionSlugs() }

func TestParseGazetteerReadsAMap(t *testing.T) {
	out := `{"places":[` +
		`{"name":"ardsmoor","description":"A walled town on the estuary.","parent":"",` +
		`"conditions":["crowded"],"links":[{"to":"The Drowned Crow","travel":"Ten minutes down Harbour Row."}]},` +
		`{"name":"the drowned crow","description":"A low tavern under the sea wall.","parent":"Ardsmoor",` +
		`"conditions":[],"links":[]}` +
		`]}`

	got, err := ParseGazetteer(out, placeConds(), nil)
	if err != nil {
		t.Fatalf("ParseGazetteer: %v", err)
	}
	if len(got.Places) != 2 {
		t.Fatalf("places = %+v", got.Places)
	}
	// A place keeps its article and its title case, unlike a character: "Drowned Crow" is a
	// different tavern from "The Drowned Crow" on every screen it appears on.
	if got.Places[1].Name != "The Drowned Crow" {
		t.Errorf("name = %q", got.Places[1].Name)
	}
	// A link may point FORWARD at somewhere named later in the same list, which is why the
	// references are resolved in a second pass.
	if len(got.Places[0].Links) != 1 || got.Places[0].Links[0].To != "The Drowned Crow" {
		t.Errorf("links = %+v", got.Places[0].Links)
	}
	if got.Places[1].Parent != "Ardsmoor" {
		t.Errorf("parent = %q", got.Places[1].Parent)
	}
	if len(got.Places[0].Conditions) != 1 || got.Places[0].Conditions[0] != "crowded" {
		t.Errorf("conditions = %v", got.Places[0].Conditions)
	}
}

// A link may also point at somewhere written last week.
func TestParseGazetteerLinksToAnExistingPlace(t *testing.T) {
	out := `{"places":[{"name":"The Hollow Forge","description":"A cold forge.","parent":"",` +
		`"conditions":[],"links":[{"to":"Ardsmoor","travel":"An hour along the levy road."}]}]}`

	got, err := ParseGazetteer(out, placeConds(), []string{"Ardsmoor"})
	if err != nil {
		t.Fatalf("ParseGazetteer: %v", err)
	}
	if len(got.Places) != 1 || len(got.Places[0].Links) != 1 {
		t.Fatalf("places = %+v", got.Places)
	}
	if got.Places[0].Links[0].To != "Ardsmoor" {
		t.Errorf("link resolved to %q", got.Places[0].Links[0].To)
	}
}

// A place already on the map must not be proposed again, matched on its SLUG so the article
// cannot smuggle a duplicate through.
func TestParseGazetteerSkipsPlacesAlreadyOnTheMap(t *testing.T) {
	out := `{"places":[` +
		`{"name":"Ardsmoor","description":"Again.","parent":"","conditions":[],"links":[]},` +
		`{"name":"the drowned crow","description":"Also again.","parent":"","conditions":[],"links":[]},` +
		`{"name":"The Hollow Forge","description":"New.","parent":"","conditions":[],"links":[]}]}`

	got, err := ParseGazetteer(out, placeConds(), []string{"Ardsmoor", "The Drowned Crow"})
	if err != nil {
		t.Fatalf("ParseGazetteer: %v", err)
	}
	if len(got.Places) != 1 || got.Places[0].Name != "The Hollow Forge" {
		t.Errorf("places = %+v", got.Places)
	}
}

// The whole mechanical safety of this agent. A place condition becomes an always-true rider on
// every roll made there, so a slug outside the place catalog is a modifier nobody agreed on —
// and unlike a world rider there is never a reason to allow one.
func TestParseGazetteerRefusesAConditionOutsideThePlaceCatalog(t *testing.T) {
	out := `{"places":[{"name":"The Drowned Crow","description":"A tavern.","parent":"",` +
		`"conditions":["wounded","haunted","crowded"],"links":[]}]}`

	got, err := ParseGazetteer(out, placeConds(), nil)
	if err != nil {
		t.Fatalf("ParseGazetteer: %v", err)
	}
	if len(got.Places) != 1 {
		t.Fatalf("places = %+v", got.Places)
	}
	if len(got.Places[0].Conditions) != 1 || got.Places[0].Conditions[0] != "crowded" {
		t.Errorf("conditions = %v, want only the catalog entry", got.Places[0].Conditions)
	}
	// A `wounded` tavern would carry an until-healed tag no healing path can ever reach; a
	// `haunted` one a slug that matches nothing at all. Both are refused and both are said.
	if len(got.Rejected) != 2 {
		t.Errorf("rejected = %v", got.Rejected)
	}
	for _, slug := range got.Places[0].Conditions {
		if _, ok := rules.CanonicalPlaceCondition(slug); !ok {
			t.Errorf("%q survived and is not a place condition", slug)
		}
	}
}

// A reference matching nothing resolves to none rather than to a ghost — the skill check's
// rule for a target nobody present answers to.
func TestParseGazetteerDropsDanglingReferences(t *testing.T) {
	out := `{"places":[{"name":"The Drowned Crow","description":"A tavern.","parent":"Atlantis",` +
		`"conditions":[],"links":[{"to":"Nowhere At All","travel":"Somehow."},` +
		`{"to":"The Drowned Crow","travel":"A road to itself."}]}]}`

	got, err := ParseGazetteer(out, placeConds(), nil)
	if err != nil {
		t.Fatalf("ParseGazetteer: %v", err)
	}
	p := got.Places[0]
	if p.Parent != "" {
		t.Errorf("parent = %q, want it dropped", p.Parent)
	}
	if len(p.Links) != 0 {
		t.Errorf("links = %+v, want the dangling one and the self-link dropped", p.Links)
	}
	if len(got.Rejected) == 0 {
		t.Error("the drops were silent")
	}
}

// A place name is a name, not a sentence — the failure this guards against is a map slowly
// filling with somewhere called "a dark room to the north".
func TestParseGazetteerRefusesADescriptionAsAName(t *testing.T) {
	out := `{"places":[` +
		`{"name":"a low tavern under the sea wall where the harbour men drink","description":"x",` +
		`"parent":"","conditions":[],"links":[]},` +
		`{"name":"unknown","description":"y","parent":"","conditions":[],"links":[]}]}`

	got, err := ParseGazetteer(out, placeConds(), nil)
	if err != nil {
		t.Fatalf("ParseGazetteer: %v", err)
	}
	if len(got.Places) != 0 {
		t.Errorf("places = %+v, want both refused", got.Places)
	}
}

func TestParseGazetteerCapsAPass(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"places":[`)
	for i := 0; i < MaxPlaces+4; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"name":"Place Number ` + itoa(i) + `","description":"A place.","parent":"",` +
			`"conditions":[],"links":[]}`)
	}
	b.WriteString("]}")

	got, err := ParseGazetteer(b.String(), placeConds(), nil)
	if err != nil {
		t.Fatalf("ParseGazetteer: %v", err)
	}
	if len(got.Places) != MaxPlaces {
		t.Errorf("places = %d, want capped at %d", len(got.Places), MaxPlaces)
	}
}

func TestParseGazetteerRepairsTruncation(t *testing.T) {
	out := `{"places":[{"name":"Ardsmoor","description":"A walled town.","parent":"","conditions":[],"links":[]},` +
		`{"name":"The Drowned Cro`

	got, err := ParseGazetteer(out, placeConds(), nil)
	if err != nil {
		t.Fatalf("a truncated reply was not repaired: %v", err)
	}
	if len(got.Places) != 1 || got.Places[0].Name != "Ardsmoor" {
		t.Errorf("places = %+v", got.Places)
	}
}

func TestParseGazetteerRefusesNonsense(t *testing.T) {
	for _, out := range []string{"", "I could not read those notes.", `{"places": }`} {
		if _, err := ParseGazetteer(out, placeConds(), nil); err == nil {
			t.Errorf("ParseGazetteer(%q) succeeded, want an error", out)
		}
	}
}

func TestBuildPlacesGrammarEnumeratesTheCatalog(t *testing.T) {
	g := BuildPlacesGrammar(placeConds())
	for _, c := range placeConds() {
		if !strings.Contains(g, `"\"`+c+`\""`) {
			t.Errorf("grammar cannot emit place condition %q", c)
		}
	}
	// The condition and trait catalogs are a different vocabulary and must not appear: this is
	// the third catalog precisely so a room cannot be wounded.
	for _, slug := range rules.CatalogSlugs() {
		if _, alsoAPlace := rules.CanonicalPlaceCondition(slug); alsoAPlace {
			continue
		}
		if strings.Contains(g, `"\"`+slug+`\""`) {
			t.Errorf("grammar can emit %q, which is a character condition", slug)
		}
	}
	if strings.Contains(g, "ws ::=") {
		t.Error("the grammar grew a whitespace rule")
	}
	for rest := g; ; {
		open := strings.Index(rest, "[")
		if open < 0 {
			break
		}
		rest = rest[open+1:]
		end := strings.Index(rest, "]")
		if end < 0 {
			t.Fatalf("unterminated character class: %q", rest)
		}
		if class := rest[:end]; strings.Contains(class, `\`) {
			t.Errorf("a backslash in a character class discards the whole grammar: [%s]", class)
		}
		rest = rest[end+1:]
	}
}
