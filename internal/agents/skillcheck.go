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

// SkillCheckInput is everything the agent needs to classify an action.
type SkillCheckInput struct {
	NarrativeLang string
	// There is deliberately no Canon here, and there was a declared-and-never-set field
	// saying otherwise for thirteen milestones. Canon already reaches the roll MECHANICALLY:
	// an authored world rule carries a rider, ActiveRiders feeds rules.Resolve, and the
	// modifier applies whether or not any agent has read the sentence behind it. Handing the
	// referee the block as prose would put 600 tokens of world on the shortest prompt in the
	// app to restate a rule the engine is already enforcing.
	//
	// ActorName and ActorTags describe WHOEVER IS ATTEMPTING THIS, and the prompt shows them
	// under the handle `actor`.
	//
	// The player, on the overwhelming majority of turns. Not always: an NPC can be asked to do
	// something, and — once a plan step says so — an NPC can act unprompted. The field is named
	// for the ROLE rather than for the player because `actor` has to mean one thing.
	//
	// It has to, because `rules.OwnerActor` is also the string "actor": a consequence written
	// `{"owner":"actor"}` resolves to `Request.Actor.ID`, whoever that turns out to be. While
	// the prompt showed the PLAYER under this handle and an NPC could be the one acting, those
	// two readings pointed at different people — so a referee doing what the prompt taught it
	// and writing `owner: actor` to mean the player put the cost on the healer instead. Silently,
	// with the character sheet as the only evidence.
	ActorName string
	ActorTags []rules.Tag
	// ActorID is the attempter's store id, carried so an answer of `actor` can be resolved
	// back to a real entity now that anybody present is a possible TARGET.
	//
	// Never rendered into the prompt — the "who is told what" rule that the referee sees no
	// store ids is unchanged. It rides here for exactly the reason SceneEntity.ID does: the
	// caller needs its answers mapped back, and the mapping table has to travel with the
	// question.
	ActorID string
	// Scene lists other entities present and the tags on them, so the agent can pick a
	// target that already exists rather than inventing a new one every turn.
	//
	// It includes THE PLAYER when the player is not the one attempting — they are an ordinary
	// entity from the referee's point of view once somebody else is holding the dice, and
	// leaving them out would mean an NPC acting on the player had nobody to act on.
	Scene []SceneEntity
	// Pinned says Go decided who is attempting this, so the agent may not.
	//
	// It narrows the grammar's `actor` arm to the one handle, which is AllowedMoves' discipline:
	// an actor the plan did not name is unemittable rather than merely discouraged. Set when a
	// scene-plan step names somebody — the referee still decides the kind, the tags and all
	// three bands, and only that one question is taken away from it.
	Pinned bool
	// Vocabulary is the slugs already in use plus the built-in catalog. Reusing an existing
	// slug is the first defence against a model coining "hurt" beside "wounded".
	Vocabulary []string
	// PlaceConditions are the SLUGS of what is true of the room — pitch-dark, crowded.
	//
	// Slugs and nothing else. The place's name and description belong to the agents that
	// write prose; a referee handed "the Copper Kettle" will pick the building as a target
	// and swing at it, which is why a place must never appear in Scene.
	//
	// They are context for choosing a CONSEQUENCE, not a modifier to apply: Go has already
	// applied them as riders, so the prompt says so outright. Without that line a model
	// reading a list of slugs puts them straight into actor_tags, where they match nothing on
	// the actor and land in IgnoredSlugs — harmless, and noise in the one log that matters.
	PlaceConditions []string
	// PlaceVocabulary is what a roll may make true of the ROOM, and it is a different list
	// from Vocabulary on purpose — the third catalog, whose whole reason for existing is that
	// a tavern must never be able to carry `wounded`.
	//
	// Empty when the scene is nowhere named, which also removes the paragraph offering the
	// room as an owner: a room with no row cannot hold a tag, so inviting the referee to
	// change one would be inviting an op that Resolve then rejects.
	PlaceVocabulary []string
	// Items are the things a roll may ruin, offered as handles exactly as entities are.
	//
	// THE PLAYER'S ONLY, and capped at MaxItemHandles. This is the shortest prompt in the app
	// and every line here competes with the vocabularies below it, so the list is bounded twice
	// over: an NPC's gear is out because walk-ons have no item rows at all and the cast's is
	// rarely modelled, and even the player's is trimmed to what is equipped first. The cost of
	// leaving a thing out is that it cannot be broken this turn; the cost of listing everyone's
	// is a referee that breaks the wrong person's sword.
	Items []ItemHandle
	// ItemVocabulary is what may HAPPEN to a thing — the fourth catalog, and a fourth list for
	// the same reason the third one exists: a sword must never be able to carry `wounded`, and
	// a person must never be `rusted`.
	//
	// Empty when nothing is carried, which also removes the paragraph offering things as
	// owners: a prompt inviting an answer that Resolve then rejects teaches the model to waste
	// tokens.
	ItemVocabulary []string

	// Removable is every slug a `remove` op could actually clear: the WRITTEN tags of the
	// actor, everyone present, the room and the things carried.
	//
	// A granted tag has no row in `tags`, so store.ApplyEffects' remove matches nothing, never
	// reaches `landed`, and the aftermath says nothing — a silent no-op. These are enumerated
	// into the grammar for this one call, so a removal that could not land is unemittable. An
	// empty list drops the `remove` arm outright, which is the honest reading of a turn where
	// nothing written is in play.
	Removable   []string
	PlayerInput string
}

// MaxItemHandles caps how many things are offered to the referee at once.
//
// Four, against RailLimit's eight, because this list is pure prompt budget on the app's
// shortest prompt and there is no screen behind it that has to agree. Equipped things come
// first: what is in somebody's hands is what a roll is most likely to ruin.
const MaxItemHandles = 4

// ItemHandle is one thing the referee may act on.
//
// ID is the real store id and never appears in the prompt, exactly as SceneEntity.ID does not:
// the caller needs its answers mapped back and the mapping table has to travel with the
// question. States are what has already happened to the thing, so the referee does not spend a
// consequence proposing a break that is already true.
type ItemHandle struct {
	ID     string
	Name   string
	States []rules.Tag
}

// SceneEntity is a participant other than the player character.
//
// Name is what the model reads and its handle is what it answers with; the real ID never
// appears in the prompt at all. A store id is a hex string like `chr_9f2c1a7b40de`, which a
// small model has no reason to reproduce accurately and which the grammar's tight character
// class would not even permit it to emit.
type SceneEntity struct {
	ID   string
	Name string
	Tags []rules.Tag
}

// handleFor is the short label an entity is offered under, by position.
//
// Deliberately tiny and grammar-safe: "t1" costs one token and cannot be misspelled, whereas
// asking for the name back reintroduces spaces, accents, and the question of what happens
// when two characters are both called the smith.
func handleFor(i int) string { return fmt.Sprintf("t%d", i+1) }

// handleForItem is the same idea for a thing, in its own letter so an item handle and an
// entity handle can never be mistaken for one another — `t1` is somebody you can swing at and
// `i1` is something that can be ruined, and one op kind aimed at the wrong one is a sword
// carrying `wounded`.
func handleForItem(i int) string { return fmt.Sprintf("i%d", i+1) }

// isItemHandle reports whether an owner the model answered is one of the item handles.
//
// Matched on SHAPE rather than against the list, because normalizeOps runs inside parsePlan,
// which decides which catalog corrects an op and has no item list in front of it. A handle
// that matches the shape and nothing else is corrected by the item catalog and then dropped by
// resolveItemOwners, which does have the list — so a made-up `i9` costs one dropped op rather
// than a tag written onto an owner nothing holds.
//
// Store ids cannot collide: an item's is `itm_…`, which has letters after the i.
func isItemHandle(owner string) bool {
	if len(owner) < 2 || owner[0] != 'i' {
		return false
	}
	for _, r := range owner[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// itemBlock lists the things a roll may ruin, with whatever is already true of them.
func itemBlock(items []ItemHandle) string {
	if len(items) == 0 {
		return ""
	}
	lines := make([]string, 0, len(items))
	for i, it := range items {
		line := fmt.Sprintf("- %s (id: %s)", it.Name, handleForItem(i))
		if len(it.States) > 0 {
			line += " — already " + renderTags(it.States)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// placeConditionBlock states what is true of the room, and that it is already counted.
func placeConditionBlock(slugs []string) string {
	if len(slugs) == 0 {
		return ""
	}
	return strings.Join(slugs, ", ") +
		"\nThese already affect the roll. Do not list them as tags; use them to choose consequences."
}

// CheckPlan is the agent's pre-committed decision.
//
// Consequences for all three bands are chosen BEFORE the dice are rolled, so the model
// states the stakes without knowing the outcome and cannot soften a failure after the fact.
// It also collapses a skill check to two model calls instead of three.
type CheckPlan struct {
	// Kind is what sort of attempt this was, from rules.ActionKinds().
	//
	// It exists so that a rider gated on an action kind can fire at all. For the whole of
	// M0–M8 resolveCheck passed the literal "check", so every such rider was inert while the
	// rule editor went on inviting authors to write them.
	Kind string `json:"kind"`
	// Actor is who is ATTEMPTING this, as the handle it was offered under, or "" for the
	// player character.
	//
	// It exists because an NPC could not act. resolveCheck hardcoded the player, so when a
	// player asked a healer to tend their wound the only roll the engine could construct was
	// the player healing themselves — and mostly no roll happened at all. An NPC acting on the
	// player is an ordinary rules.Resolve with the participants the other way round; the
	// engine has always supported it and nothing ever built one.
	Actor  string `json:"actor"`
	Target string `json:"target"`
	// NewTarget is a character the referee named who is not in the scene yet.
	//
	// Derived, never parsed: the Narrator introduces people in prose, and until the player
	// acts on one there is nothing in the world holding their name. Without this the first
	// blow against anyone the story invented landed on nobody at all.
	NewTarget  string   `json:"-"`
	ActorTags  []string `json:"actor_tags"`
	TargetTags []string `json:"target_tags"`

	OnMiss    []rules.TagOp `json:"on_miss"`
	OnPartial []rules.TagOp `json:"on_partial"`
	OnFull    []rules.TagOp `json:"on_full"`
}

// Consequences converts the plan into the engine's shape.
func (p CheckPlan) Consequences() rules.Consequences {
	return rules.Consequences{OnMiss: p.OnMiss, OnPartial: p.OnPartial, OnFull: p.OnFull}
}

// SkillCheck decides which tags apply and what each outcome costs.
type SkillCheck struct {
	client *kobold.Client
}

// NewSkillCheck builds the agent.
func NewSkillCheck(client *kobold.Client) *SkillCheck { return &SkillCheck{client: client} }

const skillCheckSystem = `You are the referee of a tabletop roleplaying game.

Something is being attempted. Decide four things.

1. What kind of attempt it is. Pick the closest from the list; "other" is a real answer and
   a wrong box is worse than none, because the world's rules are attached to these. Use "mend"
   for tending, healing, repairing or calming — anything meant to take a condition off someone.
   Use "seduce" for an advance on someone: reaching for them, closing the distance, a kiss,
   undressing them, anything asking to be wanted back. It stays "seduce" even when somebody is
   pulled, drawn or led somewhere in the middle of it — "move" is for crossing ground, not for
   what is being asked of the person.

2. WHO is attempting it, in "actor". Usually the acting character, and "actor" is the answer
   then. But when the player asks somebody else to do the thing — a healer to close a wound, a
   smith to mend a blade, a guard to unlock a door — that other person is the one attempting
   it, and their handle goes here. The roll is then theirs and can fail.

3. Which existing tags apply to this attempt. Only list tags that are already present, using
   their exact slug. A tag applies if it plausibly helps or hinders THIS action. "actor_tags"
   are the tags of whoever you named in "actor".

4. What each possible outcome leaves behind. You must fill in all three bands, and you do NOT
   know which one will happen — the dice have not been rolled. Be honest: a miss should cost
   something, a full success usually costs nothing.

Consequence rules:
- "owner" is "actor" for whoever is attempting it, "target" for what they act upon, and
  "scene" for the ROOM itself.
- "op" is "add" to give someone a condition, or "remove" to take one away. A remove is how
  anything is ever healed, cured, calmed, freed or repaired: without one the condition stays
  on that character for the rest of the campaign. If the attempt is meant to fix something,
  the success bands remove it by its exact slug.
- Only remove a condition listed under "Conditions that can be taken away". Anything else is
  either not there or not the kind of thing a roll can lift, and removing it does nothing. To
  ruin a thing somebody is wearing or carrying, add a state to the ITEM instead.
- On a "mend", the one being helped is the TARGET and the one attempting it is the "actor". A
  failed mend leaves the target no better, or worse; it does not injure the person doing the
  mending. Do not give the actor the condition they were trying to remove.
- A miss NEVER lifts a bad condition. Missing is the attempt not working, so if the miss band
  takes the wound away, the roll cannot fail and there was no reason to make it. A miss may
  take away an advantage — a snapped lockpick, a lost grip — and that is a cost, not a relief.
- Prefer a slug from the known vocabulary over inventing one.
- Use "polarity" -1 for something bad for that owner, 1 for something good for them. It is
  ignored on a remove, but still has to be there.
- A band that costs nothing gets an empty list. Never invent a tag meaning "nothing".

Changing the room, with "owner": "scene":
- Only when the attempt genuinely changes the place everyone is standing in — a lamp knocked
  out, a brazier tipped over, a barricade thrown up, a crowd scattering. Most attempts change
  nobody but the people in them, and an empty list is the right answer for those.
- Use only a slug from the room's list. A condition of a person — wounded, afraid, exhausted —
  is never true of a room, and naming one here does nothing at all.
- What you write here applies to EVERY roll anyone makes in this room until the scene ends,
  including your own side's. Putting out the light hinders the person who put it out.

Ruining what someone is carrying, with "owner" set to a thing's handle:
- Only when the attempt would plausibly damage or foul the thing ITSELF — a blade turned on a
  shield, a lockpick forced, a coat dragged through a gutter, a lamp knocked into water. Most
  attempts leave gear alone, and an empty list is the right answer for those.
- Use only a slug from the list of what may happen to a thing. A condition of a person —
  wounded, afraid, exhausted — is never true of an object, and naming one here does nothing.
- Some of those ruin the thing outright, and it then stops helping whoever carries it until
  somebody repairs it. That is one of the heaviest costs you can choose. It belongs on a miss,
  it is occasionally the price of a partial, and it is almost never what a full success leaves
  behind.
- Do not name a thing that is already in that state; it changes nothing.

Reply with JSON only.`

// Plan asks the agent to classify the action, validating and repairing the reply.
//
// One retry is allowed on malformed output: a small local model gets structure wrong
// occasionally, and a single retry is cheap next to failing the player's turn. Beyond that
// the turn fails visibly rather than silently guessing.
func (s *SkillCheck) Plan(ctx context.Context, in SkillCheckInput) (CheckPlan, error) {
	msgs := []kobold.Message{
		{Role: kobold.RoleSystem, Content: s.systemPrompt(in)},
		{Role: kobold.RoleUser, Content: in.PlayerInput},
	}

	// The owner rule carries this turn's item handles and the remove arm carries this turn's
	// written slugs, so a thing nobody is carrying and a condition nobody has are both
	// unemittable rather than merely unlikely. With neither, the grammar is the package var,
	// unchanged from every milestone before items existed.
	grammar := SkillCheckGrammar
	// Pinned counts here too. Without it, an NPC-initiated check on a player carrying nothing
	// would fall through to the frozen default grammar and the actor arm would be wide open
	// again — the narrowing would work only for players who happened to own an item, which is
	// the kind of gap that looks like a model being unreliable.
	if len(in.Items) > 0 || len(in.Removable) > 0 || in.Pinned {
		handles := make([]string, 0, len(in.Items))
		for i := range in.Items {
			handles = append(handles, handleForItem(i))
		}
		grammar = buildSkillCheckGrammar(handles, in.Removable, in.Pinned)
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		out, err := s.client.Chat(ctx, kobold.ChatRequest{
			Messages:  msgs,
			MaxTokens: 400,
			// Low but not zero: the referee should be consistent, not robotic.
			Temperature: 0.3,
			Grammar:     grammar,
		})
		if err != nil {
			return CheckPlan{}, err
		}

		plan, err := parsePlan(out, in.NarrativeLang)
		if err == nil {
			// The actor resolves first and falls back to the player, who is the actor on the
			// overwhelming majority of turns. An unresolvable answer is NOT a walk-on: an
			// unknown target is somebody the story introduced in prose, but an unknown actor
			// would be a stranger the referee decided was doing the thing, and the safe
			// reading of that is that the player is doing it.
			plan.Actor = resolveTarget(plan.Actor, in.Scene, in.ActorID, in.ActorName)
			if plan.Actor == "" {
				plan.Actor = in.ActorID
			}

			answer := plan.Target
			plan.Target = resolveTarget(answer, in.Scene, in.ActorID, in.ActorName)
			if plan.Target == plan.Actor {
				// Nobody is their own target. The consequences owned by "actor" already cover
				// somebody acting on themselves, and a participant appearing on both sides
				// would have their tags counted once forward and once inverted.
				plan.Target = ""
				answer = ""
			}
			if plan.Target == "" && answer != "" {
				// Nobody present matches, so this is either someone the story introduced in
				// prose or it is nonsense. ProposedName decides which; the caller decides
				// whether to bring them into being.
				plan.NewTarget = ProposedName(answer)
				if SameName(plan.NewTarget, in.ActorName) {
					plan.NewTarget = "" // the player is not their own target
				}
			}

			// Item handles become real ids HERE, for the reason the target does: the caller
			// hands rules.Resolve a Request, resolveOwner returns anything it does not
			// recognise as a literal entity id, and `i1` reaching that far would write a tag
			// onto an owner nothing in the database holds. internal/rules never learns the
			// word "item" — it sees an id like any other.
			plan.OnMiss = resolveItemOwners(plan.OnMiss, in.Items)
			plan.OnPartial = resolveItemOwners(plan.OnPartial, in.Items)
			plan.OnFull = resolveItemOwners(plan.OnFull, in.Items)
			return plan, nil
		}
		lastErr = err

		// Show the model its own bad output; a bare "try again" tends to reproduce it.
		msgs = append(msgs,
			kobold.Message{Role: kobold.RoleAssistant, Content: out},
			kobold.Message{Role: kobold.RoleUser, Content: "That was not valid. Reply with JSON only, in the required shape."},
		)
	}
	return CheckPlan{}, apperr.New(apperr.CodeKoboldBadResponse,
		"skill check output unusable after a retry: %v", lastErr)
}

// parsePlan decodes and normalises the reply.
//
// The grammar can fail silently — a malformed grammar makes KoboldCpp generate completely
// unconstrained with no error — so the output is treated as untrusted text every time.
func parsePlan(out, lang string) (CheckPlan, error) {
	text := strings.TrimSpace(out)
	// Strip a markdown fence, which is what an unconstrained model reaches for.
	if strings.HasPrefix(text, "```") {
		if i := strings.Index(text, "\n"); i >= 0 {
			text = text[i+1:]
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	}
	if i, j := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && j > i {
		text = text[i : j+1]
	}

	var plan CheckPlan
	if err := json.Unmarshal([]byte(text), &plan); err != nil {
		return CheckPlan{}, fmt.Errorf("decoding: %w", err)
	}

	// Target is deliberately NOT run through NormalizeSlug: it is an identifier, not a slug,
	// and normalising it rewrote every id into something that matched no entity at all.
	plan.Kind = rules.NormalizeKind(plan.Kind)
	plan.Actor = strings.TrimSpace(plan.Actor)
	plan.Target = strings.TrimSpace(plan.Target)
	plan.ActorTags = normalizeSlugs(plan.ActorTags)
	plan.TargetTags = normalizeSlugs(plan.TargetTags)

	// The catalog overrules the model on what a known condition means, and supplies the
	// label in the campaign's language so the model never picks display text.
	plan.OnMiss = dropRelief(normalizeOps(plan.OnMiss, lang))
	plan.OnPartial = normalizeOps(plan.OnPartial, lang)
	plan.OnFull = normalizeOps(plan.OnFull, lang)
	return plan, nil
}

func normalizeSlugs(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		slug := rules.NormalizeSlug(s)
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		out = append(out, slug)
	}
	return out
}

// normalizeOps corrects each operation and drops any that remain unusable. Dropping beats
// failing the whole turn over one bad entry the player would never have noticed.
//
// Which catalog corrects an op is decided by its OWNER, and that is the whole of what keeps
// the four catalogs disjoint at this boundary. `wounded` aimed at the room is refused, and
// `on-fire` aimed at a person is refused, because a room carrying an until-healed tag has no
// healing path that reaches it and a person who is `crowded` is not a sentence. A thing is the
// third branch and the strictest: `rusted` on somebody is not a sentence either, and unlike a
// place condition an item state never expires, so a coined one is paid for forever.
func normalizeOps(ops []rules.TagOp, lang string) []rules.TagOp {
	out := make([]rules.TagOp, 0, len(ops))
	for _, op := range ops {
		switch op.Op {
		case rules.OpAdd, rules.OpRemove:
		default:
			// Empty or nonsense. The grammar offers exactly two values, but a grammar
			// KoboldCpp cannot parse is discarded silently and generation then runs
			// unconstrained — so the safe default is the one that cannot erase anything.
			op.Op = rules.OpAdd
		}
		if op.Owner == rules.OwnerScene {
			corrected, ok := rules.NormalizePlaceOp(op, lang)
			if !ok || isPlaceholderSlug(corrected.Slug) {
				continue
			}
			out = append(out, corrected)
			continue
		}
		if isItemHandle(op.Owner) {
			corrected, ok := rules.NormalizeItemOp(op, lang)
			if !ok || isPlaceholderSlug(corrected.Slug) {
				continue
			}
			out = append(out, corrected)
			continue
		}
		op = rules.NormalizeOp(op, lang)
		if !op.Valid() || isPlaceholderSlug(op.Slug) {
			continue
		}
		out = append(out, op)
	}
	return out
}

// resolveItemOwners turns item handles into real store ids, dropping any that match nothing.
//
// Dropped rather than passed through, because resolveOwner's default branch treats an
// unrecognised owner as a literal entity id — so `i9` on a turn with three things carried would
// write a state onto an owner nobody holds, invisible everywhere and impossible to clear. The
// grammar makes that unemittable in the ordinary case; this is what holds when the grammar was
// discarded, which KoboldCpp does silently.
func resolveItemOwners(ops []rules.TagOp, items []ItemHandle) []rules.TagOp {
	out := make([]rules.TagOp, 0, len(ops))
	for _, op := range ops {
		if !isItemHandle(op.Owner) {
			out = append(out, op)
			continue
		}
		resolved := ""
		for i, it := range items {
			if op.Owner == handleForItem(i) {
				resolved = it.ID
				break
			}
		}
		if resolved == "" {
			continue
		}
		op.Owner = resolved
		out = append(out, op)
	}
	return out
}

// dropRelief removes any op on the MISS band that would lift a penalty.
//
// A miss is the attempt not working. A miss band that takes the wound off is a roll that cannot
// fail, and a referee asked to fill in three bands for a heal reaches for it readily — measured
// on a real model, two runs out of three removed `wounded` on the miss as well as on the two
// success bands, which makes the dice decoration.
//
// Not a blanket ban on removal, because a miss legitimately takes ADVANTAGES away: a snapped
// lockpick, a dropped torch, a lost grip. The line is the polarity of what is being lifted, and
// the catalog is the authority on that — the same catalog that overrules the model on what a
// condition means in the first place. An unknown slug is left alone: it has no agreed meaning
// to appeal to, and dropping it would be guessing in the other direction.
//
// In Go rather than in the prompt alone, for the reason every closed vocabulary here is: the
// prompt says it too, and a prompt is a request.
func dropRelief(ops []rules.TagOp) []rules.TagOp {
	out := make([]rules.TagOp, 0, len(ops))
	for _, op := range ops {
		if op.Op == rules.OpRemove {
			if c, known := rules.Canonical(op.Slug); known && c.Polarity < 0 {
				continue
			}
			// And the same for the room. A miss that puts the fire out or lights the dark
			// cellar is the identical defect one rung wider: the roll cannot fail, and the
			// relief is bigger because a place condition sits on every roll made there.
			if c, known := rules.CanonicalPlaceCondition(op.Slug); known && c.Polarity < 0 {
				continue
			}
			// And for a thing. Every entry in that catalog is negative, so this drops every
			// repair a miss could ask for — which is the whole of it: a failed attempt that
			// unbreaks your sword is a roll with no downside, and the fix costs nothing here
			// because mending is its own action with its own dice.
			if c, known := rules.CanonicalItemState(op.Slug); known && c.Polarity < 0 {
				continue
			}
		}
		out = append(out, op)
	}
	return out
}

// placeholderSlugs are what a model reaches for when it means "nothing happens here".
//
// Measured: a real skill check returned slug "none" for a full success, which would have
// attached a meaningless tag named "none" to the character. An empty list is the correct way
// to say a band costs nothing.
var placeholderSlugs = map[string]bool{
	"none": true, "null": true, "nil": true, "na": true, "n-a": true,
	"nothing": true, "no-change": true, "empty": true, "ninguno": true, "nada": true,
}

func isPlaceholderSlug(slug string) bool { return placeholderSlugs[slug] }

func (s *SkillCheck) systemPrompt(in SkillCheckInput) string {
	scene := make([]string, 0, len(in.Scene))
	for i, e := range in.Scene {
		scene = append(scene, fmt.Sprintf("- %s (id: %s) — %s", e.Name, handleFor(i), renderTags(e.Tags)))
	}
	return join(
		skillCheckSystem,
		// The player is shown under the same handle "owner" uses, so `"actor": "actor"` reads
		// as one idea rather than two. They are the default actor and now also a possible
		// TARGET, which is new: until somebody else could act, the player could only ever be
		// the one acting.
		section(attemptHeading(in.Pinned), fmt.Sprintf("%s (id: %s) — %s",
			in.ActorName, PlayerHandle, renderTags(in.ActorTags))),
		section("Others present", strings.Join(scene, "\n")),
		section("Where this is happening", placeConditionBlock(in.PlaceConditions)),
		section("What the player is carrying", itemBlock(in.Items)),
		// The vocabularies are separately headed, so the referee reads each as a list for one
		// kind of owner rather than as more slugs for a person. Each is absent entirely when
		// there is nothing it could apply to — no room named, nothing carried.
		section("Known tag slugs", strings.Join(in.Vocabulary, ", ")),
		// What a removal may name, and it is a SHORTER list than the one above on purpose: a
		// condition somebody was granted by what they are wearing has no row to clear, so
		// removing it is a no-op that reads on screen as nothing happening. The grammar makes
		// naming anything else unemittable; this says so in words, because a model that cannot
		// emit a thing it is reaching for produces worse answers than one that was not reaching.
		section("Conditions that can be taken away", strings.Join(in.Removable, ", ")),
		section("What a roll may make true of the room", strings.Join(in.PlaceVocabulary, ", ")),
		section("What may happen to a thing", strings.Join(in.ItemVocabulary, ", ")),
		section("Kinds of attempt", strings.Join(rules.ActionKinds(), ", ")),
	)
}

// PlayerHandle is what the player character is offered as in the referee's prompt.
//
// A word rather than a number, and the same word "owner" uses, because the referee is already
// reading `"owner": "actor"` three times in the same object. Two vocabularies for the one
// character would be a second thing to get right.
const PlayerHandle = "actor"

// attemptHeading names the section the attempter is rendered under.
//
// "The player character" is kept verbatim for the unpinned case, which is every turn the player
// takes, so the prompt every existing measurement was taken against is unchanged. When Go has
// pinned somebody else the heading has to say what the section now is, because "the player
// character" in front of a guard's name is worse than no heading at all.
func attemptHeading(pinned bool) string {
	if pinned {
		return "Who is attempting this"
	}
	return "The player character"
}

// resolveTarget turns whatever the model answered into a real entity id, or "" for none.
//
// Accepts the handle it was offered, and falls back to the name or the real id, because a
// model that ignores the handle reaches for the name — and refusing that would drop a
// target the referee had correctly identified. `actor`, and the attempter's own name, resolve
// to the ATTEMPTER — which is the player on nearly every turn and is not always, and the one
// meaning of that word is what stops a consequence landing on the wrong sheet.
func resolveTarget(answer string, scene []SceneEntity, attempterID, attempterName string) string {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return ""
	}
	if strings.EqualFold(answer, PlayerHandle) ||
		(attempterName != "" && strings.EqualFold(answer, attempterName)) ||
		(attempterID != "" && strings.EqualFold(answer, attempterID)) {
		return attempterID
	}
	for i, e := range scene {
		if strings.EqualFold(answer, handleFor(i)) ||
			strings.EqualFold(answer, e.Name) ||
			strings.EqualFold(answer, e.ID) {
			return e.ID
		}
	}
	// A target matching nobody present is a hallucination. Returning "" makes the action
	// target nothing, exactly as when a player forces a door; the alternative attaches the
	// turn's consequences to an entity that does not exist.
	return ""
}

// renderTags formats tags as the model should refer to them: slug for matching, sign for
// meaning. The localized label is deliberately absent — the model works in slugs.
func renderTags(tags []rules.Tag) string {
	if len(tags) == 0 {
		return "no tags"
	}
	parts := make([]string, 0, len(tags))
	for _, t := range tags {
		sign := "+1"
		if t.Polarity < 0 {
			sign = "-1"
		}
		parts = append(parts, fmt.Sprintf("%s(%s)", t.Slug, sign))
	}
	return strings.Join(parts, ", ")
}
