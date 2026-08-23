package store

import (
	"context"
	"fmt"
	"strings"

	"ipg/internal/rules"
)

// Place is somewhere the story happens.
//
// Slug is language-neutral and unique per campaign, and is what deduplicates two passes naming
// the same tavern. Name keeps its article and its capitals, because that is what the sign
// outside says.
type Place struct {
	ID          string `json:"id"`
	CampaignID  string `json:"campaignId"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	ParentID    string `json:"parentId"`
	// Ephemeral marks a place the story invented rather than one the player authored.
	// Mirrors characters.ephemeral, and nothing sweeps these yet.
	Ephemeral   bool `json:"ephemeral"`
	CreatedTurn int  `json:"createdTurn"`
}

// PlaceLink is how you get from one place to another, in prose.
//
// Never a number, and a missing link is not a wall: it means "reachable, tell me how". Links
// exist so the Narrator has something true to say about the journey, not to gate travel.
type PlaceLink struct {
	FromID string `json:"fromId"`
	ToID   string `json:"toId"`
	Travel string `json:"travel"`
}

// NewPlace is one on its way in.
type NewPlace struct {
	Name        string
	Description string
	ParentID    string
	Ephemeral   bool
	CreatedTurn int
}

// CreatePlace records a place, or returns the one that already has its slug.
//
// Deduplicated by slug rather than refused, for the same reason walkOn deduplicates by name:
// the two callers see the same tavern differently — a player typing "The Drowned Crow" and a
// later pass naming "the drowned crow" — and creating one row per phrasing would fill a
// campaign with the same building.
func (s *Store) CreatePlace(ctx context.Context, campaignID string, p NewPlace) (Place, error) {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return Place{}, fmt.Errorf("place has no name")
	}
	slug := rules.NormalizeSlug(name)
	if slug == "" {
		return Place{}, fmt.Errorf("place name %q has no slug in it", name)
	}
	if existing, ok, err := s.PlaceBySlug(ctx, campaignID, slug); err != nil {
		return Place{}, err
	} else if ok {
		return existing, nil
	}

	id, err := newID(prefixPlace)
	if err != nil {
		return Place{}, err
	}
	place := Place{
		ID: id, CampaignID: campaignID, Name: name, Slug: slug,
		Description: strings.TrimSpace(p.Description), ParentID: strings.TrimSpace(p.ParentID),
		Ephemeral: p.Ephemeral, CreatedTurn: p.CreatedTurn,
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO places (id, campaign_id, name, slug, description, parent_id, ephemeral, created_turn)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		place.ID, campaignID, place.Name, place.Slug, place.Description,
		nullable(place.ParentID), boolToInt(place.Ephemeral), place.CreatedTurn); err != nil {
		return Place{}, fmt.Errorf("creating place: %w", err)
	}
	return place, nil
}

// UpdatePlace rewrites a place's name and description.
//
// The slug moves with the name, because it is derived from it and a stale slug would stop
// deduplicating the thing it was derived from. A rename onto another place's slug is refused
// rather than merged: merging two places means deciding what happens to the tags, the links
// and the scenes pointing at each, and none of those answers should be a side effect of
// fixing a typo.
func (s *Store) UpdatePlace(ctx context.Context, campaignID string, p Place) error {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return fmt.Errorf("place has no name")
	}
	slug := rules.NormalizeSlug(name)
	if slug == "" {
		return fmt.Errorf("place name %q has no slug in it", name)
	}
	if existing, ok, err := s.PlaceBySlug(ctx, campaignID, slug); err != nil {
		return err
	} else if ok && existing.ID != p.ID {
		return fmt.Errorf("another place is already called %q", name)
	}
	if p.ParentID != "" && p.ParentID == p.ID {
		return fmt.Errorf("a place cannot be inside itself")
	}

	res, err := s.db.ExecContext(ctx,
		`UPDATE places SET name = ?, slug = ?, description = ?, parent_id = ?, ephemeral = ?
		  WHERE id = ? AND campaign_id = ?`,
		name, slug, strings.TrimSpace(p.Description), nullable(strings.TrimSpace(p.ParentID)),
		boolToInt(p.Ephemeral), p.ID, campaignID)
	if err != nil {
		return fmt.Errorf("updating place: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeletePlace removes a place. Its links go with it and any scene set there loses its place,
// both by foreign key: a scene must survive the deletion of the room it happened in, because
// the transcript of it is still the transcript of it.
func (s *Store) DeletePlace(ctx context.Context, campaignID, placeID string) error {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM places WHERE id = ? AND campaign_id = ?`, placeID, campaignID)
	if err != nil {
		return fmt.Errorf("deleting place: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Places lists a campaign's places, alphabetically.
func (s *Store) Places(ctx context.Context, campaignID string) ([]Place, error) {
	return s.queryPlaces(ctx,
		`SELECT id, campaign_id, name, slug, description, COALESCE(parent_id, ''), ephemeral, created_turn
		 FROM places WHERE campaign_id = ? ORDER BY name`, campaignID)
}

// Place reads one back.
func (s *Store) Place(ctx context.Context, campaignID, placeID string) (Place, error) {
	if placeID == "" {
		return Place{}, ErrNotFound
	}
	found, err := s.queryPlaces(ctx,
		`SELECT id, campaign_id, name, slug, description, COALESCE(parent_id, ''), ephemeral, created_turn
		 FROM places WHERE campaign_id = ? AND id = ?`, campaignID, placeID)
	if err != nil {
		return Place{}, err
	}
	if len(found) == 0 {
		return Place{}, ErrNotFound
	}
	return found[0], nil
}

// PlaceBySlug finds a place by its language-neutral slug.
func (s *Store) PlaceBySlug(ctx context.Context, campaignID, slug string) (Place, bool, error) {
	found, err := s.queryPlaces(ctx,
		`SELECT id, campaign_id, name, slug, description, COALESCE(parent_id, ''), ephemeral, created_turn
		 FROM places WHERE campaign_id = ? AND slug = ?`, campaignID, rules.NormalizeSlug(slug))
	if err != nil {
		return Place{}, false, err
	}
	if len(found) == 0 {
		return Place{}, false, nil
	}
	return found[0], true, nil
}

// SetPlaceLink records how to get from one place to another, replacing any existing prose.
//
// One direction only. "Down the cellar stairs" is not "up the cellar stairs", and generating
// the reverse would put words in the world's mouth that nobody wrote.
func (s *Store) SetPlaceLink(ctx context.Context, fromID, toID, travel string) error {
	if fromID == "" || toID == "" || fromID == toID {
		return fmt.Errorf("a link needs two different places")
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO place_links (from_id, to_id, travel) VALUES (?, ?, ?)
		 ON CONFLICT(from_id, to_id) DO UPDATE SET travel = excluded.travel`,
		fromID, toID, strings.TrimSpace(travel)); err != nil {
		return fmt.Errorf("linking places: %w", err)
	}
	return nil
}

// RemovePlaceLink forgets how to get from one place to another. The places stay reachable:
// a missing link means "tell me how", not "you cannot".
func (s *Store) RemovePlaceLink(ctx context.Context, fromID, toID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM place_links WHERE from_id = ? AND to_id = ?`, fromID, toID); err != nil {
		return fmt.Errorf("unlinking places: %w", err)
	}
	return nil
}

// PlaceLinksFrom lists the ways out of one place.
func (s *Store) PlaceLinksFrom(ctx context.Context, placeID string) ([]PlaceLink, error) {
	if placeID == "" {
		return []PlaceLink{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT from_id, to_id, travel FROM place_links WHERE from_id = ? ORDER BY to_id`, placeID)
	if err != nil {
		return nil, fmt.Errorf("listing links: %w", err)
	}
	defer rows.Close()

	out := []PlaceLink{}
	for rows.Next() {
		var l PlaceLink
		if err := rows.Scan(&l.FromID, &l.ToID, &l.Travel); err != nil {
			return nil, fmt.Errorf("scanning link: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SetScenePlace points a scene at a place, or at nowhere when placeID is empty.
func (s *Store) SetScenePlace(ctx context.Context, campaignID, sceneID, placeID string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE scenes SET place_id = ? WHERE id = ? AND campaign_id = ?`,
		nullable(strings.TrimSpace(placeID)), sceneID, campaignID)
	if err != nil {
		return fmt.Errorf("setting scene place: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ScenePlace reads back where a scene is, if anywhere.
//
// A scene with no place is the normal state for every scene recorded before migration 012 and
// for any campaign that never names one, so "nowhere" is a value rather than an error: the
// prompt simply gets no "Where you are" section, as it did for all of M0-M11.
func (s *Store) ScenePlace(ctx context.Context, campaignID, sceneID string) (Place, bool, error) {
	if sceneID == "" {
		return Place{}, false, nil
	}
	var placeID string
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(place_id, '') FROM scenes WHERE id = ? AND campaign_id = ?`,
		sceneID, campaignID).Scan(&placeID)
	switch {
	case isNoRows(err):
		return Place{}, false, nil
	case err != nil:
		return Place{}, false, fmt.Errorf("reading scene place: %w", err)
	case placeID == "":
		return Place{}, false, nil
	}
	place, err := s.Place(ctx, campaignID, placeID)
	if err == ErrNotFound {
		return Place{}, false, nil
	}
	if err != nil {
		return Place{}, false, err
	}
	return place, true, nil
}

// PlaceRiders turns the conditions on a place into world rules that always fire.
//
// The place's tags reach the dice this way rather than as tags on a participant. Injected into
// Actor.Tags they would be OPTIONAL — the referee has to notice and name them — and injected
// into both sides they cancel exactly, since a target's tags invert. See rules.PlaceRiders.
func (s *Store) PlaceRiders(ctx context.Context, campaignID, placeID string) ([]rules.WorldRule, error) {
	if placeID == "" {
		return []rules.WorldRule{}, nil
	}
	conditions, err := s.ActiveTags(ctx, campaignID, placeID)
	if err != nil {
		return nil, err
	}
	return rules.PlaceRiders(conditions), nil
}

func (s *Store) queryPlaces(ctx context.Context, query string, args ...any) ([]Place, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing places: %w", err)
	}
	defer rows.Close()

	out := []Place{}
	for rows.Next() {
		var p Place
		var ephemeral int
		if err := rows.Scan(&p.ID, &p.CampaignID, &p.Name, &p.Slug, &p.Description,
			&p.ParentID, &ephemeral, &p.CreatedTurn); err != nil {
			return nil, fmt.Errorf("scanning place: %w", err)
		}
		p.Ephemeral = ephemeral != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// MaxPlaceNotes caps the freeform notes a campaign's places were composed from, in runes.
//
// The same size as the world's: a gazetteer is the same kind of document as a world bible, and
// two different ceilings for two boxes that look identical would be a surprise.
const MaxPlaceNotes = MaxWorldNotes

// PlaceNotes returns the freeform description a campaign's places were composed from.
//
// Read on its own and never from Campaign(), which runs on every turn. See 019.
func (s *Store) PlaceNotes(ctx context.Context, campaignID string) (string, error) {
	var notes string
	err := s.db.QueryRowContext(ctx,
		`SELECT place_notes FROM campaigns WHERE id = ?`, campaignID).Scan(&notes)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("loading place notes: %w", err)
	}
	return notes, nil
}

// SetPlaceNotes saves them, trimmed to MaxPlaceNotes.
func (s *Store) SetPlaceNotes(ctx context.Context, campaignID, notes string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE campaigns SET place_notes = ? WHERE id = ?`,
		TrimPlaceNotes(notes), campaignID)
	if err != nil {
		return fmt.Errorf("saving place notes: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TrimPlaceNotes trims whitespace and cuts to MaxPlaceNotes runes.
func TrimPlaceNotes(s string) string { return trimRunes(s, MaxPlaceNotes) }
