package agents

import (
	"strings"
	"testing"

	"ipg/internal/kobold"
	"ipg/internal/rules"
)

func testNPCInput() NPCInput {
	return NPCInput{
		NarrativeLang: "en",
		Digest:        "You are Torvin.",
		Name:          "Torvin",
		PlayerName:    "Aria",
		PlayerInput:   "What do you know about the guild master?",
	}
}

func TestTheNPCFormatNamesTheCharacterAndRefusesFirstPerson(t *testing.T) {
	got := ProseFormatNPC("Torvin")
	if !strings.Contains(got, "Torvin") {
		t.Error("the format directive does not name the character, so it cannot ask for them by name")
	}
	for _, want := range []string{"third person", `"I"`} {
		if !strings.Contains(got, want) {
			t.Errorf("the format directive never mentions %q", want)
		}
	}
	// The scope clause is the half that keeps a third-person NPC from becoming a Narrator.
	if !strings.Contains(got, "Never the room") {
		t.Error("nothing stops the asterisks holding the room: third-person prose is the " +
			"Narrator's voice, and this directive is what confines it to one person")
	}
}

// Without a name there is nobody to be third person about, so the shared directive stands.
func TestTheNPCFormatFallsBackWhenThereIsNoName(t *testing.T) {
	if ProseFormatNPC("  ") != ProseFormat {
		t.Error("a nameless character should get the shared format, not one with a hole in it")
	}
}

// The Narrator must never receive the NPC's format: it may not speak for anyone, and this
// directive's example is a line of dialogue. Pinned as a negative because the two live one
// function apart.
func TestTheNarratorDoesNotGetTheNPCFormat(t *testing.T) {
	sys := NewNarrator(nil).systemPrompt(NarratorInput{CharacterName: "Kess"})
	if strings.Contains(sys, "Outside the quotes") {
		t.Error("the Narrator was handed the NPC's format directive")
	}
	if !strings.Contains(sys, ProseFormatNarration) {
		t.Error("the Narrator lost its own format directive")
	}
}

// personReminder is the whole reason this change survives an existing campaign, so its position
// is asserted rather than merely its presence: in the system prompt it measured 0/10 against a
// transcript already written in the first person, and on the last user message 10/10.
func TestThePersonReminderRidesOnTheLastMessageAfterTheTranscript(t *testing.T) {
	in := testNPCInput()
	in.History = []Exchange{
		{Role: "player", Content: "You look tired."},
		{Role: "npc", Content: `*I set the hammer down.* "Sleep is for other men."`},
	}
	msgs := NewNPC(nil).messages(in)

	last := msgs[len(msgs)-1]
	if last.Role != kobold.RoleUser {
		t.Fatalf("the request must end on a user turn, got %q", last.Role)
	}
	if !strings.Contains(last.Content, "Torvin") || !strings.Contains(last.Content, in.PlayerInput) {
		t.Fatal("the last message must carry both the player's line and the reminder")
	}
	if !strings.HasPrefix(last.Content, in.PlayerInput) {
		t.Error("the reminder must follow the player's line, not precede it")
	}
	// Nothing else may carry it: a copy in the system prompt is the version that measured 0/10.
	for _, m := range msgs[:len(msgs)-1] {
		if strings.Contains(m.Content, "never \"I\" or \"me\"") {
			t.Error("the reminder appears before the transcript, where it does not work")
		}
	}
}

func TestThePersonReminderIsSilentForAWalkOnWithNoName(t *testing.T) {
	in := testNPCInput()
	in.Name = ""
	msgs := NewNPC(nil).messages(in)
	if got := msgs[len(msgs)-1].Content; got != in.PlayerInput {
		t.Errorf("a nameless character's message was decorated anyway: %q", got)
	}
}

func TestTheNPCPromptCarriesWhatTheyAreWearing(t *testing.T) {
	in := testNPCInput()
	in.Gear = WornBlock("Torvin", []CarriedItem{
		{Name: "a mail shirt", States: []rules.Tag{{Slug: "broken", Label: "broken", Polarity: -1}}},
	})
	sys := NewNPC(nil).systemPrompt(in)
	if !strings.Contains(sys, "a mail shirt") {
		t.Error("the NPC is not told what they are wearing")
	}
	if !strings.Contains(sys, "What Torvin has on them") {
		t.Errorf("the gear section is unheaded or misnamed:\n%s", sys)
	}
}

func TestWornBlockAsksForTheOppositeOfGearBlock(t *testing.T) {
	items := []CarriedItem{{Name: "a scorched leather apron"}}
	worn, gear := WornBlock("Torvin", items), GearBlock("Kess", items)

	// The one difference that matters: the Narrator is told not to take stock, the character
	// is told to let it show. Sharing one function would have to pick one of those.
	if !strings.Contains(worn, "Let it show") {
		t.Error("WornBlock does not ask for the thing it exists to ask for")
	}
	if !strings.Contains(gear, "do not take stock") {
		t.Error("GearBlock lost the instruction that keeps a beat from becoming an inventory")
	}
}

func TestWornBlockSaysAMarkedThingDoesNotWork(t *testing.T) {
	sound := WornBlock("Torvin", []CarriedItem{{Name: "a smith's hammer"}})
	if strings.Contains(sound, "does not work as it should") {
		t.Error("nothing is marked, so nothing should be said to be failing")
	}

	marked := WornBlock("Torvin", []CarriedItem{
		{Name: "a mail shirt", States: []rules.Tag{{Slug: "broken", Label: "broken", Polarity: -1}}},
	})
	if !strings.Contains(marked, "broken") || !strings.Contains(marked, "does not work as it should") {
		t.Errorf("a marked thing must be said to fail, or it gets narrated working:\n%s", marked)
	}
}

// An empty list renders nothing at all, so section() drops the heading rather than leaving one
// with nothing under it — which is the invitation to invent that empty sections are avoided for.
func TestWornBlockIsEmptyWithNothingToWear(t *testing.T) {
	if got := WornBlock("Torvin", nil); got != "" {
		t.Errorf("expected nothing, got %q", got)
	}
	if got := WornBlock("Torvin", []CarriedItem{{Name: "   "}}); got != "" {
		t.Errorf("a nameless item should not produce a block: %q", got)
	}
}
