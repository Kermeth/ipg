package app

import (
	"strings"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

func hk(key, kind string, score float64, people ...string) hookCand {
	return hookCand{hook: prompt.SceneHook{Key: key, Kind: kind, People: people}, score: score}
}

func keysOf(hs []prompt.SceneHook) string {
	var ks []string
	for _, h := range hs {
		ks = append(ks, h.Key)
	}
	return strings.Join(ks, ",")
}

func TestSceneBriefsPickVariedHooks(t *testing.T) {
	cands := []hookCand{
		hk("thread:a", prompt.HookThread, 3.5, "Odo"),
		hk("thread:b", prompt.HookThread, 3.4),
		hk("want:m", prompt.HookWant, 3, "Odo"),
		hk("miss:x", prompt.HookMiss, 3, "Aria"),
		hk("bond:m", prompt.HookBond, 2.6, "Mira"),
	}
	// Follow first, then the best hook, then the best of another kind about other people.
	if got := keysOf(sceneBriefs(cands, SceneRequest{})); got != "follow,thread:a,miss:x" {
		t.Errorf("full = %s", got)
	}
	// Again: what was shown is skipped while anything else is left.
	if got := keysOf(sceneBriefs(cands, SceneRequest{Avoid: []string{"thread:a", "miss:x"}})); got != "follow,thread:b,want:m" {
		t.Errorf("again = %s", got)
	}
	// Everything shown: it starts over rather than running dry.
	all := []string{"thread:a", "thread:b", "want:m", "miss:x", "bond:m"}
	if got := keysOf(sceneBriefs(cands, SceneRequest{Avoid: all})); got != "follow,thread:a,miss:x" {
		t.Errorf("exhausted = %s", got)
	}
	// One card at a time.
	if got := keysOf(sceneBriefs(cands, SceneRequest{Only: "follow"})); got != "follow" {
		t.Errorf("follow = %s", got)
	}
	if got := keysOf(sceneBriefs(cands, SceneRequest{Only: "hook", Avoid: []string{"thread:a", "follow", "miss:x"}})); got != "thread:b" {
		t.Errorf("one hook = %s", got)
	}
	// A young story: the fixed directions fill in.
	if got := keysOf(sceneBriefs(nil, SceneRequest{})); got != "follow,complication,character" {
		t.Errorf("no hooks = %s", got)
	}
	if got := keysOf(sceneBriefs(nil, SceneRequest{Only: "hook"})); got != "complication" {
		t.Errorf("no hook = %s", got)
	}
}

func TestNamesIn(t *testing.T) {
	names := []string{"Odo", "Mira Vell", "Al", "Old Gerd", "Brother Aldric"}
	if got := strings.Join(namesIn("Odo's debt; ask mira about it, old friend. Also: Aldric", names), ","); got != "Odo,Mira Vell,Brother Aldric" {
		t.Errorf("namesIn = %s", got)
	}
}

// The hooks come from the story's state, and only from what the player may know.
func TestSceneHookCandsReadTheStory(t *testing.T) {
	f := newChatFixture(t)
	ctx, st, w := f.ctx, f.st, f.world
	f.chat.View(ctx, w.ID)
	sc0, _ := st.OpenScene(ctx, w.ID)
	niko, rin := f.npc(t, "Niko", ""), f.npc(t, "Rin", "")
	f.chat.SetPresent(ctx, w.ID, niko.ID, true)
	st.AppendMessage(ctx, store.NewMessage{WorldID: w.ID, SceneID: sc0.ID, Role: store.RoleNarrator, SpeakerName: "Narrator",
		Swipes: []string{"The door holds.\n[🎲 You — kick the door (hard): 1 + 2 (−1) = 2, failure]"}})
	st.AddThread(ctx, store.Thread{WorldID: w.ID, Text: "Rin's missing brother", Note: "Last seen at the docks with Old Gerd."})
	st.AddThread(ctx, store.Thread{WorldID: w.ID, Text: "Lights on the drowned temple", Status: store.ThreadSeed, Origin: store.ThreadFromSeed})
	st.AddArcRow(ctx, w.ID, store.NewArcRow{CharacterID: niko.ID, Kind: store.ArcWant, Text: "to win back her staff"})
	// A want drawn from an event the player never saw stays hidden.
	hidden, _ := st.AddEvent(ctx, w.ID, store.NewEvent{SceneID: sc0.ID, Kind: "action", Importance: 5, Text: "Rin plots.", Witnesses: []string{rin.ID}})
	st.AddArcRow(ctx, w.ID, store.NewArcRow{CharacterID: rin.ID, Kind: store.ArcWant, Text: "to betray You", Causes: []string{hidden}})
	st.SetState(ctx, store.CharacterState{CharacterID: rin.ID, Relation: "a rival", Closeness: -6})
	st.AddSuggestion(ctx, w.ID, "person", "Old Gerd", "the ferryman", "")

	sc, err := f.chat.load(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	in, _ := f.chat.sceneCardsInput(ctx, sc, "")
	got := map[string]prompt.SceneHook{}
	for _, c := range f.chat.hookCands(ctx, sc, in) {
		got[c.hook.Kind+":"+c.hook.Label] = c.hook
	}
	for _, want := range []string{"thread:Rin's missing brother", "rumour:Lights on the drowned temple", "want:to win back her staff",
		"bond:Rin & You", "miss:You: kick the door", "stranger:Old Gerd"} {
		if _, ok := got[want]; !ok {
			t.Errorf("no hook %q in %v", want, got)
		}
	}
	if _, ok := got["want:to betray You"]; ok {
		t.Error("a want the player never saw the cause of became a hook")
	}
	// A thread naming someone with no card says to bring them by name.
	if h := got["thread:Rin's missing brother"]; strings.Join(h.People, ",") != "Rin" || !strings.Contains(strings.Join(h.Facts, " "), "Old Gerd (the ferryman) has no card yet") {
		t.Errorf("thread hook = %+v", h)
	}
}
