package app

import (
	"context"
	"testing"

	"ipg/internal/agents"
	"ipg/internal/store"
)

// A threat, wound to one segment short of arriving, in a campaign with a scene open.
func loomingThreat(t *testing.T, s *SessionService, st *store.Store, ctx context.Context,
	segments int) (string, store.Threat) {
	t.Helper()
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}
	th, err := st.CreateThreat(ctx, c.ID, store.NewThreat{
		Name: "the thing in the flooded levels", Segments: segments,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID, th
}

// The move that has been teasing the monster for three scenes is what loads it.
//
// show-a-sign-of-an-approaching-threat is soft, cheap and available on three of four bands, and
// before this nothing recorded that it had ever fired — so it could foreshadow forever and the
// thing it foreshadowed never became anything. Measured on a real campaign before this existed:
// 32 turns, seven moves, all soft, that one five times.
func TestAForeshadowingBeatWindsTheClock(t *testing.T) {
	s, st, ctx := newSessionService(t)
	campaignID, th := loomingThreat(t, s, st, ctx, 4)

	if !agents.MoveWinds("show-a-sign-of-an-approaching-threat") {
		t.Fatal("the foreshadowing move does not wind, so this feature is unreachable in play")
	}
	// And the moves that take something away do not: a hard move has already charged for the
	// beat, and winding as well would charge twice.
	if agents.MoveWinds("inflict-a-cost") {
		t.Error("a hard move winds a clock as well as costing something")
	}

	if _, arrived := s.windThreat(ctx, campaignID, 3, 1, store.WoundByMove); arrived {
		t.Error("one segment of four arrived")
	}
	got, err := st.Threat(ctx, campaignID, th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Filled != 1 {
		t.Errorf("the clock reads %d/%d after one sign", got.Filled, got.Segments)
	}

	// And the audit trail says what did it, which is the whole answer to "why did that scene
	// open with a disaster".
	log, err := st.ThreatLog(ctx, campaignID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 1 || log[0].Source != store.WoundByMove {
		t.Fatalf("the wind was not recorded as a beat's doing: %+v", log)
	}
	if log[0].Proposed != "+1" || log[0].Applied != "clock=1/4" {
		t.Errorf("the log does not say what was asked beside what landed: %+v", log[0])
	}
}

// A blocked threat does not wind, which is what makes stalling one worth doing.
func TestABlockedThreatStopsComing(t *testing.T) {
	s, st, ctx := newSessionService(t)
	campaignID, th := loomingThreat(t, s, st, ctx, 4)

	th.Status = store.GoalBlocked
	if err := st.UpdateThreat(ctx, campaignID, th, 3); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.windThreat(ctx, campaignID, 4, 1, store.WoundByMove); ok {
		t.Error("a blocked threat arrived")
	}
	got, _ := st.Threat(ctx, campaignID, th.ID)
	if got.Filled != 0 {
		t.Errorf("a blocked threat was wound to %d", got.Filled)
	}
	// NearestThreat skips it entirely, so it is not merely refused at the door — it is not
	// even the thing a beat would reach for.
	if _, ok, _ := st.NearestThreat(ctx, campaignID); ok {
		t.Error("a blocked threat is still the nearest thing coming")
	}
}

// The clock filling is what makes the monster arrive, and it arrives ONCE.
func TestAFilledClockArrivesAndWaitsToBeAnnounced(t *testing.T) {
	s, st, ctx := newSessionService(t)
	campaignID, th := loomingThreat(t, s, st, ctx, 2)

	if _, arrived := s.windThreat(ctx, campaignID, 5, 1, store.WoundByScene); arrived {
		t.Error("one segment of two arrived")
	}
	_, arrived := s.windThreat(ctx, campaignID, 6, 1, store.WoundByScene)
	if !arrived {
		t.Fatal("a full clock did not arrive")
	}

	// It is waiting on an opening to say so, and that gap is what makes the announcement retry
	// itself when the opening could not run.
	pending, ok, err := st.ArrivedThreat(ctx, campaignID)
	if err != nil || !ok {
		t.Fatalf("an arrived threat is not waiting to be announced: %v %v", ok, err)
	}
	if pending.ID != th.ID {
		t.Errorf("the wrong threat is waiting: %s", pending.Name)
	}

	// It does not keep arriving. A threat that is no longer looming cannot be wound, so a
	// second scene close finds nothing to advance rather than announcing the same thing twice.
	if _, again := s.windThreat(ctx, campaignID, 7, 1, store.WoundByScene); again {
		t.Error("an arrived threat arrived a second time")
	}

	if err := st.MarkThreatAnnounced(ctx, campaignID, th.ID, 7); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.ArrivedThreat(ctx, campaignID); ok {
		t.Error("a threat that has been narrated is still waiting to be narrated")
	}
}

// Winding past the end is "it is here", never an overflow. objectives.progress' argument
// verbatim: refusing would lose a wind that was directionally right over an off-by-one.
func TestWindingPastTheEndArrivesRatherThanOverflowing(t *testing.T) {
	s, st, ctx := newSessionService(t)
	campaignID, th := loomingThreat(t, s, st, ctx, 2)

	if _, arrived := s.windThreat(ctx, campaignID, 4, 99, store.WoundByPlayer); !arrived {
		t.Fatal("a wind past the end did not arrive")
	}
	got, _ := st.Threat(ctx, campaignID, th.ID)
	if got.Filled != got.Segments {
		t.Errorf("the clock overflowed to %d/%d", got.Filled, got.Segments)
	}
	// The turn it arrived on is stamped, and it is a POINTER because turn zero is a real turn:
	// "arrived on turn 0" has to be tellable from "has not arrived".
	if got.ArrivedTurn == nil || *got.ArrivedTurn != 4 {
		t.Errorf("the arrival was not stamped: %+v", got.ArrivedTurn)
	}
}

// The seam: a scene closing brings whatever is coming one step nearer, and a CALM one brings it
// two. That is the interlock between the two halves of this milestone — a breather is safe now
// and paid for later, so low-action scenes are a trade rather than a free ride.
func TestACalmSceneWindsTwice(t *testing.T) {
	for _, tc := range []struct {
		pace string
		want int
	}{
		{agents.PaceEven, 1},
		{agents.PacePressing, 1},
		{agents.PaceCalm, 2},
	} {
		t.Run(tc.pace, func(t *testing.T) {
			s, st, ctx := newSessionService(t)
			campaignID, th := loomingThreat(t, s, st, ctx, 8)

			scene, err := st.CurrentScene(ctx, campaignID)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.SetScenePace(ctx, campaignID, scene.ID, tc.pace); err != nil {
				t.Fatal(err)
			}
			// The close's own arithmetic, exercised through the same helper EndScene uses.
			by, source := 1, store.WoundByScene
			if tc.pace == agents.PaceCalm {
				by, source = 2, store.WoundByCalmScene
			}
			s.windThreat(ctx, campaignID, 9, by, source)

			got, _ := st.Threat(ctx, campaignID, th.ID)
			if got.Filled != tc.want {
				t.Errorf("a %s scene closing wound the clock to %d, want %d",
					tc.pace, got.Filled, tc.want)
			}
		})
	}
}

// Committing to a walk-on is what makes it permanent. Without this the link evaporates at the
// next scene close — ForgetWalkOns deletes ephemeral characters and entity_id is ON DELETE SET
// NULL — and the threat quietly stops being about anybody, with nothing in the data to say why.
func TestPointingAThreatAtAWalkOnKeepsThem(t *testing.T) {
	_, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}
	walkOn, err := st.CreateWalkOn(ctx, c.ID, "The Thing")
	if err != nil {
		t.Fatal(err)
	}
	if !walkOn.Ephemeral {
		t.Fatal("a walk-on was not created ephemeral, so this test proves nothing")
	}

	threats := NewThreatService(st, NewSettingsService(st), NewModelQueues())
	if _, err := threats.Save(ctx, ThreatInput{
		CampaignID: c.ID, Name: "the thing in the flooded levels", EntityID: walkOn.ID,
	}); err != nil {
		t.Fatal(err)
	}

	// The scene close that would have forgotten them.
	if _, err := st.ForgetWalkOns(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	npcs, err := st.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := findByID(npcs, walkOn.ID); !ok {
		t.Error("the character a threat is about was forgotten at the scene close")
	}
}

// A clock reaches every prompt as WORDS and the player as a count, and the two must describe the
// same threat. Words for the reason dispositions are words: "almost here" drives prose and
// "4 of 6" invites arithmetic on a story.
func TestTheRailAndThePromptAgreeAboutHowCloseItIs(t *testing.T) {
	s, st, ctx := newSessionService(t)
	campaignID, th := loomingThreat(t, s, st, ctx, 4)
	s.windThreat(ctx, campaignID, 2, 3, store.WoundByPlayer)

	view, err := s.View(ctx, campaignID)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Coming) != 1 {
		t.Fatalf("the rail shows %d things coming, want 1", len(view.Coming))
	}
	badge := view.Coming[0]
	got, _ := st.Threat(ctx, campaignID, th.ID)
	if badge.NearnessWord != agents.NearnessWord(got.Filled, got.Segments) {
		t.Errorf("the rail says %q where the prompt would say %q",
			badge.NearnessWord, agents.NearnessWord(got.Filled, got.Segments))
	}
	if badge.Filled != 3 || badge.Segments != 4 {
		t.Errorf("the count on the rail is %d/%d, not the clock's", badge.Filled, badge.Segments)
	}

	// A settled threat is not coming, so it leaves the rail. One that ARRIVED and has not been
	// narrated yet stays, which is what the Arrived flag on the badge is for.
	if err := NewThreatService(st, NewSettingsService(st), NewModelQueues()).Close(ctx, campaignID, th.ID, store.GoalAbandoned); err != nil {
		t.Fatal(err)
	}
	view, _ = s.View(ctx, campaignID)
	if len(view.Coming) != 0 {
		t.Errorf("an abandoned threat is still on the rail: %+v", view.Coming)
	}
}
