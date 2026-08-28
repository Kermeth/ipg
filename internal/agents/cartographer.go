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

// The cartographer reads a gazetteer and proposes the places in it.
//
// The safest of the three composers, and the reason is the catalog. A character's fields are
// free prose and a world rule's rider can name a slug nobody has ever heard of, but a place's
// mechanical surface is exactly `rules.PlaceConditionSlugs()` — a closed list, every one of them
// campaign-scoped by catalog rule, with polarity fixed in the JSON. Enumerated into the grammar
// they become the only things a place can be, so the failure the loremaster needed guarding
// against — a model inventing arithmetic — is structurally unavailable here.
//
// What it can still get wrong is which places exist, what they are like, and how they connect,
// and all three are visible in the review at a glance.
//
// ONE pass, unlike the loremaster's two. Places, their conditions and their links are one
// nested shape rather than two independent lists, and splitting them would mean resolving link
// targets across two generations that had not seen each other.

// CartographerInput is a gazetteer on its way to becoming places.
type CartographerInput struct {
	NarrativeLang string
	// Name and Brief are the campaign, so the notes read as this world's geography rather than
	// a generic one.
	Name  string
	Brief string
	// Notes is the freeform description, already capped by the caller.
	Notes string
	// Existing are the places already on the map, by name. A link may point at one of them,
	// and a pass should add to a map rather than restate it.
	Existing []string
	// Conditions is rules.PlaceConditionSlugs — the PLACE catalog, never the condition or trait
	// one. A `wounded` tavern would carry an until-healed tag no healing path can ever reach.
	Conditions []string
}

// MaxPlaces caps one pass, and MaxPlaceLinks caps the ways out of any one of them.
const (
	MaxPlaces          = 10
	MaxPlaceLinks      = 4
	MaxPlaceConditions = 3
)

// cartographerMaxTokens bounds the pass. Measured on a 26B Q4: see cartographer_live_test.go.
const cartographerMaxTokens = 1100

// ProposedPlace is one location the notes describe.
type ProposedPlace struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Parent is the place this one sits inside, by name. Empty for a place at the top level.
	Parent string `json:"parent"`
	// Conditions are slugs from the place catalog and nothing else.
	Conditions []string       `json:"conditions"`
	Links      []ProposedLink `json:"links"`
	Dropped    []string       `json:"-"`
}

// ProposedLink is one way out, in prose.
//
// Never a number and never a graph edge the player must satisfy: a missing link means
// "reachable, tell me how", so what matters here is that the travel text is true, not that
// the map is complete.
type ProposedLink struct {
	To     string `json:"to"`
	Travel string `json:"travel"`
}

// Gazetteer is what a pass made of the notes, after validation.
type Gazetteer struct {
	Places []ProposedPlace `json:"places"`
	// Raw is the model's unmodified reply and Rejected records what was thrown away.
	Raw      string   `json:"-"`
	Rejected []string `json:"-"`
}

// Cartographer turns a written geography into places to propose.
type Cartographer struct {
	client *kobold.Client
}

// NewCartographer builds the agent.
func NewCartographer(client *kobold.Client) *Cartographer { return &Cartographer{client: client} }

// BuildPlacesGrammar enumerates the place-condition catalog into the grammar.
//
// This is the whole mechanical safety of the feature. A place condition becomes an always-true
// rider on every roll made there (`rules.PlaceRiders`), so an invented slug would be a modifier
// nobody agreed on applying to a whole location — and unlike the loremaster's riders, there is
// no reason to allow one, because the catalog is the complete vocabulary of what a room can be.
// Enumerated, an invented condition is unemittable rather than merely refused afterwards.
func BuildPlacesGrammar(conditions []string) string {
	return `root ::= "{\"places\":[" (p ("," p)*)? "]}"
p    ::= "{\"name\":" prose ",\"description\":" prose ",\"parent\":" ref ",\"conditions\":[" (cond ("," cond)*)? "],\"links\":[" (link ("," link)*)? "]}"
cond ::= ` + quotedAlt(conditions) + `
link ::= "{\"to\":" prose ",\"travel\":" prose "}"
ref  ::= "\"\"" | prose
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`
}

const cartographerSystem = `You are reading an author's notes about the geography of a tabletop roleplaying game, and turning them into the places a scene can be set in.

A place is somewhere a whole scene can be set: a tavern, a cellar, a stretch of road, a walled
town. A region is a place too, and the buildings inside it can name it as their "parent".

A PART of a room is not a place. Broken slate on a forge floor, a bar, a doorway — those are
what the room is like, and they belong in its description or its conditions. Measured: a note
saying a forge floor is all broken slate produced a place called "The Floor Of The Forge".

Rules:
- Only what the notes describe. Do not invent locations the author did not write.
- "name" is what people call it, article and all. Not a sentence.
- "description" is one or two sentences on what it is like to stand there.
- Do not repeat a place that already exists.
- "conditions" are chosen from the fixed list, and only when the notes actually say so. A dark
  cellar is "pitch-dark"; a tavern that is merely described is nothing. Most places have none.
- "links" are the ways out, and "travel" is one short line on what the journey is like. Point
  "to" at another place by name. A place with no links is not cut off — say nothing rather
  than invent a road.

Reply with JSON only.`

// Read proposes the places in the notes.
func (c *Cartographer) Read(ctx context.Context, in CartographerInput) (Gazetteer, error) {
	grammar := BuildPlacesGrammar(in.Conditions)
	msgs := []kobold.Message{
		{Role: kobold.RoleSystem, Content: c.systemPrompt(in)},
		{Role: kobold.RoleUser, Content: in.userMessage()},
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		out, err := c.client.Chat(ctx, kobold.ChatRequest{
			Messages:    msgs,
			MaxTokens:   cartographerMaxTokens,
			Temperature: 0.25,
			Grammar:     grammar,
		})
		if err != nil {
			return Gazetteer{}, err
		}
		gaz, err := ParseGazetteer(out, in.Conditions, in.Existing)
		if err == nil {
			return gaz, nil
		}
		lastErr = err
		msgs = append(msgs,
			kobold.Message{Role: kobold.RoleAssistant, Content: out},
			kobold.Message{Role: kobold.RoleUser, Content: "That was not valid. Reply with JSON only, in the required shape."},
		)
	}
	return Gazetteer{}, apperr.New(apperr.CodeKoboldBadResponse, "gazetteer unusable after a retry: %v", lastErr)
}

func (c *Cartographer) systemPrompt(in CartographerInput) string {
	return join(
		cartographerSystem,
		section("The campaign", strings.TrimSpace(in.Name+"\n"+in.Brief)),
		section("Places already on the map", strings.Join(in.Existing, "\n")),
		section("The only conditions a place may have", strings.Join(in.Conditions, ", ")),
		// The same split every agent here makes: slugs are the mechanics key and stay English,
		// and everything a person reads must not.
		"Write every name, description and travel line in "+LanguageName(in.NarrativeLang)+
			". Keep every condition slug in lowercase English exactly as listed.",
	)
}

func (in CartographerInput) userMessage() string {
	notes := strings.TrimSpace(in.Notes)
	if notes == "" {
		return "(nothing has been written about this world)"
	}
	return notes
}

// ParseGazetteer decodes and validates.
//
// Exported so the unit tests exercise the live path's own validation. Checked as though no
// grammar had been applied: an unparseable grammar is discarded silently and generation
// continues completely unconstrained.
func ParseGazetteer(out string, conditions, existing []string) (Gazetteer, error) {
	var raw Gazetteer
	text := extractJSON(out)
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		repaired := closeJSON(text)
		if repaired == text {
			return Gazetteer{}, fmt.Errorf("decoding: %w", err)
		}
		if err := json.Unmarshal([]byte(repaired), &raw); err != nil {
			return Gazetteer{}, fmt.Errorf("decoding: %w", err)
		}
	}

	gaz := Gazetteer{Raw: out}
	allowed := lowerSet(conditions)

	// Names are matched ARTICLE-INSENSITIVELY, so "The Drowned Crow" and "Drowned Crow" are one
	// place. A place keeps its article in its name — that is what ProposedPlaceName is for —
	// which means the slug of the two differs and slug comparison alone would create the
	// tavern twice. `placeKey` is `agents.SameName`'s comparison, reused: the walk-on path
	// solved this for people already, and a map filling up with the same inn twice is the same
	// bug wearing a different hat.
	known := map[string]string{}
	for _, name := range existing {
		if k := PlaceKey(name); k != "" {
			known[k] = name
		}
	}

	// First pass: the places themselves. Links are resolved afterwards, because a link may
	// point forward at somewhere named later in the same list.
	for _, p := range raw.Places {
		name := ProposedPlaceName(p.Name)
		if name == "" {
			gaz.Rejected = append(gaz.Rejected, "not a place name: "+p.Name)
			continue
		}
		key := PlaceKey(name)
		if _, taken := known[key]; taken {
			continue
		}
		known[key] = name

		out := ProposedPlace{
			Name:        name,
			Description: collapseLines(p.Description),
			Conditions:  []string{},
			Links:       []ProposedLink{},
			Dropped:     []string{},
		}
		seen := map[string]bool{}
		for _, cond := range p.Conditions {
			c := rules.NormalizeSlug(cond)
			switch {
			case c == "" || seen[c]:
				continue
			case !allowed[c]:
				// Unemittable under the grammar, reachable when the grammar was discarded. A
				// condition outside the place catalog is refused by NormalizePlaceCondition at
				// the store anyway; dropping it here keeps one bad slug from failing the row.
				out.Dropped = append(out.Dropped, "not a place condition: "+cond)
				continue
			}
			seen[c] = true
			out.Conditions = append(out.Conditions, c)
			if len(out.Conditions) == MaxPlaceConditions {
				break
			}
		}
		gaz.Places = append(gaz.Places, out)
		if len(gaz.Places) == MaxPlaces {
			break
		}
	}

	// Second pass: links and parents, now that every proposed name is known. A reference that
	// matches nothing resolves to none rather than to a ghost — the skill check's rule for a
	// target nobody present answers to.
	for i, p := range raw.Places {
		if i >= len(gaz.Places) {
			break
		}
		place := &gaz.Places[i]
		if parent := known[PlaceKey(p.Parent)]; parent != "" && !SameName(parent, place.Name) {
			place.Parent = parent
		} else if strings.TrimSpace(p.Parent) != "" {
			place.Dropped = append(place.Dropped, "no such place: "+p.Parent)
		}

		for _, l := range p.Links {
			to := known[PlaceKey(l.To)]
			travel := collapseLines(l.Travel)
			switch {
			case to == "" || travel == "":
				if strings.TrimSpace(l.To) != "" {
					place.Dropped = append(place.Dropped, "no such place: "+l.To)
				}
				continue
			case SameName(to, place.Name):
				// A road from somewhere to itself.
				continue
			}
			place.Links = append(place.Links, ProposedLink{To: to, Travel: travel})
			if len(place.Links) == MaxPlaceLinks {
				break
			}
		}
		gaz.Rejected = append(gaz.Rejected, place.Dropped...)
	}
	return gaz, nil
}

// PlaceKey is the identity of a place name: its slug with any leading article removed.
//
// SameName's comparison, in a form that can key a map. Two names are the same place when this
// matches, which is what stops "The Drowned Crow" and "Drowned Crow" becoming two taverns.
// Exported because the accept path has to agree with the proposing path about it, and the two
// live in different packages.
func PlaceKey(name string) string { return rules.NormalizeSlug(bareName(name)) }
