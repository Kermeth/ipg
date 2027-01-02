package prompt

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"ipg/internal/dice"
	"ipg/internal/llm"
)

// The arc pass is how characters grow without their cards changing. Once per ended scene, one
// call reads the scene's events (never the transcript) and the people in it with what each
// witnessed, and may give each a reflection (a conclusion of their own, kept as memory), a
// lasting change (fed to the character anchor), opinions of others, an earned knack or scar,
// and a current want. Every item cites the events it comes from, and Go drops anything citing
// nothing, or anything its person did not witness: small models churn, and citations are the
// brake. Most scenes change nobody. The player gets earned tags only, as offers the user
// accepts or declines; the model never decides who the player is.

// ArcInput is one ended scene for the arc pass.
type ArcInput struct {
	PlayerName string
	Place      string
	// Events are the scene's chat events, oldest first; the prompt calls them E1...
	Events []ArcEvent
	// People are the carded characters read this scene, then the player (Player set).
	People []ArcPerson
	// KnownPeople is the cast, so a line can be kept to people of the scene.
	KnownPeople []string
	// Which parts are asked for; a lasting change and a reflection always are.
	Opinions bool
	Tags     bool
	Wants    bool
	// Shape adds the answer's exact shape to the prompt, for servers that do not enforce the
	// grammar (anything but KoboldCpp; see TrackerInput.Shape).
	Shape bool
}

// ArcEvent is one event of the scene.
type ArcEvent struct {
	Text       string
	Importance int
	Characters []string
}

// ArcPerson is someone the pass reads.
type ArcPerson struct {
	Name   string
	Player bool
	Core   string
	// Bonds are their card's bonds, in words ("Odo: her brother").
	Bonds []string
	// Saw indexes Events: what they witnessed.
	Saw []int
	// Lines are their live changes and earned tags; the prompt calls them A1.. across people.
	Lines []ArcLine
	// PriorBreach is shared context for judging restitution. It has no
	// event ID in the current scene and cannot justify a new change.
	PriorBreach string
	Want        string
	// WantFixed keeps the goal as it is: pinned, or newer than the scene being read.
	WantFixed bool `json:",omitempty"`
	// Reflections are their latest earlier conclusions, context only.
	Reflections []string
	Opinions    []ArcOpinion
	// Rolls are their rolls this scene, D1.. across people; PastRolls those of earlier
	// scenes, for the knack tally only.
	Rolls     []ArcRoll
	PastRolls []ArcRoll
	// CardTags are the strengths and weaknesses their card gives; Declined the earned tags
	// the user has turned down for them.
	CardTags []string
	Declined []string
}

// ArcLine is a live change or earned tag.
type ArcLine struct {
	Kind   string // change, knack or scar
	Text   string
	Pinned bool   // protected from replacement, including hand edits
	Toward bool   // the character's current view of the player
	Basis  string // evidence behind that view, if known
}

// PlayerView returns the line a new toward_player would update. Older worlds
// and captures have no marker, so keep the old name-based lookup for them.
func (per ArcPerson) PlayerView(player string) int {
	if player == "" || per.Player || len(per.Lines) == 0 {
		return -1
	}
	for i := len(per.Lines) - 1; i >= 0; i-- {
		if l := per.Lines[i]; l.Kind == ArcKindChange && l.Toward {
			return i
		}
	}
	re := nameRegexp(player)
	for i := len(per.Lines) - 1; i >= 0; i-- {
		if l := per.Lines[i]; l.Kind == ArcKindChange && (re.MatchString(l.Text) || strings.Contains(l.Text, "{{user}}")) {
			return i
		}
	}
	return -1
}

// ArcOpinion is one live opinion.
type ArcOpinion struct {
	Of        string
	Text      string
	Closeness int
}

// ArcRoll is one roll: what was tried and its band (dice.Hit, dice.Partial, dice.Miss).
type ArcRoll struct {
	Action string
	Band   string
}

// Arc line kinds, as the store names them.
const (
	ArcKindChange = "change"
	ArcKindKnack  = "knack"
	ArcKindScar   = "scar"
	ArcKindHeal   = "heal"
)

// How a goal can end.
const (
	WantAchieved = "achieved"
	WantLost     = "lost"
)

// Limits on the arc pass.
const (
	ArcMaxTokensPer = 180
	// MaxArcCast is how many characters one pass reads, besides the player.
	MaxArcCast = 3
	// MaxArcLines is how many lasting changes a character keeps; MaxEarnedTags earned tags.
	MaxArcLines   = 5
	MaxEarnedTags = 2
	// MinArcEvents is the fewest events of a scene someone must have witnessed to be read.
	MinArcEvents = 3
	// MaxArcText caps a change, reflection or opinion; MaxTagText an earned tag; MaxWantText
	// a want.
	MaxArcText  = 160
	MaxTagText  = 40
	MaxWantText = 80
	// MaxOpinionsPerPass caps one person's opinions in one pass.
	MaxOpinionsPerPass = 2
	// MaxOpinionClose bounds an opinion's closeness, as a bond's.
	MaxOpinionClose = 5
	// ScarImportance is the least importance of an event a scar must cite.
	ScarImportance = 7
	// KnackAfter is how many successes at something a knack needs, counting earlier scenes.
	KnackAfter = 3
)

// ArcResult is the parsed answer: one outcome per person something was kept for.
type ArcResult struct {
	People []ArcOutcome `json:"people"`
}

// ArcOutcome is what one person gets. Event indexes point into ArcInput.Events.
type ArcOutcome struct {
	Person int `json:"person"`
	// Impact is the model's own sentence on what the scene did to them (kept for the bench).
	Impact     string     `json:"impact,omitempty"`
	Reflection *ArcCited  `json:"reflection,omitempty"`
	Change     *ArcChange `json:"change,omitempty"`
	// Toward is how they now see the player, kept as a change.
	Toward   *ArcChange   `json:"toward,omitempty"`
	Opinions []ArcOpinOut `json:"opinions,omitempty"`
	Tag      *ArcTag      `json:"tag,omitempty"`
	// WantEnd ends the goal they had; Want is what they are after next.
	WantEnd *ArcWantEnd `json:"wantEnd,omitempty"`
	Want    *ArcCited   `json:"want,omitempty"`
}

// ArcWantEnd is a goal achieved or lost. Text is how that changed them, and may be empty.
type ArcWantEnd struct {
	ArcCited
	How string `json:"how"`
}

// ArcCited is a text and the events it cites.
type ArcCited struct {
	Text   string `json:"text"`
	Events []int  `json:"events"`
}

// ArcChange is a lasting change; Replaces indexes the person's Lines, or -1.
type ArcChange struct {
	ArcCited
	Basis    string `json:"basis,omitempty"` // only for toward_player
	Replaces int    `json:"replaces"`
}

// ArcOpinOut is an opinion of another person of the input (Of indexes People).
type ArcOpinOut struct {
	ArcCited
	Of        int `json:"of"`
	Closeness int `json:"closeness"`
}

// ArcTag is an earned knack or scar, or a healed scar (Heals indexes the person's Lines).
// Roll indexes the person's Rolls, or -1.
type ArcTag struct {
	ArcCited
	Kind  string `json:"kind"`
	Heals int    `json:"heals"`
	Roll  int    `json:"roll"`
}

// Empty reports whether the outcome keeps nothing.
func (o ArcOutcome) Empty() bool {
	return o.Reflection == nil && o.Change == nil && o.Toward == nil && len(o.Opinions) == 0 && o.Tag == nil && o.WantEnd == nil && o.Want == nil
}

// arcIDs numbers lines (A) and rolls (D) across people, in order.
func (in ArcInput) arcIDs() (lines, rolls map[string][2]int) {
	lines, rolls = map[string][2]int{}, map[string][2]int{}
	a, d := 0, 0
	for p, per := range in.People {
		for i := range per.Lines {
			a++
			lines[fmt.Sprintf("A%d", a)] = [2]int{p, i}
		}
		for i := range per.Rolls {
			d++
			rolls[fmt.Sprintf("D%d", d)] = [2]int{p, i}
		}
	}
	return lines, rolls
}

// ArcMaxTokensPerShaped is the per-person reply length off KoboldCpp (ArcInput.Shape): with
// no grammar, Gemma 4 wrote indented JSON and ran out at 170, cutting off the last person.
const ArcMaxTokensPerShaped = 310

// Room for want_end, per person with a goal that may end.
const (
	arcEndTokens       = 80
	arcEndTokensShaped = 100
)

// mayEnd reports whether this scene can end the person's goal.
func (per ArcPerson) mayEnd() bool { return !per.Player && !per.WantFixed && per.Want != "" }

// goals counts the people whose goal may end; with none, want_end is not asked for.
func (in ArcInput) goals() int {
	n := 0
	for _, p := range in.People {
		if in.Wants && p.mayEnd() {
			n++
		}
	}
	return n
}

// ArcMaxTokens is the reply length for an input.
func ArcMaxTokens(in ArcInput) int {
	if in.Shape {
		return 60 + ArcMaxTokensPerShaped*len(in.People) + arcEndTokensShaped*in.goals()
	}
	return 60 + ArcMaxTokensPer*len(in.People) + arcEndTokens*in.goals()
}

// BuildArc assembles the call and its grammar.
func BuildArc(in ArcInput) ([]llm.Message, string) {
	var texts []string
	for _, e := range in.Events {
		texts = append(texts, e.Text)
	}
	lang := StoryLanguage(texts...)
	rules := []string{
		"You keep the long-term memory of a roleplay and follow how its characters grow. Below is one finished " +
			"scene: its events, and the people in it with what each of them saw. Decide, for each person, whether " +
			"this scene changed them in a lasting way. Answer as JSON.",
		"Errands, small talk and what these people usually do together change nobody. But a fight, a rescue, a " +
			"killing, a betrayal, a revelation, a confession, a promise, a loss or a hard choice usually changes the " +
			"people it happens to, and also the people who see it: watching " + in.PlayerName + " kill, spare, save, " +
			"lie or choose, or hearing someone admit what they feel, shows them something they did not know. Write " +
			"that down. Never invent: everything comes from the events that person saw, and every item cites them by " +
			"id (E1, E2, ...).",
		"Write every text (impact, toward_player, change, reflection, opinions, tag, want) " +
			inLanguage(lang, "in the language the events are written in") + ". Names stay exactly as written; ids stay as given.",
		"For each person, in this order:",
		"- impact: first think, in one plain sentence, how this scene has left them: what they now feel or think " +
			"because of what they saw or heard, above all from " + in.PlayerName + " (\"She feels safer with " +
			in.PlayerName + " than she admits.\"), never a retelling of the events. Only if it passed them by, \"nothing " +
			"much\". Whenever it is more than nothing much, the fields after it must keep what lasts of it: " +
			"toward_player, change or opinions.",
		"- toward_player: a bond can still deepen, sour or turn. If unchanged, null. Otherwise choose basis from the " +
			"events witnessed THIS scene, then write text and cites. Keep the basis code exactly as written. " +
			"breach = betrayal or a broken commitment. assurance = only a promise, apology or request for forgiveness. " +
			"amends = repairing the original harm, even at great cost. proof = a kept promise or a new act of loyalty. " +
			"other = another lasting shift.",
		"  Write the decision first in text, then its reason, in one short sentence naming " + in.PlayerName + ". " +
			"What will this person actually do differently when faced with a similar risk? For a breach, name the " +
			"responsibility they will refuse to give. Assurances alone leave existing limits intact. For amends, name a " +
			"real safeguard. Proof can earn responsibility back. Keep the decision specific to the risk and the person. " +
			"Cite the events involving " + in.PlayerName + ". Keep this view out of change.",
		"- change: any other lasting shift in who they are or how they see the world, one short sentence, present " +
			"tense, without their name (\"No longer believes the Watch protects anyone.\"). Not something that happened " +
			"(that is memory) and not a passing mood. If it updates one of their lasting changes, give its id in " +
			"replaces (else null). If nothing lasting changed, null.",
		"- reflection: a conclusion they have privately come to from what they saw, one sentence " +
			"(\"Odo would lie to protect his sister.\"). Only for a real insight, citing at least two events. Else null.",
	}
	if in.Opinions {
		rules = append(rules, "- opinions: what they now think of another person listed here, never "+in.PlayerName+
			" (that is toward_player), only when this scene changed it: of, a short phrase, closeness from -5 (hostile) to 5 (devoted). Else [].")
	}
	if in.Tags {
		rules = append(rules, "- tag: an earned knack or scar that will count in their dice rolls: a phrase of two to "+
			"four words naming what it applies to (\"knife work\", \"shaken by fire\"). A knack needs a success roll "+
			"(cite its D id) at something they keep doing well; a scar needs a failure roll (cite its D id) at a moment "+
			"that mattered. kind heal retires one of their scars (its id in heals) when an event shows them "+
			"overcoming it. Else null.")
	}
	if in.goals() > 0 {
		rules = append(rules, "- want_end: for anyone with a \"Wants now\", where that goal stands after this scene; null for "+
			"the others. now: first, one plain sentence comparing the goal with the events: what they wanted, and whether they "+
			"have it yet. Then how: open = they do not have it yet and it could still happen (a promise, a plan, a clue, a "+
			"failed attempt or partial progress leaves it open, and so does a scene about something else); achieved = an event "+
			"shows they now have what they hoped for; lost = an event makes that impossible for good, or they gave it up "+
			"(finding the one they sought dead, or the thing destroyed, is lost, never achieved). Most scenes leave it open. For open, text is \"\" and cites []. Otherwise text is how "+
			"getting or losing it leaves them, one short sentence, present tense, without their name (achieved: \"Owns the boat at "+
			"last and feels oddly restless.\" lost: \"Has stopped believing the farm can be saved.\"), not repeated in change, and cites are the events that settle it.")
	}
	if in.Wants {
		next := ""
		if in.goals() > 0 {
			next = " After an ending, give a new goal only if the events give them one, never the old one again."
		}
		rules = append(rules, "- want: what they are after now, a few words, only if this scene changed it."+next+" Else null.")
	}
	for _, p := range in.People {
		if p.Player {
			if in.Tags {
				rules = append(rules, in.PlayerName+" is played by the user, and you never decide who they are: for "+
					in.PlayerName+" give only tag; everything else null or [].")
			} else {
				rules = append(rules, in.PlayerName+" is played by the user: give them nothing.")
			}
		}
	}

	if in.Shape {
		rules = append(rules, arcShape(in))
	}

	lineIDs, rollIDs := in.arcIDs()
	idOf := func(m map[string][2]int, p, i int) string {
		for id, at := range m {
			if at == [2]int{p, i} {
				return id
			}
		}
		return ""
	}
	var u strings.Builder
	if in.Place != "" {
		u.WriteString("Place: " + in.Place + "\n")
	}
	u.WriteString("\nEvents:\n")
	for i, e := range in.Events {
		fmt.Fprintf(&u, "E%d. %s (importance %d)\n", i+1, e.Text, e.Importance)
	}
	u.WriteString("\nPeople:\n")
	for p, per := range in.People {
		u.WriteString("\n## " + per.Name)
		if per.Player {
			u.WriteString(" (played by the user)")
		} else if per.Core != "" {
			u.WriteString(": " + per.Core)
		}
		u.WriteString("\n")
		saw := make([]string, 0, len(per.Saw))
		for _, i := range per.Saw {
			saw = append(saw, fmt.Sprintf("E%d", i+1))
		}
		u.WriteString("Saw: " + strings.Join(saw, ", ") + "\n")
		if len(per.Bonds) > 0 {
			u.WriteString("Bonds: " + strings.Join(per.Bonds, "; ") + "\n")
		}
		var changes, tags []string
		view := per.PlayerView(in.PlayerName)
		for i, l := range per.Lines {
			id := idOf(lineIDs, p, i)
			switch l.Kind {
			case ArcKindChange:
				if l.Text == "" {
					continue // reserved by a later scene or another player character
				}
				if i == view {
					id += " (toward " + in.PlayerName + ")"
					if validBasis(l.Basis) && l.Basis != "" {
						id += " [previous basis: " + l.Basis + "]"
					}
				}
				changes = append(changes, id+". "+l.Text)
			default:
				tags = append(tags, id+" ("+l.Kind+") "+l.Text)
			}
		}
		if len(changes) > 0 {
			u.WriteString("Lasting changes so far:\n- " + strings.Join(changes, "\n- ") + "\n")
		}
		if per.PriorBreach != "" {
			u.WriteString("Earlier harm (context only): " + per.PriorBreach + "\n" +
				"Repairing that loss is amends. A promise to do so is only an assurance. Judge only the new events.\n")
		}
		if in.Tags && len(tags) > 0 {
			u.WriteString("Earned tags: " + strings.Join(tags, "; ") + "\n")
		}
		if in.Wants && per.Want != "" {
			u.WriteString("Wants now: " + per.Want)
			if per.WantFixed {
				u.WriteString(" (fixed: nothing ends or changes it)")
			}
			u.WriteString("\n")
		}
		if len(per.Reflections) > 0 {
			u.WriteString("Earlier conclusions:\n- " + strings.Join(per.Reflections, "\n- ") + "\n")
		}
		if in.Opinions && len(per.Opinions) > 0 {
			var ops []string
			for _, o := range per.Opinions {
				ops = append(ops, fmt.Sprintf("%s (%+d): %s", o.Of, o.Closeness, o.Text))
			}
			u.WriteString("Opinions: " + strings.Join(ops, "; ") + "\n")
		}
		if in.Tags && len(per.Rolls) > 0 {
			var rs []string
			for i, r := range per.Rolls {
				rs = append(rs, idOf(rollIDs, p, i)+". "+r.Action+": "+dice.Label(r.Band))
			}
			u.WriteString("Rolls this scene: " + strings.Join(rs, "; ") + "\n")
		}
	}
	u.WriteString("\nAnswer with the JSON object only, one entry per person in the order listed." + languageReminder(lang))

	return []llm.Message{
		{Role: llm.RoleSystem, Content: strings.Join(rules, "\n")},
		{Role: llm.RoleUser, Content: u.String()},
	}, arcGrammar(in)
}

// arcShape spells out what the grammar enforces, for servers that do not enforce it (see
// ArcInput.Shape): the wrapping object, a full entry for the first character, the player's
// entry, and that every item is an object citing ids. Without it Gemma 4 wrote a bare list of
// plain strings, nameless entries and no cites, which the guards rightly drop.
func arcShape(in ArcInput) string {
	var names []string
	first, other, player := "", "", ""
	for _, p := range in.People {
		names = append(names, p.Name)
		switch {
		case p.Player:
			player = p.Name
		case first == "":
			first = p.Name
		case other == "":
			other = p.Name
		}
	}
	cited := `{"text": "...", "cites": ["E1"]}`
	var fields []string
	if first != "" {
		fields = []string{`"name": "` + jsonEscape(first) + `"`, `"impact": "..."`, `"toward_player": {"basis": "other", "text": "...", "cites": ["E1"]}`,
			`"change": {"text": "...", "replaces": null, "cites": ["E1"]}`, `"reflection": {"text": "...", "cites": ["E1", "E2"]}`}
		if in.Opinions {
			op := `[]`
			if other != "" {
				op = `[{"of": "` + jsonEscape(other) + `", "text": "...", "closeness": -2, "cites": ["E1"]}]`
			}
			fields = append(fields, `"opinions": `+op)
		}
		if in.Tags {
			fields = append(fields, `"tag": null`)
		}
		if in.goals() > 0 {
			fields = append(fields, `"want_end": {"now": "...", "how": "open", "text": "", "cites": []}`)
		}
		if in.Wants {
			fields = append(fields, `"want": `+cited)
		}
	}
	entries := []string{}
	if len(fields) > 0 {
		entries = append(entries, "{"+strings.Join(fields, ", ")+"}")
	}
	if player != "" {
		pf := []string{`"name": "` + jsonEscape(player) + `"`, `"impact": "..."`, `"toward_player": null`, `"change": null`, `"reflection": null`}
		if in.Opinions {
			pf = append(pf, `"opinions": []`)
		}
		if in.Tags {
			pf = append(pf, `"tag": {"kind": "knack", "text": "...", "heals": null, "cites": ["D1", "E1"]}`)
		}
		if in.goals() > 0 {
			pf = append(pf, `"want_end": null`)
		}
		if in.Wants {
			pf = append(pf, `"want": null`)
		}
		entries = append(entries, "{"+strings.Join(pf, ", ")+"}")
	}
	lines := []string{
		"Answer with one JSON object of exactly this shape, the same keys in the same order (the values here are only placeholders):",
		`{"people": [` + strings.Join(entries, ", ") + `]}`,
		"- One entry per person, in this order, each starting with its name: " + strings.Join(names, ", ") + ".",
		"- Every item that is not null is an object with its text and a cites list of ids (E for events, D for rolls), " +
			"never a plain string, and the ids go in cites, not in the text. An item without cites is thrown away.",
	}
	if in.goals() > 0 {
		lines = append(lines, `- want_end is null or an object with now, how ("open", "achieved" or "lost"), text and cites.`)
	}
	if in.Tags {
		lines = append(lines, `- tag is null or an object with kind ("knack", "scar" or "heal"), text, heals (an A id or null) and cites.`)
	}
	return strings.Join(lines, "\n")
}

func arcGrammar(in ArcInput) string {
	var names, others []string
	for _, p := range in.People {
		names = append(names, gbnfLiteral(`"`+p.Name+`"`))
		if !p.Player {
			others = append(others, gbnfLiteral(`"`+p.Name+`"`))
		}
	}
	person := `"{" ws "\"name\":" ws name "," ws "\"impact\":" ws str "," ws "\"toward_player\":" ws (view | "null") "," ws "\"change\":" ws (change | "null") "," ws "\"reflection\":" ws (cited | "null")`
	if in.Opinions {
		person += ` "," ws "\"opinions\":" ws opinions`
	}
	if in.Tags {
		person += ` "," ws "\"tag\":" ws (tag | "null")`
	}
	if in.goals() > 0 {
		person += ` "," ws "\"want_end\":" ws (ending | "null")`
	}
	if in.Wants {
		person += ` "," ws "\"want\":" ws (cited | "null")`
	}
	person += ` ws "}"`
	rules := []string{
		`root ::= "{" ws "\"people\":" ws "[" ws ( person ( "," ws person )* )? ws "]" ws "}"`,
		`person ::= ` + person,
		`name ::= ` + strings.Join(names, " | "),
		`other ::= ` + strings.Join(others, " | "),
		`view ::= "{" ws "\"basis\":" ws basis "," ws "\"text\":" ws str "," ws "\"cites\":" ws cites ws "}"`,
		`basis ::= "\"breach\"" | "\"assurance\"" | "\"amends\"" | "\"proof\"" | "\"other\""`,
		`cited ::= "{" ws "\"text\":" ws str "," ws "\"cites\":" ws cites ws "}"`,
		`change ::= "{" ws "\"text\":" ws str "," ws "\"replaces\":" ws ( aid | "null" ) "," ws "\"cites\":" ws cites ws "}"`,
		`opinions ::= "[" ws ( opinion ( "," ws opinion )* )? ws "]"`,
		`opinion ::= "{" ws "\"of\":" ws other "," ws "\"text\":" ws str "," ws "\"closeness\":" ws close "," ws "\"cites\":" ws cites ws "}"`,
		`close ::= "-"? [0-5]`,
		`tag ::= "{" ws "\"kind\":" ws ( "\"knack\"" | "\"scar\"" | "\"heal\"" ) "," ws "\"text\":" ws str "," ws "\"heals\":" ws ( aid | "null" ) "," ws "\"cites\":" ws cites ws "}"`,
		`cites ::= "[" ws ( cid ( "," ws cid )* )? ws "]"`,
		`cid ::= "\"" [ED] [0-9] [0-9]? "\""`,
		`aid ::= "\"A" [0-9] [0-9]? "\""`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		// At most one space: indented JSON spent the reply on whitespace and cut off the goal.
		`ws ::= " "?`,
	}
	if in.goals() > 0 {
		rules = append(rules, `ending ::= "{" ws "\"now\":" ws str "," ws "\"how\":" ws ( "\"open\"" | "\"achieved\"" | "\"lost\"" ) "," ws "\"text\":" ws str "," ws "\"cites\":" ws cites ws "}"`)
	}
	return strings.Join(rules, "\n")
}

type rawArcCited struct {
	How      string          `json:"how"`
	Basis    string          `json:"basis"`
	Text     string          `json:"text"`
	Replaces json.RawMessage `json:"replaces"`
	Heals    json.RawMessage `json:"heals"`
	Kind     string          `json:"kind"`
	Of       string          `json:"of"`
	Close    json.RawMessage `json:"closeness"`
	Cites    []any           `json:"cites"`
}

// inlineCites finds citations a model wrote into its text rather than a cites list: "(E3, E5)"
// or "[D2]" at the end or in the middle of a sentence.
var (
	inlineCites = regexp.MustCompile(`\s*[(\[]\s*((?:[EDAeda]\d{1,2}\s*(?:,|and|&)?\s*)+)[)\]]`)
	citeID      = regexp.MustCompile(`[EDAeda]\d{1,2}`)
)

// UnmarshalJSON reads the object the grammar enforces, or a plain string (Gemma 4 on
// OpenRouter wrote "toward_player": "Views Aria as a protector."). Either way, citations
// written into the text ("... (E3, E5).") become cites when the list is empty, and leave the
// text. Nothing here loosens a guard: ParseArc still keeps only what cites what its person saw.
func (c *rawArcCited) UnmarshalJSON(b []byte) error {
	type plain rawArcCited
	var o plain
	if json.Unmarshal(b, &o) != nil {
		o = plain{}
		if json.Unmarshal(b, &o.Text) != nil {
			*c = rawArcCited{}
			return nil
		}
	}
	if len(o.Cites) == 0 {
		for _, m := range inlineCites.FindAllStringSubmatch(o.Text, -1) {
			for _, id := range citeID.FindAllString(m[1], -1) {
				o.Cites = append(o.Cites, strings.ToUpper(id))
			}
		}
	}
	o.Text = strings.TrimSpace(inlineCites.ReplaceAllString(o.Text, ""))
	*c = rawArcCited(o)
	return nil
}

type rawArcPerson struct {
	Name       string        `json:"name"`
	Reflection *rawArcCited  `json:"reflection"`
	Impact     string        `json:"impact"`
	Change     *rawArcCited  `json:"change"`
	Toward     *rawArcCited  `json:"toward_player"`
	Opinions   []rawArcCited `json:"opinions"`
	Tag        *rawArcCited  `json:"tag"`
	WantEnd    *rawArcCited  `json:"want_end"`
	Want       *rawArcCited  `json:"want"`
}

// ParseArc reads the answer as untrusted text and keeps only what the guards allow (see the
// package comment above and the plan's guard list): every item cites what its person saw,
// changes do not repeat or replace what they may not, the player gets tags only, tags need
// the right roll, and a sentence naming one of the cast who is not part of the scene goes.
func ParseArc(answer string, in ArcInput) ArcResult {
	var raw struct {
		People []rawArcPerson `json:"people"`
	}
	out := ArcResult{}
	// Off KoboldCpp, Gemma 4 answered with the people list alone, no {"people": ...} around it.
	if list, ok := arcList(answer); ok {
		raw.People = list
	} else if !decodeObject(answer, &raw) {
		return out
	}
	lineIDs, rollIDs := in.arcIDs()
	strangers := in.arcStrangers()
	done := map[int]bool{}
	for at, rp := range raw.People {
		p := -1
		for i, per := range in.People {
			if SameName(rp.Name, per.Name) && !done[i] {
				p = i
				break
			}
		}
		// The prompt asks for one entry per person in the order listed, and a model left
		// without the grammar dropped the names: a nameless entry is the person at its place.
		if p < 0 && strings.TrimSpace(rp.Name) == "" && at < len(in.People) && !done[at] {
			p = at
		}
		if p < 0 {
			continue
		}
		done[p] = true
		per := in.People[p]
		o := ArcOutcome{Person: p, Impact: strings.TrimSpace(rp.Impact)}
		cite := func(c *rawArcCited) (evs, rolls []int) {
			seen := map[string]bool{}
			for _, v := range c.Cites {
				id := strings.ToUpper(strings.TrimSpace(fmt.Sprint(v)))
				if seen[id] {
					continue
				}
				seen[id] = true
				if strings.HasPrefix(id, "E") {
					if n, err := strconv.Atoi(id[1:]); err == nil && containsInt(per.Saw, n-1) {
						evs = append(evs, n-1)
					} else if c == rp.Toward {
						// A public event alongside a private one cannot
						// justify a conclusion drawn from both.
						return nil, nil
					}
				} else if at, ok := rollIDs[id]; ok && at[0] == p {
					rolls = append(rolls, at[1])
				}
			}
			return evs, rolls
		}
		clean := func(c *rawArcCited, n int) string {
			return in.arcText(c.Text, per.Name, n, strangers)
		}

		if c := rp.Reflection; c != nil && !per.Player {
			evs, _ := cite(c)
			need := min(2, len(per.Saw))
			if t := clean(c, MaxArcText); t != "" && len(evs) >= max(need, 1) && !SimilarThread(t, per.Reflections) {
				o.Reflection = &ArcCited{Text: t, Events: evs}
			}
		}
		var live []string
		for _, l := range per.Lines {
			if l.Kind == ArcKindChange {
				live = append(live, l.Text)
			}
		}
		// An incidental feeling may seed a first impression, never undo an
		// established view. Only a deliberate update can supersede it.
		view := per.PlayerView(in.PlayerName)
		if rp.Toward == nil && !per.Player && view < 0 {
			rp.Toward = in.towardFromImpact(rp.Impact, per)
		}
		if c := rp.Toward; c != nil && !per.Player {
			evs, _ := cite(c)
			basis := strings.ToLower(strings.TrimSpace(c.Basis))
			// A reversal can differ by one word ("no longer trusts"). Word
			// overlap would discard precisely the changes that matter most.
			t := clean(c, MaxArcText)
			if t != "" && per.canRevise(view, basis) && slices.ContainsFunc(evs, in.involvesPlayer) &&
				!in.wordsAlone(basis, evs) &&
				!slices.ContainsFunc(live, func(old string) bool { return strings.EqualFold(old, t) }) {
				o.Toward = &ArcChange{ArcCited: ArcCited{Text: t, Events: evs}, Basis: basis, Replaces: view}
				live = append(live, t)
			}
		}
		if c := rp.WantEnd; c != nil && in.Wants && per.mayEnd() {
			evs, _ := cite(c)
			how := strings.ToLower(strings.TrimSpace(c.How))
			if len(evs) > 0 && (how == WantAchieved || how == WantLost) {
				// The ending stands without a usable sentence; it only leaves no change.
				t := clean(c, MaxArcText)
				if t != "" && SimilarThread(t, live) {
					t = ""
				}
				o.WantEnd = &ArcWantEnd{ArcCited: ArcCited{Text: t, Events: evs}, How: how}
				if t != "" {
					live = append(live, t)
				}
			}
		}
		if c := rp.Change; c != nil && !per.Player {
			evs, _ := cite(c)
			rep := lineRef(c.Replaces, lineIDs, p)
			if rep >= 0 && (rep == view || per.Lines[rep].Kind != ArcKindChange || per.Lines[rep].Pinned) {
				rep = -1
			}
			if t := clean(c, MaxArcText); t != "" && len(evs) > 0 && !SimilarThread(t, live) {
				o.Change = &ArcChange{ArcCited: ArcCited{Text: t, Events: evs}, Replaces: rep}
			}
		}
		if in.Opinions && !per.Player {
			for _, c := range rp.Opinions {
				if len(o.Opinions) == MaxOpinionsPerPass {
					break
				}
				of := -1
				for i, other := range in.People {
					if i != p && !other.Player && SameName(c.Of, other.Name) {
						of = i
					}
				}
				evs, _ := cite(&c)
				if of < 0 || len(evs) == 0 || slicesHasOf(o.Opinions, of) {
					continue
				}
				t := clean(&c, MaxArcText)
				same := false
				for _, old := range per.Opinions {
					same = same || (SameName(old.Of, in.People[of].Name) && SimilarThread(t, []string{old.Text}))
				}
				if t == "" || same {
					continue
				}
				cl := min(max(rawInt(c.Close), -MaxOpinionClose), MaxOpinionClose)
				o.Opinions = append(o.Opinions, ArcOpinOut{ArcCited: ArcCited{Text: t, Events: evs}, Of: of, Closeness: cl})
			}
		}
		if c := rp.Tag; c != nil && in.Tags {
			o.Tag = in.arcTag(c, p, per, lineIDs, cite)
		}
		if c := rp.Want; c != nil && in.Wants && !per.Player && !per.WantFixed {
			evs, _ := cite(c)
			if t := clean(c, MaxWantText); t != "" && len(evs) > 0 && !SimilarThread(t, []string{per.Want}) {
				o.Want = &ArcCited{Text: t, Events: evs}
			}
		}
		if !o.Empty() {
			out.People = append(out.People, o)
		}
	}
	return out
}

// arcList reads an answer that is the people list itself: a JSON array before any object.
func arcList(answer string) ([]rawArcPerson, bool) {
	s := strings.TrimSpace(answer)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	i, j := strings.Index(s, "["), strings.Index(s, "{")
	if i < 0 || (j >= 0 && j < i) {
		return nil, false
	}
	s = s[i:]
	var list []rawArcPerson
	if json.Unmarshal([]byte(s), &list) == nil {
		return list, true
	}
	if k := strings.LastIndex(s, "]"); k >= 0 && json.Unmarshal([]byte(s[:k+1]), &list) == nil {
		return list, true
	}
	if json.Unmarshal([]byte(llm.CloseJSON(s)), &list) == nil {
		return list, true
	}
	return nil, false
}

// The model sometimes called an apology restitution or a promise fulfilled
// the moment it was made. Reject that conclusion, including its text, only
// when every citation is a simple report of the player's words.
var (
	assuranceVerb = regexp.MustCompile(`^(?:apologi[sz]ed|promised|asked (?:for forgiveness|to be forgiven)|se disculpó|pidió perdón|prometió)(?: |$)`)
	assuranceJoin = regexp.MustCompile(` (?:and|then|but|before|after|while|y|pero|luego|antes de|después de|mientras) `)
)

func (in ArcInput) wordsAlone(basis string, events []int) bool {
	if (basis != "amends" && basis != "proof") || len(events) == 0 || in.PlayerName == "" {
		return false
	}
	subject := strings.ToLower(in.PlayerName) + " "
	for _, i := range events {
		s := strings.ToLower(strings.Join(strings.Fields(in.Events[i].Text), " "))
		report, ok := strings.CutPrefix(strings.TrimSuffix(s, "."), subject)
		if !ok || strings.ContainsAny(report, ".,;:!?") {
			return false
		}
		for _, clause := range assuranceJoin.Split(report, -1) {
			if !assuranceVerb.MatchString(strings.TrimPrefix(clause, subject)) {
				return false
			}
		}
	}
	return true
}

// An assurance can make a first impression. It cannot undo an established
// decision. Preserve older captures, but never let a missing field erase
// evidence we already have when a provider ignores the response shape.
func (per ArcPerson) canRevise(view int, basis string) bool {
	if !validBasis(basis) {
		return false
	}
	if view < 0 {
		return true
	}
	old := per.Lines[view]
	return !old.Pinned && basis != "assurance" && (basis != "" || old.Basis == "")
}

func validBasis(basis string) bool {
	switch basis {
	case "", "breach", "assurance", "amends", "proof", "other":
		return true
	default:
		return false
	}
}

func (in ArcInput) involvesPlayer(i int) bool {
	e := in.Events[i]
	return in.PlayerName != "" && (nameRegexp(in.PlayerName).MatchString(e.Text) ||
		slices.ContainsFunc(e.Characters, func(n string) bool { return SameName(n, in.PlayerName) }))
}

// towardFromImpact salvages how someone now sees the player from their impact sentence when
// the model left toward_player empty, which a small model often does after a null or two:
// an impact naming the player ("She feels a grudging respect for Aria's courage") is that
// view ("Feels a grudging respect for Aria's courage"), citing the events they saw that name
// the player. An impact of nothing much, or one not about the player, is no view.
func (in ArcInput) towardFromImpact(impact string, per ArcPerson) *rawArcCited {
	t := strings.Join(strings.Fields(impact), " ")
	low := strings.ToLower(t)
	re := nameRegexp(in.PlayerName)
	if t == "" || !re.MatchString(t) || slices.ContainsFunc([]string{"nothing", "none", "nada", "ninguno", "ninguna", "poco"},
		func(p string) bool { return strings.HasPrefix(low, p) }) {
		return nil
	}
	if f := strings.Fields(t); len(f) > 1 {
		switch strings.ToLower(f[0]) {
		case "she", "he", "ella", "él":
			t = strings.Join(f[1:], " ")
		default:
			if SameName(f[0], per.Name) {
				t = strings.Join(f[1:], " ")
			}
		}
	}
	if r := []rune(t); len(r) > 0 {
		t = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	c := &rawArcCited{Text: t}
	for _, i := range per.Saw {
		if in.involvesPlayer(i) {
			c.Cites = append(c.Cites, fmt.Sprintf("E%d", i+1))
			if len(c.Cites) == 2 {
				break
			}
		}
	}
	return c
}

// arcTag keeps an earned tag only with the roll it needs: a scar a failure and an important
// event, a knack a success and KnackAfter successes at it in all, a heal a scar of theirs and
// an event. A tag the card already gives, or one already earned or declined, goes.
func (in ArcInput) arcTag(c *rawArcCited, p int, per ArcPerson, lineIDs map[string][2]int,
	cite func(*rawArcCited) ([]int, []int)) *ArcTag {
	evs, rolls := cite(c)
	kind := strings.ToLower(strings.TrimSpace(c.Kind))
	// A tag written as a plain string ("longsword combat (D3)") has no kind; the roll it cites
	// decides, since a knack needs a hit and a scar a miss, so no other kind could stand.
	if kind == "" && len(rolls) > 0 {
		switch per.Rolls[rolls[0]].Band {
		case dice.Hit:
			kind = ArcKindKnack
		case dice.Miss:
			kind = ArcKindScar
		}
	}
	if kind == ArcKindHeal {
		h := lineRef(c.Heals, lineIDs, p)
		if h < 0 || per.Lines[h].Kind != ArcKindScar || len(evs) == 0 {
			return nil
		}
		return &ArcTag{ArcCited: ArcCited{Text: per.Lines[h].Text, Events: evs}, Kind: kind, Heals: h, Roll: -1}
	}
	t := strings.Trim(strings.ToLower(strings.Join(strings.Fields(c.Text), " ")), " .,;:!\"'")
	if r := []rune(t); len(r) > MaxTagText || len(r) < 3 || len(strings.Fields(t)) > 5 {
		return nil
	}
	if _, dup := dice.Match(t, per.CardTags); dup {
		return nil
	}
	var earned []string
	for _, l := range per.Lines {
		if l.Kind == ArcKindKnack || l.Kind == ArcKindScar {
			earned = append(earned, l.Text)
		}
	}
	if _, dup := dice.Match(t, earned); dup || SimilarThread(t, per.Declined) {
		return nil
	}
	if _, dup := dice.Match(t, per.Declined); dup {
		return nil
	}
	roll := -1
	switch kind {
	case ArcKindScar:
		for _, r := range rolls {
			if per.Rolls[r].Band == dice.Miss {
				roll = r
			}
		}
		important := false
		for _, e := range evs {
			important = important || in.Events[e].Importance >= ScarImportance
		}
		if roll < 0 || !important {
			return nil
		}
	case ArcKindKnack:
		for _, r := range rolls {
			if per.Rolls[r].Band == dice.Hit {
				roll = r
			}
		}
		if roll < 0 {
			return nil
		}
		n := 0
		for _, r := range append(append([]ArcRoll{}, per.PastRolls...), per.Rolls...) {
			if r.Band != dice.Miss && sameAction(t, r.Action) {
				n++
			}
		}
		if n < KnackAfter {
			return nil
		}
	default:
		return nil
	}
	return &ArcTag{ArcCited: ArcCited{Text: t, Events: evs}, Kind: kind, Heals: -1, Roll: roll}
}

// arcWords are a text's content words, crudely stemmed ("lying" is "lie", "climbs" is
// "climb").
func arcWords(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) < 3 || factStopwords[w] || arcStop[w] {
			continue
		}
		if strings.HasSuffix(w, "ying") && len(w) == 5 {
			w = w[:1] + "ie" // lying, dying, tying
		}
		for _, suf := range []string{"ing", "ed", "es", "s"} {
			if s := strings.TrimSuffix(w, suf); s != w && len([]rune(s)) >= 3 {
				w = s
				break
			}
		}
		out = append(out, w)
	}
	return out
}

// arcStop are short words that say nothing of what an action is.
var arcStop = map[string]bool{"the": true, "and": true, "for": true, "her": true, "his": true, "him": true,
	"out": true, "off": true, "into": true, "onto": true, "from": true, "with": true, "who": true, "its": true}

// sameAction reports whether two texts share a content word: one stem the start of the other.
func sameAction(a, b string) bool {
	for _, x := range arcWords(a) {
		for _, y := range arcWords(b) {
			if strings.HasPrefix(x, y) || strings.HasPrefix(y, x) {
				return true
			}
		}
	}
	return false
}

// arcStrangers match the cast who are neither read this scene nor named in its events.
func (in ArcInput) arcStrangers() []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, n := range in.KnownPeople {
		n = strings.TrimSpace(n)
		if n == "" || SameName(n, in.PlayerName) {
			continue
		}
		known := false
		for _, p := range in.People {
			known = known || SameName(n, p.Name)
		}
		re := nameRegexp(n)
		for _, e := range in.Events {
			known = known || re.MatchString(e.Text)
			for _, c := range e.Characters {
				known = known || SameName(c, n)
			}
		}
		if !known {
			out = append(out, re)
		}
	}
	return out
}

// arcText tidies one line: one line of text, a leading "Name:" dropped, sentences naming a
// stranger dropped, clipped to n runes at a sentence end where it can be.
func (in ArcInput) arcText(s, name string, n int, strangers []*regexp.Regexp) string {
	s = strings.Join(strings.Fields(s), " ")
	if i := strings.Index(s, ":"); i > 0 && SameName(s[:i], name) {
		s = strings.TrimSpace(s[i+1:])
	}
	var kept []string
	for _, sent := range splitSentences(s) {
		bad := false
		for _, re := range strangers {
			bad = bad || re.MatchString(sent)
		}
		if !bad {
			kept = append(kept, sent)
		}
	}
	s = strings.Join(kept, " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
		if i := strings.LastIndexAny(s, ".!?"); i > n/2 {
			s = s[:i+1]
		} else {
			s = strings.TrimSpace(s) + "…"
		}
	}
	return strings.TrimSpace(s)
}

// lineRef maps an "A3"-style reference to the index of one of person p's lines, or -1.
func lineRef(raw json.RawMessage, ids map[string][2]int, p int) int {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return -1
	}
	if at, ok := ids[strings.ToUpper(strings.TrimSpace(s))]; ok && at[0] == p {
		return at[1]
	}
	return -1
}

// rawInt reads a number written as a number or a string ("+2"), 0 otherwise.
func rawInt(raw json.RawMessage) int {
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return int(f)
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(s), "+")); err == nil {
			return n
		}
	}
	return 0
}

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func slicesHasOf(ops []ArcOpinOut, of int) bool {
	for _, o := range ops {
		if o.Of == of {
			return true
		}
	}
	return false
}
