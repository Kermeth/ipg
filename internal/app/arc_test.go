package app

import (
	"strings"
	"testing"

	"ipg/internal/llm"
	"ipg/internal/store"
)

// arcWorld is summaryWorld with rolls: the player failed to hold the door and Mira climbed
// the roof, then an open scene where Mira and Odo are present.
func arcWorld(t *testing.T, f *chatFixture) (player, mira, odo, lark string, ended store.Scene) {
	t.Helper()
	sc, err := f.chat.load(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	player = sc.player.ID
	mira, odo, lark = f.npc(t, "Mira", "").ID, f.npc(t, "Odo", "").ID, f.npc(t, "Lark", "").ID
	f.npc(t, "Torvin", "")
	ended, _ = f.st.OpenScene(f.ctx, f.world.ID)
	say := func(sceneID, text string) {
		if _, err := f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: f.world.ID, SceneID: sceneID, Role: store.RoleNarrator, Swipes: []string{text}}); err != nil {
			t.Fatal(err)
		}
	}
	say(ended.ID, "Line A")
	say(ended.ID, "The door shakes.\n[🎲 "+sc.player.Name+" — hold the door (normal): 1 + 2 = 3, failure]")
	say(ended.ID, "[🎲 Mira — climb the roof (normal): 6 + 6 = 12, success]")
	for i := range 3 {
		say(ended.ID, "Line "+string(rune('D'+i)))
	}
	ev := func(text string, imp int, w ...string) store.NewEvent {
		return store.NewEvent{SceneID: ended.ID, FromIdx: 0, ToIdx: 5, Clock: 600, Kind: "other", Importance: imp, Text: text, Witnesses: w}
	}
	if _, err := f.st.SaveWindow(f.ctx, f.world.ID, "", ended.ID, 0, 5, []store.NewEvent{
		ev("You asked Odo about the ledger.", 5, player, mira, odo),
		ev("Odo admitted the ledger was forged.", 7, player, mira, odo),
		ev("The guard broke the door down while you held it.", 8, player, mira, odo),
		ev("Lark burst in with the guard behind her.", 6, player, mira, odo, lark),
		ev("Odo told Mira he would burn the ledger.", 6, mira, odo),
	}); err != nil {
		t.Fatal(err)
	}
	next, err := f.st.StartScene(f.ctx, f.world.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	say(next.ID, "Line G")
	for _, id := range []string{mira, odo} {
		if err := f.st.SetPresence(f.ctx, f.world.ID, next.ID, id, true); err != nil {
			t.Fatal(err)
		}
	}
	return player, mira, odo, lark, ended
}

const arcAnswer = `{"people":[
 {"name":"Mira","reflection":{"text":"Odo forged nothing; he is covering for someone.","cites":["E2","E5"]},
  "change":{"text":"Has begun to trust {{user}}, though she hides it.","replaces":null,"cites":["E3"]},
  "opinions":[{"of":"Odo","text":"suspects he is protecting someone","closeness":-1,"cites":["E5"]}],
  "tag":null,"want":{"text":"to find who forged the ledger","cites":["E2"]}},
 {"name":"Odo","reflection":null,"change":{"text":"Fears Torvin more than the guard.","replaces":null,"cites":["E2"]},"opinions":[],"tag":null,"want":null},
 {"name":"You","reflection":null,"change":{"text":"Is a coward.","replaces":null,"cites":["E3"]},"opinions":[],
  "tag":{"kind":"scar","text":"shaken by doors","heals":null,"cites":["D2","E3"]},"want":null}
]}`

func TestArcPassReadsTheSceneAndFeedsTheAnchor(t *testing.T) {
	f := newChatFixture(t)
	player, mira, odo, lark, ended := arcWorld(t, f)

	f.model.picks = []string{arcAnswer}
	did, err := f.chat.arcNext(f.ctx, f.world.ID, false)
	if err != nil || !did {
		t.Fatalf("arc: %v %v", did, err)
	}
	// Mira and Odo saw enough; Lark saw one event and Torvin none; the player rolled.
	req := f.model.lastRequest()
	var sent []string
	for _, m := range req["messages"].([]any) {
		sent = append(sent, m.(map[string]any)["content"].(string))
	}
	user := strings.Join(sent, "\n")
	for _, want := range []string{"## Mira", "## Odo", "(played by the user)", "D2. hold the door: failure", "D1. climb the roof: success"} {
		if !strings.Contains(user, want) {
			t.Errorf("arc prompt lacks %q:\n%s", want, user)
		}
	}
	if strings.Contains(user, "## Lark") || strings.Contains(user, "## Torvin") {
		t.Errorf("read someone who saw too little:\n%s", user)
	}
	if done, _ := f.st.ArcPassScenes(f.ctx, f.world.ID); !done[ended.ID] {
		t.Error("no pass for the scene")
	}
	if did, _ := f.chat.arcNext(f.ctx, f.world.ID, false); did {
		t.Error("read the same scene twice")
	}

	arcs := NewArcService(f.chat)
	v, err := arcs.View(f.ctx, f.world.ID, mira)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, e := range v.Live {
		kinds[e.Kind] = e.Text
	}
	if kinds[store.ArcChange] == "" || kinds[store.ArcOpinion] == "" || kinds[store.ArcWant] == "" || len(v.Reflections) != 1 {
		t.Fatalf("mira = %+v", v)
	}
	// "Fears Torvin" names someone not in the scene: the sentence went, and with it the change.
	if v, _ := arcs.View(f.ctx, f.world.ID, odo); len(v.Live) != 0 {
		t.Errorf("odo = %+v", v.Live)
	}
	// The player gets nothing but the offer; it does not count until accepted.
	pv, _ := arcs.View(f.ctx, f.world.ID, player)
	if len(pv.Live) != 0 || len(pv.Offers) != 1 || pv.Offers[0].Note != "hold the door: failure" {
		t.Fatalf("player = %+v", pv)
	}
	view, _ := f.chat.View(f.ctx, f.world.ID)
	if len(view.Offers) != 1 {
		t.Errorf("chat view offers = %+v", view.Offers)
	}
	sc, _ := f.chat.load(f.ctx, f.world.ID)
	if c := f.chat.withEarned(f.ctx, sc.player); len(c.Weaknesses) != 0 {
		t.Errorf("an offer counted: %v", c.Weaknesses)
	}
	if _, err := arcs.Accept(f.ctx, f.world.ID, pv.Offers[0].ID); err != nil {
		t.Fatal(err)
	}
	if c := f.chat.withEarned(f.ctx, sc.player); len(c.Weaknesses) != 1 || c.Weaknesses[0] != "shaken by doors" {
		t.Errorf("accepted scar = %v", c.Weaknesses)
	}

	// Mira's anchor carries her growth; Odo's turn shows her change only because he saw its
	// cause, and her want never (it is hers).
	p, err := f.chat.Preview(f.ctx, f.world.ID, mira)
	if err != nil {
		t.Fatal(err)
	}
	all := joinMessages(p.Messages)
	for _, want := range []string{"Lately: Has begun to trust You, though she hides it", "Wants now: to find who forged the ledger",
		"What Mira thinks of them now:\n- Odo: suspects he is protecting someone", "as the story has changed them"} {
		if !strings.Contains(all, want) {
			t.Errorf("mira's prompt lacks %q:\n%s", want, all)
		}
	}
	p, _ = f.chat.Preview(f.ctx, f.world.ID, odo)
	all = joinMessages(p.Messages)
	if !strings.Contains(all, "Lately: Has begun to trust You") || strings.Contains(all, "find who forged") {
		t.Errorf("odo's prompt:\n%s", all)
	}
	// The reflection is memory: Mira's alone.
	ms := NewMemoryService(f.chat)
	if d, _ := ms.Debug(f.ctx, f.world.ID, mira, "ledger forged"); !strings.Contains(d.Recent+d.Recall, "covering for someone") {
		t.Errorf("mira does not remember her conclusion: %q %q", d.Recent, d.Recall)
	}
	if d, _ := ms.Debug(f.ctx, f.world.ID, lark, "ledger forged"); strings.Contains(d.Recent+d.Recall, "covering for someone") {
		t.Errorf("lark knows mira's conclusion")
	}

	// Re-extracting the scene deletes the pass and all it wrote; a hand edit survives.
	live := v.Live
	if _, err := arcs.Save(f.ctx, f.world.ID, live[0].ID, ArcRowInput{Kind: live[0].Kind, Text: "Trusts You now."}); err != nil {
		t.Fatal(err)
	}
	if err := f.st.MarkWindowsDirty(f.ctx, f.world.ID, 0); err != nil {
		t.Fatal(err)
	}
	v, _ = arcs.View(f.ctx, f.world.ID, mira)
	if len(v.Live) != 1 || v.Live[0].Text != "Trusts You now." || len(v.Reflections) != 0 {
		t.Errorf("after re-extraction = %+v", v)
	}
	if pv, _ := arcs.View(f.ctx, f.world.ID, player); len(pv.Live) != 0 {
		t.Errorf("the accepted scar outlived its pass: %+v", pv.Live)
	}
}

func TestArcResetAndDecline(t *testing.T) {
	f := newChatFixture(t)
	player, mira, _, _, _ := arcWorld(t, f)
	f.model.picks = []string{arcAnswer}
	if _, err := f.chat.arcNext(f.ctx, f.world.ID, false); err != nil {
		t.Fatal(err)
	}
	arcs := NewArcService(f.chat)
	pv, _ := arcs.View(f.ctx, f.world.ID, player)
	offers, err := arcs.Decline(f.ctx, f.world.ID, pv.Offers[0].ID)
	if err != nil || len(offers) != 0 {
		t.Fatalf("decline: %v %v", offers, err)
	}
	if pv, _ = arcs.View(f.ctx, f.world.ID, player); len(pv.Declined) != 1 {
		t.Errorf("declined = %+v", pv)
	}
	v, err := arcs.Reset(f.ctx, f.world.ID, mira, false)
	if err != nil || len(v.Live) != 0 || len(v.Reflections) != 0 {
		t.Errorf("reset = %+v %v", v, err)
	}
	if _, err := arcs.Add(f.ctx, f.world.ID, mira, ArcRowInput{Kind: "nonsense", Text: "x"}); err == nil {
		t.Error("an unknown kind was accepted")
	}
}

func joinMessages(msgs []llm.Message) string {
	var out []string
	for _, m := range msgs {
		out = append(out, m.Content)
	}
	return strings.Join(out, "\n")
}

func TestBondOpinionsSitBesideTheirBonds(t *testing.T) {
	f := newChatFixture(t)
	_, mira, odo, lark, _ := arcWorld(t, f)
	c, err := f.st.Character(f.ctx, mira)
	if err != nil {
		t.Fatal(err)
	}
	fields := store.CharacterFields{Name: c.Name, Description: c.Description,
		Bonds: []store.Bond{{With: "{{user}}", Bond: "old friend", Closeness: 3}, {With: "Odo Brannoc", Bond: "her cousin", Closeness: 2}}}
	if _, err := f.st.UpdateCharacter(f.ctx, mira, fields); err != nil {
		t.Fatal(err)
	}
	arcs := NewArcService(f.chat)
	add := func(about string, close int, text string) {
		if _, err := arcs.Add(f.ctx, f.world.ID, mira, ArcRowInput{Kind: store.ArcOpinion, AboutID: about, Closeness: close, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	add(odo, -1, "suspects he is protecting someone")
	add(lark, 2, "owes her for the warning")
	ops, err := arcs.BondOpinions(f.ctx, f.world.ID, mira)
	if err != nil || len(ops) != 2 {
		t.Fatalf("opinions = %+v %v", ops, err)
	}
	by := map[string]BondOpinion{}
	for _, o := range ops {
		by[o.About] = o
	}
	if o := by["Odo"]; o.With != "Odo Brannoc" || o.Closeness != -1 {
		t.Errorf("Odo's opinion is not beside his bond: %+v", o)
	}
	if o := by["Lark"]; o.With != "" || o.Closeness != 2 {
		t.Errorf("Lark has no bond, yet: %+v", o)
	}
	// The card is never written: Odo's bond keeps its own closeness.
	if c, _ := f.st.Character(f.ctx, mira); c.Bonds[1].Closeness != 2 || len(c.Bonds) != 2 {
		t.Errorf("bonds changed: %+v", c.Bonds)
	}
	if _, err := arcs.BondOpinions(f.ctx, "wld_other", mira); err == nil {
		t.Error("a character of another world was read")
	}
}
