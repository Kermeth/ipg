package rules

import "testing"

func slugSet(ss ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range ss {
		m[NormalizeSlug(s)] = true
	}
	return m
}

func TestPredicateMatching(t *testing.T) {
	cases := []struct {
		name  string
		p     Predicate
		kind  string
		slugs map[string]bool
		want  bool
	}{
		{
			name: "any_tag hit",
			p:    Predicate{AnyTag: []string{"magic"}},
			kind: "cast", slugs: slugSet("magic", "focused"), want: true,
		},
		{
			name: "any_tag miss",
			p:    Predicate{AnyTag: []string{"magic"}},
			kind: "cast", slugs: slugSet("sword-training"), want: false,
		},
		{
			name: "any_tag is a disjunction",
			p:    Predicate{AnyTag: []string{"magic", "ritual"}},
			kind: "cast", slugs: slugSet("ritual"), want: true,
		},
		{
			name: "action kind hit",
			p:    Predicate{ActionKind: []string{"attack"}},
			kind: "attack", slugs: slugSet(), want: true,
		},
		{
			name: "action kind is case-insensitive",
			p:    Predicate{ActionKind: []string{"Attack"}},
			kind: "attack", slugs: slugSet(), want: true,
		},
		{
			name: "conditions combine with AND — kind matches, tag does not",
			p:    Predicate{ActionKind: []string{"cast"}, AnyTag: []string{"magic"}},
			kind: "cast", slugs: slugSet("mundane"), want: false,
		},
		{
			name: "conditions combine with AND — both match",
			p:    Predicate{ActionKind: []string{"cast"}, AnyTag: []string{"magic"}},
			kind: "cast", slugs: slugSet("magic"), want: true,
		},
		{
			name: "always fires regardless",
			p:    Predicate{Always: true},
			kind: "anything", slugs: slugSet(), want: true,
		},
		{
			// A rule authored with no conditions must be inert. Matching everything would
			// let one mis-authored entry silently skew every roll in the campaign.
			name: "empty predicate matches nothing",
			p:    Predicate{},
			kind: "attack", slugs: slugSet("magic"), want: false,
		},
		{
			name: "predicate slugs are normalised",
			p:    Predicate{AnyTag: []string{"Sword Training"}},
			kind: "attack", slugs: slugSet("sword-training"), want: true,
		},
	}

	for _, c := range cases {
		if got := c.p.Matches(c.kind, c.slugs); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTagOpValid(t *testing.T) {
	valid := []TagOp{
		{Op: OpAdd, Owner: OwnerActor, Slug: "wounded", Polarity: -1, Scope: ScopeUntilHealed},
		{Op: OpRemove, Owner: OwnerTarget, Slug: "wounded"}, // removal needs only a slug
	}
	for _, o := range valid {
		if !o.Valid() {
			t.Errorf("expected valid: %+v", o)
		}
	}

	invalid := map[string]TagOp{
		"unknown op":          {Op: "mutate", Owner: OwnerActor, Slug: "x", Polarity: 1, Scope: ScopeScene},
		"no owner":            {Op: OpAdd, Slug: "x", Polarity: 1, Scope: ScopeScene},
		"no slug":             {Op: OpAdd, Owner: OwnerActor, Polarity: 1, Scope: ScopeScene},
		"slug is punctuation": {Op: OpAdd, Owner: OwnerActor, Slug: "!!!", Polarity: 1, Scope: ScopeScene},
		"add without scope":   {Op: OpAdd, Owner: OwnerActor, Slug: "x", Polarity: 1},
		"add zero polarity":   {Op: OpAdd, Owner: OwnerActor, Slug: "x", Polarity: 0, Scope: ScopeScene},
		"add polarity 3":      {Op: OpAdd, Owner: OwnerActor, Slug: "x", Polarity: 3, Scope: ScopeScene},
	}
	for name, o := range invalid {
		if o.Valid() {
			t.Errorf("%s: expected invalid", name)
		}
	}
}

func TestConsequencesForBand(t *testing.T) {
	c := Consequences{
		OnMiss:    []TagOp{{Slug: "miss"}},
		OnPartial: []TagOp{{Slug: "partial"}},
		OnFull:    []TagOp{{Slug: "full"}},
	}
	for band, want := range map[Band]string{Miss: "miss", Partial: "partial", Full: "full"} {
		got := c.For(band)
		if len(got) != 1 || got[0].Slug != want {
			t.Errorf("band %v returned %+v", band, got)
		}
	}
}
