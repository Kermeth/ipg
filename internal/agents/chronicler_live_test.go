package agents

import (
	"context"
	"testing"
	"time"

	"ipg/internal/kobold"
	"ipg/internal/rules"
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

// preArraysChroniclerGrammar is ChroniclerGrammar as it stood before places, items and
// objectives were appended to the root rule (commit a9b1e58~1), together with the 700-token
// cap that went with it.
//
// It is duplicated here rather than referenced because its whole purpose is to be frozen: the
// question this test answers is what the three arrays cost, and a "before" that tracks the
// "after" cannot answer it.
const preArraysChroniclerGrammar = `root ::= "{\"title\":" prose ",\"summary\":" prose ",\"facts\":" facts ",\"episodes\":" episodes ",\"updates\":" updates "}"
facts    ::= "[" (fact ("," fact)*)? "]"
fact     ::= "{\"text\":" prose ",\"witnesses\":" names ",\"salience\":" sal "}"
episodes ::= "[" (episode ("," episode)*)? "]"
episode  ::= "{\"entity\":" name ",\"text\":" prose ",\"salience\":" sal "}"
updates  ::= "[" (update ("," update)*)? "]"
update   ::= "{\"entity\":" name ",\"disposition_delta\":" delta ",\"reason\":" prose ",\"short_term_goal\":" prose ",\"goal_status\":" status "}"
names    ::= "[" (name ("," name)*)? "]"
status   ::= "\"active\"" | "\"blocked\"" | "\"achieved\"" | "\"abandoned\""
delta    ::= "-2" | "-1" | "0" | "1" | "2"
sal      ::= "1" | "2" | "3" | "4" | "5"
name     ::= "\"" [a-zA-Z0-9 '-]* "\""
prose    ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`

// preArraysChroniclerSystem is chroniclerSystem as it stood beside that grammar. It has to be
// frozen too, and the first run of this test is why: driven by the CURRENT prompt, which asks
// for places, items and objectives, the old grammar has nowhere to put them and the model pads
// the keys it does have until it hits the cap — 2360 characters and 35s against 828 and 12s.
// That is not the cost of the arrays, it is the cost of asking for keys a grammar cannot emit,
// which is its own useful finding and a completely different measurement.
const preArraysChroniclerSystem = `You are the record-keeper of a tabletop roleplaying game. A scene has ended.

Extract what should be remembered. Be sparing: record what will still matter in ten sessions,
not everything that happened.

- "title": what to call this scene, at most six words. No punctuation at the end.
- "summary": two or three sentences covering the scene.
- "facts": things that are now true of the world. For each, list ONLY the characters who were
  present and actually saw or heard it. A character who was not there must not be listed.
- "episodes": what a specific character will personally remember, in their own terms.
- "updates": how a character's feelings or goals changed, if they did.

Salience is 1 for a detail and 5 for something that changes everything.
Only ever refer to characters by their exact name from the list given.

Reply with JSON only.`

// What the three proposal arrays actually cost the scene-end pass.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveChroniclerArrayCost -v
//
// The design note says outright that this was appended to a grammar that was already running
// and never timed, and that `items` is the array to drop if it regresses. This is the number
// that decides that. Both halves of each side are frozen — prompt, grammar and token cap —
// because those three moved together and measuring one against another side's prompt measures
// something else entirely.
//
// The second thing measured matters more than the first. Being LAST in the root rule, the
// arrays make truncation total rather than partial: an answer that runs out of budget has
// already emitted the title, the summary and every fact, and then loses all of them, because
// unterminated JSON does not parse. So every run is parsed, and a run that comes back without
// a title or a summary is a failure, not a slow result.
func TestLiveChroniclerArrayCost(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	// A scene with something for each of the three arrays to find: somewhere it happened, a
	// thing that changed hands, and a quest that moved. A fixture that gave them nothing to
	// say would measure the cheapest case and report it as the cost.
	in := ChronicleInput{
		NarrativeLang: "en",
		PlayerName:    "Aria",
		Present:       []string{"Torvin", "Barkeep"},
		KnownPlaces:   []string{"Hollowfield"},
		Objectives:    []OpenObjective{{ID: "obj_1", Title: "Find Torvin's brother", Progress: 1}},
		Transcript: []Exchange{
			{Role: "player", Content: "I push into the Drowned Crow and find Torvin at the back table."},
			{Role: "npc", Content: "Nothing good comes out of that hole. My brother went in and didn't come back."},
			{Role: "player", Content: "I tell him I'll find his brother."},
			{Role: "npc", Content: "Then you're a fool. But you're my kind of fool. Take this lantern."},
			{Role: "narrator", Content: "Torvin presses a battered brass lantern into her hands, his grip lingering."},
			{Role: "player", Content: "I walk down to the mine mouth and look in."},
			{Role: "narrator", Content: "The Blackrun shaft breathes cold air at her. Somewhere below, water is moving."},
		},
	}
	user := renderTranscript(in.Transcript)

	// The "before" prompt is the frozen one with the current prompt's context sections still
	// appended, because KnownPlaces and Objectives are how the CURRENT pass is fed and the
	// old one simply had no such fields. join() drops the empty ones either way.
	beforeSystem := join(preArraysChroniclerSystem,
		section("Characters", "Aria (the player), Torvin, Barkeep"),
		languageDirective(in.NarrativeLang))
	afterSystem := (&Chronicler{}).systemPrompt(in)

	run := func(system, grammar string, maxTokens int) (time.Duration, string) {
		start := time.Now()
		out, err := c.Chat(ctx, kobold.ChatRequest{
			Messages: []kobold.Message{
				{Role: kobold.RoleSystem, Content: system},
				{Role: kobold.RoleUser, Content: user},
			},
			MaxTokens: maxTokens, Temperature: 0.2, Grammar: grammar,
		})
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		return time.Since(start), out
	}

	const runs = 3
	var before, after time.Duration
	for i := range runs {
		d, out := run(beforeSystem, preArraysChroniclerGrammar, 700)
		before += d
		t.Logf("before  run %d  %8v  %4d chars", i, d.Round(time.Millisecond), len(out))

		d, out = run(afterSystem, BuildChroniclerGrammar(rules.PlaceConditionSlugs(), false), 980)
		after += d
		ch, err := parseChronicle(out, in)
		if err != nil {
			t.Errorf("after run %d did not parse, which is the total-loss failure this "+
				"grammar's shape risks: %v\n%s", i, err, out)
			continue
		}
		t.Logf("after   run %d  %8v  %4d chars  title=%q places=%v items=%d objectives=%d",
			i, d.Round(time.Millisecond), len(out), ch.Title, ch.Places, len(ch.Items), len(ch.Objectives))
		// The point of the whole defence: the cheap keys must survive the expensive ones.
		if ch.Title == "" || ch.Summary == "" {
			t.Errorf("after run %d lost the title or the summary to the arrays:\n%s", i, out)
		}
	}

	b, a := before/runs, after/runs
	t.Logf("MEAN over %d runs: before %v, after %v (%+v, %+.0f%%)",
		runs, b.Round(time.Millisecond), a.Round(time.Millisecond),
		(a - b).Round(time.Millisecond), float64(a-b)/float64(b)*100)
}
