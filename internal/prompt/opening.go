package prompt

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"ipg/internal/llm"
)

// OpeningInput is what the story's first message is written from. The world, the place, the
// player's card, lore and memory reach the model through the preset as on any turn; this is
// only the instruction that goes last.
type OpeningInput struct {
	PlayerName string
	// Hint is the user's own wish for the opening, if they gave one.
	Hint string
	// Present are the characters in the scene, as the setup call placed them.
	Present []OpeningChar
	// Now is the story clock (world.Clock.String()), which the opening must agree with, or "".
	Now string
}

// OpeningChar is one character the opening may use.
type OpeningChar struct {
	Name  string
	Core  string
	Where string // their place on the map, or "" when offstage
	// Note is what the player knows of them beyond the core (mood, how they regard the
	// player, how they have changed); only the scene cards read it.
	Note string
}

// OpeningNudge is the instruction that asks the narrator for the story's first message.
func OpeningNudge(in OpeningInput) string {
	p := in.PlayerName
	var b strings.Builder
	b.WriteString("[Begin the story. Write its opening scene for " + p + ": where they are and what it " +
		"looks, sounds and smells like, the time of day, and something happening that draws " + p +
		" in: a person, a problem, a rumour or a choice. Use the world, the place and the lore above, and " +
		"what " + p + "'s card says about them. ")
	if in.Now != "" {
		b.WriteString("It is now " + in.Now + ": the time of day must agree. ")
	}
	if len(in.Present) > 0 {
		b.WriteString("Already here: " + opening(in.Present) + ". Bring each of them in as their card " +
			"has them, and leave their spoken lines to their own turns. ")
	}
	if h := strings.TrimSpace(in.Hint); h != "" {
		b.WriteString("The player asks for this opening, where \"I\" and \"my character\" are " + p + ": " + strings.TrimRight(h, ".") + ". ")
	}
	b.WriteString("End on a moment that leaves " + p + " something to answer or do. Do not write " + p +
		"'s words, choices or thoughts.]")
	return b.String()
}

func opening(cs []OpeningChar) string {
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		s := c.Name
		if c.Core != "" {
			s += " (" + c.Core + ")"
		}
		if c.Where != "" {
			s += ", at " + c.Where
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

// SetupInput is what the opening's setup call chooses from: where the story opens and who is
// there with the player. The app applies the choice before the narrator writes, so the map
// and the scene match the opening.
type SetupInput struct {
	WorldName        string
	WorldDescription string
	PlayerName       string
	PlayerAbout      string
	Hint             string
	// Places are the map's places to open at; empty when the scene already has one.
	Places []string
	// Here is the scene's place when it already has one.
	Here   string
	People []OpeningChar
}

// Setup is the setup call's choice, every name one of the input's.
type Setup struct {
	Place string
	With  []string
}

// Caps on the setup call.
const (
	MaxSetupPlaces = 80
	MaxSetupWith   = 2
	SetupMaxTokens = 120
)

// BuildSetup assembles the setup call: a short grammar-constrained choice.
func BuildSetup(in SetupInput) ([]llm.Message, string) {
	places := in.Places
	if len(places) > MaxSetupPlaces {
		places = places[:MaxSetupPlaces]
	}
	system := "You set up the first scene of a roleplay story. Choose where it opens and which of the " +
		"cast are there with " + in.PlayerName + " (at most " + strconv.Itoa(MaxSetupWith) + ", or nobody). " +
		"Follow the player's wish when there is one; otherwise choose a place and company that make a " +
		"good, lively start for these people. Answer with JSON only: " +
		`{"place": "<one of the places, exactly as written>", "with": ["<names>"]}`
	var u strings.Builder
	world := in.WorldName
	if d := strings.TrimSpace(in.WorldDescription); d != "" {
		world += ": " + firstSentence(d)
	}
	u.WriteString("World: " + world + "\n")
	if a := firstSentence(in.PlayerAbout); a != "" {
		u.WriteString(in.PlayerName + ", the player: " + a + "\n")
	}
	if h := strings.TrimSpace(in.Hint); h != "" {
		u.WriteString("The player's wish for the opening: " + h + "\n")
	}
	if len(places) > 0 {
		u.WriteString("\nPlaces: " + strings.Join(places, ", ") + "\n")
	} else if in.Here != "" {
		u.WriteString("\nThe story opens at " + in.Here + "; answer that place.\n")
	}
	if len(in.People) > 0 {
		u.WriteString("\nCast:\n")
		for _, c := range in.People {
			u.WriteString("- " + opening([]OpeningChar{c}) + "\n")
		}
	}
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, setupGrammar(places, in.Here, in.People)
}

func setupGrammar(places []string, here string, people []OpeningChar) string {
	lit := func(names []string) string {
		alts := make([]string, 0, len(names))
		for _, n := range names {
			q, _ := json.Marshal(n)
			alts = append(alts, gbnfLiteral(string(q)))
		}
		return strings.Join(alts, " | ")
	}
	if len(places) == 0 {
		places = []string{here}
	}
	place := `place ::= ` + lit(places)
	if here == "" && len(places) == 1 && places[0] == "" {
		place = `place ::= "\"\""`
	}
	names := make([]string, len(people))
	for i, c := range people {
		names[i] = c.Name
	}
	with := `with ::= "[" ws "]"`
	if len(names) > 0 {
		with = `with ::= "[" ws ( name ( "," ws name )? )? ws "]"` + "\nname ::= " + lit(names)
	}
	return strings.Join([]string{
		`root ::= "{" ws "\"place\":" ws place "," ws "\"with\":" ws with ws "}"`,
		place,
		with,
		`ws ::= [ \t\n]*`,
	}, "\n")
}

// ParseSetup reads the setup answer as untrusted text, keeping only names from the input
// (matched without regard to case). A place outside the list, or none, comes back "".
func ParseSetup(answer string, in SetupInput) Setup {
	var raw struct {
		Place string   `json:"place"`
		With  []string `json:"with"`
	}
	s := strings.TrimSpace(answer)
	if i := strings.Index(s, "{"); i >= 0 {
		s = s[i:]
	}
	if json.Unmarshal([]byte(s), &raw) != nil {
		if j := strings.LastIndex(s, "}"); j < 0 || json.Unmarshal([]byte(s[:j+1]), &raw) != nil {
			_ = json.Unmarshal([]byte(llm.CloseJSON(s)), &raw)
		}
	}
	var out Setup
	for _, p := range in.Places {
		if strings.EqualFold(strings.TrimSpace(raw.Place), p) {
			out.Place = p
			break
		}
	}
	for _, w := range raw.With {
		for _, c := range in.People {
			if strings.EqualFold(strings.TrimSpace(w), c.Name) && !slices.Contains(out.With, c.Name) && len(out.With) < MaxSetupWith {
				out.With = append(out.With, c.Name)
			}
		}
	}
	return out
}
