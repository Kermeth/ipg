package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

func TestGarmentsTrackedPieceByPiece(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	// A card's outfit phrase is split into garments when first read.
	if err := f.st.SetState(f.ctx, store.CharacterState{CharacterID: mira.ID, Outfit: "a linen shirt, a wool skirt and boots"}); err != nil {
		t.Fatal(err)
	}
	v, err := f.chat.Trackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gs := trackerByName(v, "Mira").State.Garments; len(gs) != 3 || gs[0].Item != "a linen shirt" {
		t.Fatalf("split outfit = %+v", gs)
	}

	f.model.replies = []string{"*Mira tugs her boots off and unlaces her shirt.*"}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "I stoke the fire.", NarratorID); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{`{"minutes": 2, "arrived": [], "left": [], "characters": [{"name": "Mira", "spot": null, "position": null,
		"clothes": [{"item": "boots", "state": "off", "where": "by the hearth"}, {"item": "shirt", "state": "open", "where": null}],
		"gained": [], "lost": [], "mood": null, "relation": null, "closeness": 0}]}`}
	v, err = f.chat.UpdateTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	st := trackerByName(v, "Mira").State
	if st.Outfit != "a linen shirt (open), a wool skirt" || len(st.Garments) != 3 || st.Garments[2] != (store.Garment{Item: "boots", State: "off", Where: "by the hearth"}) {
		t.Fatalf("after the pass: %+v", st)
	}

	// Clothes changing: what everyone wears rides at depth 0, and the trackers block leaves it out.
	f.model.replies = []string{"*The fire crackles.*"}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "I wait.", NarratorID); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(f.model.lastRequest()["messages"])
	msgs := string(raw)
	if !strings.Contains(msgs, "- Mira: wearing: a linen shirt (open), a wool skirt; taken off: boots (by the hearth)") {
		t.Errorf("dress block missing: %s", msgs)
	}
	if strings.Contains(msgs, "Mira — wearing") {
		t.Errorf("clothes twice: %s", msgs)
	}

	// Undo brings the outfit back whole.
	v, err = f.chat.UndoTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st := trackerByName(v, "Mira").State; st.Outfit != "a linen shirt, a wool skirt and boots" || len(st.Garments) != 3 || st.Garments[2].State != "worn" {
		t.Fatalf("after undo: %+v", st)
	}
}

func TestGarmentsOffStayInTheirScene(t *testing.T) {
	st := store.CharacterState{
		Garments:      []store.Garment{{Item: "cloak", State: "off", Where: "on the hook"}, {Item: "dress", State: "worn"}},
		GarmentsScene: "scene-a",
	}
	if gs := visibleGarments(st, "scene-a"); len(gs) != 2 {
		t.Fatalf("same scene: %+v", gs)
	}
	if gs := visibleGarments(st, "scene-b"); len(gs) != 1 || gs[0].Item != "dress" {
		t.Fatalf("a later scene forgets the cloak on the hook: %+v", gs)
	}
}

func TestGarmentsOpenCloseInALaterScene(t *testing.T) {
	st := store.CharacterState{
		Garments: []store.Garment{
			{Item: "linen shirt", State: "open"}, {Item: "boots", State: "off", Where: "by the door"}, {Item: "skirt", State: "worn"},
		},
		GarmentsScene: "scene-a",
		Outfit:        "linen shirt (open), skirt",
	}
	if gs := visibleGarments(st, "scene-a"); len(gs) != 3 || gs[0].State != "open" {
		t.Fatalf("same scene: %+v", gs)
	}
	if got := visibleOutfit(st, "scene-a"); got != st.Outfit {
		t.Errorf("same scene outfit = %q", got)
	}
	if gs := visibleGarments(st, "scene-b"); len(gs) != 2 || gs[0] != (prompt.Garment{Item: "linen shirt", State: "worn"}) {
		t.Fatalf("a later scene does the shirt up: %+v", gs)
	}
	if got := visibleOutfit(st, "scene-b"); got != "linen shirt, skirt" {
		t.Errorf("later scene outfit = %q", got)
	}
	// With nothing open the stored phrase stands, never respelt from a split.
	plain := store.CharacterState{Outfit: "a shirt and boots"}
	if got := visibleOutfit(plain, "scene-b"); got != plain.Outfit {
		t.Errorf("plain outfit = %q", got)
	}
}

func TestNewSceneClosesAnOpenShirt(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	if _, err := f.chat.SaveState(f.ctx, f.world.ID, mira.ID, StateInput{Garments: []store.Garment{
		{Item: "linen shirt", State: "open"}, {Item: "wool skirt", State: "worn"},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.StartScene(f.ctx, f.world.ID, ""); err != nil {
		t.Fatal(err)
	}
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)

	v, err := f.chat.Trackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st := trackerByName(v, "Mira").State; st.Outfit != "linen shirt, wool skirt" || st.Garments[0].State != "worn" {
		t.Fatalf("new scene shows: %+v", st)
	}
	if wearing, err := trackedOutfit(f.ctx, f.st, mira); err != nil || wearing != "linen shirt, wool skirt" {
		t.Errorf("image prompts read %q, %v", wearing, err)
	}
	// Hidden by the stamp, not by a write.
	states, _ := f.st.States(f.ctx, f.world.ID)
	if states[mira.ID].Garments[0].State != "open" {
		t.Errorf("the stored state was rewritten: %+v", states[mira.ID])
	}

	f.model.replies = []string{"*Morning light.*"}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "I wake.", NarratorID); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(f.model.lastRequest()["messages"])
	if msgs := string(raw); strings.Contains(msgs, "(open)") || strings.Contains(msgs, prompt.DressHeader) || !strings.Contains(msgs, "linen shirt") {
		t.Errorf("the prompt still has the shirt open: %s", msgs)
	}
}

func TestHandEditedGarments(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	v, err := f.chat.SaveState(f.ctx, f.world.ID, mira.ID, StateInput{Garments: []store.Garment{
		{Item: " silk  robe ", State: "open", Where: "ignored"},
		{Item: "slippers", State: "off", Where: "under the bed"},
		{Item: "", State: "worn"},
		{Item: "ring", State: "sparkling"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	st := trackerByName(v, "Mira").State
	if st.Outfit != "silk robe (open)" || len(st.Garments) != 2 || st.Garments[0].Where != "" || st.Garments[1].Where != "under the bed" {
		t.Fatalf("hand edit: %+v", st)
	}
	// An outfit typed as a phrase, with no garments, starts the list over.
	v, _ = f.chat.SaveState(f.ctx, f.world.ID, mira.ID, StateInput{Outfit: "travelling clothes"})
	if gs := trackerByName(v, "Mira").State.Garments; len(gs) != 1 || gs[0].Item != "travelling clothes" {
		t.Fatalf("phrase: %+v", gs)
	}
}

func TestGarmentsSceneSurvivesExport(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	v, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.SetState(f.ctx, store.CharacterState{CharacterID: mira.ID,
		Garments: []store.Garment{{Item: "cloak", State: "off", Where: "on the hook"}}, GarmentsScene: v.SceneID}); err != nil {
		t.Fatal(err)
	}
	arch, err := f.st.ExportWorld(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	st2, err := store.Open(filepath.Join(t.TempDir(), "other.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	w2, err := st2.ImportWorld(f.ctx, arch)
	if err != nil {
		t.Fatal(err)
	}
	chars, _ := st2.Characters(f.ctx, w2)
	states, _ := st2.States(f.ctx, w2)
	scene, _ := st2.OpenScene(f.ctx, w2)
	for _, c := range chars {
		if c.Name != "Mira" {
			continue
		}
		s := states[c.ID]
		if s.GarmentsScene != scene.ID || len(visibleGarments(s, scene.ID)) != 1 {
			t.Fatalf("imported: %+v (scene %s)", s, scene.ID)
		}
		return
	}
	t.Fatal("Mira not imported")
}
