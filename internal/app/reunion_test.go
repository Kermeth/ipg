package app

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

const (
	reunionGreeting = "Hello again! It has been a while. How have you been?"
	reunionQuestion = "Did you lend the ladder to anyone while I was gone?"
)

// laterEvent is a different small errand each time, as weeks away would bring.
func laterEvent(i int) string {
	what := []string{"swept the stall and stacked the empty baskets", "sold a bundle of candles to a fisherman's widow",
		"patched the awning after a gust of wind", "argued with a carter over the price of salt", "shared bread with the net menders",
		"counted the week's takings twice", "chased a stray dog away from the smoked fish"}
	when := []string{"at dawn", "before noon", "in the rain", "after the bell", "at dusk"}
	return fmt.Sprintf("Mira and Odo %s %s on market day %d.", what[i%len(what)], when[i%len(when)], i+1)
}

// reunionWorld: Mira and Odo shared a follow-up while the player was away, and
// then each of them lived through later unrelated off-screen events.
func reunionWorld(t *testing.T, event, kind string, later int) *socialWorld {
	t.Helper()
	w := newSocialWorld(t)
	sc, err := w.chat.load(w.ctx, w.world.ID)
	must(t, err)
	at := max(0, lastIdx(sc.msgs))
	offscreen := func(text, kind string, importance int, wit ...string) {
		w.add(t, store.NewEvent{Text: text, Kind: kind, Importance: importance, Origin: store.OriginMeanwhile,
			FromIdx: at, ToIdx: at, Characters: []string{"Mira", "Odo"}, Witnesses: wit})
	}
	offscreen(event, kind, 3, w.mira.ID, w.odo.ID)
	for i := range later {
		offscreen(laterEvent(i),
			"other", 4, w.mira.ID, w.odo.ID)
	}
	w.travel(t, "Market")
	return w
}

func (w *socialWorld) says(t *testing.T, text string) {
	t.Helper()
	v, err := w.chat.View(w.ctx, w.world.ID)
	must(t, err)
	_, err = w.st.AppendMessage(w.ctx, store.NewMessage{WorldID: w.world.ID, SceneID: v.SceneID, Role: store.RolePlayer, SpeakerID: v.PlayerID, Swipes: []string{text}})
	must(t, err)
}

func (w *socialWorld) promptFor(t *testing.T, who string) string {
	t.Helper()
	p, err := w.chat.Preview(w.ctx, w.world.ID, who)
	must(t, err)
	return joinMessages(p.Messages)
}

// A greeting gives recall nothing to look for, so only the reserved slot can
// carry an old event past a full recent block. A question finds it anyway.
func TestReunionKeepsOneEvent(t *testing.T) {
	for _, line := range []string{reunionGreeting, reunionQuestion} {
		for _, later := range []int{0, 15, 19, 60} {
			w := reunionWorld(t, socialFollowUp, "relationship", later)
			w.says(t, line)
			for _, who := range []string{w.mira.ID, w.odo.ID} {
				if n := strings.Count(w.promptFor(t, who), socialFollowUp); n != 1 {
					t.Errorf("%q after %d events: shown %d times", line, later, n)
				}
				d, err := NewMemoryService(w.chat).Debug(w.ctx, w.world.ID, who, "")
				must(t, err)
				if got, most := llm.Estimate(d.Recent), defaultMemoryOptions().RecentBudget; got > most {
					t.Errorf("recent block takes %d of %d tokens", got, most)
				}
				if later > 0 && !strings.Contains(d.Recent, laterEvent(later-1)) {
					t.Errorf("the newest event was dropped:\n%s", d.Recent)
				}
			}
		}
	}
}

// Only its witnesses are reminded, never the narrator, the player or a bystander.
func TestReunionStaysWithWitnesses(t *testing.T) {
	w := reunionWorld(t, socialFollowUp, "relationship", 30)
	_, err := w.chat.SetPresent(w.ctx, w.world.ID, w.bea.ID, true)
	must(t, err)
	w.says(t, reunionQuestion)
	for name, who := range map[string]string{"bystander": w.bea.ID, "narrator": NarratorID} {
		if strings.Contains(w.promptFor(t, who), socialFollowUp) {
			t.Errorf("%s was told", name)
		}
	}
	sc, err := w.chat.load(w.ctx, w.world.ID)
	must(t, err)
	mira, _ := sc.find(w.mira.ID)
	msgs := w.chat.buildPlan(w.ctx, genRequest{sc: sc, sp: speaker{char: &mira}, history: sc.msgs}).chat.Messages
	if last := msgs[len(msgs)-1].Content; !strings.Contains(last, socialFollowUp) {
		t.Errorf("the prompt does not end on the news:\n%s", last)
	}
	plan := w.chat.buildPlan(w.ctx, genRequest{sc: sc, sp: speaker{char: &mira}, history: sc.msgs, mode: genImpersonate})
	if strings.Contains(joinMessages(plan.chat.Messages), socialFollowUp) {
		t.Error("the impersonated player was told")
	}
}

func TestReunionEndsWithTheFirstReply(t *testing.T) {
	w := reunionWorld(t, socialFollowUp, "relationship", 30)
	w.says(t, reunionGreeting)
	v, err := w.chat.View(w.ctx, w.world.ID)
	must(t, err)
	_, err = w.st.AppendMessage(w.ctx, store.NewMessage{WorldID: w.world.ID, SceneID: v.SceneID, Role: store.RoleCharacter,
		SpeakerID: w.mira.ID, SpeakerName: "Mira", Swipes: []string{"It has been quiet here."}})
	must(t, err)
	w.says(t, "Good to hear.")
	if strings.Contains(w.promptFor(t, w.mira.ID), socialFollowUp) {
		t.Error("still reserved after Mira answered")
	}
	if !strings.Contains(w.promptFor(t, w.odo.ID), socialFollowUp) {
		t.Error("Odo has not spoken yet and lost it")
	}
	// The next absence has its own news. This one is old by then.
	w.travel(t, "Tavern")
	w.travel(t, "Docks")
	w.says(t, "Off we go.")
	w.travel(t, "Market")
	w.says(t, reunionGreeting)
	if strings.Contains(w.promptFor(t, w.mira.ID), socialFollowUp) {
		t.Error("an earlier absence came back")
	}
}

func TestReunionRespectsTheBudget(t *testing.T) {
	w := reunionWorld(t, socialFollowUp, "relationship", 30)
	w.says(t, reunionGreeting)
	o := defaultMemoryOptions()
	o.RecentBudget = 0
	must(t, saveMemoryOptions(w.ctx, w.st, o))
	if o = loadMemoryOptions(w.ctx, w.st); o.RecentBudget != 0 {
		t.Skipf("the smallest recent budget is %d", o.RecentBudget)
	}
	if strings.Contains(w.promptFor(t, w.mira.ID), socialFollowUp) {
		t.Error("shown with the recent block turned off")
	}
}

func TestReunionPicksTheEvent(t *testing.T) {
	r := &reunion{who: "mira", scene: "s2", from: 10, joined: 20}
	ev := func(id, origin, kind string, importance, at int) store.Event {
		return store.Event{ID: id, Origin: origin, Kind: kind, Importance: importance, ToIdx: at, Witnesses: []string{"mira", "odo"}}
	}
	m := store.OriginMeanwhile
	for name, tc := range map[string]struct {
		events []store.Event
		want   string
	}{
		"nothing":            {nil, ""},
		"focused first":      {[]store.Event{ev("a", m, "action", 2, 12), ev("b", m, "other", 7, 15)}, "a"},
		"then importance":    {[]store.Event{ev("a", m, "other", 5, 12), ev("b", m, "other", 3, 15)}, "a"},
		"then the latest":    {[]store.Event{ev("a", m, "relationship", 3, 12), ev("b", m, "action", 3, 15)}, "b"},
		"an earlier absence": {[]store.Event{ev("a", m, "action", 5, 9)}, ""},
		"not off-screen":     {[]store.Event{ev("a", store.OriginChat, "relationship", 9, 12)}, ""},
	} {
		if got := r.event(tc.events, nil); got != tc.want {
			t.Errorf("%s: got %q", name, got)
		}
	}
	private := ev("a", m, "action", 5, 12)
	private.Witnesses = []string{"mira"}
	if got := r.event([]store.Event{private}, nil); got != "" {
		t.Error("a private step was offered")
	}
	if (*reunion)(nil).event([]store.Event{ev("a", m, "action", 5, 12)}, nil) != "" {
		t.Error("somebody absent has news")
	}
}

var reunionRuns = flag.Int("reunion.runs", 3, "paired replies per live reunion case")

// The same first reply with and without the closing line. Read the replies:
// the marker only shows that the subject came up.
func TestLiveReunion(t *testing.T) {
	const url = "http://127.0.0.1:5001"
	if os.Getenv("IPG_LLM_URL") != url {
		t.Skip("set IPG_LLM_URL to the loopback KoboldCpp server")
	}
	for _, c := range []struct{ event, kind, marker string }{
		{"Mira refused to let Odo row their boat after he ran it aground.", "relationship", "boat"},
		{"Mira gave Odo his own key to the strongbox.", "relationship", "key"},
	} {
		w := reunionWorld(t, c.event, c.kind, 30)
		_, err := w.chat.settings.SaveConnection(t.Context(), ConnectionInput{BaseURL: url})
		must(t, err)
		for who, text := range map[string]string{
			w.mira.ID: "Mira runs a market stall she built up from one borrowed table. She is dry, proud and quick to notice a short count. She keeps old friends close and says what she thinks of them. She and Odo have worked together for six years.",
			w.odo.ID:  "Odo is Mira's partner at the stall. He is strong, forgetful and generous, and he hates to disappoint her.",
		} {
			_, err := w.st.DB().Exec(`UPDATE characters SET description = ? WHERE id = ?`, text, who)
			must(t, err)
		}
		w.says(t, reunionGreeting)
		sc, err := w.chat.load(w.ctx, w.world.ID)
		must(t, err)
		mira, _ := sc.find(w.mira.ID)
		plan := w.chat.buildPlan(w.ctx, genRequest{sc: sc, sp: speaker{char: &mira}, history: sc.msgs})
		line := newsLine("Mira", sc.player.Name, c.event)
		rewrite := func(pairs ...string) llm.ChatRequest {
			req := plan.chat
			req.Messages = nil
			for _, m := range plan.chat.Messages {
				m.Content = strings.NewReplacer(pairs...).Replace(m.Content)
				req.Messages = append(req.Messages, m)
			}
			return req
		}
		if body := joinMessages(plan.chat.Messages); strings.Count(body, line) != 1 {
			t.Fatalf("the prompt lacks the line:\n%s", body)
		}
		arms := []struct {
			name string
			req  llm.ChatRequest
		}{
			{"none", rewrite("\n"+line, "", line, "")},
			{"last", plan.chat},
		}
		for i := range *reunionRuns {
			for _, arm := range arms {
				req := arm.req
				seed := int64(271828 + 1009*(i+3))
				req.Samplers.Seed = &seed
				start := time.Now()
				res, err := w.chat.settings.llmClient().Chat(t.Context(), req)
				must(t, err)
				fin := prompt.FinishReply(res.Text, prompt.ReplyInput{Writer: plan.writer, Others: plan.out.Others,
					Formats: plan.formats, Rolls: true, Cut: res.FinishReason == "length"})
				t.Logf("reply %s arm=%s seed=%d mentioned=%t words=%d elapsed=%s\n%s", c.marker, arm.name, seed,
					strings.Contains(strings.ToLower(fin.Text), c.marker), len(strings.Fields(fin.Text)),
					time.Since(start).Round(time.Millisecond), fin.Text)
			}
		}
	}
}
