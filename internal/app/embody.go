package app

import (
	"context"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/canon"
	"ipg/internal/kobold"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// giving a threat a body: the pass that turns "the Serpent Lord" from two
// strings into a character the dice can reach, and the writer that commits one.
//
// Belongs to no service, like card.go and errors.go, and for their reason: ThreatService runs
// it from a button and SessionService runs it from a scene close, and a shared helper wants a
// file whose name a reader can guess.
//
// WHY THIS EXISTS. store.Threat has carried an EntityID since migration 024 — "the character
// this threat is, when it is one" — and until now nothing ever filled it. ThreatService.Save
// set it only from a dropdown of the EXISTING cast, ProposalService.Accept deliberately left it
// empty, and the chronicler is forbidden to name one. So a threat was a name, a line of prose
// and a clock; when the clock filled, agents.Arrival handed the Narrator those two strings and
// that was the entire description of the thing anywhere in the app. It had no row in `tags`, so
// `rules.Resolve` had nothing to invert and the arriving monster was mechanically inert — and
// if the player swung at it, walkOn made a blank ephemeral NPC that ForgetWalkOns deleted at
// the next close.
//
// The mechanic needed no engine work at all, which is the argument that this is the right
// shape. A TARGET'S TAGS INVERT, so a positive trait on the thing makes it harder to affect and
// a negative one makes it easier. "What makes it formidable" and "how it can be beaten" are one
// list with two signs, and it is the same list the sheet already renders and the same rows the
// referee already reads.

// AdversaryTraitsWritten caps how many traits the AUTOMATIC path writes.
//
// The same six the agent is capped at, restated here because the two caps answer different
// questions and must be able to move apart. agents.MaxAdversaryTraits is how much a model may
// propose; this is how much lands unreviewed on a character because a clock happened to fill.
const AdversaryTraitsWritten = agents.MaxAdversaryTraits

// Embodiment is a threat's body, either on its way to a review panel or on its way to a row.
//
// ErrorCode is returned as DATA, following Proposals and ConnectionStatus: an unreachable model
// and a turn already running are states the Threats panel renders inline.
type Embodiment struct {
	// CampaignID rides along so the review panel can send one object straight back to
	// AcceptBody rather than reassembling it from three sources.
	CampaignID string `json:"campaignId"`
	ThreatID   string `json:"threatId"`
	ThreatName string `json:"threatName"`
	// Name is what the character would be called, which is the threat's name put through the
	// name validators rather than copied. See adversaryName.
	Name    string `json:"name"`
	Persona string `json:"persona"`
	// Traits carry Why so the panel can show what produced each one, exactly as a reading does.
	// Their SIGN is the whole feature and the panel says so: positives make it hard, negatives
	// are the ways in.
	Traits []TraitProposal `json:"traits"`
	// Weakness is the slug of the trait that is the best way in. Always one of Traits, or empty
	// when nothing usable came back.
	Weakness string `json:"weakness"`
	// How is what exploiting the weakness looks like, in the campaign's language.
	How string `json:"how"`
	// CharacterID is set only by the paths that WROTE the body, so a caller can tell a proposal
	// from a commitment without inspecting the store.
	CharacterID string `json:"characterId"`
	ErrorCode   string `json:"errorCode"`
}

// adversaryOf runs the model pass over one threat and writes nothing.
//
// A free function over the store rather than a method, because both services need it and
// neither owns it.
func adversaryOf(
	ctx context.Context, st *store.Store, client *kobold.Client,
	campaignID string, c store.Campaign, th store.Threat,
) (Embodiment, error) {
	pc, err := st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return Embodiment{}, codedStorageErr(err)
	}
	adversary, err := agents.NewAdversarist(client).Embody(ctx, agents.AdversaryInput{
		NarrativeLang: c.NarrativeLang,
		Name:          th.Name,
		Detail:        th.Detail,
		Canon:         canonBlockOf(ctx, st, campaignID),
		PlayerName:    pc.Name,
		// The trait catalog, never the condition catalog: ReaderInput.Vocabulary's rule.
		Vocabulary: rules.TraitSlugs(),
	})
	if err != nil {
		return Embodiment{}, err
	}

	out := Embodiment{
		CampaignID: campaignID,
		ThreatID:   th.ID,
		ThreatName: th.Name,
		Name:       adversaryName(th.Name),
		Persona:    adversary.Persona,
		Weakness:   adversary.Weakness,
		How:        adversary.How,
	}
	for _, t := range adversary.Traits {
		out.Traits = append(out.Traits, TraitProposal{
			Slug: t.Slug, Label: t.Label, Polarity: t.Polarity, Why: t.Why, Known: t.Known,
		})
	}
	return out, nil
}

// writeBody commits an embodiment: the character, its traits, and the link back to the threat.
//
// Ordered so a failure part-way leaves something usable rather than a half-linked pair. The
// character first, because it is the thing everything else refers to; the traits next, each
// best-effort, since a body with four of its five traits is still a body and refusing the whole
// write over one bad slug would lose the generation that produced it; the link LAST, because
// threat.entity_id is what says "this threat has a body" and setting it before the body exists
// would leave a threat pointing at nothing.
func writeBody(
	ctx context.Context, st *store.Store, campaignID string, c store.Campaign,
	th store.Threat, in Embodiment,
) (store.Character, error) {
	name := adversaryName(in.Name)
	if name == "" {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "that is not a name")
	}
	// Voice is left empty, exactly as a walk-on's is. A voice is how somebody SOUNDS in
	// dialogue, and whether this thing talks at all is not something the pass was asked.
	ch, err := st.CreateNPC(ctx, campaignID, name, strings.TrimSpace(in.Persona), "")
	if err != nil {
		return store.Character{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}

	written := 0
	for _, t := range in.Traits {
		if written >= AdversaryTraitsWritten {
			break
		}
		// Re-validated here rather than trusted from the panel, exactly as AcceptPlaces does
		// and for its reason: the frontend is ours, and a trait is a permanent ±1 on every roll
		// aimed at this thing for the rest of the campaign. NormalizeTrait forces permanent
		// scope and refuses any slug the CONDITION catalog knows.
		tag, ok := rules.NormalizeTrait(rules.Tag{
			Slug: t.Slug, Polarity: t.Polarity, OwnerID: ch.ID,
		}, c.NarrativeLang)
		if !ok {
			continue
		}
		tag.CreatedTurn = c.TurnCounter
		if _, err := st.AddTag(ctx, campaignID, tag); err == nil {
			written++
		}
	}

	// What the threat says it will do IS what this thing wants, so the line the player already
	// wrote becomes its long-term goal — which is also what makes it eligible for tickTargets,
	// so the Serpent Lord schemes off-screen like anybody else with something to want. Prose
	// authored by a person or by the chronicler, never invented here: Go writes no narrative
	// text anywhere in this app.
	//
	// The disposition is set and its REASON is not, and the split is that rule again. The number
	// is definitional rather than inferred — a threat is a thing coming for the player, and
	// something arriving to do the player harm does not feel neutral about them — while the
	// reason is prose in the campaign's language, which is exactly what Go must not write.
	// rules.Band3 folds -3 to -1 on the dice, so this is one rung of hostility, not three.
	state, err := st.NPCState(ctx, ch.ID)
	if err == nil {
		state.EntityID = ch.ID
		if state.LongTermGoal == "" {
			state.LongTermGoal = strings.TrimSpace(th.Detail)
		}
		state.Disposition = adversaryDisposition
		_ = st.SetNPCState(ctx, state)
	}

	th.EntityID = ch.ID
	if err := st.UpdateThreat(ctx, campaignID, th, c.TurnCounter); err != nil {
		return ch, apperr.Wrap(apperr.CodeStorage, err)
	}
	return ch, nil
}

// adversaryDisposition is how something coming to do you harm feels about you.
//
// The floor of the -3..3 range, and it costs less than it looks: rules.Band3 folds it to -1 on
// every roll, because a disposition that moves in play must never become an answer. What the
// full -3 buys is the digest and the pressure block, which render it in WORDS — so an adversary
// reads as an enemy in every prompt that mentions it, rather than as somebody with no opinion.
const adversaryDisposition = -3

// adversaryName turns a threat's name into a character's.
//
// Both validators, in this order, and neither alone is right. ProposedName first, because it is
// the one that strips articles and title-cases — so "the Serpent Lord" and "Serpent Lord"
// become one character rather than two, which is exactly what it exists for. But it also
// REFUSES descriptions, and a threat is deliberately allowed to be one: ThreatService.Save
// documents why "the thing in the flooded levels" is a perfectly good name for a threat. So
// ProposedItemName is the fallback, keeping the author's own casing.
//
// Refusing outright when ProposedName does would be the wrong trade. Its strictness exists to
// stand between free-text AGENT output and a permanent row; this name was typed by the player
// in the World tab, or already survived that gate as a chronicler's proposal and then a click.
func adversaryName(raw string) string {
	if name := agents.ProposedName(raw); name != "" {
		return name
	}
	return agents.ProposedItemName(raw)
}

// canonBlockOf assembles the world block, or returns nothing if it cannot.
//
// SessionService.canonBlock's body over a bare store, so ThreatService — which owns no session —
// can hand the adversary pass the same world every other agent sees. Without it a Serpent Lord
// in a campaign whose canon says there is no magic comes back as an actual serpent.
func canonBlockOf(ctx context.Context, st *store.Store, campaignID string) string {
	worldRules, err := st.WorldRules(ctx, campaignID)
	if err != nil {
		return ""
	}
	factions, err := st.Factions(ctx, campaignID)
	if err != nil {
		return ""
	}
	block, err := canon.Build(entriesFor(worldRules, factions), CanonBudget, canon.Estimate)
	if err != nil {
		return ""
	}
	return block.Text
}

// Embody proposes a body for a threat and writes nothing.
//
// The reviewed half of the feature. ThreatService's method rather than SessionService's for the
// reason the type's own comment gives, and it holds the queue slot for exactly one generation,
// so a body cannot be composed while a turn is running — that comes back as ErrorCode
// ERR_BUSY, as data, not as an exception.
//
// A threat that already HAS a body is refused rather than given a second one. entity_id is one
// column, so the second write would silently orphan the first character: a Serpent Lord left in
// the cast, permanent, carrying five traits, belonging to nothing.
func (s *ThreatService) Embody(ctx context.Context, campaignID, threatID string) (Embodiment, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return Embodiment{}, codedStorageErr(err)
	}
	th, err := s.st.Threat(ctx, campaignID, threatID)
	if err != nil {
		return Embodiment{}, codedStorageErr(err)
	}
	if th.EntityID != "" {
		return Embodiment{}, apperr.New(apperr.CodeInvalidInput, "that threat already has a body")
	}
	client := s.settings.koboldClient()
	if client == nil {
		return Embodiment{
			CampaignID: campaignID, ThreatID: th.ID, ThreatName: th.Name,
			ErrorCode: apperr.CodeNoModel,
		}, nil
	}

	var out Embodiment
	if err := s.queues.For(campaignID).Run(ctx, func(runCtx context.Context) error {
		out, err = adversaryOf(runCtx, s.st, client, campaignID, c, th)
		return err
	}); err != nil {
		return Embodiment{
			CampaignID: campaignID, ThreatID: th.ID, ThreatName: th.Name,
			ErrorCode: apperr.CodeOf(err),
		}, nil
	}
	return out, nil
}

// AcceptBody writes what the player ticked.
//
// No model and no queue: everything here is already decided, and the generation that decided it
// was paid for by Embody. The name and every trait are revalidated because the review lets the
// player edit them, and an editable review whose edits skip validation is a validator with a
// hole in it — Accept's rule, verbatim.
func (s *ThreatService) AcceptBody(ctx context.Context, in Embodiment) (store.Character, error) {
	campaignID := strings.TrimSpace(in.CampaignID)
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	th, err := s.st.Threat(ctx, campaignID, in.ThreatID)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if th.EntityID != "" {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "that threat already has a body")
	}
	return writeBody(ctx, s.st, campaignID, c, th, in)
}

// embodyArrivalAtClose gives a threat that just landed a body, on the close that landed it.
//
// SILENT on failure, following tickWorldAtClose: a scene must always be closable with no model
// reachable, and a threat with no body is exactly what every threat was before this existed —
// the opening still narrates it from its name and its detail, which is what openingPaceRule has
// always done. It also retries itself for free, because ArrivedThreat is driven by the gap
// between arrived_turn and announced_turn: a threat whose opening never ran is picked up again
// at the next close, and this runs on that pass too.
//
// THREE gates, and each of them is a body that must not be made. No model, because there is
// nothing to make one with. A threat that already has an entity_id — the player pointed it at
// somebody in the World tab, or pressed the button, and a second body would orphan the first
// character silently, since entity_id is one column. And a threat that has already been
// ANNOUNCED, because that one had its scene and giving it a body now would put a stranger in
// the cast for a monster the player met three scenes ago.
func (s *SessionService) embodyArrivalAtClose(ctx context.Context, campaignID string, c store.Campaign) {
	client := s.settings.koboldClient()
	if client == nil {
		return
	}
	th, ok, err := s.st.ArrivedThreat(ctx, campaignID)
	if err != nil || !ok || th.EntityID != "" {
		return
	}
	_ = s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
		s.stage(campaignID, StageEmbodying)
		body, err := adversaryOf(runCtx, s.st, client, campaignID, c, th)
		if err != nil {
			return nil
		}
		_, _ = writeBody(runCtx, s.st, campaignID, c, th, body)
		return nil
	})
}

// arrivalOf renders a landed threat for the opening beat.
//
// WHAT IT WITHHOLDS IS THE POINT. The persona and the STRENGTHS go to the Narrator, because
// they are what a person in the room would see. The weakness does not go as a fact to state —
// handing the beat that introduces a monster a list of ways to kill it is a GM narrating the
// answer, and the player is owed the discovery.
//
// It is not withheld entirely, though, and the difference matters. It travels as agents.Weakness
// under an instruction to SHOW it and never name it, which is the discipline the opening prompt
// already proves it can keep: "a bleeding man favours the arm" is that same rule for conditions,
// and it has held. So a cold-blooded thing is sluggish in the cold hall and nobody says the
// word. The player then finds it the two honest ways — by trying something and watching the
// roll box, since a negative trait on a target INVERTS into a modifier they can see, and by
// reading the sheet.
//
// Best-effort throughout: a body that fails to load leaves exactly the name-and-detail arrival
// every close before this one produced.
func (s *SessionService) arrivalOf(
	ctx context.Context, campaignID string, th store.Threat,
) agents.Arrival {
	arrival := agents.Arrival{Name: th.Name, Detail: th.Detail}
	if th.EntityID == "" {
		return arrival
	}
	ch, err := s.st.Character(ctx, th.EntityID)
	if err != nil {
		return arrival
	}
	// The character's own name wins over the threat's. They are usually the same string, but
	// where they differ the threat is the description — "the thing in the flooded levels" —
	// and the cast holds what it is actually called.
	arrival.Name = ch.Name
	arrival.Persona = ch.Persona

	tags, err := s.st.EffectiveTags(ctx, campaignID, th.EntityID)
	if err != nil {
		return arrival
	}
	for _, tag := range tags {
		if tag.Scope != rules.ScopePermanent {
			// Conditions are the last scene's business and the Presence block already carries
			// them for everyone else in the room. What belongs here is what the thing IS.
			continue
		}
		if tag.Polarity > 0 {
			arrival.Strengths = append(arrival.Strengths, tag)
			continue
		}
		arrival.Weakness = append(arrival.Weakness, tag)
	}
	return arrival
}
