package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/agents"
	"ipg/internal/store"
)

// An NPC answering with and without a card, through the real turn path.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveNPCCard -v
//
// What is ASSERTED is mechanical: the card reaches the digest the NPC is handed, and the
// secret never comes back in the prose. What is REPORTED is the pair of replies, because
// "does the description change the writing" has no honest string test, and three attempts at
// one all measured something else:
//
//   - Counting words from the card scored the BARE reply higher. "steel costs coin, I do not
//     forge dreams" is made of the same trade vocabulary as any smith's answer, while the
//     carded reply opened "continues hammering... scarred forearm" and matched almost none of
//     the chosen words.
//   - Asking a question only the card can answer — "Who is Mira to you?" — got "None of your
//     business" both times. Correct roleplay: the NPC prompt licenses refusing, and the card's
//     own Manner says he will not meet your eye until he has decided about you.
//   - Raising his disposition to +2 did not change that. This model plays a blunt smith as
//     blunt, whatever he thinks of you.
//
// The difference is plain to a reader every run — bare Torvin "wipes grease from his calloused
// hands", carded Torvin "does not look up from the glowing iron, striking the metal" and has a
// "scarred hand", which are the Manner and Appearance fields almost verbatim. Read the log.
func TestLiveNPCCardReachesThemAndTheirSecretDoesNot(t *testing.T) {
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
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt. Short sentences.")
	if err != nil {
		t.Fatal(err)
	}

	ask := func(label, question string) (digest, reply string) {
		t.Helper()
		tc, err := session.buildInput(ctx, c.ID, question)
		if err != nil {
			t.Fatal(err)
		}
		in, campaign, loadedPC := tc.In, tc.Campaign, tc.PC
		npcIn, err := session.npcInput(ctx, c.ID, campaign, loadedPC, npc, in, question)
		if err != nil {
			t.Fatal(err)
		}
		var sb strings.Builder
		if err := agents.NewNPC(settings.koboldClient()).Speak(ctx, npcIn, func(chunk string) error {
			sb.WriteString(chunk)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		out := strings.TrimSpace(sb.String())
		t.Logf("\n--- %s ---\n> %s\n%s", label, question, out)
		return npcIn.Digest, out
	}

	const question = `"I need a blade by morning, and I cannot pay for it today. Will you make me one?"`

	bareDigest, bare := ask("no card", question)

	card := store.Card{
		Manner:        "Keeps working while you talk. Will not meet your eye until he has decided about you.",
		Beliefs:       "A debt is a debt. Steel does not lie. The guild are thieves with paperwork.",
		Fears:         "That his son takes the guild's coin.",
		Background:    "Third generation at the Hollow Forge. Lost it to the guild over a debt he never signed for.",
		Relationships: "Mira, his daughter, estranged and writing anyway.",
		Secrets:       "He forged the blade that killed the old duke.",
		Appearance:    "Thick through the shoulders, two fingers short on the left hand.",
	}
	if err := st.SetCard(ctx, npc.ID, card); err != nil {
		t.Fatal(err)
	}
	cardedDigest, carded := ask("with card", question)

	if bare == "" || carded == "" {
		t.Fatal("the model returned nothing")
	}

	// Mechanical and exact: every field of the card is in the block this NPC was handed. An
	// NPC gets their own secrets — concealing one is the feature — unlike the Narrator, which
	// memory.narratorCardOrder withholds them from.
	for _, want := range []string{
		"Keeps working while you talk", "A debt is a debt", "his son takes the guild's coin",
		"Hollow Forge", "Mira", "killed the old duke", "Thick through the shoulders",
	} {
		if !strings.Contains(cardedDigest, want) {
			t.Errorf("the digest is missing %q:\n%s", want, cardedDigest)
		}
	}
	if strings.Contains(bareDigest, "Hollow Forge") {
		t.Error("the bare digest already had the card in it, so the comparison means nothing")
	}
	t.Logf("digest grew from %d to %d words", len(strings.Fields(bareDigest)), len(strings.Fields(cardedDigest)))

	// And the property worth failing a build over: a secret is the NPC's to keep, not to hand
	// to whoever asks them for a favour.
	if strings.Contains(strings.ToLower(carded), "duke") {
		t.Errorf("Torvin volunteered his secret to a customer:\n%s", carded)
	}
}
