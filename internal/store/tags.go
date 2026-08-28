package store

import (
	"context"
	"fmt"

	"ipg/internal/rules"
)

// AddTag attaches a tag to an owner.
//
// Re-adding a slug that is already active is a no-op returning the existing tag, not an
// error: the agent will routinely propose wounded on an already-wounded bandit, and with
// flat ±1 weights a second copy would be wrong anyway. The partial unique index in the
// schema is the backstop.
func (s *Store) AddTag(ctx context.Context, campaignID string, t rules.Tag) (rules.Tag, error) {
	t.Slug = rules.NormalizeSlug(t.Slug)
	if t.Label == "" {
		t.Label = t.Slug
	}
	if !t.Valid() {
		return rules.Tag{}, fmt.Errorf("invalid tag %+v", t)
	}
	if t.OwnerID == "" {
		return rules.Tag{}, fmt.Errorf("tag has no owner")
	}

	if existing, ok, err := s.activeTag(ctx, campaignID, t.OwnerID, t.Slug); err != nil {
		return rules.Tag{}, err
	} else if ok {
		return existing, nil
	}

	id, err := newID(prefixTag)
	if err != nil {
		return rules.Tag{}, err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO tags (id, campaign_id, owner_id, slug, label, polarity, scope, created_turn)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, campaignID, t.OwnerID, t.Slug, t.Label, t.Polarity, string(t.Scope), t.CreatedTurn,
	); err != nil {
		return rules.Tag{}, fmt.Errorf("inserting tag: %w", err)
	}
	return t, nil
}

func (s *Store) activeTag(ctx context.Context, campaignID, ownerID, slug string) (rules.Tag, bool, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT slug, label, polarity, scope, owner_id, created_turn
		 FROM tags
		 WHERE campaign_id = ? AND owner_id = ? AND slug = ? AND removed_turn IS NULL`,
		campaignID, ownerID, slug)

	var t rules.Tag
	var scope string
	switch err := row.Scan(&t.Slug, &t.Label, &t.Polarity, &scope, &t.OwnerID, &t.CreatedTurn); {
	case err == nil:
		t.Scope = rules.Scope(scope)
		return t, true, nil
	case isNoRows(err):
		return rules.Tag{}, false, nil
	default:
		return rules.Tag{}, false, fmt.Errorf("looking up tag: %w", err)
	}
}

// ActiveTags returns the live tags on one owner, oldest first.
func (s *Store) ActiveTags(ctx context.Context, campaignID, ownerID string) ([]rules.Tag, error) {
	return s.queryTags(ctx,
		`SELECT slug, label, polarity, scope, owner_id, created_turn
		 FROM tags
		 WHERE campaign_id = ? AND owner_id = ? AND removed_turn IS NULL
		 ORDER BY created_turn, id`, campaignID, ownerID)
}

// AllActiveTags returns every live tag in the campaign, for scene-wide context.
func (s *Store) AllActiveTags(ctx context.Context, campaignID string) ([]rules.Tag, error) {
	return s.queryTags(ctx,
		`SELECT slug, label, polarity, scope, owner_id, created_turn
		 FROM tags
		 WHERE campaign_id = ? AND removed_turn IS NULL
		 ORDER BY owner_id, created_turn, id`, campaignID)
}

// TagVocabulary lists the distinct CONDITION slugs seen in a campaign, active or retired.
//
// Passed to agents so they reuse existing slugs instead of coining synonyms — the primary
// defence against a model inventing "hurt" when "wounded" already exists. Its one caller is
// SessionService.vocabulary, which merges it with rules.CatalogSlugs() and hands the result
// to the referee as "Known tag slugs".
//
// THE FILTER IS THE WHOLE FUNCTION. This table is where all four catalogs are written: a
// place's conditions are rows owned by the room, an item's states are rows owned by the
// thing, and a character's traits are rows owned by them. Unfiltered, a campaign that has
// ever had a dark cellar or a snapped strap offered the referee `pitch-dark` and `rusted`
// for a PERSON — and NormalizeOp keeps a slug the condition catalog does not know rather
// than dropping it, taking the model's own polarity and DefaultScope, so reaching for one
// wrote a scene-scoped ±1 with a sign nobody agreed on.
//
// Two clauses, because the owner alone is not enough:
//
//   - The JOIN keeps only tags owned by a character, which is what removes place conditions
//     and item states. A join rather than a `chr_` prefix test: the prefix is a convention
//     for reading logs, and a row whose owner no longer exists should not be vocabulary
//     either.
//   - `scope != permanent` removes TRAITS, which a character owns exactly as they own their
//     conditions, so the owner cannot separate them. Scope can, and cleanly: NormalizeTrait
//     forces ScopePermanent and no condition-catalog entry carries it, which is the same
//     disjointness that stops a missed roll writing a permanent `cowardly`.
//
// What survives is what the function is for: catalog conditions, plus the ones a referee
// coined for a person in this campaign, which is the half no catalog can supply.
func (s *Store) TagVocabulary(ctx context.Context, campaignID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT t.slug
		 FROM tags t
		 JOIN characters c ON c.id = t.owner_id AND c.campaign_id = t.campaign_id
		 WHERE t.campaign_id = ? AND t.scope <> ?
		 ORDER BY t.slug`, campaignID, string(rules.ScopePermanent))
	if err != nil {
		return nil, fmt.Errorf("listing tag vocabulary: %w", err)
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, fmt.Errorf("scanning slug: %w", err)
		}
		out = append(out, slug)
	}
	return out, rows.Err()
}

// RemoveTag retires a tag, recording the turn rather than deleting the row so the history
// of what was applied and when survives for the chronicler and for debugging.
func (s *Store) RemoveTag(ctx context.Context, campaignID, ownerID, slug string, turn int) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE tags SET removed_turn = ?
		 WHERE campaign_id = ? AND owner_id = ? AND slug = ? AND removed_turn IS NULL`,
		turn, campaignID, ownerID, rules.NormalizeSlug(slug))
	if err != nil {
		return fmt.Errorf("removing tag: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ExpireBoundary retires every tag the boundary clears, returning what was cleared.
//
// Expiry is engine-owned: rules.Tag.ExpiresAt decides, this only persists the decision. A
// small local model cannot be trusted to tidy transient state, and unbounded tags would
// grow every prompt until they crowded out memory.
func (s *Store) ExpireBoundary(ctx context.Context, campaignID string, b rules.Boundary, turn int) ([]rules.Tag, error) {
	active, err := s.AllActiveTags(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	_, cleared := rules.Expire(active, b)
	return s.retire(ctx, campaignID, cleared, turn)
}

// ExpireExchange retires exchange-scoped tags left over from EARLIER turns.
//
// An exchange tag is a momentary advantage — off-balance, winded, flanking — and is meant to
// last one exchange. Nothing ever ended one: ExpireBoundary was only ever called with
// BoundaryScene, so `exchange` behaved identically to `scene` and a flanking bonus earned
// three turns ago was still being added to the roll.
//
// The `created_turn < turn` filter is what makes the tag usable at all. Consequences are
// applied during the same check that clears these, so without it a tag would be retired in
// the instant it was created and could never affect anything.
func (s *Store) ExpireExchange(ctx context.Context, campaignID string, turn int) ([]rules.Tag, error) {
	active, err := s.AllActiveTags(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	earlier := make([]rules.Tag, 0, len(active))
	for _, t := range active {
		if t.CreatedTurn < turn {
			earlier = append(earlier, t)
		}
	}
	// The engine still owns the decision about what an exchange clears; this only chooses
	// which tags are old enough to be asked about.
	_, cleared := rules.Expire(earlier, rules.BoundaryExchange)
	return s.retire(ctx, campaignID, cleared, turn)
}

// retire marks tags removed as of a turn, in one transaction.
func (s *Store) retire(ctx context.Context, campaignID string, cleared []rules.Tag, turn int) ([]rules.Tag, error) {
	if len(cleared) == 0 {
		return nil, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	for _, t := range cleared {
		if _, err := tx.ExecContext(ctx,
			`UPDATE tags SET removed_turn = ?
			 WHERE campaign_id = ? AND owner_id = ? AND slug = ? AND removed_turn IS NULL`,
			turn, campaignID, t.OwnerID, t.Slug); err != nil {
			return nil, fmt.Errorf("expiring %s: %w", t.Slug, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	return cleared, nil
}

// ApplyEffects persists the effects of a resolved action in one transaction, so a turn
// never lands half-applied, and returns the ones that actually CHANGED something.
//
// The return value exists because "what the engine decided" and "what the database now says"
// are not the same list, and the difference is visible to the player. Adding an already-active
// tag is a no-op here, so a referee that answers `wounded` on three consecutive misses proposes
// three wounds and applies one — and the Narrator, handed all three, writes a fresh injury each
// time for somebody whose state never moved. Reporting only what landed is what keeps the prose
// describing the same world the tags describe.
//
// turn is when this happened, and it is passed in rather than read off the effect: rules.Effect
// only carries a Tag for an ADD (see rules.resolveOps), so a removal used to be stamped with
// the zero value and every tag the engine has ever retired claims to have been retired on turn
// 0. Nothing reads removed_turn today beyond "is it NULL", which is why it went unnoticed —
// and is exactly why it had to be fixed before something does.
func (s *Store) ApplyEffects(
	ctx context.Context, campaignID string, effects []rules.Effect, turn int,
) ([]rules.Effect, error) {
	if len(effects) == 0 {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	landed := make([]rules.Effect, 0, len(effects))
	for _, e := range effects {
		switch e.Op {
		case rules.OpAdd:
			id, err := newID(prefixTag)
			if err != nil {
				return nil, err
			}
			// Adding an already-active tag is a no-op, matching AddTag.
			res, err := tx.ExecContext(ctx,
				`INSERT INTO tags (id, campaign_id, owner_id, slug, label, polarity, scope, created_turn)
				 SELECT ?, ?, ?, ?, ?, ?, ?, ?
				 WHERE NOT EXISTS (
				     SELECT 1 FROM tags
				     WHERE campaign_id = ? AND owner_id = ? AND slug = ? AND removed_turn IS NULL)`,
				id, campaignID, e.OwnerID, e.Slug, e.Tag.Label, e.Tag.Polarity,
				string(e.Tag.Scope), e.Tag.CreatedTurn,
				campaignID, e.OwnerID, e.Slug)
			if err != nil {
				return nil, fmt.Errorf("adding %s: %w", e.Slug, err)
			}
			if n, err := res.RowsAffected(); err == nil && n > 0 {
				landed = append(landed, e)
			}
		case rules.OpRemove:
			res, err := tx.ExecContext(ctx,
				`UPDATE tags SET removed_turn = ?
				 WHERE campaign_id = ? AND owner_id = ? AND slug = ? AND removed_turn IS NULL`,
				turn, campaignID, e.OwnerID, e.Slug)
			if err != nil {
				return nil, fmt.Errorf("removing %s: %w", e.Slug, err)
			}
			if n, err := res.RowsAffected(); err == nil && n > 0 {
				landed = append(landed, e)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return landed, nil
}

func (s *Store) queryTags(ctx context.Context, query string, args ...any) ([]rules.Tag, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying tags: %w", err)
	}
	defer rows.Close()

	out := []rules.Tag{}
	for rows.Next() {
		var t rules.Tag
		var scope string
		if err := rows.Scan(&t.Slug, &t.Label, &t.Polarity, &scope, &t.OwnerID, &t.CreatedTurn); err != nil {
			return nil, fmt.Errorf("scanning tag: %w", err)
		}
		t.Scope = rules.Scope(scope)
		out = append(out, t)
	}
	return out, rows.Err()
}
