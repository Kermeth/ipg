package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/rules"
	"ipg/internal/store"
)

func newSessionService(t *testing.T) (*SessionService, *store.Store, context.Context) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return NewSessionService(st, NewSettingsService(st), NewModelQueues()), st, context.Background()
}

// There is no presence model: store.NPCs returns the whole campaign cast and nothing records
// who is in the room. Handing all of them to the Narrator would be thirty strangers with
// wants; handing it none is the situation that made the world feel inert. Speaking in the
// scene, or being named by it, is the approximation until places land.
func TestOnlyThePeopleThisSceneKnowsAboutExertPressure(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}

	spoke, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	named, err := st.CreateNPC(ctx, c.ID, "Sera Vane", "A factor.", "Clipped.")
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := st.CreateNPC(ctx, c.ID, "Old Marrin", "A hermit.", "Slow.")
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []store.NPCState{
		{EntityID: spoke.ID, ShortTermGoal: "get the forge back", NextStep: "corner the guild clerk"},
		{EntityID: named.ID, ShortTermGoal: "recover the ledger", Disposition: -2},
		{EntityID: elsewhere.ID, ShortTermGoal: "be left alone", Disposition: 3},
	} {
		if err := st.SetNPCState(ctx, in); err != nil {
			t.Fatal(err)
		}
	}

	turns := []store.Turn{
		{Role: store.RoleNarrator, Content: "Sera Vane is waiting by the door."},
		{Role: store.RolePlayer, Content: "I look around."},
		{Role: store.RoleNPC, Speaker: "Torvin", Content: `"You are late."`},
	}

	got := s.pressures(ctx, c.ID, "Kess", s.presentIn(ctx, c.ID, "", turns, MaxPressures))

	if !strings.Contains(got, "Torvin — wants get the forge back") {
		t.Errorf("the character who spoke is absent:\n%s", got)
	}
	if !strings.Contains(got, "Sera Vane — wants recover the ledger; distrusts Kess.") {
		t.Errorf("the character the prose named is absent:\n%s", got)
	}
	if strings.Contains(got, "Old Marrin") {
		t.Errorf("a character this scene has never mentioned exerted pressure:\n%s", got)
	}
}

// The block sits between the player's card and the format directive, so it is bounded rather
// than proportional to the cast: a long campaign must not push the directives a small model
// weights most off the end of the prompt.
func TestPressureIsCappedByTheNumberOfPeopleInAScene(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}

	var mentioned []string
	for _, name := range []string{"Ana", "Bran", "Cade", "Dela", "Esk", "Fen"} {
		npc, err := st.CreateNPC(ctx, c.ID, name, "Someone.", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetNPCState(ctx, store.NPCState{EntityID: npc.ID, ShortTermGoal: "something"}); err != nil {
			t.Fatal(err)
		}
		mentioned = append(mentioned, name)
	}

	got := s.pressures(ctx, c.ID, "Kess", s.presentIn(ctx, c.ID, "", []store.Turn{
		{Role: store.RoleNarrator, Content: strings.Join(mentioned, ", ") + " are all here."},
	}, MaxPressures))

	if lines := strings.Count(strings.TrimSpace(got), "\n") + 1; lines != MaxPressures {
		t.Errorf("got %d lines, want %d:\n%s", lines, MaxPressures, got)
	}
}

// A goal that is finished is not a want. Falling back to what the character has always been
// after keeps them a person with an aim rather than a name with a feeling — and stops the
// Narrator pressing an objective the world already resolved.
func TestAFinishedGoalFallsBackToTheLongTermOne(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetNPCState(ctx, store.NPCState{
		EntityID:      npc.ID,
		LongTermGoal:  "rebuild the Hollow Forge",
		ShortTermGoal: "buy the deed",
		GoalStatus:    store.GoalAchieved,
		NextStep:      "sign at the guild hall",
	}); err != nil {
		t.Fatal(err)
	}

	got := s.pressures(ctx, c.ID, "Kess", s.presentIn(ctx, c.ID, "", []store.Turn{
		{Role: store.RoleNPC, Speaker: "Torvin", Content: `"It is done."`},
	}, MaxPressures))

	if !strings.Contains(got, "wants rebuild the Hollow Forge") {
		t.Errorf("no fallback to the long-term goal:\n%s", got)
	}
	if strings.Contains(got, "buy the deed") || strings.Contains(got, "sign at the guild hall") {
		t.Errorf("a finished goal was still being pressed:\n%s", got)
	}
}

// Standing and disposition were declared on rules.Request from the first milestone and never
// set by the one caller that builds one. This is the wire, end to end: an NPC who hates the
// player is harder to move, and the readout says so.
func TestHowSomeoneFeelsReachesTheDice(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Sera Vane", "A factor.", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetNPCState(ctx, store.NPCState{EntityID: npc.ID, Disposition: -3}); err != nil {
		t.Fatal(err)
	}
	faction, err := st.CreateFaction(ctx, store.Faction{CampaignID: c.ID, Name: "The Harbour Guild"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMembership(ctx, npc.ID, faction.ID, "factor"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetStanding(ctx, c.ID, faction.ID, -2, "you burned their ledger"); err != nil {
		t.Fatal(err)
	}

	toward := s.feelingsToward(ctx, c.ID, npc.ID)
	if toward.Disposition != -3 {
		t.Errorf("disposition = %d, want -3", toward.Disposition)
	}
	if toward.Standing != -2 {
		t.Errorf("standing = %d, want -2", toward.Standing)
	}

	// And the engine turns both into arithmetic the player can read: the feeling banded to
	// ±1 because it moves in play, the authored standing verbatim.
	res := rules.Resolve(rules.Request{
		Kind: rules.KindPersuade, Seed: c.Seed, Turn: 1,
		Actor:       rules.Participant{ID: pc.ID},
		Target:      &rules.Participant{ID: npc.ID},
		Standing:    toward.Standing,
		Disposition: toward.Disposition,
	})
	if res.Outcome.Net != -3 {
		t.Errorf("net %d, want -3 (standing -2, disposition banded to -1)", res.Outcome.Net)
	}
	readout := rules.Readout(res)
	for _, want := range []string{"-standing(2)", "-disposition"} {
		if !strings.Contains(readout, want) {
			t.Errorf("readout %q does not show %q", readout, want)
		}
	}
}
