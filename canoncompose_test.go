package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

func newCanonService(t *testing.T) (*CanonService, *store.Store, context.Context) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return NewCanonService(st, NewSettingsService(st), newModelQueues()), st, context.Background()
}

func TestComposeWorldRefusesEmptyNotes(t *testing.T) {
	s, st, ctx := newCanonService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	for _, notes := range []string{"", "  \n "} {
		_, err := s.ComposeWorld(ctx, ComposeWorldInput{CampaignID: c.ID, Notes: notes})
		if apperr.CodeOf(err) != apperr.CodeInvalidInput {
			t.Errorf("ComposeWorld(%q) = %v, want ERR_INVALID_INPUT", notes, err)
		}
	}
}

func TestComposeWorldReportsNoModelAsData(t *testing.T) {
	s, st, ctx := newCanonService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ComposeWorld(ctx, ComposeWorldInput{
		CampaignID: c.ID, Notes: "Magic is chaotic.",
	})
	if err != nil {
		t.Fatalf("ComposeWorld threw for a missing model: %v", err)
	}
	if got.ErrorCode != apperr.CodeNoModel {
		t.Errorf("errorCode = %q, want %q", got.ErrorCode, apperr.CodeNoModel)
	}
}

func TestWorldNotesRoundTrip(t *testing.T) {
	s, st, ctx := newCanonService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "C", CharacterName: "Trancos", Brief: "A kingdom rots.",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SaveWorldNotes(ctx, c.ID, "  The king has been dead nine years.  "); err != nil {
		t.Fatal(err)
	}
	got, err := s.WorldNotes(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != "The king has been dead nine years." {
		t.Errorf("notes = %q", got)
	}

	// The brief is a different thing and must be untouched: it goes into every prompt, and
	// the notes go into none.
	reloaded, err := st.Campaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Brief != "A kingdom rots." {
		t.Errorf("brief = %q, want it left alone", reloaded.Brief)
	}
}

func TestWorldNotesTrimmedToTheCap(t *testing.T) {
	long := strings.Repeat("ñ", store.MaxWorldNotes+200)
	got := store.TrimWorldNotes(long)
	if n := len([]rune(got)); n != store.MaxWorldNotes {
		t.Errorf("kept %d runes, want %d", n, store.MaxWorldNotes)
	}
	if strings.ContainsRune(got, '�') {
		t.Error("notes were cut mid-rune on the way to the model")
	}
}

// Accepting is a real write, and it is re-validated here rather than trusted from the panel:
// these rows carry arithmetic that applies to every matching roll from now on.
func TestAcceptCanonCreatesRulesAndFactions(t *testing.T) {
	s, st, ctx := newCanonService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	kind := rules.ActionKinds()[0]

	view, err := s.AcceptCanon(ctx, AcceptCanonInput{
		CampaignID: c.ID,
		Rules: []RuleProposal{
			{Kind: "premise", Text: "The crown is absent.", Weight: 5},
			{Kind: "law", Text: "Magic is chaotic.", Weight: 4, Rider: &rules.Rider{
				When:  rules.Predicate{ActionKind: []string{kind}},
				Apply: []rules.Tag{{Slug: "chaotic", Label: "chaotic", Polarity: -1}},
			}},
			// Refused rather than created: an unknown kind is not canon.
			{Kind: "prophecy", Text: "This should not appear.", Weight: 3},
			{Kind: "tone", Text: "   ", Weight: 3},
		},
		Factions: []FactionProposal{
			{Name: "The Ashen Circle", Summary: "Money-lenders.", Ideology: "A debt is ownership.",
				LongTermGoal: "Hold every guild's paper", Tenets: []string{"Never forgive a debt", ""}},
			{Name: "unknown", Summary: "should be refused"},
		},
	})
	if err != nil {
		t.Fatalf("AcceptCanon: %v", err)
	}

	if len(view.Rules) != 2 {
		t.Fatalf("rules = %d, want 2 (the unknown kind and the blank refused)", len(view.Rules))
	}
	var withRider int
	for _, r := range view.Rules {
		if r.Text == "This should not appear." {
			t.Error("an unknown rule kind was created")
		}
		if !r.Active {
			t.Errorf("%q was created inactive", r.Text)
		}
		if r.Rider != nil {
			withRider++
			if len(r.Rider.Apply) != 1 || r.Rider.Apply[0].Polarity != -1 {
				t.Errorf("the rider did not survive the round trip: %+v", r.Rider)
			}
		}
	}
	if withRider != 1 {
		t.Errorf("%d rules carry a rider, want 1", withRider)
	}

	if len(view.Factions) != 1 {
		t.Fatalf("factions = %d, want the placeholder name refused", len(view.Factions))
	}
	f := view.Factions[0]
	if f.Name != "The Ashen Circle" {
		t.Errorf("name = %q", f.Name)
	}
	// Standing is AUTHORED and reaches the dice verbatim rather than banded to ±1 like a
	// disposition, so a model must never set it.
	if f.Standing != 0 {
		t.Errorf("standing = %d, want 0 — its size is the player's statement to make", f.Standing)
	}
	if len(f.Tenets) != 1 || f.Tenets[0].Text != "Never forgive a debt" {
		t.Errorf("tenets = %+v", f.Tenets)
	}
}

// The store refuses a rider that could never fire, and refusing the whole row over it would
// lose a true sentence about the world. The prose is retried on its own.
func TestAcceptCanonKeepsTheRuleWhenTheRiderIsRefused(t *testing.T) {
	s, st, ctx := newCanonService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	view, err := s.AcceptCanon(ctx, AcceptCanonInput{
		CampaignID: c.ID,
		Rules: []RuleProposal{{
			Kind: "law", Text: "The dead stay dead.", Weight: 4,
			// No conditions and no effects: the store rejects this outright.
			Rider: &rules.Rider{},
		}},
	})
	if err != nil {
		t.Fatalf("AcceptCanon: %v", err)
	}
	if len(view.Rules) != 1 {
		t.Fatalf("rules = %d, want the prose kept", len(view.Rules))
	}
	if view.Rules[0].Text != "The dead stay dead." {
		t.Errorf("text = %q", view.Rules[0].Text)
	}
	if view.Rules[0].Rider != nil {
		t.Errorf("an unfireable rider was stored: %+v", view.Rules[0].Rider)
	}
}

// Weight orders prompt injection, and anything outside 1..5 makes that ordering meaningless.
// The store refuses it, so clamping here is what stops a whole batch failing on one number.
func TestAcceptCanonClampsWeight(t *testing.T) {
	s, st, ctx := newCanonService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.AcceptCanon(ctx, AcceptCanonInput{
		CampaignID: c.ID,
		Rules: []RuleProposal{
			{Kind: "tone", Text: "Too heavy.", Weight: 99},
			{Kind: "tone", Text: "Too light.", Weight: 0},
		},
	})
	if err != nil {
		t.Fatalf("AcceptCanon: %v", err)
	}
	for _, r := range view.Rules {
		if r.Weight < 1 || r.Weight > 5 {
			t.Errorf("%q has weight %d", r.Text, r.Weight)
		}
	}
}

func TestAcceptCanonRefusesAnUnknownCampaign(t *testing.T) {
	s, _, ctx := newCanonService(t)
	if _, err := s.AcceptCanon(ctx, AcceptCanonInput{CampaignID: "cmp_nope"}); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("AcceptCanon on a missing campaign = %v, want ERR_NOT_FOUND", err)
	}
}

// An objective is the one thing this pass proposes that is not canon: it is written to
// objectives, owned by the player, active and at nothing — whatever the notes it came from say
// about the world.
func TestAcceptCanonCreatesObjectivesOwnedByThePlayer(t *testing.T) {
	s, st, ctx := newCanonService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.AcceptCanon(ctx, AcceptCanonInput{
		CampaignID: c.ID,
		Objectives: []ObjectiveProposal{
			{Title: "Recover the drowned ledger", Detail: "The audit lands at midwinter.",
				NextStep: "Ask the harbourmaster who dived last"},
			// Re-validated here rather than trusted from the panel: a title that reached a
			// checkbox is not thereby a title that may be written.
			{Title: "a thing that somebody, somewhere, might conceivably want to do", Detail: "x"},
			{Title: "   ", Detail: "y"},
		},
	}); err != nil {
		t.Fatalf("AcceptCanon: %v", err)
	}

	got, err := st.Objectives(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("objectives = %+v, want the description and the blank refused", got)
	}
	o := got[0]
	if o.Title != "Recover the drowned ledger" {
		t.Errorf("title = %q", o.Title)
	}
	if o.NextStep != "Ask the harbourmaster who dived last" {
		t.Errorf("next step = %q", o.NextStep)
	}
	if o.Progress != store.ProgressMin {
		t.Errorf("progress = %d, want a fresh objective at nothing", o.Progress)
	}
	if !o.Open() {
		t.Errorf("status = %q, want open", o.Status)
	}
	if o.OwnerID != pc.ID {
		t.Errorf("owner = %q, want the player character", o.OwnerID)
	}
}

// Ticking no objectives must not cost a lookup of a player character that may not be there,
// and must not fail the rules and factions that were ticked.
func TestAcceptCanonWithNoObjectivesTouchesNothing(t *testing.T) {
	s, st, ctx := newCanonService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptCanon(ctx, AcceptCanonInput{
		CampaignID: c.ID,
		Rules:      []RuleProposal{{Kind: "premise", Text: "The crown is absent.", Weight: 5}},
	}); err != nil {
		t.Fatalf("AcceptCanon: %v", err)
	}
	got, err := st.Objectives(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("objectives = %+v, want none", got)
	}
}
