package prompt

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGarmentStateReadsWhatModelsWrite(t *testing.T) {
	for in, want := range map[string]string{
		"worn": GarmentWorn, "On": GarmentWorn, "open": GarmentOpen, "unbuttoned": GarmentOpen,
		"pulled down": GarmentOpen, "off": GarmentOff, "removed": GarmentOff, "taken off": GarmentOff,
		"quitada": GarmentOff, "desabrochada": GarmentOpen, "torn": "", "": "",
	} {
		if got := GarmentState(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func TestClothesDecodeLeniently(t *testing.T) {
	var d struct {
		Minutes int     `json:"minutes"`
		Clothes Clothes `json:"clothes"`
	}
	// One entry of the wrong shape, and a name under another key.
	if err := json.Unmarshal([]byte(`{"minutes": 3, "clothes": ["shirt", {"name": "boots", "state": "off", "where": "by the door"}, 7]}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Minutes != 3 || len(d.Clothes) != 1 || d.Clothes[0].Item != "boots" || d.Clothes[0].Where != "by the door" {
		t.Fatalf("got %+v", d)
	}
	if err := json.Unmarshal([]byte(`{"clothes": {"shirt": "off", "skirt": "open"}}`), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Clothes) != 2 || d.Clothes[0].Item != "shirt" || d.Clothes[1].State != "open" {
		t.Fatalf("a map of item to state: %+v", d.Clothes)
	}
	if err := json.Unmarshal([]byte(`{"minutes": 2, "clothes": "her dress came off"}`), &d); err != nil || d.Minutes != 2 {
		t.Fatalf("a sentence for a list must not lose the answer: %v %+v", err, d)
	}
}

func TestParseClothes(t *testing.T) {
	got := parseClothes(Clothes{
		{Item: "...", State: "off", Where: "..."}, // the shape's placeholder
		{Item: "shirt", State: "taken off", Where: "on the floor"},
		{Item: "Shirt", State: "off"},                    // twice
		{Item: "skirt", State: "open", Where: "bunched"}, // where only for off
		{Item: "cum on her thigh", State: "worn"},        // not a garment
		{Item: "belt", State: "torn"},                    // no known state
	})
	if len(got) != 2 || got[0] != (Garment{Item: "shirt", State: GarmentOff, Where: "on the floor"}) || got[1] != (Garment{Item: "skirt", State: GarmentOpen}) {
		t.Fatalf("got %+v", got)
	}
}

func TestApplyClothes(t *testing.T) {
	cur := []Garment{
		{Item: "linen shirt", State: GarmentWorn},
		{Item: "wool skirt", State: GarmentWorn},
		{Item: "stockings", State: GarmentOff, Where: "on the bed", Scene: "s1"},
	}
	got := ApplyClothes(cur, []Garment{
		{Item: "shirt", State: GarmentOff, Where: "on the floor"},
		{Item: "white lace bra", State: GarmentOpen},
	}, "s2")
	want := []Garment{
		{Item: "linen shirt", State: GarmentOff, Where: "on the floor", Scene: "s2"},
		{Item: "wool skirt", State: GarmentWorn},
		{Item: "white lace bra", State: GarmentOpen, Scene: "s2"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v (the stockings came off in another scene)", i, got[i], want[i])
		}
	}
	// Putting it back on clears where.
	again := ApplyClothes(got, []Garment{{Item: "linen shirt", State: GarmentWorn}}, "s2")
	if again[0] != (Garment{Item: "linen shirt", State: GarmentWorn}) {
		t.Errorf("worn again: %+v", again[0])
	}
}

func TestOpenGarmentsCloseInALaterScene(t *testing.T) {
	cur := []Garment{
		{Item: "linen shirt", State: GarmentOpen, Scene: "s1"},
		{Item: "boots", State: GarmentOff, Where: "by the door", Scene: "s1"},
		{Item: "wool skirt", State: GarmentWorn},
	}
	if got := VisibleGarments(cur, "s1"); len(got) != 3 || got[0] != cur[0] {
		t.Fatalf("same scene: %+v", got)
	}
	got := VisibleGarments(cur, "s2")
	if len(got) != 2 || got[0] != (Garment{Item: "linen shirt", State: GarmentWorn}) || got[1] != cur[2] {
		t.Fatalf("a later scene does the shirt up and forgets the boots: %+v", got)
	}
	if cur[0].State != GarmentOpen {
		t.Error("VisibleGarments wrote to its input")
	}
	// A pass in the later scene starts from what shows there.
	next := ApplyClothes(cur, []Garment{{Item: "skirt", State: GarmentOpen}}, "s2")
	if len(next) != 2 || next[0] != (Garment{Item: "linen shirt", State: GarmentWorn}) || next[1] != (Garment{Item: "wool skirt", State: GarmentOpen, Scene: "s2"}) {
		t.Errorf("pass in s2: %+v", next)
	}
}

func TestApplyClothesCapDropsOffFirst(t *testing.T) {
	var cur []Garment
	cur = append(cur, Garment{Item: "old cloak", State: GarmentOff, Scene: "s"})
	for i := range MaxGarments - 1 {
		cur = append(cur, Garment{Item: "ring " + strings.Repeat("i", i+1), State: GarmentWorn})
	}
	got := ApplyClothes(cur, []Garment{{Item: "new hat", State: GarmentWorn}}, "s")
	if len(got) != MaxGarments || got[0].Item == "old cloak" {
		t.Fatalf("%d garments, first %q", len(got), got[0].Item)
	}
}

func TestSplitOutfitAndPhrase(t *testing.T) {
	gs := SplitOutfit("a linen shirt, a wool skirt and leather boots.")
	if len(gs) != 3 || gs[2].Item != "leather boots" || gs[0].State != GarmentWorn {
		t.Fatalf("got %+v", gs)
	}
	if es := SplitOutfit("una camisa de lino y botas"); len(es) != 2 {
		t.Fatalf("Spanish: %+v", es)
	}
	gs[0].State = GarmentOpen
	gs[1].State, gs[1].Where = GarmentOff, "on the chair"
	if got := OutfitPhrase(gs); got != "a linen shirt (open), leather boots" {
		t.Fatalf("phrase = %q", got)
	}
	if got := clothesText(gs); got != "wearing: a linen shirt (open), leather boots; taken off: a wool skirt (on the chair)" {
		t.Fatalf("text = %q", got)
	}
}

func TestDressLinesOnlyWhileClothesChange(t *testing.T) {
	calm := []Dress{{Name: "Mira", Garments: []Garment{{Item: "dress", State: GarmentWorn}}}}
	if DressLines(calm) != nil {
		t.Error("all worn: the trackers block carries clothes")
	}
	busy := append(calm, Dress{Name: "You", Garments: []Garment{{Item: "coat", State: GarmentOff, Where: "on the hook"}}})
	in := Input{Dress: DressLines(busy)}
	got := in.dressBlock()
	if !strings.HasPrefix(got, DressHeader) || !strings.Contains(got, "- Mira: wearing: dress") || !strings.Contains(got, "- You: wearing: nothing; taken off: coat (on the hook)") {
		t.Fatalf("got %q", got)
	}
}

func TestParseTrackerReadsClothes(t *testing.T) {
	in := TrackerInput{
		PlayerName: "You",
		Present:    []TrackedChar{{Name: "You", IsPlayer: true}, {Name: "Mira", Garments: []Garment{{Item: "linen shirt", State: GarmentWorn}}}},
		New:        []Line{{Name: "Mira", Content: "*She shrugs the shirt off.*"}},
		Kinds:      TrackerKinds{Wardrobe: true},
	}
	d, err := ParseTracker(`{"minutes":0,"arrived":[],"left":[],"characters":[{"name":"Mira","spot":null,"position":null,"clothes":[{"item":"shirt","state":"off","where":"on the floor"}],"gained":[],"lost":[],"mood":null,"relation":null,"closeness":0}]}`, in)
	if err != nil || len(d.Characters) != 1 || len(d.Characters[0].Clothes) != 1 || d.Characters[0].Clothes[0].Where != "on the floor" {
		t.Fatalf("got %+v, %v", d, err)
	}
	// An older answer's whole outfit is still read.
	d, err = ParseTracker(`{"characters":[{"name":"Mira","outfit":"a nightgown"}]}`, in)
	if err != nil || len(d.Characters) != 1 || d.Characters[0].Outfit == nil || *d.Characters[0].Outfit != "a nightgown" {
		t.Fatalf("outfit: %+v, %v", d, err)
	}
	// With the wardrobe off, nothing of it.
	in.Kinds.Wardrobe = false
	d, _ = ParseTracker(`{"characters":[{"name":"Mira","clothes":[{"item":"shirt","state":"off"}]}]}`, in)
	if len(d.Characters) != 0 {
		t.Fatalf("wardrobe off: %+v", d)
	}
}

func TestTrackerGrammarAndPromptAskForClothes(t *testing.T) {
	in := TrackerInput{PlayerName: "You", Present: []TrackedChar{{Name: "You", IsPlayer: true}}, Kinds: TrackerKinds{Wardrobe: true}}
	msgs, grammar := BuildTracker(in)
	if !strings.Contains(grammar, `"\"clothes\":" ws clothes`) || !strings.Contains(grammar, `gstate ::=`) || strings.Contains(grammar, `"\"outfit\":"`) {
		t.Fatalf("grammar:\n%s", grammar)
	}
	if !strings.Contains(msgs[0].Content, "- clothes:") || strings.Contains(msgs[0].Content, "- outfit:") {
		t.Fatalf("rules:\n%s", msgs[0].Content)
	}
	in.Shape = true
	msgs, _ = BuildTracker(in)
	if !strings.Contains(msgs[0].Content, `"clothes": [{"item"`) {
		t.Fatalf("shape:\n%s", msgs[0].Content)
	}
}
