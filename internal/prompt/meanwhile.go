package prompt

import (
	"encoding/json"
	"strings"

	"ipg/internal/llm"
)

// The meanwhile pass: once per scene change, one short call says what the characters away
// from the player did in the meantime. The answer becomes events witnessed only by them, and
// moves between places. This is the whole off-screen world: one call, never one per character.

// Offstage is one character away from the player.
type Offstage struct {
	Name        string
	Description string
	Where       string // a place name, or "" when the map does not say
	// Recent are their latest witnessed events, oldest first.
	Recent []string
}

// MeanwhileInput is one meanwhile pass.
type MeanwhileInput struct {
	WorldName        string
	WorldDescription string
	WorldRules       string `json:",omitempty"`
	PlayerName       string
	PlayerWhere      string
	Now              string
	// Elapsed is how much story time passed since the last pass, in words, or "".
	Elapsed    string
	Characters []Offstage
	// Goal is one absent character's current private want. Only a solo pass
	// may use it. Excluded names are for validation only, never prompt text.
	Goal     string   `json:",omitempty"`
	Excluded []string `json:",omitempty"`
	// Shared contains only facts witnessed by every possible reader.
	Shared []string `json:",omitempty"`
	// Social follows up one shared incident with two co-located participants.
	// The model names who caused it, and only the other one may act.
	Social bool `json:",omitempty"`
	// Places are where characters may move to (the player's place excluded).
	Places []string
	// Rumour asks for one rumour that could reach the player: a story seed. Threads are the
	// open threads it must not repeat; RumourPlaces are every place it may point at.
	Rumour       bool
	Threads      []string
	RumourPlaces []string
	// Shape adds the answer's exact shape to the prompt, for servers that do not enforce the
	// grammar (anything but KoboldCpp; see TrackerInput.Shape).
	Shape bool
}

// MeanwhileEvent is something that happened off-screen.
type MeanwhileEvent struct {
	Text       string   `json:"text"`
	Characters []string `json:"characters"`
	Witnesses  []string `json:"witnesses"`
	Importance int      `json:"importance"`
	Persist    bool     `json:"persist"`
}

// Move is a character going somewhere.
type Move struct {
	Name string `json:"name"`
	To   string `json:"to"`
}

// Meanwhile is the whole answer.
type Meanwhile struct {
	Events []MeanwhileEvent `json:"events"`
	Moves  []Move           `json:"moves"`
	Rumour *NewThread       `json:"rumour"`
}

// Limits on one pass.
const (
	MeanwhileMaxTokens = 700
	MaxMeanwhileEvents = 4
	MaxMeanwhileMoves  = 3
	MaxOffstage        = 5
)

// Focused requests describe a single step and cannot move people or seed rumours.
func (in MeanwhileInput) Focused() bool { return in.Goal != "" || in.Social }

// MaxTokens bounds a single request.
func (in MeanwhileInput) MaxTokens() int {
	if in.Focused() {
		return 240
	}
	return MeanwhileMaxTokens
}

// Limit the possible audience before building a request and again when
// accepting the answer. A malformed private pass can only stand still.
func (in MeanwhileInput) scoped() MeanwhileInput {
	if !in.Focused() {
		return in
	}
	in.Rumour, in.Threads, in.RumourPlaces = false, nil, nil
	in.Places, in.PlayerWhere = nil, ""
	ok := len(in.Characters) == 1
	if in.Social {
		people := in.Characters
		ok = in.Goal == "" && len(in.Shared) == 1 && len(people) == 2 &&
			people[0].Where != "" && people[0].Where == people[1].Where &&
			!strings.EqualFold(people[0].Name, people[1].Name) &&
			len(people[0].Recent) == 0 && len(people[1].Recent) == 0
	}
	if !ok {
		in.Goal, in.Social, in.Characters, in.Shared = "", false, nil, nil
	}
	return in
}

// company words the ordinary pass's rule about people meeting. permits drops
// an event shared by people whose known places differ, so the model is not
// asked for one that could never be kept.
func (in MeanwhileInput) company() (together, apart string) {
	at, most := map[string]int{}, 0
	for _, c := range in.Characters {
		if c.Where != "" {
			at[c.Where]++
			most = max(most, at[c.Where])
		}
	}
	switch {
	case len(in.Characters) < 2:
		return "", ""
	case most == len(in.Characters):
		return "conversations among themselves, ", ""
	case most > 1:
		return "conversations between people at the same place, ", " Only people listed at the same place can share an event."
	}
	return "", " They are apart, so each event involves and names only one of them."
}

// BuildMeanwhile assembles the call and its grammar.
func BuildMeanwhile(in MeanwhileInput) ([]llm.Message, string) {
	in = in.scoped()
	texts := append([]string{in.Goal}, in.Shared...)
	for _, c := range in.Characters {
		texts = append(texts, c.Description)
		texts = append(texts, c.Recent...)
	}
	lang := StoryLanguage(append(texts, in.WorldDescription)...)
	together, apart := in.company()
	rules := []string{
		"You run the world off-screen in a roleplay while " + in.PlayerName + " is elsewhere. Say what the characters below did in the meantime, as JSON.",
		"Keep it small and plausible: errands, work, " + together + "plans moving forward, consequences of what they recently saw. " +
			"Stay true to who they are and to what they know. Nothing involves " + in.PlayerName + " directly; they are not there." + apart,
		"- events: 0 to 4. text: one or two sentences, past tense, third person, with names. characters: who is involved. " +
			"witnesses: which of the listed characters saw it happen (at least the ones who did it). importance: 1 to 10. persist: true if it will matter for a long time.",
		"- moves: characters who went somewhere else, to one of the listed places. Empty if nobody moved.",
		"Write the events and the rumour " + inLanguage(lang, "in the language their recent events are written in") +
			". Names and places stay exactly as written.",
	}
	if in.Goal != "" {
		name := in.Characters[0].Name
		rules = []string{
			"Write one small off-screen development by " + name + " alone, in the current place. Return JSON.",
			"First check whether real progress is possible alone. If the next step depends on another person's decision, permission or presence, return {\"events\":[],\"moves\":[]}. Leave out busywork and waiting.",
			"Choose one feasible action whose effect directly advances this specific goal. Consider what the character is trying to enable or prevent. Use the established facts and available materials. Cover the elapsed time and name the visible result. Keep the final outcome open.",
			"Describe only what " + name + " did. Skip mere preparation, thoughts, travel, new possessions, injuries, other people's actions and contact with " + in.PlayerName + ".",
			"events: one short sentence in past tense, third person, naming " + name + ", " + inLanguage(lang, "in the language of the recent events") + ". Only " + name + " in characters and witnesses. importance: 1 to 5. persist: false. moves: empty.",
			"Skip repeated or impossible steps. If there is no useful step, return {\"events\":[],\"moves\":[]}.",
		}
	}
	if in.Social {
		first, second := in.Characters[0].Name, in.Characters[1].Name
		rules = []string{
			"Write what happened next between " + first + " and " + second + " at their shared location, after the earlier incident and before now: one action by one of them toward the other. Return JSON.",
			"The incident is over and both already remember it. Never retell, summarise or rephrase it, and never repeat its discovery, confession or apology.",
			"cause: whose behaviour in the incident changed the trust between them. trust: \"hurt\" if that person let the other down, \"grew\" if they did right by the other. Decide both before writing the event.",
			"The one who acts is always the other person, never the cause. Start the sentence with their name. If trust was hurt, they now limit, check or refuse something the cause used to do freely. If trust grew, they give the cause more freedom, credit or help than before.",
			"Make the action concrete and tied to this incident. A reader who sees only your sentence should be able to tell whether trust grew or was hurt. Do not just leave or hand over an object. Keep the matter open.",
			"Use only these two people. No travel, dialogue, secret thoughts, irreversible outcomes, new promises, injuries, transfers of property or contact with " + in.PlayerName + ".",
			"events: one short sentence in past tense, third person, naming both people, " + inLanguage(lang, "in the language of the incident") + ". List both as characters and witnesses. importance: 1 to 5. persist: false. moves: empty.",
			"If nothing new would plausibly happen, leave events empty.",
		}
	}
	if len(in.Characters) == 0 {
		rules[0] = "You run the world off-screen in a roleplay while " + in.PlayerName + " is elsewhere. Nobody from the cast is away, so events and moves stay empty."
	}
	if in.Rumour {
		rules = append(rules,
			"- rumour: one piece of gossip, news or a strange sign that could reach "+in.PlayerName+" soon: a hook for a new story thread. "+
				"Ground it in the world and in what happened off-screen; it may be true, half true or false. "+
				"text: one short line that says what kind it is, like \"Rumour: a monster stalks the lake shore\". "+
				"place: one of the listed places it concerns, or \"\". It must not repeat an open thread.",
			"If too little time passed for anything to happen, events and moves may be empty, but always give a rumour.")
	} else if !in.Focused() {
		rules = append(rules, "If too little time passed for anything to happen, answer {\"events\":[],\"moves\":[]}.")
	}
	if in.Shape {
		rules = append(rules, meanwhileShape(in))
	}
	system := strings.Join(rules, "\n")

	var u strings.Builder
	if in.WorldName != "" {
		u.WriteString("World: " + in.WorldName)
		if in.WorldDescription != "" {
			u.WriteString(": " + strings.TrimSpace(in.WorldDescription))
		}
		u.WriteString("\n")
	}
	u.WriteString(rulesFacts(in.WorldRules))
	if in.Now != "" {
		u.WriteString("Now: " + in.Now + "\n")
	}
	if in.Elapsed != "" {
		u.WriteString("Time since the last update: " + in.Elapsed + "\n")
	}
	where := in.PlayerWhere
	if where == "" {
		where = "somewhere else"
	}
	u.WriteString(in.PlayerName + " is at " + where + " (not involved).\n\nCharacters elsewhere:\n")
	for _, c := range in.Characters {
		line := "- " + c.Name
		if c.Where != "" {
			line += " (at " + c.Where + ")"
		}
		if d := firstSentence(c.Description); d != "" {
			line += ": " + d
		}
		u.WriteString(line + "\n")
		for _, r := range c.Recent {
			u.WriteString("    recently: " + r + "\n")
		}
	}
	if in.Social {
		u.WriteString("\nThe earlier incident (both remember it; do not retell it):\n")
		u.WriteString("- " + in.Shared[0] + "\n")
	} else if len(in.Shared) > 0 {
		u.WriteString("\nWhat everyone here witnessed:\n")
		for _, fact := range in.Shared {
			u.WriteString("- " + fact + "\n")
		}
	}
	if in.Goal != "" {
		u.WriteString("\nPrivate goal of " + in.Characters[0].Name + ": " + in.Goal + "\n")
	}
	if len(in.Places) > 0 && len(in.Characters) > 0 {
		u.WriteString("\nPlaces they can go: " + strings.Join(in.Places, ", ") + "\n")
	}
	if in.Rumour {
		if len(in.RumourPlaces) > 0 {
			u.WriteString("\nPlaces a rumour may concern: " + strings.Join(in.RumourPlaces, ", ") + "\n")
		}
		if len(in.Characters) == 0 && len(in.Threads) > 0 {
			u.WriteString("\nOpen threads " + in.PlayerName + " already knows (do not repeat them):\n")
			for _, t := range in.Threads {
				u.WriteString("- " + t + "\n")
			}
		}
	}
	u.WriteString("\nAnswer with the JSON object only." + languageReminder(lang))
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, meanwhileGrammar(in)
}

// meanwhileShape spells out what the grammar enforces, for servers that do not enforce it
// (see MeanwhileInput.Shape), with a listed name and place as placeholders.
func meanwhileShape(in MeanwhileInput) string {
	name := "..."
	if len(in.Characters) > 0 {
		name = jsonEscape(in.Characters[0].Name)
		if in.Social {
			name += `", "` + jsonEscape(in.Characters[1].Name)
		}
	}
	move := ""
	if len(in.Places) > 0 && len(in.Characters) > 0 {
		move = `{"name": "` + name + `", "to": "` + jsonEscape(in.Places[0]) + `"}`
	}
	shape := `{"events": [{"text": "...", "characters": ["` + name + `"], "witnesses": ["` + name + `"], "importance": 5, "persist": false}], "moves": [` + move + `]`
	if in.Rumour {
		shape += `, "rumour": {"text": "...", "place": ""}`
	}
	shape += `}`
	if in.Social {
		shape = `{"cause": "` + jsonEscape(in.Characters[1].Name) + `", "trust": "hurt", ` + strings.Replace(shape[1:], `"text": "..."`, `"text": "`+jsonEscape(in.Characters[0].Name)+` ..."`, 1)
	}
	return "Answer with one JSON object of exactly this shape, the same keys in the same order (the values here are only placeholders):\n" +
		shape + "\n- moves is a list of objects, one per person who moved, never an object keyed by name. " +
		"importance is a plain whole number; persist is true or false without quotes."
}

func meanwhileGrammar(in MeanwhileInput) string {
	lits := func(names []string) string {
		out := make([]string, len(names))
		for i, n := range names {
			out[i] = gbnfLiteral(`"` + jsonEscape(n) + `"`)
		}
		return strings.Join(out, " | ")
	}
	var names []string
	for _, c := range in.Characters {
		names = append(names, c.Name)
	}
	moves := `moves ::= "[" ws "]"`
	if len(in.Places) > 0 && len(names) > 0 {
		moves = `moves ::= "[" ws ( move ( "," ws move )* )? ws "]"` + "\n" +
			`move ::= "{" ws "\"name\":" ws cname "," ws "\"to\":" ws place ws "}"` + "\n" +
			`place ::= ` + lits(in.Places)
	}
	root := `root ::= "{" ws "\"events\":" ws events "," ws "\"moves\":" ws moves ws "}"`
	events := `events ::= "[" ws ( event ( "," ws event )* )? ws "]"`
	if len(names) == 0 {
		events = `events ::= "[" ws "]"`
	}
	if in.Focused() {
		events = `events ::= "[" ws event? ws "]"`
	}
	var extra []string
	if in.Rumour {
		root = `root ::= "{" ws "\"events\":" ws events "," ws "\"moves\":" ws moves "," ws "\"rumour\":" ws rumour ws "}"`
		places := []string{gbnfLiteral(`""`)}
		for _, p := range in.RumourPlaces {
			places = append(places, gbnfLiteral(`"`+jsonEscape(p)+`"`))
		}
		extra = []string{
			`rumour ::= "{" ws "\"text\":" ws str "," ws "\"place\":" ws rplace ws "}"`,
			`rplace ::= ` + strings.Join(places, " | "),
		}
	}
	event := `event ::= "{" ws "\"text\":" ws str "," ws "\"characters\":" ws strs "," ws "\"witnesses\":" ws cnames "," ws "\"importance\":" ws imp "," ws "\"persist\":" ws bool ws "}"`
	cnames := `cnames ::= "[" ws ( cname ( "," ws cname )* )? ws "]"`
	if in.Social {
		event = strings.Replace(event, "strs", "cnames", 1)
		// The judgement comes first so that the action follows from it. The
		// sentence then has to open with whoever did not cause the incident.
		root = `root ::= "{" ws "\"cause\":" ws ( afirst | asecond ) "," ws "\"moves\":" ws moves ws "}"`
		tail := strings.TrimPrefix(event, `event ::= "{" ws "\"text\":" ws str`)
		rule := func(name, cause, actor string) string {
			return name + ` ::= ` + lits([]string{cause}) + ` "," ws trust "," ws "\"events\":" ws "[" ws ( "{" ws "\"text\":" ws ` +
				gbnfLiteral(`"`+jsonEscape(actor)) + ` strend` + tail + ` )? ws "]"`
		}
		event = strings.Join([]string{
			rule("afirst", names[1], names[0]),
			rule("asecond", names[0], names[1]),
			`trust ::= "\"trust\":" ws ( "\"hurt\"" | "\"grew\"" )`,
			`strend ::= ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		}, "\n")
		events = ""
		cnames = `cnames ::= "[" ws ` + lits(names[:1]) + ` ws "," ws ` + lits(names[1:]) + ` ws "]"`
	}
	if events != "" {
		event = events + "\n" + event
	}
	return strings.Join(append([]string{
		root,
		event,
		cnames,
		`cname ::= ` + orNever(lits(names)),
		moves,
		`imp ::= "10" | [1-9]`,
		`bool ::= "true" | "false"`,
		`strs ::= "[" ws ( str ( "," ws str )* )? ws "]"`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`,
	}, extra...), "\n")
}

// ParseMeanwhile reads the answer as untrusted text. Witnesses are kept only when they are
// listed characters, and always include the listed characters it involves or names; an event
// with none is dropped. Moves must name a listed character and a listed place.
func ParseMeanwhile(answer string, in MeanwhileInput) (Meanwhile, error) {
	in = in.scoped()
	s := strings.TrimSpace(answer)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	i := strings.Index(s, "{")
	if i < 0 {
		return Meanwhile{}, ErrNoTrackerAnswer
	}
	s = s[i:]
	// Lenient types (see loose.go): off KoboldCpp, Gemma 4 wrote moves as {"Odo": "Harbour"}
	// and a strict decode lost every event with them. Each event decodes on its own.
	var raw struct {
		Events []json.RawMessage `json:"events"`
		Moves  looseMoves        `json:"moves"`
		Rumour looseThread       `json:"rumour"`
		Cause  looseText         `json:"cause"`
	}
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		if j := strings.LastIndex(s, "}"); j >= 0 && json.Unmarshal([]byte(s[:j+1]), &raw) == nil {
			err = nil
		} else if json.Unmarshal([]byte(llm.CloseJSON(s)), &raw) == nil {
			err = nil
		}
		if err != nil {
			return Meanwhile{}, ErrNoTrackerAnswer
		}
	}
	chars := map[string]string{}
	for _, c := range in.Characters {
		chars[strings.ToLower(c.Name)] = c.Name
	}
	places := map[string]string{}
	for _, p := range in.Places {
		places[strings.ToLower(p)] = p
	}
	var out Meanwhile
	for _, item := range raw.Events {
		var e struct {
			Text       looseText    `json:"text"`
			Characters looseStrings `json:"characters"`
			Witnesses  looseStrings `json:"witnesses"`
			Importance looseInt     `json:"importance"`
			Persist    looseBool    `json:"persist"`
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
		ev := MeanwhileEvent{Text: text, Characters: cleanList(e.Characters, 8, MaxItem), Importance: min(max(int(e.Importance), 1), 10), Persist: bool(e.Persist)}
		pick := func(names []string) {
			for _, n := range names {
				if name, ok := chars[strings.ToLower(strings.TrimSpace(n))]; ok && !containsFold(ev.Witnesses, name) {
					ev.Witnesses = append(ev.Witnesses, name)
				}
			}
		}
		pick(e.Witnesses)
		// Whoever the event is about saw it, whatever the model listed.
		pick(e.Characters)
		for _, c := range in.Characters {
			if namedIn(text, c.Name) {
				pick([]string{c.Name})
			}
		}
		if len(ev.Witnesses) == 0 || !in.permits(ev, e.Characters, e.Witnesses) {
			continue
		}
		if in.Focused() {
			if in.Social && !in.othersMove(text, string(raw.Cause)) {
				continue
			}
			// A social follow-up that retells its incident adds nothing new.
			if SimilarThread(text, in.Shared) || containsFold(in.Characters[0].Recent, text) || strings.EqualFold(text, in.Goal) {
				continue
			}
			ev.Characters, ev.Witnesses = nil, nil
			for _, c := range in.Characters {
				ev.Characters = append(ev.Characters, c.Name)
				ev.Witnesses = append(ev.Witnesses, c.Name)
			}
			ev.Importance, ev.Persist = min(ev.Importance, 5), false
			out.Events = append(out.Events, ev)
			break
		}
		out.Events = append(out.Events, ev)
		if len(out.Events) == MaxMeanwhileEvents {
			break
		}
	}
	moved := map[string]bool{}
	for _, m := range raw.Moves {
		name, ok := chars[strings.ToLower(strings.TrimSpace(m.Name))]
		place, ok2 := places[strings.ToLower(strings.TrimSpace(m.To))]
		if !ok || !ok2 || moved[name] {
			continue
		}
		moved[name] = true
		out.Moves = append(out.Moves, Move{Name: name, To: place})
		if len(out.Moves) == MaxMeanwhileMoves {
			break
		}
	}
	if in.Rumour && raw.Rumour.Set {
		if text := clip(&raw.Rumour.Text, MaxThreadText); text != nil && !SimilarThread(*text, in.Threads) {
			out.Rumour = &NewThread{Text: *text, Place: pickPlace(raw.Rumour.Place, in.RumourPlaces)}
		}
	}
	return out, nil
}

// othersMove reports whether the person a social follow-up names first is not
// the one who caused the incident. The culprit, asked to act, behaved as if
// trust had grown. With no usable cause the world stands still instead.
func (in MeanwhileInput) othersMove(text, cause string) bool {
	a, b := in.Characters[0].Name, in.Characters[1].Name
	actor := a
	if wordIndex(text, b, true) < wordIndex(text, a, true) {
		actor = b
	}
	cause = strings.TrimSpace(cause)
	return (strings.EqualFold(cause, a) || strings.EqualFold(cause, b)) && !strings.EqualFold(cause, actor)
}

// permits rejects attempts to act for the player, a present character or
// another absent character outside this pass. Name checks cannot establish
// the meaning of free prose.
func (in MeanwhileInput) permits(e MeanwhileEvent, actors, witnesses []string) bool {
	for _, name := range in.Excluded {
		if namedIn(e.Text, name) || containsFold(actors, name) || containsFold(witnesses, name) {
			return false
		}
	}
	// A general pass may list people at different places. Never join
	// their memories based on a mention, even if they move later.
	if len(e.Witnesses) > 1 {
		place := ""
		for _, c := range in.Characters {
			if !containsFold(e.Witnesses, c.Name) {
				continue
			}
			if c.Where == "" || (place != "" && c.Where != place) {
				return false
			}
			place = c.Where
		}
	}
	if !in.Focused() {
		return true
	}
	if namedIn(e.Text, in.PlayerName) {
		return false
	}
	for _, c := range in.Characters {
		if !namedIn(e.Text, c.Name) {
			return false
		}
		if in.Social && (!containsFold(actors, c.Name) || !containsFold(witnesses, c.Name)) {
			return false
		}
	}
	for _, names := range [][]string{actors, witnesses} {
		for _, name := range names {
			if !containsFold(e.Witnesses, strings.TrimSpace(name)) {
				return false
			}
		}
	}
	return true
}
