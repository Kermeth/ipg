package app

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

func storyLines(texts ...string) []store.Message {
	var out []store.Message
	for _, t := range texts {
		out = append(out, store.Message{Role: store.RolePlayer, Content: "I wait."}, store.Message{Role: store.RoleNarrator, Content: t})
	}
	return out
}

func TestPlanBansKoboldBansRepeatsAndTheList(t *testing.T) {
	sc := scene{cast: []store.Character{{Name: "Mira"}}}
	o := SlopOptions{On: true, Auto: true, Phrases: []string{"ministrations"}}
	b := planBans(o, sc, storyLines(
		"*Heat pools low in her belly as Mira leans close.*",
		"*She sighs. Heat pools low in her belly again.*",
	), true)
	if !slices.Contains(b.auto, "heat pools low in her belly") {
		t.Fatalf("auto = %q", b.auto)
	}
	for _, want := range []string{"heat pools low in her belly", "ministrations"} {
		if !slices.Contains(b.tokens, want) {
			t.Errorf("tokens lack %q: %q", want, b.tokens)
		}
	}
	if len(b.note) != 0 {
		t.Errorf("KoboldCpp bans for real; no note: %q", b.note)
	}
	if got := banExtra(b)["banned_tokens"]; got == nil {
		t.Error("no banned_tokens field")
	}
}

func TestPlanBansElsewhereNotesAndCaps(t *testing.T) {
	var many []string
	for i := range 40 {
		many = append(many, "phrase number "+strings.Repeat("x", i+1))
	}
	b := planBans(SlopOptions{On: true, Phrases: many}, scene{}, nil, false)
	if len(b.tokens) != 0 || banExtra(b) != nil {
		t.Fatalf("no ban field off KoboldCpp: %q", b.tokens)
	}
	if len(b.note) != maxAvoidNote {
		t.Fatalf("note has %d phrases, cap %d", len(b.note), maxAvoidNote)
	}
}

func TestPlanBansOff(t *testing.T) {
	b := planBans(SlopOptions{On: false, Auto: true, Phrases: []string{"a mix of"}}, scene{}, storyLines("a b", "a b"), true)
	if len(b.all()) != 0 || banExtra(b) != nil {
		t.Fatalf("off bans nothing: %+v", b)
	}
}

func TestPlanBansReadsOnlyModelLines(t *testing.T) {
	h := []store.Message{
		{Role: store.RolePlayer, Content: "I trace the old scar on my wrist."},
		{Role: store.RolePlayer, Content: "I trace the old scar on my wrist."},
	}
	if b := planBans(SlopOptions{On: true, Auto: true}, scene{}, h, true); len(b.auto) != 0 {
		t.Fatalf("the player's own words are not the model's habits: %q", b.auto)
	}
}

func TestSlopOptionsClamped(t *testing.T) {
	o := SlopOptions{Phrases: []string{"  a   mix of ", "A mix of", "", strings.Repeat("x", maxSlopPhraseLen+1)}}.clamped()
	if !slices.Equal(o.Phrases, []string{"a mix of"}) {
		t.Fatalf("got %q", o.Phrases)
	}
}

func TestSendBansOnKoboldAndNotesElsewhere(t *testing.T) {
	for _, kobold := range []bool{true, false} {
		f := newChatFixture(t)
		if kobold {
			// The probe is cached; say what it would find on KoboldCpp.
			f.chat.settings.remember(f.chat.settings.llmClient(), llm.Info{Kobold: true}, nil)
		}
		if err := saveSlopOptions(f.ctx, f.st, SlopOptions{On: true, Auto: true, Phrases: []string{"ministrations"}}); err != nil {
			t.Fatal(err)
		}
		f.model.replies = []string{
			"*A cold wind bites at the shutters tonight.*",
			"*Again a cold wind bites at the shutters tonight.*",
			"*The lamp gutters.*",
		}
		for _, say := range []string{"I listen.", "I wait.", "I sleep."} {
			if _, err := f.chat.Send(f.ctx, f.world.ID, say, ""); err != nil {
				t.Fatal(err)
			}
		}
		last := f.model.lastRequest()
		banned, _ := last["banned_tokens"].([]any)
		var words []string
		for _, b := range banned {
			words = append(words, b.(string))
		}
		msgs, _ := last["messages"].([]any)
		all := ""
		for _, m := range msgs {
			c, _ := m.(map[string]any)["content"].(string)
			all += c + "\n"
		}
		if kobold {
			if !slices.ContainsFunc(words, func(w string) bool { return strings.Contains(w, "cold wind bites") }) || !slices.Contains(words, "ministrations") {
				t.Errorf("kobold ban list = %q", words)
			}
			if strings.Contains(all, prompt.AvoidHeader) {
				t.Error("kobold gets no note")
			}
		} else {
			if len(banned) != 0 {
				t.Errorf("no ban field elsewhere: %q", words)
			}
			if !strings.Contains(all, prompt.AvoidHeader) || !strings.Contains(all, "cold wind bites") {
				t.Errorf("note missing from the prompt:\n%s", all)
			}
		}
		pv, err := f.chat.Preview(f.ctx, f.world.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		if pv.Repeats != 1 || !slices.Contains(pv.Banned, "ministrations") || pv.BanMode == "" {
			t.Errorf("kobold=%v preview = %d %q %q", kobold, pv.Repeats, pv.Banned, pv.BanMode)
		}
	}
}
