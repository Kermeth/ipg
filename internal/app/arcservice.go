package app

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/dice"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// ArcService is the character editor's Arc panel, the chat's offer panel and the Growth
// options. The work itself lives on ChatService (arc.go).
type ArcService struct {
	chat *ChatService
}

// NewArcService builds the service.
func NewArcService(chat *ChatService) *ArcService { return &ArcService{chat: chat} }

// ArcEntry is an arc row with names for its ids.
type ArcEntry struct {
	store.ArcRow
	// About is who an opinion is of; CauseTexts the events it was drawn from.
	About      string   `json:"about"`
	CauseTexts []string `json:"causeTexts"`
}

// ArcReflection is one of a character's reflections.
type ArcReflection struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// ArcView is one character's growth.
type ArcView struct {
	CharacterID string `json:"characterId"`
	// Live is in force; Earlier was replaced; Offers wait for the user (the player's tags);
	// Declined were turned down.
	Live     []ArcEntry `json:"live"`
	Earlier  []ArcEntry `json:"earlier"`
	Offers   []ArcEntry `json:"offers"`
	Declined []ArcEntry `json:"declined"`
	// Goals are those achieved or lost, newest first.
	Goals       []ArcEntry      `json:"goals"`
	Reflections []ArcReflection `json:"reflections"`
}

// ArcRowInput is a row written or edited by hand.
type ArcRowInput struct {
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	AboutID   string `json:"aboutId"`
	Closeness int    `json:"closeness"`
	Pinned    bool   `json:"pinned"`
}

func (in ArcRowInput) normalise() (ArcRowInput, error) {
	in.Text = strings.Join(strings.Fields(in.Text), " ")
	limit := prompt.MaxArcText
	switch in.Kind {
	case store.ArcKnack, store.ArcScar:
		in.Text, limit = strings.ToLower(in.Text), prompt.MaxTagText
	case store.ArcWant:
		limit = prompt.MaxWantText
	case store.ArcChange, store.ArcOpinion:
	default:
		return in, apperr.New(apperr.CodeInvalidInput, "unknown arc kind")
	}
	if in.Text == "" {
		return in, apperr.New(apperr.CodeInvalidInput, "arc text is empty")
	}
	if r := []rune(in.Text); len(r) > limit {
		in.Text = string(r[:limit])
	}
	in.Closeness = min(max(in.Closeness, -prompt.MaxOpinionClose), prompt.MaxOpinionClose)
	return in, nil
}

// View is one character's growth.
func (s *ArcService) View(ctx context.Context, worldID, characterID string) (ArcView, error) {
	st := s.chat.st
	v := ArcView{CharacterID: characterID, Live: []ArcEntry{}, Earlier: []ArcEntry{}, Offers: []ArcEntry{},
		Declined: []ArcEntry{}, Goals: []ArcEntry{}, Reflections: []ArcReflection{}}
	rows, err := st.ArcRows(ctx, worldID)
	if err != nil {
		return v, codedStorageErr(err)
	}
	evs, err := st.Events(ctx, worldID)
	if err != nil {
		return v, codedStorageErr(err)
	}
	cast, err := st.Characters(ctx, worldID)
	if err != nil {
		return v, codedStorageErr(err)
	}
	texts := map[string]string{}
	for _, e := range evs {
		texts[e.ID] = e.Text
		if e.Origin == store.OriginReflection && len(e.Witnesses) == 1 && e.Witnesses[0] == characterID {
			v.Reflections = append(v.Reflections, ArcReflection{ID: e.ID, Text: e.Text})
		}
	}
	names := map[string]string{}
	for _, c := range cast {
		names[c.ID] = c.Name
	}
	// A goal that ended is listed once, as its ending.
	ended := map[[2]string]bool{}
	for _, r := range rows {
		if r.CharacterID == characterID && endedGoal(r) {
			ended[[2]string{r.PassID, r.Text}] = true
		}
	}
	for _, r := range rows {
		if r.CharacterID != characterID || (r.Kind == store.ArcWant && ended[[2]string{r.ReplacedBy, r.Text}]) {
			continue
		}
		e := ArcEntry{ArcRow: r, About: names[r.AboutID], CauseTexts: []string{}}
		for _, id := range r.Causes {
			if t := texts[id]; t != "" {
				e.CauseTexts = append(e.CauseTexts, t)
			}
		}
		switch {
		case endedGoal(r):
			v.Goals = append([]ArcEntry{e}, v.Goals...)
		case r.Status == store.ArcDeclined:
			v.Declined = append(v.Declined, e)
		case r.ReplacedBy != "":
			v.Earlier = append(v.Earlier, e)
		case r.Status == store.ArcOffered:
			v.Offers = append(v.Offers, e)
		default:
			v.Live = append(v.Live, e)
		}
	}
	return v, nil
}

// BondOpinion is a live opinion as the Bonds panel shows it: beside the card bond it is about
// (With is that bond's own "with", "" when the card has none), never written into the card.
type BondOpinion struct {
	ID        string `json:"id"`
	About     string `json:"about"`
	Closeness int    `json:"closeness"`
	Text      string `json:"text"`
	With      string `json:"with"`
}

// BondOpinions lists a character's live opinions, each matched to the card bond with the same
// person (prompt.SameName, as the prompt matches bonds). Opinions stay arc rows: a scene that is
// read again brings back what they replaced, which a value copied into the card would lose.
func (s *ArcService) BondOpinions(ctx context.Context, worldID, characterID string) ([]BondOpinion, error) {
	out := []BondOpinion{}
	c, err := s.chat.st.Character(ctx, characterID)
	if err != nil || c.WorldID != worldID {
		return out, apperr.New(apperr.CodeNotFound, "no such character")
	}
	rows, err := s.chat.st.ArcRows(ctx, worldID)
	if err != nil {
		return out, codedStorageErr(err)
	}
	cast, err := s.chat.st.Characters(ctx, worldID)
	if err != nil {
		return out, codedStorageErr(err)
	}
	names := map[string]string{}
	for _, o := range cast {
		names[o.ID] = o.Name
	}
	for _, r := range rows {
		if r.CharacterID != characterID || r.Kind != store.ArcOpinion || !r.Live() || names[r.AboutID] == "" {
			continue
		}
		op := BondOpinion{ID: r.ID, About: names[r.AboutID], Closeness: r.Closeness, Text: r.Text}
		for _, b := range c.Bonds {
			if !prompt.BondIsPlayer(b.With) && prompt.SameName(b.With, op.About) {
				op.With = b.With
				break
			}
		}
		out = append(out, op)
	}
	return out, nil
}

// Add writes a row by hand for a character.
func (s *ArcService) Add(ctx context.Context, worldID, characterID string, in ArcRowInput) (ArcView, error) {
	in, err := in.normalise()
	if err != nil {
		return ArcView{}, err
	}
	c, err := s.chat.st.Character(ctx, characterID)
	if err != nil || c.WorldID != worldID {
		return ArcView{}, apperr.New(apperr.CodeNotFound, "no such character")
	}
	if in.Kind != store.ArcOpinion {
		in.AboutID = ""
	}
	if _, err := s.chat.st.AddArcRow(ctx, worldID, store.NewArcRow{
		CharacterID: characterID, Kind: in.Kind, Text: in.Text, AboutID: in.AboutID, Closeness: in.Closeness, Pinned: in.Pinned,
	}); err != nil {
		return ArcView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID, characterID)
}

// owner checks a row belongs to the world, returning its character.
func (s *ArcService) owner(ctx context.Context, worldID, id string) (string, error) {
	w, c, err := s.chat.st.ArcRowOwner(ctx, id)
	if err != nil {
		return "", codedStorageErr(err)
	}
	if w != worldID {
		return "", apperr.New(apperr.CodeNotFound, "no such arc row")
	}
	return c, nil
}

// Save edits a row by hand; it becomes the user's own.
func (s *ArcService) Save(ctx context.Context, worldID, id string, in ArcRowInput) (ArcView, error) {
	c, err := s.owner(ctx, worldID, id)
	if err != nil {
		return ArcView{}, err
	}
	if in, err = in.normalise(); err != nil {
		return ArcView{}, err
	}
	if err := s.chat.st.EditArcRow(ctx, id, in.Text, in.Closeness, in.Pinned); err != nil {
		return ArcView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID, c)
}

// endedGoal reports whether the row records a goal achieved or lost.
func endedGoal(r store.ArcRow) bool { return r.Kind == store.ArcAchieved || r.Kind == store.ArcLost }

// ReopenWant undoes a goal's ending: they want it still, in place of any unpinned goal.
func (s *ArcService) ReopenWant(ctx context.Context, worldID, id string) (ArcView, error) {
	c, err := s.owner(ctx, worldID, id)
	if err != nil {
		return ArcView{}, err
	}
	if err := s.chat.st.ReopenWant(ctx, id); err != nil {
		return ArcView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID, c)
}

// Delete forgets a row.
func (s *ArcService) Delete(ctx context.Context, worldID, id string) (ArcView, error) {
	c, err := s.owner(ctx, worldID, id)
	if err != nil {
		return ArcView{}, err
	}
	if err := s.chat.st.DeleteArcRow(ctx, id); err != nil {
		return ArcView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID, c)
}

// Reset brings back the pure card: every change, opinion, earned tag, want and reflection of
// the character goes (pinned rows stay when keepPinned).
func (s *ArcService) Reset(ctx context.Context, worldID, characterID string, keepPinned bool) (ArcView, error) {
	c, err := s.chat.st.Character(ctx, characterID)
	if err != nil || c.WorldID != worldID {
		return ArcView{}, apperr.New(apperr.CodeNotFound, "no such character")
	}
	if err := s.chat.st.ResetArc(ctx, characterID, keepPinned); err != nil {
		return ArcView{}, codedStorageErr(err)
	}
	s.chat.mem.invalidate(worldID)
	return s.View(ctx, worldID, characterID)
}

// Offers lists the earned tags waiting for the player's answer.
func (s *ArcService) Offers(ctx context.Context, worldID string) ([]ArcEntry, error) {
	// The chat view asks on every load: read the events only when something is offered.
	if s.chat.offerCount(ctx, worldID) == 0 {
		return []ArcEntry{}, nil
	}
	p, err := ensurePlayer(ctx, s.chat.st, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	v, err := s.View(ctx, worldID, p.ID)
	return v.Offers, err
}

// Accept takes an offered tag: a knack or scar counts from the next roll (replacing the
// oldest unpinned earned tag past prompt.MaxEarnedTags), a heal retires the scar it names.
func (s *ArcService) Accept(ctx context.Context, worldID, id string) ([]ArcEntry, error) {
	c, err := s.owner(ctx, worldID, id)
	if err != nil {
		return nil, err
	}
	st := s.chat.st
	rows, err := st.ArcRows(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	var offer *store.ArcRow
	for i := range rows {
		if rows[i].ID == id && rows[i].Status == store.ArcOffered {
			offer = &rows[i]
		}
	}
	if offer == nil {
		return nil, apperr.New(apperr.CodeNotFound, "no such offer")
	}
	tags := arcStates(rows)[c].tags
	var replace []string
	if offer.Kind == prompt.ArcKindHeal {
		for _, r := range tags {
			if _, ok := dice.Match(offer.Text, []string{r.Text}); ok && r.Kind == store.ArcScar {
				replace = append(replace, r.ID)
				break
			}
		}
		if err := st.SetArcStatus(ctx, id, store.ArcLive, replace); err != nil {
			return nil, codedStorageErr(err)
		}
		// The heal itself is spent: what it did is the scar's replacement.
		if err := st.DeleteArcRow(ctx, id); err != nil {
			return nil, codedStorageErr(err)
		}
		return s.Offers(ctx, worldID)
	}
	if len(tags) >= prompt.MaxEarnedTags {
		for _, r := range tags {
			if !r.Pinned {
				replace = append(replace, r.ID)
				break
			}
		}
	}
	if err := st.SetArcStatus(ctx, id, store.ArcLive, replace); err != nil {
		return nil, codedStorageErr(err)
	}
	return s.Offers(ctx, worldID)
}

// Decline turns an offered tag down. It is kept, so the same tag is not offered again.
func (s *ArcService) Decline(ctx context.Context, worldID, id string) ([]ArcEntry, error) {
	if _, err := s.owner(ctx, worldID, id); err != nil {
		return nil, err
	}
	if err := s.chat.st.SetArcStatus(ctx, id, store.ArcDeclined, nil); err != nil {
		return nil, codedStorageErr(err)
	}
	return s.Offers(ctx, worldID)
}

// Options are the Growth options.
func (s *ArcService) Options(ctx context.Context) GrowthOptions {
	return loadGrowthOptions(ctx, s.chat.st)
}

// SaveOptions stores the Growth options.
func (s *ArcService) SaveOptions(ctx context.Context, o GrowthOptions) (GrowthOptions, error) {
	if err := saveGrowthOptions(ctx, s.chat.st, o); err != nil {
		return GrowthOptions{}, codedStorageErr(err)
	}
	return loadGrowthOptions(ctx, s.chat.st), nil
}

// maxArcsNow bounds one "Read arcs from earlier scenes".
const maxArcsNow = 50

// ReadNow reads every ended scene that has no pass yet, the oldest first, earlier scenes
// included. The user waits; Stop aborts it. It returns how many scenes it read.
func (s *ArcService) ReadNow(ctx context.Context, worldID string) (int, error) {
	c := s.chat
	n := 0
	err := c.queue.run(ctx, worldID, func(ctx context.Context) error {
		for range maxArcsNow {
			did, err := c.arcNext(ctx, worldID, true)
			if err != nil || !did {
				return err
			}
			n++
		}
		return nil
	})
	if err == nil {
		_ = c.st.SetSetting(ctx, arcSinceKey(worldID), "-1")
	}
	return n, err
}
