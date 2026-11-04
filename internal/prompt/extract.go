package prompt

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"ipg/internal/llm"
)

// Extraction turns a window of chat into events: the story's memory. Each event is a sentence
// or two about something that happened, with how much it matters and who perceived it.

// ExtractInput is one window to extract.
type ExtractInput struct {
	PlayerName string
	Location   string
	Now        string
	// Present names everyone who was there for any of the window, the player first.
	Present []string
	// KnownPeople and KnownPlaces are the cast and the map, so the model can say who and what
	// the story mentioned that the app does not know yet.
	KnownPeople []string
	KnownPlaces []string
	// Context is a little transcript before the window, already remembered.
	Context []Line
	Window  []Line
}

// Event kinds.
var EventKinds = []string{"action", "dialogue", "revelation", "decision", "relationship", "conflict", "discovery", "other"}

// ExtractedEvent is one event as the model reports it.
type ExtractedEvent struct {
	Text       string   `json:"text"`
	Kind       string   `json:"kind"`
	Importance int      `json:"importance"`
	Persist    bool     `json:"persist"`
	Characters []string `json:"characters"`
	// Witnesses, when not empty, narrows who perceived it to these present people.
	Witnesses []string `json:"witnesses"`
	Keywords  []string `json:"keywords"`
}

// Mention is somebody or somewhere new.
type Mention struct {
	Name string `json:"name"`
	Note string `json:"note"`
}

// Extraction is the whole answer.
type Extraction struct {
	Events    []ExtractedEvent `json:"events"`
	NewPeople []Mention        `json:"new_people"`
	NewPlaces []Mention        `json:"new_places"`
}

// Limits on one extraction.
const (
	ExtractMaxTokens  = 1000
	MaxEventsPerWin   = 8
	MaxEventText      = 400
	MaxKeywords       = 8
	MaxMentionsPerWin = 4
)

// BuildExtract assembles the extraction call and its grammar.
func BuildExtract(in ExtractInput) ([]llm.Message, string) {
	system := strings.Join([]string{
		"You keep the long-term memory of a roleplay. Read the NEW lines and write down what happened in them as events, as JSON.",
		"An event is one concrete thing worth remembering later: an action and its result, a promise, a secret told, a decision, " +
			"a discovery, a fight, an injury, a gift, a change between people. Skip small talk and description that changes nothing.",
		"Write 1 to 6 events, in order. For each:",
		"- text: one or two sentences, past tense, third person, with names (write " + in.PlayerName + ", never \"you\"). " +
			"Keep specifics that matter later: names, places, numbers, exact promises.",
		"- kind: one of " + strings.Join(EventKinds, ", ") + ".",
		"- importance: 1 (minor) to 10 (life-changing).",
		"- persist: true if it will still matter many scenes from now (identities, secrets, promises, deaths, lasting bonds or grudges).",
		"- characters: names of the people involved, including people without names given here.",
		"- witnesses: leave empty when everyone present perceived it. List names only when fewer did, as with a whisper, a note, or someone out of earshot.",
		"- keywords: up to five words someone might later search for this by.",
		"Also list new_people and new_places: named or clearly distinct people and places the story introduced that are not in the known lists, each with a short note. Empty lists if none.",
	}, "\n")

	var u strings.Builder
	if in.Location != "" {
		u.WriteString("Place: " + in.Location + "\n")
	}
	if in.Now != "" {
		u.WriteString("Time: " + in.Now + "\n")
	}
	u.WriteString("Present: " + strings.Join(in.Present, ", ") + "\n")
	u.WriteString("Known people: " + listOrNone(in.KnownPeople) + "\n")
	u.WriteString("Known places: " + listOrNone(in.KnownPlaces) + "\n")
	if len(in.Context) > 0 {
		u.WriteString("\nEarlier (already remembered, do not repeat):\n")
		writeLines(&u, in.Context)
	}
	u.WriteString("\nNEW lines:\n")
	writeLines(&u, in.Window)
	u.WriteString("\nAnswer with the JSON object only.")
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, extractGrammar(in)
}

func listOrNone(v []string) string {
	if len(v) == 0 {
		return "none"
	}
	return strings.Join(v, ", ")
}

func extractGrammar(in ExtractInput) string {
	kinds := make([]string, len(EventKinds))
	for i, k := range EventKinds {
		kinds[i] = gbnfLiteral(`"` + k + `"`)
	}
	wit := `witnesses ::= "[" ws "]"`
	if len(in.Present) > 0 {
		names := make([]string, len(in.Present))
		for i, n := range in.Present {
			names[i] = gbnfLiteral(`"` + jsonEscape(n) + `"`)
		}
		wit = `witnesses ::= "[" ws ( wname ( "," ws wname )* )? ws "]"` + "\n" + `wname ::= ` + strings.Join(names, " | ")
	}
	return strings.Join([]string{
		`root ::= "{" ws "\"events\":" ws events "," ws "\"new_people\":" ws mentions "," ws "\"new_places\":" ws mentions ws "}"`,
		`events ::= "[" ws ( event ( "," ws event )* )? ws "]"`,
		`event ::= "{" ws "\"text\":" ws str "," ws "\"kind\":" ws kind "," ws "\"importance\":" ws imp "," ws "\"persist\":" ws bool "," ws "\"characters\":" ws strs "," ws "\"witnesses\":" ws witnesses "," ws "\"keywords\":" ws strs ws "}"`,
		`mentions ::= "[" ws ( mention ( "," ws mention )* )? ws "]"`,
		`mention ::= "{" ws "\"name\":" ws str "," ws "\"note\":" ws str ws "}"`,
		`kind ::= ` + strings.Join(kinds, " | "),
		wit,
		`imp ::= "10" | [1-9]`,
		`bool ::= "true" | "false"`,
		`strs ::= "[" ws ( str ( "," ws str )* )? ws "]"`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`,
	}, "\n")
}

// ParseExtract reads the answer as untrusted text: events need text, kinds default to
// "other", importance is clamped to 1-10, witnesses are kept only when they are present
// people, and mentions of people and places the app already knows are dropped.
func ParseExtract(answer string, in ExtractInput) (Extraction, error) {
	s := strings.TrimSpace(answer)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	i := strings.Index(s, "{")
	if i < 0 {
		return Extraction{}, ErrNoTrackerAnswer
	}
	s = s[i:]
	var raw Extraction
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		if j := strings.LastIndex(s, "}"); j >= 0 && json.Unmarshal([]byte(s[:j+1]), &raw) == nil {
			err = nil
		} else if json.Unmarshal([]byte(llm.CloseJSON(s)), &raw) == nil {
			err = nil
		}
		if err != nil {
			return Extraction{}, ErrNoTrackerAnswer
		}
	}
	present := map[string]string{}
	for _, n := range in.Present {
		present[strings.ToLower(n)] = n
	}
	kinds := map[string]bool{}
	for _, k := range EventKinds {
		kinds[k] = true
	}
	var out Extraction
	for _, e := range raw.Events {
		text := strings.Join(strings.Fields(e.Text), " ")
		if text == "" {
			continue
		}
		if r := []rune(text); len(r) > MaxEventText {
			text = string(r[:MaxEventText])
		}
		ev := ExtractedEvent{
			Text:       text,
			Kind:       strings.ToLower(strings.TrimSpace(e.Kind)),
			Importance: min(max(e.Importance, 1), 10),
			Persist:    e.Persist,
			Characters: cleanList(e.Characters, 12, MaxItem),
			Keywords:   cleanList(e.Keywords, MaxKeywords, 40),
		}
		if !kinds[ev.Kind] {
			ev.Kind = "other"
		}
		for _, w := range e.Witnesses {
			if n, ok := present[strings.ToLower(strings.TrimSpace(w))]; ok && !containsFold(ev.Witnesses, n) {
				ev.Witnesses = append(ev.Witnesses, n)
			}
		}
		// Narrowing never drops the people the event is about: whoever is present and does
		// or says it witnessed it, whatever the model listed.
		if len(ev.Witnesses) > 0 {
			for _, n := range in.Present {
				if !strings.EqualFold(n, in.PlayerName) && !containsFold(ev.Witnesses, n) &&
					(containsFold(ev.Characters, n) || namedIn(ev.Text, n)) {
					ev.Witnesses = append(ev.Witnesses, n)
				}
			}
		}
		out.Events = append(out.Events, ev)
		if len(out.Events) == MaxEventsPerWin {
			break
		}
	}
	out.NewPeople = newMentions(raw.NewPeople, append(append([]string{}, in.KnownPeople...), in.Present...))
	out.NewPlaces = newMentions(raw.NewPlaces, in.KnownPlaces)
	return out, nil
}

func cleanList(in []string, n, maxLen int) []string {
	out := []string{}
	for _, v := range in {
		if p := clip(&v, maxLen); p != nil && !containsFold(out, *p) {
			out = append(out, *p)
			if len(out) == n {
				break
			}
		}
	}
	return out
}

// newMentions keeps mentions whose names are not known (case-insensitively, and not merely a
// known name with "the" in front), at most MaxMentionsPerWin.
func newMentions(in []Mention, known []string) []Mention {
	norm := func(s string) string {
		s = strings.ToLower(strings.Join(strings.Fields(s), " "))
		for _, p := range []string{"the ", "el ", "la "} {
			s = strings.TrimPrefix(s, p)
		}
		return s
	}
	k := map[string]bool{}
	for _, n := range known {
		k[norm(n)] = true
	}
	var out []Mention
	for _, m := range in {
		name := strings.Trim(strings.Join(strings.Fields(m.Name), " "), `"*.`)
		if name == "" || k[norm(name)] || len([]rune(name)) > 60 || strings.EqualFold(name, NarratorName) {
			continue
		}
		k[norm(name)] = true
		note := strings.Join(strings.Fields(m.Note), " ")
		if r := []rune(note); len(r) > 200 {
			note = string(r[:200])
		}
		out = append(out, Mention{Name: name, Note: note})
		if len(out) == MaxMentionsPerWin {
			break
		}
	}
	return out
}

// namedIn reports whether name appears in text as a whole name, ignoring case ("Mira's"
// names Mira; "Odorous" does not name Odo).
func namedIn(text, name string) bool {
	lt, ln := strings.ToLower(text), strings.ToLower(strings.TrimSpace(name))
	if ln == "" {
		return false
	}
	for i := 0; i < len(lt); {
		j := strings.Index(lt[i:], ln)
		if j < 0 {
			return false
		}
		j += i
		end := j + len(ln)
		r0, _ := utf8.DecodeLastRuneInString(lt[:j])
		r1, _ := utf8.DecodeRuneInString(lt[end:])
		if (j == 0 || !wordRune(r0)) && (end == len(lt) || !wordRune(r1)) {
			return true
		}
		i = j + 1
	}
	return false
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
