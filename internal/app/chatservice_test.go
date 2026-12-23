package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// fakeModel is an OpenAI-compatible server whose streamed replies and pick answers are queued
// by the test. It records every chat request.
type fakeModel struct {
	mu          sync.Mutex
	replies     []string // streamed, one per streaming call
	streamError bool     // fail after the first chunk
	picks       []string // non-streamed answers, one per blocking call
	requests    []map[string]any
	// embedCalls counts embedding requests.
	embedCalls int
	// looks answer appearance calls, which are kept apart (in lookRequests) so the tests of
	// what runs around them (the import tidy) need not queue them.
	looks        []string
	lookRequests []map[string]any
	// outfits answer detailed outfit calls, kept apart the same way.
	outfits        []string
	outfitRequests []map[string]any
	// vision makes the server look like KoboldCpp with a vision projector loaded (setVision).
	vision bool
	// tiles answer map section calls in order (kept apart like looks); "!fail" answers that
	// call with a server error. tileCalls counts the calls.
	tiles     []string
	tileCalls int
	// seas answer the sea-crossing calls in order; seaCalls counts them.
	seas     []string
	seaCalls int
}

// isMapSea says a request is a sea-crossing call.
func isMapSea(body map[string]any) bool {
	msgs, _ := body["messages"].([]any)
	if len(msgs) == 0 {
		return false
	}
	m, _ := msgs[0].(map[string]any)
	sys, _ := m["content"].(string)
	return strings.HasPrefix(sys, prompt.MapSeaTask)
}

// isMapTile says a request is a map section call.
func isMapTile(body map[string]any) bool {
	msgs, _ := body["messages"].([]any)
	if len(msgs) == 0 {
		return false
	}
	m, _ := msgs[0].(map[string]any)
	sys, _ := m["content"].(string)
	return strings.HasPrefix(sys, prompt.MapTileTask)
}

// setVision loads or unloads the fake server's vision projector.
func (f *fakeModel) setVision(on bool) {
	f.mu.Lock()
	f.vision = on
	f.mu.Unlock()
}

// isOutfit says a request is a detailed outfit call.
func isOutfit(body map[string]any) bool {
	msgs, _ := body["messages"].([]any)
	if len(msgs) == 0 {
		return false
	}
	m, _ := msgs[0].(map[string]any)
	sys, _ := m["content"].(string)
	return strings.HasPrefix(sys, prompt.OutfitTask)
}

// isAppearance says a request is an appearance call.
func isAppearance(body map[string]any) bool {
	msgs, _ := body["messages"].([]any)
	if len(msgs) == 0 {
		return false
	}
	m, _ := msgs[0].(map[string]any)
	sys, _ := m["content"].(string)
	return strings.HasPrefix(sys, prompt.AppearanceTask)
}

// bagOfWords embeds text as word counts hashed into 64 dimensions.
func bagOfWords(text string) []float32 {
	v := make([]float32, 64)
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return r < 'a' || r > 'z' }) {
		if len(w) < 3 {
			continue
		}
		h := 0
		for _, c := range w {
			h = h*31 + int(c)
		}
		v[(h%64+64)%64]++
	}
	v[63] += 0.01 // never the zero vector
	return v
}

func (f *fakeModel) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"m"}]}`)
		case "/api/extra/version":
			f.mu.Lock()
			vision := f.vision
			f.mu.Unlock()
			if !vision {
				http.NotFound(w, r)
				return
			}
			fmt.Fprint(w, `{"result":"KoboldCpp","version":"1.124","vision":true}`)
		case "/v1/embeddings":
			// A deterministic bag of words: texts sharing words point the same way.
			raw, _ := io.ReadAll(r.Body)
			var body struct {
				Input []string `json:"input"`
			}
			_ = json.Unmarshal(raw, &body)
			f.mu.Lock()
			f.embedCalls++
			f.mu.Unlock()
			data := []any{}
			for i, text := range body.Input {
				data = append(data, map[string]any{"index": i, "embedding": bagOfWords(text)})
			}
			out, _ := json.Marshal(map[string]any{"model": "fake-embed", "data": data})
			w.Write(out)
		case "/v1/chat/completions":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			f.mu.Lock()
			stream, _ := body["stream"].(bool)
			var text string
			if isMapSea(body) {
				f.seaCalls++
				if len(f.seas) > 0 {
					text, f.seas = f.seas[0], f.seas[1:]
				}
				f.mu.Unlock()
				out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}})
				w.Write(out)
				return
			}
			if isMapTile(body) {
				f.tileCalls++
				if len(f.tiles) > 0 {
					text, f.tiles = f.tiles[0], f.tiles[1:]
				}
				f.mu.Unlock()
				if text == "!fail" {
					http.Error(w, "boom", http.StatusInternalServerError)
					return
				}
				out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}})
				w.Write(out)
				return
			}
			switch {
			case isOutfit(body):
				f.outfitRequests = append(f.outfitRequests, body)
				if len(f.outfits) > 0 {
					text, f.outfits = f.outfits[0], f.outfits[1:]
				}
			case isAppearance(body):
				f.lookRequests = append(f.lookRequests, body)
				if len(f.looks) > 0 {
					text, f.looks = f.looks[0], f.looks[1:]
				}
			case stream:
				f.requests = append(f.requests, body)
				if len(f.replies) > 0 {
					text, f.replies = f.replies[0], f.replies[1:]
				}
			default:
				f.requests = append(f.requests, body)
				if len(f.picks) > 0 {
					text, f.picks = f.picks[0], f.picks[1:]
				}
			}
			streamError := f.streamError
			f.mu.Unlock()
			if !stream {
				out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}})
				w.Write(out)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			// Two chunks, to exercise accumulation.
			half := len(text) / 2
			for _, part := range []string{text[:half], text[half:]} {
				chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": part}}}})
				fmt.Fprintf(w, "data: %s\n\n", chunk)
				w.(http.Flusher).Flush()
				if streamError {
					fmt.Fprint(w, "data: {\"error\":{\"message\":\"stream interrupted\"}}\n\n")
					return
				}
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (f *fakeModel) lastRequest() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

type chatFixture struct {
	chat   *ChatService
	chars  *CharacterService
	st     *store.Store
	model  *fakeModel
	world  store.World
	events []any
	ctx    context.Context
}

func newChatFixture(t *testing.T) *chatFixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	model := &fakeModel{}
	srv := model.serve(t)

	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	f := &chatFixture{st: st, model: model, ctx: ctx, chars: NewCharacterService(st)}
	q := NewModelQueue()
	var mu sync.Mutex
	q.setEmitter(func(name string, data any) {
		mu.Lock()
		f.events = append(f.events, data)
		mu.Unlock()
	})
	f.chat = NewChatService(st, settings, q)
	// Background tracker passes would race the tests for the fake model's queued answers.
	// Tracker tests turn them back on, or call UpdateTrackers directly.
	if err := saveTrackerOptions(ctx, st, TrackerOptions{Time: true, Wardrobe: true, Relations: true, Presence: true, Threads: true, Seeds: true}); err != nil {
		t.Fatal(err)
	}
	mo := defaultMemoryOptions()
	mo.Auto = false
	if err := saveMemoryOptions(ctx, st, mo); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, mapGrowKey, "0"); err != nil {
		t.Fatal(err)
	}
	f.world, err = st.CreateWorld(ctx, "Saltmarsh", "A drowned port.")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *chatFixture) npc(t *testing.T, name, firstMes string, greetings ...string) store.Character {
	t.Helper()
	c, err := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: name, Description: name + " is here.", FirstMes: firstMes, AlternateGreetings: greetings})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestViewCreatesThePlayerAndScene(t *testing.T) {
	f := newChatFixture(t)
	v, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.PlayerID == "" || v.SceneID == "" || len(v.Cast) != 1 || v.Cast[0].Name != defaultPlayerName {
		t.Fatalf("view = %+v", v)
	}
	again, _ := f.chat.View(f.ctx, f.world.ID)
	if again.PlayerID != v.PlayerID || len(again.Cast) != 1 {
		t.Error("a second player was created")
	}
}

func TestSendToTheNarratorWithNobodyPresent(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"Narrator: The tide comes in.\nYou: I run!"}
	v, err := f.chat.Send(f.ctx, f.world.ID, "I look at the sea.", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Messages) != 2 {
		t.Fatalf("messages = %+v", v.Messages)
	}
	reply := v.Messages[1]
	// The narrator's own label is dropped and the line written for the player is cut.
	if reply.Role != store.RoleNarrator || reply.Content != "*The tide comes in.*" {
		t.Errorf("reply = %+v", reply)
	}
	if v.Messages[0].Idx != 0 || reply.Idx != 1 {
		t.Errorf("indices %d, %d", v.Messages[0].Idx, reply.Idx)
	}
	// No pick call with nobody present: exactly one request, the stream.
	if len(f.model.requests) != 1 {
		t.Errorf("%d requests, want 1", len(f.model.requests))
	}
	var resets, chunks int
	for _, e := range f.events {
		if cs, ok := e.(ChatStream); ok {
			if cs.Reset {
				resets++
			} else if cs.Chunk != "" {
				chunks++
			}
			if cs.WorldID != f.world.ID {
				t.Errorf("stream event for the wrong world: %+v", cs)
			}
		}
	}
	if resets != 1 || chunks == 0 {
		t.Errorf("resets=%d chunks=%d", resets, chunks)
	}
}

func TestPresenceDoesNotGreet(t *testing.T) {
	f := newChatFixture(t)
	torvin := f.npc(t, "Torvin", "{{char}} eyes {{user}}.", "Hm.")
	v, err := f.chat.SetPresent(f.ctx, f.world.ID, torvin.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	// Card greetings are not used: a story opens with Begin.
	if len(v.Messages) != 0 {
		t.Fatalf("greeting posted: %+v", v.Messages)
	}
	sera := f.npc(t, "Sera", "Sera waves.")
	v, _ = f.chat.SetPresent(f.ctx, f.world.ID, sera.ID, true)
	present := 0
	for _, c := range v.Cast {
		if c.Present {
			present++
		}
	}
	if present != 2 {
		t.Errorf("present = %d", present)
	}
}

func TestPickChoosesWhoAnswers(t *testing.T) {
	f := newChatFixture(t)
	torvin := f.npc(t, "Torvin", "")
	sera := f.npc(t, "Sera", "")
	f.chat.SetPresent(f.ctx, f.world.ID, torvin.ID, true)
	f.chat.SetPresent(f.ctx, f.world.ID, sera.ID, true)

	f.model.picks = []string{"Sera"}
	f.model.replies = []string{"Sera smiles."}
	v, err := f.chat.Send(f.ctx, f.world.ID, "Sera, what do you think?", "")
	if err != nil {
		t.Fatal(err)
	}
	last := v.Messages[len(v.Messages)-1]
	if last.SpeakerID != sera.ID || last.Content != "*Sera smiles.*" {
		t.Errorf("reply = %+v", last)
	}
	// The pick saw the player's line.
	pick := f.model.requests[0]
	msgs, _ := json.Marshal(pick["messages"])
	if !strings.Contains(string(msgs), "what do you think") || pick["grammar"] == nil {
		t.Errorf("pick request = %s", msgs)
	}
	// The reply prompt is Sera's: she is the {{char}}.
	reply, _ := json.Marshal(f.model.lastRequest()["messages"])
	if !strings.Contains(string(reply), "You are Sera") {
		t.Errorf("reply prompt not Sera's: %s", reply)
	}
}

func TestAddressingSomeoneAbsentBringsThemIn(t *testing.T) {
	f := newChatFixture(t)
	torvin := f.npc(t, "Torvin", "")
	view, err := f.chat.View(f.ctx, f.world.ID)
	must(t, err)
	secret, err := f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: f.world.ID, SceneID: view.SceneID,
		Role: store.RoleNarrator, Swipes: []string{"The private password is gannet."}})
	must(t, err)
	f.model.replies = []string{"Torvin grunts."}
	const call = "Torvin, where is the dinghy?"
	v, err := f.chat.Send(f.ctx, f.world.ID, call, torvin.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Cast {
		if c.ID == torvin.ID && !c.Present {
			t.Error("addressed character not brought into the scene")
		}
	}
	if len(f.model.requests) != 1 {
		t.Errorf("an addressed turn should skip the pick: %d requests", len(f.model.requests))
	}
	if p := f.model.lastPrompt(); !strings.Contains(p, call) || strings.Contains(p, "gannet") {
		t.Errorf("arrival must hear the call and nothing earlier: %s", p)
	}
	last := lastMsg(v)
	seen, err := f.st.WitnessedMessages(f.ctx, f.world.ID, torvin.ID, secret.Idx, last.Idx)
	must(t, err)
	if seen[secret.Idx] || !seen[last.Idx-1] || !seen[last.Idx] {
		t.Errorf("witnesses after arrival: %v", seen)
	}
	f.model.replies = []string{"Torvin points to the beach."}
	_, err = f.chat.Regenerate(f.ctx, f.world.ID)
	must(t, err)
	if p := f.model.lastPrompt(); !strings.Contains(p, call) || strings.Contains(p, "gannet") {
		t.Errorf("regeneration lost the arrival boundary: %s", p)
	}
}

func TestInvalidAddresseeDoesNotPostPlayerLine(t *testing.T) {
	f := newChatFixture(t)
	v, err := f.chat.View(f.ctx, f.world.ID)
	must(t, err)
	for _, id := range []string{"unknown-character", v.PlayerID} {
		_, err := f.chat.Send(f.ctx, f.world.ID, "Lost at sea.", id)
		if apperr.CodeOf(err) != apperr.CodeNotFound {
			t.Fatalf("invalid address %q: %v", id, err)
		}
	}
	next, err := f.st.NextIdx(f.ctx, f.world.ID)
	must(t, err)
	if next != 0 || len(f.model.requests) != 0 {
		t.Errorf("invalid address advanced counter to %d or called the model", next)
	}
}

func TestRegenerateAddsASwipeAndContinueExtends(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"First.", "Second.", "and then more."}
	f.chat.Send(f.ctx, f.world.ID, "Hello", NarratorID)

	v, err := f.chat.Regenerate(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := v.Messages[len(v.Messages)-1]
	if len(last.Swipes) != 2 || last.ActiveSwipe != 1 || last.Content != "*Second.*" {
		t.Fatalf("after regenerate = %+v", last)
	}
	// The regenerated prompt must not contain the reply it replaces.
	req, _ := json.Marshal(f.model.lastRequest()["messages"])
	if strings.Contains(string(req), "First.") {
		t.Errorf("regenerate saw the reply it replaces: %s", req)
	}

	v, err = f.chat.Continue(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	last = v.Messages[len(v.Messages)-1]
	if last.Content != "*Second. and then more.*" || len(last.Swipes) != 2 {
		t.Errorf("after continue = %+v", last)
	}

	v, err = f.chat.Swipe(f.ctx, f.world.ID, last.ID, 0)
	if err != nil || v.Messages[len(v.Messages)-1].Content != "*First.*" {
		t.Errorf("swipe back = %+v, %v", v.Messages, err)
	}
}

func TestEditAndDelete(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"Reply."}
	v, _ := f.chat.Send(f.ctx, f.world.ID, "Hi", NarratorID)
	v, err := f.chat.Edit(f.ctx, f.world.ID, v.Messages[1].ID, "  Edited.  ")
	if err != nil || v.Messages[1].Content != "Edited." {
		t.Fatalf("edit = %+v, %v", v.Messages, err)
	}
	if _, err := f.chat.Edit(f.ctx, f.world.ID, v.Messages[1].ID, " "); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("blank edit: %v", err)
	}
	v, err = f.chat.Delete(f.ctx, f.world.ID, v.Messages[0].ID)
	if err != nil || len(v.Messages) != 1 {
		t.Fatalf("delete = %+v, %v", v.Messages, err)
	}
	other, _ := f.st.CreateWorld(f.ctx, "Elsewhere", "")
	if _, err := f.chat.Delete(f.ctx, other.ID, v.Messages[0].ID); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("deleting across worlds: %v", err)
	}
}

func TestRegenerateOnAnEmptySceneHasNothingToRetry(t *testing.T) {
	f := newChatFixture(t)
	if _, err := f.chat.Regenerate(f.ctx, f.world.ID); apperr.CodeOf(err) != apperr.CodeNothingToRetry {
		t.Errorf("err = %v", err)
	}
}

func TestEmptyReplyIsAnErrorAndWritesNothing(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"   "}
	_, err := f.chat.Send(f.ctx, f.world.ID, "Hi", NarratorID)
	if apperr.CodeOf(err) != apperr.CodeLLMBadResponse {
		t.Errorf("err = %v", err)
	}
	v, _ := f.chat.View(f.ctx, f.world.ID)
	if len(v.Messages) != 1 {
		t.Errorf("messages = %+v (the player's line stays, no empty reply)", v.Messages)
	}
}

func TestJoinContinuation(t *testing.T) {
	for _, c := range [][3]string{
		{"He said", "nothing.", "He said nothing."},
		{"He said ", "nothing.", "He said nothing."},
		{"He said", ", quietly", "He said, quietly"},
		{"He said", "\nThen left.", "He said\nThen left."},
		{"", "x", "x"},
	} {
		if got := joinContinuation(c[0], c[1]); got != c[2] {
			t.Errorf("join(%q,%q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestDraftCharacterProposesWithoutStoring(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"*A weathered farmer leans on his pitchfork.* \"Dragons are restless.\""}
	v, _ := f.chat.Send(f.ctx, f.world.ID, "Where am I?", NarratorID)
	f.model.picks = []string{`{"name":"Edric Moss","description":"A weathered farmer.","personality":"gruff","example":"Dragons."}`}

	d, err := f.chat.DraftCharacter(f.ctx, f.world.ID, v.Messages[1].ID, "the farmer")
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "Edric Moss" || d.MesExample != "<START>\n{{char}}: \"Dragons.\"" {
		t.Errorf("draft = %+v", d)
	}
	req, _ := json.Marshal(f.model.lastRequest()["messages"])
	if !strings.Contains(string(req), "pitchfork") || !strings.Contains(string(req), "the farmer") {
		t.Errorf("draft prompt = %s", req)
	}
	cast, _ := f.chars.List(f.ctx, f.world.ID)
	if len(cast) != 1 {
		t.Errorf("drafting stored a character: %+v", cast)
	}

	f.model.picks = []string{"I would rather not."}
	if _, err := f.chat.DraftCharacter(f.ctx, f.world.ID, v.Messages[1].ID, "the farmer"); apperr.CodeOf(err) != apperr.CodeLLMBadResponse {
		t.Errorf("unusable answer: %v", err)
	}
	if _, err := f.chat.DraftCharacter(f.ctx, f.world.ID, v.Messages[1].ID, " "); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("blank who: %v", err)
	}
}
