package app

import (
	"reflect"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/dice"
	"ipg/internal/store"
)

// Give the last reply something to undo in each subsystem, including an
// outstanding player roll and a clean extraction window.
func trackedReply(t *testing.T) (*chatFixture, store.Message) {
	t.Helper()
	f := newChatFixture(t)
	ctx, w := f.ctx, f.world.ID
	mira := f.npc(t, "Mira", "")
	f.npc(t, "Odo", "")
	if _, err := f.chat.SetPresent(ctx, w, mira.ID, true); err != nil {
		t.Fatal(err)
	}
	f.model.replies = []string{"<think>Old plan</think>Odo arrives from Dunwich. [[roll: You | open the gate | normal | strength]]"}
	v, err := f.chat.Send(ctx, w, "I try the gate.", NarratorID)
	if err != nil || v.Pending == nil {
		t.Fatalf("send: %v, pending %v", err, v.Pending)
	}
	m := lastMsg(v)
	m, err = f.st.SetSwipes(ctx, m.ID, []string{m.Content, "Alternative."}, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{trackerAnswer}
	if tr, err := f.chat.UpdateTrackers(ctx, w); err != nil || !tr.CanUndo || !trackerByName(tr, "Odo").Present {
		t.Fatalf("tracker pass: %v, %+v", err, tr)
	}
	if _, err := f.st.CreateLocationFrom(ctx, w, "Dunwich", "", 0, 0, "", m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.SaveWindow(ctx, w, "", v.SceneID, m.Idx, m.Idx, nil); err != nil {
		t.Fatal(err)
	}
	f.events = nil
	return f, m
}

func TestFailedRevisionPreservesReply(t *testing.T) {
	for _, op := range []string{"regenerate", "continue", "stop", "provider", "npc", "reasoning", "roll", "edit", "swipe", "delete"} {
		t.Run(op, func(t *testing.T) {
			f, m := trackedReply(t)
			ctx, w := f.ctx, f.world.ID
			before, err := f.chat.View(ctx, w)
			if err != nil {
				t.Fatal(err)
			}
			tr, err := f.chat.Trackers(ctx, w)
			if err != nil {
				t.Fatal(err)
			}
			// Fail the last write, after the undo and (for reasoning or a
			// new roll) the replacement swipe would already have been saved.
			fail := map[string]string{
				"reasoning": "UPDATE OF reasoning ON messages",
				"roll":      "INSERT ON pending_rolls",
				"edit":      "UPDATE OF swipes ON messages",
				"swipe":     "UPDATE OF swipes ON messages",
				"delete":    "DELETE ON messages",
			}
			if on := fail[op]; on != "" {
				if _, err := f.st.DB().Exec("CREATE TRIGGER fail_write BEFORE " + on + " BEGIN SELECT RAISE(ABORT, 'test'); END"); err != nil {
					t.Fatal(err)
				}
				f.model.replies = []string{"The road forks. [[roll: You | find your way | hard | sense]]"}
			}
			want := apperr.CodeLLMBadResponse
			if fail[op] != "" {
				want = apperr.CodeStorage
			}
			switch op {
			case "provider":
				want = apperr.CodeLLMBadStatus
				f.model.streamError = true
				f.model.replies = []string{"Incomplete replacement."}
				_, err = f.chat.Regenerate(ctx, w)
			case "npc":
				// The first call succeeds but narrating the result fails.
				f.model.replies = []string{npcRevision, ""}
				_, err = f.chat.Regenerate(ctx, w)
			case "stop":
				want = apperr.CodeLLMAborted
				f.chat.queue.setEmitter(func(_ string, data any) {
					if e, ok := data.(ChatStream); ok && e.Reset {
						// No transaction should hold the only connection or
						// expose the provisional undo to another reader.
						if p, err := f.st.PendingRollOf(ctx, w); err != nil || p.MessageID != m.ID {
							t.Errorf("pending roll during generation: %+v, %v", p, err)
						}
						f.chat.Abort()
					}
				})
				_, err = f.chat.Regenerate(ctx, w)
			case "continue":
				_, err = f.chat.Continue(ctx, w)
			case "edit":
				_, err = f.chat.Edit(ctx, w, m.ID, "Changed.")
			case "swipe":
				_, err = f.chat.Swipe(ctx, w, m.ID, 1)
			case "delete":
				_, err = f.chat.Delete(ctx, w, m.ID)
			default:
				_, err = f.chat.Regenerate(ctx, w)
			}
			if apperr.CodeOf(err) != want {
				t.Fatalf("expected %s, got %v", want, err)
			}
			after, err := f.chat.View(ctx, w)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Errorf("chat changed: %v, clock %d, pending %v, messages %v", err, after.Clock.Minutes, after.Pending, after.Messages)
			}
			if got, err := f.chat.Trackers(ctx, w); err != nil || !reflect.DeepEqual(tr, got) {
				t.Errorf("trackers or map changed: %v, can undo %v, places %v", err, got.CanUndo, got.Places)
			}
			if ws, err := f.st.Windows(ctx, w); err != nil || len(ws) != 1 || ws[0].Dirty {
				t.Errorf("window changed: %v, %v", err, ws)
			}
			for _, e := range f.events {
				switch e.(type) {
				case TrackersUpdated, MapUpdated:
					t.Errorf("published uncommitted change: %v", e)
				}
			}
		})
	}
}

func TestRegenerateDoesNotSeeReplacedTrackers(t *testing.T) {
	f, _ := trackedReply(t)
	f.model.replies = []string{"The road is empty."}
	v, err := f.chat.Regenerate(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.model.lastPrompt(), "wet cloak") {
		t.Error("regeneration saw clothing from the reply being replaced")
	}
	if v.Pending != nil || len(lastMsg(v).Swipes) != 3 || v.Clock.Minutes != f.world.Clock {
		t.Errorf("replacement did not undo the original: %+v", v)
	}
}

func TestRegenerateOpeningIgnoresMemoryOfOldSwipe(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"There is a tunnel here.", "You stand on a hill."}
	v, err := f.chat.Send(f.ctx, f.world.ID, "", NarratorID)
	if err != nil {
		t.Fatal(err)
	}
	m := lastMsg(v)
	e := store.NewEvent{SceneID: v.SceneID, FromIdx: m.Idx, ToIdx: m.Idx, Text: "A secret passage.", Kind: "other",
		Origin: store.OriginChat, Importance: 5, Witnesses: []string{v.PlayerID}}
	if _, err := f.st.SaveWindow(f.ctx, f.world.ID, "", v.SceneID, m.Idx, m.Idx, []store.NewEvent{e}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.chat.Regenerate(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.model.lastPrompt(), e.Text) {
		t.Error("old opening was recalled while regenerating it")
	}
}

func TestUnchangedRevisionKeepsTrackersAndPendingRoll(t *testing.T) {
	f, m := trackedReply(t)
	for _, op := range []string{"edit", "swipe"} {
		var v ChatView
		var err error
		if op == "edit" {
			v, err = f.chat.Edit(f.ctx, f.world.ID, m.ID, m.Content)
		} else {
			v, err = f.chat.Swipe(f.ctx, f.world.ID, m.ID, m.ActiveSwipe)
		}
		if err != nil || v.Pending == nil || v.Clock.Minutes != f.world.Clock+5 {
			t.Fatalf("%s changed the reply: %v, pending %v, clock %v", op, err, v.Pending, v.Clock)
		}
	}
}

const npcRevision = "Mira tries the gate. [[roll: Mira | force the gate | hard | strength]]"

func TestRegenerateStagesNPCRoll(t *testing.T) {
	f, m := trackedReply(t)
	f.model.replies = []string{npcRevision, "The hinges creak."}
	v, err := f.chat.Regenerate(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	r := dice.Resolve(dice.NewCheck("Mira", "force the gate", "hard", []string{"strength"}, nil, nil), f.world.Seed, m.Idx, 0)
	got := lastMsg(v)
	if got.Content != "*Mira tries the gate.*\n\n"+r.Line()+"\n\n*The hinges creak.*" ||
		got.ID != m.ID || got.Swipes[0] != m.Content || v.Pending != nil {
		t.Errorf("replacement: %+v, pending %v", got, v.Pending)
	}
	if p := f.model.lastPrompt(); !strings.Contains(p, "Mira tries the gate") || strings.Contains(p, "Dunwich") {
		t.Errorf("wrong roll history: %s", p)
	}
}

func TestStopWithProseCommitsRevision(t *testing.T) {
	f, m := trackedReply(t)
	f.model.replies = []string{"The road forks. Two paths lead away."}
	f.chat.queue.setEmitter(func(_ string, data any) {
		if e, ok := data.(ChatStream); ok && e.Chunk != "" {
			f.chat.Abort()
		}
	})
	v, err := f.chat.Regenerate(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := lastMsg(v); !strings.Contains(got.Content, "The road forks.") || got.Swipes[0] != m.Content ||
		v.Pending != nil || v.Clock.Minutes != f.world.Clock {
		t.Errorf("stopped revision: %+v, pending %v, clock %v", got, v.Pending, v.Clock)
	}
}

func TestFailedTrackerPassDoesNotLeaveChangesWithoutUndo(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"A moment passes."}
	v, err := f.chat.Send(f.ctx, f.world.ID, "I wait.", NarratorID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.DB().Exec("CREATE TRIGGER fail_pass BEFORE INSERT ON tracker_updates BEGIN SELECT RAISE(ABORT, 'test'); END"); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{trackerAnswer}
	if _, err := f.chat.UpdateTrackers(f.ctx, f.world.ID); apperr.CodeOf(err) != apperr.CodeStorage {
		t.Fatalf("tracker pass: %v", err)
	}
	after, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil || after.Clock != v.Clock {
		t.Errorf("clock changed: %v, %v", err, after.Clock)
	}
	if tr, err := f.chat.Trackers(f.ctx, f.world.ID); err != nil || tr.CanUndo || tr.Unread != 2 {
		t.Errorf("tracker cursor advanced: %v, %+v", err, tr)
	}
}

func TestEditEarlierLineInLatestPass(t *testing.T) {
	f, _ := trackedReply(t)
	v, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	// One pass read both the player's action and the narrator's reply.
	v, err = f.chat.Edit(f.ctx, f.world.ID, v.Messages[0].ID, "I step back.")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := f.chat.Trackers(f.ctx, f.world.ID)
	if err != nil || tr.CanUndo || tr.Unread != 2 || v.Clock.Minutes != f.world.Clock {
		t.Errorf("pass survived changing its first line: %v, can undo %v, unread %d, clock %v", err, tr.CanUndo, tr.Unread, v.Clock)
	}
}
