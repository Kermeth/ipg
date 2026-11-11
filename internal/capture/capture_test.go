package capture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRecordsOnlyWhileOn(t *testing.T) {
	dir := t.TempDir()
	r := New(dir, 3)
	r.Save(Record{Purpose: Tracker, WorldID: "w1", MsgIdx: 4, Raw: "{}"})
	r.Wait()
	if n, _ := r.Count(); n != 0 {
		t.Fatalf("off, wrote %d", n)
	}
	r.SetOn(true)
	for i := range 5 {
		r.Save(Record{Purpose: Tracker, WorldID: "w1", MsgIdx: i, At: int64(1000 + i), Input: json.RawMessage(`{"a":1}`), Raw: "{}"})
	}
	r.Wait()
	if n, _ := r.Count(); n != 3 {
		t.Fatalf("kept %d, want 3 (pruned to keep)", n)
	}
	recs, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for path, rec := range recs {
		if rec.MsgIdx < 2 {
			t.Errorf("%s: an old record survived pruning", path)
		}
		if rec.V != Version || rec.App == "" {
			t.Errorf("%s: version %d, app %q", path, rec.V, rec.App)
		}
	}
}

func TestFlagMarksTheLatestRecordAndCopiesIt(t *testing.T) {
	dir := t.TempDir()
	r := New(dir, 0)
	r.SetOn(true)
	r.Save(Record{Purpose: Extract, WorldID: "w1", MsgIdx: 7, At: 1, Raw: "old"})
	r.Save(Record{Purpose: Extract, WorldID: "w1", MsgIdx: 7, At: 2, Raw: "new"})
	r.Save(Record{Purpose: Extract, WorldID: "w1", MsgIdx: 9, At: 3, Raw: "other"})
	r.Wait()
	if _, err := r.Flag("w1", Extract, 8, "x"); err != ErrNotFound {
		t.Errorf("flagging a missing record: %v", err)
	}
	path, err := r.Flag("w1", Extract, 7, "  Aria never left  ")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rec Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Raw != "new" || rec.Flag == nil || rec.Flag.Note != "Aria never left" {
		t.Errorf("flagged %+v", rec)
	}
	if records, flagged := r.Count(); records != 3 || flagged != 1 {
		t.Errorf("count %d/%d", records, flagged)
	}
	if err := r.Clear(); err != nil {
		t.Fatal(err)
	}
	if records, flagged := r.Count(); records != 0 || flagged != 1 {
		t.Errorf("after clear %d/%d: flagged copies must survive", records, flagged)
	}
	if _, err := os.Stat(filepath.Join(dir, FlaggedDir)); err != nil {
		t.Error(err)
	}
}

func TestADisabledRecorderDoesNothing(t *testing.T) {
	var r *Recorder
	r.SetOn(true)
	r.Save(Record{Purpose: Tracker})
	r.Wait()
	if r.On() {
		t.Error("nil recorder is on")
	}
	e := New("", 10)
	e.SetOn(true)
	e.Save(Record{Purpose: Tracker})
	if e.On() {
		t.Error("dir-less recorder is on")
	}
	if _, err := e.Flag("w", Tracker, 1, ""); err != ErrNotFound {
		t.Error(err)
	}
}
