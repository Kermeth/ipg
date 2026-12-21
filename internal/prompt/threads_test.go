package prompt

import (
	"strings"
	"testing"
)

func threadInput() TrackerInput {
	in := trackerInput()
	in.Kinds.Threads = true
	in.Threads = []ThreadRef{
		{ID: "thr_a", Text: "Rumour: a monster stalks the lake shore", Place: "Lake"},
		{ID: "thr_b", Text: "Torvin promised to mend the gate", Note: "he bought nails"},
	}
	in.Rumours = []ThreadRef{{ID: "thr_s", Text: "News: the mill burned down"}}
	in.Places = []string{"Lake", "Mill"}
	return in
}

func TestBuildTrackerShowsThreads(t *testing.T) {
	msgs, grammar := BuildTracker(threadInput())
	user := msgs[1].Content
	for _, want := range []string{
		"- T1: Rumour: a monster stalks the lake shore [Lake]",
		"- T2: Torvin promised to mend the gate (now: he bought nails)",
		"- S1: News: the mill burned down",
		"Places: Lake, Mill",
	} {
		if !strings.Contains(user, want) {
			t.Errorf("missing %q in:\n%s", want, user)
		}
	}
	for _, want := range []string{
		`"\"threads\":" ws threads`, `tid ::= "\"T1\"" | "\"T2\""`, `sid ::= "\"S1\""`,
		`tplace ::= "\"\"" | "\"Lake\"" | "\"Mill\""`,
	} {
		if !strings.Contains(grammar, want) {
			t.Errorf("grammar missing %q:\n%s", want, grammar)
		}
	}
	if !strings.Contains(msgs[0].Content, `"threads":{"opened":[]`) {
		t.Errorf("rules lack the empty answer with threads: %s", msgs[0].Content)
	}

	// Without the kind, nothing about threads is asked for.
	in := threadInput()
	in.Kinds.Threads = false
	msgs, grammar = BuildTracker(in)
	if strings.Contains(grammar, "threads") || strings.Contains(msgs[1].Content, "T1:") {
		t.Errorf("threads asked for while disabled")
	}
}

func TestParseTrackerThreads(t *testing.T) {
	answer := `{"minutes": 0, "characters": [], "arrived": [], "left": [], "threads": {
		"opened": [
			{"text": "Rumour says a monster stalks the lake shore at night", "place": "Lake"},
			{"text": "A stranger left a sealed letter for Aria", "place": "nowhere"},
			{"text": "null", "place": ""},
			{"text": "The bell tower rings at midnight with nobody inside", "place": "mill"},
			{"text": "A third new thread", "place": ""}],
		"advanced": [{"id": "T2", "note": "the gate is half mended"}, {"id": "T9", "note": "ghost"}, {"id": "T1", "note": "none"}],
		"closed": [{"id": "t2", "outcome": "resolved"}, {"id": "T1", "outcome": "whatever"}],
		"heard": [{"id": "S1", "note": "a carter mentioned it"}, {"id": "S2", "note": "x"}]}}`
	in := threadInput()
	in.New = append(in.New, Line{Name: "Torvin", Role: LineCharacter, Content: "Did you hear? The old mill burned down last night."})
	d, err := ParseTracker(answer, in)
	if err != nil {
		t.Fatal(err)
	}
	th := d.Threads
	// The monster rumour repeats T1; "null" is no text; the cap keeps two.
	if len(th.Opened) != 2 || th.Opened[0].Text != "A stranger left a sealed letter for Aria" || th.Opened[0].Place != "" ||
		th.Opened[1].Place != "Mill" {
		t.Errorf("opened = %+v", th.Opened)
	}
	// Closing wins over advancing the same thread; unknown outcomes count as resolved.
	if len(th.Closed) != 2 || th.Closed[0].ID != "thr_b" || th.Closed[1].ID != "thr_a" || th.Closed[1].Outcome != "resolved" ||
		th.Closed[0].Text != "Torvin promised to mend the gate" {
		t.Errorf("closed = %+v", th.Closed)
	}
	if len(th.Advanced) != 0 {
		t.Errorf("advanced = %+v", th.Advanced)
	}
	if len(th.Heard) != 1 || th.Heard[0].ID != "thr_s" || th.Heard[0].Note != "a carter mentioned it" {
		t.Errorf("heard = %+v", th.Heard)
	}
	if d.Empty() {
		t.Error("a delta with thread changes is empty")
	}

	// Disabled: dropped whatever the model says.
	in.Kinds.Threads = false
	if d, _ := ParseTracker(answer, in); !d.Threads.Empty() {
		t.Errorf("disabled threads leaked: %+v", d.Threads)
	}
}

func TestParseTrackerDropsAnOpeningThatRepeatsANote(t *testing.T) {
	// Seen live: the model noted a detail on T1 and opened the same detail as a new thread.
	answer := `{"minutes": 0, "characters": [], "arrived": [], "left": [], "threads": {
		"opened": [{"text": "Rumour: the water in the lake is acting strange and frogs have gone quiet", "place": "Lake"}],
		"advanced": [{"id": "T1", "note": "The peddler confirms the lake water is acting strange"}], "closed": [], "heard": []}}`
	d, _ := ParseTracker(answer, threadInput())
	if len(d.Threads.Opened) != 0 || len(d.Threads.Advanced) != 1 {
		t.Errorf("threads = %+v", d.Threads)
	}
}

func TestParseTrackerHeardNeedsTheRumourInTheLines(t *testing.T) {
	in := threadInput()
	in.Rumours = []ThreadRef{{ID: "thr_s", Text: "Rumour: a group of pilgrims has arrived at the Temple carrying relics from the southern wastes"}}
	in.New = []Line{{Name: "Peddler", Content: "The road gets strange when the light fails. The reeds have ears, and the water has teeth."}}
	// Seen live: marked heard because the reply was gossipy, though it never named the rumour.
	answer := `{"minutes":0,"characters":[],"arrived":[],"left":[],"threads":{"opened":[],"advanced":[],"closed":[],
		"heard":[{"id":"S1","note":"the peddler warns about the road"}]}}`
	if d, _ := ParseTracker(answer, in); len(d.Threads.Heard) != 0 {
		t.Errorf("heard without the lines carrying it: %+v", d.Threads.Heard)
	}
	// Carried in other words: heard. And an opening that restates it is the rumour being heard.
	in.New = []Line{{Name: "Peddler", Content: "Pilgrims came up from the southern wastes, hauling relics to the Temple."}}
	if d, _ := ParseTracker(answer, in); len(d.Threads.Heard) != 1 {
		t.Errorf("not heard: %+v", d.Threads)
	}
	opened := `{"minutes":0,"characters":[],"arrived":[],"left":[],"threads":{"opened":[{"text":"Rumour: pilgrims brought relics from the southern wastes to the Temple","place":""}],
		"advanced":[],"closed":[],"heard":[]}}`
	if d, _ := ParseTracker(opened, in); len(d.Threads.Heard) != 1 || len(d.Threads.Opened) != 0 || d.Threads.Heard[0].ID != "thr_s" {
		t.Errorf("restated rumour: %+v", d.Threads)
	}
}

func TestParseTrackerDropsTheNotedDetailAtTheSamePlace(t *testing.T) {
	// Seen live: "teeth in the water" noted on the lake thread and opened as its own thread there.
	answer := `{"minutes":0,"characters":[],"arrived":[],"left":[],"threads":{
		"opened":[{"text":"Rumour: the reeds have ears and the water has teeth","place":"Lake"},{"text":"The water mill wants teeth for gears","place":"Mill"}],
		"advanced":[{"id":"T1","note":"The peddler warns of teeth in the water at night"}],"closed":[],"heard":[]}}`
	d, _ := ParseTracker(answer, threadInput())
	if len(d.Threads.Opened) != 1 || d.Threads.Opened[0].Place != "Mill" {
		t.Errorf("opened = %+v", d.Threads.Opened)
	}
}

func TestSimilarThread(t *testing.T) {
	known := []string{"Rumour: a monster stalks the lake shore", "Mira promised to show you the old shrine"}
	for _, s := range []string{"rumour: a monster stalks the lake shore", "A monster was seen stalking the lake shore", "Mira will show the old shrine"} {
		if !SimilarThread(s, known) {
			t.Errorf("%q not similar", s)
		}
	}
	for _, s := range []string{"News: the mill burned down", "A monster in the mountains"} {
		if SimilarThread(s, known) {
			t.Errorf("%q similar", s)
		}
	}
}

func TestThreadBlock(t *testing.T) {
	got := ThreadBlock([]ThreadRef{{Text: "Rumour: a monster at the lake", Note: "the boat came back empty"}, {Text: "Find the shrine"}},
		&ThreadRef{Text: "News: the mill burned down"}, "Aria")
	want := ThreadsHeader + "\n- Rumour: a monster at the lake — the boat came back empty\n- Find the shrine\n" +
		"A rumour that could reach Aria, only if it fits naturally: News: the mill burned down"
	if got != want {
		t.Errorf("block =\n%s\nwant\n%s", got, want)
	}
	if ThreadBlock(nil, nil, "Aria") != "" {
		t.Error("empty block not empty")
	}
}

func TestMeanwhileRumour(t *testing.T) {
	in := meanwhileInput()
	in.Rumour = true
	in.Threads = []string{"Rumour: a monster stalks the lake shore"}
	in.RumourPlaces = []string{"Market", "Docks"}
	msgs, grammar := BuildMeanwhile(in)
	if !strings.Contains(grammar, `"\"rumour\":" ws rumour`) || !strings.Contains(grammar, `rplace ::= "\"\"" | "\"Market\"" | "\"Docks\""`) {
		t.Errorf("grammar = %s", grammar)
	}
	if strings.Contains(msgs[1].Content, "monster stalks") {
		t.Errorf("a shared NPC prompt included a journal entry: %s", msgs[1].Content)
	}
	m, _ := ParseMeanwhile(`{"events":[],"moves":[],"rumour":{"text":"News: smugglers use the docks at night","place":"docks"}}`, in)
	if m.Rumour == nil || m.Rumour.Place != "Docks" {
		t.Errorf("rumour = %+v", m.Rumour)
	}
	// One that repeats an open thread is dropped.
	m, _ = ParseMeanwhile(`{"events":[],"moves":[],"rumour":{"text":"Rumour: the monster still stalks the lake shore","place":""}}`, in)
	if m.Rumour != nil {
		t.Errorf("repeated rumour kept: %+v", m.Rumour)
	}
	// Not asked for: ignored.
	in.Rumour = false
	if m, _ := ParseMeanwhile(`{"events":[],"moves":[],"rumour":{"text":"News: x y z","place":""}}`, in); m.Rumour != nil {
		t.Error("unrequested rumour kept")
	}

	// Nobody away: events stay empty by grammar, and the rumour is still asked for.
	in = MeanwhileInput{PlayerName: "Aria", Rumour: true, Threads: in.Threads}
	msgs, grammar = BuildMeanwhile(in)
	if !strings.Contains(msgs[1].Content, "do not repeat them):\n- Rumour: a monster stalks the lake shore") {
		t.Errorf("rumour-only prompt = %s", msgs[1].Content)
	}
	if !strings.Contains(grammar, `events ::= "[" ws "]"`) || !strings.Contains(msgs[0].Content, "Nobody from the cast is away") {
		t.Errorf("no-one-away call: %s\n%s", msgs[0].Content, grammar)
	}
}

func TestSimilarThreadInSpanish(t *testing.T) {
	known := []string{"Rumor: dicen que un monstruo acecha la orilla del lago"}
	if !SimilarThread("Se ha visto un monstruo acechando la orilla del lago", known) {
		t.Error("the same rumour in other words is not similar")
	}
	if SimilarThread("Rumor: dicen que el molino ardió esta noche", known) {
		t.Error("another rumour is similar through its framing words")
	}
}
