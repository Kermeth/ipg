package app

import (
	"context"
	"testing"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/store"
)

// A check that stops and asks splits one beat across two calls with a player's decision in the
// middle, and everything that could write into the transcript has to know that the beat is
// unfinished. The queue cannot tell them: nothing is running, the slot is free, and by every
// measure the campaign is idle — which is exactly the trap these tests are about.
//
// None of this needs a model. The pending row is written by Go, read by Go, and the refusals
// are Go; what a model would add is the six seconds of referee that produced the plan, and the
// plan is just a string here.

// askedFor puts a campaign into the waiting state without a model, the way Submit would.
func askedFor(t *testing.T, ctx context.Context, st *store.Store, campaignID string, atTurn int) {
	t.Helper()
	scene, err := st.CurrentScene(ctx, campaignID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetPendingCheck(ctx, campaignID, store.NewPendingCheck{
		SceneID: scene.ID, AtTurn: atTurn, Input: "I slip past the guard",
		PlanJSON:    `{"kind":"sneak"}`,
		PreviewJSON: `{"net":1,"partialFrom":7,"fullFrom":10}`,
	}); err != nil {
		t.Fatal(err)
	}
}

// Everything that writes into a beat must refuse while one is waiting on a roll, and it must
// refuse with ERR_PENDING_ROLL rather than ERR_BUSY. The two are different states with
// different remedies: busy means wait, this means the app is waiting on YOU.
func TestEverythingThatWritesRefusesWhileARollIsPending(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: c.ID, Role: store.RoleNarrator, Content: "The gate stands open.",
	})
	if err != nil {
		t.Fatal(err)
	}
	askedFor(t, ctx, st, c.ID, 0)

	t.Run("Submit", func(t *testing.T) {
		_, err := s.Submit(ctx, c.ID, "I go on anyway", "")
		wantPendingErr(t, err)
	})
	t.Run("Retry", func(t *testing.T) {
		_, err := s.Retry(ctx, c.ID)
		wantPendingErr(t, err)
	})
	t.Run("EditTurn", func(t *testing.T) {
		_, err := s.EditTurn(ctx, c.ID, turn.ID, "The gate is barred.")
		wantPendingErr(t, err)
	})
	t.Run("RemoveTurn", func(t *testing.T) {
		wantPendingErr(t, s.RemoveTurn(ctx, c.ID, turn.ID))
	})

	// And the transcript is untouched by any of them.
	after, err := st.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 1 || after[0].Content != "The gate stands open." {
		t.Fatalf("the transcript moved under a pending check: %+v", after)
	}
}

// Travel is refused for a sharper reason than the rest: it appends a turn and moves the
// player, so the referee's plan would end up aimed at a room they have left.
func TestTravelRefusesWhileARollIsPending(t *testing.T) {
	_, st, ctx := newSessionService(t)
	// Built by hand rather than reusing the helper's service, because Travel lives on
	// PlaceService and the two have to share a queue set and a store to be talking about the
	// same campaign at all.
	queues := NewModelQueues()
	settings := NewSettingsService(st)
	places := NewPlaceService(st, queues, settings)

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	cellar, err := st.CreatePlace(ctx, c.ID, store.NewPlace{Name: "The Salt Cellar"})
	if err != nil {
		t.Fatal(err)
	}
	askedFor(t, ctx, st, c.ID, 0)

	_, err = places.Travel(ctx, c.ID, cellar.ID)
	wantPendingErr(t, err)
}

// The whole point of a row rather than a blocked goroutine: the process can die and the
// question is still there, with the referee's six-second plan intact.
func TestAPendingCheckSurvivesTheViewBeingRebuilt(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	askedFor(t, ctx, st, c.ID, 4)

	view, err := s.View(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !view.Pending.Waiting {
		t.Fatal("PlayView does not carry the pending check, so a restart loses the panel")
	}
	if view.Pending.Said != "I slip past the guard" || view.Pending.Kind != "sneak" {
		t.Fatalf("the view lost part of the question: %+v", view.Pending)
	}
	// The arithmetic reaches the screen already parsed, so the panel renders the same
	// rules.Modifier the roll box does rather than picking apart a JSON string in Svelte.
	if view.Pending.Net != 1 || view.Pending.PartialFrom != 7 || view.Pending.FullFrom != 10 {
		t.Errorf("the preview did not survive the round trip: %+v", view.Pending)
	}
	if view.Pending.Modifiers == nil {
		t.Error("Modifiers is nil, so the binding is nullable for a panel that always has a list")
	}

	// A campaign with nothing pending must render as nothing pending rather than as a stale
	// panel, which is what an id left over from a zero value would look like.
	other, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "D", CharacterName: "Rell"})
	if err != nil {
		t.Fatal(err)
	}
	quiet, err := s.View(ctx, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if quiet.Pending.Waiting {
		t.Errorf("a campaign with no pending check reports one: %+v", quiet.Pending)
	}
}

// Withdrawing is the way out, and it must leave nothing behind — a question that outlived the
// answer could be answered a second time.
func TestDecliningClearsTheQuestion(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	askedFor(t, ctx, st, c.ID, 0)

	// No model is configured, so the beat that follows cannot be narrated — and the row must
	// still be gone. This is the abandon path in its harshest form: the player withdraws, the
	// model is unreachable, and the campaign must not be left stuck behind the question.
	_, _ = s.Decline(ctx, c.ID)
	if _, pending, err := st.PendingCheck(ctx, c.ID); err != nil || pending {
		t.Fatalf("the question outlived the withdrawal: pending=%v err=%v", pending, err)
	}
	// And play is possible again.
	if err := refuseWhilePending(ctx, st, c.ID); err != nil {
		t.Fatalf("still refusing after a withdrawal: %v", err)
	}
}

// Answering a question nobody asked is not a crash.
func TestRollingWithNothingPending(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Roll(ctx, c.ID); err == nil {
		t.Error("rolling with nothing pending should be refused")
	}
	if _, err := s.Decline(ctx, c.ID); err == nil {
		t.Error("withdrawing from nothing should be refused")
	}
}

// The player's line is recorded before the referee is asked, so by the time the second half
// builds its prompt the line is in the history AND arrives again as the thing being attempted.
// Without the trim the Narrator is handed it twice and writes as though it were said twice.
func TestTheAnsweredLineIsNotInTheHistoryTwice(t *testing.T) {
	said := "I slip past the guard"
	tc := turnContext{
		Turns: []store.Turn{
			{Role: store.RoleNarrator, Content: "The gate stands open."},
			{Role: store.RolePlayer, Content: said},
		},
	}
	tc.In.PlayerInput = said
	tc.In.History = []agents.Exchange{
		{Role: store.RoleNarrator, Content: "The gate stands open."},
		{Role: store.RolePlayer, Content: said},
	}

	dropAnsweredLine(&tc)

	if len(tc.In.History) != 1 || tc.In.History[0].Role != store.RoleNarrator {
		t.Fatalf("history = %+v, want the narrator's line alone", tc.In.History)
	}
	if len(tc.Turns) != 1 {
		t.Fatalf("Turns = %d rows, want 1 — voiceSlots reads this and would count the player's own line", len(tc.Turns))
	}
	if tc.In.PlayerInput != said {
		t.Error("the line being attempted was trimmed away with its copy")
	}

	// A history that does not end on the player is left alone: Roll is the only caller, but a
	// trim that fired on the wrong shape would silently delete a narration.
	untouched := turnContext{Turns: []store.Turn{{Role: store.RoleNarrator, Content: "Only this."}}}
	untouched.In.History = []agents.Exchange{{Role: store.RoleNarrator, Content: "Only this."}}
	dropAnsweredLine(&untouched)
	if len(untouched.In.History) != 1 || len(untouched.Turns) != 1 {
		t.Error("a beat that does not end on the player's line was trimmed anyway")
	}
}

func wantPendingErr(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("allowed while a roll was pending")
	}
	if code := apperr.CodeOf(err); code != apperr.CodePendingRoll {
		t.Fatalf("refused with %q, want %q — the two states have different remedies",
			code, apperr.CodePendingRoll)
	}
}
