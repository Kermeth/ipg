package prompt

import (
	"regexp"
	"strings"

	"ipg/internal/llm"
)

// Describing a place on the map from what the story has said of it, or improving the
// description it has. The answer is a BackdropReading, as from a picture: the Map panel offers
// both the same way. A place the player went to by naming it has no description, and is given
// one in the background from how it was narrated.

// DescribePlaceInput is the place and all that is known of it.
type DescribePlaceInput struct {
	WorldName        string
	WorldDescription string
	WorldRules       string `json:",omitempty"`
	Place            string
	// Holder is what the place is inside, if anything.
	Holder      string `json:",omitempty"`
	HolderAbout string `json:",omitempty"`
	// Description and Spots are what it has already.
	Description string   `json:",omitempty"`
	Spots       []string `json:",omitempty"`
	// Wish is what the user asks for, in their own words.
	Wish string `json:",omitempty"`
	// Story is what was written there, each line with its speaker, oldest first.
	Story []string `json:",omitempty"`
	// People are the cast's names: they come and go, so no description holds them.
	People []string `json:",omitempty"`
	Lore   string   `json:",omitempty"`
	// Shape states the answer's shape, for servers that do not enforce the grammar.
	Shape bool `json:",omitempty"`
}

// DescribePlaceMaxTokens bounds the answer.
const DescribePlaceMaxTokens = 500

// DescribePlaceTask opens the system prompt, so the call is recognisable.
const DescribePlaceTask = "You write the standing description of a place in a roleplay's world."

// BuildDescribePlace assembles the call.
func BuildDescribePlace(in DescribePlaceInput) ([]llm.Message, string) {
	story := strings.Join(in.Story, "\n")
	lang := StoryLanguage(in.Description, story)
	if lang == "" {
		lang = StoryLanguage(in.Wish, in.Description, story, in.WorldDescription, in.HolderAbout, in.Lore)
	}
	var s strings.Builder
	s.WriteString(DescribePlaceTask + " It is read on every later visit, whatever the hour or the season, so it holds only " +
		"what is still there then. Answer with JSON only, with these keys:\n" +
		"- description: two to four plain sentences: what kind of place it is, how it is laid out, what stands in it, what it " +
		"smells or sounds like. ")
	if story != "" {
		s.WriteString("Keep the lasting things the story has shown (buildings, furniture, materials, wear) as they were " +
			"shown, and contradict none of them. Leave out what was only so at that moment: the weather, the hour and its light, who was " +
			"there, what anyone did, said, dropped or felt. ")
	}
	s.WriteString("Where little is known, add what such a place in this world would have. No names of people, no story, no " +
		"\"you\", and never what the player does.\n" +
		"- indoors: true when it is under a roof or underground, false when most of it is open to the sky.\n" +
		"- spots: three to five named parts of it where someone could stand apart from the rest, one to four words each " +
		"(\"ticket office\", \"far platform\").")
	if strings.TrimSpace(in.Description) != "" {
		s.WriteString("\nIt has a description already: rework it. Keep every fact in it unless the user asks otherwise, make it " +
			"concrete, and add what the story has shown since.")
	}
	if strings.TrimSpace(in.Wish) != "" {
		s.WriteString("\nWhat the user asks for comes first, over the story and the description.")
	}
	s.WriteString("\nWrite every text " + inLanguage(lang, "in the language of the story") + ".")
	if in.Shape {
		s.WriteString("\n" + `The answer's shape: {"description": "...", "indoors": false, "spots": ["..."]}`)
	}

	var u strings.Builder
	u.WriteString(worldPreamble(in.WorldName, in.WorldDescription, in.WorldRules, in.Lore))
	u.WriteString("The place: " + strings.TrimSpace(in.Place))
	if in.Holder != "" {
		u.WriteString(", inside " + in.Holder)
		if a := clipText(in.HolderAbout, 600); a != "" {
			u.WriteString(" (" + a + ")")
		}
	}
	u.WriteString("\n")
	if d := strings.TrimSpace(in.Description); d != "" {
		u.WriteString("Its description now: " + d + "\n")
	}
	if len(in.Spots) > 0 {
		u.WriteString("Its parts so far: " + strings.Join(in.Spots, ", ") + "\n")
	}
	if story != "" {
		u.WriteString("\nWhat the story has told there:\n" + story + "\n\n")
	}
	if w := strings.TrimSpace(in.Wish); w != "" {
		u.WriteString("The user asks: " + w + "\n")
	}
	u.WriteString("Describe " + strings.TrimSpace(in.Place) + ". " + strings.TrimSpace(languageReminder(lang)))
	return []llm.Message{
		{Role: llm.RoleSystem, Content: s.String()},
		{Role: llm.RoleUser, Content: strings.TrimSpace(u.String())},
	}, backdropReadGrammar
}

// ParseDescribePlace reads the answer as untrusted text. A sentence about one of the cast is
// dropped, since they will not always be there, unless the place is theirs by name or the user's
// own words put them in it.
func ParseDescribePlace(answer string, in DescribePlaceInput) (BackdropReading, error) {
	given := strings.Join([]string{in.Place, in.Holder, in.Description, in.Wish}, "\n")
	var people []*regexp.Regexp
	for _, name := range in.People {
		words := strings.Fields(name)
		if len(words) == 0 {
			continue
		}
		for _, n := range []string{strings.Join(words, " "), words[0]} {
			// "Old Tom" is no reason to drop every "Old".
			if n != name && len([]rune(n)) < 4 {
				continue
			}
			re := regexp.MustCompile(`(?:^|[^\p{L}\p{N}])` + regexp.QuoteMeta(n) + `(?:$|[^\p{L}\p{N}])`)
			if !re.MatchString(given) {
				people = append(people, re)
			}
		}
	}
	out, err := readPlaceAnswer(answer, in.Spots, func(sen string) string {
		for _, re := range people {
			if re.MatchString(sen) {
				return ""
			}
		}
		return sen
	})
	if err == nil && out.Description == "" {
		return BackdropReading{}, ErrNoBackdropReading
	}
	return out, err
}
