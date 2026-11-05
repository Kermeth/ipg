package prompt

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ipg/internal/llm"
)

// The tracker pass reads the latest lines of the story and reports what changed in the app's
// state tables: time, clothes and belongings, mood and regard for the player, and who came or
// went. The model reports deltas; Go owns the state and applies them.

// TrackedChar is one person's tracked state, as the pass sees it and the prompt shows it.
type TrackedChar struct {
	Name      string
	IsPlayer  bool
	Outfit    string
	Inventory []string
	Mood      string
	// Relation and Closeness are how they regard the player (NPCs only).
	Relation  string
	Closeness int
	// Position is where they are in the place and how, or "" when not known.
	Position string
}

// TrackerKinds says which trackers the pass may change.
type TrackerKinds struct {
	Time      bool `json:"time"`
	Wardrobe  bool `json:"wardrobe"`
	Relations bool `json:"relations"`
	Presence  bool `json:"presence"`
	Threads   bool `json:"threads"`
	Positions bool `json:"positions"`
}

// TrackerInput is one tracker pass.
type TrackerInput struct {
	PlayerName string
	Now        string
	// Present is the player first, then everyone present.
	Present []TrackedChar
	// Absent names the cast members who could walk in.
	Absent []string
	// Before is a little context ahead of the new lines; New is what to read.
	Before []Line
	New    []Line
	Kinds  TrackerKinds
	// Threads are the open threads (shown as T1..), Rumours the seeds not heard yet (S1..),
	// and Places the map's place names a new thread may point at.
	Threads []ThreadRef
	Rumours []ThreadRef
	Places  []string
}

// TrackerDelta is what changed. Nil pointers and empty lists mean "unchanged".
type TrackerDelta struct {
	Minutes    int         `json:"minutes"`
	Characters []CharDelta `json:"characters"`
	Arrived    []string    `json:"arrived"`
	Left       []string    `json:"left"`
	Threads    ThreadDelta `json:"threads"`
}

// CharDelta is one person's changes.
type CharDelta struct {
	Name     string   `json:"name"`
	Position *string  `json:"position"`
	Outfit   *string  `json:"outfit"`
	Gained   []string `json:"gained"`
	Lost     []string `json:"lost"`
	Mood     *string  `json:"mood"`
	Relation *string  `json:"relation"`
	// Closeness is a change, -2 to 2.
	Closeness int `json:"closeness"`
}

// Empty reports whether the delta changes nothing.
func (d TrackerDelta) Empty() bool {
	return d.Minutes == 0 && len(d.Characters) == 0 && len(d.Arrived) == 0 && len(d.Left) == 0 && d.Threads.Empty()
}

// Limits on what a pass may write, so one bad answer cannot flood the state.
const (
	TrackerMaxTokens  = 600
	MaxTrackerMinutes = 12 * 60
	MaxOutfit         = 200
	MaxItem           = 60
	MaxMood           = 40
	MaxRelation       = 60
	MaxInventory      = 30
	MaxCloseness      = 10
	MaxPosition       = 80
	// trackerNewLines caps how much a pass reads; older unread lines are skipped.
	TrackerNewLines = 8
)

// BuildTracker assembles the tracker call: messages and a GBNF grammar that pins names to the
// people who can actually appear in each list.
func BuildTracker(in TrackerInput) ([]llm.Message, string) {
	var rules []string
	rules = append(rules, "You keep the state tables of a roleplay. Read the NEW lines and report only what changed in them, as JSON.")
	if in.Kinds.Time {
		rules = append(rules, "- minutes: story time that passed during the new lines. A few lines of talk are 1 to 5 minutes; "+
			"an action takes as long as it would; a stated skip (\"an hour later\", \"the next morning\") counts in full. 0 if nothing suggests time passed.")
	} else {
		rules = append(rules, "- minutes: always 0.")
	}
	charRules := []string{"- characters: one entry per person whose state changed, and nobody else. For each:"}
	if in.Kinds.Positions {
		charRules = append(charRules,
			"  - position: where they are in this place and how (sitting, standing, lying), with whom they are beside, "+
				"in a short phrase (\"on a stool at the bar, beside Odo\"); only if it changed (null otherwise). "+
				"Anyone who arrived, or whose position is unknown and the lines show it, gets one. "+
				"When someone moves away, also rewrite the position of anyone whose position still names them "+
				"(\"across from Aria\" after Aria left the table).")
	} else {
		charRules = append(charRules, "  - position: null.")
	}
	if in.Kinds.Wardrobe {
		charRules = append(charRules,
			"  - outfit: what they wear now, in a short phrase, only if it changed (null otherwise).",
			"  - gained / lost: items they picked up, were given, bought, or used up, gave away, dropped. Short names. Empty lists if none.")
	} else {
		charRules = append(charRules, "  - outfit: null. gained / lost: empty lists.")
	}
	if in.Kinds.Relations {
		charRules = append(charRules,
			"  - mood: their mood now in one to three words, only if it changed (null otherwise).",
			"  - relation: how they now regard "+in.PlayerName+", two to four words, only if it changed (null otherwise; always null for "+in.PlayerName+").",
			"  - closeness: change in warmth toward "+in.PlayerName+" from -2 to 2. Usually 0; only a real shift counts.")
	} else {
		charRules = append(charRules, "  - mood and relation: null. closeness: 0.")
	}
	rules = append(rules, strings.Join(charRules, "\n"))
	if in.Kinds.Presence {
		rules = append(rules,
			"- arrived: people from the cast who were not here and came into the scene in the new lines.",
			"- left: people who were here and went out of this place in the new lines (through a door, "+
				"upstairs, away down the road). Someone across the room, at another table, asleep or "+
				"silent, or simply not mentioned, is still here: never list them.")
	} else {
		rules = append(rules, "- arrived and left: empty lists.")
	}
	nothing := `{"minutes":0,"characters":[],"arrived":[],"left":[]}`
	if in.Kinds.Threads {
		rules = append(rules, threadRules(in))
		nothing = `{"minutes":0,"characters":[],"arrived":[],"left":[],"threads":{"opened":[],"advanced":[],"closed":[],"heard":[]}}`
	}
	rules = append(rules, "Report only what the new lines show. Do not invent changes. If nothing changed, answer "+nothing+".")

	var u strings.Builder
	if in.Now != "" {
		u.WriteString("Time now: " + in.Now + "\n\n")
	}
	u.WriteString("Current state:\n")
	for _, c := range in.Present {
		u.WriteString("- " + stateLine(c, in.PlayerName, true, in.Kinds.Positions) + "\n")
	}
	if len(in.Absent) > 0 {
		u.WriteString("\nCast not in the scene: " + strings.Join(in.Absent, ", ") + "\n")
	}
	if in.Kinds.Threads {
		threadState(&u, in)
	}
	if len(in.Before) > 0 {
		u.WriteString("\nEarlier (already counted):\n")
		writeLines(&u, in.Before)
	}
	u.WriteString("\nNEW lines:\n")
	writeLines(&u, in.New)
	u.WriteString("\nAnswer with the JSON object only.")

	return []llm.Message{
		{Role: llm.RoleSystem, Content: strings.Join(rules, "\n")},
		{Role: llm.RoleUser, Content: u.String()},
	}, trackerGrammar(in)
}

func writeLines(b *strings.Builder, lines []Line) {
	for _, l := range lines {
		name := l.Name
		if name == "" && l.Role == LineNarrator {
			name = NarratorName
		}
		if name != "" {
			b.WriteString(name + ": ")
		}
		b.WriteString(strings.TrimSpace(l.Content) + "\n\n")
	}
}

// trackerGrammar fixes the key order and limits names to who can be in each list. Servers
// that cannot parse it drop it silently, so ParseTracker validates everything again.
func trackerGrammar(in TrackerInput) string {
	alt := func(names []string) string {
		if len(names) == 0 {
			return ""
		}
		lits := make([]string, len(names))
		for i, n := range names {
			lits[i] = gbnfLiteral(`"` + jsonEscape(n) + `"`)
		}
		return strings.Join(lits, " | ")
	}
	list := func(rule string, names []string) string {
		if len(names) == 0 {
			return rule + ` ::= "[" ws "]"`
		}
		return fmt.Sprintf(`%s ::= "[" ws ( %sname ( "," ws %sname )* )? ws "]"`+"\n"+`%sname ::= %s`,
			rule, rule, rule, rule, alt(names))
	}
	var present, npcs []string
	for _, c := range in.Present {
		present = append(present, c.Name)
		if !c.IsPlayer {
			npcs = append(npcs, c.Name)
		}
	}
	// Someone who arrives in the new lines may have their state set in the same pass.
	people := present
	if in.Kinds.Presence {
		people = append(slices.Clone(present), in.Absent...)
	}
	char := `char ::= "{" ws "\"name\":" ws pname "," ws "\"position\":" ws strnull "," ws "\"outfit\":" ws strnull "," ws "\"gained\":" ws strs "," ws "\"lost\":" ws strs "," ws "\"mood\":" ws strnull "," ws "\"relation\":" ws strnull "," ws "\"closeness\":" ws close ws "}"`
	chars := `chars ::= "[" ws ( char ( "," ws char )* )? ws "]"`
	if len(people) == 0 {
		chars = `chars ::= "[" ws "]"`
	}
	root := `root ::= "{" ws "\"minutes\":" ws num "," ws "\"characters\":" ws chars "," ws "\"arrived\":" ws arrived "," ws "\"left\":" ws left ws "}"`
	var extra []string
	if in.Kinds.Threads {
		root = `root ::= "{" ws "\"minutes\":" ws num "," ws "\"characters\":" ws chars "," ws "\"arrived\":" ws arrived "," ws "\"left\":" ws left "," ws "\"threads\":" ws threads ws "}"`
		extra = threadGrammar(in)
	}
	return strings.Join(append([]string{
		root,
		chars,
		char,
		`pname ::= ` + orNever(alt(people)),
		list("arrived", in.Absent),
		list("left", npcs),
		`strs ::= "[" ws ( str ( "," ws str )* )? ws "]"`,
		`strnull ::= str | "null"`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`num ::= [0-9] [0-9]? [0-9]? [0-9]?`,
		`close ::= "-2" | "-1" | "0" | "1" | "2"`,
		`ws ::= [ \t\n]*`,
	}, extra...), "\n")
}

func orNever(alt string) string {
	if alt == "" {
		return `"\"\""`
	}
	return alt
}

func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return strings.Trim(string(b), `"`)
}

// ErrNoTrackerAnswer means the answer held no usable JSON object.
var ErrNoTrackerAnswer = errors.New("no usable tracker answer")

// ParseTracker reads the answer as untrusted text and returns a delta that only names people
// who can be in each list, with every value trimmed and clamped. Disabled kinds are dropped.
func ParseTracker(answer string, in TrackerInput) (TrackerDelta, error) {
	s := strings.TrimSpace(answer)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	i := strings.Index(s, "{")
	if i < 0 {
		return TrackerDelta{}, ErrNoTrackerAnswer
	}
	s = s[i:]
	var raw TrackerDelta
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		if j := strings.LastIndex(s, "}"); j >= 0 && json.Unmarshal([]byte(s[:j+1]), &raw) == nil {
			err = nil
		} else if json.Unmarshal([]byte(llm.CloseJSON(s)), &raw) == nil {
			err = nil
		}
		if err != nil {
			return TrackerDelta{}, ErrNoTrackerAnswer
		}
	}

	present := map[string]TrackedChar{}
	for _, c := range in.Present {
		present[strings.ToLower(c.Name)] = c
	}
	absent := map[string]string{}
	for _, n := range in.Absent {
		absent[strings.ToLower(n)] = n
	}

	var d TrackerDelta
	if in.Kinds.Time {
		d.Minutes = min(max(raw.Minutes, 0), MaxTrackerMinutes)
	}
	if in.Kinds.Presence {
		for _, n := range raw.Arrived {
			if name, ok := absent[strings.ToLower(strings.TrimSpace(n))]; ok && !slices.Contains(d.Arrived, name) {
				d.Arrived = append(d.Arrived, name)
			}
		}
		for _, n := range raw.Left {
			if c, ok := present[strings.ToLower(strings.TrimSpace(n))]; ok && !c.IsPlayer && !slices.Contains(d.Left, c.Name) {
				d.Left = append(d.Left, c.Name)
			}
		}
	}
	seen := map[string]bool{}
	for _, c := range raw.Characters {
		key := strings.ToLower(strings.TrimSpace(c.Name))
		who, ok := present[key]
		if !ok {
			// Someone who arrived in this delta counts as here.
			if name, came := absent[key]; came && slices.Contains(d.Arrived, name) {
				who, ok = TrackedChar{Name: name}, true
			}
		}
		if !ok || seen[who.Name] {
			continue
		}
		seen[who.Name] = true
		out := CharDelta{Name: who.Name}
		if in.Kinds.Positions {
			out.Position = clip(c.Position, MaxPosition)
		}
		if in.Kinds.Wardrobe {
			out.Outfit = clip(c.Outfit, MaxOutfit)
			out.Gained = items(c.Gained)
			out.Lost = items(c.Lost)
		}
		if in.Kinds.Relations {
			out.Mood = clip(c.Mood, MaxMood)
			if !who.IsPlayer {
				out.Relation = clip(c.Relation, MaxRelation)
				out.Closeness = min(max(c.Closeness, -2), 2)
			}
		}
		if out.Position != nil || out.Outfit != nil || len(out.Gained) > 0 || len(out.Lost) > 0 || out.Mood != nil || out.Relation != nil || out.Closeness != 0 {
			d.Characters = append(d.Characters, out)
		}
	}
	if in.Kinds.Threads {
		d.Threads = parseThreads(raw.Threads, in)
	}
	return d, nil
}

// clip trims a changed value; a blank one, or one that only says "null", is no change.
func clip(p *string, n int) *string {
	if p == nil {
		return nil
	}
	s := strings.Join(strings.Fields(*p), " ")
	switch strings.ToLower(strings.Trim(s, ".")) {
	case "", "null", "none", "unchanged", "same", "n/a":
		return nil
	}
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return &s
}

func items(in []string) []string {
	var out []string
	for _, it := range in {
		if p := clip(&it, MaxItem); p != nil && !containsFold(out, *p) {
			out = append(out, *p)
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// ApplyItems returns an inventory with items gained and lost. A lost item matches
// case-insensitively, or as the first item containing it ("the key" takes "iron key").
func ApplyItems(inv, gained, lost []string) []string {
	out := append([]string(nil), inv...)
	for _, l := range lost {
		idx := -1
		for i, it := range out {
			if strings.EqualFold(it, l) {
				idx = i
				break
			}
		}
		if idx < 0 {
			ll := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(l), "the "), "a "))
			for i, it := range out {
				if strings.Contains(strings.ToLower(it), ll) {
					idx = i
					break
				}
			}
		}
		if idx >= 0 {
			out = append(out[:idx], out[idx+1:]...)
		}
	}
	for _, g := range gained {
		if !containsFold(out, g) {
			out = append(out, g)
		}
	}
	if len(out) > MaxInventory {
		out = out[len(out)-MaxInventory:]
	}
	return out
}

// TrackerBlock renders the tracked state of everyone present for the story prompt, one line
// each, skipping people with nothing tracked.
func TrackerBlock(chars []TrackedChar, playerName string) string {
	var lines []string
	for _, c := range chars {
		if l := stateLine(c, playerName, false, false); l != c.Name {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

// stateLine describes one person's state. full also says "nothing tracked" parts, for the
// tracker pass, so the model knows what it is starting from. pos adds the position, which
// the story prompt carries elsewhere (see Input.Positions).
func stateLine(c TrackedChar, player string, full, pos bool) string {
	var parts []string
	if pos {
		if c.Position != "" {
			parts = append(parts, "at: "+c.Position)
		} else if full {
			parts = append(parts, "at: unknown")
		}
	}
	if c.Mood != "" {
		parts = append(parts, "mood: "+c.Mood)
	}
	if !c.IsPlayer && (c.Relation != "" || c.Closeness != 0) {
		rel := "toward " + player + ": "
		if c.Relation != "" {
			rel += c.Relation
		} else {
			rel += "no set view"
		}
		if c.Closeness != 0 {
			rel += fmt.Sprintf(" (closeness %+d/%d)", c.Closeness, MaxCloseness)
		}
		parts = append(parts, rel)
	}
	if c.Outfit != "" {
		parts = append(parts, "wearing: "+c.Outfit)
	} else if full {
		parts = append(parts, "wearing: unknown")
	}
	if len(c.Inventory) > 0 {
		inv := c.Inventory
		more := ""
		if len(inv) > 12 {
			more = fmt.Sprintf(" and %d more", len(inv)-12)
			inv = inv[len(inv)-12:]
		}
		parts = append(parts, "carrying: "+strings.Join(inv, ", ")+more)
	} else if full {
		parts = append(parts, "carrying: nothing noted")
	}
	name := c.Name
	if c.IsPlayer && full {
		name += " (the user's character)"
	}
	if len(parts) == 0 {
		return name
	}
	return name + " — " + strings.Join(parts, "; ")
}
