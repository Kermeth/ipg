package app

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/prompt"
)

func TestCapturedCallsReplayToWhatTheyParsedThen(t *testing.T) {
	if !captureBuild {
		t.Skip("release build: nothing is kept")
	}
	f := newChatFixture(t)
	dir := filepath.Join(t.TempDir(), "captures")
	SetCaptureDir(f.chat.settings, dir)

	mira := f.npc(t, "Mira", "")
	f.npc(t, "Odo", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)

	// Off: nothing is kept.
	f.model.replies = []string{"Mira shrugs."}
	f.chat.Send(f.ctx, f.world.ID, "Hello.", NarratorID)
	f.chat.settings.rec.Wait()
	if n, _ := f.chat.settings.rec.Count(); n != 0 {
		t.Fatalf("kept %d answers while off", n)
	}

	if _, err := f.chat.settings.SetCapture(f.ctx, true); err != nil {
		t.Fatal(err)
	}
	f.model.replies = []string{"Mira hands you a letter. Odo bursts in."}
	f.chat.Send(f.ctx, f.world.ID, "I light a lantern.", NarratorID)
	f.model.picks = []string{trackerAnswer}
	if _, err := f.chat.UpdateTrackers(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	f.chat.settings.rec.Wait()

	recs, err := capture.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	byPurpose := map[string]capture.Record{}
	for _, r := range recs {
		byPurpose[r.Purpose] = r
	}
	reply, ok := byPurpose[capture.Reply]
	if !ok || reply.Raw == "" || len(reply.Messages) == 0 {
		t.Fatalf("reply capture = %+v", reply)
	}
	var rin prompt.ReplyInput
	if err := json.Unmarshal(reply.Input, &rin); err != nil {
		t.Fatal(err)
	}
	var rwas prompt.FinishedReply
	_ = json.Unmarshal(reply.Parsed, &rwas)
	if got := prompt.FinishReply(reply.Raw, rin); got.Text != rwas.Text || got.Text == "" {
		t.Errorf("reply replays to %q, was %q", got.Text, rwas.Text)
	}

	tr, ok := byPurpose[capture.Tracker]
	if !ok || tr.Raw != trackerAnswer || tr.Grammar == "" || tr.MsgIdx < 0 {
		t.Fatalf("tracker capture = %+v", tr)
	}
	var tin prompt.TrackerInput
	if err := json.Unmarshal(tr.Input, &tin); err != nil {
		t.Fatal(err)
	}
	got, err := prompt.ParseTracker(tr.Raw, tin)
	if err != nil {
		t.Fatal(err)
	}
	var was, now any
	_ = json.Unmarshal(tr.Parsed, &was)
	b, _ := json.Marshal(got)
	_ = json.Unmarshal(b, &now)
	if !reflect.DeepEqual(was, now) {
		t.Errorf("tracker replays to\n%s\nwas\n%s", b, tr.Parsed)
	}

	// The activity entry names the call, and flagging it copies the answer aside.
	if err := f.chat.FlagCapture(f.ctx, f.world.ID, "nonsense", tr.MsgIdx, ""); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("unknown purpose: %v", err)
	}
	if err := f.chat.FlagCapture(f.ctx, f.world.ID, capture.Tracker, tr.MsgIdx, "Odo never came in"); err != nil {
		t.Fatal(err)
	}
	if _, flagged := f.chat.settings.rec.Count(); flagged != 1 {
		t.Errorf("flagged = %d", flagged)
	}
	if err := f.chat.FlagCapture(f.ctx, f.world.ID, capture.Tracker, 9999, ""); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("missing capture: %v", err)
	}

	// A reply is found by the message it became.
	v, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := v.Messages[len(v.Messages)-1]
	if err := f.chat.FlagReply(f.ctx, f.world.ID, last.ID, "spoke for Odo"); err != nil {
		t.Fatal(err)
	}
	flagged, err := capture.Load(filepath.Join(dir, capture.FlaggedDir))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range flagged {
		found = found || r.Purpose == capture.Reply && r.Flag != nil && r.Flag.Note == "spoke for Odo" && strings.Contains(string(r.Parsed), "letter")
	}
	if !found {
		t.Errorf("reply not flagged: %d flagged", len(flagged))
	}
}

// A release build never keeps answers: no folder, so Settings hides the section and turning
// it on is refused, whatever an old setting says.
func TestReleaseBuildKeepsNothing(t *testing.T) {
	if captureBuild {
		t.Skip("debug build; run with -tags production")
	}
	f := newChatFixture(t)
	SetCaptureDir(f.chat.settings, t.TempDir())
	if st, _ := f.chat.settings.GetCapture(f.ctx); st.Available || st.On || st.Dir != "" {
		t.Errorf("release capture status = %+v", st)
	}
	if _, err := f.chat.settings.SetCapture(f.ctx, true); err == nil {
		t.Error("turned capture on in a release build")
	}
}
