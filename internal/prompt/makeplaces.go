package prompt

import (
	"fmt"
	"slices"
	"strings"

	"ipg/internal/llm"
)

// Places from the user's idea: one place, or a small map of rooms such as a dungeon. The model
// names and describes them and says which room leads to which; Go decides the graph's shape, so
// that every room can be reached, and where they are drawn. It lists what such a place cannot do
// without (needs) before any room, and says what each room is (kind) before naming it. Both only
// steer what it writes next: asked for rooms alone, Gemma 4 26B gave a grand apartment a gallery
// and a terrace, and no kitchen or bathroom. In an everyday place Go names each room by its kind
// (everydayName), or "I go to the kitchen" would not find The Culinary Gallery. The user reviews it all before
// anything is stored.

// Sizes of a map to make.
const (
	SizeOne    = "one"
	SizeSmall  = "small"
	SizeMedium = "medium"
	SizeLarge  = "large"
)

// roomsOf is how few and how many rooms a size asks for; nothing but the place for SizeOne.
func roomsOf(size string) (least, most int) {
	switch size {
	case SizeSmall:
		return 3, 5
	case SizeMedium:
		return 6, 9
	case SizeLarge:
		return 10, 14
	}
	return 0, 0
}

// ValidSize reports whether a size is one of the four.
func ValidSize(size string) bool {
	return slices.Contains([]string{SizeOne, SizeSmall, SizeMedium, SizeLarge}, size)
}

const (
	maxMadeAbout  = 500
	maxMadeSpots  = 3
	maxMadeFrom   = 3
	maxMadeMinute = 60
)

// MakePlacesInput asks for places from an idea.
type MakePlacesInput struct {
	WorldName        string
	WorldDescription string
	WorldRules       string `json:",omitempty"`
	// Idea is the user's own words; it may be empty when Fill is set.
	Idea string
	Size string
	// Fill says the rooms are for Holder, a place there already is; otherwise a new place is
	// made, inside Holder when there is one.
	Fill        bool
	Holder      string `json:",omitempty"`
	HolderAbout string `json:",omitempty"`
	// Taken are the names on the map it goes on.
	Taken []string `json:",omitempty"`
	// Lore is the world info the idea activates, already rendered.
	Lore string `json:",omitempty"`
	// Shape states the answer's shape, for servers that do not enforce the grammar.
	Shape bool `json:",omitempty"`
}

// MadeRoom is one room of a made map.
type MadeRoom struct {
	Name    string   `json:"name"`
	About   string   `json:"about"`
	Spots   []string `json:"spots"`
	Indoors bool     `json:"indoors"`
	// From are the earlier rooms it is reached from, by index; empty for the first alone.
	From []int `json:"from"`
	// Minutes is the way from each of them.
	Minutes int `json:"minutes"`
}

// MadePlaces is a new place (unnamed when an existing one was filled) and the rooms inside it,
// the way in first.
type MadePlaces struct {
	Name    string     `json:"name"`
	About   string     `json:"about"`
	Indoors bool       `json:"indoors"`
	Rooms   []MadeRoom `json:"rooms"`
}

// MakePlacesTask opens the system prompt, so the call is recognisable.
const MakePlacesTask = "You make places for a roleplay set in the world described below."

// MakePlacesMaxTokens bounds the answer by how much was asked for.
func MakePlacesMaxTokens(size string) int {
	_, most := roomsOf(size)
	return 500 + 190*most
}

// BuildMakePlaces assembles the call.
func BuildMakePlaces(in MakePlacesInput) ([]llm.Message, string) {
	least, most := roomsOf(in.Size)
	lang := StoryLanguage(in.Idea)
	if lang == "" {
		lang = StoryLanguage(in.Idea, in.WorldDescription, in.HolderAbout, in.Lore)
	}
	var s strings.Builder
	s.WriteString(MakePlacesTask + " ")
	switch {
	case in.Fill:
		fmt.Fprintf(&s, "From the user's idea, lay out the inside of %s: %d to %d places within it", in.Holder, least, most)
	case most > 0:
		fmt.Fprintf(&s, "From the user's idea, make one new place and lay out its inside: %d to %d places within it", least, most)
	default:
		s.WriteString("From the user's idea, make one new place")
	}
	s.WriteString(". Use the world's own peoples, history and customs where they fit, and fill in what the idea leaves open.\nAnswer with JSON only, with these keys:\n")
	if !in.Fill {
		s.WriteString("- name: the new place's name, short (one to four words), as people of this world would say it.\n" +
			"- about: one or two sentences on it as a whole, seen on arriving.\n- indoors: true when it is under a roof or underground.\n")
	}
	if most > 0 {
		s.WriteString("- everyday: true for somewhere ordinary people live, stay, work or shop, however grand or poor (a home, inn, " +
			"shop, ship, school); false for a dungeon, ruin, temple or anywhere strange.\n")
		fmt.Fprintf(&s, "- needs: the %d or so rooms or parts such a place cannot do "+
			"without, by their plain names: where the people who live, work or lie there eat, sleep, wash, cook, keep things, work, "+
			"pray or are buried, as it applies. What the idea itself names comes first. Each kind of place has its own needs: a home, however "+
			"grand, has a living room, kitchen, bathroom and bedroom; an inn has a common room, kitchen, guest room and stable; "+
			"a school has classrooms and a yard. An entrance hall, corridor, balcony or terrace is an extra, not a need. "+
			"Leave out what is there already.\n", max(least, 4))
		s.WriteString("- rooms: the places inside, starting with the one people enter by. They are rooms, halls, yards, " +
			"passages or buildings, whatever suits it. Every one of needs gets its room, and only the " +
			"slots left over go to extras that make this place unlike others. " + wayIn(most) + "Each has:\n" +
			"  - kind: what it is in a plain word or two, as in needs (\"bathroom\", \"crypt\").\n" +
			"  - name: short, unlike every other name here; never numbered copies of one room. Somewhere everyday it is " +
			"what people there call it (\"Kitchen\", \"Guest Bedroom\"): how grand or poor it is goes in about.\n" +
			"  - about: one or two sentences.\n" +
			"  - spots: up to three things or corners in it someone could stand at (\"cracked altar\"), a few words each.\n" +
			"  - indoors: true or false.\n" +
			"  - from: the names of the earlier rooms it is reached from, exactly as written: one for most, two where paths meet. [] for the first.\n" +
			"  - minutes: the walk from there, 1 for a next room, more for long tunnels or streets.\n" +
			"  Lay it out like a tree with forks, never a line where every room leads only to the next: " + forks(most) +
			" No two rooms serve the same purpose.\n")
	}
	s.WriteString("Every about says what can be seen, heard and smelled there, with one concrete detail, and who or what is " +
		"usually there if anyone is (\"rats nest in the flooded corner\"). Nobody in them has a name unless the idea or the " +
		"lore gives one. No secrets the eye cannot see, no story, and never what the player does or feels.\n" +
		"Write names and every text " + inLanguage(lang, "in the language of the idea and the world") + ".")
	if in.Shape {
		room := `{"kind": "...", "name": "...", "about": "...", "spots": ["..."], "indoors": true, "from": ["..."], "minutes": 1}`
		switch {
		case in.Fill:
			s.WriteString("\n" + `The answer's shape: {"everyday": true, "needs": ["..."], "rooms": [` + room + `, ...]}`)
		case most > 0:
			s.WriteString("\n" + `The answer's shape: {"name": "...", "about": "...", "indoors": false, "everyday": true, "needs": ["..."], "rooms": [` + room + `, ...]}`)
		default:
			s.WriteString("\n" + `The answer's shape: {"name": "...", "about": "...", "indoors": false}`)
		}
	}

	var u strings.Builder
	u.WriteString(worldPreamble(in.WorldName, in.WorldDescription, in.WorldRules, in.Lore))
	if in.Holder != "" {
		lead := "The new place is inside "
		if in.Fill {
			lead = "The place to lay out is "
		}
		u.WriteString(lead + in.Holder)
		if a := clipText(in.HolderAbout, 600); a != "" {
			u.WriteString(": " + a)
		}
		u.WriteString("\n")
	}
	if len(in.Taken) > 0 {
		u.WriteString("Already there, so use none of these names: " + strings.Join(in.Taken, ", ") + "\n")
	}
	idea := strings.TrimSpace(in.Idea)
	if idea == "" {
		idea = "whatever suits the place best"
	}
	u.WriteString("The idea: " + idea + "\n" + strings.TrimSpace(languageReminder(lang)))
	return []llm.Message{
		{Role: llm.RoleSystem, Content: s.String()},
		{Role: llm.RoleUser, Content: u.String()},
	}, makePlacesGrammar(in.Fill, least, most)
}

// wayIn keeps a small map from spending one of its few rooms on a hall: with a balcony as well, a
// flat of five rooms had no bathroom.
func wayIn(most int) string {
	if most > 5 {
		return ""
	}
	return "With so few, people enter straight into one of needs (a flat's door opens into its living room), not into a hall. "
}

// forks says how much a map of so many rooms should branch. Asked only to "branch", Gemma 4 26B
// wrote thirteen rooms in a single line.
func forks(most int) string {
	if most <= 5 {
		return "at least one room leads on to two others."
	}
	return fmt.Sprintf("at least %d rooms lead on to two or three others each, and at least %d are dead ends. So from often names a "+
		"room from much earlier, not the one just before: A from [], B from [A], C from [A], D from [B], E from [A], F from [C].", most/4, most/3)
}

func makePlacesGrammar(fill bool, least, most int) string {
	var keys []string
	if !fill {
		keys = append(keys, `"\"name\":" ws str "," ws "\"about\":" ws str "," ws "\"indoors\":" ws bool`)
	}
	if most > 0 {
		keys = append(keys, fmt.Sprintf(`"\"everyday\":" ws bool "," ws "\"needs\":" ws "[" ws str ( "," ws str ){0,%d} ws "]"`, most-1))
		keys = append(keys, fmt.Sprintf(`"\"rooms\":" ws "[" ws room ( "," ws room ){%d,%d} ws "]"`, least-1, most-1))
	}
	rules := []string{`root ::= "{" ws ` + strings.Join(keys, ` "," ws `) + ` ws "}"`}
	if most > 0 {
		rules = append(rules,
			`room ::= "{" ws "\"kind\":" ws str "," ws "\"name\":" ws str "," ws "\"about\":" ws str "," ws "\"spots\":" ws list "," ws "\"indoors\":" ws bool "," ws "\"from\":" ws list "," ws "\"minutes\":" ws [0-9] [0-9]? ws "}"`,
			`list ::= "[" ws ( str ( "," ws str ){0,2} )? ws "]"`)
	}
	return strings.Join(append(rules,
		`bool ::= "true" | "false"`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`), "\n")
}

// ParseMakePlaces reads the answer as untrusted text. A room with no name, a name used already
// (in the answer, or on the map it goes on) or past the size's cap is dropped. A room is reached
// from earlier ones only, and from the one before it when it names none, so no room is cut off.
func ParseMakePlaces(answer string, in MakePlacesInput) (MadePlaces, error) {
	var raw struct {
		Name     looseText `json:"name"`
		About    looseText `json:"about"`
		Indoors  looseBool `json:"indoors"`
		Everyday looseBool `json:"everyday"`
		Rooms    []struct {
			Kind    looseText    `json:"kind"`
			Name    looseText    `json:"name"`
			About   looseText    `json:"about"`
			Spots   looseStrings `json:"spots"`
			Indoors looseBool    `json:"indoors"`
			From    looseStrings `json:"from"`
			Minutes looseInt     `json:"minutes"`
		} `json:"rooms"`
	}
	if !decodeObject(answer, &raw) {
		return MadePlaces{}, ErrNoTrackerAnswer
	}
	out := MadePlaces{Rooms: []MadeRoom{}}
	taken := map[string]bool{}
	key := func(name string) string { return strings.Join(placeWords(name), " ") }
	if in.Fill {
		taken[key(in.Holder)] = true
		for _, n := range in.Taken {
			taken[key(n)] = true
		}
	} else {
		if out.Name = newPlaceName(string(raw.Name)); out.Name == "" {
			return MadePlaces{}, ErrNoTrackerAnswer
		}
		out.About, out.Indoors = clipText(string(raw.About), maxMadeAbout), bool(raw.Indoors)
		taken[key(out.Name)] = true
	}
	_, most := roomsOf(in.Size)
	at := map[string]int{}
	kinds := map[string]int{}
	var abouts []string
	for _, r := range raw.Rooms {
		kinds[key(string(r.Kind))]++
		abouts = append(abouts, string(r.About))
	}
	lang := StoryLanguage(abouts...)
	for _, r := range raw.Rooms {
		name := newPlaceName(string(r.Name))
		called := key(name) // what the rooms after it call it
		if bool(raw.Everyday) && kinds[key(string(r.Kind))] == 1 && !containsRun(placeWords(in.Idea), placeWords(name)) {
			if plain := everydayName(string(r.Kind), lang); plain != "" && !taken[key(plain)] {
				name = plain
			}
		}
		k := key(name)
		if k == "" || taken[k] || len(out.Rooms) == most {
			continue
		}
		room := MadeRoom{Name: name, About: clipText(string(r.About), maxMadeAbout), Indoors: bool(r.Indoors),
			Spots: []string{}, From: []int{}, Minutes: min(max(int(r.Minutes), 1), maxMadeMinute)}
		for _, sp := range r.Spots {
			if sp = clipText(sp, MaxSpot-1); sp != "" && len(room.Spots) < maxMadeSpots &&
				!slices.ContainsFunc(room.Spots, func(o string) bool { return SpotKey(o) == SpotKey(sp) }) {
				room.Spots = append(room.Spots, sp)
			}
		}
		for _, f := range r.From {
			if i, ok := at[key(f)]; ok && !slices.Contains(room.From, i) && len(room.From) < maxMadeFrom {
				room.From = append(room.From, i)
			}
		}
		if n := len(out.Rooms); n > 0 && len(room.From) == 0 {
			room.From = []int{n - 1}
		}
		taken[k], at[k], at[called] = true, len(out.Rooms), len(out.Rooms)
		out.Rooms = append(out.Rooms, room)
	}
	if most > 0 && len(out.Rooms) == 0 {
		return MadePlaces{}, ErrNoTrackerAnswer
	}
	return out, nil
}

// everydayName makes a room's kind ("guest bedroom") its name. It is "" for a kind too long to be
// one. English capitalises every word, other languages the first alone.
func everydayName(kind, lang string) string {
	kind = strings.ToLower(newPlaceName(kind))
	if n := len(strings.Fields(kind)); n == 0 || n > 4 {
		return ""
	}
	if lang == "" || lang == "English" {
		return titleWords(kind)
	}
	r := []rune(kind)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// newPlaceName tidies the name a model gave a new place.
func newPlaceName(s string) string { return strings.Trim(clipText(s, maxNewPlaceName), `"*_ .`) }
