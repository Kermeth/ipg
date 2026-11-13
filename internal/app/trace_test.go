package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/trace"
)

// TestTraceHoldsNoStory plays a turn, a tracker pass and a failing server with the trace on,
// then reads every log line for anything of the story: names, the world, what was said, what
// the server echoed back, the URL beyond its host.
func TestTraceHoldsNoStory(t *testing.T) {
	dir := t.TempDir()
	sink, err := trace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	trace.SetGlobal(sink)
	defer trace.SetGlobal(nil)
	trace.SetDetailed(true)
	defer trace.SetDetailed(false)

	f := newChatFixture(t)
	mira := f.npc(t, "Marisolquill", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)

	f.model.replies = []string{"Marisolquill hands you the brasslantern letter."}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "I whisper the zephyrword.", NarratorID); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{trackerAnswer}
	if _, err := f.chat.UpdateTrackers(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}

	// A server whose errors echo the prompt, behind a URL carrying a key in its path.
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "cannot read prompt: I whisper the zephyrword", http.StatusInternalServerError)
	}))
	defer echo.Close()
	if _, err := f.chat.settings.SaveConnection(f.ctx, ConnectionInput{BaseURL: echo.URL + "/sk-keyinpath"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "I whisper the zephyrword again.", NarratorID); err == nil {
		t.Fatal("the failing server answered")
	}
	f.chat.queue.idle()
	sink.Close()

	paths, _ := filepath.Glob(filepath.Join(dir, "*.log"))
	var all strings.Builder
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		all.Write(b)
	}
	log := all.String()
	for _, want := range []string{`"msg":"llm.stream"`, `"msg":"llm.chat"`, `"msg":"turn.plan"`,
		`"msg":"queue.run"`, `"op":"ChatService.Send"`, `"code":"ERR_LLM_BAD_STATUS"`, `"purpose":"tracker"`} {
		if !strings.Contains(log, want) {
			t.Errorf("the trace has no %s", want)
		}
	}
	for _, story := range []string{"Marisolquill", "marisolquill", "zephyrword", "brasslantern", "whisper",
		"Saltmarsh", "drowned", "sk-keyinpath", "cannot read prompt", f.chat.settings.llmClient().Config().BaseURL} {
		if strings.Contains(log, story) {
			t.Errorf("the trace holds %q", story)
		}
	}
	if t.Failed() || testing.Verbose() {
		t.Log(log)
	}
}
