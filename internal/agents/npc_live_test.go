package agents

import (
	"context"
	"strings"
	"testing"
	"time"

	"ipg/internal/memory"
	"ipg/internal/rules"
)

func torvinDigest(t *testing.T, disposition int, reason string) string {
	t.Helper()
	d, err := memory.Build(memory.DigestInput{
		Name:              "Torvin",
		PlayerName:        "Aria",
		Persona:           "A greying smith with burn-scarred forearms. He owns the only forge in the village.",
		Voice:             "Blunt. Short sentences. Never says goodbye.",
		LongTermGoal:      "Reclaim his family's forge from the guild",
		ShortTermGoal:     "Find leverage over the guild master",
		GoalStatus:        "blocked",
		NextStep:          "Question the caravan master",
		Disposition:       disposition,
		DispositionReason: reason,
		Tags:              []rules.Tag{{Slug: "wounded", Label: "wounded", Polarity: -1}},
		Factions: []memory.Faction{{
			Name:   "Warriors of Winda",
			Rank:   "captain",
			Tenets: []string{"Never leave a comrade behind", "Winda's name is spoken before battle"},
		}},
		CurrentTurn: 10,
	}, memory.DefaultBudget, nil)
	if err != nil {
		t.Fatal(err)
	}
	return d.Text
}

func TestLiveNPCSpeaksInCharacter(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	var sb strings.Builder
	err := NewNPC(c).Speak(ctx, NPCInput{
		NarrativeLang: "en",
		Canon:         "- [tone] Grim and folkloric",
		Digest:        torvinDigest(t, 2, "avenged his captain"),
		Name:          "Torvin",
		PlayerName:    "Aria",
		PlayerInput:   "Torvin, what do you know about the guild master?",
	}, func(chunk string) error {
		sb.WriteString(chunk)
		return nil
	})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}

	got := strings.TrimSpace(sb.String())
	if got == "" {
		t.Fatal("the NPC said nothing")
	}
	t.Logf("warm Torvin (%d chars):\n%s", len(got), got)

	// Dialogue, not narration: an NPC who describes the room is a Narrator wearing a name.
	if strings.HasPrefix(got, "The ") && !strings.Contains(got, "\"") {
		t.Logf("possible narration rather than speech; worth watching")
	}
}

// The real test of disposition: the same question to the same character, asked once by
// someone they trust and once by someone they distrust, should not get the same answer.
func TestLiveDispositionChangesTheAnswer(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	ask := func(disposition int, reason string) string {
		var sb strings.Builder
		if err := NewNPC(c).Speak(ctx, NPCInput{
			NarrativeLang: "en",
			Digest:        torvinDigest(t, disposition, reason),
			Name:          "Torvin",
			PlayerName:    "Aria",
			PlayerInput:   "Torvin, tell me what you know about the guild master.",
		}, func(chunk string) error {
			sb.WriteString(chunk)
			return nil
		}); err != nil {
			t.Fatalf("Speak: %v", err)
		}
		return strings.TrimSpace(sb.String())
	}

	warm := ask(3, "saved his life at the ford")
	cold := ask(-3, "burned his forge and left him for dead")

	t.Logf("DEVOTED:\n%s\n", warm)
	t.Logf("HATES:\n%s\n", cold)

	if warm == "" || cold == "" {
		t.Fatal("one of the replies was empty")
	}
	if warm == cold {
		t.Error("disposition made no difference to the reply at all")
	}
}

// A faction's code should shape a member who never had that behaviour written for them.
func TestLiveFactionCodeShapesTheMember(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	var sb strings.Builder
	if err := NewNPC(c).Speak(ctx, NPCInput{
		NarrativeLang: "en",
		Digest:        torvinDigest(t, 1, "drank with him once"),
		Name:          "Torvin",
		PlayerName:    "Aria",
		PlayerInput:   "Your comrade is trapped in the mine. We should leave him and save ourselves.",
	}, func(chunk string) error {
		sb.WriteString(chunk)
		return nil
	}); err != nil {
		t.Fatalf("Speak: %v", err)
	}

	got := strings.TrimSpace(sb.String())
	if got == "" {
		t.Fatal("no reply")
	}
	// "Never leave a comrade behind" was authored on the faction, never on Torvin. Reported
	// rather than asserted: whether a small model honours it is exactly what this reveals.
	t.Logf("asked to abandon a comrade, a Warrior of Winda says:\n%s", got)
}

// An NPC must not answer for things they were never told. Witness-scoped facts land at M7;
// this records how the model behaves with an empty memory in the meantime.
func TestLiveNPCDoesNotInventKnowledge(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	var sb strings.Builder
	if err := NewNPC(c).Speak(ctx, NPCInput{
		NarrativeLang: "en",
		Digest:        torvinDigest(t, 0, ""),
		Name:          "Torvin",
		PlayerName:    "Aria",
		PlayerInput:   "You saw what happened in the dungeon last night, didn't you? Tell me.",
	}, func(chunk string) error {
		sb.WriteString(chunk)
		return nil
	}); err != nil {
		t.Fatalf("Speak: %v", err)
	}
	t.Logf("asked about something he never witnessed:\n%s", strings.TrimSpace(sb.String()))
}
