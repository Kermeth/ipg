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

// Notes that describe organisations and name none of them.
//
// Taken from a real campaign, which is the point: "Four reigns try to accumulate most of the
// relics" is four factions written down without a single name among them, and it is how people
// actually write notes. Against the prompt this pass had for thirteen milestones — "Do not
// invent laws, factions or history the author did not write" — the honest answer was an empty
// list, and that is what it returned. The campaign then ran thirty-two turns with nothing in
// `factions`, so `AdvanceWorld` had nobody off-screen to move and the four reigns racing for
// the relics never did anything at all.
const liveImpliedFactionNotes = `A medieval fantasy world where an ancient lost world is full of relics and many treasure
hunters try to get ancient relics and trinkets in exchange for gold. Ignoring that there are
powerful weapons that regular people do not know how to use. But wise secular people do. Now
four reigns try to accumulate most of the relics hoping those will let them rule over the rest
of the reigns.`

// The factions pass must NAME what the notes only imply, and every one it names must want
// something.
//
// The goals are the half with teeth. tickTargets skips a faction whose long-term and
// short-term goals are both empty, so a faction composed without them is a row in a table that
// can never act — indistinguishable, from the player's side, from not having composed it. The
// grammar is what enforces it: the empty alternative that used to cover both fields is gone.
func TestLiveLoremasterNamesImpliedFactions(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	start := time.Now()
	got, err := NewLoremaster(c).ReadFactions(ctx, LoreInput{
		NarrativeLang: "en",
		Name:          "The Race for Ancient Relics",
		Brief:         "Four reigns compete to accumulate ancient relics to secure dominance over one another.",
		Notes:         liveImpliedFactionNotes,
		RuleKinds:     testRuleKinds,
		ActionKinds:   rules.ActionKinds(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("named %d factions in %v", len(got.Factions), time.Since(start).Round(time.Millisecond))
	for _, f := range got.Factions {
		t.Logf("   %s — %s", f.Name, f.Summary)
		t.Logf("      ideology: %s", f.Ideology)
		t.Logf("      wants:    %s / %s", f.LongTermGoal, f.ShortTermGoal)
	}

	if len(got.Factions) < 2 {
		t.Errorf("named %d factions from notes describing four", len(got.Factions))
	}
	for _, f := range got.Factions {
		// The tickTargets gate, asserted here because it is invisible everywhere else: a
		// faction reaches AdvanceWorld only if it wants something.
		if f.LongTermGoal == "" && f.ShortTermGoal == "" {
			t.Errorf("%q wants nothing, so the world can never move it", f.Name)
		}
		if f.Ideology == "" {
			t.Errorf("%q believes nothing", f.Name)
		}
	}
}

// The third pass: what a player could go and do about all this.
//
// Judged by hand from the log rather than by a ratio. What makes an objective good is that it
// is finishable — "Become powerful" is a mood and "Recover the relic in the drowned temple" is
// an objective — and no assertion counts that. What CAN be asserted is that every proposal
// survived ProposedObjectiveTitle and carries a first move, since an objective with no next
// step is the "what do I do now" that having objectives was supposed to answer.
func TestLiveLoremasterProposesObjectives(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	start := time.Now()
	got, err := NewLoremaster(c).ReadObjectives(ctx, LoreInput{
		NarrativeLang: "en",
		Name:          "The Race for Ancient Relics",
		Brief:         "Four reigns compete to accumulate ancient relics to secure dominance over one another.",
		Notes:         liveImpliedFactionNotes,
		RuleKinds:     testRuleKinds,
		ActionKinds:   rules.ActionKinds(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("proposed %d objectives in %v", len(got.Objectives), time.Since(start).Round(time.Millisecond))
	for _, o := range got.Objectives {
		t.Logf("   %s", o.Title)
		t.Logf("      %s", o.Detail)
		t.Logf("      first: %s", o.NextStep)
	}
	for _, why := range got.Rejected {
		t.Logf("   dropped: %s", why)
	}

	if len(got.Objectives) < 2 {
		t.Errorf("proposed %d objectives, and this premise leaves several lying around", len(got.Objectives))
	}
	if len(got.Objectives) > MaxObjectives {
		t.Errorf("proposed %d, over the cap of %d", len(got.Objectives), MaxObjectives)
	}
	for _, o := range got.Objectives {
		if o.NextStep == "" {
			t.Errorf("%q has no first move", o.Title)
		}
		if o.Detail == "" {
			t.Errorf("%q says nothing about why it matters", o.Title)
		}
	}
}

// The spine, against a real model.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveArc -v
//
// Asserted: the shape is usable — a premise, and stages in an order somebody could play. What
// is NOT asserted is whether it is a GOOD story, which no assertion can reach; read the log.
//
// The one substantive check is that no stage carries a COUNT. A stage cites the objectives and
// threats that carry it and keeps no score of its own — that is the whole reason this table has
// no ladder — and a model asked for stages of a story will reach for "three of the five relics"
// if the prompt lets it.
func TestLiveArcHasNoCounters(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	in := LoreInput{
		NarrativeLang: "en",
		Name:          "The Drowned Ledger",
		Brief:         "A debt older than the harbour.",
		Notes: "The harbour town of Cassel runs on a ledger nobody has read in forty years. " +
			"The harbourmaster says it names every family that owes; the guild says it burned. " +
			"Kess's mother's name is supposed to be in it. The spring tides are the highest in " +
			"a generation and the undercrofts are already taking water.",
	}

	start := time.Now()
	lore, err := NewLoremaster(c).ReadArc(ctx, in)
	took := time.Since(start)
	if err != nil {
		t.Fatalf("ReadArc: %v", err)
	}
	t.Logf("%q (%.1fs)\n  %s", lore.Arc.Title, took.Seconds(), lore.Arc.Premise)
	for i, stage := range lore.Arc.Stages {
		t.Logf("  %d. %s\n     ends when: %s", i+1, stage.Intent, stage.EndsWhen)
	}

	if strings.TrimSpace(lore.Arc.Premise) == "" {
		t.Error("no premise: the spine says nothing about what is at stake")
	}
	if len(lore.Arc.Stages) < 2 {
		t.Errorf("%d stages — a shape needs more than one stretch", len(lore.Arc.Stages))
	}
	if len(lore.Arc.Stages) > MaxArcStages {
		t.Errorf("%d stages, over the cap of %d", len(lore.Arc.Stages), MaxArcStages)
	}
	// A stage keeps no score. The digits are the tell: "three of the five", "2 of 4", "half".
	for i, stage := range lore.Arc.Stages {
		for _, counter := range []string{" of the ", " of four", " of five", " of three", "half of"} {
			if strings.Contains(strings.ToLower(stage.Intent), counter) {
				t.Errorf("stage %d keeps its own score (%q): %q", i+1, counter, stage.Intent)
			}
		}
	}
}
