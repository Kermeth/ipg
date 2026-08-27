package main

import (
	"context"
	"testing"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/store"
)

func aReview(t *testing.T) (*ProposalService, *SessionService, *store.Store, context.Context, store.Campaign, store.Character) {
	t.Helper()
	play, st, ctx := newSessionService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	return NewProposalService(st), play, st, ctx, c, pc
}

// The spine's promise, end to end: the chronicler writes proposals, and only a player turns
// one into a row. Nothing the chronicler said creates anything by itself.
func TestTheChroniclerProposesAndOnlyAPlayerCreates(t *testing.T) {
	proposals, play, st, ctx, c, pc := aReview(t)
	if _, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt."); err != nil {
		t.Fatal(err)
	}

	raw := `{"title":"The hatch","summary":"They went down.","facts":[],"episodes":[],"updates":[],
	 "places":[{"name":"The Cellar","description":"Cold and low.","conditions":["pitch-dark"]}],
	 "items":[{"holder":"Torvin","item":"a rusted iron key","lost":false}],
	 "objectives":[]}`
	ch, err := agents.ParseChronicle(raw, agents.ChronicleInput{
		PlayerName: pc.Name, Present: []string{"Torvin"},
	})
	if err != nil {
		t.Fatal(err)
	}

	applied := play.proposeFromChronicle(ctx, c.ID, c, ch)
	if len(applied) != 2 {
		t.Fatalf("applied = %+v", applied)
	}

	// Nothing real exists yet, which is the whole point.
	if places, _ := st.Places(ctx, c.ID); len(places) != 0 {
		t.Errorf("the chronicler created a place: %+v", places)
	}
	if items, _ := st.Items(ctx, c.ID, pc.ID); len(items) != 0 {
		t.Errorf("the chronicler created an item: %+v", items)
	}

	view, err := proposals.View(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Pending) != 2 {
		t.Fatalf("pending = %+v", view.Pending)
	}

	for _, p := range view.Pending {
		if err := proposals.Accept(ctx, AcceptProposal{CampaignID: c.ID, ID: p.ID}); err != nil {
			t.Fatalf("accepting %s: %v", p.Kind, err)
		}
	}

	places, _ := st.Places(ctx, c.ID)
	if len(places) != 1 || places[0].Name != "The Cellar" {
		t.Errorf("places = %+v", places)
	}
	// Ephemeral: the story invented it and nothing has committed to keeping it. Editing it in
	// the Places tab is what promotes it, exactly as with a walk-on.
	if !places[0].Ephemeral {
		t.Error("an invented place was kept as though it had been authored")
	}

	npcs, _ := st.NPCs(ctx, c.ID)
	held, _ := st.Items(ctx, c.ID, npcs[0].ID)
	if len(held) != 1 || held[0].Name != "a rusted iron key" {
		t.Fatalf("items = %+v", held)
	}
	// No grant. A model that decides an item is worth +1 has decided the difficulty of every
	// future roll, so the mechanical half is left for the player.
	if held[0].GrantsSlug != "" {
		t.Errorf("an accepted item arrived with a modifier: %q", held[0].GrantsSlug)
	}

	// And nothing is waiting twice.
	view, _ = proposals.View(ctx, c.ID)
	if len(view.Pending) != 0 {
		t.Errorf("still pending after accepting: %+v", view.Pending)
	}
}

// The review is EDITABLE, and an editable review whose edits skip validation is a validator
// with a hole in it.
func TestAnEditedProposalIsStillValidated(t *testing.T) {
	proposals, play, st, ctx, c, pc := aReview(t)

	ch, err := agents.ParseChronicle(
		`{"title":"x","summary":"x","facts":[],"episodes":[],"updates":[],
		  "places":[{"name":"The Celler","description":"","conditions":[]}],"items":[],"objectives":[]}`,
		agents.ChronicleInput{PlayerName: pc.Name})
	if err != nil {
		t.Fatal(err)
	}
	play.proposeFromChronicle(ctx, c.ID, c, ch)

	view, _ := proposals.View(ctx, c.ID)
	if len(view.Pending) != 1 {
		t.Fatalf("pending = %+v", view.Pending)
	}
	id := view.Pending[0].ID

	// A correction the player made, which is what the panel is for.
	if err := proposals.Accept(ctx, AcceptProposal{CampaignID: c.ID, ID: id, Name: "The Cellar"}); err != nil {
		t.Fatal(err)
	}
	places, _ := st.Places(ctx, c.ID)
	if len(places) != 1 || places[0].Name != "The Cellar" {
		t.Errorf("places = %+v", places)
	}
}

// Accepting twice would create the tavern twice. The row is written first and the proposal
// resolved second, so a failed write leaves the suggestion in the review rather than losing it.
func TestAProposalCannotBeAcceptedTwice(t *testing.T) {
	proposals, play, _, ctx, c, pc := aReview(t)

	ch, _ := agents.ParseChronicle(
		`{"title":"x","summary":"x","facts":[],"episodes":[],"updates":[],
		  "places":[{"name":"The Cellar","description":"Cold and low.","conditions":["pitch-dark"]}],"items":[],"objectives":[]}`,
		agents.ChronicleInput{PlayerName: pc.Name})
	play.proposeFromChronicle(ctx, c.ID, c, ch)

	view, _ := proposals.View(ctx, c.ID)
	id := view.Pending[0].ID
	if err := proposals.Accept(ctx, AcceptProposal{CampaignID: c.ID, ID: id}); err != nil {
		t.Fatal(err)
	}
	if err := proposals.Accept(ctx, AcceptProposal{CampaignID: c.ID, ID: id}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("second accept returned %v", err)
	}
}

// An objective nudge is APPLIED — it is reversible in a click — while a close is downgraded to
// a proposal, because completing a quest is the payload of the whole system and a model firing
// it unattended will fire it wrong.
func TestANudgeLandsAndACloseWaits(t *testing.T) {
	proposals, play, st, ctx, c, pc := aReview(t)
	objectives := NewObjectiveService(st)

	ledger, err := objectives.Save(ctx, ObjectiveInput{CampaignID: c.ID, Title: "recover the ledger"})
	if err != nil {
		t.Fatal(err)
	}
	forge, err := objectives.Save(ctx, ObjectiveInput{CampaignID: c.ID, Title: "buy back the forge"})
	if err != nil {
		t.Fatal(err)
	}

	// Offered in the order OpenObjectives returns them, which is what the handles index.
	open, err := st.OpenObjectives(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	offered := make([]agents.OpenObjective, 0, len(open))
	for _, o := range open {
		offered = append(offered, agents.OpenObjective{ID: o.ID, Title: o.Title, Progress: o.Progress})
	}
	handleOf := map[string]string{}
	for i, o := range offered {
		handleOf[o.ID] = []string{"o1", "o2", "o3"}[i]
	}

	raw := `{"title":"x","summary":"x","facts":[],"episodes":[],"updates":[],"places":[],"items":[],
	 "objectives":[{"id":"` + handleOf[ledger.ID] + `","move":1,"status":"active","note":"the clerk talked"},
	               {"id":"` + handleOf[forge.ID] + `","move":0,"status":"achieved","note":"they paid"}]}`
	ch, err := agents.ParseChronicle(raw, agents.ChronicleInput{PlayerName: pc.Name, Objectives: offered})
	if err != nil {
		t.Fatal(err)
	}
	play.proposeFromChronicle(ctx, c.ID, c, ch)

	// The nudge landed, and the log says who moved it.
	moved, err := st.Objective(ctx, c.ID, ledger.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Progress != 1 {
		t.Errorf("the nudge did not land: %+v", moved)
	}
	log, _ := st.ObjectiveLog(ctx, c.ID, 10)
	byChronicler := false
	for _, m := range log {
		if m.ObjectiveID == ledger.ID && m.Source == store.MovedByChronicler {
			byChronicler = true
		}
	}
	if !byChronicler {
		t.Errorf("the movement was not attributed to the chronicler: %+v", log)
	}

	// The close did not.
	stillOpen, err := st.Objective(ctx, c.ID, forge.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stillOpen.Open() {
		t.Error("the chronicler closed a quest unattended")
	}
	view, _ := proposals.View(ctx, c.ID)
	if len(view.Pending) != 1 || view.Pending[0].Kind != store.ProposalObjective {
		t.Fatalf("pending = %+v", view.Pending)
	}
	if view.Pending[0].Status != store.GoalAchieved {
		t.Errorf("the proposal does not say what it would do: %+v", view.Pending[0])
	}

	// Accepting it is what closes it.
	if err := proposals.Accept(ctx, AcceptProposal{CampaignID: c.ID, ID: view.Pending[0].ID}); err != nil {
		t.Fatal(err)
	}
	closed, _ := st.Objective(ctx, c.ID, forge.ID)
	if closed.Open() || closed.Progress != store.ProgressMax {
		t.Errorf("accepting did not close it: %+v", closed)
	}
}

// The holder was on the whitelist when the proposal was written and may not be now — deleted
// between scene end and the review, or forgotten as a walk-on. Refused rather than handed to
// somebody else.
func TestAnItemWhoseHolderIsGoneIsRefused(t *testing.T) {
	proposals, play, st, ctx, c, pc := aReview(t)
	torvin, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}

	ch, err := agents.ParseChronicle(
		`{"title":"x","summary":"x","facts":[],"episodes":[],"updates":[],"places":[],
		  "items":[{"holder":"Torvin","item":"a rusted iron key","lost":false}],"objectives":[]}`,
		agents.ChronicleInput{PlayerName: pc.Name, Present: []string{"Torvin"}})
	if err != nil {
		t.Fatal(err)
	}
	play.proposeFromChronicle(ctx, c.ID, c, ch)

	if err := st.DeleteCharacter(ctx, c.ID, torvin.ID); err != nil {
		t.Fatal(err)
	}
	view, _ := proposals.View(ctx, c.ID)
	if len(view.Pending) != 1 {
		t.Fatalf("pending = %+v", view.Pending)
	}
	if err := proposals.Accept(ctx, AcceptProposal{CampaignID: c.ID, ID: view.Pending[0].ID}); err == nil {
		t.Error("an item was given to somebody who is no longer in the cast")
	}
	// And it is still there to dismiss, rather than having been quietly consumed.
	view, _ = proposals.View(ctx, c.ID)
	if len(view.Pending) != 1 {
		t.Errorf("a failed accept lost the suggestion: %+v", view.Pending)
	}
}
