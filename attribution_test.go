package main

import (
	"testing"

	"ipg/internal/store"
)

// The transcript reaches a prompt through this seam, and for thirteen milestones the seam
// dropped the one field that says who is speaking.
//
// store.Turn.Speaker has existed since the first milestone — it is why reopening a campaign
// does not turn every past NPC line into an anonymous one — and buildInput copied the role and
// the text and left the name behind. Both message builders then collapsed everything that was
// not the player into one assistant role, so a scene with three people in it arrived as an
// undifferentiated run of assistant messages with no owner on any of them.
//
// Neither package's own tests could catch that, exactly as with the pacing rule: the store's
// asserted the speaker came back out of the database, and the agents' fed themselves
// hand-built Exchange values. The gap was between them. So the guard is here, where the store
// writes rows and an agent reads them.
func TestTheTranscriptReachesTheAgentsWithNamesOnIt(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}

	for _, spec := range []struct{ role, speaker, content string }{
		{store.RolePlayer, "", "Who has the key?"},
		{store.RoleNPC, "Sera", `"Since the flood."`},
		{store.RoleNarrator, "", "The lamp gutters."},
		{store.RoleNPC, "Torvin", `"Then keep it."`},
	} {
		if _, err := st.AppendTurn(ctx, store.TurnDraft{
			CampaignID: c.ID, SceneID: scene.ID,
			Role: spec.role, Speaker: spec.speaker, Content: spec.content,
		}); err != nil {
			t.Fatal(err)
		}
	}

	tc, err := s.buildInput(ctx, c.ID, "And you, Torvin?")
	if err != nil {
		t.Fatal(err)
	}

	names := map[string]string{}
	for _, e := range tc.In.History {
		if e.Role == store.RoleNPC {
			names[e.Content] = e.Speaker
		}
	}
	if names[`"Since the flood."`] != "Sera" || names[`"Then keep it."`] != "Torvin" {
		t.Fatalf("the speakers did not survive the trip into the prompt: %#v", names)
	}
}
