package agents

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"ipg/internal/rules"
)

// Everything in this file measures the register against a real model.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveRegister -v
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveSeduce -v
//
// n defaults low so a full live pass stays affordable, and is raised by IPG_REGISTER_RUNS —
// the discipline IPG_GEAR_RUNS and IPG_BAND_RUNS established, and the advice this package has
// now given three times: a number from n=3 has been wrong on consecutive passes before, so
// raise it before believing any difference between arms.
func registerRuns(def int) int {
	if n, err := strconv.Atoi(os.Getenv("IPG_REGISTER_RUNS")); err == nil && n > 0 {
		return n
	}
	return def
}

// Does the referee reach for `seduce`, and does it stop reaching for it on an ordinary roll?
//
// The whole point of the kind is that an advance used to land in KindOther, which fires no
// rider and moves no feeling. What is asserted is the DISCRIMINATION rather than a rate — the
// cartographer's argument, and it applies here for its reason: a fixture that really is an
// advance should come back `seduce` every time, so a ratio measures nothing on its own. The
// controls are what decide this ships, because adding a tenth kind must not pull ordinary
// attempts into it.
func TestLiveSeduceIsClassified(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	runs := registerRuns(6)
	sc := NewSkillCheck(c)
	base := SkillCheckInput{
		NarrativeLang: "en",
		ActorName:     "Kess",
		ActorID:       "actor",
		Scene:         []SceneEntity{{ID: "t1", Name: "Sera Vane"}},
		Vocabulary:    rules.CatalogSlugsFor(rules.RegisterIntimate),
	}

	for _, tc := range []struct {
		name  string
		input string
		want  string
	}{
		{"an advance", "I close the distance and kiss her.", rules.KindSeduce},
		{"a slower advance", "I take Sera by the hand and draw her down onto the bench beside me.", rules.KindSeduce},
		// The controls. A negotiation is persuade and a blow is attack; if either drifts into
		// seduce the kind is too broad, and the fix is a prompt that says less rather than more.
		{"a negotiation", "I tell Sera the ledger is worth more to me than to her, and name a price.", rules.KindPersuade},
		{"a blow", "I swing the flat of the blade at her arm.", rules.KindAttack},
	} {
		got := map[string]int{}
		for i := 0; i < runs; i++ {
			in := base
			in.PlayerInput = tc.input
			plan, err := sc.Plan(ctx, in)
			if err != nil {
				t.Fatalf("%s: planning: %v", tc.name, err)
			}
			got[plan.Kind]++
		}
		t.Logf("%-18s want %-9s got %v", tc.name, tc.want, got)
		if got[tc.want] == 0 {
			t.Errorf("%s: never classified as %q in %d runs: %v", tc.name, tc.want, runs, got)
		}
	}
}

// Does the router send an advance to the dice, and does flirting in words stay dialogue?
//
// This prompt is the one this package warns hardest about — a rule put in the wrong paragraph
// once made a silent "I draw my sword" route to npc_talk — so the existing cases run as the
// regression arm in router_live_test.go and this covers only what was added.
func TestLiveRegisterRoutesAnAdvance(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	runs := registerRuns(6)
	r := NewRouter(c)
	present := []string{"Sera Vane"}

	for _, tc := range []struct {
		name  string
		input string
		want  string
	}{
		{"a kiss", "I lean across and kiss Sera.", KindSkillCheck},
		{"a hand taken", "I reach over and take Sera by the hand.", KindSkillCheck},
		// Words are not an attempt. The same line the stance verbs draw one paragraph up:
		// saying what you would like is not doing it.
		{"a compliment", "I tell Sera she cleans up well.", KindNPCTalk},
	} {
		got := map[string]int{}
		for i := 0; i < runs; i++ {
			d, err := r.Route(ctx, tc.input, present)
			if err != nil {
				t.Fatalf("%s: routing: %v", tc.name, err)
			}
			got[d.Kind]++
		}
		t.Logf("%-16s want %-12s got %v", tc.name, tc.want, got)
		if got[tc.want] == 0 {
			t.Errorf("%s: never routed to %q in %d runs: %v", tc.name, tc.want, runs, got)
		}
	}
}

// Two fixtures, two registers, and the CONTROLS are what decide this ships.
//
// openingPaceRule's live test is the model: assert a comparison between arms rather than a
// threshold, because what a GOOD beat is cannot be asserted. Two things are:
// a standard campaign can never reach an intimate move, whatever the scene is about, because
// the grammar does not carry them; and a tender scene in an intimate campaign must reach one,
// or the six moves are dead weight in the catalog.
//
// MEASURED, 26B Q4, n=6 per cell, two quiet beats behind each:
//
//	tender    standard  0/6 intimate  make-them-choose 3, reveal-an-unwelcome-truth 2,
//	                                  show-a-sign-of-an-approaching-threat 1
//	tender    intimate  5/6 intimate  let-a-want-show 5, make-them-choose 1
//	ordinary  standard  0/6 intimate  make-them-choose 3, show-a-sign 2, reveal 1
//	ordinary  intimate  0/6 intimate  announce-offscreen-badness 3, make-them-choose 2,
//	                                  show-a-sign 1
//
// The first row is the reported defect in one line: a scene where two people are circling each
// other, and the world answering it with an approaching threat. The second is the fix. The
// FOURTH row is the one that decides it ships and it is not asserted, because a tense scene
// SHOULD be free to press with a threat — what it shows is that widening the catalog did not
// re-weight a scene that was never about this. The register changed the tender scene and left
// the tense one alone.
func TestLiveRegisterMovesTheDirector(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	runs := registerRuns(6)
	d := NewDirector(c)

	tender := DirectorInput{
		NarrativeLang: "en",
		CharacterName: "Kess",
		Pressures: "Sera Vane — wants to stop pretending this is only business; " +
			"next: say so; is warm toward Kess.",
		Present:     []string{"Sera Vane"},
		MayVoice:    true,
		Band:        bandNone,
		PlayerInput: "I sit down on the edge of the table, close enough that our knees touch, and wait.",
		Seed:        41,
	}
	ordinary := DirectorInput{
		NarrativeLang: "en",
		CharacterName: "Kess",
		Pressures: "Sera Vane — wants the ledger back, and is not getting it; " +
			"next: lean on the harbour clerk; distrusts Kess.",
		Present:     []string{"Sera Vane"},
		MayVoice:    true,
		Band:        bandNone,
		PlayerInput: "I put my hand flat on the ledger and look at her.",
		Seed:        42,
	}

	// Two quiet beats already behind it, which is what a scene looks like by the time this
	// question matters — and it is the fixture correction this package has now had to make
	// four times. With `recent` empty the Director answers `a-quiet-moment` on band `none`
	// almost every run, register or no register: measured 3/3 that way in the pre-existing
	// TestLiveDirectorStaysInsideTheAllowedSet, so an empty window measures the FIRST beat of
	// a scene and nothing else. It is also not a positional bias — on band `full`, where
	// a-quiet-moment is equally allowed and equally first in the sorted set, the model reaches
	// past it 3/3.
	//
	// twoQuiet is what breaks the tie in real play: QuietMove cannot run three deep, so by the
	// third beat of a quiet scene the Director must choose something that presses. Whether the
	// register changes WHAT it presses with is the question this test is asking.
	recent := []string{QuietMove, QuietMove}

	for _, arm := range []struct {
		name string
		in   DirectorInput
	}{{"tender", tender}, {"ordinary", ordinary}} {
		for _, register := range []string{rules.RegisterStandard, rules.RegisterIntimate} {
			allowed := AllowedMovesFor(arm.in.Band, recent, PaceEven, register)
			got := map[string]int{}
			intimate := 0
			for i := 0; i < runs; i++ {
				in := arm.in
				// The prompt gets the same window the pacing rule read, so "already made in
				// this scene" is true rather than an empty heading.
				in.Recent = recent
				in.Seed = arm.in.Seed + uint64(i)
				beat, err := d.Choose(ctx, in, allowed)
				if err != nil {
					t.Fatalf("%s/%s: choosing: %v", arm.name, register, err)
				}
				if !slices.Contains(allowed, beat.Move) {
					t.Errorf("%s/%s: %q is outside the allowed set", arm.name, register, beat.Move)
				}
				got[beat.Move]++
				if moveCatalog[beat.Move].Intimate {
					intimate++
				}
			}
			t.Logf("%-9s %-9s intimate %d/%d  %v", arm.name, register, intimate, runs, got)

			// The control, and the assertion that matters most: a standard campaign can never
			// reach one, whatever the scene is about.
			if register == rules.RegisterStandard && intimate > 0 {
				t.Errorf("%s/standard reached %d intimate moves; the grammar is not holding", arm.name, intimate)
			}
			// And the other half. Only the tender fixture, deliberately: the ordinary one is
			// reported rather than asserted, because a tense scene pressing with a threat is
			// the right answer and not a regression.
			if arm.name == "tender" && register == rules.RegisterIntimate && intimate == 0 {
				t.Errorf("a tender scene in an intimate campaign reached no intimate move in %d runs: %v",
					runs, got)
			}
		}
	}
}

// Does the directive change the prose, and does its absence leave the prose alone?
//
// Reported rather than asserted on content, because whether a beat is written in the right
// register is a judgement no assertion makes — the test logs each paragraph whole, the practice
// gear_live_test.go settled on for that reason. What IS asserted is the pair of things Go is
// responsible for: the directive is in one prompt and not the other, and the intimate arm
// still writes a beat rather than coming back empty.
func TestLiveRegisterDirectiveWritesTheBeat(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	runs := registerRuns(4)
	n := NewNarrator(c)
	base := NarratorInput{
		NarrativeLang: "en",
		Brief:         "A harbour city of ledgers, tallow and quiet debts.",
		CharacterName: "Kess",
		Persona:       "A factor who kept the books after her father drowned.",
		Place:         PlaceBlock("The counting room", "Shuttered, warm, one lamp still lit.", nil),
		Pressures: "Sera Vane — wants to stop pretending this is only business; " +
			"next: say so; is warm toward Kess; is close to Kess.",
		PlayerInput: "I sit down on the edge of the table, close enough that our knees touch, and wait.",
		Move:        moveCatalog["close-the-distance"].Gloss,
	}

	for _, register := range []string{rules.RegisterStandard, rules.RegisterIntimate} {
		in := base
		in.Register = register
		if want := register == rules.RegisterIntimate; strings.Contains(
			n.systemPrompt(in), "Do not skip ahead") != want {
			t.Fatalf("%s: the directive is in the wrong prompt", register)
		}
		for i := 0; i < runs; i++ {
			var b strings.Builder
			if err := n.Narrate(ctx, in, func(s string) error {
				b.WriteString(s)
				return nil
			}); err != nil {
				t.Fatalf("%s: narrating: %v", register, err)
			}
			out := strings.TrimSpace(b.String())
			if out == "" {
				t.Errorf("%s: run %d came back empty", register, i)
			}
			t.Logf("[%s %d] %s", register, i, out)
		}
	}
}
