package app

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/memory"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// CastMember is one NPC as the roster renders them: who they are, what they want, how they
// feel, and what they carry.
type CastMember struct {
	Character store.Character `json:"character"`
	State     store.NPCState  `json:"state"`
	Tags      []rules.Tag     `json:"tags"`
	FactionID string          `json:"factionId"`
	Rank      string          `json:"rank"`
	// Digest is what this NPC will be handed when they next speak, assembled by the same
	// memory.Build over the same reads as npcInput — effective tags, episodes, witnessed
	// facts. It is not identical, and cannot be: on a turn the facts are narrowed by FTS
	// against the player's line, and there is no line here, so this shows the unfiltered
	// pool that narrowing draws from.
	//
	// Surfaced deliberately: it is the fastest way to tell whether memory is actually
	// working, rather than inferring it from dialogue that might just be a good guess.
	Digest string `json:"digest"`
	// DigestTokens shows what the NPC costs of the context window.
	DigestTokens int `json:"digestTokens"`
	// DigestOmitted counts what did not fit. Non-zero means this character carries text the
	// model will never see, which is the one thing about a budget worth telling the author.
	DigestOmitted int `json:"digestOmitted"`
	// Card is the authored description, loaded here so the editor has it without a second call.
	Card store.Card `json:"card"`
}

// CastView is the roster screen.
type CastView struct {
	Members      []CastMember    `json:"members"`
	Factions     []store.Faction `json:"factions"`
	GoalStatuses []string        `json:"goalStatuses"`
}

// NPCInput creates or updates an NPC.
type NPCInput struct {
	CampaignID string `json:"campaignId"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Persona    string `json:"persona"`
	Voice      string `json:"voice"`

	LongTermGoal      string `json:"longTermGoal"`
	ShortTermGoal     string `json:"shortTermGoal"`
	GoalStatus        string `json:"goalStatus"`
	NextStep          string `json:"nextStep"`
	Disposition       int    `json:"disposition"`
	DispositionReason string `json:"dispositionReason"`
	// Closeness is 0..3 and the sheet is the ONLY thing that can bring it down. Go raises it
	// a rung on a clean advance (rules.ClosenessShift) and nothing else moves it, so an author
	// who wants a relationship rewound does it here, deliberately, rather than having an
	// unattended pass undo something the player built.
	Closeness int `json:"closeness"`

	FactionID string `json:"factionId"`
	Rank      string `json:"rank"`
}

// CastService manages a campaign's non-player characters.
type CastService struct {
	st *store.Store
}

// NewCastService builds the service.
func NewCastService(st *store.Store) *CastService { return &CastService{st: st} }

// View lists the cast with each member's live digest.
func (s *CastService) View(ctx context.Context, campaignID string) (CastView, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return CastView{}, codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return CastView{}, codedStorageErr(err)
	}
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return CastView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	factions, err := s.st.Factions(ctx, campaignID)
	if err != nil {
		return CastView{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// The three campaign-wide reads, made ONCE for the whole cast rather than once per member.
	//
	// member() did all three per NPC, and EffectiveTags is not one query but five — ActiveTags,
	// then GrantedTags, which reads the owner's items, their states, and the campaign row for
	// its language. On a one-connection pool that is a serialized chain per character, so a
	// campaign with a large cast opened its own Cast tab in hundreds of round trips. This is the
	// pattern AllEffectiveTags was written for and documents: everybody at once, or a loop turns
	// one read into sixty.
	shared, err := s.castReads(ctx, campaignID)
	if err != nil {
		return CastView{}, err
	}

	members := make([]CastMember, 0, len(npcs))
	for _, npc := range npcs {
		m, err := s.member(ctx, campaignID, pc.Name, c, npc, shared)
		if err != nil {
			return CastView{}, err
		}
		members = append(members, m)
	}
	return CastView{
		Members: members, Factions: factions, GoalStatuses: store.ValidGoalStatuses(),
	}, nil
}

// castReads is the part of a cast member that is the same query for everybody, made once.
//
// Written and effective tags are kept apart here exactly as member kept them apart: the sheet
// renders what is WRITTEN, because a granted tag has no row to clear and a "clear this
// condition" button beside one offers an action that cannot work, while the digest gets the
// EFFECTIVE set because that is what npcInput hands a character when they speak.
type castReads struct {
	states    map[string]store.NPCState
	written   map[string][]rules.Tag
	effective map[string][]rules.Tag
}

func (s *CastService) castReads(ctx context.Context, campaignID string) (castReads, error) {
	states, err := s.st.AllNPCStates(ctx, campaignID)
	if err != nil {
		return castReads{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	all, err := s.st.AllActiveTags(ctx, campaignID)
	if err != nil {
		return castReads{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	written := map[string][]rules.Tag{}
	for _, t := range all {
		written[t.OwnerID] = append(written[t.OwnerID], t)
	}
	effective, err := s.st.AllEffectiveTags(ctx, campaignID)
	if err != nil {
		return castReads{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return castReads{states: states, written: written, effective: effective}, nil
}

func (s *CastService) member(
	ctx context.Context, campaignID, playerName string,
	c store.Campaign, npc store.Character, shared castReads,
) (CastMember, error) {
	state := store.StateOf(shared.states, npc.ID)
	tags := shared.written[npc.ID]
	effective := shared.effective[npc.ID]

	factions, err := s.st.FactionsOf(ctx, campaignID, npc.ID)
	if err != nil {
		return CastMember{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	mf := make([]memory.Faction, 0, len(factions))
	factionID, rank := "", ""
	for _, f := range factions {
		// A rank belongs to the membership, so it is read per faction rather than carried on
		// the faction itself. Without this the editor showed an empty rank for a member who
		// had one, and saving them then wiped it.
		memberRank, _ := s.st.RankIn(ctx, npc.ID, f.ID)
		if factionID == "" {
			factionID, rank = f.ID, memberRank
		}
		tenets := make([]string, 0, len(f.Tenets))
		for _, t := range f.Tenets {
			tenets = append(tenets, t.Text)
		}
		mf = append(mf, memory.Faction{
			Name: f.Name, Tenets: tenets, Standing: f.Standing, StandingReason: f.StandingReason,
			Rank: memberRank,
		})
	}

	card, err := s.st.Card(ctx, npc.ID)
	if err != nil {
		return CastMember{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// What this NPC personally remembers, and what they witnessed — the same two reads
	// npcInput makes, with the same witness scoping, so the inspector shows the memory half
	// of the digest rather than only the static half. The one thing it cannot reproduce is
	// the retrieval QUERY: during play, facts are narrowed by FTS against the line the player
	// just typed, and there is no such line here. Passing "" drops the MATCH clause, so what
	// is shown is the same witnessed set ranked the same way, unfiltered — the pool the turn
	// draws from. cast.digestHint says so; it used to claim this was exact.
	//
	// Best-effort, exactly as on the turn path: a storage hiccup costs the inspector its
	// memory section, not the roster.
	episodes, _ := s.st.EpisodesFor(ctx, campaignID, npc.ID, 5)
	facts, _ := s.st.FactsKnownBy(ctx, campaignID, npc.ID, "", 5)

	me := make([]memory.Episode, 0, len(episodes))
	for _, e := range episodes {
		me = append(me, memory.Episode{Text: e.Text, Salience: e.Salience, Turn: e.CreatedTurn})
	}
	mfacts := make([]memory.Fact, 0, len(facts))
	for _, f := range facts {
		mfacts = append(mfacts, memory.Fact{Text: f.Text, Salience: f.Salience, Turn: f.CreatedTurn})
	}

	digest, err := memory.Build(memory.DigestInput{
		Name: npc.Name, Persona: npc.Persona, Voice: npc.Voice,
		Card:         memoryCard(card),
		PlayerName:   playerName,
		LongTermGoal: state.LongTermGoal, ShortTermGoal: state.ShortTermGoal,
		GoalStatus: state.GoalStatus, NextStep: state.NextStep,
		Disposition: state.Disposition, DispositionReason: state.DispositionReason,
		Closeness: state.Closeness,
		Tags:      effective, Factions: mf, Episodes: me, Facts: mfacts,
		CurrentTurn: c.TurnCounter,
	}, memory.DefaultBudget, nil)
	if err != nil {
		return CastMember{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	return CastMember{
		Character: npc, State: state, Tags: tags, Card: card,
		FactionID: factionID, Rank: rank, Digest: digest.Text, DigestTokens: digest.Tokens,
		DigestOmitted: digest.Omitted,
	}, nil
}

// Save creates or updates an NPC together with their goals, disposition and membership.
func (s *CastService) Save(ctx context.Context, in NPCInput) (CastView, error) {
	if strings.TrimSpace(in.Name) == "" {
		return CastView{}, apperr.New(apperr.CodeInvalidInput, "npc name is empty")
	}

	id := in.ID
	if id == "" {
		npc, err := s.st.CreateNPC(ctx, in.CampaignID, in.Name, in.Persona, in.Voice)
		if err != nil {
			return CastView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
		}
		id = npc.ID
	} else {
		if err := s.st.UpdateCharacter(ctx, store.Character{
			ID: id, Name: in.Name, Persona: in.Persona, Voice: in.Voice,
		}); err != nil {
			return CastView{}, codedStorageErr(err)
		}
		// Editing a walk-on keeps them. Someone who has been given a persona, a goal or a
		// faction is plainly not a passing stranger, and losing that work at scene end
		// because a flag was never cleared would be indefensible.
		if err := s.st.KeepCharacter(ctx, in.CampaignID, id); err != nil {
			return CastView{}, codedStorageErr(err)
		}
	}

	if err := s.st.SetNPCState(ctx, store.NPCState{
		EntityID:     id,
		LongTermGoal: in.LongTermGoal, ShortTermGoal: in.ShortTermGoal,
		GoalStatus: in.GoalStatus, NextStep: in.NextStep,
		Disposition: in.Disposition, DispositionReason: in.DispositionReason,
		Closeness: in.Closeness,
	}); err != nil {
		return CastView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}

	// Membership is exclusive here for simplicity: choosing a faction replaces any previous
	// one, and choosing none detaches them.
	existing, err := s.st.FactionsOf(ctx, in.CampaignID, id)
	if err != nil {
		return CastView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	for _, f := range existing {
		if f.ID != in.FactionID {
			_ = s.st.RemoveMembership(ctx, id, f.ID)
		}
	}
	if in.FactionID != "" {
		if err := s.st.SetMembership(ctx, id, in.FactionID, in.Rank); err != nil {
			return CastView{}, apperr.Wrap(apperr.CodeStorage, err)
		}
	}

	return s.View(ctx, in.CampaignID)
}

// Keep promotes a walk-on the story invented into a permanent member of the cast, so it
// survives the scene that produced it.
func (s *CastService) Keep(ctx context.Context, campaignID, npcID string) (CastView, error) {
	if err := s.st.KeepCharacter(ctx, campaignID, npcID); err != nil {
		return CastView{}, codedStorageErr(err)
	}
	return s.View(ctx, campaignID)
}

// Delete removes an NPC and everything attached to them.
func (s *CastService) Delete(ctx context.Context, campaignID, npcID string) (CastView, error) {
	if err := s.st.DeleteCharacter(ctx, campaignID, npcID); err != nil {
		return CastView{}, codedStorageErr(err)
	}
	return s.View(ctx, campaignID)
}
