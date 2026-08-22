package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
	"ipg/internal/rules"
)

// Skirmish sets up a fight: the ground it happens on, and who is standing where on it.
//
// It runs ONCE PER FIGHT and never per round. That is the whole budget argument for the
// feature: four enemies at five seconds each would be twenty seconds between the player's
// turns, so Go decides every enemy action from there on and one Narrator call describes the
// round. This agent is only for the shape a fight starts in, which is the one part a model is
// genuinely better at than a rule — it has read the scene.
//
// It is triggered EMERGENTLY but CONFIRMED: the prose describes violence starting, the play
// screen offers a "Fight" affordance, the player accepts, and only then does this run. A fight
// is a mode change, and a router misfire must never drop somebody into one.
type Skirmish struct {
	client *kobold.Client
	// MaxTokens is generous compared with the other structured agents because the answer
	// scales with the cast: three zones plus five combatants is most of it.
	MaxTokens   int
	Temperature float64
}

// NewSkirmish builds the agent.
func NewSkirmish(client *kobold.Client) *Skirmish {
	return &Skirmish{client: client, MaxTokens: 220, Temperature: 0.5}
}

// SkirmishInput is what the agent needs to lay out a fight.
type SkirmishInput struct {
	NarrativeLang string
	// Where it is happening, if the scene is anywhere named. Used for the ground only.
	PlaceName        string
	PlaceDescription string
	// PlayerName is the one friend the board always has.
	PlayerName string
	// Present are the characters who could be in it, offered as short handles exactly as the
	// skill check offers its targets: a store id is a hex string a small model has no reason
	// to reproduce accurately.
	Present []SceneEntity
	// Recent is the last few lines of the transcript, which is where the violence was
	// described. Deliberately short — this agent chooses a shape, it does not write one.
	Recent []Exchange
}

// Skirmish's answer, before validation.
type skirmishAnswer struct {
	Zones []string `json:"zones"`
	Foes  []struct {
		ID     string `json:"id"`
		Zone   int    `json:"zone"`
		Stance string `json:"stance"`
	} `json:"foes"`
	PlayerZone int `json:"player_zone"`
}

// Layout is a validated fight, ready for the store.
type Layout struct {
	Zones []string
	// Foes are the enemies, with their store ids resolved from the handles.
	Foes []LayoutSide
	// PlayerZone is where the player starts, always inside the board.
	PlayerZone int
}

// LayoutSide is one combatant's starting position.
type LayoutSide struct {
	ID     string
	Zone   int
	Stance rules.Stance
}

const skirmishSystem = `You lay out a fight in a tabletop roleplaying game. You do not describe it and you do not resolve it.

Zones are places to stand, in order, as a line: someone in zone 0 must cross zone 1 to reach
zone 2. Give two to four, named from what is actually in the scene — "the doorway", "the
taproom", "behind the bar". If the scene is one open space, two zones is right.

List only the people FIGHTING THE PLAYER. Anyone not on the list is a bystander and stays out
of it. Use the id in brackets, never the name.

Choose each one a stance:
- press: closes and attacks. Most enemies, most of the time.
- hold: stays put and fights whatever reaches them. A guard on a door.
- flank: goes for whoever is already busy.
- ranged: fights from a distance and backs off when someone gets close.
- flee: is already trying to leave.

Put people where the scene says they are. Someone with a bow belongs away from the player;
someone who just grabbed them does not.`

// SkirmishGrammar constrains the layout.
//
// Compact, no whitespace rule, and stances enumerated so an invalid one is unemittable rather
// than merely discouraged — the same argument as the Director's allowed moves. Zone is a single
// digit: four zones is the stated maximum and a two-digit zone is always a mistake.
var SkirmishGrammar = buildSkirmishGrammar()

func buildSkirmishGrammar() string {
	stances := make([]string, 0, len(rules.ValidStances()))
	for _, s := range rules.ValidStances() {
		stances = append(stances, fmt.Sprintf("%q", string(s)))
	}
	return `root   ::= "{\"zones\":" zones ",\"player_zone\":" digit ",\"foes\":" foes "}"
zones  ::= "[" prose ("," prose)* "]"
foes   ::= "[" foe ("," foe)* "]"
foe    ::= "{\"id\":" name ",\"zone\":" digit ",\"stance\":" stance "}"
stance ::= ` + strings.Join(stances, " | ") + `
name   ::= "\"" [a-zA-Z0-9_-]+ "\""
prose  ::= "\"" [a-zA-Z0-9] [^"]* "\""
digit  ::= [0-3]`
}

// Layout asks the model how the fight starts.
//
// Every failure mode is a default rather than an error, with one exception. Unknown ids are
// dropped, an out-of-range zone becomes zero, an unrecognised stance becomes press — but a
// layout with NO enemies in it is refused, because a fight with nothing to fight would open,
// never resolve, and hold the campaign's one fight slot until somebody noticed.
func (s *Skirmish) Layout(ctx context.Context, in SkirmishInput) (Layout, error) {
	raw, err := s.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: s.systemPrompt(in)},
			{Role: kobold.RoleUser, Content: "Lay out the fight."},
		},
		MaxTokens:   s.MaxTokens,
		Temperature: s.Temperature,
		Grammar:     SkirmishGrammar,
	})
	if err != nil {
		return Layout{}, err
	}
	return ParseLayout(raw, in.Present)
}

// ParseLayout validates an answer against the cast that was offered.
//
// Exported so the manual path and the tests use the same validation the live one does. Parsed
// as untrusted text whatever grammar was sent: a grammar KoboldCpp cannot parse is discarded
// silently and generation proceeds completely unconstrained.
func ParseLayout(raw string, present []SceneEntity) (Layout, error) {
	var answer skirmishAnswer
	if err := json.Unmarshal([]byte(extractJSON(raw)), &answer); err != nil {
		return Layout{}, apperr.Wrap(apperr.CodeKoboldBadResponse, err)
	}

	zones := make([]string, 0, len(answer.Zones))
	for _, z := range answer.Zones {
		if z = strings.TrimSpace(z); z != "" {
			zones = append(zones, z)
		}
	}
	// One zone is a fight with no geometry, which is flat but resolvable; none at all is a
	// board nobody can stand on.
	if len(zones) == 0 {
		zones = []string{"here"}
	}
	if len(zones) > 4 {
		zones = zones[:4]
	}

	byHandle := make(map[string]string, len(present)*2)
	for i, e := range present {
		byHandle[handleFor(i)] = e.ID
		byHandle[e.ID] = e.ID
	}

	seen := map[string]bool{}
	foes := make([]LayoutSide, 0, len(answer.Foes))
	for _, f := range answer.Foes {
		id, ok := byHandle[strings.TrimSpace(f.ID)]
		if !ok || seen[id] {
			// A handle matching nobody is dropped rather than becoming a walk-on. Everywhere
			// else an unknown name is a character the story introduced; here it would be an
			// enemy nobody described, appearing at the moment a fight opens.
			continue
		}
		seen[id] = true
		foes = append(foes, LayoutSide{
			ID: id, Zone: clampZone(f.Zone, len(zones)), Stance: rules.NormalizeStance(f.Stance),
		})
	}
	if len(foes) == 0 {
		return Layout{}, apperr.New(apperr.CodeInvalidInput, "the layout has nobody to fight")
	}

	return Layout{Zones: zones, Foes: foes, PlayerZone: clampZone(answer.PlayerZone, len(zones))}, nil
}

func clampZone(z, n int) int {
	if z < 0 || z >= n {
		return 0
	}
	return z
}

func (s *Skirmish) systemPrompt(in SkirmishInput) string {
	present := make([]string, 0, len(in.Present))
	for i, e := range in.Present {
		line := "- " + e.Name + " [" + handleFor(i) + "]"
		if state := renderLabels(e.Tags); state != "" {
			line += " — " + state
		}
		present = append(present, line)
	}

	ground := ""
	if in.PlaceName != "" {
		ground = in.PlaceName
		if in.PlaceDescription != "" {
			ground += " — " + in.PlaceDescription
		}
	}

	recent := make([]string, 0, len(in.Recent))
	for _, e := range in.Recent {
		recent = append(recent, e.Content)
	}

	return join(
		skirmishSystem,
		section("Where it is happening", ground),
		section("The player", in.PlayerName),
		section("Who is here", strings.Join(present, "\n")),
		section("What just happened", strings.Join(recent, "\n")),
		// The zone NAMES are the only prose in the answer, so the language directive is worth
		// its tokens: an English zone list in a Spanish campaign shows up on the board.
		languageDirective(in.NarrativeLang),
	)
}
