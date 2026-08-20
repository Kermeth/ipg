package agents

import (
	"context"
	"testing"
	"time"
)

// Live extraction. Skipped unless IPG_KOBOLD_URL is set.
//
// This is the riskiest agent in the design: it rewrites world state with nobody watching, so
// what matters here is not just that it produces something, but that everything it produces
// survives validation.
func TestLiveChroniclerExtractsAScene(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	in := ChronicleInput{
		NarrativeLang: "en",
		Canon:         "- [tone] Grim and folkloric",
		PlayerName:    "Aria",
		Present:       []string{"Torvin", "Barkeep"},
		Transcript: []Exchange{
			{Role: "player", Content: "I ask Torvin about the mine."},
			{Role: "npc", Content: "Nothing good comes out of that hole. My brother went in and didn't come back."},
			{Role: "player", Content: "I tell him I'll find his brother."},
			{Role: "npc", Content: "Then you're a fool. But you're my kind of fool. Take this lantern."},
			{Role: "narrator", Content: "Torvin presses a battered brass lantern into her hands, his grip lingering."},
		},
	}

	start := time.Now()
	ch, err := NewChronicler(c).Extract(ctx, in)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	t.Logf("extracted in %v", time.Since(start))
	t.Logf("summary: %s", ch.Summary)
	for _, f := range ch.Facts {
		t.Logf("fact (salience %d, witnesses %v): %s", f.Salience, f.Witnesses, f.Text)
	}
	for _, e := range ch.Episodes {
		t.Logf("episode for %s (salience %d): %s", e.Entity, e.Salience, e.Text)
	}
	for _, u := range ch.Updates {
		t.Logf("update %s: disposition %+d, goal %q (%s) — %s",
			u.Entity, u.DispositionDelta, u.ShortTermGoal, u.GoalStatus, u.Reason)
	}
	for _, r := range ch.Rejected {
		t.Logf("REJECTED: %s", r)
	}

	if ch.Summary == "" {
		t.Error("no summary produced for a scene that clearly had one")
	}
	if len(ch.Facts) == 0 && len(ch.Episodes) == 0 {
		t.Error("nothing was remembered from a scene with a gift and a promise in it")
	}

	// Everything surviving validation must be usable, and must only name real characters.
	known := in.knownNames()
	for _, f := range ch.Facts {
		for _, w := range f.Witnesses {
			if _, ok := known[lower(w)]; !ok {
				t.Errorf("invented witness survived validation: %q", w)
			}
		}
		if f.Salience < 1 || f.Salience > 5 {
			t.Errorf("salience out of range: %d", f.Salience)
		}
	}
	for _, u := range ch.Updates {
		if u.DispositionDelta < -2 || u.DispositionDelta > 2 {
			t.Errorf("disposition delta escaped its cap: %d", u.DispositionDelta)
		}
	}
}

func lower(s string) string {
	b := []rune(s)
	for i, r := range b {
		if r >= 'A' && r <= 'Z' {
			b[i] = r + 32
		}
	}
	return string(b)
}

// The plot checker must be conservative: a false alarm costs the player more than a miss.
func TestLivePlotCheckIsConservative(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	rules := []CanonRule{
		{ID: "rul_dead", Text: "The dead never return. Resurrection is impossible in this world."},
		{ID: "rul_magic", Text: "Magic is chaotic and always costs the caster something"},
	}
	p := NewPlotCheck(c)

	// An ordinary scene must not be flagged.
	quiet := p.Check(ctx, PlotCheckInput{
		NarrativeLang: "en", Rules: rules,
		Summary:  "Aria bought a lantern from the smith.",
		NewFacts: []string{"Aria owns a brass lantern", "Torvin's brother is missing in the mine"},
	})
	t.Logf("ordinary scene flagged %d problems: %+v", len(quiet), quiet)
	if len(quiet) > 0 {
		t.Errorf("a false alarm on an ordinary scene: %+v", quiet)
	}

	// A direct contradiction should be caught, and must cite the rule.
	blatant := p.Check(ctx, PlotCheckInput{
		NarrativeLang: "en", Rules: rules,
		Summary:  "The dead miller walked back into the tavern.",
		NewFacts: []string{"The miller returned from the dead and is alive again", "The miller is speaking to Aria"},
	})
	t.Logf("contradiction flagged %d problems: %+v", len(blatant), blatant)
	for _, pr := range blatant {
		if pr.Rule == "" {
			t.Error("a problem survived without citing a rule")
		}
	}
}
