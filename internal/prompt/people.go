package prompt

import (
	"fmt"
	"strings"

	"ipg/internal/llm"
)

// The people pass reads lorebook entries once and says which describe one person who could
// walk into a scene: someone alive in the world now who could talk with the player. Gods,
// the dead, legends, peoples, factions, families and kinds of creature are not offered. Such
// a person is offered as cast, and fleshed out into a card only when the user picks them.

// PeopleInput is one people reading as the replay bench records it.
type PeopleInput struct {
	WorldName  string
	Candidates []PlaceCandidate
}

// PersonAnswer is what the model said about one entry, by its index in the batch.
type PersonAnswer struct {
	I      int    `json:"i"`
	Person bool   `json:"person"`
	Name   string `json:"name"`
	// At is where the entry says they live or are found, in its words; "" when it does not.
	At string `json:"at"`
}

// Limits on one batch.
const (
	PeopleBatch      = 12
	PeopleMaxTokens  = 900
	peopleContentCap = 420
	maxPersonAtRune  = 60
)

// BuildPeople assembles one batch of the people pass.
func BuildPeople(worldName string, cands []PlaceCandidate) ([]llm.Message, string) {
	system := strings.Join([]string{
		"You read a roleplay world's lorebook and pick out the entries that describe one single person who could meet " +
			"the player in a scene today: a named individual, alive in the world now, who could talk with them " +
			"(a ruler, a merchant, a knight, a witch, a talking dragon with a name). A named robot, construct or animal " +
			"companion who talks counts, and so does a living villain or rival with a life of their own.",
		"Not a person for this: gods, demigods and spirits that are worshipped; anyone dead, missing or long gone; " +
			"legends and figures of history or of a past era (\"from the old era\", \"one of the first heroes\"), even " +
			"when the entry tells of their deeds; monsters, beasts, mutants and war machines met as foes in combat, even " +
			"named ones; peoples and races, factions, guilds, orders, houses and families; kinds of creature " +
			"(\"goblins\", \"the wyverns\"); places, items, weapons, events and topics.",
		"Judge each entry by what it is about, which its title usually says. An entry about a place, a faction or a " +
			"topic is not a person even when it names people: \"The Thieves' Guild\" is not its guildmaster, a " +
			"kingdom is not its king. Only an entry that is mostly about the person themselves (who they are, how " +
			"they look, what they want) counts.",
		"An entry about two or three people at once (twins, a trio) is not a person either.",
		"When unsure, answer person false: a missing person costs little, a wrong one clutters the cast.",
		"For each entry answer, as JSON, by its number:",
		"- person: true or false.",
		"- name: for a person, their name as the entry's own title or keys write it (\"Mira Vance\", not \"Mira's past\" " +
			"or a sentence), never the name of someone else it mentions.",
		"- at: for a person, the place where the entry says they live or can be found, by its name as the entry " +
			"writes it, or \"\" if it does not say.",
		"Non-persons get person false, an empty name and at \"\".",
	}, "\n")
	var u strings.Builder
	if worldName != "" {
		u.WriteString("World: " + worldName + "\n\n")
	}
	for i, c := range cands {
		content := strings.Join(strings.Fields(c.Content), " ")
		if r := []rune(content); len(r) > peopleContentCap {
			content = string(r[:peopleContentCap]) + "…"
		}
		keys := c.Keys
		if len(keys) > 5 {
			keys = keys[:5]
		}
		fmt.Fprintf(&u, "%d. %s (keys: %s)\n%s\n\n", i, c.Title, strings.Join(keys, ", "), content)
	}
	u.WriteString(`Answer with {"entries":[{"i":0,"person":...,"name":...,"at":...}, ...]} covering every number.`)
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, peopleGrammar(len(cands))
}

func peopleGrammar(n int) string {
	idx := make([]string, n)
	for i := range n {
		idx[i] = fmt.Sprintf(`"%d"`, i)
	}
	return strings.Join([]string{
		`root ::= "{" ws "\"entries\":" ws "[" ws ( entry ( "," ws entry )* )? ws "]" ws "}"`,
		`entry ::= "{" ws "\"i\":" ws idx "," ws "\"person\":" ws bool "," ws "\"name\":" ws str "," ws "\"at\":" ws str ws "}"`,
		`idx ::= ` + strings.Join(idx, " | "),
		`bool ::= "true" | "false"`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`,
	}, "\n")
}

// ParsePeople reads the answer as untrusted text, leniently ("yes" for true, a quoted index).
// Answers for unknown indexes are dropped and the first answer for an index wins. A person
// needs a name that comes from the entry's own title or keys (the title stands in for a
// blank one) and reads as a name, not a role or a group ("the guards").
func ParsePeople(answer string, cands []PlaceCandidate) (map[int]PersonAnswer, error) {
	var raw struct {
		Entries []struct {
			I      looseInt  `json:"i"`
			Person looseBool `json:"person"`
			Name   looseText `json:"name"`
			At     looseText `json:"at"`
		} `json:"entries"`
	}
	if !decodeObject(answer, &raw) {
		return nil, ErrNoTrackerAnswer
	}
	out := map[int]PersonAnswer{}
	for _, a := range raw.Entries {
		i := int(a.I)
		if i < 0 || i >= len(cands) {
			continue
		}
		if _, seen := out[i]; seen {
			continue
		}
		out[i] = personAnswer(i, bool(a.Person), string(a.Name), string(a.At), cands[i])
	}
	return out, nil
}

// personAnswer applies the guards to one entry's answer.
func personAnswer(i int, person bool, name, at string, c PlaceCandidate) PersonAnswer {
	no := PersonAnswer{I: i}
	if !person {
		return no
	}
	name = strings.Trim(strings.Join(strings.Fields(name), " "), `"*.`)
	if name == "" {
		name = strings.TrimSpace(c.Title)
	}
	if name == "" || len([]rune(name)) > maxPlaceNameRune || !namedBy(name, c) || !looksNamed(name) {
		return no
	}
	if ClassifyName(name).Kind != MentionPerson || possessive(name) || several(name) {
		return no
	}
	at = strings.Trim(strings.Join(strings.Fields(at), " "), `"*.`)
	if r := []rune(at); len(r) > maxPersonAtRune || strings.EqualFold(at, name) {
		at = ""
	}
	return PersonAnswer{I: i, Person: true, Name: name, At: at}
}

// possessive says a name is something of somebody's ("Einhasad's temple", "Mira's past"):
// the entry is about that thing, not the person.
func possessive(name string) bool {
	l := strings.ToLower(name)
	return strings.Contains(l, "'s ") || strings.Contains(l, "’s ") || strings.HasSuffix(l, "'s") || strings.HasSuffix(l, "’s")
}

// several says a name lists more than one person: "Grassy, Woody, Bricky", "Ana & Bea".
func several(name string) bool {
	l := " " + strings.ToLower(name) + " "
	return strings.ContainsAny(name, ",&/+") || strings.Contains(l, " and ") || strings.Contains(l, " y ")
}
