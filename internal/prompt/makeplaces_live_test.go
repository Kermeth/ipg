package prompt

import (
	"context"
	"os"
	"strings"
	"testing"

	"ipg/internal/llm"
)

// TestLiveOrdinaryRooms checks that a place has the rooms its kind cannot do without: asked for an
// apartment, Gemma 4 26B once made a bar and a skyline balcony, and no kitchen or bathroom.
// IPG_INVENT picks cases by name.
func TestLiveOrdinaryRooms(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL is not set")
	}
	client, err := llm.New(llm.Config{BaseURL: url, APIKey: os.Getenv("IPG_LLM_KEY"), ChatModel: os.Getenv("IPG_LLM_MODEL")})
	if err != nil {
		t.Fatal(err)
	}
	const city = "A big modern city by the sea: glass towers, old quarters, rain and neon."
	for _, x := range []struct {
		name, world, idea, size string
		// needs are the rooms, each by any of the words that name it.
		needs [][]string
	}{
		{"flat", city, "a luxurious apartment high up in a tower", SizeSmall,
			[][]string{{"kitchen"}, {"bath", "shower", "washroom"}, {"bedroom", "suite", "sleeping"}, {"living", "lounge", "sitting", "salon"}}},
		{"home", city, "Kim's apartment", SizeMedium,
			[][]string{{"kitchen"}, {"bath", "shower", "washroom"}, {"bedroom", "suite", "sleeping"}, {"living", "lounge", "sitting", "salon"}}},
		{"inn", "A rainy fantasy coast of fishing villages and old ruins.", "a roadside inn", SizeMedium,
			[][]string{{"kitchen"}, {"common", "tap", "bar"}, {"guest", "bunk", "sleeping", "dormitory"}, {"stable", "yard", "cellar", "pantry", "store"}}},
		{"dungeon", "A rainy fantasy coast of fishing villages and old ruins.", "a flooded crypt where drowned sailors are buried", SizeSmall, nil},
	} {
		if only := os.Getenv("IPG_INVENT"); only != "" && !strings.Contains(only, x.name) {
			continue
		}
		in := MakePlacesInput{WorldName: "Test", WorldDescription: x.world, Idea: x.idea, Size: x.size}
		msgs, grammar := BuildMakePlaces(in)
		temp := 0.9
		res, err := client.Chat(context.Background(), llm.ChatRequest{Messages: msgs, MaxTokens: MakePlacesMaxTokens(x.size),
			Samplers: llm.Samplers{Temperature: &temp}, Grammar: grammar})
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseMakePlaces(res.Text, in)
		if err != nil {
			t.Errorf("%s: %v", x.name, err)
			continue
		}
		var names []string
		for _, r := range got.Rooms {
			names = append(names, r.Name)
		}
		t.Logf("%s: %s: %s", x.name, got.Name, strings.Join(names, " | "))
		if x.name == "dungeon" {
			for _, r := range got.Rooms {
				t.Logf("  %s: %s", r.Name, r.About)
			}
		}
		// What the model said the place needs, and what it called each room, are only in the raw answer.
		if _, needs, ok := strings.Cut(res.Text, `"needs"`); ok {
			needs, _, _ = strings.Cut(needs, "]")
			t.Logf("  needs%s]", needs)
		}
		var kinds []string
		for _, k := range strings.Split(res.Text, `"kind"`)[1:] {
			if parts := strings.SplitN(k, `"`, 3); len(parts) == 3 {
				kinds = append(kinds, parts[1])
			}
		}
		t.Logf("  kinds: %s", strings.Join(kinds, " | "))
		all := strings.ToLower(strings.Join(append(names, kinds...), " | "))
		// "I go to the kitchen" offers the move only when the room is called that.
		if x.name == "flat" && !strings.Contains(strings.ToLower(strings.Join(names, " | ")), "kitchen") {
			t.Errorf("%s: the kitchen is called something else", x.name)
		}
		for _, need := range x.needs {
			found := false
			for _, w := range need {
				found = found || strings.Contains(all, w)
			}
			if !found {
				t.Errorf("%s: no %s", x.name, need[0])
			}
		}
	}
}
