package prompt

import (
	"encoding/json"
	"slices"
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
	// KnownRoles are the cast's roles at this place, by name, so the model calls them by name
	// and a mention of the role is not taken for somebody new.
	KnownRoles []KnownRole
	// Unnamed are roles already suggested at this place with no name yet ("innkeeper"), so the
	// model writes "the innkeeper" for them rather than listing them as new again.
	Unnamed []string
	// Context is a little transcript before the window, already remembered.
	Context []Line
	Window  []Line
	// Where says which parts of the place people were in during the window, as tracked.
	Where []WhereWas
	// Shape adds the answer's exact shape to the prompt, for servers that do not enforce the
	// grammar (anything but KoboldCpp; see TrackerInput.Shape).
	Shape bool
}

// KnownRole is a carded character known by a role at the window's place.
type KnownRole struct {
	Name string
	Role string
}

// WhereWas is the parts of the place someone was in during a window, in order.
type WhereWas struct {
	Name  string
	Spots []string
}

// apart reports whether the window had people in different parts of the place.
func (in ExtractInput) apart() bool {
	seen := map[string]bool{}
	for _, w := range in.Where {
		for _, s := range w.Spots {
			seen[SpotKey(s)] = true
		}
	}
	return len(seen) > 1
}

// spotsSeen are the parts of the place anyone was in during the window, in first-seen order.
func (in ExtractInput) spotsSeen() []string {
	var out []string
	for _, w := range in.Where {
		for _, s := range w.Spots {
			if !slices.ContainsFunc(out, func(o string) bool { return SpotKey(o) == SpotKey(s) }) {
				out = append(out, s)
			}
		}
	}
	return out
}

// within returns the present people who were in a part of the place at some point of the
// window, or nil when the spot is not one of the window's.
func (in ExtractInput) within(spot string) []string {
	key := SpotKey(spot)
	if key == "" {
		return nil
	}
	var out []string
	for _, w := range in.Where {
		if slices.ContainsFunc(w.Spots, func(s string) bool { return SpotKey(s) == key }) {
			for _, p := range in.Present {
				if strings.EqualFold(p, w.Name) {
					out = append(out, p)
				}
			}
		}
	}
	return out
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
	// Quiet and At are asked only when people were apart: whether the words were spoken low
	// or in private, and in which part of the place it happened. Go narrows the witnesses of a
	// quiet event to whoever was in that part.
	Quiet    bool     `json:"quiet,omitempty"`
	At       string   `json:"at,omitempty"`
	Keywords []string `json:"keywords"`
}

// Mention is somebody or somewhere new. A person mention also has a kind (MentionKinds) and
// a role; a role-only person (kind MentionRole) has no name.
type Mention struct {
	Kind string `json:"kind,omitempty"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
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
	lang := StoryLanguage(lineTexts(in.Window)...)
	system := strings.Join(slices.DeleteFunc([]string{
		"You keep the long-term memory of a roleplay. Read the NEW lines and write down what happened in them as events, as JSON.",
		"An event is one concrete thing worth remembering later: an action and its result, a promise, a secret told, a decision, " +
			"a discovery, a fight, an injury, a gift, a change between people. Skip small talk and description that changes nothing.",
		"Write 1 to 6 events, in order, " + inLanguage(lang, "in the language the new lines are written in") +
			" (text, keywords and notes alike; names stay exactly as written; kind stays one of the words below). For each:",
		"- text: one or two sentences, past tense, third person, with names (write " + in.PlayerName + ", never \"you\"). " +
			"Keep specifics that matter later: names, places, numbers, exact promises.",
		"- kind: one of " + strings.Join(EventKinds, ", ") + ".",
		"- importance: 1 (minor) to 10 (life-changing).",
		"- persist: true if it will still matter many scenes from now (identities, secrets, promises, deaths, lasting bonds or grudges).",
		"- characters: names of the people involved, including people without names given here; somebody known only by what they do is written the way the story calls them (their job, with its article, in the story's language).",
		"- witnesses: leave empty when everyone present perceived it. List names only when fewer did, as with a whisper, a note, or someone out of earshot.",
		"- keywords: up to five words someone might later search for this by.",
		earshotRule(in),
		"Also list new_people, new_groups and new_places the story introduced that are not in the known lists, each with a short note. Empty lists if none.",
		"- new_people: single persons. kind \"person\" when the story gave their name (name as written, role what they do if known, else empty); " +
			"kind \"role\" for one person known only by what they do (name empty, role such as \"innkeeper\" or \"gate guard\").",
		"- new_groups: bands, crowds and factions (kind \"group\": raiders on a road, a guild, the fishermen) and kinds of beast or monster " +
			"(kind \"creature\": a siren in a legend), also when they are only talked about; name as the story calls them.",
		extractShape(in),
	}, func(r string) bool { return r == "" }), "\n")

	var u strings.Builder
	if in.Location != "" {
		u.WriteString("Place: " + in.Location + "\n")
	}
	if in.Now != "" {
		u.WriteString("Time: " + in.Now + "\n")
	}
	u.WriteString("Present: " + strings.Join(in.Present, ", ") + "\n")
	if in.apart() {
		var parts []string
		for _, w := range in.Where {
			if len(w.Spots) > 0 {
				parts = append(parts, w.Name+": "+strings.Join(w.Spots, ", then "))
			}
		}
		u.WriteString("Where they were in the place: " + strings.Join(parts, "; ") + "\n")
	}
	u.WriteString("Known people: " + listOrNone(in.knownPeople()) + "\n")
	u.WriteString("Known places: " + listOrNone(in.KnownPlaces) + "\n")
	if len(in.Context) > 0 {
		u.WriteString("\nEarlier (already remembered, do not repeat):\n")
		writeLines(&u, in.Context)
	}
	u.WriteString("\nNEW lines:\n")
	writeLines(&u, in.Window)
	// Without this a small model left new_groups empty however plainly a band was named.
	u.WriteString("\nIf the NEW lines speak of a band, a crowd, a faction or a kind of creature, list it in new_groups.")
	u.WriteString("\nAnswer with the JSON object only." + languageReminder(lang))
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, extractGrammar(in)
}

// extractShape spells out what the grammar enforces, for servers that do not enforce it (see
// ExtractInput.Shape): the keys in order and the types, with placeholder values.
func extractShape(in ExtractInput) string {
	if !in.Shape {
		return ""
	}
	ear, bools := "", "persist is"
	if in.apart() {
		ear = `, "quiet": false, "at": "` + jsonEscape(in.spotsSeen()[0]) + `"`
		bools = "persist and quiet are"
	}
	return "Answer with one JSON object of exactly this shape, the same keys in the same order (the values here are only placeholders):\n" +
		`{"events": [{"text": "...", "kind": "action", "importance": 5, "persist": false, "characters": ["..."]` + ear +
		`, "witnesses": [], "keywords": ["..."]}], "new_people": [{"kind": "person", "name": "...", "role": "...", "note": "..."}], "new_groups": [{"kind": "group", "name": "...", "note": "..."}], "new_places": [{"name": "...", "note": "..."}]}` + "\n" +
		"- importance is a plain whole number; " + bools + " true or false without quotes; characters, witnesses and keywords are lists of strings; " +
		"a new person's kind is person or role, a new group's group or creature."
}

// awayFrom reports whether someone spent the whole window in other parts of the place than
// all of these people. Anyone without a tracked spot is never away.
func (in ExtractInput) awayFrom(name string, others []string) bool {
	spots := map[string][]string{}
	for _, w := range in.Where {
		for _, s := range w.Spots {
			spots[strings.ToLower(w.Name)] = append(spots[strings.ToLower(w.Name)], SpotKey(s))
		}
	}
	mine := spots[strings.ToLower(name)]
	if len(mine) == 0 {
		return false
	}
	for _, o := range others {
		theirs := spots[strings.ToLower(o)]
		if len(theirs) == 0 {
			return false
		}
		for _, s := range theirs {
			if slices.Contains(mine, s) {
				return false
			}
		}
	}
	return true
}

// earshotRule tells the extractor that being in another part of the place keeps quiet words
// from someone, when the window had people apart.
func earshotRule(in ExtractInput) string {
	if !in.apart() {
		return ""
	}
	return "- Earshot: people were in different parts of the place (see \"Where they were\"). Someone in another part " +
		"did not hear words spoken low, whispered or in private there: leave them out of that event's witnesses. " +
		"Shouting, a fight, or anything plainly seen across the room, they did perceive.\n" +
		"- quiet: true when the event is words murmured, whispered, spoken low or meant to stay private; false for " +
		"ordinary talk, shouting, and anything people do in plain sight.\n" +
		"- at: the part of the place where it happened, one of: " + strings.Join(in.spotsSeen(), ", ") + "."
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
	pkinds := []string{gbnfLiteral(`"` + MentionPerson + `"`), gbnfLiteral(`"` + MentionRole + `"`)}
	gkinds := []string{gbnfLiteral(`"` + MentionGroup + `"`), gbnfLiteral(`"` + MentionCreature + `"`)}
	// With people apart, each event also says whether it was quiet and where it happened.
	ear, earRule := "", ""
	if in.apart() {
		lits := []string{}
		for _, s := range in.spotsSeen() {
			lits = append(lits, gbnfLiteral(`"`+jsonEscape(s)+`"`))
		}
		ear = ` "," ws "\"quiet\":" ws bool "," ws "\"at\":" ws at`
		earRule = `at ::= ` + strings.Join(lits, " | ")
	}
	wit := `witnesses ::= "[" ws "]"`
	if len(in.Present) > 0 {
		names := make([]string, len(in.Present))
		for i, n := range in.Present {
			names[i] = gbnfLiteral(`"` + jsonEscape(n) + `"`)
		}
		wit = `witnesses ::= "[" ws ( wname ( "," ws wname )* )? ws "]"` + "\n" + `wname ::= ` + strings.Join(names, " | ")
	}
	return strings.Join(slices.DeleteFunc([]string{
		`root ::= "{" ws "\"events\":" ws events "," ws "\"new_people\":" ws people "," ws "\"new_groups\":" ws groups "," ws "\"new_places\":" ws mentions ws "}"`,
		`events ::= "[" ws ( event ( "," ws event )* )? ws "]"`,
		`event ::= "{" ws "\"text\":" ws str "," ws "\"kind\":" ws kind "," ws "\"importance\":" ws imp "," ws "\"persist\":" ws bool "," ws "\"characters\":" ws strs` + ear + ` "," ws "\"witnesses\":" ws witnesses "," ws "\"keywords\":" ws strs ws "}"`,
		earRule,
		`mentions ::= "[" ws ( mention ( "," ws mention )* )? ws "]"`,
		`mention ::= "{" ws "\"name\":" ws str "," ws "\"note\":" ws str ws "}"`,
		`people ::= "[" ws ( person ( "," ws person )* )? ws "]"`,
		`person ::= "{" ws "\"kind\":" ws pkind "," ws "\"name\":" ws str "," ws "\"role\":" ws str "," ws "\"note\":" ws str ws "}"`,
		`pkind ::= ` + strings.Join(pkinds, " | "),
		`groups ::= "[" ws ( group ( "," ws group )* )? ws "]"`,
		`group ::= "{" ws "\"kind\":" ws gkind "," ws "\"name\":" ws str "," ws "\"note\":" ws str ws "}"`,
		`gkind ::= ` + strings.Join(gkinds, " | "),
		`kind ::= ` + strings.Join(kinds, " | "),
		wit,
		`imp ::= "10" | [1-9]`,
		`bool ::= "true" | "false"`,
		`strs ::= "[" ws ( str ( "," ws str )* )? ws "]"`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`,
	}, func(r string) bool { return r == "" }), "\n")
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
	// Lenient types: off KoboldCpp no grammar fixes them, and a strict decode lost a whole
	// window to one quoted number. Each event decodes on its own, so a broken one costs only
	// itself.
	var raw struct {
		Events    []json.RawMessage `json:"events"`
		NewPeople looseMentions     `json:"new_people"`
		NewGroups looseMentions     `json:"new_groups"`
		NewPlaces looseMentions     `json:"new_places"`
	}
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
	for _, item := range raw.Events {
		var e struct {
			Text       looseText    `json:"text"`
			Kind       looseText    `json:"kind"`
			Importance looseInt     `json:"importance"`
			Persist    looseBool    `json:"persist"`
			Characters looseStrings `json:"characters"`
			Witnesses  looseStrings `json:"witnesses"`
			Quiet      looseBool    `json:"quiet"`
			At         looseText    `json:"at"`
			Keywords   looseStrings `json:"keywords"`
		}
		if json.Unmarshal(item, &e) != nil {
			continue
		}
		text := strings.Join(strings.Fields(string(e.Text)), " ")
		if text == "" {
			continue
		}
		if r := []rune(text); len(r) > MaxEventText {
			text = string(r[:MaxEventText])
		}
		ev := ExtractedEvent{
			Text:       text,
			Kind:       strings.ToLower(strings.TrimSpace(string(e.Kind))),
			Importance: min(max(int(e.Importance), 1), 10),
			Persist:    bool(e.Persist),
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
		// Quiet words were heard only in the part of the place they were spoken in: Go decides
		// that from the tracked spots rather than trusting the model's own list.
		if in.apart() && bool(e.Quiet) {
			if near := in.within(string(e.At)); len(near) > 0 {
				ev.Witnesses = near
			}
		}
		// Narrowing never drops the people the event is about: whoever is present and does
		// or says it witnessed it, whatever the model listed. Someone who was in another part
		// of the place from every listed witness is the exception: words about them, out of
		// their earshot, are exactly what they did not hear.
		if len(ev.Witnesses) > 0 {
			listed := slices.Clone(ev.Witnesses)
			for _, n := range in.Present {
				if !strings.EqualFold(n, in.PlayerName) && !containsFold(ev.Witnesses, n) &&
					(containsFold(ev.Characters, n) || namedIn(ev.Text, n)) && !in.awayFrom(n, listed) {
					ev.Witnesses = append(ev.Witnesses, n)
				}
			}
		}
		out.Events = append(out.Events, ev)
		if len(out.Events) == MaxEventsPerWin {
			break
		}
	}
	// What the story and the model's own events wrote tells a role written as a name.
	var said strings.Builder
	for _, l := range in.Window {
		said.WriteString(l.Content + "\n")
	}
	for _, e := range out.Events {
		said.WriteString(e.Text + "\n")
	}
	roles := slices.Clone(in.KnownRoles)
	for _, u := range in.Unnamed {
		roles = append(roles, KnownRole{Role: u})
	}
	known := append(append([]string{}, in.KnownPeople...), in.Present...)
	out.NewPeople = alignRoles(newPeople(raw.NewPeople, known, roles, said.String()), out.Events, roles)
	// Bands and creatures come in a list of their own (a small model never put them among
	// the people), with their own cap; anything there that is not one is a group.
	var groups []Mention
	for _, g := range raw.NewGroups {
		if k := strings.ToLower(strings.TrimSpace(g.Kind)); k != MentionCreature {
			g.Kind = MentionGroup
		}
		g.Role = ""
		groups = append(groups, g)
	}
	for _, g := range newPeople(groups, known, nil, "") {
		if g.Kind == MentionGroup || g.Kind == MentionCreature {
			out.NewPeople = append(out.NewPeople, g)
		}
	}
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
		m.Name, m.Note = name, note
		out = append(out, m)
		if len(out) == MaxMentionsPerWin {
			break
		}
	}
	return out
}

// namedIn reports whether name appears in text as a whole name ("Mira's" names Mira;
// "Odorous" does not name Odo). Case is ignored past the first letter, but a name written with
// a capital needs one where it appears: names are capitalised in prose, and a name can be a
// common word too ("Odo mira a Aria", where "mira" is "looks at", does not name Mira).
func namedIn(text, name string) bool { return findWord(text, name, true) }

// NamedIn is namedIn for the app.
func NamedIn(text, name string) bool { return namedIn(text, name) }

// wordIn reports whether word (a cue, a phrase) appears in text as whole words, ignoring case.
func wordIn(text, word string) bool { return findWord(text, word, false) }

func findWord(text, word string, proper bool) bool { return wordIndex(text, word, proper) >= 0 }

// wordIndex is where findWord first matches, or -1.
func wordIndex(text, word string, proper bool) int {
	word = strings.TrimSpace(word)
	if word == "" {
		return -1
	}
	first, _ := utf8.DecodeRuneInString(word)
	capital := proper && unicode.IsUpper(first)
	n := utf8.RuneCountInString(word)
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		end := i
		for k := 0; k < n && end < len(text); k++ {
			_, sz := utf8.DecodeRuneInString(text[end:])
			end += sz
		}
		if strings.EqualFold(text[i:end], word) && (!capital || unicode.IsUpper(r)) {
			r0, _ := utf8.DecodeLastRuneInString(text[:i])
			r1, _ := utf8.DecodeRuneInString(text[end:])
			if (i == 0 || !wordRune(r0)) && (end == len(text) || !wordRune(r1)) {
				return i
			}
		}
		i += size
	}
	return -1
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
