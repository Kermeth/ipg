package prompt

import (
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/llm"
)

// The place pass reads lorebook entries once and says which describe a place, what the map
// should call it, which other places it lies near (with a travel time), and its rough
// direction from the middle of the world. The map then grows from these as the story reaches
// them, with no model call.

// PlaceCandidate is one entry to read.
type PlaceCandidate struct {
	Title   string
	Keys    []string
	Content string
}

// PlaceAnswer is what the model said about one entry, by its index in the batch.
// PlacesInput is one place reading as the replay bench records it.
type PlacesInput struct {
	WorldName  string
	Candidates []PlaceCandidate
}

type PlaceAnswer struct {
	I     int    `json:"i"`
	Place bool   `json:"place"`
	Name  string `json:"name"`
	// Inside is the place this one is a part of (a tavern's town), or "".
	Inside string     `json:"inside"`
	Near   []NearInfo `json:"near"`
	Dir    string     `json:"dir"`
}

// NearInfo is a neighbouring place and how many minutes the way takes.
type NearInfo struct {
	Name    string `json:"name"`
	Minutes int    `json:"minutes"`
}

// Directions a place can lie in, from the middle of the world; "" is the middle or unknown.
var Directions = []string{"n", "ne", "e", "se", "s", "sw", "w", "nw", ""}

// Limits on one batch.
const (
	PlacesBatch      = 12
	PlacesMaxTokens  = 1400
	placeContentCap  = 420
	maxNear          = 4
	defaultMinutes   = 120
	maxPlaceMinutes  = 3 * 24 * 60
	maxPlaceNameRune = 60
)

// BuildPlaces assembles one batch of the place pass.
func BuildPlaces(worldName string, cands []PlaceCandidate) ([]llm.Message, string) {
	system := strings.Join([]string{
		"You read a roleplay world's lorebook and pick out the entries that describe a single place someone could travel to: " +
			"a town, castle, village, ruin, forest, cave, valley, island, tower, temple site and the like. " +
			"Not places: gods, peoples and races, history, factions, customs, items, and anything as large as a kingdom, " +
			"country, continent or whole land (\"Kingdom of X\", a realm, a region of many towns): those contain places, " +
			"they are not stops on a road.",
		"Judge each entry by what it is about, which its title usually says. An entry about a god, a person, a creature, " +
			"a people or race, or a topic (trade, faith, daily life, clothing, history) is not a place, even when its keys " +
			"or text name a place: \"Elves\" is not the Elven Village, a goddess is not her garden, a trade entry is not " +
			"the market town it mentions. Only an entry that mostly describes the place itself (what is there, what it " +
			"looks like, who lives there) is a place; a creature's lair counts only when the entry is mostly about the lair.",
		"When unsure, answer place false: a missing place costs little, a wrong one clutters the map.",
		"For each entry answer, as JSON, by its number:",
		"- place: true or false.",
		"- name: for a place, the short name the map should show (\"Gludio\", not \"Gludio and Gludin\" or a sentence), " +
			"taken from the entry's own title or keys, never the name of another place it mentions.",
		"- inside: for a place that stands within one other place someone could travel to (a tavern or temple in a town, " +
			"a hall of a castle, a room of a house), that place's name as the text gives it. \"\" for anything that stands on " +
			"its own: a town, a ruin near a town, or a place the text only puts in a kingdom, region or land.",
		"- near: for a place, up to 4 other places it is said to be near or connected to, by their names, each with " +
			"the travel time in minutes on foot or horseback: a site just outside a town 30 to 90, neighbouring towns " +
			"120 to 480, far regions more. Only what the text says or clearly implies; empty if unknown.",
		"- dir: for a place, where it lies from the middle of the world: n, ne, e, se, s, sw, w, nw, or \"\" if the text does not say.",
		"Non-places get place false, an empty name, inside \"\", no near and dir \"\".",
	}, "\n")
	var u strings.Builder
	if worldName != "" {
		u.WriteString("World: " + worldName + "\n\n")
	}
	for i, c := range cands {
		content := strings.Join(strings.Fields(c.Content), " ")
		if r := []rune(content); len(r) > placeContentCap {
			content = string(r[:placeContentCap]) + "…"
		}
		keys := c.Keys
		if len(keys) > 5 {
			keys = keys[:5]
		}
		fmt.Fprintf(&u, "%d. %s (keys: %s)\n%s\n\n", i, c.Title, strings.Join(keys, ", "), content)
	}
	u.WriteString(`Answer with {"entries":[{"i":0,"place":...,"name":...,"inside":...,"near":[{"name":...,"minutes":...}],"dir":...}, ...]} covering every number.`)
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, placesGrammar(len(cands))
}

func placesGrammar(n int) string {
	idx := make([]string, n)
	for i := range n {
		idx[i] = fmt.Sprintf(`"%d"`, i)
	}
	dirs := make([]string, len(Directions))
	for i, d := range Directions {
		dirs[i] = gbnfLiteral(`"` + d + `"`)
	}
	return strings.Join([]string{
		`root ::= "{" ws "\"entries\":" ws "[" ws ( entry ( "," ws entry )* )? ws "]" ws "}"`,
		`entry ::= "{" ws "\"i\":" ws idx "," ws "\"place\":" ws bool "," ws "\"name\":" ws str "," ws "\"inside\":" ws str "," ws "\"near\":" ws nears "," ws "\"dir\":" ws dir ws "}"`,
		`idx ::= ` + strings.Join(idx, " | "),
		`nears ::= "[" ws ( near ( "," ws near )* )? ws "]"`,
		`near ::= "{" ws "\"name\":" ws str "," ws "\"minutes\":" ws num ws "}"`,
		`dir ::= ` + strings.Join(dirs, " | "),
		`bool ::= "true" | "false"`,
		`num ::= [0-9] [0-9]? [0-9]? [0-9]?`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`,
	}, "\n")
}

// ParsePlaces reads the answer as untrusted text: answers for unknown indexes are dropped, a
// place needs a name (the entry's title stands in), directions outside the compass become "",
// travel times are clamped, and a place is never near itself, nor inside itself or a place its
// entry does not name.
func ParsePlaces(answer string, cands []PlaceCandidate) (map[int]PlaceAnswer, error) {
	s := strings.TrimSpace(answer)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	i := strings.Index(s, "{")
	if i < 0 {
		return nil, ErrNoTrackerAnswer
	}
	s = s[i:]
	var raw struct {
		Entries []PlaceAnswer `json:"entries"`
	}
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		if j := strings.LastIndex(s, "}"); j >= 0 && json.Unmarshal([]byte(s[:j+1]), &raw) == nil {
			err = nil
		} else if json.Unmarshal([]byte(llm.CloseJSON(s)), &raw) == nil {
			err = nil
		}
		if err != nil {
			return nil, ErrNoTrackerAnswer
		}
	}
	dirs := map[string]bool{}
	for _, d := range Directions {
		dirs[d] = true
	}
	out := map[int]PlaceAnswer{}
	for _, a := range raw.Entries {
		if a.I < 0 || a.I >= len(cands) {
			continue
		}
		if _, seen := out[a.I]; seen {
			continue
		}
		if !a.Place {
			out[a.I] = PlaceAnswer{I: a.I}
			continue
		}
		name := strings.Trim(strings.Join(strings.Fields(a.Name), " "), `"*.`)
		if name == "" {
			name = strings.TrimSpace(cands[a.I].Title)
		}
		if r := []rune(name); len(r) > maxPlaceNameRune {
			name = string(r[:maxPlaceNameRune])
		}
		if name == "" {
			out[a.I] = PlaceAnswer{I: a.I}
			continue
		}
		if !namedBy(name, cands[a.I]) { // a place the entry mentions, not the one it is about
			out[a.I] = PlaceAnswer{I: a.I}
			continue
		}
		p := PlaceAnswer{I: a.I, Place: true, Name: name, Dir: strings.ToLower(strings.TrimSpace(a.Dir))}
		if !dirs[p.Dir] {
			p.Dir = ""
		}
		if in := strings.Trim(strings.Join(strings.Fields(a.Inside), " "), `"*.`); in != "" && !strings.EqualFold(in, name) && mentions(cands[a.I], in) {
			p.Inside = in
		}
		for _, n := range a.Near {
			nn := strings.Join(strings.Fields(n.Name), " ")
			if nn == "" || strings.EqualFold(nn, name) || len(p.Near) == maxNear {
				continue
			}
			m := n.Minutes
			if m <= 0 {
				m = defaultMinutes
			}
			p.Near = append(p.Near, NearInfo{Name: nn, Minutes: min(m, maxPlaceMinutes)})
		}
		out[a.I] = p
	}
	return out, nil
}

// mentions says whether an entry names a place, as whole words and ignoring a leading "the".
func mentions(c PlaceCandidate, name string) bool {
	words := placeWords(name)
	return len(words) > 0 && containsRun(placeWords(strings.Join(append([]string{c.Title, c.Content}, c.Keys...), " ")), words)
}

// namedBy says whether a place name comes from the entry itself: it and the entry's title or
// one of its keys contain one another (ignoring case and a leading "the"), so "Gludio" names
// "Gludio and Gludin" and "The Wasteland" names an entry keyed "Wasteland", but "Giran" does
// not name an entry about coin and trade.
func namedBy(name string, c PlaceCandidate) bool {
	norm := func(s string) string {
		s = strings.ToLower(strings.Join(strings.Fields(s), " "))
		return strings.TrimPrefix(s, "the ")
	}
	n := norm(name)
	for _, k := range append([]string{c.Title}, c.Keys...) {
		k = norm(k)
		if len([]rune(k)) < 3 {
			continue
		}
		if strings.Contains(k, n) || strings.Contains(n, k) {
			return true
		}
	}
	return false
}
