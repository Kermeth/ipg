package app

import (
	"fmt"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

func TestTheChatShowsTheOpenSceneAndTheTrailTheRest(t *testing.T) {
	f := newChatFixture(t)
	cv, _ := f.chat.View(f.ctx, f.world.ID)
	if cv.Started || cv.Previous != nil {
		t.Fatalf("empty world: started %v, previous %+v", cv.Started, cv.Previous)
	}
	say := func(sceneID string, n int) {
		for i := range n {
			f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: f.world.ID, SceneID: sceneID, Role: store.RoleNarrator,
				SpeakerName: "Narrator", Swipes: []string{fmt.Sprintf("%s line %d", sceneID, i)}})
		}
	}
	first := cv.SceneID
	say(first, 5)
	second, _ := f.st.StartScene(f.ctx, f.world.ID, "")

	// A new scene with nothing in it yet: the story has begun, the screen is empty, and the
	// scene before is offered with its last lines while it has no summary.
	v, _ := f.chat.View(f.ctx, f.world.ID)
	if len(v.Messages) != 0 || v.HasOlder || !v.Started || v.Previous == nil || v.Previous.ID != first {
		t.Fatalf("fresh scene: %d messages, started %v, previous %+v", len(v.Messages), v.Started, v.Previous)
	}
	if len(v.Previous.Tail) != previousTail || v.Previous.Tail[previousTail-1].Content != first+" line 4" {
		t.Errorf("tail = %+v", v.Previous.Tail)
	}

	say(second.ID, 3)
	v, _ = f.chat.View(f.ctx, f.world.ID)
	if len(v.Messages) != 3 || v.Messages[0].SceneID != second.ID {
		t.Errorf("view = %+v", v.Messages)
	}

	// A summary replaces the tail.
	if _, err := f.st.AddEvent(f.ctx, f.world.ID, store.NewEvent{SceneID: first, Text: "They met at the docks.",
		Origin: store.OriginSummary, Witnesses: []string{v.PlayerID}}); err != nil {
		t.Fatal(err)
	}
	v, _ = f.chat.View(f.ctx, f.world.ID)
	if v.Previous == nil || v.Previous.Summary != "They met at the docks." || len(v.Previous.Tail) != 0 {
		t.Errorf("previous = %+v", v.Previous)
	}

	trail, err := f.chat.Scenes(f.ctx, f.world.ID)
	if err != nil || len(trail) != 2 || trail[0].SummaryState != SummaryReady || trail[0].Story != 5 ||
		trail[1].SummaryState != SummaryOpen {
		t.Fatalf("trail = %+v, %v", trail, err)
	}

	// The reader pages a past scene; another world's scene is refused.
	page, err := f.chat.Older(f.ctx, f.world.ID, first, 1<<30, 2)
	if err != nil || len(page.Messages) != 2 || !page.HasOlder || page.Messages[1].Content != first+" line 4" {
		t.Errorf("page = %+v, %v", page, err)
	}
	other, _ := f.st.CreateWorld(f.ctx, "Elsewhere", "")
	if _, err := f.chat.Older(f.ctx, other.ID, first, 1<<30, 2); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("another world's scene: %v", err)
	}
}
