package prompt

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"ipg/internal/llm"
)

// Ending a scene: one grammar-constrained call proposes ways the next scene could open, one per
// brief, each saying as app state where it is, how much time has passed and who is there. The
// app applies the chosen card exactly as it applies travel and the story's opening, then the
// narrator writes the opening from its pitch (SceneNudge). A card may also open somewhere the map
// lacks (NewPlace) or bring somebody with no card yet (Newcomer); the app draws the place and
// invents the person before the scene begins. The player's own wish ("Just begin") is read by
// one more call (BuildSceneWish) into the same app state.
//
// **Go decides what each card is about; the model only dramatises it.** The first brief is
// "follow" (what comes next from how the scene ended); the others are hooks the app picked from
// its own state (an open thread, a want, a miss coming back, ...) with the facts about them.
// Asked for ideas of its own, a small model wrote "a priest alone at the altar watching incense
// smoke" (TestLiveSceneHooks measured 1.8 of 5 for specific and appealing).

// SceneDirections are the briefs used when the app has no hooks: fixed rather than left to the
// model, since a small model asked for three different ideas writes one idea three times.
var SceneDirections = []string{"follow", "character", "complication"}

// Hook kinds: what a brief asks the scene to be built around.
const (
	HookFollow       = "follow"
	HookThread       = "thread"
	HookRumour       = "rumour"
	HookWant         = "want"
	HookBond         = "bond"
	HookMiss         = "miss"
	HookStranger     = "stranger"
	HookAbsent       = "absent"
	HookMeet         = "meet"
	HookPlace        = "place"
	HookCharacter    = "character"
	HookComplication = "complication"
)

// SceneHook is one brief: what a card is built around. Every fact in it is something the player
// could know, since the player reads the card.
type SceneHook struct {
	// Key is stable across presses ("thread:<id>"), so the app can skip hooks already shown.
	Key  string `json:"key"`
	Kind string `json:"kind"`
	// Label is what the card shows it pulls on ("Odo's debt to Varek"), "" for follow.
	Label string `json:"label"`
	// People are the cast (or, for a stranger, the uncarded person) it is about.
	People []string `json:"people"`
	// Place is where it points, a listed place or "".
	Place string   `json:"place"`
	Facts []string `json:"facts"`
	// Shape is the kind of scene it asks for (one of SceneShapes), or "" to let the brief set it.
	Shape string `json:"shape"`
}

// Scene shapes: what kind of scene a card is, chosen in Go apart from what it is about, so that
// three cards are not three confrontations. The player can ask for one (a mood chip).
const (
	ShapeAction    = "action"
	ShapeMystery   = "mystery"
	ShapeCozy      = "cozy"
	ShapeRomance   = "romance"
	ShapeComedy    = "comedy"
	ShapeDiscovery = "discovery"
	ShapeFestivity = "festivity"
	ShapeDrama     = "drama"
)

// SceneShapes lists every shape, in the order the screen shows them.
var SceneShapes = []string{ShapeCozy, ShapeRomance, ShapeComedy, ShapeFestivity, ShapeDiscovery, ShapeMystery, ShapeDrama, ShapeAction}

// shapeAsk is what each shape asks the scene to be like, and what pulls the player in.
var shapeAsk = map[string]string{
	ShapeAction:    "an action scene: something physical is already under way (a chase, a fight, an escape, a race against the clock), and {{user}} is in it.",
	ShapeMystery:   "a mystery scene: a clue, a secret or a strange detail turns up, and something invites {{user}} to look closer.",
	ShapeCozy:      "a warm, unhurried scene: a meal, a chore, a fire, a moment of rest shared with someone, with small talk that matters and nobody threatening anyone. It ends on an invitation, a question or a kindness.",
	ShapeRomance:   "a scene of attraction and closeness: a look held too long, a touch, a dance, a private moment with someone who matters to {{user}}. It ends on an invitation or a question that is hard to answer coolly.",
	ShapeComedy:    "a light, funny scene: a mishap, a misunderstanding, an animal, a boast gone wrong, something absurd that {{user}} is caught up in. Nobody is in real danger.",
	ShapeDiscovery: "a scene of exploring and wonder: somewhere {{user}} has not been, or something there seen for the first time, inviting a closer look.",
	ShapeFestivity: "a lively scene among people: a festival, a market day, a wedding, a game, a crowd at a celebration, where {{user}} is drawn in.",
	ShapeDrama:     "a scene of feelings between people: a confession, a quarrel, an apology, a secret told, a reconciliation, played out face to face with {{user}}.",
}

// hookAsk is what each kind of brief asks of its scene.
var hookAsk = map[string]string{
	HookFollow:       "What happens next, straight from how the scene ended: someone acts on its loose end, and {{user}} has something to answer.",
	HookThread:       "This open thread moves now: a new lead, a chance, a person or a place brings it into the scene.",
	HookRumour:       "{{user}} hears of this for the first time, or runs into it.",
	HookWant:         "{{name}} acts on this want now, and it draws {{user}} in.",
	HookBond:         "This bond is the heart of the scene: {{name}} and {{user}} share something that brings them closer, or strains what they have.",
	HookMiss:         "This failure comes back: someone who saw or heard it, or what it broke or let slip, catches up with {{user}}. Build on what came of it, not on the object.",
	HookStranger:     "{{name}}, talked about but never met, turns up in person with a reason of their own (bring them as a newcomer under that name).",
	HookAbsent:       "{{name}}, not seen for a while, crosses {{user}}'s path again with a reason of their own.",
	HookMeet:         "{{name}}, one of the cast whom {{user}} has not met yet, comes into {{user}}'s life with a reason of their own.",
	HookPlace:        "The scene opens at {{place}}, where the story has not been yet, and shows {{user}} what is there.",
	HookCharacter:    "A turn about someone in the cast: their bond with {{user}}, a want, a secret or a wound, played out in front of {{user}}.",
	HookComplication: "Something unexpected happens: an open thread pulls, someone turns up, or a plan goes sideways.",
}

// briefs are the input's briefs, or the fixed directions when it has none.
func briefs(in SceneCardsInput) []SceneHook {
	if len(in.Briefs) > 0 {
		return in.Briefs
	}
	out := make([]SceneHook, len(SceneDirections))
	for i, d := range SceneDirections {
		out[i] = SceneHook{Key: d, Kind: d}
	}
	return out
}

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
	// MaxCardNewcomers bounds the people a card may bring who have no card yet; MaxWishNewcomers
	// those the player's own wish may ask for.
	MaxCardNewcomers = 1
	MaxWishNewcomers = 2
	// MaxWishWith bounds the cast a wish may name.
	MaxWishWith        = 4
	SceneWishMaxTokens = 400
	maxNewPlaceName    = 60
	maxNewPlaceAbout   = 400
	maxNewcomerName    = 40
	maxNewcomerIdea    = 300
	maxSceneMentioned  = 8
	maxSceneWays       = 40
	// DefaultNewPlaceMinutes is the way to a new place when the model gives no time;
	// MaxNewPlaceMinutes caps it (ten hours).
	DefaultNewPlaceMinutes = 20
	// DefaultInsideMinutes is the same for a place inside a listed one.
	DefaultInsideMinutes = 1
	MaxNewPlaceMinutes   = 600
)

// NewPlace is a place a new scene opens at that is not on the map yet.
type NewPlace struct {
	Name  string `json:"name"`
	About string `json:"about"`
	// Inside is the map place it is part of (a room of a house, a shop in a town), or "".
	Inside string `json:"inside"`
	// Near is the map place it lies beside, or "" for beside here.
	Near string `json:"near"`
	// Dir is which way it lies from Near, as a world compass key ("n", "se", …), or "".
	Dir string `json:"dir"`
	// Minutes is the way from Near.
	Minutes int `json:"minutes"`
}

// SceneWay is a way on the map between two listed places, so a new place can be put beside the
// right one: Dir is the way To lies from From, as the prompts write it ("north-east"), or "".
type SceneWay struct {
	From, To string
	Minutes  int
	Dir      string
}

// Newcomer is somebody a new scene brings who has no card yet; the app invents them when the
// scene begins.
type Newcomer struct {
	Name string `json:"name"`
	// Idea is who they are, in a sentence.
	Idea string `json:"idea"`
}

// ScenePlace is a place a new scene may open at, with how far it is from here.
type ScenePlace struct {
	Name string
	// Minutes is the quickest journey from here; -1 when no way leads there.
	Minutes int
	// Inside is the listed name of the place holding it, or "".
	Inside string
}

// SceneCardsInput is what the cards are proposed from.
type SceneCardsInput struct {
	WorldName  string
	WorldRules string `json:",omitempty"`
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
	// Ways are the map's connections between listed places.
	Ways []SceneWay
	// Cast is everyone but the player; Where is "here", a place name, or "" when offstage.
	Cast    []OpeningChar
	Threads []string
	// Recent is the end of the scene that is ending, oldest first, as "Name: text".
	Recent []string
	// Mentioned are people the story keeps bringing up who have no card yet (Core is what
	// it said of them); a newcomer may be one of them.
	Mentioned []OpeningChar
	// StorySoFar are the latest scene summaries the player witnessed, oldest first.
	StorySoFar []string
	// Briefs are the cards to write, one each, in order; empty means SceneDirections.
	Briefs []SceneHook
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
	// NewPlace, when set, is where the scene opens instead of Place.
	NewPlace  *NewPlace  `json:"newPlace"`
	Newcomers []Newcomer `json:"newcomers"`
	// Hook is the brief it was written to (its Kind is Direction).
	Hook SceneHook `json:"hook"`
}

// BuildSceneCards assembles the call that proposes one card per brief. The craft rules come
// first because the model's habit, left alone, is a tableau: someone alone, waiting, in a mood.
func BuildSceneCards(in SceneCardsInput) ([]llm.Message, string) {
	p := in.PlayerName
	places := sceneplaces(in)
	bs := briefs(in)
	n := strconv.Itoa(len(bs))
	lang := sceneLanguage(in, bs)
	system := "You are the story's director, pitching the next scene of a roleplay to its player, who plays " + p + ". " +
		"The current scene has ended. Write " + n + " pitches, one for each brief at the end, in order.\n\n" +
		"A good pitch:\n" +
		"- opens in the middle of something already happening, with " + p + " there and able to act;\n" +
		"- is built from this story: its people, places, objects and unfinished business, by name, never generic;\n" +
		"- has one concrete detail you could see or hear (an object, a sound, a mark, a smell);\n" +
		"- gives " + p + " a reason to care: something to gain, protect, enjoy, learn or feel, as its shape asks; not every scene is a threat;\n" +
		"- ends on a beat " + p + " wants to answer, and its last sentence is that beat: a question put to " + p + ", an invitation, an offer, a hand held out, a dare, a discovery within reach, a door kicked in. Someone pointing at something, or watching, is not a beat.\n" +
		"A brief may give a shape: the kind of scene it is. The shape is how the brief plays, never instead of it: the scene still turns on the brief's own people, objects and business by name, and a light shape finds its warmth or fun in them, not in a new incident. Write it in that mood, and never turn a warm, funny or romantic shape into a threat.\n" +
		"Only the follow pitch may open where and when this scene ended; every other pitch opens at another place, or hours later, or both, so no two pitches share a place and a time. " +
		"It is two or three sentences in the present tense, showing only what can be seen and heard: nobody's private " +
		"thoughts, and never what " + p + " says, does, feels or decides. Never a scene of someone alone, waiting or " +
		"brooding; never a nameless stranger when the story has a name; never a summary of mood. Avoid these words: " +
		"\"a quiet moment\", \"tension hangs\", \"little do they know\", \"mysterious\", \"reflects\", \"unaware\", \"ominous\".\n\n" +
		"For each pitch also give: an emoji; a title (under 8 words, plain text, as specific as the pitch); where it " +
		"opens (one of the places, exactly as written); how many hours have passed since this scene (0 for straight on, " +
		"8 for a night's sleep, more for longer; they must agree with the pitch and the time now: a breakfast scene after " +
		"an evening needs the hours until morning); and who of the cast is there (at most " + strconv.Itoa(MaxSceneWith) +
		", names exactly as written; whoever the pitch names). Keep the world, the people and what has happened " +
		"consistent. Follow the player's wish when there is one: each pitch takes its brief as the twist. " +
		"A pitch may open somewhere the places lack (newPlace: its name, a sentence about it, the listed place it is inside when it is a part of one " +
		"(a room of a house, a shop in a town), else \"\", the listed place it lies " +
		"near, which way it lies from there (a compass direction, or \"\" if nothing says) and the minutes from there; " +
		"place is then ignored) or bring one person who is not in the cast (newcomers: a name that fits the world and a " +
		"sentence of who they are). Do that only when the brief or the player's wish asks for it, or the story truly " +
		"needs it; otherwise newPlace is null and newcomers is []. Somebody the story has mentioned who has no card yet " +
		"comes as a newcomer under that name.\n" +
		"Write titles, pitches and sentences " + inLanguage(lang, "in the language the story is written in") +
		"; names and places stay exactly as written.\n" +
		`Answer with JSON only: {"cards": [{"emoji": "", "title": "", "pitch": "", "place": "", "newPlace": null, "hours": 0, "with": [], "newcomers": []}, ...` + n + `]}`
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: sceneFacts(in, places) + briefText(bs, p) + strings.TrimSpace(languageReminder(lang))},
	}, sceneGrammar(places, in.Cast, len(bs))
}

// briefText lists the briefs after the facts, nearest to where the answer starts.
func briefText(bs []SceneHook, player string) string {
	var u strings.Builder
	u.WriteString("\nBriefs, one pitch each:\n")
	for i, b := range bs {
		ask := hookAsk[b.Kind]
		if ask == "" {
			ask = hookAsk[HookComplication]
		}
		name := player
		if len(b.People) > 0 {
			name = b.People[0]
		}
		place := b.Place
		if place == "" {
			place = "a place"
		}
		fill := strings.NewReplacer("{{user}}", player, "{{name}}", name, "{{place}}", place).Replace
		u.WriteString(strconv.Itoa(i+1) + ". " + b.Kind)
		if b.Label != "" {
			u.WriteString(": " + b.Label)
		}
		u.WriteString(". " + fill(ask) + "\n")
		if sa := shapeAsk[b.Shape]; sa != "" {
			u.WriteString("   Shape: " + b.Shape + ", " + fill(sa) + "\n")
		}
		for _, f := range b.Facts {
			u.WriteString("   - " + f + "\n")
		}
		if b.Place != "" {
			u.WriteString("   - It points at " + b.Place + ".\n")
		}
	}
	return u.String()
}

// sceneFacts is the user message the scene calls share: the world, the time, the wish, the
// places, the cast, the people with no card, the threads and how the scene ended.
func sceneFacts(in SceneCardsInput, places []ScenePlace) string {
	p := in.PlayerName
	var u strings.Builder
	u.WriteString("World: " + in.WorldName + "\n" + rulesFacts(in.WorldRules))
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
			var about []string
			if pl.Name == in.Here {
				about = append(about, "here")
			} else if pl.Minutes > 0 {
				about = append(about, strconv.Itoa(pl.Minutes)+" minutes away")
			}
			if pl.Inside != "" {
				about = append(about, "inside "+pl.Inside)
			}
			if len(about) > 0 {
				ps = append(ps, pl.Name+" ("+strings.Join(about, ", ")+")")
			} else {
				ps = append(ps, pl.Name)
			}
		}
		u.WriteString("\nPlaces: " + strings.Join(ps, ", ") + "\n")
	}
	if ways := sceneWays(in, places); len(ways) > 0 {
		u.WriteString("Ways between them: " + strings.Join(ways, "; ") + "\n")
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
			if note := c.Note; note != "" {
				line += "; " + note
			}
			u.WriteString(line + "\n")
		}
	}
	if ms := in.Mentioned; len(ms) > 0 {
		if len(ms) > maxSceneMentioned {
			ms = ms[:maxSceneMentioned]
		}
		u.WriteString("\nMentioned in the story, with no card yet:\n")
		for _, m := range ms {
			line := "- " + m.Name
			if c := clipText(m.Core, 160); c != "" {
				line += ": " + c
			}
			u.WriteString(line + "\n")
		}
	}
	if len(in.Threads) > 0 {
		u.WriteString("\nOpen threads: " + strings.Join(in.Threads, "; ") + "\n")
	}
	if len(in.StorySoFar) > 0 {
		u.WriteString("\nThe story so far, scene by scene:\n")
		for _, l := range in.StorySoFar {
			u.WriteString("- " + l + "\n")
		}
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
	return u.String()
}

// sceneWays writes the map's ways between listed places, those touching here first, capped:
// "Giran – Dion, 120 minutes (Dion lies north)".
func sceneWays(in SceneCardsInput, places []ScenePlace) []string {
	listed := map[string]bool{}
	for _, p := range places {
		listed[p.Name] = true
	}
	var near, rest []string
	for _, w := range in.Ways {
		if !listed[w.From] || !listed[w.To] {
			continue
		}
		line := w.From + " – " + w.To + ", " + strconv.Itoa(w.Minutes) + " minutes"
		if w.Dir != "" {
			line += " (" + w.To + " lies " + w.Dir + ")"
		}
		if in.Here != "" && (w.From == in.Here || w.To == in.Here) {
			near = append(near, line)
		} else {
			rest = append(rest, line)
		}
	}
	out := append(near, rest...)
	if len(out) > maxSceneWays {
		out = out[:maxSceneWays]
	}
	return out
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

func sceneGrammar(places []ScenePlace, cast []OpeningChar, n int) string {
	cards := "card" + strings.Repeat(` "," ws card`, max(n, 1)-1)
	return strings.Join(append([]string{
		`root ::= "{" ws "\"cards\":" ws "[" ws ` + cards + ` ws "]" ws "}"`,
		`card ::= "{" ws "\"emoji\":" ws str "," ws "\"title\":" ws str "," ws "\"pitch\":" ws str "," ws ` +
			`"\"place\":" ws place "," ws "\"newPlace\":" ws newplace "," ws "\"hours\":" ws hours "," ws ` +
			`"\"with\":" ws with "," ws "\"newcomers\":" ws newcomers ws "}"`,
	}, sceneRules(places, cast, MaxSceneWith, MaxCardNewcomers)...), "\n")
}

// sceneRules are the grammar rules the scene calls share: place, newplace, with, newcomers and
// the scalars.
func sceneRules(places []ScenePlace, cast []OpeningChar, maxWith, maxNew int) []string {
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
		with = `with ::= "[" ws ( name ( "," ws name ){0,` + strconv.Itoa(maxWith-1) + `} )? ws "]"` + "\nname ::= " + lit(names)
	}
	newcomers := `newcomers ::= "[" ws ( newcomer ( "," ws newcomer ){0,` + strconv.Itoa(maxNew-1) + `} )? ws "]"`
	if maxNew <= 1 {
		newcomers = `newcomers ::= "[" ws newcomer? ws "]"`
	}
	return []string{
		place,
		`newplace ::= "null" | "{" ws "\"name\":" ws str "," ws "\"about\":" ws str "," ws "\"inside\":" ws holder "," ws ` +
			`"\"near\":" ws place "," ws "\"dir\":" ws dir "," ws "\"minutes\":" ws hours ws "}"`,
		`holder ::= "\"\"" | place`,
		dirRule(),
		with,
		newcomers,
		`newcomer ::= "{" ws "\"name\":" ws str "," ws "\"idea\":" ws str ws "}"`,
		`hours ::= [0-9] [0-9]? [0-9]?`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`,
	}
}

// ParseSceneCards reads the answer as untrusted text. Each card keeps only names from the
// input; a place outside the list becomes here (or nowhere), hours are clamped and fitted to the
// pitch's time words (fitSceneHours), and a card with no pitch is dropped. Cards take the briefs in order.
func ParseSceneCards(answer string, in SceneCardsInput) []SceneCard {
	bs := briefs(in)
	var raw struct {
		Cards []struct {
			Emoji string   `json:"emoji"`
			Title string   `json:"title"`
			Pitch string   `json:"pitch"`
			Place string   `json:"place"`
			Hours float64  `json:"hours"`
			With  []string `json:"with"`
			rawGrowth
		} `json:"cards"`
	}
	decodeLoose(answer, &raw)
	var out []SceneCard
	for i, c := range raw.Cards {
		if i >= len(bs) {
			break
		}
		pitch := clipText(c.Pitch, maxScenePitch)
		if pitch == "" {
			continue
		}
		card := SceneCard{
			Direction: bs[i].Kind,
			Hook:      bs[i],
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
		card.With = sceneWith(c.With, in, MaxSceneWith)
		c.rawGrowth.apply(&card, in, MaxSceneWith, MaxCardNewcomers)
		out = append(out, card)
	}
	return out
}

// decodeLoose reads an answer's JSON object as untrusted text: from its first brace, cut at its
// last, or closed when truncated.
func decodeLoose(answer string, v any) {
	s := strings.TrimSpace(answer)
	if i := strings.Index(s, "{"); i >= 0 {
		s = s[i:]
	}
	if json.Unmarshal([]byte(s), v) != nil {
		if j := strings.LastIndex(s, "}"); j < 0 || json.Unmarshal([]byte(s[:j+1]), v) != nil {
			_ = json.Unmarshal([]byte(llm.CloseJSON(s)), v)
		}
	}
}

// sceneWith keeps an answer's cast names, as the input spells them, at most max.
func sceneWith(names []string, in SceneCardsInput, max int) []string {
	out := []string{}
	for _, w := range names {
		for _, m := range in.Cast {
			if strings.EqualFold(strings.TrimSpace(w), m.Name) && !slices.Contains(out, m.Name) && len(out) < max {
				out = append(out, m.Name)
			}
		}
	}
	return out
}

// rawGrowth is what a scene answer says about somewhere or someone new.
type rawGrowth struct {
	NewPlace  *rawNewPlace `json:"newPlace"`
	Newcomers []struct {
		Name string `json:"name"`
		Idea string `json:"idea"`
	} `json:"newcomers"`
}

type rawNewPlace struct {
	Name    string  `json:"name"`
	About   string  `json:"about"`
	Inside  string  `json:"inside"`
	Near    string  `json:"near"`
	Dir     string  `json:"dir"`
	Minutes float64 `json:"minutes"`
}

// apply puts on the card what is truly new. A new place already on the map is that place, one
// with no name is nothing, its "near" must be a listed place (else here) and its way is
// clamped. One said to be inside a listed place is not the same as a room of another: a second
// house may have a kitchen too. A newcomer named like one of the cast is that person, joining
// With while there is room; the player, a blank name and a repeat are dropped.
func (g rawGrowth) apply(card *SceneCard, in SceneCardsInput, maxWith, maxNew int) {
	if np := g.NewPlace; np != nil {
		name := newPlaceName(np.Name)
		known, inside := "", listedPlace(np.Inside, in).Name
		for _, p := range in.Places {
			if strings.EqualFold(p.Name, name) && (inside == "" || p.Inside == "" || lies(p, inside, in)) {
				known = p.Name
			}
		}
		switch {
		case name == "":
		case known != "":
			card.Place = known
		default:
			near := cmp.Or(listedPlace(np.Near, in).Name, in.Here)
			minutes := int(np.Minutes)
			if minutes <= 0 {
				minutes = DefaultNewPlaceMinutes
				if inside != "" {
					minutes = DefaultInsideMinutes
				}
			}
			card.NewPlace = &NewPlace{Name: name, About: clipText(np.About, maxNewPlaceAbout), Inside: inside, Near: near,
				Dir: CompassKey(np.Dir), Minutes: min(minutes, MaxNewPlaceMinutes)}
		}
	}
	card.Newcomers = []Newcomer{}
	for _, n := range g.Newcomers {
		name := strings.Trim(clipText(n.Name, maxNewcomerName), `"*_ .`)
		if name == "" || SameName(name, in.PlayerName) {
			continue
		}
		cast := ""
		for _, m := range in.Cast {
			if SameName(name, m.Name) {
				cast = m.Name
			}
		}
		if cast != "" {
			if !slices.Contains(card.With, cast) && len(card.With) < maxWith {
				card.With = append(card.With, cast)
			}
			continue
		}
		if len(card.Newcomers) >= maxNew || slices.ContainsFunc(card.Newcomers, func(o Newcomer) bool { return SameName(o.Name, name) }) {
			continue
		}
		card.Newcomers = append(card.Newcomers, Newcomer{Name: name, Idea: clipText(n.Idea, maxNewcomerIdea)})
	}
}

// BuildSceneWish assembles the call that reads the player's own wish for the next scene
// (in.Hint) into app state: where it opens (a listed place, or a new one), who of the cast is
// there, and anybody it asks for who has no card yet. The time is the player's, chosen on the
// screen.
func BuildSceneWish(in SceneCardsInput) ([]llm.Message, string) {
	p := in.PlayerName
	places := sceneplaces(in)
	here := "the place " + p + " is at now"
	if in.Here == "" {
		here = `""`
	}
	system := "You are the story's director. The current scene of a roleplay has ended, and the player has said how " +
		"the next one should open. Read the wish and set the scene up exactly as it asks, as data:\n" +
		"- where: the place the wish says the scene opens at, copied in the wish's own words (\"the old mill\", " +
		"\"Mira's house\"), whether or not it is one of the places; a place the wish needs but does not name gets a " +
		"name that fits the world. \"\" when the wish says nothing of where: it then opens at " + here + ".\n" +
		"- about: when where is not one of the places, one sentence about it that fits the world and the wish; else \"\".\n" +
		"- inside: the listed place it is a part of (a room of a house, a shop in a town), or \"\" when it stands on its own.\n" +
		"- near: the listed place it lies beside or belongs to (" + here + " when nothing says otherwise).\n" +
		"- dir: which way it lies from near, a compass direction, when the wish or the story says; else \"\".\n" +
		"- minutes: the journey from near to it.\n" +
		"- with: who of the cast is there (at most " + strconv.Itoa(MaxWishWith) + ", names exactly as written): everyone " +
		"the wish names, and those here now unless the wish takes the scene away from them.\n" +
		"- newcomers: people the wish asks for who are not in the cast (at most " + strconv.Itoa(MaxWishNewcomers) + "): " +
		"a name (the wish's own, else one that fits the world) and a sentence of who they are, from the wish. " +
		"Somebody mentioned in the story with no card yet keeps that name. Otherwise [].\n" +
		"Never decide anything for " + p + " beyond what the wish says. Write about and the newcomers' sentences " +
		inLanguage(sceneLanguage(in, nil), "in the language of the wish") + ". " +
		`Answer with JSON only: {"where": "", "about": "", "inside": "", "near": "", "dir": "", "minutes": 0, "with": [], "newcomers": []}`
	// The model copies where from the wish and Go decides whether it is on the map: asked to pick
	// a listed place before saying whether one is new, a small model picks here and writes null.
	grammar := strings.Join(append([]string{
		`root ::= "{" ws "\"where\":" ws str "," ws "\"about\":" ws str "," ws "\"inside\":" ws holder "," ws ` +
			`"\"near\":" ws place "," ws "\"dir\":" ws dir "," ws "\"minutes\":" ws hours "," ws "\"with\":" ws with "," ws ` +
			`"\"newcomers\":" ws newcomers ws "}"`,
	}, sceneRules(places, in.Cast, MaxWishWith, MaxWishNewcomers)...), "\n")
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: sceneFacts(in, places)},
	}, grammar
}

// ParseSceneWish reads the wish call's answer as untrusted text into a card whose pitch is the
// wish. ok is false when the answer is unusable; the app then keeps the scene as it is.
func ParseSceneWish(answer string, in SceneCardsInput) (SceneCard, bool) {
	var raw struct {
		Where   *string  `json:"where"`
		About   string   `json:"about"`
		Inside  string   `json:"inside"`
		Near    string   `json:"near"`
		Dir     string   `json:"dir"`
		Minutes float64  `json:"minutes"`
		Place   *string  `json:"place"`
		With    []string `json:"with"`
		rawGrowth
	}
	decodeLoose(answer, &raw)
	card := SceneCard{Direction: "wish", Emoji: "✨", Pitch: strings.TrimSpace(in.Hint), Place: in.Here, With: []string{}, Newcomers: []Newcomer{}}
	if raw.Where == nil && raw.Place == nil && raw.NewPlace == nil && raw.With == nil && raw.Newcomers == nil {
		return card, false
	}
	if raw.Where != nil {
		// Answers before "where" (kept captures) say place and newPlace instead.
		raw.Place, raw.NewPlace = nil, nil
		holds := listedPlace(raw.Inside, in)
		place, name, near := resolveWhere(*raw.Where, in)
		if p := listedPlace(place, in); holds.Name != "" && p.Inside != "" && !lies(p, holds.Name, in) && !vague(*raw.Where) {
			// The kitchen of another house than the one the map's kitchen is in.
			name = placeCase(whereName(*raw.Where), in)
		}
		if name != "" {
			if rest, of := partOf(name, holds.Name, in); of != "" {
				name, raw.Inside, near = rest, of, of
			} else if n := listedPlace(near, in); n.Name == "" || (holds.Name != "" && !lies(n, holds.Name, in)) {
				near = raw.Near
			}
			raw.NewPlace = &rawNewPlace{Name: name, About: raw.About, Inside: raw.Inside, Near: near, Dir: raw.Dir, Minutes: raw.Minutes}
		} else {
			card.Place = place
		}
	}
	if raw.Place != nil {
		card.Place = cmp.Or(listedPlace(*raw.Place, in).Name, card.Place)
	}
	card.With = sceneWith(raw.With, in, MaxWishWith)
	raw.rawGrowth.apply(&card, in, MaxWishWith, MaxWishNewcomers)
	return card, true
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
	// Now is the story clock once the new scene's time has passed (world.Clock.String()), or "".
	Now string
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
	if in.Now != "" {
		b.WriteString("It is now " + in.Now + ": the time of day must agree. ")
	}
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

// compassWords are the directions the prompts offer, with the world's compass keys.
var compassWords = []struct{ word, key string }{
	{"north", "n"}, {"north-east", "ne"}, {"east", "e"}, {"south-east", "se"},
	{"south", "s"}, {"south-west", "sw"}, {"west", "w"}, {"north-west", "nw"},
}

// CompassKey reads a direction as untrusted text ("North-East", "northeast", "NE") into the
// world's compass key, or "" when it is none.
func CompassKey(dir string) string {
	d := strings.NewReplacer("-", "", " ", "", "_", "").Replace(strings.ToLower(strings.TrimSpace(dir)))
	for _, c := range compassWords {
		if d == c.key || d == strings.ReplaceAll(c.word, "-", "") {
			return c.key
		}
	}
	return ""
}

// dirRule is the grammar of a compass direction, or "" for none.
func dirRule() string {
	alts := []string{`"\"\""`}
	for _, c := range compassWords {
		alts = append(alts, `"\"`+c.word+`\""`)
	}
	return "dir ::= " + strings.Join(alts, " | ")
}

// The words below are in both languages the stories come in: a model answers in the story's.

// vagueWhere are answers for "where" that name no place: the scene stays where it is.
var vagueWhere = []string{"here", "there", "same place", "where we are", "where we were", "where they are",
	"current place", "current location", "nowhere", "none", "unchanged", "unknown", "n a",
	"aquí", "aqui", "aquí mismo", "allí", "alli", "ahí", "allá", "mismo lugar", "mismo sitio", "este lugar", "lugar actual",
	"ubicación actual", "donde estamos", "donde estábamos", "donde están", "donde estaban", "donde está", "ninguno",
	"ninguna", "ningún lugar", "ninguna parte", "sin cambios", "desconocido", "igual"}

// whereLead are words a copied "where" may start with that are not part of the name.
var whereLead = []string{"back to ", "back at ", "to ", "at ", "in ", "into ", "inside ", "on ", "the ", "a ", "an ",
	"here in ", "here at ", "aquí en ", "de vuelta en ", "de vuelta a ", "de vuelta al ", "dentro de ", "dentro del ", "en ", "al ", "hasta ", "hacia "}

// esArticles may start a Spanish answer; "El Paso" and "Las Vegas" keep theirs.
var esArticles = []string{"el", "la", "los", "las", "un", "una", "unos", "unas"}

// resolveWhere decides, in Go, what the wish's place is: a listed place (place), or a new one
// (name, with near when the words name the listed place it belongs to, as in "the docks of
// Giran"). Nothing or a vague answer is here. A listed name said in full, or shortened to whole
// words of it ("the Anchor" for "The Rusty Anchor"), is that place.
func resolveWhere(where string, in SceneCardsInput) (place, name, near string) {
	if vague(where) {
		return in.Here, "", ""
	}
	w := whereName(where)
	key := placeWords(w)
	for _, p := range in.Places {
		if slices.Equal(key, placeWords(p.Name)) {
			return p.Name, "", ""
		}
	}
	// By its own name before what holds it: "the Anchor" is the inn, not "Kitchen (The Rusty Anchor)".
	for _, p := range in.Places {
		if containsRun(placeWords(ownName(p)), key) {
			return p.Name, "", ""
		}
	}
	for _, p := range in.Places {
		if pw := placeWords(p.Name); len(pw) > 0 && containsRun(key, pw) {
			near = p.Name
			break
		}
	}
	return "", placeCase(w, in), near
}

// ownName is a listed place's name without the label that tells it from another of that name.
func ownName(p ScenePlace) string {
	if i := strings.LastIndex(p.Name, " ("); i > 0 && p.Inside != "" && strings.HasSuffix(p.Name, ")") {
		return p.Name[:i]
	}
	return p.Name
}

// lies says whether a listed place is the one named or anywhere inside it.
func lies(p ScenePlace, holder string, in SceneCardsInput) bool {
	for range in.Places { // no further than there are places, should they hold each other
		if p.Name == holder || p.Inside == holder {
			return true
		}
		if p = listedPlace(p.Inside, in); p.Name == "" {
			return false
		}
	}
	return false
}

// vague says whether an answer for "where" names no place.
func vague(where string) bool {
	key := placeWords(whereName(where))
	return len(key) == 0 || slices.Contains(vagueWhere, strings.Join(key, " "))
}

// whereName is an answer for "where" without the words that only lead up to the name.
func whereName(where string) string {
	w := strings.Trim(clipText(where, maxNewPlaceName), "\"'*_ .,;:!?")
	for again := true; again; {
		again = false
		for _, lead := range whereLead {
			if len(w) > len(lead) && strings.EqualFold(w[:len(lead)], lead) {
				w, again = strings.TrimSpace(w[len(lead):]), true
			}
		}
		if art, rest, ok := strings.Cut(w, " "); ok && slices.Contains(esArticles, strings.ToLower(art)) {
			if r, _ := utf8.DecodeRuneInString(rest); art == strings.ToLower(art) || unicode.IsLower(r) {
				w, again = rest, true
			}
		}
	}
	return w
}

// placeCase writes a new place's name as a map does: every word of an all-lowercase one in
// English, the first alone in Spanish.
func placeCase(name string, in SceneCardsInput) string {
	if name == strings.ToLower(name) && sceneLanguage(in, nil) != "Spanish" {
		return titleWords(name)
	}
	r, n := utf8.DecodeRuneInString(name)
	if n == 0 {
		return name
	}
	return string(unicode.ToUpper(r)) + name[n:]
}

// listedPlace is the listed place of that name, or none.
func listedPlace(name string, in SceneCardsInput) ScenePlace {
	for _, p := range in.Places {
		if strings.EqualFold(strings.TrimSpace(name), p.Name) {
			return p
		}
	}
	return ScenePlace{}
}

// besideWords, before "of" or "in", say a place is by another and not a part of it ("north of
// Giran").
var besideWords = []string{"north", "south", "east", "west", "north-east", "north-west", "south-east", "south-west",
	"northeast", "northwest", "southeast", "southwest", "out", "away", "far", "outside", "front", "edge", "side", "back", "outskirts", "left", "right",
	"norte", "sur", "este", "oeste", "noreste", "noroeste", "sureste", "suroeste", "fuera", "afueras", "alrededores", "lejos", "cerca",
	"frente", "delante", "detrás", "lado", "borde", "izquierda", "derecha", "sale", "viene", "camino", "carretera"}

// partWords are parts a place has. "Dion's Cellar" is one; "Dion's Rest" is a name of its own.
var partWords = strings.Fields(`room bedroom bathroom kitchen cellar basement attic loft hall hallway corridor lobby lounge
	library study office chamber chambers quarters pantry larder balcony terrace porch roof rooftop garden gardens yard courtyard
	stable stables barn garage workshop shop store storeroom warehouse vault crypt dungeon cells cell tower gate gates wall walls
	market marketplace square plaza harbour harbor docks dock port pier temple chapel shrine church inn tavern bar street alley
	district quarter park cemetery graveyard bridge well fountain entrance door stage kitchens baths bath house`)

// partOf reads a name that says which listed place it is a part of ("the Gilded Eel's cellar",
// "attic room at the Gilded Eel") into what is left of it and that place. of is "" when the
// words say no such thing. inside is the place the answer itself put it in, or "".
func partOf(name, inside string, in SceneCardsInput) (rest, of string) {
	name = strings.ReplaceAll(name, "’", "'")
	for _, p := range in.Places {
		n := strings.TrimPrefix(strings.ToLower(p.Name), "the ")
		if art, rest, ok := strings.Cut(n, " "); ok && slices.Contains(esArticles, art) {
			n = rest // "la bodega del Ancla Oxidada" for "El Ancla Oxidada"
		}
		n = regexp.QuoteMeta(n)
		if m := regexp.MustCompile(`(?i)^(?:the )?` + n + `'s? (.+)$`).FindStringSubmatch(name); m != nil {
			f := strings.Fields(m[1])
			last := f[len(f)-1]
			if last == strings.ToLower(last) || inside == p.Name || slices.Contains(partWords, strings.ToLower(last)) {
				rest = m[1]
			}
		} else if m := regexp.MustCompile(`(?i)^(.+?) (?:at|in|of|inside|under|beneath|above|del?|en|dentro del?|debajo del?|bajo|encima del?|sobre) (?:the |el |la |los |las )?` + n + `$`).FindStringSubmatch(name); m != nil {
			if f := strings.Fields(strings.ToLower(m[1])); !slices.Contains(besideWords, f[len(f)-1]) {
				rest = m[1]
			}
		}
		if rest = strings.TrimSpace(rest); rest != "" {
			return placeCase(rest, in), p.Name
		}
	}
	return "", ""
}

// placeWords are a place name's words, lowercased, without a leading article (English or
// Spanish) or punctuation.
func placeWords(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
	if len(f) > 1 && (f[0] == "the" || f[0] == "a" || f[0] == "an" || slices.Contains(esArticles, f[0])) {
		f = f[1:]
	}
	return f
}

// containsRun reports whether run appears in words as consecutive whole words.
func containsRun(words, run []string) bool {
	for i := 0; i+len(run) <= len(words); i++ {
		if slices.Equal(words[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

// titleWords capitalises each word of a lowercase name ("old mill" → "Old Mill"), leaving
// short joining words lowercase after the first.
func titleWords(s string) string {
	f := strings.Fields(s)
	for i, w := range f {
		if i > 0 && slices.Contains([]string{"of", "the", "and", "on", "in", "by", "at"}, w) {
			continue
		}
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		f[i] = string(r)
	}
	return strings.Join(f, " ")
}
