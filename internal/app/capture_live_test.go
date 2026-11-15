package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/capture"
	"ipg/internal/prompt"
)

// TestLiveCapture plays a short scene against a real model with capture on and checks that
// every call it made was kept, and that a reply can be flagged after Continue and after a hand
// edit. The kept answers stay in IPG_CAPTURE_OUT when set, so they can be replayed:
//
//	IPG_LLM_URL=http://localhost:5001 IPG_CAPTURE_OUT=<dir> go test ./internal/app -run LiveCapture -v
//	IPG_REPLAY=<dir> go test ./internal/prompt -run Replay -v -args -replay.strict
func TestLiveCapture(t *testing.T) {
	if !captureBuild {
		t.Skip("release build: nothing is kept")
	}
	r := newLiveRig(t, TrackerOptions{Time: true, Wardrobe: true, Relations: true, Presence: true, Threads: true, Positions: true}, false)
	if err := r.st.SetSetting(r.ctx, mapGrowKey, "0"); err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("IPG_CAPTURE_OUT")
	if dir == "" {
		dir = t.TempDir()
	}
	SetCaptureDir(r.settings, dir)
	if _, err := r.settings.SetCapture(r.ctx, true); err != nil {
		t.Fatal(err)
	}
	joinScene(r.ctx, r.st, r.w.ID, r.scene, r.mira.ID)
	w := r.w.ID

	// Addressed: one reply.
	v, err := r.chat.Send(r.ctx, w, "I lean on the bar and ask Odo who the hooded woman in the corner is.", r.odo.ID)
	if err != nil {
		t.Fatal(err)
	}
	checkReply(t, "addressed", lastMsg(v), "Mira", "Aria")
	// Not addressed: the pick call, then a reply.
	if v, err = r.chat.Send(r.ctx, w, "I walk over to the corner table and sit down across from her.", ""); err != nil {
		t.Fatal(err)
	}
	checkReply(t, "picked", lastMsg(v))
	// A continuation of that reply.
	if v, err = r.chat.Continue(r.ctx, w); err != nil {
		t.Fatal(err)
	}
	continued := lastMsg(v)
	// The tracker pass over all of it.
	if _, err = r.chat.UpdateTrackers(r.ctx, w); err != nil {
		t.Fatal(err)
	}
	// Characters talking among themselves: the next-speaker calls.
	if v, err = r.chat.LetThemTalk(r.ctx, w); err != nil {
		t.Fatal(err)
	}
	// Remember now: extraction of what is there.
	mem := NewMemoryService(r.chat)
	if _, err = mem.ExtractNow(r.ctx, w); err != nil {
		t.Fatal(err)
	}
	// Three ways the next scene could open.
	if _, err = r.chat.SuggestScenes(r.ctx, w, SceneRequest{}); err != nil {
		t.Logf("scene cards: %v", err)
	}
	r.settings.rec.Wait()

	recs, err := capture.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for path, rec := range recs {
		if strings.Contains(path, capture.FlaggedDir) {
			continue
		}
		count[rec.Purpose]++
		if rec.Raw == "" && rec.Purpose != capture.Reply {
			t.Errorf("%s: empty answer kept", path)
		}
		if len(rec.Input) == 0 || rec.App == "" || rec.Model == "" {
			t.Errorf("%s: input %d bytes, app %q, model %q", path, len(rec.Input), rec.App, rec.Model)
		}
	}
	t.Logf("kept: %v", count)
	for _, p := range []string{capture.Reply, capture.Pick, capture.Tracker, capture.Next, capture.Extract, capture.Scenes} {
		if count[p] == 0 {
			t.Errorf("no %s call was kept", p)
		}
	}

	// Flag the continued reply (its text is the original plus the continuation), then edit
	// the first reply by hand and flag that (its text no longer matches any answer).
	if err := r.chat.FlagReply(r.ctx, w, continued.ID, "live: continued reply"); err != nil {
		t.Errorf("flag continued: %v", err)
	}
	v, _ = r.chat.View(r.ctx, w)
	var first string
	for _, m := range v.Messages {
		if m.SpeakerID == r.odo.ID {
			first = m.ID
			break
		}
	}
	if first == "" {
		t.Fatal("no reply from Odo")
	}
	if _, err := r.chat.Edit(r.ctx, w, first, "*Odo shrugs.* \"No idea, friend.\""); err != nil {
		t.Fatal(err)
	}
	if err := r.chat.FlagReply(r.ctx, w, first, "live: edited reply"); err != nil {
		t.Errorf("flag edited: %v", err)
	}
	flagged, err := capture.Load(filepath.Join(dir, capture.FlaggedDir))
	if err != nil {
		t.Fatal(err)
	}
	notes := map[string]string{}
	for _, rec := range flagged {
		var f prompt.FinishedReply
		_ = json.Unmarshal(rec.Parsed, &f)
		notes[rec.Flag.Note] = f.Text
	}
	for _, n := range []string{"live: continued reply", "live: edited reply"} {
		text, ok := notes[n]
		if !ok {
			t.Errorf("%q was not flagged", n)
			continue
		}
		t.Logf("%s -> kept reply %.80q", n, text)
	}
	if text := notes["live: edited reply"]; text != "" && strings.Contains(text, "No idea, friend") {
		t.Error("the edited text was flagged instead of the model's answer")
	}
	t.Logf("captures in %s", dir)
}
