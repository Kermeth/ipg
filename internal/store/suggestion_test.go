package store

import (
	"context"
	"testing"
)

func TestMentionPersonRolesAndScenes(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w, err := st.CreateWorld(ctx, "W", "")
	if err != nil {
		t.Fatal(err)
	}
	anchor, _ := st.CreateLocation(ctx, w.ID, "Rusty Anchor", "", 0, 0)
	gull, _ := st.CreateLocation(ctx, w.ID, "Salt Gull", "", 10, 0)
	s1, _ := st.StartScene(ctx, w.ID, anchor.ID)
	s2, _ := st.StartScene(ctx, w.ID, anchor.ID)

	at := func(loc, scene string) PersonMention {
		return PersonMention{WorldID: w.ID, Role: "innkeeper", LocationID: loc, SceneID: scene, Note: "pours ale", Create: true}
	}
	a, err := st.MentionPerson(ctx, at(anchor.ID, s1.ID))
	if err != nil {
		t.Fatal(err)
	}
	// Twice in one scene is one scene; a second scene counts.
	if a, err = st.MentionPerson(ctx, at(anchor.ID, s1.ID)); err != nil || a.Mentions != 2 || a.Scenes != 1 {
		t.Fatalf("same scene: %+v %v", a, err)
	}
	if a, err = st.MentionPerson(ctx, at(anchor.ID, s2.ID)); err != nil || a.Scenes != 2 {
		t.Fatalf("second scene: %+v %v", a, err)
	}
	// Another inn's innkeeper is somebody else.
	b, err := st.MentionPerson(ctx, at(gull.ID, s2.ID))
	if err != nil || b.ID == a.ID || b.Mentions != 1 {
		t.Fatalf("other inn: %+v %v", b, err)
	}
	// A role needs a place.
	if _, err := st.MentionPerson(ctx, PersonMention{WorldID: w.ID, Role: "innkeeper", Create: true}); err != ErrNotFound {
		t.Errorf("placeless role: %v", err)
	}
	// Named at last: Bram takes the Anchor's innkeeper over, with its counts.
	bram, err := st.MentionPerson(ctx, PersonMention{WorldID: w.ID, Name: "Bram", Role: "innkeeper",
		LocationID: anchor.ID, SceneID: s2.ID, Create: true, Takes: a.ID})
	if err != nil || bram.ID != a.ID || bram.Name != "Bram" || bram.Mentions != 4 || bram.Scenes != 2 {
		t.Fatalf("named: %+v %v", bram, err)
	}
	// Without Create an unknown name is not made.
	if _, err := st.MentionPerson(ctx, PersonMention{WorldID: w.ID, Name: "Nobody", SceneID: s1.ID}); err != ErrNotFound {
		t.Errorf("not created: %v", err)
	}
	gs, err := st.Suggestions(ctx, w.ID)
	if err != nil || len(gs) != 2 {
		t.Fatalf("suggestions = %+v %v", gs, err)
	}
}
