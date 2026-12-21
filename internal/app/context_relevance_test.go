package app

import (
	"strings"
	"testing"

	"ipg/internal/store"
)

// The standard recall bench searches the question alone. Exercise the
// generation path with the preceding dialogue still in the search.
func TestContextRelevance(t *testing.T) {
	for _, story := range []string{"caravan", "marea"} {
		t.Run(story, func(t *testing.T) {
			ctx := t.Context()
			fx, fz := loadRecallFixture(t, story)
			chat, _ := benchChat(t, ctx, "")
			rw := newRecallWorld(t, ctx, chat, fx)
			at := casesAt(t, fx)
			checked := false
			rw.play(rw.frozenCatchUp(fz), func(id string) {
				for _, c := range at[id] {
					if c.ID != "paraphrase-tess" && c.ID != "traslado" {
						continue
					}
					checked = true
					sc, err := chat.load(ctx, rw.world.ID)
					must(t, err)
					mode := genReply
					if c.Speaker == fx.Player {
						mode = genImpersonate
					}
					sc.msgs = append(sc.msgs, store.Message{
						SceneID: sc.sceneID, Idx: lastIdx(sc.msgs) + 1, Role: store.RolePlayer,
						SpeakerID: sc.player.ID, SpeakerName: sc.player.Name, Content: c.Query,
					})
					p := chat.buildPlan(ctx, genRequest{sc: sc, mode: mode, history: sc.msgs})
					body := joinMessages(p.chat.Messages)
					if !strings.Contains(p.memory.query, "\n") || !strings.HasSuffix(p.memory.query, c.Query) {
						t.Fatalf("expected a full conversational query, got %q", p.memory.query)
					}
					if !patternIn(body, c.Want[0]) {
						t.Errorf("%s missing %s", c.ID, c.Want[0])
					}
					for _, term := range c.Stale {
						if patternIn(body, term) {
							t.Errorf("%s includes superseded %s", c.ID, term)
						}
					}
				}
			})
			if !checked {
				t.Fatal("missing relevance case")
			}
		})
	}
}

func TestRecallFocus(t *testing.T) {
	for _, tc := range []struct{ query, want string }{
		{"Before we go, a question.\nWhere are we meeting?", "Where are we meeting?"},
		{"We moved it.\nWhere was it originally?", "Where was it originally?"},
		{"Before the rain.\nI wait.", "Before the rain.\nI wait."},
		{"¿Dónde era antes?", "¿Dónde era antes?"},
	} {
		if got := recallFocus(tc.query); got != tc.want {
			t.Errorf("focus %q, want %q", got, tc.want)
		}
	}
}
