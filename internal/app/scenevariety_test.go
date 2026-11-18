package app

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

func noPast() pastShown { return pastShown{keys: map[string]int{}, shapes: map[string]int{}} }

// Each hook card takes a shape its kind can be played as, no two cards alike; follow keeps none.
func TestAssignShapesFitAndDiffer(t *testing.T) {
	for seed := uint64(0); seed < 50; seed++ {
		rng := rand.New(rand.NewPCG(seed, 1))
		bs := []prompt.SceneHook{{Kind: prompt.HookFollow}, {Kind: prompt.HookBond}, {Kind: prompt.HookMiss}}
		assignShapes(bs, "", nil, noPast(), rng)
		if bs[0].Shape != "" {
			t.Fatalf("follow shaped %q", bs[0].Shape)
		}
		if !slices.Contains(shapeFits[prompt.HookBond], bs[1].Shape) || !slices.Contains(shapeFits[prompt.HookMiss], bs[2].Shape) {
			t.Fatalf("seed %d: shapes do not fit: %q %q", seed, bs[1].Shape, bs[2].Shape)
		}
		if bs[1].Shape == bs[2].Shape {
			t.Fatalf("seed %d: both %q", seed, bs[1].Shape)
		}
	}
	// Over many presses a kind is played several ways, not one.
	seen := map[string]bool{}
	for seed := uint64(0); seed < 40; seed++ {
		bs := []prompt.SceneHook{{Kind: prompt.HookThread}}
		assignShapes(bs, "", nil, noPast(), rand.New(rand.NewPCG(seed, 2)))
		seen[bs[0].Shape] = true
	}
	if len(seen) < 3 {
		t.Errorf("thread shapes over 40 presses: %v", seen)
	}
}

// A shape on screen or shown at recent scene ends gives way; a mood is every card's.
func TestAssignShapesAvoidAndMood(t *testing.T) {
	past := noPast()
	past.shapes[prompt.ShapeCozy] = 2
	past.shapes[prompt.ShapeRomance] = 1
	bs := []prompt.SceneHook{{Kind: prompt.HookBond}}
	assignShapes(bs, "", []string{prompt.ShapeDrama}, past, nil)
	if bs[0].Shape != prompt.ShapeComedy {
		t.Errorf("bond with cozy and romance shown, drama on screen = %q, want comedy", bs[0].Shape)
	}
	// Every fitting shape taken: any other shape rather than a repeat.
	taken := append([]string(nil), shapeFits[prompt.HookMiss]...)
	bs = []prompt.SceneHook{{Kind: prompt.HookMiss}}
	assignShapes(bs, "", taken, noPast(), nil)
	if bs[0].Shape == "" || slices.Contains(taken, bs[0].Shape) {
		t.Errorf("miss with its shapes taken = %q", bs[0].Shape)
	}
	bs = []prompt.SceneHook{{Kind: prompt.HookFollow}, {Kind: prompt.HookMiss}}
	assignShapes(bs, prompt.ShapeRomance, nil, noPast(), nil)
	if bs[0].Shape != prompt.ShapeRomance || bs[1].Shape != prompt.ShapeRomance {
		t.Errorf("mood = %+v", bs)
	}
	if validMood("bogus") != "" || validMood(prompt.ShapeCozy) != prompt.ShapeCozy {
		t.Error("validMood")
	}
}

// What earlier scene ends showed gives way to other material; this scene's own presses do not
// count (Avoid handles them), and a mood favours the hooks it fits.
func TestFreshenAndShownRecord(t *testing.T) {
	cards := func(keys ...string) []prompt.SceneCard {
		var out []prompt.SceneCard
		for _, k := range keys {
			out = append(out, prompt.SceneCard{Hook: prompt.SceneHook{Key: k, Shape: prompt.ShapeAction}})
		}
		return out
	}
	var ends []shownEnd
	ends = noteShown(ends, "s1", cards("follow", "thread:a"))
	ends = noteShown(ends, "s2", cards("thread:a"))
	ends = noteShown(ends, "s3", cards("want:m"))
	ends = noteShown(ends, "s3", cards("want:m", "bond:x"))
	if len(ends) != 3 || slices.Contains(ends[0].Keys, "follow") || len(ends[2].Keys) != 2 {
		t.Fatalf("record = %+v", ends)
	}
	past := recentShown(ends, "s3")
	if past.keys["thread:a"] != 2 || past.keys["want:m"] != 0 || past.shapes[prompt.ShapeAction] != 2 {
		t.Errorf("past = %+v", past)
	}
	for _, sc := range []string{"s4", "s5", "s6"} {
		ends = noteShown(ends, sc, cards("x"))
	}
	if len(ends) != shownScenes || ends[0].Scene != "s3" {
		t.Errorf("kept %d ends from %s", len(ends), ends[0].Scene)
	}

	cands := []hookCand{hk("thread:a", prompt.HookThread, 3.5), hk("want:m", prompt.HookWant, 3), hk("bond:x", prompt.HookBond, 2.5)}
	got := keysOf(pickBriefs(freshen(cands, past, "", nil), SceneRequest{Only: "hook"}))
	if got != "want:m" {
		t.Errorf("after thread:a shown twice = %s", got)
	}
	got = keysOf(pickBriefs(freshen(cands, noPast(), prompt.ShapeCozy, nil), SceneRequest{Only: "hook"}))
	if got != "want:m" {
		t.Errorf("cozy mood = %s, want the want (cozy fits it, not the thread)", got)
	}
	// A miss is never cozy: under that mood even the best-scored miss gives way.
	cands = append(cands, hk("miss:x", prompt.HookMiss, 4.5))
	if got = keysOf(pickBriefs(freshen(cands, noPast(), prompt.ShapeCozy, nil), SceneRequest{Only: "hook"})); got != "want:m" {
		t.Errorf("cozy mood with a miss = %s", got)
	}
}

// Places no scene has been set at become hooks; here and visited places do not.
func TestPlaceHooks(t *testing.T) {
	locs := []store.Location{{ID: "a", Name: "Eel"}, {ID: "b", Name: "Ruins", Description: "Broken pillars."}, {ID: "c", Name: "Temple"}}
	scenes := []store.SceneListing{{LocationID: "c"}}
	got := placeHooks(locs, scenes, "a", nil)
	if len(got) != 1 || got[0].hook.Key != "place:b" || got[0].hook.Place != "Ruins" || len(got[0].hook.Facts) != 1 {
		t.Errorf("place hooks = %+v", got)
	}
}

// The brief tells the model the shape and fills the place.
func TestBriefTextCarriesShape(t *testing.T) {
	msgs, _ := prompt.BuildSceneCards(prompt.SceneCardsInput{PlayerName: "Aria", Briefs: []prompt.SceneHook{
		{Key: "follow", Kind: prompt.HookFollow, Shape: prompt.ShapeComedy},
		{Key: "place:b", Kind: prompt.HookPlace, Label: "Ruins", Place: "Ruins", Shape: prompt.ShapeDiscovery},
	}})
	u := msgs[1].Content
	for _, want := range []string{"Shape: comedy, a light, funny scene", "The scene opens at Ruins", "Shape: discovery"} {
		if !strings.Contains(u, want) {
			t.Errorf("brief lacks %q:\n%s", want, u)
		}
	}
}
