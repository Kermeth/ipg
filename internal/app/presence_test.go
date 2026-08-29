package app

import (
	"strings"
	"testing"

	"ipg/internal/store"
)

// Presence is approximated from the transcript, and the approximation has one failure the
// player can see and the engine cannot: somebody who walked out three beats ago is still
// named there, so they stay in the rail, go on pressing the Narrator with what they want, and
// go on being reachable by the router and the referee. This is the correction.
func TestSendingSomebodyOutOfTheScene(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt."); err != nil {
		t.Fatal(err)
	}
	sera, err := st.CreateNPC(ctx, c.ID, "Sera Vane", "A factor.", "Clipped.")
	if err != nil {
		t.Fatal(err)
	}
	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Both are named by the scene, so both are present by the scan.
	turns := []store.Turn{
		{Role: store.RoleNarrator, Content: "Sera Vane waits by the door."},
		{Role: store.RoleNPC, Speaker: "Torvin", Content: `"You are late."`},
	}
	if got := castNames(s.presentIn(ctx, c.ID, scene.ID, turns, RailLimit)); len(got) != 2 {
		t.Fatalf("present = %v, want both", got)
	}

	if err := s.SetPresence(ctx, c.ID, sera.ID, false); err != nil {
		t.Fatal(err)
	}

	// The row beats the scan. This is the half that matters: the narration still names her,
	// and a correction that a later mention could undo would be no correction at all.
	present := s.presentIn(ctx, c.ID, scene.ID, turns, RailLimit)
	if got := castNames(present); len(got) != 1 || got[0] != "Torvin" {
		t.Errorf("present = %v, want only Torvin", got)
	}
	// And she is now unreachable by the two agents that decide who can be acted on.
	cast, err := st.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !offstage(cast, present, "Sera Vane") {
		t.Error("Sera Vane still reads as reachable by the router and the referee")
	}

	// The rail can tell "sent out" from "elsewhere", which is what lets it draw a way back
	// against her and not against the rest of the campaign's cast.
	byName := map[string]CastEntry{}
	for _, e := range s.castOf(ctx, c.ID, scene.ID, turns) {
		byName[e.Name] = e
	}
	if byName["Sera Vane"].Present || !byName["Sera Vane"].SentOut {
		t.Errorf("Sera Vane: present=%v sentOut=%v, want false/true",
			byName["Sera Vane"].Present, byName["Sera Vane"].SentOut)
	}
	if !byName["Torvin"].Present || byName["Torvin"].SentOut {
		t.Errorf("Torvin: present=%v sentOut=%v, want true/false",
			byName["Torvin"].Present, byName["Torvin"].SentOut)
	}

	// Reversible, and a real undo: the row goes and the scan decides again.
	if err := s.SetPresence(ctx, c.ID, sera.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := castNames(s.presentIn(ctx, c.ID, scene.ID, turns, RailLimit)); len(got) != 2 {
		t.Errorf("present = %v after bringing her back, want both", got)
	}
}

// The player is in every scene they are playing, by definition. A row saying otherwise would
// empty the pressure block and take the actor out of their own skill checks, so the service
// refuses rather than the UI merely declining to offer it.
func TestThePlayerCannotBeSentOut(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	pc, err := st.PlayerCharacter(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPresence(ctx, c.ID, pc.ID, false); err == nil {
		t.Fatal("the player was sent out of their own scene")
	}
	if err := s.SetPresence(ctx, c.ID, "chr_nobody", false); err == nil {
		t.Error("a character who does not exist was sent out of the scene")
	}
}

// An absent character must not occupy one of the scan's places and push out somebody who is
// actually here. That is why the filter is applied inside the walk rather than over its
// result — with MaxPressures at 4, one person sent out would otherwise cost the Narrator a
// pressure line for somebody standing in front of them.
func TestSendingSomebodyOutFreesTheirSlot(t *testing.T) {
	cast := []store.Character{
		{ID: "n1", Name: "Ana"}, {ID: "n2", Name: "Bel"},
		{ID: "n3", Name: "Cass"}, {ID: "n4", Name: "Dov"},
	}
	turns := []store.Turn{{Role: store.RoleNarrator, Content: "Ana, Bel, Cass and Dov are here."}}

	full := castNames(presentAmong(cast, turns, nil, 3))
	if len(full) != 3 {
		t.Fatalf("present = %v, want three", full)
	}
	got := castNames(presentAmong(cast, turns, map[string]bool{"n1": true}, 3))
	if len(got) != 3 || strings.Contains(strings.Join(got, ","), "Ana") {
		t.Errorf("present = %v, want three people none of them Ana", got)
	}
}

// buildInput scans the transcript ONCE at RailLimit and takes the pressure list as a prefix of
// the result. That is only sound if a narrower scan really is a prefix of a wider one — which
// it is, because presentAmong walks newest-first and stops when it has `limit` people, so the
// limit does not change the ORDER anyone is found in, only where the walk gives up.
//
// Pinned here because the saving is one scan and the cost of being wrong is the Narrator's
// pressure block quietly describing different people from the ones on the rail.
func TestANarrowScanIsAPrefixOfAWiderOne(t *testing.T) {
	cast := []store.Character{}
	for _, name := range []string{"Bran", "Sera Vane", "Orwin", "Torvin", "Bram", "Kessler"} {
		cast = append(cast, store.Character{ID: "chr_" + name, Name: name})
	}
	turns := []store.Turn{
		{Role: store.RoleNarrator, Content: "Kessler counts coins behind the bar."},
		{Role: store.RoleNarrator, Content: "Bram is asleep by the fire and Torvin is not."},
		{Role: store.RoleNPC, Speaker: "Orwin", Content: `"Nobody asked you."`},
		{Role: store.RoleNarrator, Content: "Sera Vane sets her cup down."},
		{Role: store.RolePlayer, Content: "I look at Bran."},
	}

	wide := presentAmong(cast, turns, nil, RailLimit)
	narrow := presentAmong(cast, turns, nil, MaxPressures)
	if len(narrow) > len(wide) {
		t.Fatalf("the narrow scan found more people (%d) than the wide one (%d)", len(narrow), len(wide))
	}
	for i, npc := range narrow {
		if wide[i].ID != npc.ID {
			t.Fatalf("at %d the narrow scan has %q and the wide one %q: the prefix does not hold, "+
				"and buildInput's single scan is now giving the pressure block the wrong people",
				i, npc.Name, wide[i].Name)
		}
	}
}
