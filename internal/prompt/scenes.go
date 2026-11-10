package prompt

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"ipg/internal/llm"
)

// Ending a scene: one grammar-constrained call proposes three ways the next scene could open,
// each pulled a different way (SceneDirections), and each saying as app state where it is,
// how much time has passed and who is there. The app applies the chosen card exactly as it
// applies travel and the story's opening, then the narrator writes the opening from its pitch
// (SceneNudge).

// SceneDirections are the three pulls, in the order the cards come back. They are fixed rather
// than left to the model: a small model asked for three different ideas writes one idea three
// times.
var SceneDirections = []string{"follow", "character", "complication"}

// Caps on the scene cards.
const (
	SceneCardsMaxTokens = 900
	MaxSceneWith        = 3
	// MaxSceneHours bounds a card's time skip: two weeks.
	MaxSceneHours  = 14 * 24
	maxSceneTitle  = 80
	maxScenePitch  = 700
	maxScenePlaces = 60
	maxSceneRecent = 8
	maxSceneLine   = 700
)

// ScenePlace is a place a new scene may open at, with how far it is from here.
type ScenePlace struct {
	Name string
	// Minutes is the quickest journey from here; -1 when no way leads there.
	Minutes int
}

// SceneCardsInput is what the cards are proposed from.
type SceneCardsInput struct {
	WorldName  string
	PlayerName string
	// Hint is the player's wish for the next scene, if they gave one.
	Hint string
	// Now is the story time, as the prompts write it.
	Now string
	// Clock is the same moment in minutes since day 1 began; a card's hours are fitted to the
	// time words of its pitch from it.
	Clock int
	// Here is the scene's place, or "" when it has none.
	Here   string
	Places []ScenePlace
	// Cast is everyone but the player; Where is "here", a place name, or "" when offstage.
	Cast    []OpeningChar
	Threads []string
	// Recent is the end of the scene that is ending, oldest first, as "Name: text".
	Recent []string
}

// SceneCard is one proposed opening. Every name in it is one of the input's.
type SceneCard struct {
	Direction string   `json:"direction"`
	Emoji     string   `json:"emoji"`
	Title     string   `json:"title"`
	Pitch     string   `json:"pitch"`
	Place     string   `json:"place"`
	Hours     int      `json:"hours"`
	With      []string `json:"with"`
}

// BuildSceneCards assembles the call that proposes the three cards.
func BuildSceneCards(in SceneCardsInput) ([]llm.Message, string) {
	p := in.PlayerName
	places := sceneplaces(in)
	system := "You are the story's director. The current scene of a roleplay has ended. Propose three different " +
		"ways the next scene could open for " + p + ", one per direction, in this order:\n" +
		"1. follow: what naturally comes next from how this scene ended.\n" +
		"2. character: a quieter turn about someone in the cast: their bond with " + p + " or with each other, " +
		"a want, a secret or a wound from their card.\n" +
		"3. complication: trouble arrives, an open thread pulls, or something goes wrong.\n" +
		"For each give an emoji, a short evocative title (under 8 words, plain text), and a pitch of two or " +
		"three sentences saying what situation the scene opens on. Every scene opens with " + p + " in it, " +
		"on something " + p + " can see, hear or answer; the pitch shows what happens, never anyone's private " +
		"thoughts, and never what " + p + " says, does or decides. " +
		"Also say where it opens (one of the places, exactly as written), how many hours have passed since this " +
		"scene (0 for straight on, 8 for a night's sleep, more for longer; the hours must agree with the pitch and " +
		"the time now: a breakfast scene after an evening needs the hours until morning), and who of the cast is there (at most " +
		strconv.Itoa(MaxSceneWith) + ", names exactly as written, or nobody). Keep the world, the people and what " +
		"has happened consistent. Make the three truly different: not all at the same place, after the same time, with the " +
		"same people. Follow the player's wish when there is one, each card in its own direction. " +
		`Answer with JSON only: {"cards": [{"emoji": "", "title": "", "pitch": "", "place": "", "hours": 0, "with": []}, ...three]}`
	var u strings.Builder
	u.WriteString("World: " + in.WorldName + "\n")
	if in.Now != "" {
		u.WriteString("Now: " + in.Now + "\n")
	}
	if in.Here != "" {
		u.WriteString(p + " is at " + in.Here + ".\n")
	}
	if h := strings.TrimSpace(in.Hint); h != "" {
		u.WriteString("The player's wish for the next scene: " + h + "\n")
	}
	if len(places) > 0 {
		var ps []string
		for _, pl := range places {
			switch {
			case pl.Name == in.Here:
				ps = append(ps, pl.Name+" (here)")
			case pl.Minutes > 0:
				ps = append(ps, pl.Name+" ("+strconv.Itoa(pl.Minutes)+" minutes away)")
			default:
				ps = append(ps, pl.Name)
			}
		}
		u.WriteString("\nPlaces: " + strings.Join(ps, ", ") + "\n")
	}
	if len(in.Cast) > 0 {
		u.WriteString("\nCast:\n")
		for _, c := range in.Cast {
			line := "- " + c.Name
			if c.Core != "" {
				line += " (" + c.Core + ")"
			}
			switch c.Where {
			case "":
				line += ", away"
			case "here":
				line += ", here now"
			default:
				line += ", at " + c.Where
			}
			u.WriteString(line + "\n")
		}
	}
	if len(in.Threads) > 0 {
		u.WriteString("\nOpen threads: " + strings.Join(in.Threads, "; ") + "\n")
	}
	if recent := in.Recent; len(recent) > 0 {
		if len(recent) > maxSceneRecent {
			recent = recent[len(recent)-maxSceneRecent:]
		}
		u.WriteString("\nHow the scene ended:\n")
		for _, l := range recent {
			if r := []rune(strings.TrimSpace(l)); len(r) > maxSceneLine {
				l = string(r[:maxSceneLine]) + "…"
			}
			u.WriteString(l + "\n")
		}
	}
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, sceneGrammar(places, in.Cast)
}

// sceneplaces are the places a card may open at: here first, then the rest, capped.
func sceneplaces(in SceneCardsInput) []ScenePlace {
	var out []ScenePlace
	for _, p := range in.Places {
		if p.Name == in.Here {
			out = append([]ScenePlace{p}, out...)
		} else {
			out = append(out, p)
		}
	}
	if len(out) > maxScenePlaces {
		out = out[:maxScenePlaces]
	}
	return out
}

func sceneGrammar(places []ScenePlace, cast []OpeningChar) string {
	lit := func(names []string) string {
		alts := make([]string, 0, len(names))
		for _, n := range names {
			q, _ := json.Marshal(n)
			alts = append(alts, gbnfLiteral(string(q)))
		}
		return strings.Join(alts, " | ")
	}
	place := `place ::= "\"\""`
	if len(places) > 0 {
		names := make([]string, len(places))
		for i, p := range places {
			names[i] = p.Name
		}
		place = "place ::= " + lit(names)
	}
	with := `with ::= "[" ws "]"`
	if len(cast) > 0 {
		names := make([]string, len(cast))
		for i, c := range cast {
			names[i] = c.Name
		}
		with = `with ::= "[" ws ( name ( "," ws name ){0,2} )? ws "]"` + "\nname ::= " + lit(names)
	}
	return strings.Join([]string{
		`root ::= "{" ws "\"cards\":" ws "[" ws card "," ws card "," ws card ws "]" ws "}"`,
		`card ::= "{" ws "\"emoji\":" ws str "," ws "\"title\":" ws str "," ws "\"pitch\":" ws str "," ws ` +
			`"\"place\":" ws place "," ws "\"hours\":" ws hours "," ws "\"with\":" ws with ws "}"`,
		place,
		with,
		`hours ::= [0-9] [0-9]? [0-9]?`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`,
	}, "\n")
}

// ParseSceneCards reads the answer as untrusted text. Each card keeps only names from the
// input; a place outside the list becomes here (or nowhere), hours are clamped and fitted to the
// pitch's time words (fitSceneHours), and a card with no pitch is dropped. Cards take the directions in order.
func ParseSceneCards(answer string, in SceneCardsInput) []SceneCard {
	var raw struct {
		Cards []struct {
			Emoji string   `json:"emoji"`
			Title string   `json:"title"`
			Pitch string   `json:"pitch"`
			Place string   `json:"place"`
			Hours float64  `json:"hours"`
			With  []string `json:"with"`
		} `json:"cards"`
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
	var out []SceneCard
	for i, c := range raw.Cards {
		if i >= len(SceneDirections) {
			break
		}
		pitch := clipText(c.Pitch, maxScenePitch)
		if pitch == "" {
			continue
		}
		card := SceneCard{
			Direction: SceneDirections[i],
			Emoji:     sceneEmoji(c.Emoji),
			Title:     strings.Trim(clipText(c.Title, maxSceneTitle), "*_ "),
			Pitch:     pitch,
			Place:     in.Here,
			Hours:     min(max(int(c.Hours), 0), MaxSceneHours),
			With:      []string{},
		}
		journey := 0
		for _, p := range in.Places {
			if strings.EqualFold(strings.TrimSpace(c.Place), p.Name) {
				card.Place = p.Name
				if p.Name != in.Here {
					journey = max(p.Minutes, 0)
				}
				break
			}
		}
		card.Hours = fitSceneHours(card.Title, card.Pitch, card.Hours, in.Clock, journey)
		for _, w := range c.With {
			for _, m := range in.Cast {
				if strings.EqualFold(strings.TrimSpace(w), m.Name) && !slices.Contains(card.With, m.Name) && len(card.With) < MaxSceneWith {
					card.With = append(card.With, m.Name)
				}
			}
		}
		out = append(out, card)
	}
	return out
}

// clipText collapses whitespace and cuts to n runes.
func clipText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

// sceneEmoji keeps a short run of symbols from the start of what the model wrote (an emoji may
// be several code points), or a sparkle when it wrote none.
func sceneEmoji(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) || b.Len() >= 16 {
			break
		}
		b.WriteRune(r)
	}
	if out := b.String(); out != "" && utf8.ValidString(out) {
		return out
	}
	return "✨"
}

// SceneOpeningInput is what the narrator opens a new scene from, once the card (or the
// player's own wish) is applied.
type SceneOpeningInput struct {
	PlayerName string
	// Pitch is the chosen card's pitch, or the player's own wish.
	Pitch string
	// Elapsed is how much time has passed since the last scene, written out ("9 hours"), or "".
	Elapsed string
	Place   string
	Present []OpeningChar
}

// SceneNudge is the instruction that asks the narrator to open the new scene.
func SceneNudge(in SceneOpeningInput) string {
	p := in.PlayerName
	var b strings.Builder
	b.WriteString("[A new scene begins")
	if in.Elapsed != "" {
		b.WriteString(", " + in.Elapsed + " after the last one")
	}
	if in.Place != "" {
		b.WriteString(", at " + in.Place)
	}
	b.WriteString(". Write its opening for " + p + ": set it apart from the scene before, then show where " + p +
		" is, the time of day, and what is happening. ")
	if pitch := strings.TrimSpace(in.Pitch); pitch != "" {
		b.WriteString("The scene opens on this: " + pitch + " ")
	}
	if len(in.Present) > 0 {
		b.WriteString("Here: " + opening(in.Present) + ". Bring each of them in as their card has them, and leave " +
			"their spoken lines to their own turns. ")
	} else {
		b.WriteString("None of the cast is here. ")
	}
	b.WriteString("End on a moment that leaves " + p + " something to answer or do. Do not write " + p +
		"'s words, choices or thoughts.]")
	return b.String()
}
