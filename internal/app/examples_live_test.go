package app

import (
	"testing"

	"ipg/internal/store"
)

// TestLiveExampleWorld adds the shipped world in each language, makes a player, begins the story and
// plays two turns, logging what a new user would read: where the opening sets the scene and
// with whom, the opening, and the replies, each with how much of either language it holds. It fails on errors,
// on a reply that breaks the reply rules, and on an opening or reply in the other language.
func mustView(t *testing.T, r *liveRig, worldID string) ChatView {
	t.Helper()
	v, err := r.chat.View(r.ctx, worldID)
	if err != nil || v.OpeningHint == "" {
		t.Fatalf("view: %v, hint %q", err, v.OpeningHint)
	}
	return v
}

func TestLiveExampleWorld(t *testing.T) {
	t.Run("es", func(t *testing.T) {
		playExample(t, "valdoria", false,
			"Una joven exploradora humana, de pelo castaño corto y arco largo a la espalda, que acaba de llegar a las Marcas buscando fortuna.",
			"*Me acerco y dejo la mochila en el suelo.* —Busco trabajo. ¿Qué hay que hacer por aquí?",
			"—He oído hablar de Durnhal. ¿Es verdad que nadie ha vuelto a entrar?")
	})
	t.Run("en", func(t *testing.T) {
		playExample(t, "valdoria-en", true,
			"A young human scout with short brown hair and a longbow on her back, newly arrived in the Marches to seek her fortune.",
			"*I walk over and set my pack on the floor.* \"I'm looking for work. What needs doing around here?\"",
			"\"I've heard about Durnhal. Is it true nobody has gone back in?\"")
	})
}

func playExample(t *testing.T, id string, english bool, about string, says ...string) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx := r.ctx
	w, err := NewWorldService(r.st).AddExample(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	lena, _ := r.st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Lena", Description: about}, "")
	r.st.SetPlayer(ctx, w.ID, lena.ID)

	reads := func(label, text string) {
		es, en := langWords(text)
		t.Logf("%s [es %d / en %d]:\n%s", label, es, en, text)
		if es != en && (en > es) != english {
			t.Errorf("%s reads as the other language", label)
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
	reads("opening", lastMsg(v).Content)
	for _, say := range says {
		v, err = r.chat.Send(ctx, w.ID, say, "")
		if err != nil {
			t.Fatal(err)
		}
		m := lastMsg(v)
		checkReply(t, "reply", m)
		reads(m.SpeakerName, m.Content)
	}
}
