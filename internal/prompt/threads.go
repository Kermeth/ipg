package prompt

import (
	"fmt"
	"strings"
	"unicode"
)

// Open threads are the story's loose ends that the player knows about: rumours, promises,
// mysteries, threats. The tracker pass opens, moves and closes them; the off-screen pass may
// plant one rumour (a seed) that becomes a thread once the story brings it up. The prompt
// shows a few, as hooks the story may pick up, never as orders.

// ThreadRef is a thread as a pass sees it. ID is the app's id; the model sees "T1", "S1".
type ThreadRef struct {
	ID    string
	Text  string
	Note  string
	Place string
}

// ThreadDelta is what a pass changed in the threads.
type ThreadDelta struct {
	Opened   []NewThread    `json:"opened"`
	Advanced []ThreadNote   `json:"advanced"`
	Closed   []ThreadClosed `json:"closed"`
	// Heard are rumours (seeds) the story brought up; they become open threads.
	Heard []ThreadNote `json:"heard"`
}

// NewThread is a thread the story opened, or a rumour the off-screen world planted.
type NewThread struct {
	Text  string `json:"text"`
	Place string `json:"place"`
}

// ThreadNote names a thread by id. The model writes "T1"/"S1"; parsing puts the app's id and
// the thread's text in their place.
type ThreadNote struct {
	ID   string `json:"id"`
	Text string `json:"text,omitempty"`
	Note string `json:"note,omitempty"`
}

// ThreadClosed is a thread the story settled.
type ThreadClosed struct {
	ID      string `json:"id"`
	Text    string `json:"text,omitempty"`
	Outcome string `json:"outcome"` // resolved | faded
}

// Empty reports whether the delta changes nothing.
func (d ThreadDelta) Empty() bool {
	return len(d.Opened) == 0 && len(d.Advanced) == 0 && len(d.Closed) == 0 && len(d.Heard) == 0
}

// Count is how many threads the delta touches.
func (d ThreadDelta) Count() int {
	return len(d.Opened) + len(d.Advanced) + len(d.Closed) + len(d.Heard)
}

// Limits on threads.
const (
	MaxThreadText = 140
	MaxThreadNote = 140
	// MaxOpenedPerPass caps how many threads one pass may open.
	MaxOpenedPerPass = 2
	// MaxOpenThreads caps the open threads; past it, the one touched longest ago fades.
	MaxOpenThreads = 12
	// PromptThreads is how many open threads the story prompt shows.
	PromptThreads = 4
	// SeedBelow: the off-screen pass plants a rumour only while fewer threads are open.
	SeedBelow = 3
)

// ThreadsHeader opens the threads in the story prompt. It says they are hooks, not orders,
// because a small model otherwise drags every one of them into every reply.
const ThreadsHeader = "Open threads (hooks the story may pick up when it fits; never force them):"

func threadID(prefix string, i int) string { return fmt.Sprintf("%s%d", prefix, i+1) }

// threadRules is the tracker pass's instructions for threads.
func threadRules(in TrackerInput) string {
	lines := []string{
		"- threads: the story's loose ends that " + in.PlayerName + " knows about: rumours, promises, mysteries, threats, unfinished business. They are not tasks.",
		"  - opened: at most 2 hooks the NEW lines introduce and leave open (a rumour heard, a promise made, a mystery found, a threat named). " +
			"One short line each that says what kind it is, like \"Rumour: a monster stalks the lake shore\" or \"Mira promised to show the old shrine\". " +
			"place: one of the listed places it points at, or \"\". Ordinary actions, things settled in the same lines, and anything already listed are not new threads. Usually empty.",
		"  - advanced: listed threads (by id) the new lines moved forward, each with a one-line note on how it stands now. " +
			"New details about a listed thread (a clue, a sighting, more gossip about it) go here as a note, never into opened.",
		"  - closed: listed threads the new lines settled (outcome \"resolved\") or made moot (outcome \"faded\").",
		"  - heard: listed rumours (by id) that came up in the new lines, with a note on how they came up. Do not open them again as new threads.",
	}
	return strings.Join(lines, "\n")
}

// threadState writes the threads the pass starts from.
func threadState(b *strings.Builder, in TrackerInput) {
	if len(in.Threads) > 0 {
		b.WriteString("\nOpen threads:\n")
		for i, t := range in.Threads {
			b.WriteString("- " + threadID("T", i) + ": " + refLine(t) + "\n")
		}
	}
	if len(in.Rumours) > 0 {
		b.WriteString("\nRumours that may come up (" + in.PlayerName + " has not heard them yet):\n")
		for i, t := range in.Rumours {
			b.WriteString("- " + threadID("S", i) + ": " + refLine(t) + "\n")
		}
	}
	if len(in.Places) > 0 {
		b.WriteString("\nPlaces: " + strings.Join(in.Places, ", ") + "\n")
	}
}

func refLine(t ThreadRef) string {
	s := t.Text
	if t.Note != "" {
		s += " (now: " + t.Note + ")"
	}
	if t.Place != "" {
		s += " [" + t.Place + "]"
	}
	return s
}

// threadGrammar is the threads part of the tracker grammar: ids pinned to the listed threads
// and rumours, places to the listed places, and at most MaxOpenedPerPass openings.
func threadGrammar(in TrackerInput) []string {
	ids := func(prefix string, n int) string {
		lits := make([]string, n)
		for i := range n {
			lits[i] = gbnfLiteral(`"` + threadID(prefix, i) + `"`)
		}
		return strings.Join(lits, " | ")
	}
	list := func(rule, item string, n int) string {
		if n == 0 {
			return rule + ` ::= "[" ws "]"`
		}
		return rule + ` ::= "[" ws ( ` + item + ` ( "," ws ` + item + ` )* )? ws "]"`
	}
	places := []string{gbnfLiteral(`""`)}
	for _, p := range in.Places {
		places = append(places, gbnfLiteral(`"`+jsonEscape(p)+`"`))
	}
	g := []string{
		`threads ::= "{" ws "\"opened\":" ws opened "," ws "\"advanced\":" ws advanced "," ws "\"closed\":" ws closed "," ws "\"heard\":" ws heard ws "}"`,
		`opened ::= "[" ws ( newthread ( "," ws newthread )? )? ws "]"`,
		`newthread ::= "{" ws "\"text\":" ws str "," ws "\"place\":" ws tplace ws "}"`,
		`tplace ::= ` + strings.Join(places, " | "),
		list("advanced", "tnote", len(in.Threads)),
		list("closed", "tclose", len(in.Threads)),
		list("heard", "snote", len(in.Rumours)),
	}
	if len(in.Threads) > 0 {
		g = append(g,
			`tnote ::= "{" ws "\"id\":" ws tid "," ws "\"note\":" ws str ws "}"`,
			`tclose ::= "{" ws "\"id\":" ws tid "," ws "\"outcome\":" ws ( "\"resolved\"" | "\"faded\"" ) ws "}"`,
			`tid ::= `+ids("T", len(in.Threads)))
	}
	if len(in.Rumours) > 0 {
		g = append(g,
			`snote ::= "{" ws "\"id\":" ws sid "," ws "\"note\":" ws str ws "}"`,
			`sid ::= `+ids("S", len(in.Rumours)))
	}
	return g
}

// parseThreads validates the threads part of an answer: ids must name listed threads, each
// thread is touched once, openings are clipped, capped and must not repeat a listed thread.
func parseThreads(raw ThreadDelta, in TrackerInput) ThreadDelta {
	byID := func(prefix string, refs []ThreadRef, id string) (ThreadRef, bool) {
		id = strings.ToUpper(strings.TrimSpace(id))
		for i, t := range refs {
			if id == threadID(prefix, i) {
				return t, true
			}
		}
		return ThreadRef{}, false
	}
	var d ThreadDelta
	touched := map[string]bool{}
	for _, c := range raw.Closed {
		t, ok := byID("T", in.Threads, c.ID)
		outcome := strings.ToLower(strings.TrimSpace(c.Outcome))
		if outcome != "faded" {
			outcome = "resolved"
		}
		if ok && !touched[t.ID] {
			touched[t.ID] = true
			d.Closed = append(d.Closed, ThreadClosed{ID: t.ID, Text: t.Text, Outcome: outcome})
		}
	}
	for _, a := range raw.Advanced {
		t, ok := byID("T", in.Threads, a.ID)
		note := clip(&a.Note, MaxThreadNote)
		if ok && note != nil && !touched[t.ID] {
			touched[t.ID] = true
			d.Advanced = append(d.Advanced, ThreadNote{ID: t.ID, Text: t.Text, Note: *note})
		}
	}
	// An opening must not repeat a listed thread, nor a note the same pass wrote: a model that
	// adds a detail to a thread often opens the detail as a thread of its own as well.
	known := []string{}
	for _, t := range in.Threads {
		known = append(known, t.Text)
	}
	for _, a := range d.Advanced {
		known = append(known, a.Note)
	}
	// A rumour counts as heard only when the new lines carry it: at least two of its words (all
	// of them for a shorter one). A small model marks the rumour it was shown as heard because a
	// reply was merely gossipy.
	said := map[string]bool{}
	for _, l := range in.New {
		for w := range threadWords(l.Content) {
			said[w] = true
		}
	}
	carried := func(text string) bool {
		ws := threadWords(text)
		n := 0
		for w := range ws {
			if said[w] {
				n++
			}
		}
		return n >= min(2, len(ws))
	}
	hear := func(t ThreadRef, note string) {
		touched[t.ID] = true
		n := ThreadNote{ID: t.ID, Text: t.Text}
		if c := clip(&note, MaxThreadNote); c != nil {
			n.Note = *c
		}
		d.Heard = append(d.Heard, n)
		known = append(known, t.Text, n.Note)
	}
	for _, h := range raw.Heard {
		t, ok := byID("S", in.Rumours, h.ID)
		if ok && !touched[t.ID] && carried(t.Text) {
			hear(t, h.Note)
		}
	}
	// A note's place, to catch an opening that is the detail just noted on a thread there.
	notedAt := map[string][]string{}
	for _, a := range d.Advanced {
		for _, t := range in.Threads {
			if t.ID == a.ID && t.Place != "" {
				notedAt[t.Place] = append(notedAt[t.Place], a.Note)
			}
		}
	}
	for _, o := range raw.Opened {
		text := clip(&o.Text, MaxThreadText)
		if text == nil || len(d.Opened) == MaxOpenedPerPass {
			continue
		}
		// An opening that says what a waiting rumour says is that rumour being heard.
		var rumour *ThreadRef
		for i, t := range in.Rumours {
			if !touched[t.ID] && SimilarThread(*text, []string{t.Text}) {
				rumour = &in.Rumours[i]
				break
			}
		}
		if rumour != nil {
			hear(*rumour, "")
			continue
		}
		place := pickPlace(o.Place, in.Places)
		if SimilarThread(*text, known) || sharesWords(*text, notedAt[place], 2) {
			continue
		}
		known = append(known, *text)
		d.Opened = append(d.Opened, NewThread{Text: *text, Place: place})
	}
	return d
}

// sharesWords reports whether text has at least n significant words in common with any of
// others.
func sharesWords(text string, others []string, n int) bool {
	a := threadWords(text)
	for _, o := range others {
		shared := 0
		for w := range threadWords(o) {
			if a[w] {
				shared++
			}
		}
		if shared >= n {
			return true
		}
	}
	return false
}

func pickPlace(p string, places []string) string {
	p = strings.TrimSpace(p)
	for _, name := range places {
		if strings.EqualFold(p, name) {
			return name
		}
	}
	return ""
}

// SimilarThread reports whether text says what one of the others already says: one contains
// the other, or at least half of the shorter one's significant words, and at least three (all
// of them when it has fewer), are in the longer one.
func SimilarThread(text string, others []string) bool {
	a := threadWords(text)
	la := strings.ToLower(strings.Join(strings.Fields(text), " "))
	for _, o := range others {
		lo := strings.ToLower(strings.Join(strings.Fields(o), " "))
		if lo == "" {
			continue
		}
		if strings.Contains(lo, la) || strings.Contains(la, lo) {
			return true
		}
		b := threadWords(o)
		small, big := a, b
		if len(b) < len(a) {
			small, big = b, a
		}
		if len(small) == 0 {
			continue
		}
		shared := 0
		for w := range small {
			if big[w] {
				shared++
			}
		}
		if float64(shared) >= 0.5*float64(len(small)) && shared >= min(3, len(small)) {
			return true
		}
	}
	return false
}

// threadWords are the significant words of a thread: four letters or more, lower-cased, with
// a few framing words ("rumour", "promised"; "rumor", "promesa") left out since every thread
// starts with one.
func threadWords(s string) map[string]bool {
	skip := map[string]bool{"rumour": true, "rumor": true, "rumours": true, "rumors": true, "says": true, "that": true,
		"there": true, "news": true, "promised": true, "promise": true, "with": true, "from": true, "about": true,
		"near": true, "this": true, "they": true, "their": true, "have": true, "been": true, "will": true,
		// Spanish, the app's other language.
		"rumores": true, "dicen": true, "dice": true, "noticia": true, "noticias": true, "promesa": true,
		"prometió": true, "promete": true, "prometido": true, "sobre": true, "cerca": true, "desde": true,
		"este": true, "esta": true, "para": true, "ellos": true, "ellas": true, "será": true, "está": true,
		"hace": true, "tiene": true, "donde": true, "cuando": true}
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 4 && !skip[w] {
			out[w] = true
		}
	}
	return out
}

// ThreadBlock renders the threads for the story prompt: the open threads already ranked and
// capped, and at most one rumour that could reach the player.
func ThreadBlock(open []ThreadRef, rumour *ThreadRef, playerName string) string {
	var lines []string
	if len(open) > 0 {
		lines = append(lines, ThreadsHeader)
		for _, t := range open {
			l := "- " + t.Text
			if t.Note != "" {
				l += " — " + t.Note
			}
			lines = append(lines, l)
		}
	}
	if rumour != nil {
		lines = append(lines, "A rumour that could reach "+playerName+", only if it fits naturally: "+rumour.Text)
	}
	return strings.Join(lines, "\n")
}
