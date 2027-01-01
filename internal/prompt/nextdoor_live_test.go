package prompt

import (
	"context"
	"os"
	"slices"
	"testing"

	"ipg/internal/llm"
)

// TestLiveNextDoor asks the real model, a few times each, about somebody seen in the next room,
// who must stay there, and somebody who walks in from it, who must arrive.
func TestLiveNextDoor(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	client, err := llm.New(llm.Config{BaseURL: url, APIKey: os.Getenv("IPG_LLM_KEY"), ChatModel: os.Getenv("IPG_LLM_MODEL")})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		name, text string
		comes      bool
	}{
		{"seen", "*Through the open doorway of the living room, Tom is hunched over the coffee table, his face flushed. He gestures wildly with thick hands, nearly knocking over a half-empty bottle.*", false},
		{"heard", "\"You two making coffee?\" *Tom shouts from the other room. The sofa creaks under him.* \"Bring me one!\"", false},
		{"comes", "*Tom wanders in from the living room, yawning, and drops into the chair beside Rae.* \"Coffee?\"", true},
	} {
		in := TrackerInput{PlayerName: "Kim", Now: "Day 1, 08:01 (morning)", Place: "Kitchen",
			Present: []TrackedChar{{Name: "Kim", IsPlayer: true}, {Name: "Rae", Position: "at the kitchen table"}},
			Absent:  []string{"Tom"}, NextDoor: []PersonAt{{"Tom", "Living Room"}},
			New:   []Line{{Name: "Kim", Role: "player", Content: "I glance at the living room."}, {Name: "Narrator", Role: "narrator", Content: x.text}},
			Kinds: TrackerKinds{Time: true, Wardrobe: true, Relations: true, Presence: true, Positions: true}}
		msgs, grammar := BuildTracker(in)
		for range 3 {
			temp := 0.2
			res, err := client.Chat(context.Background(), llm.ChatRequest{Messages: msgs, MaxTokens: 700, Samplers: llm.Samplers{Temperature: &temp}, Grammar: grammar})
			if err != nil {
				t.Fatal(err)
			}
			d, err := ParseTracker(res.Text, in)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(d.Arrived, "Tom"); got != x.comes {
				t.Errorf("%s: arrived %v\n%s", x.name, d.Arrived, res.Text)
			} else {
				t.Logf("%s: right", x.name)
			}
		}
	}
}
