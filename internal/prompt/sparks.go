package prompt

import (
	"encoding/json"
	"strconv"
	"strings"

	"ipg/internal/llm"
)

// Sparks: one grammar-constrained call proposes three people who could join the world, each
// pulled a different way (SparkDirections), with a map place and a bond as app state. The
// chosen one is invented in full by BuildConceive.

// SparkDirections are the three pulls, in the order the cards come back. Fixed, as the scene
// cards' are, because a small model asked for three ideas writes one idea three times.
var SparkDirections = []string{"belongs", "bond", "trouble"}

// Caps on the sparks.
const (
	SparksMaxTokens = 700
	maxSparkPitch   = 400
	maxSparkBond    = 160
	maxSparkPlaces  = 40
	// The lore's gists are capped tightly: they ride on every press.
	maxSparkLore      = 16
	maxSparkGist      = 100
	maxSparkGistTotal = 1200
	// MaxSparkLoreText caps the lore the wish activates, sent whole.
	MaxSparkLoreText = 1600
	maxSparkCastLine = 30
)

// SparkPlace is a map place, with how many of the cast live there.
type SparkPlace struct {
	Name      string
	Residents int
}

// SparksInput is what the sparks are proposed from.
type SparksInput struct {
	WorldName        string
	WorldDescription string
	PlayerName       string
	// Hint is the user's wish, if any ("someone from the north", "a villain").
	Hint string
	// Traits are rolled ingredients in plain words, if the user rolled any.
	Traits  []string
	Places  []SparkPlace
	Cast    []OpeningChar
	Threads []string
	// Lore lists the world's lore entries with a one-sentence gist each, for flavour.
	Lore []SparkLore
	// LoreText is the lore the user's wish and traits activate, in full (capped by the caller
	// at MaxSparkLoreText). Entries in it are left out of Lore.
	LoreText string
}

// SparkLore is a lore entry as the sparks see it: its title and the gist of its content.
type SparkLore struct {
	Title string
	Gist  string
}

// LoreGist is the first sentence of a lore entry's content, cut to the sparks' cap.
func LoreGist(content string) string {
	return clipText(firstSentence(content), maxSparkGist)
}

// SparkCard is one proposed person. Place and With are the input's names, or "".
type SparkCard struct {
	Direction string `json:"direction"`
	Emoji     string `json:"emoji"`
	Name      string `json:"name"`
	Pitch     string `json:"pitch"`
	Place     string `json:"place"`
	With      string `json:"with"`
	Bond      string `json:"bond"`
}

// sparkPlaces are the places a spark may name: empty ones first, capped.
func sparkPlaces(in SparksInput) []SparkPlace {
	var empty, lived []SparkPlace
	for _, p := range in.Places {
		if p.Residents == 0 {
			empty = append(empty, p)
		} else {
			lived = append(lived, p)
		}
	}
	out := append(empty, lived...)
	if len(out) > maxSparkPlaces {
		out = out[:maxSparkPlaces]
	}
	return out
}

// BuildSparks assembles the call that proposes three people.
func BuildSparks(in SparksInput) ([]llm.Message, string) {
	texts := []string{in.WorldDescription, in.Hint, in.LoreText}
	for _, l := range in.Lore {
		texts = append(texts, l.Gist)
	}
	for _, c := range in.Cast {
		texts = append(texts, c.Core)
	}
	lang := storyLanguage(append(texts, in.Threads...)...)
	system := "You help a player add people to their roleplay world. Propose three new characters, one per " +
		"direction, in this order:\n" +
		"1. belongs: someone who lives or works at one of the places, best one where nobody lives yet, and gives it life.\n" +
		"2. bond: someone tied to a person already in the cast (family, old friend, rival, debt, lover), or to {{user}} " +
		"if the cast is empty.\n" +
		"3. trouble: someone who brings conflict: the face behind an open thread, a schemer, a threat, a temptation.\n" +
		"For each give an emoji, a proper name that suits the world and is not already in the cast, and a pitch of one " +
		"or two sentences saying who they are and what they want, specific enough to build a character from. Also give " +
		"place (one of the places exactly as written, or \"\"), with (a cast name exactly as written, {{user}}, or \"\") " +
		"and bond (who they are to that person, a few words, or \"\"). Make the three truly different people. Follow the " +
		"player's wish when there is one, each card in its own direction; work the given traits into one of them. " +
		"Write the pitches and bonds " + inLanguage(lang, "in the language the world is written in") +
		"; names and places stay exactly as written. " +
		`Answer with JSON only: {"cards": [{"emoji": "", "name": "", "pitch": "", "place": "", "with": "", "bond": ""}, ...three]}`
	var u strings.Builder
	world := strings.TrimSpace(in.WorldName)
	if d := strings.TrimSpace(in.WorldDescription); d != "" {
		world += ": " + d
	}
	u.WriteString("World: " + world + "\n")
	u.WriteString("{{user}} is " + in.PlayerName + ", the player's own character.\n")
	if lines := sparkLoreLines(in.Lore); len(lines) > 0 {
		u.WriteString("\nThe world's lore covers:\n" + strings.Join(lines, "\n") + "\n")
	}
	if l := strings.TrimSpace(in.LoreText); l != "" {
		u.WriteString("\nWhat the lore says about the player's wish:\n" + l + "\n")
	}
	places := sparkPlaces(in)
	if len(places) > 0 {
		var ps []string
		for _, p := range places {
			if p.Residents == 0 {
				ps = append(ps, p.Name+" (nobody lives here)")
			} else {
				ps = append(ps, p.Name+" ("+strconv.Itoa(p.Residents)+" live here)")
			}
		}
		u.WriteString("\nPlaces: " + strings.Join(ps, ", ") + "\n")
	}
	if len(in.Cast) > 0 {
		u.WriteString("\nCast:\n")
		for i, c := range in.Cast {
			if i == maxSparkCastLine {
				break
			}
			line := "- " + c.Name
			if c.Core != "" {
				line += " (" + c.Core + ")"
			}
			if c.Where != "" {
				line += ", at " + c.Where
			}
			u.WriteString(line + "\n")
		}
	}
	if len(in.Threads) > 0 {
		u.WriteString("\nOpen threads: " + strings.Join(in.Threads, "; ") + "\n")
	}
	if len(in.Traits) > 0 {
		u.WriteString("\nTraits to work in: " + strings.Join(in.Traits, "; ") + "\n")
	}
	if h := strings.TrimSpace(in.Hint); h != "" {
		u.WriteString("\nThe player's wish: " + h + "\n")
	}
	u.WriteString(strings.TrimSpace(languageReminder(lang)))
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, sparksGrammar(places, in.Cast)
}

// sparkLoreLines renders the lore list within its caps: at most maxSparkLore entries and
// maxSparkGistTotal runes of gists, after which entries go by title alone.
func sparkLoreLines(lore []SparkLore) []string {
	var out []string
	budget := maxSparkGistTotal
	for _, l := range lore {
		if len(out) == maxSparkLore {
			break
		}
		t := strings.TrimSpace(l.Title)
		if t == "" {
			continue
		}
		g := clipText(l.Gist, maxSparkGist)
		if n := len([]rune(g)); g != "" && n <= budget {
			budget -= n
			t += ": " + g
		}
		out = append(out, "- "+t)
	}
	return out
}

func sparksGrammar(places []SparkPlace, cast []OpeningChar) string {
	lit := func(names []string) string {
		alts := []string{`"\"\""`}
		for _, n := range names {
			q, _ := json.Marshal(n)
			alts = append(alts, gbnfLiteral(string(q)))
		}
		return strings.Join(alts, " | ")
	}
	pn := make([]string, len(places))
	for i, p := range places {
		pn[i] = p.Name
	}
	cn := []string{"{{user}}"}
	for i, c := range cast {
		if i == maxSparkCastLine {
			break
		}
		cn = append(cn, c.Name)
	}
	return strings.Join([]string{
		`root ::= "{" ws "\"cards\":" ws "[" ws card "," ws card "," ws card ws "]" ws "}"`,
		`card ::= "{" ws "\"emoji\":" ws str "," ws "\"name\":" ws str "," ws "\"pitch\":" ws str "," ws ` +
			`"\"place\":" ws place "," ws "\"with\":" ws with "," ws "\"bond\":" ws str ws "}"`,
		"place ::= " + lit(pn),
		"with ::= " + lit(cn),
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`,
	}, "\n")
}

// ParseSparks reads the answer as untrusted text. A card keeps only the input's place and
// cast names (anything else becomes ""), a bond only with somebody, and a name only if it
// is nobody's in the cast or the player's. A card with no pitch is dropped; cards take the
// directions in order.
func ParseSparks(answer string, in SparksInput) []SparkCard {
	var raw struct {
		Cards []struct {
			Emoji string `json:"emoji"`
			Name  string `json:"name"`
			Pitch string `json:"pitch"`
			Place string `json:"place"`
			With  string `json:"with"`
			Bond  string `json:"bond"`
		} `json:"cards"`
	}
	decodeObject(answer, &raw)
	var out []SparkCard
	for i, c := range raw.Cards {
		if i >= len(SparkDirections) {
			break
		}
		pitch := clipText(c.Pitch, maxSparkPitch)
		if pitch == "" {
			continue
		}
		card := SparkCard{Direction: SparkDirections[i], Emoji: sceneEmoji(c.Emoji), Pitch: pitch}
		name := CardName(clipText(strings.Trim(c.Name, `"*_ `), 60))
		taken := SameName(name, in.PlayerName)
		for _, m := range in.Cast {
			taken = taken || SameName(name, m.Name)
		}
		if !taken {
			card.Name = name
		}
		for _, p := range in.Places {
			if strings.EqualFold(strings.TrimSpace(c.Place), p.Name) {
				card.Place = p.Name
			}
		}
		switch w := strings.TrimSpace(c.With); {
		case BondIsPlayer(w):
			card.With = "{{user}}"
		default:
			for _, m := range in.Cast {
				if strings.EqualFold(w, m.Name) {
					card.With = m.Name
				}
			}
		}
		if card.With != "" {
			card.Bond = clipText(c.Bond, maxSparkBond)
		}
		out = append(out, card)
	}
	return out
}
