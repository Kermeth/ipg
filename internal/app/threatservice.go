package app

import (
	"context"
	"slices"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/store"
)

// ThreatLogShown is how much of the audit trail the panel carries.
//
// The log is the panel's whole justification — it is the answer to "why did that scene open
// with a disaster" — and forty movements is several campaigns' worth of scene closes, which is
// as far back as anybody looks for that answer.
const ThreatLogShown = 40

// ThreatView is the threats panel.
type ThreatView struct {
	Threats []ThreatEntry `json:"threats"`
	// Statuses is the goal vocabulary, from Go so the UI keeps no copy. npc_state's and
	// factions' and objectives' verbatim — a fifth list meaning the same four things is how a
	// codebase acquires two words for one state.
	Statuses []string `json:"statuses"`
	// Cast lets a threat be pointed at somebody, and gives the panel names to show.
	Cast []ThreatCandidate `json:"cast"`
	// Movements is the audit trail, newest first: what was asked for beside what landed.
	Movements []store.ThreatMovement `json:"movements"`
	// The clock bounds, so the UI does not hardcode the height of a ladder that varies per row.
	MinSegments int `json:"minSegments"`
	MaxSegments int `json:"maxSegments"`
}

// ThreatEntry is one threat plus what the screen needs to show about it.
type ThreatEntry struct {
	store.Threat
	// NearnessWord is the clock as the MODEL sees it. Shown to the player too, so the panel and
	// the prompt cannot describe the same threat differently — ObjectiveEntry.ProgressWord's
	// reason.
	NearnessWord string `json:"nearnessWord"`
	// EntityName resolves EntityID for display; empty when the threat is not a person.
	EntityName string `json:"entityName"`
	// Landed says the clock has filled, so the panel can mark it without knowing which status
	// slug means that. Named Landed rather than Arrived because store.Threat.Arrived is a
	// METHOD on the embedded struct — the bindings flatten fields and not methods, so the
	// screen cannot see it, and a field of the same name would shadow it here.
	Landed bool `json:"landed"`
}

// ThreatCandidate is somebody a threat could be.
type ThreatCandidate struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ThreatInput creates or edits a threat.
type ThreatInput struct {
	CampaignID string `json:"campaignId"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Detail     string `json:"detail"`
	EntityID   string `json:"entityId"`
	Status     string `json:"status"`
	Filled     int    `json:"filled"`
	Segments   int    `json:"segments"`
}

// ThreatService owns the things coming for the player.
//
// Its own service rather than an arm of CanonService, which is the obvious answer and the wrong
// one. CanonService's defining property is stated as a hard line: world rules and factions are
// authored and never decay, while facts and episodes and summaries are extracted from play and
// do. A threat clock is authored AND it moves in play, unattended, at every scene close. It is
// the first thing in the app that is both, and filing it behind the service whose whole identity
// is "does not move" would make that sentence false.
//
// The right analogue is ObjectiveService, and the shape is copied from it deliberately: a small
// table with the same status vocabulary, a clamped ladder, an audit log, and CRUD plus Wind and
// Close and Reopen. A threat is an objective the world holds.
//
// It DOES hold a model and a queue, which is the one place it parts from ObjectiveService, and
// Embody is why: giving a threat a body is a generation, and every generation in this app goes
// through the per-campaign queue so it cannot overlap a turn. The alternative was putting the
// button on SessionService, where it would sit beside the turn loop having nothing to do with
// it — a threat's body belongs to the service that owns threats.
type ThreatService struct {
	st       *store.Store
	settings *SettingsService
	queues   *modelQueues
}

// NewThreatService builds the service.
func NewThreatService(st *store.Store, settings *SettingsService, queues *modelQueues) *ThreatService {
	return &ThreatService{st: st, settings: settings, queues: queues}
}

// View loads the threats panel.
func (s *ThreatService) View(ctx context.Context, campaignID string) (ThreatView, error) {
	threats, err := s.st.Threats(ctx, campaignID)
	if err != nil {
		return ThreatView{}, codedStorageErr(err)
	}
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return ThreatView{}, codedStorageErr(err)
	}
	names := make(map[string]string, len(npcs))
	cast := make([]ThreatCandidate, 0, len(npcs))
	for _, n := range npcs {
		names[n.ID] = n.Name
		cast = append(cast, ThreatCandidate{ID: n.ID, Name: n.Name})
	}

	entries := make([]ThreatEntry, 0, len(threats))
	for _, t := range threats {
		entries = append(entries, ThreatEntry{
			Threat:       t,
			NearnessWord: agents.NearnessWord(t.Filled, t.Segments),
			EntityName:   names[t.EntityID],
			Landed:       t.Arrived(),
		})
	}

	// Best-effort, like every other panel here: a log that fails to load costs the audit trail
	// and must not cost the list of threats it is about.
	movements, _ := s.st.ThreatLog(ctx, campaignID, ThreatLogShown)

	return ThreatView{
		Threats: entries, Statuses: store.ValidGoalStatuses(), Cast: cast,
		Movements:   movements,
		MinSegments: store.MinSegments, MaxSegments: store.MaxSegments,
	}, nil
}

// Save creates a threat or edits one.
func (s *ThreatService) Save(ctx context.Context, in ThreatInput) (store.Threat, error) {
	// agents.ProposedName is deliberately NOT used, for its own stated reason: it refuses
	// descriptions, which is right for a person and wrong for this. "The thing in the flooded
	// levels" is a perfectly good name for a threat, and so is "the guild's deadline".
	// ProposedItemName's licence is the fit — it keeps the author's own casing, because the
	// distinction between "a rising flood" and "the Rising Flood" is one they made on purpose.
	name := agents.ProposedItemName(in.Name)
	if name == "" {
		return store.Threat{}, apperr.New(apperr.CodeInvalidInput, "a threat needs a name")
	}
	c, err := s.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return store.Threat{}, codedStorageErr(err)
	}

	// Committing to a walk-on is what makes it permanent, exactly as editing a proposed place
	// promotes it. Without this the link would evaporate at the next scene close: ForgetWalkOns
	// deletes ephemeral characters, entity_id is ON DELETE SET NULL, and the threat would
	// quietly stop being about anybody with nothing in the data to say why.
	if in.EntityID != "" {
		if err := s.st.KeepCharacter(ctx, in.CampaignID, in.EntityID); err != nil {
			return store.Threat{}, apperr.New(apperr.CodeInvalidInput, "no such character")
		}
	}

	if in.ID == "" {
		return s.create(ctx, in, name, c.TurnCounter)
	}
	t, err := s.st.Threat(ctx, in.CampaignID, in.ID)
	if err != nil {
		return store.Threat{}, codedStorageErr(err)
	}
	if !slices.Contains(store.ValidGoalStatuses(), in.Status) {
		return store.Threat{}, apperr.New(apperr.CodeInvalidInput, "unknown status")
	}
	t.Name, t.Detail, t.EntityID = name, in.Detail, in.EntityID
	t.Status, t.Filled, t.Segments = in.Status, in.Filled, in.Segments
	if err := s.st.UpdateThreat(ctx, in.CampaignID, t, c.TurnCounter); err != nil {
		return store.Threat{}, codedStorageErr(err)
	}
	return s.st.Threat(ctx, in.CampaignID, in.ID)
}

func (s *ThreatService) create(
	ctx context.Context, in ThreatInput, name string, at int,
) (store.Threat, error) {
	t, err := s.st.CreateThreat(ctx, in.CampaignID, store.NewThreat{
		Name: name, Detail: in.Detail, EntityID: in.EntityID,
		Segments: in.Segments, CreatedTurn: at,
	})
	if err != nil {
		return store.Threat{}, codedStorageErr(err)
	}
	return t, nil
}

// Wind turns the screw by hand, or eases it back.
//
// The player's own path to the same arithmetic the scene close does, sharing store.WindThreat
// so an authored wind arrives at the arrival transition by exactly the route an automatic one
// does. A negative delta eases it, which is what a player who dealt with something partway does
// — and easing cannot un-arrive a threat, because WindThreat refuses anything that is no longer
// looming. Putting one back on the clock is Reopen's job and is logged as its own act.
func (s *ThreatService) Wind(
	ctx context.Context, campaignID, threatID string, delta int,
) (store.Threat, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return store.Threat{}, codedStorageErr(err)
	}
	t, err := s.st.WindThreat(ctx, campaignID, threatID, delta, c.TurnCounter, store.WoundByPlayer)
	if err != nil {
		return store.Threat{}, codedStorageErr(err)
	}
	return t, nil
}

// Close settles a threat: blocked, averted, or landed by hand.
func (s *ThreatService) Close(ctx context.Context, campaignID, threatID, status string) error {
	if status == store.GoalActive || !slices.Contains(store.ValidGoalStatuses(), status) {
		return apperr.New(apperr.CodeInvalidInput, "unknown status")
	}
	return s.setStatus(ctx, campaignID, threatID, status)
}

// Reopen puts a settled threat back on the clock.
//
// UpdateThreat clears arrived_turn and announced_turn with the status, so a reopened threat can
// arrive again — and must, or reopening one would produce something that fills its clock and is
// never narrated.
func (s *ThreatService) Reopen(ctx context.Context, campaignID, threatID string) error {
	return s.setStatus(ctx, campaignID, threatID, store.GoalActive)
}

func (s *ThreatService) setStatus(ctx context.Context, campaignID, threatID, status string) error {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	t, err := s.st.Threat(ctx, campaignID, threatID)
	if err != nil {
		return codedStorageErr(err)
	}
	t.Status = status
	// Never `return codedStorageErr(x)` where x can be nil: apperr.Wrap returns a typed
	// *apperr.Error, and a nil one boxed into an error interface is not nil. The threat tests
	// caught exactly that — a Close that had worked perfectly reported a failure of <nil>.
	if err := s.st.UpdateThreat(ctx, campaignID, t, c.TurnCounter); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// Drop removes a threat. Its log entries stay: they are the record of what happened to it, and
// outliving the row is the point of keeping one.
func (s *ThreatService) Drop(ctx context.Context, campaignID, threatID string) error {
	// Guarded rather than returned straight through, for setStatus' reason: a nil
	// *apperr.Error in an error interface is not nil.
	if err := s.st.DeleteThreat(ctx, campaignID, threatID); err != nil {
		return codedStorageErr(err)
	}
	return nil
}
