package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	"ipg/internal/store"
)

// TestLiveSummary plays a short scene against a real model, remembers it, ends it and
// summarises it, then checks the summary is witness-scoped, names nobody from outside the
// scene, and leads the recent block of a witness.
//
//	IPG_LLM_URL=http://localhost:5001 go test ./internal/app -run LiveSummary -v
func TestLiveSummary(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	if err := r.st.SetSetting(r.ctx, mapGrowKey, "0"); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("IPG_CAPTURE_OUT"); dir != "" && captureBuild {
		SetCaptureDir(r.settings, dir)
		r.settings.SetCapture(r.ctx, true)
	}
	torvin, _ := r.st.CreateCharacter(r.ctx, r.w.ID, store.CharacterFields{Name: "Torvin", Description: "A smith in another town."}, "")
	joinScene(r.ctx, r.st, r.w.ID, r.scene, r.mira.ID)
	w := r.w.ID
	for _, line := range []struct{ to, text string }{
		{r.odo.ID, "I slap two silver on the bar. \"A room for the night, Odo, and tell me who the hooded woman is.\""},
		{r.mira.ID, "I sit across from the hooded woman. \"Odo says you sell secrets. I need to know who forged the harbour ledger.\""},
		{r.mira.ID, "\"Fine. Five silver, and you owe me a favour.\" I push the coins across."},
		{r.odo.ID, "I go back to the bar. \"Odo, wake me at dawn. I have a harbourmaster to visit.\""},
		{r.mira.ID, "I turn back to Mira. \"If the harbourmaster finds out you told me, what happens?\""},
	} {
		v, err := r.chat.Send(r.ctx, w, line.text, line.to)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %.140q", lastMsg(v).SpeakerName, lastMsg(v).Content)
	}
	mem := NewMemoryService(r.chat)
	if _, err := mem.ExtractNow(r.ctx, w); err != nil {
		t.Fatal(err)
	}
	ended := r.scene.ID
	if _, err := r.st.StartScene(r.ctx, w, r.tavern.ID); err != nil {
		t.Fatal(err)
	}
	evs, _ := r.st.Events(r.ctx, w)
	inputs := planSummary(store.SceneSpan{ID: ended}, evs, r.aria.ID)
	t.Logf("%d events, %d witnessed by the player", len(evs), len(inputs.inputs))
	for _, e := range inputs.inputs {
		t.Logf("  - %s", e.Text)
	}
	if len(inputs.inputs) < 4 {
		t.Skipf("the model remembered only %d events: too few for a summary", len(inputs.inputs))
	}

	did, err := r.chat.summariseNext(r.ctx, w, false, nil)
	if err != nil || !did {
		t.Fatalf("summarise: did %v, %v", did, err)
	}
	evs, _ = r.st.Events(r.ctx, w)
	var sum *store.Event
	for i, e := range evs {
		if store.IsSummary(e.Origin) {
			sum = &evs[i]
		}
	}
	if sum == nil {
		t.Fatal("no summary: the answer was unusable")
	}
	t.Logf("summary (%d chars): %s", len(sum.Text), sum.Text)
	t.Logf("keywords: %v", sum.Keywords)
	if strings.Contains(sum.Text, "Torvin") {
		t.Errorf("summary names someone who was not there")
	}
	if !slices.Contains(sum.Witnesses, r.aria.ID) || slices.Contains(sum.Witnesses, torvin.ID) {
		t.Errorf("witnesses = %v", sum.Witnesses)
	}
	names := map[string]string{r.aria.ID: "Aria", r.odo.ID: "Odo", r.mira.ID: "Mira"}
	var who []string
	for _, id := range sum.Witnesses {
		who = append(who, names[id])
	}
	t.Logf("witnesses: %v", who)

	// The narrator's prompt in the new scene opens the recent block with the chapter.
	mo := loadMemoryOptions(r.ctx, r.st)
	mo.KeepRecent = 4
	saveMemoryOptions(r.ctx, r.st, mo)
	r.say(t, store.RoleNarrator, "", "", "Dawn comes grey over the harbour.")
	d, err := mem.Debug(r.ctx, w, NarratorID, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Recent, "The story so far, scene by scene") || !strings.Contains(d.Recent, sum.Text[:20]) {
		t.Errorf("narrator's recent block:\n%s", d.Recent)
	}
	t.Logf("recent block:\n%s", d.Recent)
}
