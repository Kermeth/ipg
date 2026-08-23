package agents

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The new-campaign form drafted from its own notes, against a real model.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LivePremise -v
//
// Two things are asserted and one is reported. Asserted: the four fields come back usable and
// survive their validators, and — the load-bearing one — the brief is not a paragraph. It is
// injected into EVERY prompt for the rest of the campaign, so a model that answers with a
// summary of the notes instead of a premise makes every turn in that campaign more expensive
// and less pointed, permanently, from a field the author skimmed once. Reported: what it
// actually wrote, because whether a title is a GOOD title is a judgement no assertion can make.
func TestLivePremiseDraftsAUsableForm(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	in := PremiseInput{
		NarrativeLang: "en",
		WorldNotes: "The kingdom is rotting from the capital outward. The crown stopped paying " +
			"the levy two winters ago, so the roads between towns are held by whoever got there " +
			"first — mostly the guilds, sometimes worse. Nobody says the word rebellion out loud " +
			"yet. The harbour guild in the capital keeps the only honest ledger left and half the " +
			"court wants it burned.",
		CharacterNotes: "Kess Varr. A sellsword who took guild money to cover her brother's debt " +
			"and has been working it off ever since. Good with a blade, worse with people. She " +
			"wants out from under the debt and will not admit that she also wants the brother back.",
	}

	for run := range 3 {
		start := time.Now()
		got, err := NewPremiser(c).Draft(ctx, in)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		t.Logf("run %d (%v, repaired=%v)\n  name:      %q\n  character: %q\n  brief:     %q\n  persona:   %q\n  raw:       %s",
			run, time.Since(start).Round(time.Millisecond), got.Repaired,
			got.Name, got.CharacterName, got.Brief, got.Persona, got.Raw)

		// The name survived ProposedCampaignName. An empty one here means the model wrote a
		// sentence where a title goes, which the validator then refused — correct behaviour,
		// and a form that opens with a blank title box every time is still a broken feature.
		if got.Name == "" {
			t.Errorf("run %d: no usable campaign name", run)
		}
		// The notes name her outright, so this is a floor rather than a nicety: a model that
		// cannot pull a name off "Kess Varr." is not filing these notes at all.
		if got.CharacterName != "Kess Varr" {
			t.Errorf("run %d: character name = %q, want %q", run, got.CharacterName, "Kess Varr")
		}
		if got.Brief == "" || got.Persona == "" {
			t.Errorf("run %d: brief or persona came back empty", run)
		}

		// The one that matters. Every prompt in the campaign carries this.
		if n := len(strings.Fields(got.Brief)); n > 60 {
			t.Errorf("run %d: the brief is %d words — it is injected into every prompt for the "+
				"life of the campaign, so this is a permanent cost: %q", run, n, got.Brief)
		}
		// And it is about the world, not about the player. A brief that opens on the player
		// character duplicates the persona and crowds out the premise.
		if strings.HasPrefix(got.Brief, "Kess") {
			t.Errorf("run %d: the brief is about the player rather than the world: %q", run, got.Brief)
		}
	}
}

// Half a form is the common case: somebody with a setting in mind and no character yet, or the
// reverse. Neither may be invented, because an invented field reads as authored and this one is
// one click from being saved.
func TestLivePremiseLeavesTheMissingHalfAlone(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	worldOnly, err := NewPremiser(c).Draft(ctx, PremiseInput{
		NarrativeLang: "en",
		WorldNotes: "A drowned city where the old quarter floods twice a day and the guilds " +
			"charge for the bridges. Nobody has seen the magistrate in a year.",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("world only: name=%q brief=%q character=%q persona=%q\n  raw: %s",
		worldOnly.Name, worldOnly.Brief, worldOnly.CharacterName, worldOnly.Persona, worldOnly.Raw)
	if worldOnly.Name == "" || worldOnly.Brief == "" {
		t.Error("the half that WAS written did not come back")
	}
	if worldOnly.CharacterName != "" {
		t.Errorf("a character was invented from notes that never mentioned one: %q", worldOnly.CharacterName)
	}

	charOnly, err := NewPremiser(c).Draft(ctx, PremiseInput{
		NarrativeLang: "en",
		CharacterNotes: "Torvin, a greying smith working off a debt he did not sign for. " +
			"He wants his family's forge back out of guild hands.",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("character only: name=%q brief=%q persona=%q\n  raw: %s",
		charOnly.Name, charOnly.Brief, charOnly.Persona, charOnly.Raw)
	if charOnly.CharacterName != "Torvin" {
		t.Errorf("character name = %q, want Torvin", charOnly.CharacterName)
	}
	// The world half is allowed here — the prompt asks for a short title and brief from what
	// the character's notes imply — so this is reported rather than asserted. A campaign with
	// no name at all would still be a worse outcome than a thin one.
	if charOnly.Name == "" {
		t.Log("no campaign name from character notes alone; the author types one")
	}
}

// Nothing written, nothing called. The guard is in the agent as well as the service because
// this is the cheapest possible refusal and a wasted generation on a sequential server is a
// wasted five seconds of somebody's attention.
func TestLivePremiseRefusesAnEmptyForm(t *testing.T) {
	c := liveClient(t)
	if _, err := NewPremiser(c).Draft(context.Background(), PremiseInput{NarrativeLang: "en"}); err == nil {
		t.Error("an empty form reached the model")
	}
}
