package agents

import (
	"context"
	"strings"
	"testing"
	"time"

	"ipg/internal/rules"
)

const liveWorldNotes = `The Hollow Crown.

The king has been dead nine years and nobody has said so out loud. The regency governs from
Ardsmoor and the throne room in the capital is kept swept and empty.

Magic works, but it is chaotic — every spell risks taking something back from the caster.
Hedge-witches are tolerated; anyone who studied at a college is not.

Iron is cheap and steel is not. A sword marks you as somebody's man.

The dead stay dead. There is no resurrection in this world and never has been, whatever the
southern preachers say.

The Ashen Circle are money-lenders out of the harbour district. They own the paper on half the
city's guilds and they believe a debt is a form of ownership. They never forgive one, and they
always collect in person.

The Regency Watch keep order in Ardsmoor and answer to the regent alone. They think the law is
whatever keeps the peace this week, and they want the roads clear before the harvest levy.`

// Live reading of a real world document. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveLoremaster -v
//
// This is the only place the thing worth worrying about can be seen. The unit tests prove a
// bad rider is caught; only this shows whether a small quantized model proposes riders that
// are any good — and, more importantly, whether it attaches one to rules that should not have
// one. A modifier on "the king has been dead nine years" is not a parse error. It is a
// permanent -1 on some category of roll for the rest of the campaign, and it would look
// completely ordinary in the review panel.
func TestLiveLoremasterReadsAWorld(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	in := LoreInput{
		NarrativeLang: "en",
		Name:          "The Hollow Crown",
		Brief:         "A kingdom rots from its capital outward.",
		Notes:         liveWorldNotes,
		Vocabulary:    append(rules.CatalogSlugs(), rules.TraitSlugs()...),
		RuleKinds:     testRuleKinds,
		ActionKinds:   rules.ActionKinds(),
	}
	lm := NewLoremaster(c)

	// Three runs: one reading proves the call works, three prove it is not a fluke.
	for run := range 3 {
		start := time.Now()
		got, err := lm.ReadRules(ctx, in)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		t.Logf("run %d in %v — %d rules", run, time.Since(start).Round(time.Millisecond), len(got.Rules))

		var withRiders int
		for _, r := range got.Rules {
			t.Logf("   [%-10s w%d] %s", r.Kind, r.Weight, r.Text)
			if r.RiderDropped {
				t.Logf("        (mechanics dropped)")
			}
			if r.Rider == nil {
				continue
			}
			withRiders++
			t.Logf("        when: always=%v any_tag=%v action_kind=%v",
				r.Rider.When.Always, r.Rider.When.AnyTag, r.Rider.When.ActionKind)
			for _, m := range r.Rider.Apply {
				t.Logf("        apply: %+d %s", m.Polarity, m.Slug)
			}
			for band, ops := range map[string][]rules.TagOp{
				"on_miss": r.Rider.OnMiss, "on_partial": r.Rider.OnPartial, "on_full": r.Rider.OnFull,
			} {
				for _, op := range ops {
					t.Logf("        %s: %s %s %s (%s)", band, op.Op, op.Owner, op.Slug, op.Scope)
				}
			}
		}
		for _, why := range got.Rejected {
			t.Logf("   dropped: %s", why)
		}

		if len(got.Rules) == 0 {
			t.Fatalf("run %d: a page of world notes produced no canon", run)
		}

		// Every rider that survived must be one the engine can actually fire, and must not
		// carry a modifier the catalog would disagree with. Both are enforced in parsing; this
		// asserts the enforcement held against real output rather than a fixture.
		for _, r := range got.Rules {
			if r.Rider == nil {
				continue
			}
			if !r.Rider.When.Always && len(r.Rider.When.AnyTag) == 0 && len(r.Rider.When.ActionKind) == 0 {
				t.Errorf("run %d: %q kept a rider that can never fire", run, r.Text)
			}
			if len(r.Rider.Apply) == 0 && len(r.Rider.OnMiss) == 0 &&
				len(r.Rider.OnPartial) == 0 && len(r.Rider.OnFull) == 0 {
				t.Errorf("run %d: %q kept a rider with no effects", run, r.Text)
			}
			for _, k := range r.Rider.When.ActionKind {
				if !containsString(rules.ActionKinds(), k) {
					t.Errorf("run %d: %q names action kind %q, which the engine never matches",
						run, r.Text, k)
				}
			}
			for _, m := range r.Rider.Apply {
				if m.Polarity != 1 && m.Polarity != -1 {
					t.Errorf("run %d: modifier %q has polarity %d", run, m.Slug, m.Polarity)
				}
				if c, ok := rules.Canonical(m.Slug); ok && m.Polarity != c.Polarity {
					t.Errorf("run %d: %q kept polarity %d against the catalog's %d",
						run, m.Slug, m.Polarity, c.Polarity)
				}
			}
			for _, ops := range [][]rules.TagOp{r.Rider.OnMiss, r.Rider.OnPartial, r.Rider.OnFull} {
				for _, op := range ops {
					if !op.Valid() {
						t.Errorf("run %d: %q has an invalid consequence %+v", run, r.Text, op)
					}
				}
			}
		}

		// The judgement call the prompt is really asking for. Every rule carrying mechanics is
		// a standing modifier forever, and a document with four mechanical statements in it
		// should not come back with eight riders.
		if withRiders == len(got.Rules) && len(got.Rules) > 2 {
			t.Errorf("run %d: every one of %d rules got a rider — the notes do not support that",
				run, len(got.Rules))
		}
		t.Logf("   %d of %d rules carry mechanics", withRiders, len(got.Rules))
	}
}

func TestLiveLoremasterReadsFactions(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	start := time.Now()
	got, err := NewLoremaster(c).ReadFactions(ctx, LoreInput{
		NarrativeLang: "en",
		Name:          "The Hollow Crown",
		Brief:         "A kingdom rots from its capital outward.",
		Notes:         liveWorldNotes,
		RuleKinds:     testRuleKinds,
		ActionKinds:   rules.ActionKinds(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("read %d factions in %v", len(got.Factions), time.Since(start).Round(time.Millisecond))
	for _, f := range got.Factions {
		t.Logf("   %s — %s", f.Name, f.Summary)
		t.Logf("      ideology: %s", f.Ideology)
		t.Logf("      wants:    %s / %s", f.LongTermGoal, f.ShortTermGoal)
		for _, tn := range f.Tenets {
			t.Logf("      · %s", tn)
		}
	}
	for _, why := range got.Rejected {
		t.Logf("   dropped: %s", why)
	}

	// The notes name exactly two organisations.
	if len(got.Factions) < 2 {
		t.Errorf("found %d factions, and the notes describe two by name", len(got.Factions))
	}
	var names []string
	for _, f := range got.Factions {
		names = append(names, strings.ToLower(f.Name))
	}
	joined := strings.Join(names, " | ")
	for _, want := range []string{"ashen circle", "regency watch"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing the %q: got %s", want, joined)
		}
	}
	// A place is not a faction and neither is one person. Ardsmoor is a town.
	for _, n := range names {
		if strings.Contains(n, "ardsmoor") || strings.Contains(n, "hollow crown") {
			t.Errorf("%q is a place, not an organisation", n)
		}
	}
}
