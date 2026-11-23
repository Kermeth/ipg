package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/dice"
	"ipg/internal/store"
)

// diceRolled are the player's rolls the screen was told of, in order.
func (f *chatFixture) diceRolled() []DiceRolled {
	var out []DiceRolled
	for _, e := range f.events {
		if d, ok := e.(DiceRolled); ok {
			out = append(out, d)
		}
	}
	return out
}

func TestNPCRollResolvesInTheSameTurn(t *testing.T) {
	f := newChatFixture(t)
	odo, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Odo", Strengths: []string{"brawling"}})
	f.chat.SetPresent(f.ctx, f.world.ID, odo.ID, true)
	f.model.replies = []string{
		"*Odo swings at the thug.* [[roll: Odo | hit the thug | hard | brawling, luck]] He hits him squarely.",
		"The blow lands. [[roll: Odo | again | easy]] Done.",
	}
	v, err := f.chat.Send(f.ctx, f.world.ID, "Watch out!", NarratorID)
	if err != nil {
		t.Fatal(err)
	}
	m := v.Messages[len(v.Messages)-1]
	w, _ := f.st.World(f.ctx, f.world.ID)
	r := dice.Resolve(dice.NewCheck("Odo", "hit the thug", "hard", []string{"brawling"}, []string{"brawling"}, nil), w.Seed, m.Idx, 0)
	want := "*Odo swings at the thug.*\n\n" + r.Line() + "\n\n*The blow lands.  Done.*"
	if m.Content != want {
		t.Errorf("content =\n%q\nwant\n%q", m.Content, want)
	}
	if r.Modifier != 0 || len(r.Parts) != 2 {
		t.Errorf("check = %+v (hard -1, brawling +1)", r.Check)
	}
	if v.Pending != nil {
		t.Errorf("an NPC roll left a pending roll: %+v", v.Pending)
	}
	if ev := f.diceRolled(); len(ev) != 0 {
		t.Errorf("an NPC roll was thrown on screen: %+v", ev)
	}
	first, last := f.model.requests[0], f.model.lastRequest()
	if stop, _ := json.Marshal(first["stop"]); !strings.HasPrefix(string(stop), `["]]"`) {
		t.Errorf("reply stop = %s", stop)
	}
	if stop, _ := json.Marshal(last["stop"]); strings.Contains(string(stop), `"]]"`) {
		t.Errorf("continuation may not roll again, stop = %s", stop)
	}
	msgs, _ := json.Marshal(last["messages"])
	if !strings.Contains(string(msgs), "The dice decided: Odo tried to hit the thug") {
		t.Errorf("no result nudge: %s", msgs)
	}
}

func TestPlayerRollWaitsAndNeverRerolls(t *testing.T) {
	f := newChatFixture(t)
	cv, _ := f.chat.View(f.ctx, f.world.ID)
	f.chars.Update(f.ctx, cv.PlayerID, store.CharacterFields{Name: "You", Strengths: []string{"lockpicking"}, Weaknesses: []string{"impatient"}})

	ask := "*The lock is old.* [[roll: You | pick the lock | normal | lockpicking]]"
	f.model.replies = []string{ask, "The tumblers give."}
	v, err := f.chat.Send(f.ctx, f.world.ID, "I pick the lock.", NarratorID)
	if err != nil {
		t.Fatal(err)
	}
	p := v.Pending
	if p == nil || p.Who != "You" || p.Action != "pick the lock" || p.Modifier != 1 || p.Odds.Hit != 28 {
		t.Fatalf("pending = %+v", p)
	}
	if got := v.Messages[len(v.Messages)-1].Content; got != "*The lock is old.*" {
		t.Errorf("reply before the roll = %q", got)
	}
	v, err = f.chat.ResolveRoll(f.ctx, f.world.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	first := v.Messages[len(v.Messages)-1].Content
	if v.Pending != nil || !strings.Contains(first, "[🎲 You — pick the lock (normal): ") || !strings.HasSuffix(first, "*The tumblers give.*") {
		t.Errorf("after rolling: %q pending=%v", first, v.Pending)
	}
	// The screen was told the roll as it was made, and it is the roll in the transcript.
	if ev := f.diceRolled(); len(ev) != 1 || !strings.Contains(first, ev[0].Result.Line()) || ev[0].WorldID != f.world.ID {
		t.Errorf("dice events = %+v", ev)
	}
	if _, err := f.chat.ResolveRoll(f.ctx, f.world.ID, true); apperr.CodeOf(err) != apperr.CodeNothingToRetry {
		t.Errorf("resolving twice: %v", err)
	}

	// Regenerating the reply asks again, and the dice come out exactly the same.
	f.model.replies = []string{ask, "Click."}
	v, _ = f.chat.Regenerate(f.ctx, f.world.ID)
	if v.Pending == nil {
		t.Fatal("regenerated reply did not ask again")
	}
	v, _ = f.chat.ResolveRoll(f.ctx, f.world.ID, true)
	second := v.Messages[len(v.Messages)-1].Content
	line := func(s string) string { return s[strings.Index(s, dice.RollPrefix):strings.Index(s, "]")] }
	if line(first) != line(second) {
		t.Errorf("reroll: %q vs %q", line(first), line(second))
	}

	// Backing off continues without a roll; saying something else drops the roll.
	f.model.replies = []string{ask, "You step away from the door."}
	f.chat.Send(f.ctx, f.world.ID, "Again.", NarratorID)
	v, _ = f.chat.ResolveRoll(f.ctx, f.world.ID, false)
	if got := v.Messages[len(v.Messages)-1].Content; !strings.Contains(got, "[🎲 You backs off from: pick the lock]") {
		t.Errorf("back off = %q", got)
	}
	f.model.replies = []string{ask, "Hm."}
	f.chat.Send(f.ctx, f.world.ID, "Once more.", NarratorID)
	f.model.replies = []string{"The street is quiet."}
	if v, _ = f.chat.Send(f.ctx, f.world.ID, "Never mind, I leave.", NarratorID); v.Pending != nil {
		t.Error("a new message did not drop the pending roll")
	}
}

func TestManualRoll(t *testing.T) {
	f := newChatFixture(t)
	cv, _ := f.chat.View(f.ctx, f.world.ID)
	f.chars.Update(f.ctx, cv.PlayerID, store.CharacterFields{Name: "You", Strengths: []string{"climbing"}})
	v, err := f.chat.RollManual(f.ctx, f.world.ID, "  climb the   wall ", "easy", []string{"climbing"})
	if err != nil {
		t.Fatal(err)
	}
	m := v.Messages[0]
	w, _ := f.st.World(f.ctx, f.world.ID)
	r := dice.Resolve(dice.NewCheck("You", "climb the wall", "easy", []string{"climbing"}, []string{"climbing"}, nil), w.Seed, m.Idx, 0)
	if m.Role != store.RoleSystem || m.Content != r.Line() || r.Modifier != 2 {
		t.Errorf("manual roll = %q, want %q", m.Content, r.Line())
	}
	if ev := f.diceRolled(); len(ev) != 1 || ev[0].Result.Line() != r.Line() {
		t.Errorf("dice events = %+v", ev)
	}
	if _, err := f.chat.RollManual(f.ctx, f.world.ID, " ", "", nil); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("empty action: %v", err)
	}
}

func TestImpersonationNeverRolls(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"Hello.", "*I try the door.* [[roll: You | open it | hard]]"}
	f.chat.Send(f.ctx, f.world.ID, "Hi.", NarratorID)
	text, err := f.chat.Impersonate(f.ctx, f.world.ID)
	if err != nil || text != "*I try the door.*" {
		t.Errorf("impersonation = %q, %v", text, err)
	}
	if v, _ := f.chat.View(f.ctx, f.world.ID); v.Pending != nil {
		t.Error("impersonation left a pending roll")
	}
}

func TestLetThemTalk(t *testing.T) {
	f := newChatFixture(t)
	odo := f.npc(t, "Odo", "")
	mira := f.npc(t, "Mira", "")
	if _, err := f.chat.LetThemTalk(f.ctx, f.world.ID); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("with nobody present: %v", err)
	}
	f.chat.SetPresent(f.ctx, f.world.ID, odo.ID, true)
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.model.replies = []string{"Odo: the temple is holy."}
	f.chat.Send(f.ctx, f.world.ID, "Is the temple holy?", odo.ID)

	// Mira is the only other speaker, and the first reply never stops the chain, so she
	// speaks without a pick; then each step is a pick: Odo, then the player (stop).
	f.model.picks = []string{"Odo", "You"}
	f.model.replies = []string{"It is a den of thieves.", "How dare you!"}
	v, err := f.chat.LetThemTalk(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	var who []string
	for _, m := range v.Messages[2:] {
		who = append(who, m.SpeakerName)
	}
	if strings.Join(who, ",") != "Mira,Odo" {
		t.Errorf("speakers = %v", who)
	}
	// The pick never offers whoever spoke last.
	g, _ := f.model.lastRequest()["grammar"].(string)
	if strings.Contains(g, `"Odo"`) || !strings.Contains(g, `"Mira"`) || !strings.Contains(g, `"You"`) {
		t.Errorf("last pick grammar = %q", g)
	}

	// The narrator is told to keep its hands off their lines.
	f.model.replies = []string{"The fire crackles."}
	f.chat.Send(f.ctx, f.world.ID, "I look around.", NarratorID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	if !strings.Contains(string(msgs), "you may describe what Odo and Mira do, briefly, but write no spoken lines for them") {
		t.Errorf("no narrator rule: %s", msgs)
	}

	// After the narrator's line both may speak, and the first pick does not offer the player:
	// offered them, a local model stopped at once and the button did nothing.
	f.model.picks = []string{"Odo", "You"}
	f.model.replies = []string{"Odo stokes the fire."}
	f.model.mu.Lock()
	before := len(f.model.requests)
	f.model.mu.Unlock()
	v, err = f.chat.LetThemTalk(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	var grammars []string
	f.model.mu.Lock()
	for _, req := range f.model.requests[before:] {
		if g, _ := req["grammar"].(string); strings.Contains(g, `"Odo"`) || strings.Contains(g, `"Mira"`) {
			grammars = append(grammars, g)
		}
	}
	f.model.mu.Unlock()
	if last := v.Messages[len(v.Messages)-1]; last.SpeakerName != "Odo" {
		t.Errorf("first talker = %q", last.SpeakerName)
	}
	if len(grammars) < 2 || strings.Contains(grammars[0], `"You"`) || !strings.Contains(grammars[1], `"You"`) {
		t.Errorf("pick grammars = %q", grammars)
	}
}

// In a Spanish story the roll line is worded in Spanish, so the history the model reads and
// memory extracts stays in the story's language; the arc pass still reads it back.
func TestManualRollInSpanish(t *testing.T) {
	f := newChatFixture(t)
	sc, _ := f.st.OpenScene(f.ctx, f.world.ID)
	f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: f.world.ID, SceneID: sc.ID, Role: store.RoleNarrator,
		Swipes: []string{"*La puerta del almacén está cerrada con un candado oxidado, y los guardias del puerto pasan por la calle de al lado cada pocos minutos.*"}})
	v, err := f.chat.RollManual(f.ctx, f.world.ID, "forzar el candado", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := v.Messages[len(v.Messages)-1]
	if !strings.Contains(m.Content, "(difícil)") {
		t.Errorf("roll line not in Spanish: %q", m.Content)
	}
	if who, action, band, ok := dice.ParseRollLine(m.Content); !ok || action != "forzar el candado" || who == "" || band == "" {
		t.Errorf("Spanish roll line read as %q %q %q %v", who, action, band, ok)
	}
}

// A small model decided "I try to read her notes without her noticing" itself instead of asking
// for a roll. A reply to a line that attempts something is reminded last to ask; a plain line,
// or one the player has already rolled for by hand, is not.
func TestAttemptRemindsToRoll(t *testing.T) {
	f := newChatFixture(t)
	v, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	player := v.Cast[0]
	say := func(role, text string) {
		t.Helper()
		sc, _ := f.st.OpenScene(f.ctx, f.world.ID)
		id, name := "", ""
		if role == store.RolePlayer {
			id, name = player.ID, player.Name
		}
		if _, err := f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: f.world.ID, SceneID: sc.ID, Role: role,
			SpeakerID: id, SpeakerName: name, Swipes: []string{text}}); err != nil {
			t.Fatal(err)
		}
	}
	reminded := func() bool {
		t.Helper()
		p, err := f.chat.Preview(f.ctx, f.world.ID, NarratorID)
		if err != nil {
			t.Fatal(err)
		}
		last := p.Messages[len(p.Messages)-1].Content
		return strings.Contains(last, "last line attempts something") &&
			strings.Contains(last, "[[roll: "+player.Name+" |")
	}

	say(store.RolePlayer, "I sit down and order the stew.")
	if reminded() {
		t.Error("a plain line was reminded to roll")
	}
	say(store.RoleNarrator, "The innkeeper sets down a bowl.")
	say(store.RolePlayer, "I try to slip the letter out of his coat without him noticing.")
	if !reminded() {
		t.Error("an attempt was not reminded to roll")
	}
	if _, err := f.chat.RollManual(f.ctx, f.world.ID, "slip the letter out", "normal", nil); err != nil {
		t.Fatal(err)
	}
	if reminded() {
		t.Error("an attempt already rolled by hand was reminded again")
	}
}
