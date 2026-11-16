package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"ipg/internal/llm"
	"ipg/internal/memory"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// The recall bench (plan: recall-eval.md). A synthetic story under testdata/recall is played
// into a fresh world and, at each checkpoint, recall runs for each case exactly as a turn
// would (memoryFor), and the case's facts are looked for in the memory blocks.
//
//	go test ./internal/app -run TestRecallEval -v                    frozen events, keyword
//	IPG_LLM_URL=... go test ./internal/app -run TestRecallEval -v    + hybrid (with embeddings)
//	IPG_LLM_URL=... go test ./internal/app -run TestLiveRecallEval -v -args -recall.freeze
//	go test ./internal/app -run TestRecallEval -v -args -recall.sweep
//
// The frozen run compares against <story>.baseline: changes are reported, -recall.strict
// fails on them and -recall.update accepts them. A witness leak always fails.
var (
	recallUpdate = flag.Bool("recall.update", false, "recall bench: accept the results as the new baseline")
	recallStrict = flag.Bool("recall.strict", false, "recall bench: fail when results differ from the baseline")
	recallFreeze = flag.Bool("recall.freeze", false, "recall bench (live): write the extracted events as the frozen events")
	recallSweep  = flag.Bool("recall.sweep", false, "recall bench: sweep memory settings over the frozen events")
	recallStory  = flag.String("recall.story", "caravan", "recall bench: the story under testdata/recall")
)

const recallDir = "testdata/recall"

type recallFixture struct {
	About string `json:"about"`
	World struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"world"`
	Player string `json:"player"`
	Cast   []struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Core        string   `json:"core"`
		Past        []string `json:"past"`
	} `json:"cast"`
	Places []string      `json:"places"`
	Scenes []recallScene `json:"scenes"`
	Cases  []recallCase  `json:"cases"`
}

type recallScene struct {
	Key     string   `json:"key"`
	Place   string   `json:"place"`
	Advance int      `json:"advance"`
	Present []string `json:"present"`
	// Lines are "Name: text" messages ("Narrator: ..." for the narrator) and directives:
	// "@join Name", "@leave Name", "@advance minutes", "@check id" and
	// "@offstage Name|importance|text" (an off-screen event only Name witnessed).
	Lines []string `json:"lines"`
}

type recallCase struct {
	ID string `json:"id"`
	// At is the checkpoint it runs at.
	At string `json:"at"`
	// Speaker is a cast name, or "narrator".
	Speaker string `json:"speaker"`
	Kind    string `json:"kind"`
	// Query, when set, is searched instead of the latest lines.
	Query string `json:"query"`
	// Want are alternatives (any one found counts); Absent must never reach the speaker;
	// Stale is reported when it shows. All match case-insensitively as substrings.
	Want   []string `json:"want"`
	Absent []string `json:"absent"`
	Stale  []string `json:"stale"`
	Note   string   `json:"note"`
	// Known names a leak the bench already knows of: it is reported, not failed, until the
	// cause is fixed (then the field goes).
	Known string `json:"known"`
}

// frozenMemory is what one live extraction made of the story, replayed by the frozen mode.
type frozenMemory struct {
	Model     string         `json:"model"`
	At        string         `json:"at"`
	Windows   []frozenWindow `json:"windows"`
	Summaries []frozenEvent  `json:"summaries"`
}

type frozenWindow struct {
	Scene  string        `json:"scene"`
	From   int           `json:"from"`
	To     int           `json:"to"`
	Events []frozenEvent `json:"events"`
}

type frozenEvent struct {
	Scene      string   `json:"scene,omitempty"`
	From       int      `json:"from,omitempty"`
	To         int      `json:"to,omitempty"`
	Kind       string   `json:"kind"`
	Importance int      `json:"importance"`
	Persist    bool     `json:"persist,omitempty"`
	Text       string   `json:"text"`
	Characters []string `json:"characters,omitempty"`
	Keywords   []string `json:"keywords,omitempty"`
	Witnesses  []string `json:"witnesses"`
}

func loadRecallFixture(t *testing.T) (recallFixture, *frozenMemory) {
	t.Helper()
	var fx recallFixture
	raw, err := os.ReadFile(filepath.Join(recallDir, *recallStory+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("%s.json: %v", *recallStory, err)
	}
	raw, err = os.ReadFile(filepath.Join(recallDir, *recallStory+".frozen.json"))
	if err != nil {
		return fx, nil
	}
	var fz frozenMemory
	if err := json.Unmarshal(raw, &fz); err != nil {
		t.Fatalf("%s.frozen.json: %v", *recallStory, err)
	}
	return fx, &fz
}

// recallWorld is the story being played into a world.
type recallWorld struct {
	t      *testing.T
	ctx    context.Context
	st     *store.Store
	chat   *ChatService
	fx     recallFixture
	world  store.World
	ids    map[string]string // lower-case name -> character id
	names  map[string]string // id -> name
	scenes map[string]string // scene key -> scene id
	keys   map[string]string // scene id -> key
	places map[string]string // place name -> location id
	open   store.Scene
	last   int // the latest message index
	// ended counts the scenes already over.
	ended int
}

func newRecallWorld(t *testing.T, ctx context.Context, chat *ChatService, fx recallFixture) *recallWorld {
	t.Helper()
	st := chat.st
	rw := &recallWorld{t: t, ctx: ctx, st: st, chat: chat, fx: fx, ids: map[string]string{},
		names: map[string]string{}, scenes: map[string]string{}, keys: map[string]string{}, places: map[string]string{}}
	w, err := st.CreateWorld(ctx, fx.World.Name, fx.World.Description)
	if err != nil {
		t.Fatal(err)
	}
	rw.world = w
	for _, c := range fx.Cast {
		ch, err := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: c.Name, Description: c.Description, Core: c.Core}, "")
		if err != nil {
			t.Fatal(err)
		}
		rw.ids[strings.ToLower(c.Name)], rw.names[ch.ID] = ch.ID, c.Name
		if c.Name == fx.Player {
			if err := st.SetPlayer(ctx, w.ID, ch.ID); err != nil {
				t.Fatal(err)
			}
		}
		var past []prompt.Past
		for _, p := range c.Past {
			past = append(past, prompt.Past{Text: p, Importance: 6})
		}
		if err := chat.addBackstory(ctx, ch, c.Name, past); err != nil {
			t.Fatal(err)
		}
	}
	for i, p := range fx.Places {
		l, err := st.CreateLocation(ctx, w.ID, p, "", float64(100+i*140), 300)
		if err != nil {
			t.Fatal(err)
		}
		rw.places[p] = l.ID
	}
	return rw
}

func (rw *recallWorld) id(name string) string {
	id, ok := rw.ids[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		rw.t.Fatalf("no character %q", name)
	}
	return id
}

// play appends the whole story, calling catchUp and then onCheck at every checkpoint, and
// catchUp once more at the end.
func (rw *recallWorld) play(catchUp func(), onCheck func(id string)) {
	t, ctx, st := rw.t, rw.ctx, rw.st
	for si, s := range rw.fx.Scenes {
		if s.Advance > 0 {
			must(t, st.AdvanceClock(ctx, rw.world.ID, s.Advance))
		}
		sc, err := st.StartScene(ctx, rw.world.ID, rw.places[s.Place])
		must(t, err)
		rw.open, rw.ended = sc, si
		rw.scenes[s.Key], rw.keys[sc.ID] = sc.ID, s.Key
		for _, n := range s.Present {
			must(t, joinScene(ctx, st, rw.world.ID, sc, rw.id(n)))
		}
		for _, line := range s.Lines {
			rw.line(line, catchUp, onCheck)
		}
	}
	catchUp()
}

func (rw *recallWorld) line(line string, catchUp func(), onCheck func(id string)) {
	t, ctx, st := rw.t, rw.ctx, rw.st
	if rest, ok := strings.CutPrefix(line, "@"); ok {
		verb, arg, _ := strings.Cut(rest, " ")
		switch verb {
		case "join":
			must(t, joinScene(ctx, st, rw.world.ID, rw.open, rw.id(arg)))
		case "leave":
			must(t, leaveScene(ctx, st, rw.world.ID, rw.open, rw.id(arg)))
		case "advance":
			n, err := strconv.Atoi(arg)
			must(t, err)
			must(t, st.AdvanceClock(ctx, rw.world.ID, n))
		case "check":
			catchUp()
			onCheck(arg)
		case "offstage":
			parts := strings.SplitN(arg, "|", 3)
			if len(parts) != 3 {
				t.Fatalf("offstage: %q", line)
			}
			imp, _ := strconv.Atoi(parts[1])
			w, err := st.World(ctx, rw.world.ID)
			must(t, err)
			_, err = st.AddEvent(ctx, rw.world.ID, store.NewEvent{
				FromIdx: rw.last, ToIdx: rw.last, Clock: w.Clock, Kind: "other", Importance: imp,
				Text: parts[2], Characters: []string{parts[0]}, Origin: store.OriginMeanwhile,
				Witnesses: []string{rw.id(parts[0])},
			})
			must(t, err)
		default:
			t.Fatalf("unknown directive %q", line)
		}
		return
	}
	who, text, ok := strings.Cut(line, ": ")
	if !ok {
		t.Fatalf("not a line: %q", line)
	}
	m := store.NewMessage{WorldID: rw.world.ID, SceneID: rw.open.ID, Swipes: []string{text}, SpeakerName: who}
	switch {
	case who == "Narrator":
		m.Role = store.RoleNarrator
	case who == rw.fx.Player:
		m.Role, m.SpeakerID = store.RolePlayer, rw.id(who)
	default:
		m.Role, m.SpeakerID = store.RoleCharacter, rw.id(who)
	}
	msg, err := st.AppendMessage(ctx, m)
	must(t, err)
	rw.last = msg.Idx
	must(t, st.AdvanceClock(ctx, rw.world.ID, 2))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// frozenCatchUp inserts the frozen windows the story has reached and the summaries of the
// scenes already over, as the background run would have saved them by now.
func (rw *recallWorld) frozenCatchUp(fz *frozenMemory) func() {
	nextWin, done := 0, map[int]bool{}
	return func() {
		for nextWin < len(fz.Windows) && fz.Windows[nextWin].To <= rw.last {
			w := fz.Windows[nextWin]
			sceneID := rw.scenes[w.Scene]
			if sceneID == "" {
				rw.t.Fatalf("frozen window in unknown scene %q", w.Scene)
			}
			loc := rw.sceneLocation(w.Scene)
			var evs []store.NewEvent
			for _, e := range w.Events {
				evs = append(evs, store.NewEvent{SceneID: sceneID, LocationID: loc, FromIdx: w.From, ToIdx: w.To,
					Clock: rw.clockAt(w.To), Kind: e.Kind, Importance: e.Importance, Text: e.Text,
					Characters: e.Characters, Keywords: e.Keywords, Persist: e.Persist, Origin: store.OriginChat,
					Witnesses: rw.witnessIDs(e.Witnesses)})
			}
			_, err := rw.st.SaveWindow(rw.ctx, rw.world.ID, "", sceneID, w.From, w.To, evs)
			must(rw.t, err)
			nextWin++
		}
		for i, s := range fz.Summaries {
			if done[i] || !rw.isEnded(s.Scene) || s.To > rw.last {
				continue
			}
			done[i] = true
			_, err := rw.st.AddEvent(rw.ctx, rw.world.ID, store.NewEvent{
				SceneID: rw.scenes[s.Scene], LocationID: rw.sceneLocation(s.Scene), FromIdx: s.From, ToIdx: s.To,
				Clock: rw.clockAt(s.To), Kind: "other", Importance: s.Importance, Text: s.Text,
				Characters: s.Characters, Persist: true, Origin: store.OriginSummary,
				Witnesses: rw.witnessIDs(s.Witnesses)})
			must(rw.t, err)
		}
		rw.chat.mem.invalidate(rw.world.ID)
	}
}

func (rw *recallWorld) isEnded(key string) bool {
	for i, s := range rw.fx.Scenes {
		if s.Key == key {
			return i < rw.ended
		}
	}
	return false
}

func (rw *recallWorld) sceneLocation(key string) string {
	for _, s := range rw.fx.Scenes {
		if s.Key == key {
			return rw.places[s.Place]
		}
	}
	return ""
}

// clockAt is the clock a message was written at, or -1.
func (rw *recallWorld) clockAt(idx int) int {
	msgs, err := rw.st.MessagesBetween(rw.ctx, rw.world.ID, idx, idx)
	if err != nil || len(msgs) == 0 {
		return -1
	}
	return msgs[0].Clock
}

func (rw *recallWorld) witnessIDs(names []string) []string {
	var out []string
	for _, n := range names {
		if id, ok := rw.ids[strings.ToLower(n)]; ok {
			out = append(out, id)
		}
	}
	return out
}

// liveCatchUp runs the background memory steps for real: extraction until it has nothing to
// do (ended scenes flush), then the scene summaries.
func (rw *recallWorld) liveCatchUp() func() {
	tried := map[string]bool{}
	return func() {
		for i := 0; i < 64; i++ {
			did, err := rw.chat.extractNext(rw.ctx, rw.world.ID, false)
			if err != nil {
				rw.t.Logf("extract: %v", err)
			}
			if !did {
				break
			}
		}
		for i := 0; i < 16; i++ {
			did, err := rw.chat.summariseNext(rw.ctx, rw.world.ID, false, tried)
			if err != nil {
				rw.t.Logf("summary: %v", err)
			}
			if !did {
				break
			}
		}
		rw.chat.mem.invalidate(rw.world.ID)
	}
}

// freeze reads the world's windows, chat events and summaries back as frozen memory.
func (rw *recallWorld) freeze(model string) frozenMemory {
	fz := frozenMemory{Model: model, At: time.Now().Format("2006-01-02")}
	wins, err := rw.st.Windows(rw.ctx, rw.world.ID)
	must(rw.t, err)
	evs, err := rw.st.Events(rw.ctx, rw.world.ID)
	must(rw.t, err)
	names := func(ids []string) []string {
		out := []string{}
		for _, id := range ids {
			out = append(out, rw.names[id])
		}
		sort.Strings(out)
		return out
	}
	byWin := map[string][]frozenEvent{}
	for _, e := range evs {
		fe := frozenEvent{Kind: e.Kind, Importance: e.Importance, Persist: e.Persist, Text: e.Text,
			Characters: e.Characters, Keywords: e.Keywords, Witnesses: names(e.Witnesses)}
		switch {
		case e.WindowID != "":
			byWin[e.WindowID] = append(byWin[e.WindowID], fe)
		case store.IsSummary(e.Origin):
			fe.Scene, fe.From, fe.To, fe.Keywords = rw.keys[e.SceneID], e.FromIdx, e.ToIdx, nil
			fz.Summaries = append(fz.Summaries, fe)
		}
	}
	sort.Slice(wins, func(i, j int) bool { return wins[i].ToIdx < wins[j].ToIdx })
	for _, w := range wins {
		fz.Windows = append(fz.Windows, frozenWindow{Scene: rw.keys[w.SceneID], From: w.FromIdx, To: w.ToIdx,
			Events: append([]frozenEvent{}, byWin[w.ID]...)})
	}
	return fz
}

// recallVariant is one set of memory options a run measures.
type recallVariant struct {
	name string
	o    MemoryOptions
}

// caseResult is where one case's facts went.
type caseResult struct {
	id, kind string
	// status: visible (the case tests nothing here), chapter, recent, pinned, recall, text
	// (found in the blocks but in no single event), unused (ranked, then cut), missed (a
	// candidate neither search found), scope (an event holds it that the speaker cannot
	// recall), lost (no event holds it), or leak-only (no want).
	status string
	known  string
	rank   int // position among the ranked events (recall then unused), 0 if not ranked
	leaks  []string
	stale  bool
	tokens int
}

func (r caseResult) found() bool {
	switch r.status {
	case "chapter", "recent", "pinned", "recall", "text":
		return true
	}
	return false
}

func (r caseResult) valid() bool { return r.status != "visible" && r.status != "leak-only" }

// runCase runs recall for a case as the next generation would, and scores it.
func (rw *recallWorld) runCase(c recallCase, o MemoryOptions, embed func(string) func() ([]float32, string)) caseResult {
	t, ctx := rw.t, rw.ctx
	sc, err := rw.chat.load(ctx, rw.world.ID)
	must(t, err)
	sp, mode := speaker{}, genReply
	if !strings.EqualFold(c.Speaker, "narrator") {
		id := rw.id(c.Speaker)
		ch, ok := sc.find(id)
		if !ok {
			t.Fatalf("%s: no speaker %q", c.ID, c.Speaker)
		}
		if ch.IsPlayer {
			mode = genImpersonate
		} else {
			sp = speaker{char: &ch}
		}
	}
	query := c.Query
	if query == "" {
		query = queryTextN(sc.msgs, o.lines())
	}
	mp := rw.chat.memoryFor(ctx, sc, scopeFor(sc, sp, mode), sc.msgs, query, embed(query), o)
	res := mp.res

	evs, err := rw.st.Events(ctx, rw.world.ID)
	must(t, err)
	text := map[string]string{}
	for _, e := range evs {
		text[e.ID] = strings.ToLower(e.Text)
	}
	var visible strings.Builder
	for _, m := range mp.history {
		visible.WriteString(strings.ToLower(m.Content))
		visible.WriteByte('\n')
	}
	blocks := strings.ToLower(res.recent + "\n" + res.recall)
	has := func(s string, pats []string) bool {
		for _, p := range pats {
			if patternIn(s, p) {
				return true
			}
		}
		return false
	}
	// The candidates are what recallBlocks may choose from: witnessed by whoever remembers,
	// and not already there to read in the history.
	scope := scopeFor(sc, sp, mode)
	firstVisible := int(^uint(0) >> 1)
	if len(mp.history) > 0 {
		firstVisible = mp.history[0].Idx
	}
	candidate := map[string]bool{}
	for _, e := range evs {
		if (e.Origin == store.OriginChat || store.IsSummary(e.Origin)) && e.FromIdx >= firstVisible {
			continue
		}
		for _, w := range e.Witnesses {
			candidate[e.ID] = candidate[e.ID] || scope.ids[w]
		}
	}

	r := caseResult{id: c.ID, kind: c.Kind, known: c.Known, tokens: llm.Estimate(res.recent) + llm.Estimate(res.recall)}
	for _, p := range c.Absent {
		if patternIn(blocks, p) {
			r.leaks = append(r.leaks, p+" (in the blocks)")
			continue
		}
		for _, h := range res.hits {
			if patternIn(text[h.ID], p) {
				r.leaks = append(r.leaks, p+" (a candidate)")
				break
			}
		}
	}
	r.stale = has(blocks, c.Stale)
	ranked := 0
	for _, h := range res.hits {
		if h.Section == "recall" || h.Section == "unused" {
			ranked++
			if r.rank == 0 && has(text[h.ID], c.Want) {
				r.rank = ranked
			}
		}
	}
	switch {
	case len(c.Want) == 0:
		r.status = "leak-only"
	case has(visible.String(), c.Want):
		r.status = "visible"
	case has(blocks, c.Want):
		r.status = "text"
		for _, sec := range []string{"chapter", "recent", "pinned", "recall"} {
			for _, h := range res.hits {
				if h.Section == sec && has(text[h.ID], c.Want) {
					r.status = sec
					break
				}
			}
			if r.status != "text" {
				break
			}
		}
	case r.rank > 0:
		r.status = "unused"
	default:
		r.status = "lost"
		for id, s := range text {
			if has(s, c.Want) {
				if candidate[id] {
					r.status = "missed"
					break
				}
				r.status = "scope"
			}
		}
	}
	return r
}

// patternIn says whether p occurs in s at the start of a word, ignoring case: "eel" is not
// in "steel", "brib" is in "bribed".
func patternIn(s, p string) bool {
	re, err := regexp.Compile(`(?i)\b` + regexp.QuoteMeta(p))
	return err == nil && re.MatchString(s)
}

// recallRun collects a variant's results over the story.
type recallRun struct {
	variant recallVariant
	results []caseResult
}

func (run recallRun) summary() (found, valid int, mrr float64, tokens int, leaks int) {
	for _, r := range run.results {
		tokens += r.tokens
		leaks += len(r.leaks)
		if !r.valid() {
			continue
		}
		valid++
		if r.found() {
			found++
			if r.status == "recall" && r.rank > 0 {
				mrr += 1 / float64(r.rank)
			} else {
				mrr++
			}
		}
	}
	if valid > 0 {
		mrr /= float64(valid)
	}
	if n := len(run.results); n > 0 {
		tokens /= n
	}
	return
}

func (run recallRun) report(t *testing.T) {
	t.Helper()
	t.Logf("=== %s", run.variant.name)
	for _, r := range run.results {
		line := fmt.Sprintf("  %-26s %-11s %-9s", r.id, r.kind, r.status)
		if r.rank > 0 {
			line += fmt.Sprintf(" rank %d", r.rank)
		}
		if r.stale {
			line += "  (stale fact shown too)"
		}
		if len(r.leaks) > 0 {
			line += "  LEAK: " + strings.Join(r.leaks, ", ")
			if r.known != "" {
				line += " (known: " + r.known + ")"
			}
		}
		t.Log(line)
	}
	found, valid, mrr, tokens, leaks := run.summary()
	byKind := map[string][2]int{}
	for _, r := range run.results {
		if r.valid() {
			k := byKind[r.kind]
			k[1]++
			if r.found() {
				k[0]++
			}
			byKind[r.kind] = k
		}
	}
	var kinds []string
	for k, v := range byKind {
		kinds = append(kinds, fmt.Sprintf("%s %d/%d", k, v[0], v[1]))
	}
	sort.Strings(kinds)
	t.Logf("  found %d/%d  mrr %.2f  ~%d tokens a case  leaks %d  [%s]", found, valid, mrr, tokens, leaks, strings.Join(kinds, ", "))
}

// recallEmbedder embeds through the live client, with vectors cached on disk by model and
// text, so reruns and sweeps cost no calls.
type recallEmbedder struct {
	client *llm.Client
	model  string // embedKey of the server's embeddings model
	path   string
	cache  map[string][]float32
	dirty  bool
}

func newRecallEmbedder(t *testing.T, ctx context.Context, settings *SettingsService) *recallEmbedder {
	client := settings.llmClient()
	if client == nil {
		return nil
	}
	info, err := settings.serverInfo(ctx)
	if err != nil || !info.Embeddings {
		return nil
	}
	e := &recallEmbedder{client: client, model: embedKey(info.EmbedModel), cache: map[string][]float32{}}
	if dir, err := os.UserCacheDir(); err == nil {
		safe := regexp.MustCompile(`[^A-Za-z0-9._-]+`).ReplaceAllString(e.model, "_")
		e.path = filepath.Join(dir, "ipg", "recall-vec", safe+".json")
		if raw, err := os.ReadFile(e.path); err == nil {
			_ = json.Unmarshal(raw, &e.cache)
		}
	}
	t.Cleanup(e.save)
	return e
}

func textKey(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:12])
}

func (e *recallEmbedder) vectors(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	var missing []int
	for i, s := range texts {
		if v, ok := e.cache[textKey(s)]; ok {
			out[i] = v
		} else {
			missing = append(missing, i)
		}
	}
	for start := 0; start < len(missing); start += embedBatch {
		part := missing[start:min(start+embedBatch, len(missing))]
		in := make([]string, len(part))
		for j, i := range part {
			in[j] = texts[i]
		}
		emb, err := e.client.Embed(ctx, in)
		if err != nil {
			return nil, err
		}
		if len(emb.Vectors) != len(in) {
			return nil, fmt.Errorf("embedded %d of %d", len(emb.Vectors), len(in))
		}
		for j, i := range part {
			out[i] = emb.Vectors[j]
			e.cache[textKey(texts[i])] = emb.Vectors[j]
			e.dirty = true
		}
	}
	return out, nil
}

// embedEvents gives every event without a vector one, from the cache where it can.
func (e *recallEmbedder) embedEvents(t *testing.T, ctx context.Context, st *store.Store, worldID string) {
	missing, err := st.MissingVectors(ctx, worldID, e.model, 10000)
	must(t, err)
	texts := make([]string, len(missing))
	for i, m := range missing {
		texts[i] = m[1]
	}
	vecs, err := e.vectors(ctx, texts)
	if err != nil {
		t.Fatalf("embedding: %v", err)
	}
	for i, m := range missing {
		must(t, st.SetVector(ctx, m[0], e.model, vecs[i]))
	}
}

// query is a turn's lazy embedding of query, through the cache.
func (e *recallEmbedder) query(ctx context.Context) func(string) func() ([]float32, string) {
	return func(q string) func() ([]float32, string) {
		return func() ([]float32, string) {
			if strings.TrimSpace(q) == "" {
				return nil, ""
			}
			v, err := e.vectors(ctx, []string{q})
			if err != nil {
				return nil, ""
			}
			return v[0], e.model
		}
	}
}

func (e *recallEmbedder) save() {
	if e == nil || !e.dirty || e.path == "" {
		return
	}
	if raw, err := json.Marshal(e.cache); err == nil {
		_ = os.MkdirAll(filepath.Dir(e.path), 0o755)
		_ = os.WriteFile(e.path, raw, 0o644)
	}
}

func noEmbed(string) func() ([]float32, string) { return func() ([]float32, string) { return nil, "" } }

// benchOptions are the memory options a run starts from: the defaults, with the background
// off (the bench runs the steps itself).
func benchOptions() MemoryOptions {
	o := defaultMemoryOptions()
	o.Auto, o.Meanwhile = false, false
	return o
}

// sweepVariants vary one setting at a time from the defaults.
func sweepVariants() []recallVariant {
	base := benchOptions()
	vs := []recallVariant{{"defaults", base}}
	with := func(name string, f func(*MemoryOptions)) {
		o := base
		f(&o)
		vs = append(vs, recallVariant{name, o})
	}
	w := func(f func(*memory.Weights)) func(*MemoryOptions) {
		return func(o *MemoryOptions) {
			ww := memory.DefaultWeights()
			f(&ww)
			o.weights = &ww
		}
	}
	for _, v := range []float64{0.4, 0.7, 0.85} {
		with(fmt.Sprintf("rrf %.2f", v), w(func(x *memory.Weights) { x.RRF = v }))
	}
	for _, v := range []float64{0, 0.1, 0.3} {
		with(fmt.Sprintf("importance %.2f", v), w(func(x *memory.Weights) { x.Importance = v }))
	}
	for _, v := range []float64{0, 0.3} {
		with(fmt.Sprintf("persist %.2f", v), w(func(x *memory.Weights) { x.Persist = v }))
	}
	for _, v := range []float64{0, 0.2} {
		with(fmt.Sprintf("recency %.2f", v), w(func(x *memory.Weights) { x.Recency = v }))
	}
	for _, v := range []float64{50, 100, 400} {
		with(fmt.Sprintf("halfLife %.0f", v), w(func(x *memory.Weights) { x.HalfLife = v }))
	}
	for _, v := range []int{4, 12} {
		with(fmt.Sprintf("topK %d", v), func(o *MemoryOptions) { o.TopK = v })
	}
	for _, v := range []int{600, 1800} {
		with(fmt.Sprintf("recallBudget %d", v), func(o *MemoryOptions) { o.RecallBudget = v })
	}
	for _, v := range []int{400, 1000} {
		with(fmt.Sprintf("recentBudget %d", v), func(o *MemoryOptions) { o.RecentBudget = v })
	}
	for _, v := range []int{0, 500} {
		with(fmt.Sprintf("chapterBudget %d", v), func(o *MemoryOptions) { o.ChapterBudget = v })
	}
	for _, v := range []int{16, 50} {
		with(fmt.Sprintf("keepRecent %d", v), func(o *MemoryOptions) { o.KeepRecent = v })
	}
	for _, v := range []int{1, 5} {
		with(fmt.Sprintf("queryLines %d", v), func(o *MemoryOptions) { o.queryLines = v })
	}
	return vs
}

// benchChat is a chat service over a fresh store, connected when url is set.
func benchChat(t *testing.T, ctx context.Context, url string) (*ChatService, *SettingsService) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "recall.db"))
	must(t, err)
	t.Cleanup(func() { st.Close() })
	settings := NewSettingsService(st)
	if url != "" {
		status, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url, APIKey: os.Getenv("IPG_LLM_KEY"),
			ChatModel: os.Getenv("IPG_LLM_MODEL"), EmbedModel: os.Getenv("IPG_LLM_EMBED_MODEL")})
		if err != nil || !status.Connected {
			t.Fatalf("connection: %+v %v", status, err)
		}
	}
	chat := NewChatService(st, settings, NewModelQueue())
	must(t, saveTrackerOptions(ctx, st, TrackerOptions{}))
	must(t, saveMemoryOptions(ctx, st, benchOptions()))
	return chat, settings
}

// casesAt groups the cases by checkpoint and checks each names one the story has.
func casesAt(t *testing.T, fx recallFixture) map[string][]recallCase {
	at := map[string][]recallCase{}
	checks := map[string]bool{}
	for _, s := range fx.Scenes {
		for _, l := range s.Lines {
			if id, ok := strings.CutPrefix(l, "@check "); ok {
				checks[id] = true
			}
		}
	}
	for _, c := range fx.Cases {
		if !checks[c.At] {
			t.Fatalf("case %s: no checkpoint %q", c.ID, c.At)
		}
		at[c.At] = append(at[c.At], c)
	}
	return at
}

// TestRecallEval plays the story over its frozen events and scores recall: keyword only,
// and hybrid too when IPG_LLM_URL serves embeddings. With -recall.sweep it measures every
// variant of sweepVariants instead of comparing with the baseline.
func TestRecallEval(t *testing.T) {
	fx, fz := loadRecallFixture(t)
	if fz == nil {
		t.Skipf("no %s.frozen.json; run TestLiveRecallEval with -recall.freeze", *recallStory)
	}
	ctx := context.Background()
	url := os.Getenv("IPG_LLM_URL")
	chat, settings := benchChat(t, ctx, url)
	var emb *recallEmbedder
	if url != "" {
		if emb = newRecallEmbedder(t, ctx, settings); emb == nil {
			t.Log("the server has no embeddings model: keyword only")
		}
	}
	variants := []recallVariant{{"defaults", benchOptions()}}
	if *recallSweep {
		variants = sweepVariants()
	}
	type mode struct {
		name  string
		embed func(string) func() ([]float32, string)
	}
	modes := []mode{{"keyword", noEmbed}}
	if emb != nil {
		modes = append(modes, mode{"hybrid:" + emb.model, emb.query(ctx)})
	}
	runs := map[string]*recallRun{}
	var order []string
	for _, m := range modes {
		for _, v := range variants {
			k := m.name + " / " + v.name
			runs[k] = &recallRun{variant: recallVariant{k, v.o}}
			order = append(order, k)
		}
	}

	at := casesAt(t, fx)
	rw := newRecallWorld(t, ctx, chat, fx)
	catch := rw.frozenCatchUp(fz)
	rw.play(func() {
		catch()
		if emb != nil {
			emb.embedEvents(t, ctx, rw.st, rw.world.ID)
			chat.mem.invalidate(rw.world.ID)
		}
	}, func(id string) {
		for _, c := range at[id] {
			for _, m := range modes {
				for _, v := range variants {
					r := rw.runCase(c, v.o, m.embed)
					runs[m.name+" / "+v.name].results = append(runs[m.name+" / "+v.name].results, r)
				}
			}
		}
	})

	if *recallSweep {
		t.Logf("%-50s %7s %5s %7s %5s", "variant", "found", "mrr", "tokens", "leaks")
		for _, k := range order {
			found, valid, mrr, tokens, leaks := runs[k].summary()
			t.Logf("%-50s %3d/%-3d %5.2f %7d %5d", k, found, valid, mrr, tokens, leaks)
		}
		return
	}
	var lines []string
	for _, k := range order {
		run := runs[k]
		run.report(t)
		modeName, _, _ := strings.Cut(k, " / ")
		for _, r := range run.results {
			if len(r.leaks) > 0 && r.known == "" {
				t.Errorf("%s (%s): witness leak: %s", r.id, modeName, strings.Join(r.leaks, ", "))
			}
			lines = append(lines, fmt.Sprintf("%s %s %s", r.id, modeName, r.status))
		}
	}
	for _, r := range runs[order[0]].results {
		if r.status == "visible" {
			t.Logf("note: %s tests nothing at its checkpoint (the fact is still in the history)", r.id)
		}
	}
	ran := map[string]bool{}
	for _, m := range modes {
		ran[m.name] = true
	}
	compareRecallBaseline(t, lines, ran)
}

// compareRecallBaseline reports how this run's lines differ from the baseline for the modes
// it ran. Lines of modes it did not run (another embeddings model) are kept as they are.
func compareRecallBaseline(t *testing.T, lines []string, ran map[string]bool) {
	t.Helper()
	path := filepath.Join(recallDir, *recallStory+".baseline")
	old := map[string]string{}
	var kept []string
	if raw, err := os.ReadFile(path); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			f := strings.Fields(l)
			if len(f) != 3 {
				continue
			}
			if ran[f[1]] {
				old[f[0]+" "+f[1]] = f[2]
			} else {
				kept = append(kept, l)
			}
		}
	}
	changed := 0
	for _, l := range lines {
		f := strings.Fields(l)
		k := f[0] + " " + f[1]
		if was, ok := old[k]; !ok {
			t.Logf("baseline: new %s: %s", k, f[2])
			changed++
		} else if was != f[2] {
			t.Logf("baseline: %s was %s, now %s", k, was, f[2])
			changed++
		}
		delete(old, k)
	}
	for k := range old {
		t.Logf("baseline: %s is gone", k)
		changed++
	}
	switch {
	case *recallUpdate:
		all := append(kept, lines...)
		sort.Strings(all)
		must(t, os.WriteFile(path, []byte(strings.Join(all, "\n")+"\n"), 0o644))
		t.Logf("baseline written: %s", path)
	case changed > 0 && *recallStrict:
		t.Errorf("%d results differ from the baseline (-recall.update accepts them)", changed)
	case changed > 0:
		t.Logf("%d results differ from the baseline (-recall.update accepts them)", changed)
	}
}

// TestLiveRecallEval plays the story with real extraction and summaries at every
// checkpoint, then the same cases, keyword and hybrid. With -recall.freeze it writes what was
// extracted as the frozen events. Needs IPG_LLM_URL; takes several minutes.
func TestLiveRecallEval(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	fx, _ := loadRecallFixture(t)
	ctx := context.Background()
	chat, settings := benchChat(t, ctx, url)
	info, _ := settings.serverInfo(ctx)
	emb := newRecallEmbedder(t, ctx, settings)
	at := casesAt(t, fx)
	keyword := &recallRun{variant: recallVariant{"live keyword", benchOptions()}}
	hybrid := &recallRun{variant: recallVariant{"live hybrid", benchOptions()}}
	rw := newRecallWorld(t, ctx, chat, fx)
	catch := rw.liveCatchUp()
	start := time.Now()
	rw.play(func() {
		catch()
		if emb != nil {
			emb.embedEvents(t, ctx, rw.st, rw.world.ID)
			chat.mem.invalidate(rw.world.ID)
		}
	}, func(id string) {
		t.Logf("checkpoint %s at message %d (%s)", id, rw.last, time.Since(start).Round(time.Second))
		for _, c := range at[id] {
			keyword.results = append(keyword.results, rw.runCase(c, benchOptions(), noEmbed))
			if emb != nil {
				hybrid.results = append(hybrid.results, rw.runCase(c, benchOptions(), emb.query(ctx)))
			}
		}
	})
	keyword.report(t)
	if emb != nil {
		hybrid.report(t)
	}
	for _, run := range []*recallRun{keyword, hybrid} {
		for _, r := range run.results {
			if len(r.leaks) > 0 && r.known == "" {
				t.Errorf("%s (%s): witness leak: %s", r.id, run.variant.name, strings.Join(r.leaks, ", "))
			}
		}
	}
	model := os.Getenv("IPG_LLM_MODEL")
	if model == "" && len(info.Models) > 0 {
		model = info.Models[0]
	}
	fz := rw.freeze(model)
	n := 0
	for _, w := range fz.Windows {
		n += len(w.Events)
	}
	t.Logf("extracted %d windows, %d events, %d summaries in %s", len(fz.Windows), n, len(fz.Summaries), time.Since(start).Round(time.Second))
	if *recallFreeze {
		raw, err := json.MarshalIndent(fz, "", "  ")
		must(t, err)
		path := filepath.Join(recallDir, *recallStory+".frozen.json")
		must(t, os.WriteFile(path, append(raw, '\n'), 0o644))
		t.Logf("frozen events written: %s", path)
	}
}
