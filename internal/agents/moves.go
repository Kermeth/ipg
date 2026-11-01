package agents

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"ipg/internal/rules"
)

//go:embed moves/*.json
var moveFS embed.FS

// A move is what the WORLD does in a beat.
//
// The Narrator had no such vocabulary. Told only to "describe what happens in response to"
// the player, it described, and a world that only responds cannot press. This is the
// vocabulary of pressing, and it is a catalog for the same reason the tag catalog is one:
// English is the authority, other languages translate, and Go — not the model — decides which
// entries are available for a given beat.
//
// Every gloss is phrased as something the world does. A move written as "make them run" would
// fight silenceRule, which forbids deciding what the player does; the same move written as
// "cut off the way they came in" does not.
type Move struct {
	Slug  string
	Label string
	Gloss string
	// Hard marks a move that costs the player something. Hard moves are reserved for a miss,
	// or for a world that has been patient for several beats — never handed out freely.
	Hard bool
	// Voiced marks a move that only a PERSON can make. Once the Narrator stopped writing
	// dialogue (see castRule) two entries in this catalog became unmakeable by it: an offer
	// with a price is a thing somebody says, and putting someone in a spot in the open is a
	// thing somebody does to them. Handed to a Narrator forbidden from both, they produce
	// either a broken rule or a beat that gestures at an offer nobody made.
	//
	// So the move goes to whoever can enact it: a voiced move is given to the character who
	// answers this beat, as their instruction, and the Narrator gets none. Which is also why
	// a voiced move must never be allowed on a beat where nobody is going to speak — see
	// WorldMoves.
	Voiced bool
	// Bands are the outcomes this move may follow: "miss", "partial", "full", or "none" for a
	// turn with no dice in it.
	Bands []string
	// Condition is a mechanical arm: the condition slug this move puts on the player, empty
	// for the moves that have none — which is most of them.
	//
	// It exists because a turn with no dice in it could not change anything. The referee is
	// the only thing that writes a condition, the referee only runs on a check, and a
	// conversation can run for a dozen turns while the world presses in prose and the sheet
	// never moves. PatienceLimit already says three soft beats with no dice buy a hard one;
	// this is what that hard beat is finally allowed to cost.
	//
	// Deliberately narrow, in three ways. Only a HARD move may carry one, because a soft move
	// that costs a tag is not soft. Only a move whose gloss already names something mechanical
	// carries one at all — two of eleven — because a generic "something is lost" has no slug
	// that is honest for it. And it is applied ONLY on a beat with no roll behind it: on a
	// miss the referee has already pre-committed and applied a cost, and charging again for
	// the same beat would make a missed roll cost twice for reasons the player cannot see.
	//
	// The slug is the catalog's, checked at load, so the model chooses the move and never the
	// consequence — the same split as AllowedMoves, one level down.
	Condition string
	// Winds marks a move that turns the screw on something already coming: it advances the
	// nearest threat's clock by a segment. See store.Threat.
	//
	// Only a SOFT move may carry it, which is Condition's rule inverted and for the
	// mirror-image reason. A hard move has already taken something; a hard move that also
	// wound a clock would charge twice for one beat. Foreshadowing is what winding IS, and
	// foreshadowing is soft by definition.
	//
	// Two of eleven carry it, the same proportion Condition does, and they are the two the
	// reported complaint was literally about: a world that could show a sign of an
	// approaching threat forever and never land it, because nothing recorded that the sign
	// had been shown. This is what records it.
	Winds bool
	// Intimate marks a move that belongs to a scene between people who want each other. Held
	// back unless the campaign's register asks for it — see AllowedMoves.
	//
	// It exists because nine of the original eleven moves are adversarial, and the Director is
	// instructed to pick "the one that costs the player the most interesting thing right now".
	// In a scene where nothing is being fought over, the cheapest honest answer to that
	// question was show-a-sign-of-an-approaching-threat, which is how a tender beat acquired a
	// monster. These are what it can reach for instead.
	//
	// They JOIN the eleven rather than replacing them: a campaign with intimate scenes in it is
	// still a campaign, and a threat still has to be able to land in one.
	//
	// One of the six is deliberately voice: world. WorldMoves strips every voiced move whenever
	// nobody is going to answer, so a set that was voiced end to end would narrow to nothing on
	// exactly the beats where the Narrator is carrying the scene alone — and the fallback there
	// is the unnarrowed set, which is to say the threats again.
	Intimate bool
}

type moveEntry struct {
	Label     string   `json:"label"`
	Gloss     string   `json:"gloss"`
	Hardness  string   `json:"hardness"`
	Voice     string   `json:"voice"`
	Bands     []string `json:"bands"`
	Condition string   `json:"condition,omitempty"`
	Winds     bool     `json:"winds,omitempty"`
	Intimate  bool     `json:"intimate,omitempty"`
}

var moveCatalog = loadMoves()

// loadMoves reads moves/en.json for the mechanics and every other moves/*.json for wording.
// English is the source of truth, exactly as it is for tags and traits: a move must not mean
// one thing in one language and something else in another.
func loadMoves() map[string]Move {
	base := map[string]moveEntry{}
	mustUnmarshalMoves("moves/en.json", &base)

	out := make(map[string]Move, len(base))
	for slug, e := range base {
		if e.Hardness != "hard" && e.Hardness != "soft" {
			panic(fmt.Sprintf("moves: %s has hardness %q", slug, e.Hardness))
		}
		// Explicit, like hardness, and for the same reason: a missing field defaulting to
		// "world" would quietly hand the Narrator a move it is forbidden to make, and the
		// symptom would be one flat beat rather than an error.
		if e.Voice != "world" && e.Voice != "person" {
			panic(fmt.Sprintf("moves: %s has voice %q", slug, e.Voice))
		}
		if len(e.Bands) == 0 {
			panic(fmt.Sprintf("moves: %s is available for no band at all", slug))
		}
		for _, b := range e.Bands {
			if !validBand(b) {
				panic(fmt.Sprintf("moves: %s lists band %q", slug, b))
			}
		}
		// Panicking rather than dropping, like hardness and voice above: this file is embedded
		// in the binary and a bad entry is a build-time mistake, whereas a silently dropped arm
		// would be a beat that presses in prose and quietly costs nothing.
		if e.Condition != "" {
			if e.Hardness != "hard" {
				panic(fmt.Sprintf("moves: %s is soft and carries a condition", slug))
			}
			c, known := rules.Canonical(e.Condition)
			if !known {
				panic(fmt.Sprintf("moves: %s names condition %q, which is not in the catalog", slug, e.Condition))
			}
			// A move that HELPED the player would be a strange kind of pressure, and the
			// arithmetic would run the wrong way against the beat's own gloss.
			if c.Polarity >= 0 {
				panic(fmt.Sprintf("moves: %s names condition %q, which is not a cost", slug, e.Condition))
			}
		}
		// The inverse of the condition rule above, and an eighth panic site. A hard move has
		// already taken something; one that also wound a clock would charge twice for the same
		// beat. A silently dropped flag here would be a world that foreshadows and quietly
		// never gets closer, which is the defect this system exists to fix, one layer down.
		if e.Winds && e.Hardness != "soft" {
			panic(fmt.Sprintf("moves: %s is not soft and winds a clock", slug))
		}
		// A ninth panic site, and the same argument as the eighth. An intimate move whose
		// condition is not itself an intimate slug would be a beat that a standard campaign
		// cannot make writing a tag a standard campaign is not offered — legal, invisible, and
		// exactly the kind of half-wired vocabulary the catalog's own load guards exist to
		// refuse.
		if e.Intimate && e.Condition != "" {
			if c, known := rules.Canonical(e.Condition); !known || !c.Intimate {
				panic(fmt.Sprintf("moves: intimate move %s names condition %q, which is not an intimate one", slug, e.Condition))
			}
		}
		out[slug] = Move{
			Slug: slug, Label: e.Label, Gloss: e.Gloss,
			Hard: e.Hardness == "hard", Voiced: e.Voice == "person", Bands: e.Bands,
			Condition: rules.NormalizeSlug(e.Condition), Winds: e.Winds,
			Intimate: e.Intimate,
		}
	}
	return out
}

func mustUnmarshalMoves(name string, v any) {
	raw, err := moveFS.ReadFile(name)
	if err != nil {
		panic("moves: " + err.Error())
	}
	if err := json.Unmarshal(raw, v); err != nil {
		panic("moves: " + name + ": " + err.Error())
	}
}

// Band keys. "none" is a turn with no dice in it, which is most turns.
const (
	bandNone    = "none"
	bandMiss    = "miss"
	bandPartial = "partial"
	bandFull    = "full"
)

func validBand(b string) bool {
	switch b {
	case bandNone, bandMiss, bandPartial, bandFull:
		return true
	}
	return false
}

// BandKey maps a resolved roll to its band key. Rolled is false when the turn threw no dice.
func BandKey(band rules.Band, rolled bool) string {
	if !rolled {
		return bandNone
	}
	switch band {
	case rules.Miss:
		return bandMiss
	case rules.Partial:
		return bandPartial
	default:
		return bandFull
	}
}

// PatienceLimit is how many soft beats in a row unlock a hard move on a turn with no dice.
//
// Without it the world can only hurt the player when they roll and miss, so a scene where
// nobody rolls anything is a scene where nothing can go wrong — which is the complaint this
// milestone exists to answer. With it, a run of quiet beats is itself the fuse.
const PatienceLimit = 3

// AllowedMoves returns the moves the Director may choose from, newest-recent-first.
//
// The pacing rule lives HERE, in Go, for the same reason the dice do: a model asked to pace
// itself will not, and a model asked to choose from a list it was handed cannot do worse than
// the list allows. The returned slugs are sorted, so the grammar built from them — and
// therefore the prompt — is stable between identical turns.
//
// recent is the moves already made, most recent first, and it crosses scene boundaries: see
// store.PacingMoves. Empty slugs (turns from before the Director existed, and NPC turns, which
// get no move) count as neither hard nor quiet and simply break a run.
//
// pace is the scene's own setting — see pace.go. It moves two thresholds and touches nothing
// else, which is what keeps a bad roll costly at every pace: both of the rules it moves are
// already gated away from a miss.
func AllowedMoves(band string, recent []string, pace string) []string {
	return AllowedMovesFor(band, recent, pace, rules.RegisterStandard)
}

// AllowedMovesFor is AllowedMoves narrowed by the campaign's register, and it does one thing: at
// RegisterStandard the intimate moves are absent from the returned set, and therefore from the
// Director's grammar, and therefore unemittable. That is this package's standing discipline —
// remove the alternative rather than argue with it in words — and it is what makes the default
// behaviour byte-identical to what every measurement in CLAUDE.md was taken against.
//
// AllowedMoves is the alias at the default register, CatalogSlugsFor's arrangement one package
// over: exactly one caller in play varies (SessionService.direct), so the pacing and band tests
// keep the three-argument shape they were written with rather than repeating a constant thirty
// times — and adding a fifth knob cannot silently transpose with a fourth that is not there.
func AllowedMovesFor(band string, recent []string, pace, register string) []string {
	if !validBand(band) {
		band = bandNone
	}
	pace = NormalizePace(pace)
	// One predicate, used by the main loop and the fallback below. Two copies of the test could
	// disagree, and the fallback disagreeing is precisely the failure this filter exists to stop:
	// it would hand a standard campaign the intimate moves on the beats where narrowing emptied
	// the set.
	intimate := rules.IsIntimate(register)
	offered := func(m Move) bool { return intimate || !m.Intimate }

	patient := runOfSoft(recent) >= patienceFor(pace)
	twoHard := runOf(recent, func(m Move) bool { return m.Hard }) >= reliefAfter(pace)
	twoQuiet := runOf(recent, func(m Move) bool { return m.Slug == QuietMove }) >= 2

	var out []string
	for slug, m := range moveCatalog {
		if !offered(m) {
			continue
		}
		if !slices.Contains(m.Bands, band) {
			// A world that has been patient for three beats may press even with no dice
			// behind it. This is the only route by which a hard move reaches an ordinary turn.
			if !(band == bandNone && patient && m.Hard) {
				continue
			}
		}
		// Relentlessness is its own monotony — but a MISS is the one band where the fiction
		// has already justified a cost, and answering it with a soft move would be the engine
		// promising consequences and then not delivering them. Relief is bought everywhere
		// else.
		if m.Hard && twoHard && band != bandMiss {
			continue
		}
		if m.Slug == QuietMove && twoQuiet {
			continue // so is quiet
		}
		out = append(out, slug)
	}

	// Never hand back nothing: the escalation rules are a preference, and a Director with an
	// empty grammar is a turn that cannot be narrated.
	if len(out) == 0 {
		for slug, m := range moveCatalog {
			if !offered(m) {
				continue
			}
			if slices.Contains(m.Bands, band) {
				out = append(out, slug)
			}
		}
	}
	sort.Strings(out)
	return out
}

// WorldMoves narrows an allowed set to the moves the Narrator can make on its own.
//
// A second Go-side gate on the Director's grammar, and it belongs beside AllowedMoves for the
// same reason that one does: whether the world MAY press with a person's mouth is a decision
// about this turn's shape, and a model asked to notice that nobody is going to speak will not.
// A voiced move offered on a beat with no responder is a beat that cannot be made by anybody —
// the Narrator is forbidden and the character is not being called on.
//
// Never returns nothing: if narrowing empties the set, the unnarrowed one is handed back. A
// Director with an empty grammar is a turn that cannot be narrated, which is the worse failure
// by a distance — and the escalation rules already make the same trade.
func WorldMoves(allowed []string) []string {
	out := make([]string, 0, len(allowed))
	for _, slug := range allowed {
		if !VoicedMove(slug) {
			out = append(out, slug)
		}
	}
	if len(out) == 0 {
		return allowed
	}
	return out
}

// VoicedMove reports whether a move has to be enacted by a person rather than by the world.
//
// An unknown slug is not voiced: the Narrator making an ordinary beat is the safe answer for
// text no catalog recognises, exactly as narrate is the router's.
func VoicedMove(slug string) bool {
	m, ok := moveCatalog[strings.TrimSpace(slug)]
	return ok && m.Voiced
}

// QuietMove is the pressure valve, and it is named here because two rules refer to it: it can
// never run three deep, and it is the fallback when a beat should not press at all.
const QuietMove = "a-quiet-moment"

// runOf counts how many of the most recent moves in a row satisfy pred.
func runOf(recent []string, pred func(Move) bool) int {
	n := 0
	for _, slug := range recent {
		m, ok := moveCatalog[slug]
		if !ok || !pred(m) {
			return n
		}
		n++
	}
	return n
}

// runOfSoft counts consecutive recent beats that did not press. An unknown or empty slug
// breaks the run rather than extending it: a turn nobody chose a move for is not evidence of
// patience.
func runOfSoft(recent []string) int {
	return runOf(recent, func(m Move) bool { return !m.Hard })
}

// MoveGloss renders one move for a prompt, in the campaign's language, falling back to
// English wording for a language that has not translated it yet.
func MoveGloss(slug, lang string) string {
	m, ok := localizedMove(slug, lang)
	if !ok {
		return ""
	}
	return m.Gloss
}

// KnownMove reports whether a slug is in the catalog. Everything the model returns goes
// through this: a grammar KoboldCpp cannot parse is discarded silently, so a move slug is
// untrusted text like every other agent output.
func KnownMove(slug string) bool {
	_, ok := moveCatalog[strings.TrimSpace(slug)]
	return ok
}

var moveTranslations = loadMoveTranslations()

func loadMoveTranslations() map[string]map[string]moveEntry {
	out := map[string]map[string]moveEntry{}
	entries, err := moveFS.ReadDir("moves")
	if err != nil {
		panic("moves: " + err.Error())
	}
	for _, f := range entries {
		lang := strings.TrimSuffix(f.Name(), ".json")
		if lang == "en" {
			continue
		}
		m := map[string]moveEntry{}
		mustUnmarshalMoves("moves/"+f.Name(), &m)
		out[lang] = m
	}
	return out
}

func localizedMove(slug, lang string) (Move, bool) {
	m, ok := moveCatalog[strings.TrimSpace(slug)]
	if !ok {
		return Move{}, false
	}
	if tr, ok := moveTranslations[lang][slug]; ok {
		if tr.Label != "" {
			m.Label = tr.Label
		}
		if tr.Gloss != "" {
			m.Gloss = tr.Gloss
		}
	}
	return m, true
}

// MoveWinds reports whether a move turns the screw on something already coming.
//
// A lookup, matching MoveCondition and VoicedMove: the caller stores a slug on the turn and
// asks the catalog what it means, so there is one authority rather than a copy travelling
// beside it. An unknown or empty slug does not wind.
func MoveWinds(slug string) bool {
	m, ok := moveCatalog[strings.TrimSpace(slug)]
	return ok && m.Winds
}

// MoveCondition is the condition a move puts on the player, empty for a move with no
// mechanical arm and for a slug the catalog does not hold.
//
// A lookup rather than a field on beatPlan, matching MoveGloss and VoicedMove: the caller
// stores a slug on the turn and asks the catalog what it means, so there is one authority on
// what a move is and not a copy travelling beside it.
func MoveCondition(slug string) string {
	m, ok := moveCatalog[strings.TrimSpace(slug)]
	if !ok {
		return ""
	}
	return m.Condition
}
