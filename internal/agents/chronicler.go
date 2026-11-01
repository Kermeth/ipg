package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
)

// BuildChroniclerGrammar constrains the scene-end extraction.
//
// Positive classes and no whitespace rule, for the reasons set out in grammar.go. This is the
// longest generation in the app, so compactness matters most here. Prose allows ordinary
// punctuation and accented letters so a Spanish campaign can be summarised properly.
// Three arrays were added at once rather than one per milestone, deliberately: this is the
// longest generation in the app and the riskiest agent in it, so it earns ONE measurement
// against endscene_live_test.go rather than three. If the pass regresses, `items` is the array
// to drop — it is the one system with a good manual path.
//
// `places` reuses `names`, which means a place name is limited to the same class a character
// name is: no accents. That is a pre-existing limit on this grammar rather than a new one, and
// sharing the rule is worth more than a fourth prose class.
// A builder rather than a constant, and only since `places` grew from a bare name to an
// object: the conditions a proposed place may carry are the PLACE catalog's, and a catalog
// lives in Go. Enumerating them into the grammar is the discipline AllowedMoves, StayHandle and
// BystanderGrammar all landed on — a slug outside the catalog is unemittable rather than
// validated away afterwards, which matters here because a place condition is a rider on every
// roll made in that room.
// stageDone is present only when the campaign HAS a live arc stage, which is MayVoice's
// treatment of the speaker field and the Director's of the step: a question whose only correct
// answer is "no" for every campaign that has no spine is a question a small model answers
// wrongly, and its absence keeps the grammar byte-for-byte what it was for those campaigns.
//
// It is a SCALAR rather than a sixth array, and that is the whole reason it is affordable. Each
// array on this agent measured +22% on a scene close already running ~12s; a bool and a short
// prose field cost a handful of tokens. It also has no empty-list bias to fight, which is the
// failure every array here has had to be defended against.
func BuildChroniclerGrammar(conditions []string, hasStage bool) string {
	stage := ""
	if hasStage {
		stage = `,\"stage_done\":" bool ",\"stage_note\":" prose "`
	}
	return `root ::= "{\"title\":" prose ",\"summary\":" prose ",\"facts\":" facts ",\"episodes\":" episodes ",\"updates\":" updates ",\"places\":" places ",\"items\":" items ",\"objectives\":" objs ",\"quests\":" quests ` + stage + `",\"threats\":" threats "}"
facts    ::= "[" (fact ("," fact)*)? "]"
fact     ::= "{\"text\":" prose ",\"witnesses\":" names ",\"salience\":" sal "}"
episodes ::= "[" (episode ("," episode)*)? "]"
episode  ::= "{\"entity\":" name ",\"text\":" prose ",\"salience\":" sal "}"
updates  ::= "[" (update ("," update)*)? "]"
update   ::= "{\"entity\":" name ",\"disposition_delta\":" delta ",\"reason\":" prose ",\"short_term_goal\":" prose ",\"goal_status\":" status "}"
items    ::= "[" (item ("," item)*)? "]"
item     ::= "{\"holder\":" name ",\"item\":" prose ",\"lost\":" bool "}"
objs     ::= "[" (obj ("," obj)*)? "]"
places   ::= "[" (place ("," place)*)? "]"
place    ::= "{\"name\":" prose ",\"description\":" prose ",\"conditions\":" conds "}"
quests   ::= "[" (quest ("," quest)*)? "]"
quest    ::= "{\"title\":" prose ",\"detail\":" prose ",\"next_step\":" prose "}"
threats  ::= "[" (threat ("," threat)*)? "]"
threat   ::= "{\"name\":" prose ",\"detail\":" prose "}"
obj      ::= "{\"id\":" name ",\"move\":" mv ",\"status\":" status ",\"note\":" prose "}"
names    ::= "[" (name ("," name)*)? "]"
bool     ::= "true" | "false"
mv       ::= "-1" | "0" | "1"
status   ::= "\"active\"" | "\"blocked\"" | "\"achieved\"" | "\"abandoned\""
delta    ::= "-2" | "-1" | "0" | "1" | "2"
sal      ::= "1" | "2" | "3" | "4" | "5"
name     ::= "\"" [a-zA-Z0-9 '-]* "\""
prose    ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""
conds    ::= "[" (cond ("," cond)*)? "]"
cond     ::= ` + quotedAlt(conditions)
}

// ChronicleInput is one scene handed to the chronicler.
type ChronicleInput struct {
	NarrativeLang string
	// There is deliberately no Canon here, and unlike the skill check's the missing field is
	// not merely redundant — it would be harmful. The chronicler records what HAPPENED; the
	// plot checker then weighs those facts against the world's rules and reports what
	// contradicts them. A chronicler shown canon while it writes will quietly conform the
	// scene to it, and the contradiction the checker exists to find is laundered before the
	// checker ever sees it. Canon reaches this pass afterwards, through checkCanon, or not
	// at all.
	//
	// PlayerName and Present are the entity names the extraction may refer to. Anything
	// outside this list is rejected on the way in, so the chronicler cannot invent people.
	PlayerName string
	Present    []string
	// Transcript is the scene, oldest first.
	Transcript []Exchange
	// KnownPlaces are the places the campaign already holds, so the chronicler proposes the
	// tavern once rather than at every scene end that happens in it.
	KnownPlaces []string
	// PlaceVocabulary is the PLACE catalog — what a proposed place may be like.
	//
	// The third catalog and never the condition one, for its own stated reason: a `wounded`
	// tavern would carry an until-healed tag no healing path can ever reach. Enumerated into
	// the grammar rather than merely listed in the prompt, so an invented slug is
	// unemittable — a place condition is a rider on every roll made in that room.
	PlaceVocabulary []string
	// Stage is the stretch of the campaign's arc it is currently in, and Ends is what would
	// move it past — empty for a campaign with no spine, which is what makes the whole stage
	// question absent from both the prompt and the grammar for those.
	//
	// Only the CURRENT stage, never the list. A chronicler shown the stages still to come reads
	// the scene towards them, which is the chronicler-and-canon problem exactly: the pass whose
	// job is to record what happened must not be shown what was supposed to happen.
	Stage string
	Ends  string
	// Coming names what the campaign already has on a clock, for KnownPlaces' reason and more
	// sharply. A model asked at every scene end whether anything is looming will answer with
	// the same monster every time — it is still looming, which is what a threat IS — and four
	// copies of it in the review is a review nobody reads.
	//
	// Names only. The clock, the detail and how close it is are all deliberately withheld: the
	// question here is "is this already known", not "how is it going", and a chronicler shown
	// how near something is would start writing the scene towards it.
	Coming []string
	// Objectives are what the player is working on, offered as short handles exactly as the
	// skill check offers its targets. A store id is a hex string a small model has no reason
	// to reproduce accurately, and the grammar's name class would not permit one anyway.
	Objectives []OpenObjective
}

// OpenObjective is one thing the player is working on, as the chronicler is shown it.
type OpenObjective struct {
	// ID is the store id, never sent to the model — the handle is what crosses.
	ID       string
	Title    string
	Progress int
}

// objectiveHandle is the short label an objective is offered under, by position. A mirror of
// handleFor, and separate so the two vocabularies cannot be confused for each other in a
// prompt that contains both.
func objectiveHandle(i int) string { return fmt.Sprintf("o%d", i+1) }

// ChronicleFact is something that happened and who saw it.
type ChronicleFact struct {
	Text      string   `json:"text"`
	Witnesses []string `json:"witnesses"`
	Salience  int      `json:"salience"`
}

// ChronicleEpisode is an event as one entity remembers it.
type ChronicleEpisode struct {
	Entity   string `json:"entity"`
	Text     string `json:"text"`
	Salience int    `json:"salience"`
}

// ChronicleUpdate moves an NPC's feelings and goals.
type ChronicleUpdate struct {
	Entity           string `json:"entity"`
	DispositionDelta int    `json:"disposition_delta"`
	Reason           string `json:"reason"`
	ShortTermGoal    string `json:"short_term_goal"`
	GoalStatus       string `json:"goal_status"`
}

// ChronicleItem is something changing hands, or being lost.
//
// No quantity and no grant, ever. A model that decides an item is worth +1 has decided the
// difficulty of every future roll, unreviewably, and one that decides a purse holds forty
// marks has done arithmetic across a transcript. Both are set by the player on accept.
type ChronicleItem struct {
	Holder string `json:"holder"`
	Item   string `json:"item"`
	Lost   bool   `json:"lost"`
}

// MaxProposedConditions caps how many conditions one proposed place may carry.
//
// Three, matching the cartographer's MaxPlaceConditions. A room with four things true of it is
// a room the model is describing rather than characterising, and each one is a rider on every
// roll made there.
const MaxProposedConditions = 3

// ChroniclePlace is somewhere the scene happened that the map does not have yet.
//
// Proposed, never created — like every other array here. Conditions come from the PLACE catalog
// and are enumerated into the grammar, so this cannot invent one; the review is where a player
// corrects the description or drops a condition before anything is written.
type ChroniclePlace struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Conditions  []string `json:"conditions"`
}

// MaxProposedThreats caps how many one scene may propose.
//
// Two. A scene that genuinely started two things is a busy scene; one that started three is a
// model listing everything mildly ominous in the transcript, which is the failure this cap
// exists to bound rather than to argue with. It is smaller than the other arrays' implicit
// caps because a threat is the most expensive kind of proposal to accept by mistake: it comes
// back every scene close from then on, under its own power.
// MaxProposedQuests caps how many new things to do one scene may turn up.
//
// Two, against MaxObjectives' four: this fires at EVERY close rather than once over a document,
// so the ceiling that matters is how fast a journal fills. A scene that genuinely produced three
// errands will propose the third at the next close, the threats array's self-retry.
const MaxProposedQuests = 2

const MaxProposedThreats = 2

// ChronicleThreat is a danger the scene showed circling.
//
// Proposed, never created. It arrives with a name and a line of prose and NO CLOCK: how many
// segments a threat needs is the one dial that makes authoring one mean anything, and a model
// that set it would be deciding how many scenes the campaign has before the monster arrives.
// That is the same argument that keeps a grant off a proposed item — a model may invent where a
// wrong guess is prose, and may not where it is arithmetic.
//
// It carries no entity either. The chronicler validates names against the cast, so it could name
// one; but pointing a threat at a character PROMOTES that character out of being a walk-on, and
// promoting somebody permanently is exactly the kind of commitment propose-then-accept exists to
// keep on the player's side of the line.
type ChronicleThreat struct {
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

// ChronicleObjectiveMove is a nudge to something the player is working on.
type ChronicleObjectiveMove struct {
	// Handle is what the model answered with; ID is what it resolved to. Kept apart so a
	// handle matching nothing is visibly a rejection rather than an empty id nobody noticed.
	Handle string `json:"id"`
	ID     string `json:"-"`
	// Move is -1, 0 or +1: one rung per scene at most, whatever was asked for.
	Move   int    `json:"move"`
	Status string `json:"status"`
	Note   string `json:"note"`
	// NeedsConfirming marks a close — achieved or abandoned. Completing a quest is the
	// payload of the whole system, so it is downgraded to a proposal rather than applied:
	// a model firing it unattended will fire it wrong, and unlike a disposition swing it is
	// not reversible in the player's head.
	NeedsConfirming bool `json:"-"`
}

// ChronicleQuest is something worth doing that the scene turned up.
//
// The same three fields the loremaster's objectives pass produces, because they are the same
// thing arriving by a different road — one read out of a world's notes, one out of a scene that
// happened.
type ChronicleQuest struct {
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	NextStep string `json:"next_step"`
}

// Chronicle is the extraction, after validation.
type Chronicle struct {
	// Title names the scene in the journal. Short by instruction and by force: a model asked
	// for six words will sometimes write a sentence, and a log of sentences is unreadable.
	Title    string             `json:"title"`
	Summary  string             `json:"summary"`
	Facts    []ChronicleFact    `json:"facts"`
	Episodes []ChronicleEpisode `json:"episodes"`
	Updates  []ChronicleUpdate  `json:"updates"`
	// Places, Items and Objectives are PROPOSALS, with one exception: an objective move that
	// only nudges progress or marks something stuck is applied, because both are reversible
	// in a click and neither is the payload of the system.
	//
	// A place arrives with a description and whatever conditions the scene showed, and for
	// twelve milestones it arrived as a bare name.
	//
	// The old comment here said a description would be "a paragraph in every future prompt
	// written by an agent nobody reviewed". That premise stopped being true: the
	// CARTOGRAPHER already emits descriptions and conditions for an authored map and
	// AcceptPlaces writes both, through a review panel with a checkbox per row. Neither path
	// is unreviewed — a proposal lands in `proposals` and nothing is written until a player
	// says so, which is what that table is for. What changes is that the two paths stop
	// disagreeing about what a proposed place is worth, and that everything the story
	// invents stops arriving blank for somebody to fill in by hand.
	Places     []ChroniclePlace         `json:"places"`
	Items      []ChronicleItem          `json:"items"`
	Objectives []ChronicleObjectiveMove `json:"objectives"`
	// Quests are things worth doing that the scene turned up, which the player does not already
	// hold.
	//
	// Proposals, always. Until this array existed the chronicler could only ever CLOSE an
	// objective the player already had, so a story that produced a debt, a name to find or a
	// door to get through had no route into `objectives` at all — the player had to notice and
	// type it, which is the manual bookkeeping this whole pass exists to remove.
	//
	// Placed second-to-last, ahead of threats, which keeps that array's own argument intact: a
	// truncated answer loses whatever is last, and of the six a missed threat is the one that
	// costs least because the thing it is about is still circling.
	Quests []ChronicleQuest `json:"quests"`
	// StageDone is the chronicler's answer to whether the campaign has moved past the stretch
	// of its arc it was in, with StageNote as the one line saying why.
	//
	// Asked ONLY when there is a live stage, and answered as a scalar rather than an array for
	// the reason in BuildChroniclerGrammar. It is a PROPOSAL like everything else here that
	// matters — ObjectiveService.Close's rule one level up: advancing the spine is the largest
	// claim anything in this app can make about a campaign.
	StageDone bool   `json:"stage_done"`
	StageNote string `json:"stage_note"`
	// Threats are dangers the scene showed circling: something the story has been building
	// towards that nobody has given a clock to yet.
	//
	// LAST in the root rule, and that position is deliberate rather than incidental. A
	// truncated answer loses everything after the point it stopped, so whatever is last is
	// what gets lost — and of the four arrays this is the one that should be. Places, items
	// and objectives all describe things that HAPPENED and cannot be recovered from
	// anywhere else; a threat the pass missed is one the next scene close can notice again,
	// because the thing it is about is still circling.
	Threats []ChronicleThreat `json:"threats"`
	// Raw is the model's unmodified reply, stored in the audit trail so a bad pass can be
	// diagnosed against what was actually applied.
	Raw string `json:"-"`
	// Rejected records what was thrown away and why, for the same reason.
	Rejected []string `json:"rejected,omitempty"`
}

// Chronicler extracts durable memory from a finished scene.
//
// It runs off the player's turn, on the same serialized queue, because KoboldCpp can only do
// one thing at a time and a player waiting on bookkeeping is a player watching a spinner.
type Chronicler struct {
	client *kobold.Client
}

// NewChronicler builds the agent.
func NewChronicler(client *kobold.Client) *Chronicler { return &Chronicler{client: client} }

const chroniclerSystem = `You are the record-keeper of a tabletop roleplaying game. A scene has ended.

Extract what should be remembered. Be sparing: record what will still matter in ten sessions,
not everything that happened.

- "title": what to call this scene, at most six words. No punctuation at the end.
- "summary": two or three sentences covering the scene.
- "facts": things that are now true of the world. For each, list ONLY the characters who were
  present and actually saw or heard it. A character who was not there must not be listed.
- "episodes": what a specific character will personally remember, in their own terms.
- "updates": how a character's feelings or goals changed, if they did.
- "places": somewhere the scene happened that is not already on the list of known places.
  "name" is what would be written on a sign. "description" is one sentence on what it is like
  to stand there. "conditions" are chosen from the fixed list below and ONLY when the scene
  actually showed it — a cellar nobody could see in is "pitch-dark"; a room that was merely
  described has none, and most have none. Leave the whole list empty if nowhere new was named.
- "items": things that changed hands or were lost. "holder" is who has it now, from the
  character list; "lost" is true when it was destroyed, spent or left behind. Name the thing
  as it would be said — "a rusted iron key" — and never its worth, its quantity or what it
  does for whoever holds it.
- "objectives": progress on what the player is working on, by the id in brackets. "move" is
  -1, 0 or 1 and nothing else: one step per scene. Say "achieved" or "abandoned" only when the
  scene truly settled it.
- "threats": dangers the scene showed CIRCLING — something building towards the player that has
  not landed yet. A thing seen at a distance, a warning, a deadline, someone hunting them.
  Usually none: leave it empty unless the scene really pointed at something. Never something
  that already happened, never something already listed as coming, and never a person the
  player is merely in an argument with. "name" is what it would be called; "detail" is one line
  saying what happens when it finally arrives — a plain sentence, and nothing after it.

Salience, on facts and episodes, is 1 for a detail and 5 for something that changes everything.
Only ever refer to characters by their exact name from the list given.

Reply with JSON only.`

// Extract runs the chronicler over a scene.
//
// Validation is strict and rejections are recorded rather than silently dropped: this pass
// rewrites world state with nobody watching, so a wrong entity name or an out-of-range delta
// must be impossible to apply, and diagnosable afterwards.
func (c *Chronicler) Extract(ctx context.Context, in ChronicleInput) (Chronicle, error) {
	out, err := c.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: c.systemPrompt(in)},
			{Role: kobold.RoleUser, Content: renderTranscript(in.Transcript)},
		},
		// 700 for five keys, 820 when the three proposal arrays were added, 900 for the
		// fourth, 980 when `places` grew from a bare name to an object with a description and
		// conditions. The failure mode of overrunning it is the worst one this agent has: the
		// arrays are LAST in the root rule, so a truncated answer has already emitted the
		// title, the summary and the facts — and then loses all of them, because unterminated
		// JSON does not parse. closeJSON is the second half of that defence, and `threats`
		// being last in the root rule is the third: of the four arrays it is the one that can
		// afford to be lost, because the thing it is about is still circling at the next close.
		// 980 → 1080 with the quests array. The arrays here are last in the root rule, so a
		// truncated answer loses them WHOLE rather than partially — the failure is total, which
		// is the opposite of how the rest of this pass degrades — and closeJSON plus headroom
		// are the two defences. Each previous array measured +22% on the close; this one is the
		// sixth and the cap moves with it rather than after somebody notices a scene that
		// recorded nothing.
		MaxTokens: 1080,
		// Low: this is bookkeeping, not storytelling.
		Temperature: 0.2,
		Grammar:     BuildChroniclerGrammar(in.PlaceVocabulary, in.Stage != ""),
	})
	if err != nil {
		return Chronicle{}, err
	}

	ch, err := parseChronicle(out, in)
	if err != nil {
		return Chronicle{}, apperr.New(apperr.CodeKoboldBadResponse, "chronicle unusable: %v", err)
	}
	return ch, nil
}

func (in ChronicleInput) knownNames() map[string]string {
	known := map[string]string{}
	if in.PlayerName != "" {
		known[strings.ToLower(in.PlayerName)] = in.PlayerName
	}
	for _, n := range in.Present {
		known[strings.ToLower(strings.TrimSpace(n))] = n
	}
	return known
}

// ParseChronicle decodes and validates, dropping anything that names an unknown entity.
//
// Exported so the tests use the same validation the live path does — this pass rewrites world
// state unattended, and a second implementation of "what is allowed" would be the last place
// anybody would look for a divergence.
func ParseChronicle(out string, in ChronicleInput) (Chronicle, error) {
	return parseChronicle(out, in)
}

func parseChronicle(out string, in ChronicleInput) (Chronicle, error) {
	known := in.knownNames()
	text := extractJSON(out)

	var raw Chronicle
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		// A truncated answer is the expected shape of failure here, not an exotic one: this
		// is the longest generation in the app and the proposal arrays sit at the end of it.
		// Closing the brackets turns "the scene was not remembered at all" into "the last
		// array is short", which is a far better trade for a pass that also carries the
		// title, the summary and every fact.
		repaired := closeJSON(text)
		if repaired == text {
			return Chronicle{}, fmt.Errorf("decoding: %w", err)
		}
		if err := json.Unmarshal([]byte(repaired), &raw); err != nil {
			return Chronicle{}, fmt.Errorf("decoding: %w", err)
		}
	}
	raw.Raw = out

	resolve := func(name string) (string, bool) {
		canonical, ok := known[strings.ToLower(strings.TrimSpace(name))]
		return canonical, ok
	}

	ch := Chronicle{
		Title:   trimTitle(raw.Title),
		Summary: strings.TrimSpace(raw.Summary),
		Raw:     out,
	}

	for _, f := range raw.Facts {
		f.Text = strings.TrimSpace(f.Text)
		if f.Text == "" {
			continue
		}
		var witnesses []string
		for _, w := range f.Witnesses {
			if canonical, ok := resolve(w); ok {
				witnesses = append(witnesses, canonical)
			} else {
				ch.Rejected = append(ch.Rejected,
					fmt.Sprintf("unknown witness %q on fact %q", w, truncate(f.Text)))
			}
		}
		// A fact nobody witnessed can never be retrieved, so it is not worth storing.
		if len(witnesses) == 0 {
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("no known witness for fact %q", truncate(f.Text)))
			continue
		}
		f.Witnesses = witnesses
		f.Salience = clamp(f.Salience, 1, 5)
		ch.Facts = append(ch.Facts, f)
	}

	for _, e := range raw.Episodes {
		e.Text = strings.TrimSpace(e.Text)
		canonical, ok := resolve(e.Entity)
		if !ok || e.Text == "" {
			ch.Rejected = append(ch.Rejected,
				fmt.Sprintf("episode for unknown entity %q", e.Entity))
			continue
		}
		e.Entity = canonical
		e.Salience = clamp(e.Salience, 1, 5)
		ch.Episodes = append(ch.Episodes, e)
	}

	for _, u := range raw.Updates {
		canonical, ok := resolve(u.Entity)
		if !ok {
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("update for unknown entity %q", u.Entity))
			continue
		}
		u.Entity = canonical
		// A single scene can nudge a relationship, never transform it. Without this cap a
		// runaway pass could swing an NPC from devoted to hostile in one exchange.
		u.DispositionDelta = clamp(u.DispositionDelta, -2, 2)
		u.Reason = strings.TrimSpace(u.Reason)
		u.ShortTermGoal = strings.TrimSpace(u.ShortTermGoal)
		switch u.GoalStatus {
		case "active", "blocked", "achieved", "abandoned":
		default:
			u.GoalStatus = ""
		}
		ch.Updates = append(ch.Updates, u)
	}

	parseProposals(&ch, raw, known, in)
	return ch, nil
}

// parseProposals validates the three arrays that become proposals rather than rows.
//
// Split out from parseChronicle because it needs things that pass does not: the places the
// campaign already holds, and the objective handles that were offered. Everything here is a
// suggestion for a player to rule on, so a rejection costs nothing and is recorded.
func parseProposals(ch *Chronicle, raw Chronicle, known map[string]string, in ChronicleInput) {
	heldPlace := make(map[string]bool, len(in.KnownPlaces))
	for _, p := range in.KnownPlaces {
		heldPlace[strings.ToLower(strings.TrimSpace(p))] = true
	}

	// The place vocabulary, as a set, so a condition outside it is dropped rather than written.
	// The grammar already makes one unemittable; this is what holds when KoboldCpp discards a
	// grammar it cannot parse, which it does silently.
	allowed := make(map[string]bool, len(in.PlaceVocabulary))
	for _, slug := range in.PlaceVocabulary {
		allowed[slug] = true
	}

	for _, proposed := range raw.Places {
		place := ProposedPlaceName(proposed.Name)
		if place == "" {
			ch.Rejected = append(ch.Rejected,
				fmt.Sprintf("not a place name: %q", truncate(proposed.Name)))
			continue
		}
		if heldPlace[strings.ToLower(place)] {
			continue // already on the map; proposing it again every scene is noise
		}
		// A place called Torvin is the model confusing a person for a room, which is exactly
		// the mistake a scene full of people and one tavern invites.
		if _, isPerson := known[strings.ToLower(place)]; isPerson {
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("%q is a character, not a place", place))
			continue
		}
		heldPlace[strings.ToLower(place)] = true

		conditions := make([]string, 0, MaxProposedConditions)
		seen := map[string]bool{}
		for _, slug := range proposed.Conditions {
			slug = strings.ToLower(strings.TrimSpace(slug))
			if !allowed[slug] || seen[slug] || len(conditions) >= MaxProposedConditions {
				continue
			}
			seen[slug] = true
			conditions = append(conditions, slug)
		}
		ch.Places = append(ch.Places, ChroniclePlace{
			Name: place, Description: strings.TrimSpace(proposed.Description),
			Conditions: conditions,
		})
	}

	for _, item := range raw.Items {
		name := ProposedItemName(item.Item)
		if name == "" {
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("not an item name: %q", truncate(item.Item)))
			continue
		}
		holder, ok := known[strings.ToLower(strings.TrimSpace(item.Holder))]
		if !ok {
			// The same whitelist witnesses are checked against. An item held by somebody who
			// does not exist is an invented character arriving through a side door.
			ch.Rejected = append(ch.Rejected,
				fmt.Sprintf("unknown holder %q for item %q", item.Holder, truncate(name)))
			continue
		}
		ch.Items = append(ch.Items, ChronicleItem{Holder: holder, Item: name, Lost: item.Lost})
	}

	byHandle := make(map[string]string, len(in.Objectives))
	for i, o := range in.Objectives {
		byHandle[objectiveHandle(i)] = o.ID
	}
	moved := map[string]bool{}
	for _, o := range raw.Objectives {
		id, ok := byHandle[strings.ToLower(strings.TrimSpace(o.Handle))]
		if !ok {
			// A handle matching nothing resolves to NONE, never to a guess. Advancing the
			// wrong quest is worse than advancing none, because nobody would think to look.
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("unknown objective %q", o.Handle))
			continue
		}
		if moved[id] {
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("objective %q moved twice", o.Handle))
			continue
		}
		moved[id] = true

		// One rung per scene, whatever was asked for. The grammar already says -1|0|1, but a
		// grammar KoboldCpp cannot parse is discarded silently, so the cap is enforced here
		// as well.
		move := clamp(o.Move, -1, 1)
		status := o.Status
		switch status {
		case "active", "blocked", "achieved", "abandoned":
		default:
			status = ""
		}
		needs := status == "achieved" || status == "abandoned"
		if move == 0 && status == "" {
			continue // nothing to say about it
		}
		ch.Objectives = append(ch.Objectives, ChronicleObjectiveMove{
			Handle: o.Handle, ID: id, Move: move, Status: status,
			Note: strings.TrimSpace(o.Note), NeedsConfirming: needs,
		})
	}

	// Quests the scene turned up. Capped, and deduplicated against what the player is ALREADY
	// working on — the threats array's argument arriving one list over: a chronicler asked at
	// every close what is worth doing will keep proposing the errand the player is halfway
	// through, and a review filling with things they already have is a review nobody reads.
	//
	// The title goes through ProposedObjectiveTitle, which is the same gate AcceptCanon and
	// ObjectiveService.Save use. It refuses commas, colons and brackets, so a prose title is
	// rejected here rather than written and then silently thrown away downstream.
	working := make(map[string]bool, len(in.Objectives))
	for _, o := range in.Objectives {
		working[strings.ToLower(strings.TrimSpace(o.Title))] = true
	}
	for _, q := range raw.Quests {
		if len(ch.Quests) >= MaxProposedQuests {
			break
		}
		title := ProposedObjectiveTitle(q.Title)
		if title == "" {
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("not an objective: %q", truncate(q.Title)))
			continue
		}
		if working[strings.ToLower(title)] {
			continue // they already have it
		}
		working[strings.ToLower(title)] = true
		ch.Quests = append(ch.Quests, ChronicleQuest{
			Title:    title,
			Detail:   strings.TrimSpace(q.Detail),
			NextStep: strings.TrimSpace(q.NextStep),
		})
	}

	// The spine moving on, and it is only ever ANSWERED when it was asked. A campaign with no
	// live stage never had the field in its grammar, so a true here would be a model writing
	// into a shape it was not given — discarded rather than trusted, the same rule that governs
	// every other answer in this file.
	if strings.TrimSpace(in.Stage) != "" {
		ch.StageDone = raw.StageDone
		ch.StageNote = strings.TrimSpace(raw.StageNote)
	}

	// Threats the scene showed circling. Capped at MaxProposedThreats, and deduplicated
	// against what the campaign already has coming: a model asked every scene end whether
	// anything is looming will keep proposing the same monster, and a review filling up
	// with four copies of it is a review nobody reads.
	held := make(map[string]bool, len(in.Coming))
	for _, name := range in.Coming {
		held[strings.ToLower(strings.TrimSpace(name))] = true
	}
	for _, th := range raw.Threats {
		if len(ch.Threats) >= MaxProposedThreats {
			break
		}
		// ProposedItemName's licence rather than ProposedName's, for that function's own
		// stated reason: it refuses descriptions, which is right for a person and wrong
		// here. "the thing in the flooded levels" is a threat's name.
		name := ProposedItemName(th.Name)
		if name == "" {
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("not a threat name: %q", truncate(th.Name)))
			continue
		}
		if held[strings.ToLower(name)] {
			continue // already coming; proposing it again every scene is noise
		}
		held[strings.ToLower(name)] = true
		ch.Threats = append(ch.Threats, ChronicleThreat{
			Name: name, Detail: strings.TrimSpace(th.Detail),
		})
	}
}

func (c *Chronicler) systemPrompt(in ChronicleInput) string {
	names := make([]string, 0, len(in.Present)+1)
	if in.PlayerName != "" {
		names = append(names, in.PlayerName+" (the player)")
	}
	names = append(names, in.Present...)

	objectives := make([]string, 0, len(in.Objectives))
	for i, o := range in.Objectives {
		objectives = append(objectives,
			"- "+o.Title+" ["+objectiveHandle(i)+"] — "+ProgressWord(o.Progress))
	}

	return join(
		chroniclerSystem,
		section("Characters", strings.Join(names, ", ")),
		section("Places already known", strings.Join(in.KnownPlaces, ", ")),
		section("The only conditions a place may have", strings.Join(in.PlaceVocabulary, ", ")),
		section("Already coming", strings.Join(in.Coming, ", ")),
		section("What the player is working on", strings.Join(objectives, "\n")),
		// Where the campaign is in its own shape, and the one question asked about it. Rendered
		// only when there IS a stage, so the prompt for a campaign with no spine is unchanged.
		section("The stretch of the story this is", stageQuestion(in.Stage, in.Ends)),
		// The record is written in the campaign's language because everything downstream —
		// digests, retrieval, summaries — reads it back in that language.
		languageDirective(in.NarrativeLang),
	)
}

// stageQuestion states where the campaign is and asks the one thing about it.
//
// It renders to nothing without a stage, which keeps the whole feature absent from every
// campaign that has no spine — openingPaceRule's rule and registerDirective's.
//
// The bias is pushed hard toward "not yet", for the reason speakerQuestion spends a paragraph
// arguing for silence: a model asked at every scene end whether the story has moved on will say
// yes, and a spine that advances at every close is a campaign with no shape at all.
func stageQuestion(stage, ends string) string {
	stage = strings.TrimSpace(stage)
	if stage == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(stage)
	if ends = strings.TrimSpace(ends); ends != "" {
		b.WriteString("\nIt is over when: " + ends)
	}
	b.WriteString("\n\nSet \"stage_done\" true ONLY if this scene is the one that finished it — " +
		"the thing above has actually happened, on the page, in what you have just read. " +
		"Almost always it is false: a story spends many scenes in one stretch, and a stretch " +
		"the player is still working through is not over because they made progress in it. " +
		"\"stage_note\" is one line saying why, either way.")
	return b.String()
}

// renderTranscript lays the scene out for the pass that decides who did what.
//
// The speaker's NAME, not the word "NPC". For thirteen milestones every character in the scene
// was rendered as the same three letters, so the one pass whose entire job is attributing facts
// to the people who witnessed them read a transcript in which two characters were indistinct.
// It validates every name it emits against the cast whitelist, which catches an INVENTED
// person and cannot catch a real one credited with somebody else's line — and that fact then
// lands in the wrong digest and comes back next scene as a character remembering something
// they never did.
//
// A turn with no speaker on it falls back to the old label: it is a row written before
// store.Turn.Speaker existed, and "NPC" is at least honest about knowing nothing.
func renderTranscript(turns []Exchange) string {
	var b strings.Builder
	for _, t := range turns {
		who := "Narrator"
		switch t.Role {
		case "player":
			who = "Player"
		case "npc":
			if who = strings.TrimSpace(t.Speaker); who == "" {
				who = "NPC"
			}
		}
		fmt.Fprintf(&b, "%s: %s\n", who, t.Content)
	}
	if b.Len() == 0 {
		return "(nothing happened)"
	}
	return b.String()
}

// extractJSON pulls the object out of a reply, tolerating markdown fences and stray prose —
// which is what an unconstrained model produces when a grammar silently fails.
func extractJSON(out string) string {
	text := strings.TrimSpace(out)
	if strings.HasPrefix(text, "```") {
		if i := strings.Index(text, "\n"); i >= 0 {
			text = text[i+1:]
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	}
	if i, j := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && j > i {
		text = text[i : j+1]
	}
	return text
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// trimTitle keeps a scene name to a headline. The grammar cannot count words, so this does.
func trimTitle(s string) string {
	s = strings.Trim(strings.TrimSpace(s), " .,;:!?-")
	if words := strings.Fields(s); len(words) > 8 {
		s = strings.Join(words[:8], " ")
	}
	return s
}

func truncate(s string) string {
	if len([]rune(s)) <= 40 {
		return s
	}
	return string([]rune(s)[:40]) + "…"
}
