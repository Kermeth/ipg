package prompt

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"ipg/internal/llm"
	"ipg/internal/mapread"
)

// Matching places read off a map picture (or already on the map) with the world's lore
// entries: which entry describes each place, and the place's right spelling. Go finds the
// candidates by name (LoreCandidates); an exact name needs no model; the call only judges
// the rest, and may only choose a spelling the lore uses.

// LoreName is a lore entry as the matcher sees it: its names and the gist of its text.
type LoreName struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Names []string `json:"names"` // title, place name and keys
	Gist  string   `json:"gist"`
}

// LoreMatchPlace is one place to match and the entries that may describe it.
type LoreMatchPlace struct {
	Name       string     `json:"name"`
	Candidates []LoreName `json:"candidates"`
}

// LoreMatchInput is one batch of places.
type LoreMatchInput struct {
	Places []LoreMatchPlace `json:"places"`
}

// LoreMatchResult is the call's verdict on one place: Place indexes the input's places,
// Entry is the entry's id ("" for none), Name the spelling to use.
type LoreMatchResult struct {
	Place int    `json:"place"`
	Entry string `json:"entry"`
	Name  string `json:"name"`
}

// Caps on matching.
const (
	// LoreMatchBatch is how many places one call judges.
	LoreMatchBatch = 12
	// MaxLoreCandidates is how many entries a place is offered.
	MaxLoreCandidates = 3
	// LoreMatchMaxTokens holds a batch's answer.
	LoreMatchMaxTokens = 900
)

// ErrNoLoreMatch is an answer with no verdicts in it.
var ErrNoLoreMatch = errors.New("no matches in the answer")

// LoreMatchTask opens the call's instructions.
const LoreMatchTask = "You match the names of places on a story world's map with the entries of its lorebook"

// genericPlaceWords say what kind of place it is, not which: they never make a candidate.
var genericPlaceWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the of and a an at in on to de la le du
		castle village town city fortress fort forest lake valley cave caves temple tower island isle plains plain
		harbor harbour port ruins ruin hill hills mountain mountains river swamp field fields garden gate gateway
		outpost camp nest lair stronghold keep manor shrine tomb necropolis catacomb catacombs canyon pass road
		bridge sea bay coast beach waterfall falls mine mines zone region territory north south east west northern
		southern eastern western great old new upper lower`) {
		genericPlaceWords[w] = true
	}
}

// LoreCandidates finds the entries that may describe a place: exact is the index of an entry
// one of whose names is the place's name (-1 for none), and cands up to max others, best
// first, that are near spellings of it or share a distinctive word with it (weighted by how
// rare the word is among the entries' names).
func LoreCandidates(place string, entries []LoreName, max int) (exact int, cands []int) {
	key := mapread.Key(place)
	exact = -1
	if key == "" {
		return exact, nil
	}
	freq := map[string]int{}
	for _, e := range entries {
		seen := map[string]bool{}
		for _, n := range e.Names {
			for _, w := range strings.Fields(mapread.Key(n)) {
				if !seen[w] {
					seen[w] = true
					freq[w]++
				}
			}
		}
	}
	type scored struct {
		i     int
		score float64
	}
	var all []scored
	for i, e := range entries {
		best := 0.0
		for _, n := range e.Names {
			k := mapread.Key(n)
			if k == "" {
				continue
			}
			if k == key {
				if exact < 0 {
					exact = i
				}
				best = math.Inf(1)
				break
			}
			s := 0.0
			if mapread.SameLabel(k, key) {
				s = 3
			}
			for _, w := range strings.Fields(key) {
				if len(w) < 3 || genericPlaceWords[w] || !slices.Contains(strings.Fields(k), w) {
					continue
				}
				s += 1 + math.Log(float64(len(entries)+1)/float64(freq[w]+1))
			}
			best = math.Max(best, s)
		}
		if best > 0 && !math.IsInf(best, 1) {
			all = append(all, scored{i, best})
		}
	}
	slices.SortStableFunc(all, func(a, b scored) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	for _, s := range all {
		if len(cands) == max {
			break
		}
		if s.i != exact {
			cands = append(cands, s.i)
		}
	}
	return exact, cands
}

// BuildLoreMatch asks which candidate entry, if any, describes each place, and its spelling.
func BuildLoreMatch(in LoreMatchInput) ([]llm.Message, string) {
	system := LoreMatchTask + ". The names were read off a map picture and may be misspelled or cut short. " +
		"For each place, say which of its candidate entries describes that same place, or none if none does " +
		"(an entry about a people, a person or a whole region is not the place; a castle is not its town). " +
		"Give the place's name as it should be written: the entry's spelling when it is the same place, else the " +
		"name as given.\nAnswer JSON: {\"matches\": [{\"place\": \"P1\", \"entry\": \"E1\" or \"none\", \"name\": \"...\"}, ...]}, " +
		"one item per place."
	var b strings.Builder
	var placeIDs, entryIDs []string
	n := 0
	for i, p := range in.Places {
		pid := fmt.Sprintf("P%d", i+1)
		placeIDs = append(placeIDs, `"\"`+pid+`\""`)
		fmt.Fprintf(&b, "%s: %s\n", pid, p.Name)
		for _, c := range p.Candidates {
			n++
			eid := fmt.Sprintf("E%d", n)
			entryIDs = append(entryIDs, `"\"`+eid+`\""`)
			names := strings.Join(c.Names, ", ")
			fmt.Fprintf(&b, "  %s: %s (names: %s): %s\n", eid, c.Title, names, c.Gist)
		}
		if len(p.Candidates) == 0 {
			b.WriteString("  (no candidates)\n")
		}
	}
	entryIDs = append(entryIDs, `"\"none\""`)
	grammar := `root ::= "{" ws "\"matches\":" ws "[" ws (item ("," ws item)*)? ws "]" ws "}"
item ::= "{" ws "\"place\":" ws place "," ws "\"entry\":" ws entry "," ws "\"name\":" ws str ws "}"
place ::= ` + strings.Join(placeIDs, " | ") + `
entry ::= ` + strings.Join(entryIDs, " | ") + `
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: strings.TrimRight(b.String(), "\n")},
	}, grammar
}

// ParseLoreMatch reads the verdicts. An entry must be one of that place's candidates; a name
// must be the place's own or one of the chosen entry's names (written as the entry writes
// it), else the place keeps its name. The first verdict on a place wins.
func ParseLoreMatch(answer string, in LoreMatchInput) ([]LoreMatchResult, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return nil, ErrNoLoreMatch
	}
	body := s[i:]
	whole := body
	if j := strings.LastIndex(body, "}"); j >= 0 {
		whole = body[:j+1]
	}
	var raw struct {
		Matches []struct {
			Place string `json:"place"`
			Entry string `json:"entry"`
			Name  string `json:"name"`
		} `json:"matches"`
	}
	if json.Unmarshal([]byte(whole), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(body)), &raw) != nil {
		return nil, ErrNoLoreMatch
	}
	// E ids run on across the batch's places.
	entryOf := map[string]LoreName{}
	ownerOf := map[string]int{}
	n := 0
	for pi, p := range in.Places {
		for _, c := range p.Candidates {
			n++
			eid := fmt.Sprintf("E%d", n)
			entryOf[eid], ownerOf[eid] = c, pi
		}
	}
	out := []LoreMatchResult{}
	done := map[int]bool{}
	for _, m := range raw.Matches {
		var pi int
		if _, err := fmt.Sscanf(strings.TrimSpace(m.Place), "P%d", &pi); err != nil || pi < 1 || pi > len(in.Places) {
			continue
		}
		pi--
		if done[pi] {
			continue
		}
		done[pi] = true
		place := in.Places[pi]
		r := LoreMatchResult{Place: pi, Name: place.Name}
		e, ok := entryOf[strings.TrimSpace(m.Entry)]
		if !ok || ownerOf[strings.TrimSpace(m.Entry)] != pi {
			out = append(out, r) // none, or another place's entry
			continue
		}
		r.Entry = e.ID
		want := mapread.Key(m.Name)
		for _, n := range e.Names {
			if mapread.Key(n) == want && want != "" {
				r.Name = strings.TrimSpace(n)
				break
			}
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil, ErrNoLoreMatch
	}
	return out, nil
}
