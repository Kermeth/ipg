package main

import (
	"testing"

	"ipg/internal/rules"
	"ipg/internal/store"
)

// The state rail exists because every tag, disposition and scene title the engine runs on was
// reachable only by leaving the Play tab. It is fed from the cast list the play screen already
// receives every turn, so what that list carries is the whole of what can be shown.
func TestTheCastListCarriesWhatTheRailShows(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}

	here, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	away, err := st.CreateNPC(ctx, c.ID, "Old Marrin", "A hermit.", "Slow.")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetNPCState(ctx, store.NPCState{EntityID: here.ID, Disposition: -2}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetNPCState(ctx, store.NPCState{EntityID: away.ID, Disposition: 3}); err != nil {
		t.Fatal(err)
	}
	for _, tag := range []rules.Tag{
		{OwnerID: pc.ID, Slug: "sword-training", Label: "sword training", Polarity: 1, Scope: rules.ScopePermanent},
		{OwnerID: pc.ID, Slug: "exhausted", Label: "exhausted", Polarity: -1, Scope: rules.ScopeScene},
		{OwnerID: here.ID, Slug: "wounded", Label: "wounded", Polarity: -1, Scope: rules.ScopeUntilHealed},
	} {
		if _, err := st.AddTag(ctx, c.ID, tag); err != nil {
			t.Fatal(err)
		}
	}

	turns := []store.Turn{
		{Role: store.RolePlayer, Content: "I look around."},
		{Role: store.RoleNPC, Speaker: "Torvin", Content: `"You are late."`},
	}
	cast := s.castOf(ctx, c.ID, "", turns)

	byName := map[string]CastEntry{}
	for _, e := range cast {
		byName[e.Name] = e
	}
	if len(byName) != 3 {
		t.Fatalf("cast %+v", cast)
	}

	// The player is in the scene they are playing, and no scan of the prose will say so:
	// they are addressed as "you" throughout.
	you := byName["Kess"]
	if !you.Present {
		t.Error("the player is not present in their own scene")
	}
	if len(you.Tags) != 2 {
		t.Errorf("the player's tags did not travel: %+v", you.Tags)
	}

	// Spoke in the scene, so the rail names them; the tag and the feeling come with them,
	// which is the whole reason the list was extended rather than a second call added.
	torvin := byName["Torvin"]
	if !torvin.Present {
		t.Error("Torvin spoke in this scene and is not marked present")
	}
	if torvin.Disposition != -2 {
		t.Errorf("Torvin's disposition = %d, want -2", torvin.Disposition)
	}
	if len(torvin.Tags) != 1 || torvin.Tags[0].Slug != "wounded" {
		t.Errorf("Torvin's tags: %+v", torvin.Tags)
	}

	// Never mentioned. Still in the cast, because the campaign holds them, but not in the
	// room — the rail must not tell the player that everyone they have ever met is standing
	// there, which is exactly what store.NPCs on its own would say.
	marrin := byName["Old Marrin"]
	if marrin.Present {
		t.Error("Old Marrin was never in this scene and is marked present")
	}
	if marrin.Disposition != 3 {
		t.Errorf("Old Marrin's disposition = %d, want 3", marrin.Disposition)
	}
}

// The rail and the Narrator's pressures answer the same question and must not disagree, but
// they are allowed different sizes: MaxPressures is what fits in a prompt before the format
// directives at the end stop being weighted, and a screen has no such limit.
func TestTheRailShowsMorePeopleThanThePromptDoes(t *testing.T) {
	if RailLimit <= MaxPressures {
		t.Errorf("RailLimit %d, MaxPressures %d: the rail would hide someone the room holds",
			RailLimit, MaxPressures)
	}
}
