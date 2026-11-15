package app

import (
	"testing"

	"ipg/internal/store"
)

// TestLiveExampleWorld adds the shipped Spanish world, makes a player, begins the story and
// plays two turns, logging what a new user would read: where the opening sets the scene and
// with whom, the opening, and the replies, each with how Spanish it reads. It fails on errors,
// on a reply that breaks the reply rules, and on an opening or reply that reads as English.
func mustView(t *testing.T, r *liveRig, worldID string) ChatView {
	t.Helper()
	v, err := r.chat.View(r.ctx, worldID)
	if err != nil || v.OpeningHint == "" {
		t.Fatalf("view: %v, hint %q", err, v.OpeningHint)
	}
	return v
}

func TestLiveExampleWorld(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx := r.ctx
	w, err := NewWorldService(r.st).AddExample(ctx, "valdoria")
	if err != nil {
		t.Fatal(err)
	}
	lena, _ := r.st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Lena",
		Description: "Una joven exploradora humana, de pelo castaño corto y arco largo a la espalda, que acaba de llegar a las Marcas buscando fortuna."}, "")
	r.st.SetPlayer(ctx, w.ID, lena.ID)

	spanish := func(label, text string) {
		es, en := langWords(text)
		t.Logf("%s [es %d / en %d]:\n%s", label, es, en, text)
		if en > es {
			t.Errorf("%s reads as English", label)
		}
	}
	v, err := r.chat.Begin(ctx, w.ID, mustView(t, r, w.ID).OpeningHint)
	if err != nil {
		t.Fatal(err)
	}
	var here []string
	for _, c := range v.Cast {
		if c.Present {
			here = append(here, c.Name)
		}
	}
	place := ""
	if v.Location != nil {
		place = v.Location.Name
	}
	t.Logf("opening at %q with %v", place, here)
	spanish("opening", lastMsg(v).Content)
	for _, say := range []string{
		"*Me acerco y dejo la mochila en el suelo.* —Busco trabajo. ¿Qué hay que hacer por aquí?",
		"—He oído hablar de Durnhal. ¿Es verdad que nadie ha vuelto a entrar?",
	} {
		v, err = r.chat.Send(ctx, w.ID, say, "")
		if err != nil {
			t.Fatal(err)
		}
		m := lastMsg(v)
		checkReply(t, "reply", m)
		spanish(m.SpeakerName, m.Content)
	}
}
