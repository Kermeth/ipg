package rules

import (
	"reflect"
	"testing"
)

func TestNormalizeSlug(t *testing.T) {
	cases := []struct{ in, want string }{
		{"wounded", "wounded"},
		{"Wounded", "wounded"},
		{"  WOUNDED  ", "wounded"},
		{"off balance", "off-balance"},
		{"off_balance", "off-balance"},
		{"off--balance", "off-balance"},
		{"sword training!", "sword-training"},
		{"-leading", "leading"},
		{"trailing-", "trailing"},
		{"", ""},
		{"!!!", ""},
		// Accents folded: a Spanish-speaking agent slipping into its own language for a
		// slug must not create a second tag that never matches the first.
		{"herido", "herido"},
		{"más-fuerte", "mas-fuerte"},
		{"MAÑANA", "manana"},
		// Non-Latin characters carry no fold; they collapse rather than corrupt the slug.
		{"日本", ""},
		{"tag日本tag", "tag-tag"},
	}
	for _, c := range cases {
		if got := NormalizeSlug(c.in); got != c.want {
			t.Errorf("NormalizeSlug(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// The whole point of the slug/label split: the mechanics key must not vary by language.
func TestSlugIsLanguageIndependent(t *testing.T) {
	en := Tag{Slug: NormalizeSlug("wounded"), Label: "wounded", Polarity: -1, Scope: ScopeUntilHealed}
	es := Tag{Slug: NormalizeSlug("wounded"), Label: "herido", Polarity: -1, Scope: ScopeUntilHealed}

	if en.Slug != es.Slug {
		t.Fatalf("slugs diverged: %q vs %q", en.Slug, es.Slug)
	}
	if en.Label == es.Label {
		t.Fatal("labels should differ; the test is not exercising localisation")
	}
}

func TestTagValid(t *testing.T) {
	base := Tag{Slug: "wounded", Polarity: -1, Scope: ScopeScene}
	if !base.Valid() {
		t.Fatal("expected valid")
	}
	for name, bad := range map[string]Tag{
		"no slug":       {Polarity: 1, Scope: ScopeScene},
		"zero polarity": {Slug: "x", Polarity: 0, Scope: ScopeScene},
		"polarity 2":    {Slug: "x", Polarity: 2, Scope: ScopeScene},
		"bad scope":     {Slug: "x", Polarity: 1, Scope: Scope("forever")},
	} {
		if bad.Valid() {
			t.Errorf("%s: expected invalid", name)
		}
	}
}

func TestExpiry(t *testing.T) {
	cases := []struct {
		scope           Scope
		exchange, scene bool
	}{
		{ScopeExchange, true, true}, // a scene ending also ends the exchange
		{ScopeScene, false, true},
		{ScopeUntilHealed, false, false}, // survives until something heals it
		{ScopeCampaign, false, false},
		{ScopePermanent, false, false},
	}
	for _, c := range cases {
		tag := Tag{Slug: "x", Polarity: -1, Scope: c.scope}
		if got := tag.ExpiresAt(BoundaryExchange); got != c.exchange {
			t.Errorf("%s at exchange boundary = %v, want %v", c.scope, got, c.exchange)
		}
		if got := tag.ExpiresAt(BoundaryScene); got != c.scene {
			t.Errorf("%s at scene boundary = %v, want %v", c.scope, got, c.scene)
		}
	}
}

func TestExpirePartitions(t *testing.T) {
	tags := []Tag{
		{Slug: "off-balance", Polarity: -1, Scope: ScopeExchange},
		{Slug: "wounded", Polarity: -1, Scope: ScopeUntilHealed},
		{Slug: "exposed", Polarity: -1, Scope: ScopeScene},
		{Slug: "sword-training", Polarity: 1, Scope: ScopePermanent},
	}

	kept, cleared := Expire(tags, BoundaryExchange)
	if got := slugs(kept); !reflect.DeepEqual(got, []string{"wounded", "exposed", "sword-training"}) {
		t.Errorf("exchange kept %v", got)
	}
	if got := slugs(cleared); !reflect.DeepEqual(got, []string{"off-balance"}) {
		t.Errorf("exchange cleared %v", got)
	}

	kept, cleared = Expire(tags, BoundaryScene)
	if got := slugs(kept); !reflect.DeepEqual(got, []string{"wounded", "sword-training"}) {
		t.Errorf("scene kept %v", got)
	}
	if got := slugs(cleared); !reflect.DeepEqual(got, []string{"off-balance", "exposed"}) {
		t.Errorf("scene cleared %v", got)
	}
}

// A wound must outlive the scene it was taken in, or combat has no consequences.
func TestWoundSurvivesManySceneBoundaries(t *testing.T) {
	tags := []Tag{{Slug: "wounded", Polarity: -1, Scope: ScopeUntilHealed}}
	for i := 0; i < 20; i++ {
		tags, _ = Expire(tags, BoundaryScene)
	}
	if len(tags) != 1 {
		t.Fatalf("wound vanished after %d scenes", 20)
	}
}

func slugs(tags []Tag) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		out = append(out, t.Slug)
	}
	return out
}
