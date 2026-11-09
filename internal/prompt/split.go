package prompt

import (
	"encoding/json"
	"strings"

	"ipg/internal/llm"
)

// SplitInput is an imported card to read for the people it is meant to play.
type SplitInput struct {
	Name        string
	Description string
	Personality string
	Scenario    string
	FirstMes    string
}

// Caps on a split: a card of a whole town is still at most MaxSplit people.
const (
	MaxSplit      = 6
	SplitMaxToken = 500
	maxSplitName  = 40
	// splitFirstMes is how much of the greeting the split reads: group cards often introduce
	// their people there.
	splitFirstMes = 1500
)

const splitGrammar = `root ::= "{" ws "\"people\":" ws "[" ws (person ("," ws person)*)? ws "]" ws "}"
person ::= "{" ws "\"name\":" ws str "," ws "\"plays\":" ws ("\"yes\"" | "\"no\"") ws "}"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// BuildSplit asks which characters a card is meant to play: one for most cards, several for
// a card of sisters, a party or a household.
func BuildSplit(in SplitInput) ([]llm.Message, string) {
	system := "You read roleplay character cards. Most describe one character; some describe " +
		"several who each act and speak in the story together (sisters, a party, a household). " +
		"List every named person in the card, as JSON: {\"people\": [{\"name\": \"...\", \"plays\": \"yes\"}, ...]}.\n" +
		"- {{char}} in the card is its own main character: list them by their real name, with plays yes.\n" +
		"- plays yes: the card is meant to play them in its scenes: they are with the main character " +
		"in the story as it starts, with their own personality described.\n" +
		"- plays no: anyone only in someone's past or only mentioned: a former party that betrayed " +
		"them, a dead parent, a ruler, a rival, an ex.\n" +
		"- Never {{user}}, a narrator or a game system.\n" +
		"- Each by their own first name as the card writes it, not the card's title."
	var u strings.Builder
	u.WriteString("Card title: " + strings.TrimSpace(in.Name) + "\n\nDescription:\n" + strings.TrimSpace(in.Description) + "\n")
	if p := strings.TrimSpace(in.Personality); p != "" {
		u.WriteString("\nPersonality:\n" + p + "\n")
	}
	if s := strings.TrimSpace(in.Scenario); s != "" {
		u.WriteString("\nScenario:\n" + s + "\n")
	}
	if f := strings.TrimSpace(in.FirstMes); f != "" {
		if r := []rune(f); len(r) > splitFirstMes {
			f = string(r[:splitFirstMes]) + "…"
		}
		u.WriteString("\nFirst message:\n" + f + "\n")
	}
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, splitGrammar
}

// ParseSplit reads whom the card plays, dropping the player, a narrator, blanks, repeats and
// sentences. A card titled with one of their names alone ("Alise - Betrayed In The Dungeon",
// not "Rhea & Ivy") is that person's card, whatever else the answer lists. Anything
// unreadable is no split (nil).
func ParseSplit(answer, title string) []string {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return nil
	}
	var raw struct {
		People []struct {
			Name  string `json:"name"`
			Plays string `json:"plays"`
		} `json:"people"`
	}
	if json.Unmarshal([]byte(s[i:]), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(s[i:])), &raw) != nil {
		return nil
	}
	var names []string
	for _, p := range raw.People {
		if strings.EqualFold(strings.TrimSpace(p.Plays), "yes") {
			names = append(names, p.Name)
		}
	}
	out := splitNames(names)
	if t := CardName(title); !joinsNames(t) {
		for _, n := range out {
			if SameName(n, t) {
				return []string{n}
			}
		}
	}
	return out
}

// joinsNames says a title names several people ("Rhea & Ivy", "Rhea, Ivy and Bram").
func joinsNames(title string) bool {
	t := " " + strings.ToLower(title) + " "
	for _, j := range []string{"&", " and ", ",", "+", " x ", "/", " y "} {
		if strings.Contains(t, j) {
			return true
		}
	}
	return false
}

// splitNames cleans and caps the names a split found.
func splitNames(in []string) []string {
	var out []string
	for _, n := range in {
		n = CardName(strings.Trim(strings.Join(strings.Fields(n), " "), `"*.`))
		low := strings.ToLower(n)
		if n == "" || BondIsPlayer(n) || low == "narrator" || low == "{{char}}" ||
			len([]rune(n)) > maxSplitName || len(strings.Fields(n)) > 4 || len(out) == MaxSplit {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || SameName(o, n)
		}
		if !dup {
			out = append(out, n)
		}
	}
	return out
}
