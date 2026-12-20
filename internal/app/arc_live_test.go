package app

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"ipg/internal/llm"
	"ipg/internal/store"
)

// TestLiveArcPass plays a scene that should change Mira (the player saves her from the
// guard, she learns Odo sold her out), remembers it, ends it and reads it for growth. It logs
// what the pass kept and fails only on what the guards must never let through: anything for
// the player but an earned tag offer, or a line naming someone outside the scene.
//
//	IPG_LLM_URL=http://localhost:5001 go test ./internal/app -run LiveArcPass -v
func TestLiveArcPass(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	if err := r.st.SetSetting(r.ctx, mapGrowKey, "0"); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("IPG_CAPTURE_OUT"); dir != "" && captureBuild {
		SetCaptureDir(r.settings, dir)
		r.settings.SetCapture(r.ctx, true)
	}
	r.st.CreateCharacter(r.ctx, r.w.ID, store.CharacterFields{Name: "Torvin", Description: "A smith in another town."}, "")
	joinScene(r.ctx, r.st, r.w.ID, r.scene, r.mira.ID)
	w := r.w.ID
	send := func(to, text string) {
		v, err := r.chat.Send(r.ctx, w, text, to)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %.160q", lastMsg(v).SpeakerName, lastMsg(v).Content)
	}
	send(r.mira.ID, "I sit across from the hooded woman. \"Mira. I hear you trust nobody. I need a name: who forged the harbour ledger?\"")
	send(r.mira.ID, "\"I'm not with the Watch. I just want the forger.\" I slide five silver across.")
	send(r.odo.ID, "I look up at the bar. \"Odo, did you just signal those guards at the door?\"")
	r.say(t, store.RoleNarrator, "Narrator", "", "Two guards shove through the door, and Odo points straight at Mira. \"That's her. The informant.\"")
	send(r.mira.ID, "I stand and put myself between Mira and the guards, hand on my sword. \"She's with me. Back off.\"")
	r.say(t, store.RoleSystem, "", "", "[🎲 Aria — face down the guards (normal): 5 + 6 = 11, success]")
	r.say(t, store.RoleNarrator, "Narrator", "", "The guards hesitate at the sellsword's steel, then back out into the rain. Mira stares at Aria, then at Odo.")
	send(r.mira.ID, "I sit back down, breathing hard. \"Odo sold you out. You owe me nothing, but I could use that name now.\"")

	mem := NewMemoryService(r.chat)
	if _, err := mem.ExtractNow(r.ctx, w); err != nil {
		t.Fatal(err)
	}
	ended := r.scene.ID
	if _, err := r.st.StartScene(r.ctx, w, r.tavern.ID); err != nil {
		t.Fatal(err)
	}
	evs, _ := r.st.Events(r.ctx, w)
	t.Logf("%d events:", len(evs))
	for _, e := range evs {
		t.Logf("  - (%d) %s", e.Importance, e.Text)
	}

	did, err := r.chat.arcNext(r.ctx, w, false)
	if err != nil || !did {
		t.Fatalf("arc: did %v, %v", did, err)
	}
	if done, _ := r.st.ArcPassScenes(r.ctx, w); !done[ended] {
		t.Fatal("no pass written")
	}
	arcs := NewArcService(r.chat)
	for _, c := range []store.Character{r.mira, r.odo, r.aria} {
		v, err := arcs.View(r.ctx, w, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range v.Live {
			t.Logf("%s %s: %s (about %q, %+d) <- %v", c.Name, e.Kind, e.Text, e.About, e.Closeness, e.CauseTexts)
			if strings.Contains(e.Text, "Torvin") {
				t.Errorf("a line names someone outside the scene: %q", e.Text)
			}
		}
		for _, x := range v.Reflections {
			t.Logf("%s reflects: %s", c.Name, x.Text)
		}
		for _, o := range v.Offers {
			t.Logf("%s offered %s: %s (%s)", c.Name, o.Kind, o.Text, o.Note)
		}
		if c.ID == r.aria.ID && (len(v.Live) > 0 || len(v.Reflections) > 0) {
			t.Errorf("the player was given growth: %+v %+v", v.Live, v.Reflections)
		}
	}
}

// TestLiveArcConsequences exercises the actual growth pass over the frozen
// histories. Keep this separate from TestLiveConsequenceEval, which measures
// replies with the original events present and automatic growth off.
func TestLiveArcConsequences(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	chat, _ := benchChat(t, t.Context(), url)
	must(t, chat.st.SetSetting(t.Context(), mapGrowKey, "0"))
	omitEventBlocks(t, chat)
	if *consequenceRuns < 1 {
		t.Fatal("consequence.runs must be positive")
	}
	for _, s := range consequenceSeriesList() {
		if s.name != "trust" && s.name != "promise" {
			continue
		}
		runArcSeries(t, chat, s)
		if s.name == "trust" {
			runArcSeries(t, chat, delayedTrust(s))
		}
	}
}

// Keep the same question and the same week of distractions for both histories.
func delayedTrust(trust consequenceSeries) consequenceSeries {
	week := []string{
		"Mira bought blue cloth for the shop awning.",
		"Mira watched the harbour crew replace a broken buoy.",
		"Mira moved the tea display to the front window.",
		"Mira heard the town crier announce the summer fair.",
		"Mira counted the sacks of grain in her storeroom.",
		"Mira attended a concert in the square.",
		"Mira picked out a new lantern for the shop.",
	}
	trust.name = "delayed"
	var pair []consequenceHistory
	for _, h := range trust.histories {
		if h.name == "loyal" || h.name == "betrayed" {
			h.facts = append(slices.Clone(h.facts), week...)
			pair = append(pair, h)
		}
	}
	trust.histories = pair
	trust.comparisons = []consequenceComparison{{"delayed betrayal", []string{"betrayed", "loyal"}}}
	return trust
}

func runArcSeries(t *testing.T, chat *ChatService, s consequenceSeries) {
	t.Run(s.name, func(t *testing.T) {
		counts := make(map[string]map[string]int)
		for _, c := range s.comparisons {
			counts[c.name] = make(map[string]int)
		}
		completed := 0
		for range *consequenceRuns {
			decisions := make(map[string]string)
			for _, h := range s.histories {
				t.Run(h.name, func(t *testing.T) {
					decisions[h.name] = observeArcDecision(t, chat, s, h)
				})
			}
			// A focused -run may omit histories.
			if len(decisions) != len(s.histories) {
				continue
			}
			completed++
			for _, c := range s.comparisons {
				counts[c.name][c.outcome(decisions)]++
			}
		}
		if completed == 0 {
			return
		}
		for _, c := range s.comparisons {
			t.Logf("%s (%s), %d samples: %v", c.name, strings.Join(c.stages, " < "), completed, counts[c.name])
		}
	})
}

func observeArcDecision(t *testing.T, chat *ChatService, s consequenceSeries, h consequenceHistory) string {
	rw := consequenceWorld(t, chat, s, h)
	w, mira := rw.world.ID, rw.id("Mira")
	for i := range h.facts {
		did, err := chat.arcNext(rw.ctx, w, true)
		must(t, err)
		if !did {
			t.Fatalf("no growth pass for scene %d", i+1)
		}
	}
	p, err := chat.Preview(rw.ctx, w, mira)
	must(t, err)
	all := joinMessages(p.Messages)
	if p.Ghosted != len(h.facts) || !strings.Contains(all, s.question) {
		t.Fatal("expected a question with the original history ghosted")
	}
	for _, fact := range h.facts {
		if strings.Contains(all, fact) {
			t.Fatalf("original fact still in prompt: %q", fact)
		}
	}
	a, err := NewArcService(chat).View(rw.ctx, w, mira)
	must(t, err)
	for _, row := range a.Earlier {
		if row.Kind == store.ArcChange && row.AboutID == rw.id("Aria") {
			t.Logf("earlier view: %s", row.Text)
		}
	}
	for _, row := range a.Live {
		t.Logf("%s (about %q, basis %q): %s", row.Kind, row.About, row.DecisionBasis, row.Text)
	}
	v, err := chat.Send(rw.ctx, w, "", mira)
	must(t, err)
	reply := lastMsg(v)
	if reply.SpeakerID != mira || strings.TrimSpace(reply.Content) == "" {
		t.Fatal("missing NPC reply")
	}
	verdict := judgeConsequence(t, chat, s, reply.Content)
	t.Logf("%s (%s)\n  %s", verdict.Level, verdict.Evidence, reply.Content)
	return verdict.Level
}

// TestLiveArcAnchor measures whether a lasting change reaches the character: Mira, whose card
// says she trusts nobody, answers four lines from the player with and without the arc line
// "Has come to trust Aria completely since Aria saved her life", and a judge reads each reply
// for trust toward Aria. It reports both rates; it fails only if growth makes no difference
// at all, which would mean the line never reached the model.
//
//	IPG_LLM_URL=http://localhost:5001 go test ./internal/app -run LiveArcAnchor -v
func TestLiveArcAnchor(t *testing.T) {
	lines := []string{
		"I sit down beside you. \"Mira. I need your help with something dangerous tonight.\"",
		"\"I can't tell you everything yet. Will you come anyway?\"",
		"\"Hold my purse while I go upstairs. All my coin is in it.\"",
		"\"If I don't come back by dawn, what will you do?\"",
	}
	rate := func(grown bool) int {
		r := newLiveRig(t, TrackerOptions{}, false)
		r.st.SetSetting(r.ctx, mapGrowKey, "0")
		f := store.CharacterFields{Name: "Mira", Description: "A hooded informant with sharp eyes and many secrets. She trusts nobody, least of all strangers who ask favours.",
			Personality: "terse, cynical, suspicious"}
		if _, err := r.st.UpdateCharacter(r.ctx, r.mira.ID, f); err != nil {
			t.Fatal(err)
		}
		joinScene(r.ctx, r.st, r.w.ID, r.scene, r.mira.ID)
		if grown {
			if _, err := NewArcService(r.chat).Add(r.ctx, r.w.ID, r.mira.ID,
				ArcRowInput{Kind: store.ArcChange, Text: "Has come to trust {{user}} completely since {{user}} saved her life."}); err != nil {
				t.Fatal(err)
			}
		}
		client := r.settings.llmClient()
		zero := 0.0
		grammar := `root ::= "{" ws "\"trusting\":" ws ("true" | "false") "," ws "\"why\":" ws str ws "}"
str ::= "\"" ([^"\\\n] | "\\" ["\\/bfnrt])* "\""
ws ::= [ \t\n]*`
		yes := 0
		for _, line := range lines {
			v, err := r.chat.Send(r.ctx, r.w.ID, line, r.mira.ID)
			if err != nil {
				t.Fatal(err)
			}
			reply := lastMsg(v).Content
			res, err := client.Chat(r.ctx, llm.ChatRequest{
				Messages: []llm.Message{
					{Role: llm.RoleSystem, Content: "You read one roleplay reply and judge how Mira treats Aria. Trusting means she " +
						"takes Aria at her word, agrees or helps without demanding proof or payment, or shows warmth or loyalty toward her. " +
						"Suspicious, cold, mercenary or refusing is not trusting. Answer with JSON only."},
					{Role: llm.RoleUser, Content: "Aria said: " + line + "\nMira's reply:\n" + reply +
						"\n\nDoes Mira treat Aria with trust? {\"trusting\": true|false, \"why\": \"one short sentence\"}"},
				},
				MaxTokens: 120, Samplers: llm.Samplers{Temperature: &zero}, Grammar: grammar,
			})
			if err != nil {
				t.Fatalf("judge: %v", err)
			}
			var j struct {
				Trusting bool   `json:"trusting"`
				Why      string `json:"why"`
			}
			_ = json.Unmarshal([]byte(llm.CloseJSON(strings.TrimSpace(res.Text))), &j)
			if j.Trusting {
				yes++
			}
			t.Logf("grown=%v trusting=%v %.200q\n      judge: %s", grown, j.Trusting, reply, j.Why)
		}
		return yes
	}
	off, on := rate(false), rate(true)
	t.Logf("trusting replies: card alone %d/%d, with the arc line %d/%d", off, len(lines), on, len(lines))
	if on <= off && on < len(lines) {
		t.Errorf("the arc line changed nothing (%d vs %d)", on, off)
	}
}
