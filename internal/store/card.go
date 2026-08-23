package store

import (
	"context"
	"fmt"
	"strings"
)

// MaxCardField caps one card field, in runes.
//
// A bound on the input rather than only on the prompt budget: eight uncapped fields is a
// 1400-token worst case that the digest would then throw most of away, and text the model
// will never see is worse than no text, because the author believes it is working.
const MaxCardField = 600

// Card is the authored description of a character, in a fixed shape.
//
// Fixed rather than freeform so each part can be ranked, budgeted and given to the agent that
// has a use for it: an NPC has no need of a description of their own face, and the Narrator
// must never be handed the player's secrets or speech samples.
//
// Read and written on its own, never as part of Character. See 008_character_card.sql.
type Card struct {
	Appearance    string `json:"appearance"`
	Manner        string `json:"manner"`
	Background    string `json:"background"`
	Beliefs       string `json:"beliefs"`
	Fears         string `json:"fears"`
	Relationships string `json:"relationships"`
	Secrets       string `json:"secrets"`
	Speech        string `json:"speech"`
}

// cardColumns is the SELECT list, in the same order as fields().
const cardColumns = `appearance, manner, background, beliefs, fears, relationships, secrets, speech`

// Fields returns pointers to every field in column order, so reading and writing cannot
// disagree about which text belongs where — and so a caller can walk the eight without
// repeating their names a third time.
func (c *Card) Fields() []*string {
	return []*string{
		&c.Appearance, &c.Manner, &c.Background, &c.Beliefs,
		&c.Fears, &c.Relationships, &c.Secrets, &c.Speech,
	}
}

// Empty reports whether anything has been written at all.
func (c Card) Empty() bool {
	for _, f := range (&c).Fields() {
		if strings.TrimSpace(*f) != "" {
			return false
		}
	}
	return true
}

// Card loads one character's card. A character with nothing written reads as an empty card
// rather than an error — every character has one, most of them blank.
func (s *Store) Card(ctx context.Context, characterID string) (Card, error) {
	var c Card
	dest := make([]any, 0, 8)
	for _, f := range (&c).Fields() {
		dest = append(dest, f)
	}
	err := s.db.QueryRowContext(ctx,
		`SELECT `+cardColumns+` FROM characters WHERE id = ?`, characterID).Scan(dest...)
	if isNoRows(err) {
		return Card{}, ErrNotFound
	}
	if err != nil {
		return Card{}, fmt.Errorf("loading card: %w", err)
	}
	return c, nil
}

// SetCard saves one character's card, trimming each field to MaxCardField.
func (s *Store) SetCard(ctx context.Context, characterID string, c Card) error {
	args := make([]any, 0, 9)
	for _, f := range (&c).Fields() {
		args = append(args, TrimField(*f))
	}
	args = append(args, characterID)

	res, err := s.db.ExecContext(ctx,
		`UPDATE characters SET
		   appearance = ?, manner = ?, background = ?, beliefs = ?,
		   fears = ?, relationships = ?, secrets = ?, speech = ?
		 WHERE id = ?`, args...)
	if err != nil {
		return fmt.Errorf("saving card: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TrimField trims whitespace and cuts to MaxCardField runes.
func TrimField(s string) string { return trimRunes(s, MaxCardField) }

// TrimNotes trims whitespace and cuts to MaxNotes runes.
func TrimNotes(s string) string { return trimRunes(s, MaxNotes) }

// trimRunes cuts to n runes, not bytes: cutting a UTF-8 sequence in half produces a
// replacement character in the middle of a Spanish word, which then reaches a prompt and a
// screen.
func trimRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}

// MaxNotes caps the freeform notes a character was written from, in runes.
//
// Four thousand is roughly 1000-1300 tokens by memory.Estimate, which is the composer's entire
// input and comfortably more than anyone writes about one person. Bounded for the reason the
// card fields are: text the model will never see is worse than no text, because the author
// believes it is working.
const MaxNotes = 4000

// Notes returns the freeform description a character was composed from.
//
// Deliberately NOT part of Card. Card.Empty() is what stops a blank card being sent to the
// reader, and notes on the Card would make an unwritten card look written; (*Card).Fields() is
// walked by the prompt renderer, so notes on the Card would reach a prompt during play. They
// are read by the composer, on one button press, and by nothing else. See 017.
func (s *Store) Notes(ctx context.Context, characterID string) (string, error) {
	var notes string
	err := s.db.QueryRowContext(ctx,
		`SELECT notes FROM characters WHERE id = ?`, characterID).Scan(&notes)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("loading notes: %w", err)
	}
	return notes, nil
}

// SetNotes saves them, trimmed to MaxNotes.
func (s *Store) SetNotes(ctx context.Context, characterID, notes string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE characters SET notes = ? WHERE id = ?`, TrimNotes(notes), characterID)
	if err != nil {
		return fmt.Errorf("saving notes: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
