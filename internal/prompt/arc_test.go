package prompt

import (
	"strings"
	"testing"

	"ipg/internal/dice"
)

func arcFixture() ArcInput {
	return ArcInput{
		PlayerName: "Bob", Place: "Harbour", Opinions: true, Tags: true, Wants: true,
		KnownPeople: []string{"Aria", "Odo", "Vex"},
		Events: []ArcEvent{
			{Text: "Bob pulled Aria out of the burning warehouse.", Importance: 9, Characters: []string{"Bob", "Aria"}},
			{Text: "Odo lied to the Watch to cover for Aria.", Importance: 6, Characters: []string{"Odo", "Aria"}},
			{Text: "Aria admitted she was wrong about Bob.", Importance: 7, Characters: []string{"Aria", "Bob"}},
			{Text: "Odo talked quietly with Bob at the bar.", Importance: 3, Characters: []string{"Odo", "Bob"}},
		},
		People: []ArcPerson{
			{Name: "Aria", Core: "cold mercenary", Saw: []int{0, 1, 2},
				Lines: []ArcLine{{Kind: "change", Text: "Distrusts everyone she meets."}, {Kind: "change", Text: "Hates the Watch.", Pinned: true}},
				Rolls: []ArcRoll{{Action: "climb out of the fire", Band: dice.Miss}}},
			{Name: "Odo", Saw: []int{1, 3},
				Rolls:     []ArcRoll{{Action: "lie to the guard", Band: dice.Hit}},
				PastRolls: []ArcRoll{{Action: "lying to a merchant", Band: dice.Hit}, {Action: "lie about the cargo", Band: dice.Partial}}},
			{Name: "Bob", Player: true, Saw: []int{0, 2, 3},
				Rolls:    []ArcRoll{{Action: "drag Aria out", Band: dice.Miss}},
				Declined: []string{"afraid of fire"}},
		},
	}
}

func TestArcGuards(t *testing.T) {
	in := arcFixture()
	answer := `{"people":[
	 {"name":"Aria",
	  "reflection":{"text":"Bob risks himself for people he barely knows.","cites":["E1","E3"]},
	  "change":{"text":"Aria: Has begun to trust Bob, though she hides it.","replaces":"A1","cites":["E1","E3"]},
	  "opinions":[{"of":"Odo","text":"owes him for the lie","closeness":"+2","cites":["E2"]},{"of":"Bob","text":"x","closeness":3,"cites":["E1"]}],
	  "tag":{"kind":"scar","text":"Shaken by fire.","heals":null,"cites":["D1","E1"]},
	  "want":{"text":"to repay Bob","cites":["E4"]}},
	 {"name":"Odo",
	  "reflection":{"text":"Aria is worth lying for.","cites":["E1"]},
	  "change":{"text":"Feels guilty about Vex.","replaces":"A2","cites":["E2"]},
	  "opinions":[],
	  "tag":{"kind":"knack","text":"lying","heals":null,"cites":["D2"]},
	  "want":null},
	 {"name":"Bob",
	  "reflection":{"text":"I am a hero.","cites":["E1","E3"]},
	  "change":{"text":"Is braver now.","replaces":null,"cites":["E1"]},
	  "tag":{"kind":"scar","text":"burned hands","heals":null,"cites":["D3","E1"]},
	  "want":null}
	]}`
	res := ParseArc(answer, in)
	if len(res.People) != 3 {
		t.Fatalf("people = %+v", res.People)
	}
	aria := res.People[0]
	if aria.Reflection == nil || len(aria.Reflection.Events) != 2 {
		t.Errorf("aria reflection = %+v", aria.Reflection)
	}
	if aria.Change == nil || aria.Change.Replaces != 0 || strings.HasPrefix(aria.Change.Text, "Aria") {
		t.Errorf("aria change = %+v", aria.Change)
	}
	// Opinions of the player go; closeness may come as a string.
	if len(aria.Opinions) != 1 || aria.Opinions[0].Of != 1 || aria.Opinions[0].Closeness != 2 {
		t.Errorf("aria opinions = %+v", aria.Opinions)
	}
	if aria.Tag == nil || aria.Tag.Kind != "scar" || aria.Tag.Text != "shaken by fire" || aria.Tag.Roll != 0 {
		t.Errorf("aria tag = %+v", aria.Tag)
	}
	// E4 is not something Aria saw.
	if aria.Want != nil {
		t.Errorf("aria want = %+v", aria.Want)
	}

	odo := res.People[1]
	// E1 is not Odo's; a reflection needs two cites of his own.
	if odo.Reflection != nil {
		t.Errorf("odo reflection = %+v", odo.Reflection)
	}
	// "A2" is Aria's line, not his, and Vex is a stranger to the scene: the sentence goes.
	if odo.Change != nil {
		t.Errorf("odo change = %+v", odo.Change)
	}
	// Three successes at lying in all, with this scene's hit.
	if odo.Tag == nil || odo.Tag.Kind != "knack" {
		t.Errorf("odo tag = %+v", odo.Tag)
	}

	bob := res.People[2]
	if bob.Reflection != nil || bob.Change != nil || bob.Want != nil || bob.Tag == nil || bob.Tag.Text != "burned hands" {
		t.Errorf("bob = %+v", bob)
	}
}

func TestArcTagNeedsTheRightRoll(t *testing.T) {
	in := arcFixture()
	cases := map[string]string{
		// A scar needs a failure and an important event.
		"no roll":        `{"people":[{"name":"Aria","reflection":null,"change":null,"opinions":[],"tag":{"kind":"scar","text":"fear of fire","heals":null,"cites":["E1"]},"want":null}]}`,
		"minor event":    `{"people":[{"name":"Aria","reflection":null,"change":null,"opinions":[],"tag":{"kind":"scar","text":"fear of fire","heals":null,"cites":["D1","E2"]},"want":null}]}`,
		"someone's roll": `{"people":[{"name":"Aria","reflection":null,"change":null,"opinions":[],"tag":{"kind":"scar","text":"fear of fire","heals":null,"cites":["D3","E1"]},"want":null}]}`,
		// A knack from a failure, and a heal of a line that is not a scar.
		"knack on a miss": `{"people":[{"name":"Aria","reflection":null,"change":null,"opinions":[],"tag":{"kind":"knack","text":"climbing","heals":null,"cites":["D1"]},"want":null}]}`,
		"heal a change":   `{"people":[{"name":"Aria","reflection":null,"change":null,"opinions":[],"tag":{"kind":"heal","text":"","heals":"A1","cites":["E3"]},"want":null}]}`,
		// The user said no to it already.
		"declined": `{"people":[{"name":"Bob","reflection":null,"change":null,"opinions":[],"tag":{"kind":"scar","text":"afraid of fire","heals":null,"cites":["D3","E1"]},"want":null}]}`,
	}
	for name, answer := range cases {
		if res := ParseArc(answer, in); len(res.People) != 0 {
			t.Errorf("%s kept %+v", name, res.People[0].Tag)
		}
	}
	// One knack short of KnackAfter.
	in.People[1].PastRolls = in.People[1].PastRolls[:1]
	if res := ParseArc(`{"people":[{"name":"Odo","reflection":null,"change":null,"opinions":[],"tag":{"kind":"knack","text":"lying","heals":null,"cites":["D2"]},"want":null}]}`, in); len(res.People) != 0 {
		t.Errorf("early knack kept")
	}
}

func TestArcChangeRepeatsAndPins(t *testing.T) {
	in := arcFixture()
	// A repeat of a live line goes; replacing a pinned line keeps the change but replaces nothing.
	res := ParseArc(`{"people":[{"name":"Aria","reflection":null,"change":{"text":"Distrusts everyone she meets.","replaces":null,"cites":["E1"]}}]}`, in)
	if len(res.People) != 0 {
		t.Errorf("repeat kept: %+v", res.People)
	}
	res = ParseArc(`{"people":[{"name":"Aria","reflection":null,"change":{"text":"Fears losing the people she trusts.","replaces":"A2","cites":["E1"]}}]}`, in)
	if len(res.People) != 1 || res.People[0].Change.Replaces != -1 {
		t.Errorf("pinned replaced: %+v", res.People)
	}
	// Truncated and fenced answers still read.
	res = ParseArc("```json\n{\"people\":[{\"name\":\"Aria\",\"reflection\":null,\"change\":{\"text\":\"Fears losing friends.\",\"replaces\":null,\"cites\":[\"E1\"]}", in)
	if len(res.People) != 1 {
		t.Errorf("truncated: %+v", res.People)
	}
}

func TestBuildArcListsWhatIsAsked(t *testing.T) {
	in := arcFixture()
	msgs, g := BuildArc(in)
	user := msgs[1].Content
	for _, want := range []string{"E1. Bob pulled", "## Aria: cold mercenary", "Saw: E1, E2, E3", "A1. Distrusts", "D1. climb out of the fire: failure", "## Bob (played by the user)"} {
		if !strings.Contains(user, want) {
			t.Errorf("prompt lacks %q:\n%s", want, user)
		}
	}
	if !strings.Contains(g, `"\"Aria\""`) || !strings.Contains(g, `"\"tag\":"`) {
		t.Errorf("grammar = %s", g)
	}
	// Witnesses grow too, a bond can still deepen, and the impact is a feeling, never a
	// retelling (it becomes toward_player when that is null).
	for _, want := range []string{"the people who see it: watching Bob kill", "can still deepen", "never a retelling"} {
		if !strings.Contains(msgs[0].Content, want) {
			t.Errorf("rules lack %q", want)
		}
	}
	in.Tags, in.Opinions, in.Wants = false, false, false
	msgs, g = BuildArc(in)
	if strings.Contains(g, `tag\":`) || strings.Contains(g, `opinions\":`) || strings.Contains(msgs[1].Content, "Rolls this scene") {
		t.Errorf("disabled parts still asked:\n%s", g)
	}
}

func TestArcRidesInTheAnchor(t *testing.T) {
	in := baseInput()
	in.Speaker.Lately = []string{"Has begun to trust {{user}}.", "No longer drinks."}
	in.Speaker.Want = "to repay {{user}}"
	in.Speaker.Opinions = []Opinion{{Of: "Sera", Text: "finds her nosy"}, {Of: "Vex", Text: "absent, so not shown"}}
	in.Present[0] = in.Speaker
	in.Present[1].Lately = []string{"Keeps a secret ledger.", "Fears the guild.", "A third line."}
	in.Present[1].Opinions = []Opinion{{Of: "Torvin", Text: "pities him"}}
	all := joined(Build(in).Messages)
	for _, want := range []string{
		"Lately: Has begun to trust Aria; No longer drinks\n",
		"Wants now: to repay Aria\n",
		"as the story has changed them.",
		"- Sera: A guild clerk. Lately: Keeps a secret ledger; Fears the guild",
		"What Torvin thinks of them now:\n- Sera: finds her nosy",
		"(of Torvin now: pities him)",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("prompt lacks %q:\n%s", want, all)
		}
	}
	for _, not := range []string{"A third line", "Vex"} {
		if strings.Contains(all, not) {
			t.Errorf("prompt has %q", not)
		}
	}
}

func TestArcTowardFallsBackOnTheImpact(t *testing.T) {
	in := arcFixture()
	res := ParseArc(`{"people":[{"name":"Aria","impact":"She feels a grudging respect for Bob's courage.","toward_player":null,"change":null,"reflection":null},
	 {"name":"Odo","impact":"Nothing much.","toward_player":null,"change":null,"reflection":null},
	 {"name":"Bob","impact":"He feels brave.","toward_player":null}]}`, in)
	if len(res.People) != 1 || res.People[0].Person != 0 {
		t.Fatalf("people = %+v", res.People)
	}
	tw := res.People[0].Toward
	if tw == nil || tw.Text != "Feels a grudging respect for Bob's courage." || len(tw.Events) != 2 || tw.Replaces != -1 {
		t.Errorf("toward = %+v", tw)
	}
	// One written by the model wins, and replaces the latest unpinned line about the player.
	in.People[0].Lines = append(in.People[0].Lines, ArcLine{Kind: "change", Text: "Thinks Bob is a fool."})
	res = ParseArc(`{"people":[{"name":"Aria","impact":"She respects Bob.","toward_player":{"text":"Owes Bob her life and knows it.","cites":["E1"]}}]}`, in)
	if tw = res.People[0].Toward; tw == nil || tw.Text != "Owes Bob her life and knows it." || tw.Replaces != 2 {
		t.Errorf("written toward = %+v", tw)
	}
}

func TestArcPlayerViewNeedsEvidence(t *testing.T) {
	in := arcFixture()
	// One line is about Bob without naming him. The other mentions him
	// incidentally. An explicit link takes precedence over the name.
	in.People[0].Lines = []ArcLine{
		{Kind: ArcKindChange, Toward: true, Text: "Will never risk her life for a stranger.", Basis: "breach"},
		{Kind: ArcKindChange, Text: "Meets the Watch at Bob's tavern."},
	}
	msgs, _ := BuildArc(in)
	if !strings.Contains(msgs[1].Content, "A1 (toward Bob) [previous basis: breach]") {
		t.Error("did not identify the existing view to the growth pass")
	}
	answer := `{"people":[{"name":"Aria","toward_player":{"basis":"proof","text":"Will now risk her life in return.","cites":["E2"]}}]}`
	if got := ParseArc(answer, in); len(got.People) != 0 {
		t.Error("an event about Odo and Aria changed her view of Bob")
	}
	in.Events[1].Characters = append(in.Events[1].Characters, "Bob")
	if got := ParseArc(answer, in); len(got.People) != 1 || got.People[0].Toward == nil || got.People[0].Toward.Replaces != 0 {
		t.Errorf("a player named in the character list should count: %+v", got)
	}
	in.People[0].Lines[0].Pinned = true
	if got := ParseArc(answer, in); len(got.People) != 0 {
		t.Error("a pinned view got a competing update")
	}
}

func TestArcDecisionBasis(t *testing.T) {
	in := arcFixture()
	update := func(basis string) *ArcChange {
		answer := `{"people":[{"name":"Aria","toward_player":{"basis":"` + basis + `","text":"Will trust Bob with her life.","cites":["E1"]}}]}`
		got := ParseArc(answer, in)
		if len(got.People) == 0 {
			return nil
		}
		return got.People[0].Toward
	}
	if first := update("assurance"); first == nil || first.Replaces != -1 {
		t.Fatal("an assurance can shape a first impression")
	}
	in.People[0].Lines = []ArcLine{{Kind: ArcKindChange, Toward: true, Text: "Refuses to depend on Bob."}}
	for _, basis := range []string{"assurance", " Assurance ", "unknown"} {
		if got := update(basis); got != nil {
			t.Errorf("allowed %q to replace an established view", basis)
		}
	}
	// Older captures and providers may omit the field.
	for _, basis := range []string{"breach", "amends", "proof", "other", ""} {
		if got := update(basis); got == nil || got.Replaces != 0 {
			t.Errorf("lost witnessed update for %q: %+v", basis, got)
		}
	}
	in.People[0].Lines[0].Basis = "breach"
	if got := update(""); got != nil {
		t.Error("a missing basis erased an established breach")
	}
	in.People[0].Saw = []int{1}
	if got := update("proof"); got != nil {
		t.Error("classifying an event as proof bypassed the witness check")
	}
}

func TestArcWordsAndDeeds(t *testing.T) {
	in := ArcInput{PlayerName: "Jo Lee", Events: []ArcEvent{
		{Text: "Jo Lee apologized for the lost parcel and promised to replace it."},
		{Text: "Jo Lee se disculpó y pidió perdón."},
		{Text: "Jo Lee prometió devolver el libro."},
		{Text: "Jo Lee returned the parcel."},
		{Text: "Jo Lee apologized and paid for the damages."},
		{Text: "Jo Lee pidió perdón y devolvió el dinero."},
		{Text: "Jo Lee apologised after replacing the glass."},
		{Text: "Jo Lee promised to help. The next day she did."},
		{Text: "Mira apologised to Jo Lee."},
	}}
	for _, basis := range []string{"proof", "amends"} {
		for _, ids := range [][]int{{0}, {1}, {2}, {0, 1}} {
			if !in.wordsAlone(basis, ids) {
				t.Errorf("words alone %v counted as %q", ids, basis)
			}
		}
		for _, ids := range [][]int{{0, 3}, {4}, {5}, {6}, {7}, {8}} {
			if in.wordsAlone(basis, ids) {
				t.Errorf("overrode a mixed or ambiguous account %v: %q", ids, basis)
			}
		}
	}
	if in.wordsAlone("breach", []int{0}) {
		t.Error("the guard must not forgive a breach")
	}
}

func TestTowardFromImpactInSpanish(t *testing.T) {
	in := arcFixture()
	aria := in.People[0]
	if c := in.towardFromImpact("Ella siente un respeto a regañadientes por Bob.", aria); c == nil || c.Text != "Siente un respeto a regañadientes por Bob." {
		t.Errorf("view = %+v", c)
	}
	for _, impact := range []string{"Nada importante; Bob apenas le habló.", "Poco: vio a Bob de lejos."} {
		if c := in.towardFromImpact(impact, aria); c != nil {
			t.Errorf("%q gave a view: %+v", impact, c)
		}
	}
}
