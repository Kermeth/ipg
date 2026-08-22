package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/store"
)

// Retry against a live model. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveRetry -v
//
// The property under test is the one the whole design exists to protect: writing a reply
// again must reuse the outcome the engine already decided. Resolving the check a second time
// would not only reroll the dice, it would APPLY THE CONSEQUENCES TWICE — a bandit wounded
// once by a single sword blow. Neither is visible from the prose, so it has to be asserted
// against the stored state.
func TestLiveRetryKeepsTheDiceAndTheTags(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	ctx := context.Background()

	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SetSetting(ctx, "kobold.endpoint", url); err != nil {
		t.Fatal(err)
	}
	settings := NewSettingsService(st)
	if err := settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	session := NewSessionService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	bandit, err := st.CreateNPC(ctx, c.ID, "Bandit", "A scarred road-thief.", "Snarling.")
	if err != nil {
		t.Fatal(err)
	}

	// An unambiguous attack, so the router should reach for a skill check and the check
	// should land a condition on the target.
	if _, err := session.Submit(ctx, c.ID, "I swing my sword at the bandit's shoulder.", ""); err != nil {
		t.Fatalf("Submit: %v", err)
	}

	before, err := st.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) < 2 {
		t.Fatalf("expected a player line and a reply, got %d turns", len(before))
	}
	original := before[len(before)-1]
	t.Logf("reply %q outcome=%q", truncateForLog(original.Content), original.Outcome)

	banditTagsBefore, err := st.ActiveTags(ctx, c.ID, bandit.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The model chooses the consequences, so it may decline to mark the bandit at all. Say so
	// rather than letting the tag assertion below pass vacuously.
	if len(banditTagsBefore) == 0 {
		t.Log("the check applied no tag to the bandit; the double-application check below proves nothing this run")
	} else {
		t.Logf("bandit carries %v", banditTagsBefore)
	}

	counterBefore, err := st.Campaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}

	rewritten, err := session.Retry(ctx, c.ID)
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}

	// The outcome must be the one already decided, not a fresh roll.
	if rewritten.Outcome != original.Outcome {
		t.Errorf("outcome changed on retry:\n  was %q\n  now %q", original.Outcome, rewritten.Outcome)
	}

	after, err := st.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Errorf("transcript length changed: %d then %d", len(before), len(after))
	}
	for _, turn := range after {
		if turn.ID == original.ID {
			t.Error("the original reply is still in the transcript")
		}
	}
	if rewritten.Content == "" {
		t.Error("retry produced nothing")
	}

	// The heart of it: the check must not have run again.
	banditTagsAfter, err := st.ActiveTags(ctx, c.ID, bandit.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(banditTagsAfter) != len(banditTagsBefore) {
		t.Errorf("retry changed the bandit's tags: %v then %v", banditTagsBefore, banditTagsAfter)
	}

	counterAfter, err := st.Campaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	// One turn was written, so the counter advances by exactly one: the deleted turn's number
	// is retired rather than reused.
	if counterAfter.TurnCounter != counterBefore.TurnCounter+1 {
		t.Errorf("turn counter %d then %d, want +1", counterBefore.TurnCounter, counterAfter.TurnCounter)
	}
}

func TestLiveRetryRefusesWithNothingToRewrite(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	ctx := context.Background()

	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SetSetting(ctx, "kobold.endpoint", url); err != nil {
		t.Fatal(err)
	}
	settings := NewSettingsService(st)
	if err := settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	session := NewSessionService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "Empty", CharacterName: "Nobody",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Nothing has happened at all.
	if _, err := session.Retry(ctx, c.ID); err == nil {
		t.Error("retry on an empty transcript was accepted")
	}

	// A player line with no reply yet is also nothing to rewrite.
	if _, err := st.AppendTurn(ctx, store.TurnDraft{CampaignID: c.ID, Role: store.RolePlayer, Content: "I wait."}); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Retry(ctx, c.ID); err == nil {
		t.Error("retry with no reply to redo was accepted")
	}
}

func truncateForLog(s string) string {
	r := []rune(s)
	if len(r) <= 80 {
		return s
	}
	return string(r[:80]) + "…"
}

// Addressing a specific character must reach that character, whatever a classifier would
// have made of the sentence. "Hello" alone routes to narration every time; aimed at Torvin it
// has to be Torvin who answers.
func TestLiveAddressedLineReachesThatCharacter(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	ctx := context.Background()

	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SetSetting(ctx, "kobold.endpoint", url); err != nil {
		t.Fatal(err)
	}
	settings := NewSettingsService(st)
	if err := settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	session := NewSessionService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt."); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNPC(ctx, c.ID, "Mira", "A watchful archivist.", "Precise."); err != nil {
		t.Fatal(err)
	}

	reply, err := session.Submit(ctx, c.ID, "Hello.", "Torvin")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if reply.Role != store.RoleNPC || reply.Speaker != "Torvin" {
		t.Errorf("answered by role=%q speaker=%q, want an npc turn from Torvin", reply.Role, reply.Speaker)
	}
	t.Logf("Torvin: %s", truncateForLog(reply.Content))

	// A name that is not in the cast must fall back to routing rather than inventing someone.
	fallback, err := session.Submit(ctx, c.ID, "I look around the room.", "Nobody Here")
	if err != nil {
		t.Fatalf("Submit with an unknown addressee: %v", err)
	}
	if fallback.Speaker == "Nobody Here" {
		t.Error("a character who does not exist was allowed to speak")
	}
}
