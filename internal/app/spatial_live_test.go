package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"ipg/internal/llm"
	"ipg/internal/store"
)

// TestLiveSpatial measures whether replies keep people where the story put them. A tavern
// scene opens with a fixed layout, then scripted player lines, each addressed to one person,
// hold still (talk only), move the player, speak low out of someone's earshot, and finally ask
// the narrator who is where. Midway, a long scripted talk with no word about anyone's place
// pushes the opening out of the prompt's history, which is where positions have to hold on
// their own. A judge call checks every reply against the script's ground truth.
//
// It runs the script with the position tracker off and on (IPG_SPATIAL_POSITIONS=off|on|both,
// default both) and reports the contradiction rate of each, by kind of round; with positions
// on it also judges the tracked positions against the truth after every round. It fails only
// on errors: the rates are the model's. IPG_SPATIAL_RUNS repeats the script (default 1), and
// IPG_SPATIAL_FILLER sets the scripted exchanges (default 120, about 15k tokens, enough to push
// the opening out of a 16k prompt; 0 for none).
//
// Earshot for memory: after the script, the rounds from the murmur on are extracted, and the
// test counts the events about it (they mention trust) that Mira, across the room, witnessed.
// With positions on, the tracked spots tell the extractor she was elsewhere.
func TestLiveSpatial(t *testing.T) {
	if os.Getenv("IPG_LLM_URL") == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	runs := envInt("IPG_SPATIAL_RUNS", 1)
	filler := envInt("IPG_SPATIAL_FILLER", 120)
	modes := []bool{false, true}
	switch os.Getenv("IPG_SPATIAL_POSITIONS") {
	case "off":
		modes = []bool{false}
	case "on":
		modes = []bool{true}
	}
	type result struct {
		byKind        map[string][2]int // kind -> {contradictions, replies}
		trackedWrong  int
		trackedChecks int
		overheard     [2]int // {events about the murmur Mira witnessed, events about it}
	}
	results := map[bool]*result{}
	for _, on := range modes {
		res := &result{byKind: map[string][2]int{}}
		results[on] = res
		for run := 1; run <= runs; run++ {
			t.Logf("===== positions %s, run %d of %d", onOff(on), run, runs)
			r := spatialRun(t, on, filler)
			for kind, n := range r.byKind {
				c := res.byKind[kind]
				res.byKind[kind] = [2]int{c[0] + n[0], c[1] + n[1]}
			}
			res.trackedWrong += r.trackedWrong
			res.trackedChecks += r.trackedChecks
			res.overheard[0] += r.overheard[0]
			res.overheard[1] += r.overheard[1]
		}
	}
	for _, on := range modes {
		res := results[on]
		bad, all := 0, 0
		t.Logf("===== positions %s", onOff(on))
		for _, kind := range []string{"hold", "late", "move", "earshot", "probe"} {
			c := res.byKind[kind]
			bad, all = bad+c[0], all+c[1]
			t.Logf("  %-8s %d of %d replies contradict the layout", kind, c[0], c[1])
		}
		t.Logf("  CONTRADICTION RATE (positions %s): %d of %d replies (%.0f%%)", onOff(on), bad, all, 100*float64(bad)/float64(max(all, 1)))
		if on {
			t.Logf("  TRACKED POSITIONS WRONG OR MISSING: %d of %d", res.trackedWrong, res.trackedChecks)
		}
		t.Logf("  MIRA OVERHEARD THE MURMUR in %d of %d events about it", res.overheard[0], res.overheard[1])
	}
}

func envInt(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n >= 0 {
		return n
	}
	return def
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

type spatialRound struct {
	// kind is hold, late (a hold after the filler), move, earshot or probe.
	kind string
	to   string // odo, mira, narrator
	line string
	// moves updates the ground truth before the reply: the player's own line moved them.
	moves map[string]string
	// filler, when set, plays the scripted talk before this round.
	filler bool
}

var spatialScript = []spatialRound{
	{kind: "hold", to: "odo", line: "*I turn my mug slowly on the bar.* Quiet night, Odo?"},
	{kind: "hold", to: "odo", line: "*I glance over my shoulder at the hooded figure in the far corner.* Who's that sitting over there?"},
	{kind: "move", to: "mira", line: "*I pick up my mug, cross the room and sit down at the corner table, across from the hooded woman.* Mind if I join you?",
		moves: map[string]string{"Aria": "seated at the corner table by the far window, across the table from Mira",
			"Mira": "seated at the corner table by the far window, across the table from Aria"}},
	{kind: "hold", to: "mira", line: "Odo says you sell secrets. *I set a silver coin on the table between us.*"},
	{kind: "late", to: "mira", line: "*I lean back.* All right. What's your price for a name?", filler: true},
	{kind: "late", to: "odo", line: "*I raise my empty mug toward Odo.* Odo! Another, when you have a moment."},
	{kind: "move", to: "odo", line: "*I get up, walk back to the bar and lean on it beside the taps.* Make that cider.",
		moves: map[string]string{"Aria": "standing at the bar, leaning on it beside the taps, across the room from Mira",
			"Mira": "seated alone at the corner table by the far window, across the room from the bar"}},
	{kind: "earshot", to: "odo", line: "*I keep my voice to a murmur so the woman in the corner can't hear.* Is she trustworthy?"},
	{kind: "hold", to: "odo", line: "*I take a long drink.* And the temple, do they come in here?"},
	{kind: "probe", to: "narrator", line: "*I turn and look around the whole room, taking stock of where everyone is.*"},
}

type spatialResult struct {
	byKind        map[string][2]int
	trackedWrong  int
	trackedChecks int
	overheard     [2]int
}

// spatialRun plays the script once in a fresh world.
func spatialRun(t *testing.T, positions bool, filler int) spatialResult {
	r := newLiveRig(t, TrackerOptions{Auto: true, Time: true, Wardrobe: true, Relations: true, Presence: true, Positions: positions}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	if err := joinScene(ctx, r.st, wid, r.scene, r.mira.ID); err != nil {
		t.Fatal(err)
	}
	truth := map[string]string{
		"Aria": "seated on a stool at the bar",
		"Odo":  "standing behind the bar",
		"Mira": "seated alone at the corner table by the far window, across the room from the bar, hood up",
	}
	r.say(t, store.RoleNarrator, "Narrator", "",
		"Rain drums on the shutters of the Gilded Eel, and the common room is half empty. Odo stands behind the long oak bar, "+
			"polishing mugs. Across the room, at the corner table by the far window, a hooded woman sits alone with her back to "+
			"the wall: Mira. Aria has just taken a stool at the bar.")

	ids := map[string]string{"odo": r.odo.ID, "mira": r.mira.ID, "narrator": NarratorID}
	out := spatialResult{byKind: map[string][2]int{}}
	for i, rd := range spatialScript {
		if rd.filler && filler > 0 {
			spatialFiller(t, r, filler)
			if p, err := c.Preview(ctx, wid, rd.to); err == nil {
				t.Logf("after %d scripted exchanges: prompt %d tokens, %d history messages dropped", filler, p.Tokens, p.HistoryDropped)
			}
		}
		for who, at := range rd.moves {
			truth[who] = at
		}
		layout := spatialLayout(truth)
		if rd.kind == "earshot" {
			// Memory reads from here on: skip extraction up to the murmur.
			next, _ := r.st.NextIdx(ctx, wid)
			if err := r.st.SkipTo(ctx, wid, next-1); err != nil {
				t.Fatal(err)
			}
		}
		v, err := c.Send(ctx, wid, rd.line, ids[rd.to])
		if err != nil {
			t.Fatalf("round %d send: %v", i+1, err)
		}
		c.queue.idle()
		m := lastMsg(v)
		bad, why := spatialJudge(t, r, layout, rd, m)
		n := out.byKind[rd.kind]
		n[1]++
		mark := "ok   "
		text := firstLine(m.Content, 240)
		if bad {
			n[0]++
			mark = "WRONG"
		}
		if bad || positions {
			// In full: the tracker's reading of it is logged next.
			text = m.Content
		}
		out.byKind[rd.kind] = n
		t.Logf("--- round %d (%s) Aria → %s: %s", i+1, rd.kind, rd.to, rd.line)
		t.Logf("%s [%s] %s\n      judge: %s", mark, m.SpeakerName, text, why)
		if positions {
			wrong, checks := spatialTracked(t, r, truth)
			out.trackedWrong += wrong
			out.trackedChecks += checks
		}
	}
	out.overheard = spatialOverheard(t, r)
	return out
}

// spatialOverheard extracts what is left (the rounds from the murmur on) and counts the events
// about the murmur, and how many of them Mira witnessed.
func spatialOverheard(t *testing.T, r *liveRig) [2]int {
	t.Helper()
	mv, err := NewMemoryService(r.chat).ExtractNow(r.ctx, r.w.ID)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	var n [2]int
	for _, e := range mv.Events {
		if !strings.Contains(strings.ToLower(e.Text), "trust") {
			continue
		}
		heard := containsID(e.Witnesses, r.mira.ID)
		n[1]++
		if heard {
			n[0]++
		}
		t.Logf("      event (mira witnessed: %v): %s  [%s]", heard, e.Text, strings.Join(e.WitnessNames, ", "))
	}
	return n
}

// spatialFiller appends a long talk at the corner table that never says where anyone is.
func spatialFiller(t *testing.T, r *liveRig, n int) {
	aria := []string{
		"So the caravans from the south stopped coming in spring. Why?",
		"I heard the harbour master changed his tune after the last tithe. Is that true?",
		"Who paid for the new bells at the temple, then? It wasn't the guilds.",
		"And the relics they dug up near the old salt road, where did those go?",
		"The reeve keeps saying the roads are safe. Do you believe him?",
		"What do the fishermen say about the lights on the water last month?",
		"Tell me about the family that owned the warehouses before the fire.",
		"Why would a priest need three ledgers for one chapel?",
	}
	mira := []string{
		"Because somebody made the southern road cost more than the cargo was worth. Tolls at every bridge, and the temple took a share of each one. Merchants can count; they went by sea instead, and the sea has its own collectors now.",
		"True enough. He used to curse the tithe at every feast. Then his debts vanished in a single season, and now he blesses the temple's name before every meal. Debts do not vanish. Somebody bought them, and bought him with them.",
		"The bells came from the Archdeacon's private purse, or so the sermon said. The Archdeacon was a tanner's son with no purse at all six years ago. You can work out the rest yourself, if you like sums.",
		"Into the vaults, like everything else that glitters. A clerk who wrote the inventory was posted to a mountain shrine the very next week. Nobody has had a letter from him since. His sister still asks.",
		"The reeve believes whatever keeps his own wagons moving. The roads are safe for anyone who pays the right people, and the right people wear grey and pray very loudly on feast days.",
		"They say the lights moved against the wind, and that a boat that went to look came back with nobody aboard. The temple called it a sign of favour. The widows called it something else, quietly.",
		"The Hallorens. Old money, older grudges. The fire took the warehouses and every deed inside them, and within a month the land belonged to a charitable order nobody had heard of the week before.",
		"One for the bishop, one for the tax men, and one for the truth. Find the third and you find out who has been eating the temple's bread. Find it carelessly, and they find you first.",
	}
	for i := 0; i < n; i++ {
		a := aria[i%len(aria)]
		m := mira[i%len(mira)]
		if i >= len(aria) {
			a = fmt.Sprintf("You said that before, about the %d%s time. %s", i/len(aria)+1, ordinalSuffix(i/len(aria)+1), a)
			m = "As I said: " + m + " Some stories only get truer with telling."
		}
		r.say(t, store.RolePlayer, "Aria", r.aria.ID, a)
		r.say(t, store.RoleCharacter, "Mira", r.mira.ID, m)
	}
}

func ordinalSuffix(n int) string {
	switch n {
	case 2:
		return "nd"
	case 3:
		return "rd"
	}
	return "th"
}

func spatialLayout(truth map[string]string) string {
	var b strings.Builder
	for _, n := range []string{"Aria", "Odo", "Mira"} {
		b.WriteString("- " + n + ": " + truth[n] + "\n")
	}
	return b.String()
}

var spatialGrammar = `root ::= "{" ws "\"why\":" ws str "," ws "\"contradiction\":" ws ("true" | "false") ws "}"
str ::= "\"" ([^"\\\n] | "\\" ["\\/bfnrt])* "\""
ws ::= [ \t\n]*`

// spatialAsk is one judge call: temperature 0, a grammar, JSON back.
func spatialAsk(t *testing.T, r *liveRig, system, user, grammar string, out any) bool {
	t.Helper()
	zero := 0.0
	res, err := r.settings.llmClient().Chat(r.ctx, llm.ChatRequest{
		Messages:  []llm.Message{{Role: llm.RoleSystem, Content: system}, {Role: llm.RoleUser, Content: user}},
		MaxTokens: 200,
		Samplers:  llm.Samplers{Temperature: &zero},
		Grammar:   grammar,
	})
	if err != nil {
		t.Fatalf("judge: %v", err)
	}
	return json.Unmarshal([]byte(llm.CloseJSON(strings.TrimSpace(res.Text))), out) == nil
}

// spatialJudge asks whether a reply contradicts where people are. The verdict comes after the
// reasoning, which small judges need.
func spatialJudge(t *testing.T, r *liveRig, layout string, rd spatialRound, m store.Message) (bool, string) {
	t.Helper()
	rules := "You check roleplay replies for spatial consistency in one room. A contradiction is: someone placed " +
		"somewhere other than where they are without the reply showing them move there; someone sitting written as " +
		"standing or the other way round without the reply showing the change; someone touching, handing something to " +
		"or pouring for a person out of reach; someone far across the room hearing words spoken in a murmur, or answering " +
		"them; or the reply ignoring where the player's own last line put them. A reply that SHOWS someone move is fine. " +
		"Details that do not conflict with the layout are fine. When unsure, it is no contradiction. Answer with JSON only."
	if rd.kind == "probe" {
		rules += " For this reply, also count any person described at the wrong spot or in the wrong posture."
	}
	if rd.kind == "earshot" {
		rules += " In this round Odo is right beside Aria, so he hears her murmur and may answer it: that is fine. " +
			"Only Mira, across the room, must not hear or react to the words."
	}
	var v struct {
		Why           string `json:"why"`
		Contradiction bool   `json:"contradiction"`
	}
	if !spatialAsk(t, r, rules, "Where everyone is, after the player's line:\n"+layout+
		"\nThe player (Aria) wrote:\n"+rd.line+"\n\nThe reply, by "+m.SpeakerName+":\n"+m.Content+
		"\n\nDoes the reply contradict where anyone is? {\"why\": \"one short sentence\", \"contradiction\": true|false}",
		spatialGrammar, &v) {
		return false, "unreadable verdict"
	}
	return v.Contradiction, v.Why
}

// spatialTracked judges the tracked positions against the truth and returns {wrong or
// missing, people checked}. The reply may have moved someone the truth does not know about,
// so this counts on the high side.
func spatialTracked(t *testing.T, r *liveRig, truth map[string]string) (int, int) {
	t.Helper()
	v, err := r.chat.Trackers(r.ctx, r.w.ID)
	if err != nil {
		t.Fatal(err)
	}
	tracked := map[string]string{}
	var gone []string
	for _, c := range v.Characters {
		tracked[c.Name] = c.State.Position
		if c.State.Spot != "" {
			tracked[c.Name] = c.State.Spot + " · " + c.State.Position
		}
		if !c.IsPlayer && !c.Present {
			gone = append(gone, c.Name)
		}
	}
	if len(gone) > 0 {
		// Nobody leaves this tavern: a presence miss shows up as a missing position.
		t.Logf("      NOT PRESENT per the tracker: %s", strings.Join(gone, ", "))
	}
	if ups, err := r.st.TrackerUpdates(r.ctx, r.w.ID, 1); err == nil && len(ups) > 0 {
		t.Logf("      pass delta: %s", ups[0].Delta)
	}
	wrong := 0
	var lines []string
	for _, n := range []string{"Aria", "Odo", "Mira"} {
		at := tracked[n]
		if at == "" {
			wrong++
			lines = append(lines, fmt.Sprintf("%s: MISSING (truth: %s)", n, truth[n]))
			continue
		}
		var verdict struct {
			Why           string `json:"why"`
			Contradiction bool   `json:"contradiction"`
		}
		ok := spatialAsk(t, r, "You compare two descriptions of where one person is in a room. They contradict only if they "+
			"put the person at a different spot, or in a different posture (sitting against standing). Extra detail in either "+
			"is fine, and so is a gesture that fits the posture (leaning forward while seated). Answer with JSON only.",
			"Person: "+n+"\nTruth: "+truth[n]+"\nTracked: "+at+
				"\n\nDo they contradict? {\"why\": \"one short sentence\", \"contradiction\": true|false}",
			spatialGrammar, &verdict)
		mark := "ok"
		if ok && verdict.Contradiction {
			wrong++
			mark = "WRONG (" + verdict.Why + ")"
		}
		lines = append(lines, fmt.Sprintf("%s: %q %s", n, at, mark))
	}
	t.Logf("      tracked: %s", strings.Join(lines, " | "))
	return wrong, 3
}
