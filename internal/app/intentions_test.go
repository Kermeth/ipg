package app

import (
	"strings"
	"testing"

	"ipg/internal/store"
)

func TestCharacterIntentionsStayWithTheirOwner(t *testing.T) {
	f := newChatFixture(t)
	ctx, w := f.ctx, f.world.ID
	var ids []string
	for _, name := range []string{"Mira", "Odo"} {
		c, err := f.st.CreateCharacter(ctx, w, store.CharacterFields{Name: name}, "")
		must(t, err)
		_, err = f.chat.SetPresent(ctx, w, c.ID, true)
		must(t, err)
		ids = append(ids, c.ID)
	}
	const ferry, market, other = "get the medicine onto the last ferry", "keep the lease on the market stall", "sign the apprentice contract"
	a := NewArcService(f.chat)
	v, err := a.Add(ctx, w, ids[0], ArcRowInput{Kind: store.ArcWant, Text: ferry})
	must(t, err)
	if len(v.Live) != 1 {
		t.Fatal(v.Live)
	}
	row := v.Live[0].ID
	_, err = a.Add(ctx, w, ids[1], ArcRowInput{Kind: store.ArcWant, Text: market})
	must(t, err)
	check := func(who, expected string) {
		t.Helper()
		p, err := f.chat.Preview(ctx, w, who)
		must(t, err)
		body := joinMessages(p.Messages)
		for _, phrase := range []string{ferry, market, other} {
			want := 0
			if phrase == expected {
				want = 1
			}
			if strings.Count(body, phrase) != want {
				t.Errorf("%s visibility of %q, want %d", who, phrase, want)
			}
		}
	}
	check(ids[0], ferry)
	check(ids[1], market)
	check(NarratorID, "")
	_, err = f.st.StartScene(ctx, w, "")
	must(t, err)
	for _, id := range ids {
		_, err = f.chat.SetPresent(ctx, w, id, true)
		must(t, err)
	}
	check(ids[0], ferry)
	_, err = a.Save(ctx, w, row, ArcRowInput{Kind: store.ArcWant, Text: other})
	must(t, err)
	check(ids[0], other)
	check(ids[1], market)
	_, err = a.Delete(ctx, w, row)
	must(t, err)
	check(ids[0], "")
	check(ids[1], market)
}
