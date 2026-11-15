package prompt

import (
	"context"
	"os"
	"strings"
	"testing"

	"ipg/internal/llm"
)

// TestLiveGarments runs the tracker pass over short scenes where clothes change, and checks
// each garment change the lines show is reported, and nothing else of the wardrobe is.
// Once with the grammar (KoboldCpp) and once with the stated shape and no grammar (as a
// hosted server sees it).
//
//	IPG_LLM_URL=http://localhost:5001 go test ./internal/prompt -run LiveGarments -v
func TestLiveGarments(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	client, err := llm.New(llm.Config{BaseURL: url, APIKey: os.Getenv("IPG_LLM_KEY"), ChatModel: os.Getenv("IPG_LLM_MODEL")})
	if err != nil {
		t.Fatal(err)
	}
	worn := func(items ...string) []Garment {
		var gs []Garment
		for _, it := range items {
			gs = append(gs, Garment{Item: it, State: GarmentWorn})
		}
		return gs
	}
	type want struct{ who, item, state, where string }
	cases := []struct {
		name    string
		present []TrackedChar
		lines   []Line
		want    []want
		// untouched names garments that must not be reported.
		untouched []string
	}{
		{
			name: "boots off, shirt opened",
			present: []TrackedChar{{Name: "You", IsPlayer: true, Garments: worn("travelling coat", "trousers")},
				{Name: "Mira", Garments: worn("linen shirt", "wool skirt", "leather boots")}},
			lines: []Line{{Name: "Mira", Role: LineCharacter,
				Content: "*Mira sits on the edge of the bed and tugs her boots off, setting them by the door. The room is stifling; she undoes the top buttons of her shirt.* \"Better.\""}},
			want:      []want{{"Mira", "leather boots", GarmentOff, "door"}, {"Mira", "linen shirt", GarmentOpen, ""}},
			untouched: []string{"wool skirt", "travelling coat", "trousers"},
		},
		{
			name: "the player hangs up a coat",
			present: []TrackedChar{{Name: "You", IsPlayer: true, Garments: worn("travelling coat", "trousers")},
				{Name: "Mira", Garments: worn("linen shirt", "wool skirt")}},
			lines: []Line{{Name: "You", Role: LinePlayer, Content: "I shrug off my coat and hang it on the hook by the fire."},
				{Name: "Mira", Role: LineCharacter, Content: "*Mira watches you, amused.* \"Staying a while, then?\""}},
			want:      []want{{"You", "travelling coat", GarmentOff, "hook"}},
			untouched: []string{"trousers", "linen shirt", "wool skirt"},
		},
		{
			name: "dressed again",
			present: []TrackedChar{{Name: "You", IsPlayer: true, Garments: worn("trousers")},
				{Name: "Mira", Garments: []Garment{{Item: "linen shirt", State: GarmentOff, Where: "on the floor"}, {Item: "wool skirt", State: GarmentWorn}}}},
			lines: []Line{{Name: "Mira", Role: LineCharacter,
				Content: "*Mira scoops her shirt off the floor, pulls it back on and buttons it up to the collar.* \"Someone's coming.\""}},
			want:      []want{{"Mira", "linen shirt", GarmentWorn, ""}},
			untouched: []string{"wool skirt", "trousers"},
		},
		{
			name: "Spanish: un vestido sobre la silla",
			present: []TrackedChar{{Name: "Tú", IsPlayer: true, Garments: worn("camisa", "pantalones")},
				{Name: "Lucía", Garments: worn("vestido azul", "sandalias")}},
			lines: []Line{{Name: "Lucía", Role: LineCharacter,
				Content: "*Lucía se quita el vestido azul por encima de la cabeza y lo deja doblado sobre la silla. Sigue con las sandalias puestas.* \"Hace demasiado calor.\""}},
			want:      []want{{"Lucía", "vestido azul", GarmentOff, "silla"}},
			untouched: []string{"sandalias", "camisa", "pantalones"},
		},
	}
	for _, mode := range []string{"grammar", "shape"} {
		passed, total := 0, 0
		for _, c := range cases {
			in := TrackerInput{PlayerName: c.present[0].Name, Present: c.present, New: c.lines,
				Kinds: TrackerKinds{Wardrobe: true}, Shape: mode == "shape"}
			msgs, grammar := BuildTracker(in)
			if mode == "shape" {
				grammar = ""
			}
			temp := 0.2
			res, err := client.Chat(context.Background(), llm.ChatRequest{Messages: msgs, MaxTokens: TrackerMaxTokens,
				Samplers: llm.Samplers{Temperature: &temp}, Grammar: grammar})
			if err != nil {
				t.Fatal(err)
			}
			d, err := ParseTracker(res.Text, in)
			if err != nil {
				t.Errorf("[%s] %s: %v\n%s", mode, c.name, err, res.Text)
				continue
			}
			// What the pass leaves each person wearing.
			after := map[string][]Garment{}
			for _, p := range c.present {
				after[p.Name] = p.Garments
			}
			for _, cd := range d.Characters {
				after[cd.Name] = ApplyClothes(after[cd.Name], cd.Clothes, "s")
			}
			ok := true
			for _, w := range c.want {
				i := garmentIndex(after[w.who], w.item)
				switch {
				case i < 0:
					ok = false
					t.Logf("[%s] %s: %s lost %q", mode, c.name, w.who, w.item)
				case after[w.who][i].State != w.state:
					ok = false
					t.Logf("[%s] %s: %s %q is %s, want %s", mode, c.name, w.who, w.item, after[w.who][i].State, w.state)
				case w.where != "" && !strings.Contains(strings.ToLower(after[w.who][i].Where), w.where):
					t.Logf("[%s] %s: %s %q where %q (wanted %q; not counted)", mode, c.name, w.who, w.item, after[w.who][i].Where, w.where)
				}
			}
			for _, cd := range d.Characters {
				for _, g := range cd.Clothes {
					for _, u := range c.untouched {
						if garmentIndex([]Garment{{Item: u}}, g.Item) >= 0 && g.State != GarmentWorn {
							ok = false
							t.Logf("[%s] %s: %s's %q reported %s", mode, c.name, cd.Name, g.Item, g.State)
						}
					}
				}
			}
			total++
			if ok {
				passed++
			}
			t.Logf("[%s] %s: ok=%v raw=%s", mode, c.name, ok, strings.Join(strings.Fields(res.Text), " "))
		}
		t.Logf("[%s] %d/%d cases right", mode, passed, total)
		if passed < total-1 {
			t.Errorf("[%s] only %d/%d cases right", mode, passed, total)
		}
	}
}
