package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"ipg/internal/apperr"
)

// Stop cancels the job's context, but the words already on the screen are the player's to
// keep on every path that writes a new reply.
func TestStopKeepsWhatWasWritten(t *testing.T) {
	const prose = "The road forks here. Two paths lead away."
	for name, do := range map[string]func(*chatFixture) (ChatView, error){
		"send": func(f *chatFixture) (ChatView, error) {
			return f.chat.Send(f.ctx, f.world.ID, "I look around.", NarratorID)
		},
		"opening": func(f *chatFixture) (ChatView, error) {
			return f.chat.Begin(f.ctx, f.world.ID, "")
		},
		"new scene": func(f *chatFixture) (ChatView, error) {
			return f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Pitch: "we wake up", Hours: 8})
		},
		"roll": func(f *chatFixture) (ChatView, error) {
			return f.chat.ResolveRoll(f.ctx, f.world.ID, true)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newChatFixture(t)
			switch name {
			case "new scene":
				f.model.replies = []string{"A quiet evening."}
			case "roll":
				f.model.replies = []string{"A gate. [[roll: You | open the gate | normal]]"}
			}
			if name == "new scene" || name == "roll" {
				if _, err := f.chat.Send(f.ctx, f.world.ID, "I wait.", NarratorID); err != nil {
					t.Fatal(err)
				}
			}
			f.model.replies = []string{prose}
			f.chat.queue.setEmitter(func(_ string, data any) {
				if e, ok := data.(ChatStream); ok && e.Chunk != "" {
					f.chat.Abort()
				}
			})
			v, err := do(f)
			if err != nil {
				t.Fatalf("stopping reported %v", err)
			}
			if got := lastMsg(v).Content; !strings.Contains(got, "The road forks here.") {
				t.Errorf("kept %q", got)
			}
		})
	}
}

// Stopping between two reads is not a storage failure.
func TestCancelledReadIsNotAStorageFailure(t *testing.T) {
	f := newChatFixture(t)
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	_, err := f.st.World(ctx, f.world.ID)
	if code := apperr.CodeOf(codedStorageErr(err)); code != apperr.CodeLLMAborted {
		t.Errorf("cancelled read: %s (%v)", code, err)
	}
	if code := apperr.CodeOf(codedStorageErr(fmt.Errorf("write: %w", errors.New("disk full")))); code != apperr.CodeStorage {
		t.Errorf("real failure: %s", code)
	}
}
