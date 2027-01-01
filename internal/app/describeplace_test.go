package app

import (
	"slices"
	"testing"

	"ipg/internal/store"
)

func TestAPlaceGoneToIsDescribedFromTheStory(t *testing.T) {
	f := newChatFixture(t)
	ids := dungeon(t, f, 1)
	id := f.world.ID
	_, err := f.chat.Travel(f.ctx, id, ids["Village"], nil)
	must(t, err)
	v, err := f.chat.GoToNewPlace(f.ctx, id, "I go to the mill.", NewPlace{Name: "Mill"}, nil)
	must(t, err)
	mill := v.Location.ID
	at := func(id string) store.Location {
		l, err := f.st.Location(f.ctx, id)
		must(t, err)
		return l
	}
	say := func(role, text string) {
		t.Helper()
		sc, err := f.st.OpenScene(f.ctx, id)
		must(t, err)
		_, err = f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: id, SceneID: sc.ID, Role: role, SpeakerName: "x", Swipes: []string{text}})
		must(t, err)
	}
	const answer = `{"description":"A stone mill over a slow stream.","indoors":true,"spots":["millstone"]}`

	// Not before the story has told of it, nor while the arrival may still be regenerated.
	f.model.picks = []string{answer}
	must(t, f.chat.describeNext(f.ctx, id))
	say(store.RoleNarrator, "The mill creaks.")
	must(t, f.chat.describeNext(f.ctx, id))
	if at(mill).Description != "" || len(f.model.picks) != 1 {
		t.Fatal("described too soon")
	}
	say(store.RolePlayer, "I look at the wheel.")
	must(t, f.chat.describeNext(f.ctx, id))
	l := at(mill)
	if l.Description != "A stone mill over a slow stream." || !l.Indoors || !slices.Equal(l.Spots, []string{"millstone"}) {
		t.Fatalf("described: %+v", l)
	}
	if len(undescribed(f.ctx, f.st, id)) != 0 || at(ids["Village"]).Description != "" {
		t.Error("still waiting, or a place nobody asked about was described")
	}

	// One described by hand waits no more; an answer of no use is not asked for again.
	v, err = f.chat.GoToNewPlace(f.ctx, id, "", NewPlace{Name: "Ford"}, nil)
	must(t, err)
	must(t, f.st.UpdateLocation(f.ctx, v.Location.ID, "Ford", "Mine."))
	f.model.picks = []string{answer}
	must(t, f.chat.describeNext(f.ctx, id))
	if at(v.Location.ID).Description != "Mine." || len(f.model.picks) != 1 || len(undescribed(f.ctx, f.st, id)) != 0 {
		t.Error("a place described by hand was described again")
	}
	v, err = f.chat.GoToNewPlace(f.ctx, id, "", NewPlace{Name: "Barn"}, nil)
	must(t, err)
	say(store.RoleNarrator, "Hay.")
	say(store.RolePlayer, "I sit.")
	f.model.picks = []string{"no"}
	if err := f.chat.describeNext(f.ctx, id); err == nil || len(undescribed(f.ctx, f.st, id)) != 0 {
		t.Errorf("a useless answer: %v", err)
	}

	// Asked for, it is only suggested.
	f.model.picks = []string{answer}
	got, err := f.chat.DescribePlace(f.ctx, v.Location.ID, "", "older")
	must(t, err)
	if got.Description == "" || at(v.Location.ID).Description != "" {
		t.Errorf("suggested %+v", got)
	}
}
