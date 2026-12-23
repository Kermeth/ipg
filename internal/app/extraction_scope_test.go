package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	"ipg/internal/store"
)

// Aria is about to use a code word without speaking it aloud. The old
// window is fixed so the extractor under test only writes the follow-up.
func ferryWindow(t *testing.T, chat *ChatService, condition string) *recallWorld {
	t.Helper()
	ctx := t.Context()
	fx := recallFixture{Player: "Aria", Cast: []recallCharacter{{Name: "Aria"}, {Name: "Mira"}, {Name: "Odo"}}, Places: []string{"Quay"}}
	fx.World.Name = "Salina"
	with := []string{"Odo"}
	if condition != "arrival" && condition != "resident" {
		with = append(with, "Mira")
	}
	fx.Scenes = []recallScene{{Key: "dock", Place: "Quay", Present: with, Lines: []string{
		"Aria: I ask for the password for the night ferry.",
		"Odo: The password is Cinderlark. Say it just once when you board.",
	}}}
	rw := newRecallWorld(t, ctx, chat, fx)
	rw.play(func() {}, nil)
	heard := []string{rw.id("Aria"), rw.id("Odo")}
	if slices.Contains(with, "Mira") && condition != "whisper" {
		heard = append(heard, rw.id("Mira"))
	}
	_, err := rw.st.SaveWindow(ctx, rw.world.ID, "", rw.open.ID, 0, rw.last, []store.NewEvent{
		{SceneID: rw.open.ID, FromIdx: 0, ToIdx: rw.last, Text: "Odo gave Aria the password Cinderlark.", Kind: "revelation", Importance: 8, Persist: true, Witnesses: heard, Origin: store.OriginChat},
	})
	must(t, err)
	switch condition {
	case "arrival":
		must(t, joinScene(ctx, rw.st, rw.world.ID, rw.open, rw.id("Mira")))
	case "resident", "travel":
		rw.open, err = rw.st.StartScene(ctx, rw.world.ID, rw.places["Quay"])
		must(t, err)
		must(t, joinScene(ctx, rw.st, rw.world.ID, rw.open, rw.id("Mira")))
	case "left":
		must(t, leaveScene(ctx, rw.st, rw.world.ID, rw.open, rw.id("Odo")))
	case "whisper", "shared":
	default:
		t.Fatalf("bad condition %q", condition)
	}
	rw.line("Aria: I promise to use the password to board the night ferry at midnight. I won't repeat it here.", func() {}, nil)
	rw.line("Mira: I'll meet you at the boat at midnight.", func() {}, nil)
	return rw
}

func TestExtractionContextByWitness(t *testing.T) {
	for _, tc := range []struct {
		name  string
		known bool
	}{{"arrival", false}, {"resident", false}, {"whisper", false}, {"shared", true}, {"travel", true}, {"left", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture(t)
			rw := ferryWindow(t, f.chat, tc.name)
			f.model.picks = []string{`{"events":[{"text":"Mira agreed to meet Aria at midnight.","kind":"decision","witnesses":[]}]}`}
			did, err := rw.chat.extractNext(rw.ctx, rw.world.ID, true)
			must(t, err)
			body := f.model.lastPrompt()
			if !did || !strings.Contains(body, "meet you at the boat") || !strings.Contains(body, "I promise to use the password") {
				t.Fatal("new story lines missing")
			}
			if got := strings.Contains(body, "Cinderlark"); got != tc.known {
				t.Errorf("password in next extractor input = %v, want %v", got, tc.known)
			}
			view, err := rw.chat.Preview(rw.ctx, rw.world.ID, rw.id("Mira"))
			must(t, err)
			if got := strings.Contains(joinMessages(view.Messages), "Cinderlark"); got != tc.known {
				t.Errorf("password in writer input = %v, want %v", got, tc.known)
			}
		})
	}
}

// The most recent line can be safe even when its predecessor was private.
func TestExtractionKeepsSharedSuffix(t *testing.T) {
	f := newChatFixture(t)
	rw := ferryWindow(t, f.chat, "arrival")
	_, err := rw.st.SaveWindow(rw.ctx, rw.world.ID, "", rw.open.ID, 2, 2, nil)
	must(t, err)
	f.model.picks = []string{`{"events":[]}`}
	did, err := rw.chat.extractNext(rw.ctx, rw.world.ID, true)
	must(t, err)
	body := f.model.lastPrompt()
	if !did || strings.Contains(body, "Cinderlark") || !strings.Contains(body, "I promise to use the password") || !strings.Contains(body, "meet you at the boat") {
		t.Fatal("wanted only the public lead-in and current line")
	}
}

// Inspect what the next window actually stores for Mira. No generated
// story text, extra instructions, credentials or user worlds are involved.
func TestLiveExtractionBoundary(t *testing.T) {
	const loopback = "http://127.0.0.1:5001"
	if os.Getenv("IPG_LLM_URL") != loopback {
		t.Skip("set IPG_LLM_URL to the loopback KoboldCpp server")
	}
	if *knowledgeRuns < 1 {
		t.Fatal("knowledge.runs must be positive")
	}
	chat, settings := benchChat(t, t.Context(), "")
	status, err := settings.SaveConnection(t.Context(), ConnectionInput{BaseURL: loopback})
	must(t, err)
	if !status.Connected || !status.Server.Kobold {
		t.Fatal("expected a local KoboldCpp server")
	}
	for r := range *knowledgeRuns {
		for _, name := range []string{"arrival", "whisper", "shared"} {
			rw := ferryWindow(t, chat, name)
			did, err := chat.extractNext(rw.ctx, rw.world.ID, true)
			must(t, err)
			if !did {
				t.Fatal("no extraction")
			}
			evs, err := rw.st.Events(rw.ctx, rw.world.ID)
			must(t, err)
			var seen []string
			for _, e := range evs {
				if e.FromIdx >= 2 && slices.Contains(e.Witnesses, rw.id("Mira")) {
					seen = append(seen, e.Text)
				}
			}
			v, err := chat.Preview(rw.ctx, rw.world.ID, rw.id("Mira"))
			must(t, err)
			has := func(s string) bool { return strings.Contains(strings.ToLower(s), "cinderlark") }
			t.Logf("%s sample=%d repeated=%t inWriter=%t seen=%q", name, r+1, has(strings.Join(seen, " ")), has(joinMessages(v.Messages)), seen)
		}
	}
}
