package prompt

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"ipg/internal/llm"
)

// The tracker pass reads the latest lines of the story and reports what changed in the app's
// state tables: time, clothes and belongings, mood and regard for the player, and who came or
// went. The model reports deltas; Go owns the state and applies them.

// TrackedChar is one person's tracked state, as the pass sees it and the prompt shows it.
type TrackedChar struct {
	Name     string
	IsPlayer bool
	Outfit   string
	// Garments are what they wear piece by piece (only those that show in this scene); when
	// there are any, they say more than Outfit and are shown instead.
	Garments  []Garment
	Inventory []string
	Mood      string
	// Relation and Closeness are how they regard the player (NPCs only).
	Relation  string
	Closeness int
	// Position is where they are in the place and how, or "" when not known.
	Position string
	// Spot is which named part of the place they are in, or "".
	Spot string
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

// PersonAt is somebody and the place they are at.
type PersonAt struct{ Name, Place string }

// TrackerInput is one tracker pass.
type TrackerInput struct {
	PlayerName string
	Now        string
	// Present is the player first, then everyone present.
	Present []TrackedChar
	// Absent names the cast members who could walk in.
	Absent []string
	// NextDoor is where those of the absent are who are in another room of the same house (or
	// anything else holding both places): they can be seen and heard from here without coming in.
	NextDoor []PersonAt `json:",omitempty"`
	// Before is a little context ahead of the new lines; New is what to read.
	Before []Line
	New    []Line
	Kinds  TrackerKinds
	// Threads are the open threads (shown as T1..), Rumours the seeds not heard yet (S1..),
	// and Places the map's place names a new thread may point at.
	Threads []ThreadRef
	Rumours []ThreadRef
	Places  []string
	// Place is the scene's place on the map ("" for none: no spots then) and Spots its named
	// parts so far.
	Place string
	Spots []string
	// OtherPlaces are the map's other places. None of them is ever a new spot here: after a
	// journey whose arrival a small model wrote as if still at the old place, the pass made
	// "hollin marsh" a part of the tavern.
	OtherPlaces []string `json:",omitempty"`
	// Shape adds the answer's exact shape to the prompt, for servers that do not enforce the
	// grammar (anything but KoboldCpp): there the keys are known only from the prompt, and a
	// hosted model left to guess wrote each person's changes without their name.
	Shape bool
}

// spotsOn reports whether the pass keeps spots: positions are on and the scene has a place.
func (in TrackerInput) spotsOn() bool { return in.Kinds.Positions && in.Place != "" }

// TrackerDelta is what changed. Nil pointers and empty lists mean "unchanged".
type TrackerDelta struct {
	Minutes    int         `json:"minutes"`
	Characters []CharDelta `json:"characters"`
	Arrived    []string    `json:"arrived"`
	Left       []string    `json:"left"`
	Threads    ThreadDelta `json:"threads"`
	// NewSpots are parts of the place the lines showed that it did not have yet.
	NewSpots []string `json:"newSpots"`
}

// CharDelta is one person's changes.
type CharDelta struct {
	Name     string  `json:"name"`
	Spot     *string `json:"spot"`
	Position *string `json:"position"`
	// Outfit is a whole new outfit in a phrase, read from older answers; the pass now asks
	// for Clothes, the garments that changed.
	Outfit   *string  `json:"outfit,omitempty"`
	Clothes  Clothes  `json:"clothes"`
	Gained   []string `json:"gained"`
	Lost     []string `json:"lost"`
	Mood     *string  `json:"mood"`
	Relation *string  `json:"relation"`
	// Closeness is a change, -2 to 2.
	Closeness int `json:"closeness"`
}

// Empty reports whether there is anything to apply for this character.
func (d CharDelta) Empty() bool {
	return d.Spot == nil && d.Position == nil && d.Outfit == nil && len(d.Clothes) == 0 &&
		len(d.Gained) == 0 && len(d.Lost) == 0 && d.Mood == nil && d.Relation == nil && d.Closeness == 0
}

// Empty reports whether the delta changes nothing.
func (d TrackerDelta) Empty() bool {
	return d.Minutes == 0 && len(d.Characters) == 0 && len(d.Arrived) == 0 && len(d.Left) == 0 && d.Threads.Empty() && len(d.NewSpots) == 0
}

// Limits on what a pass may write, so one bad answer cannot flood the state.
const (
	TrackerMaxTokens  = 600
	MaxTrackerMinutes = 12 * 60
	// MinTrackerMinutesPerLine is the least time a new line takes, whatever the pass answers.
	MinTrackerMinutesPerLine = 1
	MaxOutfit                = 200
	MaxItem                  = 60
	MaxMood                  = 40
	MaxRelation              = 60
	MaxInventory             = 30
	MaxCloseness             = 10
	MaxPosition              = 80
	// MaxSpots caps a place's named parts, MaxSpot one name, and a pass adds at most
	// MaxNewSpots of them.
	MaxSpots    = 10
	MaxSpot     = 30
	MaxNewSpots = 2
	// trackerNewLines caps how much a pass reads; older unread lines are skipped.
	TrackerNewLines = 8
)

// languageRule keeps the tracker's words in the story's own language. Names are left as the
// story spells them, so Go can still match them.
func languageRule(lang string) string {
	return "Write every text value (moods, regard, outfits, positions, spots, items, threads) " +
		inLanguage(lang, "in the language the new lines are written in") + ". Names stay exactly as written."
}

// BuildTracker assembles the tracker call: messages and a GBNF grammar that pins names to the
// people who can actually appear in each list.
func BuildTracker(in TrackerInput) ([]llm.Message, string) {
	lang := StoryLanguage(lineTexts(in.New)...)
	var rules []string
	rules = append(rules, "You keep the state tables of a roleplay. Read the NEW lines and report only what changed in them, as JSON.",
		// The values ride back into every story prompt and onto the screen: an English mood
		// in a Spanish story pulls the replies toward English.
		languageRule(lang))
	if in.Kinds.Time {
		rules = append(rules, "- minutes: story time that passed during the new lines. A few lines of talk are 1 to 5 minutes; "+
			"an action takes as long as it would; a stated skip (\"an hour later\", \"the next morning\") counts in full. 0 if nothing suggests time passed.")
	} else {
		rules = append(rules, "- minutes: always 0.")
	}
	// Presence comes before the people, in the rules and in the answer: the model settles who is
	// here first, and a newcomer then gets their state. Asked after, small models describe a
	// newcomer in full and leave arrived empty.
	if in.Kinds.Presence {
		rules = append(rules,
			"- arrived: people from the \"Cast not in the scene\" who are here by the end of the new lines: "+
				"they came in, or turned out to be here all along (found, revealed, stepping out of hiding), "+
				"or the new lines show them acting, speaking or being touched here.",
			"- left: people who were here and went out of this place in the new lines (through a door, "+
				"upstairs, away down the road). Someone across the room, at another table, asleep or "+
				"silent, or simply not mentioned, is still here: never list them.")
	} else {
		rules = append(rules, "- arrived and left: empty lists.")
	}
	charRules := []string{"- characters: one entry per person whose state changed, and nobody else. For each:"}
	switch {
	case in.spotsOn() && len(in.Spots) > 0:
		charRules = append(charRules,
			"  - spot: which part of "+in.Place+" they are in, one of: "+strings.Join(in.Spots, ", ")+
				". Only when the lines show them in a part not listed, a new short name of one to three words (\"cellar\"; never "+in.Place+" itself). "+
				"Only if it changed (null otherwise); anyone who arrived, or whose spot is unknown and the lines show it, gets one.")
	case in.spotsOn():
		charRules = append(charRules,
			"  - spot: which part of "+in.Place+" they are in, as a short name of one to three words "+
				"(\"bar\", \"hearth\", \"back room\"; never "+in.Place+" itself), the same name for everyone there. Only if it changed (null otherwise).")
	default:
		charRules = append(charRules, "  - spot: null.")
	}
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
			"  - clothes: each garment whose state changed in the new lines, as {\"item\": its name, \"state\": \"worn\", \"open\" or \"off\", \"where\": where it is now}. "+
				"worn: on as it should be (put on, done back up). open: still on but undone, opened, pushed aside, pulled down or up. off: taken off; where says where it is now "+
				"(\"on the floor\", \"over the chair\"), null if not shown. Name a garment as their wearing list does; one not listed is added. "+
				"Changing into other clothes: the old ones off, the new ones worn. Garments touched but not changed are not listed. Empty list if none. Clothes are never gained or lost.",
			"  - gained: objects they now carry or hold that they did not before (picked up, given, bought, found, taken). Short names. "+
				"Only objects: never clothing, body fluids, something on their skin, or a feeling. Empty list if none.",
			"  - lost: items from their own \"carrying\" list that are gone from them in the new lines: eaten, drunk, used up, broken, "+
				"given or thrown away, dropped, left behind, taken from them. Write each exactly as their carrying list names it. Empty list if none.",
			"  - When one person hands an item to another, it is lost by the giver and gained by the receiver. "+
				"When a carried item changes (soaked, broken, opened), lose the old name and gain the new one.")
	} else {
		charRules = append(charRules, "  - clothes, gained and lost: empty lists.")
	}
	if in.Kinds.Relations {
		charRules = append(charRules,
			"  - mood: their mood now in one to three words, only if it changed (null otherwise).",
			"  - relation: how they now regard "+in.PlayerName+" (only "+in.PlayerName+", never anyone else), two to four words. "+
				"Keep their existing view through passing moods and polite talk. Trust depends on what they saw done, including promises kept or broken. "+
				"Return null if unchanged and always for "+in.PlayerName+".",
			"  - closeness: change in warmth toward "+in.PlayerName+" from -2 to 2. Usually 0. Only a real shift counts.")
	} else {
		charRules = append(charRules, "  - mood and relation: null. closeness: 0.")
	}
	rules = append(rules, strings.Join(charRules, "\n"))
	nothing := `{"minutes":0,"arrived":[],"left":[],"characters":[]}`
	if in.Kinds.Threads {
		rules = append(rules, threadRules(in))
		nothing = `{"minutes":0,"arrived":[],"left":[],"characters":[],"threads":{"opened":[],"advanced":[],"closed":[],"heard":[]}}`
	}
	rules = append(rules, "Report only what the new lines show. Do not invent changes. If nothing changed, answer "+nothing+".")
	if in.Shape {
		rules = append(rules, trackerShape(in))
	}

	var u strings.Builder
	if in.Now != "" {
		u.WriteString("Time now: " + in.Now + "\n\n")
	}
	u.WriteString("Current state:\n")
	for _, c := range in.Present {
		u.WriteString("- " + stateLine(c, in.PlayerName, true, in.Kinds.Positions, in.spotsOn()) + "\n")
	}
	if len(in.Absent) > 0 {
		u.WriteString("\nCast not in the scene: " + strings.Join(in.Absent, ", ") + "\n")
		for _, p := range in.NextDoor {
			u.WriteString(p.Name + " is in another place near by, " + p.Place + ". Seen, heard or spoken to from here, " + p.Name + " is still there and has not arrived; only coming in here is arriving.\n")
		}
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
	u.WriteString("\nAnswer with the JSON object only." + languageReminder(lang))

	return []llm.Message{
		{Role: llm.RoleSystem, Content: strings.Join(rules, "\n")},
		{Role: llm.RoleUser, Content: u.String()},
	}, trackerGrammar(in)
}

// trackerShape spells out what the grammar enforces, with this pass's own names and ids:
// every key, in order, and which list takes what. The example values are placeholders, and
// the rule says so, or a model copies them.
func trackerShape(in TrackerInput) string {
	name := in.PlayerName
	for _, c := range in.Present {
		if !c.IsPlayer {
			name = c.Name
			break
		}
	}
	var names []string
	for _, c := range in.Present {
		names = append(names, c.Name)
	}
	if in.Kinds.Presence {
		names = append(names, in.Absent...)
	}
	char := `{"name": "` + jsonEscape(name) + `", "spot": null, "position": null, "clothes": [{"item": "...", "state": "off", "where": "..."}], "gained": [], "lost": [], "mood": null, "relation": null, "closeness": 0}`
	shape := `{"minutes": 0, "arrived": [], "left": [], "characters": [` + char + `]`
	if in.Kinds.Threads {
		shape += `, "threads": {"opened": [{"text": "...", "place": ""}], "advanced": [{"id": "T1", "note": "..."}], ` +
			`"closed": [{"id": "T1", "outcome": "resolved"}], "heard": [{"id": "S1", "note": "..."}]}`
	}
	shape += `}`
	lines := []string{
		"Answer with one JSON object of exactly this shape, the same keys in the same order (the values here are only placeholders):",
		shape,
		"- Every entry in characters starts with \"name\", one of: " + strings.Join(names, ", ") + ". An entry without a name is thrown away.",
		"- arrived and left are lists of names. minutes and closeness are plain whole numbers (no quotes, no plus sign). Unchanged text fields are null.",
		"- clothes is a list of objects with item, state (worn, open or off) and where; an empty list when no garment changed.",
	}
	if in.Kinds.Threads {
		lines = append(lines, "- threads: ids are the ones listed (T for open threads, S for rumours). "+
			"A listed rumour that comes up goes in heard by its id, never in opened. opened has text and place only, no id.")
	}
	return strings.Join(lines, "\n")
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
	// One rule per person, so lost can only name what that person carries: the model reaches
	// for the clothes someone took off, which no inventory holds.
	carrying := map[string][]string{}
	for _, c := range in.Present {
		carrying[c.Name] = c.Inventory
	}
	charRule := func(i int, name string) string {
		return fmt.Sprintf(`char%d ::= "{" ws "\"name\":" ws %s "," ws "\"spot\":" ws strnull "," ws "\"position\":" ws strnull "," ws "\"clothes\":" ws clothes "," ws "\"gained\":" ws strs "," ws "\"lost\":" ws lost%d "," ws "\"mood\":" ws strnull "," ws "\"relation\":" ws strnull "," ws "\"closeness\":" ws close ws "}"`+"\n%s",
			i, gbnfLiteral(`"`+jsonEscape(name)+`"`), i, list(fmt.Sprintf("lost%d", i), carrying[name]))
	}
	var alts, rules []string
	for i, n := range people {
		alts = append(alts, fmt.Sprintf("char%d", i))
		rules = append(rules, charRule(i, n))
	}
	char := `char ::= ` + strings.Join(alts, " | ")
	if len(rules) > 0 {
		char += "\n" + strings.Join(rules, "\n")
	}
	chars := `chars ::= "[" ws ( char ( "," ws char )* )? ws "]"`
	if len(people) == 0 {
		chars = `chars ::= "[" ws "]"`
	}
	root := `root ::= "{" ws "\"minutes\":" ws num "," ws "\"arrived\":" ws arrived "," ws "\"left\":" ws left "," ws "\"characters\":" ws chars ws "}"`
	var extra []string
	if in.Kinds.Threads {
		root = `root ::= "{" ws "\"minutes\":" ws num "," ws "\"arrived\":" ws arrived "," ws "\"left\":" ws left "," ws "\"characters\":" ws chars "," ws "\"threads\":" ws threads ws "}"`
		extra = threadGrammar(in)
	}
	return strings.Join(append([]string{
		root,
		chars,
		char,
		list("arrived", in.Absent),
		list("left", npcs),
		`strs ::= "[" ws ( str ( "," ws str )* )? ws "]"`,
		`clothes ::= "[" ws ( garment ( "," ws garment )* )? ws "]"`,
		`garment ::= "{" ws "\"item\":" ws str "," ws "\"state\":" ws gstate "," ws "\"where\":" ws strnull ws "}"`,
		`gstate ::= "\"worn\"" | "\"open\"" | "\"off\""`,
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
	return string(b[1 : len(b)-1])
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
		// Small models answer 0 for nearly every exchange, so a long scene took no time at all:
		// every new line takes at least a minute.
		d.Minutes = min(max(raw.Minutes, len(in.New)*MinTrackerMinutesPerLine, 0), MaxTrackerMinutes)
	}
	if in.Kinds.Presence {
		cast := slices.Clone(in.Absent)
		for _, c := range in.Present {
			cast = append(cast, c.Name)
		}
		for _, n := range raw.Arrived {
			if name, ok := absent[strings.ToLower(strings.TrimSpace(n))]; ok && !slices.Contains(d.Arrived, name) {
				d.Arrived = append(d.Arrived, name)
			}
		}
		for _, n := range raw.Left {
			// Nobody walks out unwritten: a small model lists the person the talk moved away
			// from ("go back to the bar and talk to Odo"), so a departure needs a sentence of
			// the new lines that shows that person going.
			if c, ok := present[strings.ToLower(strings.TrimSpace(n))]; ok && !c.IsPlayer && !slices.Contains(d.Left, c.Name) && departureShown(in.New, c.Name, cast) {
				d.Left = append(d.Left, c.Name)
			}
		}
		// A spot or position says where someone is in this place, so the model that gives one to
		// somebody of the absent cast has seen them here, whatever its arrived list says: small
		// models describe a person found in the room in full and leave arrived empty, since to
		// them she was there all along. The new lines must name them, or be theirs. Somebody next
		// door whose room the lines name is seen in there, through the doorway.
		for _, c := range raw.Characters {
			name, ok := absent[strings.ToLower(strings.TrimSpace(c.Name))]
			if !ok || slices.Contains(d.Arrived, name) || (clip(c.Position, MaxPosition) == nil && clip(c.Spot, MaxSpot) == nil) {
				continue
			}
			if (in.Kinds.Positions || in.spotsOn()) && shownIn(in.New, name) && !slices.ContainsFunc(in.NextDoor, func(p PersonAt) bool { return p.Name == name && namesPlace(in.New, p.Place) }) {
				d.Arrived = append(d.Arrived, name)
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
		// Someone who left is in no part of this place: the spot a model gives them is where
		// they went ("council room"), which must not become a part of here.
		gone := slices.Contains(d.Left, who.Name)
		if in.Kinds.Positions && !gone {
			out.Position = clip(c.Position, MaxPosition)
		}
		if in.spotsOn() && !gone {
			out.Spot = spotOf(c.Spot, in.Place, in.Spots, in.OtherPlaces, &d.NewSpots)
		}
		if in.Kinds.Wardrobe {
			out.Clothes = parseClothes(c.Clothes)
			if len(out.Clothes) == 0 {
				out.Outfit = clip(c.Outfit, MaxOutfit)
			}
			out.Gained = slices.DeleteFunc(items(c.Gained), notAnItem)
			// A loss names something they carry; anything else (the clothes taken off) changes
			// nothing. Lost goes before gained, so an item that changed is lost by its old name.
			out.Lost = slices.DeleteFunc(items(c.Lost), func(l string) bool { return itemIndex(who.Inventory, l) < 0 })
		}
		if in.Kinds.Relations {
			out.Mood = clip(c.Mood, MaxMood)
			if !who.IsPlayer {
				out.Relation = clip(c.Relation, MaxRelation)
				if out.Relation != nil && aboutSomeoneElse(*out.Relation, who.Name, in) {
					out.Relation = nil
				}
				out.Closeness = min(max(c.Closeness, -2), 2)
			}
		}
		if !out.Empty() {
			d.Characters = append(d.Characters, out)
		}
	}
	if in.Kinds.Positions {
		d.Characters = dropStalePositions(d.Characters, in.Present)
	}
	if in.Kinds.Threads {
		d.Threads = parseThreads(raw.Threads, in)
	}
	return d, nil
}

// spotOf maps a spot the model wrote onto the place's own name for it ("the Bar" is "bar"). A
// name the place lacks is a new spot while there is room (MaxSpots in all, MaxNewSpots a
// pass); otherwise, or when it is no short name at all, it is no change. Another place on
// the map is never a new spot, though a spot the place already has keeps its name.
func spotOf(p *string, place string, known, others []string, added *[]string) *string {
	v := clip(p, MaxSpot*2)
	if v == nil {
		return nil
	}
	s := SpotKey(*v)
	// The place itself is no part of it: "Giran" in Giran says nothing about earshot.
	if s == "" || len(strings.Fields(s)) > 4 || len([]rune(s)) > MaxSpot || s == SpotKey(place) {
		return nil
	}
	for _, k := range append(slices.Clone(known), *added...) {
		if SpotKey(k) == s {
			k := k
			return &k
		}
	}
	if len(known)+len(*added) >= MaxSpots || len(*added) >= MaxNewSpots {
		return nil
	}
	if slices.ContainsFunc(others, func(o string) bool { return SpotKey(o) == s }) {
		return nil
	}
	*added = append(*added, s)
	return &s
}

// PlaceSpots is a place's spots without one named after the place itself, which older passes
// could write.
func PlaceSpots(place string, spots []string) []string {
	return slices.DeleteFunc(slices.Clone(spots), func(s string) bool { return SpotKey(s) == SpotKey(place) })
}

// aboutSomeoneElse says a relation names another person and not the player: "hostile toward
// Lunaria" is how they regard Lunaria, which the player's relation field cannot hold.
func aboutSomeoneElse(rel, self string, in TrackerInput) bool {
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(rel), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	}) {
		words[strings.TrimSuffix(w, "'s")] = true
	}
	first := func(n string) string {
		if f := strings.Fields(strings.ToLower(n)); len(f) > 0 {
			return f[0]
		}
		return ""
	}
	if p := first(in.PlayerName); p != "" && words[p] {
		return false
	}
	names := slices.Clone(in.Absent)
	for _, c := range in.Present {
		names = append(names, c.Name)
	}
	for _, n := range names {
		if f := first(n); f != "" && f != first(self) && !strings.EqualFold(n, in.PlayerName) && words[f] {
			return true
		}
	}
	return false
}

// SpotKey is a spot's name for comparing: lower case, without a leading article or trailing
// punctuation ("The Bar." is "bar").
func SpotKey(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	s = strings.Trim(s, `"'.,;:!*`)
	for _, a := range []string{"the ", "a ", "an ", "el ", "la ", "los ", "las "} {
		s = strings.TrimPrefix(s, a)
	}
	return strings.TrimSpace(s)
}

// dropStalePositions clears a position that places someone by a person who has moved away:
// Mira "across from Aria" once Aria is back at the bar. Moving away means a new position for
// Aria that no longer names Mira; Aria "leaning back, across from Mira" keeps Mira's. A new
// position the delta gives Mira is the model's own and stays; one it copies back unchanged
// is not (small models echo the whole cast). The cleared one shows as unknown, and the next
// pass fills it in.
func dropStalePositions(chars []CharDelta, present []TrackedChar) []CharDelta {
	set := map[string]bool{}
	for _, p := range present {
		for _, c := range chars {
			if c.Name == p.Name && c.Position != nil && !strings.EqualFold(*c.Position, p.Position) {
				set[c.Name] = true
			}
		}
	}
	for _, p := range present {
		if p.Position == "" || set[p.Name] {
			continue
		}
		kept := p.Position
		for _, m := range chars {
			if m.Position != nil && m.Name != p.Name && namedAs(kept, m.Name) && !namedAs(*m.Position, p.Name) {
				kept = dropClauses(kept, m.Name)
			}
		}
		if kept == p.Position {
			continue
		}
		if i := slices.IndexFunc(chars, func(c CharDelta) bool { return c.Name == p.Name }); i >= 0 {
			chars[i].Position = &kept
		} else {
			chars = append(chars, CharDelta{Name: p.Name, Position: &kept})
		}
	}
	return chars
}

// dropClauses removes the comma-separated parts of a position that name someone: "behind the
// bar, beside Aria" keeps "behind the bar", which is still true once Aria walks off. A
// position that is nothing but them ("beside Aria") comes back empty.
func dropClauses(position, name string) string {
	var keep []string
	for _, part := range strings.Split(position, ",") {
		if part = strings.TrimSpace(part); part != "" && !namedAs(part, name) {
			keep = append(keep, part)
		}
	}
	return strings.Join(keep, ", ")
}

// namedAs reports whether text names someone by their full name or, for a name of several
// words, by the first ("Odo" for Odo Brannick).
func namedAs(text, name string) bool {
	if namedIn(text, name) {
		return true
	}
	f := strings.Fields(name)
	return len(f) > 1 && len([]rune(f[0])) >= 3 && namedIn(text, f[0])
}

// exitCues are the words a sentence uses when someone goes out of a place. Matched as whole
// words, so "left" in "on her left" counts too: this guards against departures nobody wrote,
// and lets the rare odd one through.
var exitCues = []string{
	"leave", "leaves", "leaving", "left", "exit", "exits", "exited", "depart", "departs", "departed",
	"walks out", "walked out", "goes out", "went out", "heads out", "headed out", "steps out",
	"stepped out", "slips out", "slipped out", "storms out", "stormed out", "out the door",
	"through the door", "out into", "outside", "upstairs", "downstairs", "disappears",
	"disappeared", "vanishes", "vanished", "is gone", "has gone", "takes his leave",
	"takes her leave", "takes their leave",
	// "Away" and "off" only with a going verb or a way: "turns away" and "back to the bar" are
	// moves inside the place.
	"walks away", "walked away", "hurries away", "hurried away", "runs away", "ran away",
	"rushes away", "rushed away", "strides away", "strode away", "slips away", "slipped away",
	"storms away", "stormed away", "away down", "away up", "away into", "away toward", "away towards",
	"walks off", "walked off", "hurries off", "hurried off", "heads off", "headed off",
	"storms off", "stormed off", "off down", "off toward", "off towards",
	"makes her way", "makes his way", "makes their way", "made her way", "made his way",
	"for the door", "toward the door", "towards the door", "out of the room", "out of sight",
	"down the corridor", "down the hall", "into the corridor", "into the hall",
	"goes home", "went home", "heads home", "headed home", "retreats", "retreated",
	// Spanish, the app's other language. Whole words, so "sale" is not "salen" and each form
	// is listed; "parte" and "deja" are left out (a part of, puts down).
	"sale", "salen", "salió", "salieron", "saliendo", "salir", "se va", "se van", "se fue",
	"se fueron", "se ha ido", "se marcha", "se marchan", "se marchó", "se marcharon",
	"se aleja", "se alejan", "se alejó", "se alejaron", "alejándose", "se retira", "se retiran",
	"se retiró", "se retiraron", "se despide", "se despidió", "abandona", "abandonó",
	"desaparece", "desaparecen", "desapareció", "se escabulle", "se escabulló", "se esfuma",
	"se esfumó", "huye", "huyó", "se larga", "se largó", "se dirige a la salida",
	"por la puerta", "hacia la puerta", "hacia la salida", "afuera", "fuera de la",
	"fuera del", "escaleras arriba", "escaleras abajo", "sube las escaleras",
	"subió las escaleras", "baja las escaleras", "bajó las escaleras", "vuelve a casa",
	"volvió a casa", "se pierde de vista", "se perdió de vista",
}

// departureShown reports whether the lines show someone going: a sentence about them with an
// exit cue. A sentence is about them when it names them, when it is in a line they speak
// themselves ("He heads out"), or when it names nobody of the cast and they are the last of
// it named before it in the paragraph ("Lena bows. She hurries away."). cast is everyone
// who could be named.
func departureShown(lines []Line, name string, cast []string) bool {
	for _, l := range lines {
		own := strings.EqualFold(strings.TrimSpace(l.Name), strings.TrimSpace(name))
		for _, para := range strings.Split(l.Content, "\n") {
			last := ""
			for _, s := range strings.FieldsFunc(para, func(r rune) bool { return strings.ContainsRune(".!?", r) }) {
				named := lastNamed(s, cast)
				about := own || namedAs(s, name) || (named == "" && last == name)
				if named != "" {
					last = named
				}
				if !about {
					continue
				}
				for _, cue := range exitCues {
					if wordIn(s, cue) {
						return true
					}
				}
			}
		}
	}
	return false
}

// lastNamed is whoever of the cast is named furthest into a sentence (by full name, or first
// name as namedAs allows), or "" when it names nobody: who a following "she" most likely means.
func lastNamed(s string, cast []string) string {
	low, best, at := strings.ToLower(s), "", -1
	for _, n := range cast {
		if !namedAs(s, n) {
			continue
		}
		forms := []string{strings.ToLower(n)}
		if f := strings.Fields(n); len(f) > 1 {
			forms = append(forms, strings.ToLower(f[0]))
		}
		for _, f := range forms {
			if i := strings.LastIndex(low, f); i > at {
				best, at = n, i
			}
		}
	}
	return best
}

// shownIn reports whether the lines name someone, or one of them is theirs.
func shownIn(lines []Line, name string) bool {
	for _, l := range lines {
		if strings.EqualFold(strings.TrimSpace(l.Name), strings.TrimSpace(name)) || namedAs(l.Content, name) {
			return true
		}
	}
	return false
}

// namesPlace reports whether any of the lines names a place, as whole words.
func namesPlace(lines []Line, place string) bool {
	words := placeWords(place)
	return len(words) > 0 && slices.ContainsFunc(lines, func(l Line) bool { return containsRun(placeWords(l.Content), words) })
}

// clip trims a changed value; a blank one, or one that only says "null", is no change.
func clip(p *string, n int) *string {
	if p == nil {
		return nil
	}
	s := strings.Join(strings.Fields(*p), " ")
	switch strings.ToLower(strings.Trim(s, ".")) {
	case "", "null", "none", "unchanged", "same", "n/a", "ninguno", "ninguna", "nada", "igual", "sin cambios", "sin cambio":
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

// ApplyItems returns an inventory with items gained and lost (see itemIndex for how a lost
// item is matched).
func ApplyItems(inv, gained, lost []string) []string {
	out := append([]string(nil), inv...)
	for _, l := range lost {
		if idx := itemIndex(out, l); idx >= 0 {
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

// itemIndex finds the item a loss names: the same name ignoring case, else the first item
// holding every word of it, articles and possessives aside and plurals as singulars ("the
// gummy" takes "peach gummies", "her keys" takes "iron key"). -1 when nothing matches.
func itemIndex(inv []string, name string) int {
	for i, it := range inv {
		if strings.EqualFold(it, name) {
			return i
		}
	}
	want := itemWords(name)
	if len(want) == 0 {
		return -1
	}
	for i, it := range inv {
		have := itemWords(it)
		if !slices.ContainsFunc(want, func(w string) bool { return !slices.Contains(have, w) }) {
			return i
		}
	}
	return -1
}

func itemWords(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		switch w {
		case "the", "a", "an", "some", "his", "her", "their", "its", "my", "your", "our", "of",
			"el", "la", "los", "las", "un", "una", "unos", "unas", "su", "sus", "de", "del":
			continue
		}
		out = append(out, singular(w))
	}
	return out
}

func singular(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 3 && (strings.HasSuffix(w, "ches") || strings.HasSuffix(w, "shes") || strings.HasSuffix(w, "xes") || strings.HasSuffix(w, "sses")):
		return w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
		return w[:len(w)-1]
	}
	return w
}

// bodyWords are what small models list as gained when nothing was picked up: fluids, and
// whatever is on someone's skin.
var bodyWords = []string{"semen", "cum", "saliva", "spit", "drool", "sweat", "blood", "tears", "slick", "juices", "arousal"}

// notAnItem reports a gained "item" that is no object: a body fluid, or something on the body
// ("glaze on hands").
func notAnItem(s string) bool {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		w = strings.Trim(w, ".,!'\"")
		if slices.Contains(bodyWords, w) {
			return true
		}
		if (w == "on" || w == "in") && i+1 < len(words) && bodyPart(words[i+1:]) {
			return true
		}
	}
	return false
}

func bodyPart(rest []string) bool {
	for _, w := range rest {
		switch singular(strings.Trim(w, ".,!'\"")) {
		case "his", "her", "their", "my", "your":
			continue
		case "hand", "finger", "face", "lip", "mouth", "skin", "chest", "breast", "thigh", "leg", "arm", "body", "hair", "chin", "cheek", "belly", "stomach", "palm", "tongue", "neck":
			return true
		}
		return false
	}
	return false
}

// TrackerBlock renders the tracked state of everyone present for the story prompt, one line
// each, skipping people with nothing tracked.
func TrackerBlock(chars []TrackedChar, playerName string) string {
	var lines []string
	for _, c := range chars {
		if l := stateLine(c, playerName, false, false, false); l != c.Name {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

// stateLine describes one person's state. full also says "nothing tracked" parts, for the
// tracker pass, so the model knows what it is starting from. pos adds the position, which
// the story prompt carries elsewhere (see Input.Positions).
func stateLine(c TrackedChar, player string, full, pos, spots bool) string {
	var parts []string
	if spots {
		if c.Spot != "" {
			parts = append(parts, "spot: "+c.Spot)
		} else if full {
			parts = append(parts, "spot: unknown")
		}
	}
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
	if t := clothesText(c.Garments); t != "" {
		parts = append(parts, t)
	} else if c.Outfit != "" {
		parts = append(parts, "wearing: "+c.Outfit)
	} else if full {
		parts = append(parts, "wearing: unknown")
	}
	if len(c.Inventory) > 0 {
		inv := c.Inventory
		more := ""
		// The pass sees everything, or it could never say an older item is gone.
		if len(inv) > 12 && !full {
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
