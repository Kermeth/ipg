package store

import (
	"context"
	"fmt"
	"strings"
)

// Characters from lorebooks: what the people pass learned about each entry, and the link
// between a character and the entry they were made from.

// Values of lore_entries.person.
const (
	PersonUnread    = ""
	PersonYes       = "yes"
	PersonNo        = "no"
	PersonDismissed = "dismissed"
)

// PersonEntry is a lore entry known to describe one person who could be in a scene.
type PersonEntry struct {
	ID         string   `json:"id"`
	LorebookID string   `json:"lorebookId"`
	Title      string   `json:"title"`
	Keys       []string `json:"keys"`
	Content    string   `json:"content"`
	// Name is what the pass calls them, from the entry's title or keys; Place is where the
	// entry says they are found, in its own words ("" when it does not say).
	Name  string `json:"name"`
	Place string `json:"place"`
	// Status is lore_entries.person ('' unread, yes, no, dismissed).
	Status string `json:"status"`
}

// UnreadPeople lists entries of a world's enabled books that the people pass has not read,
// leaving out those the place pass knows are places.
func (s *Store) UnreadPeople(ctx context.Context, worldID string, limit int) ([]LoreEntry, error) {
	return s.loreQueryLimit(ctx,
		`SELECT e.id, e.lorebook_id, e.title, e.keys, e.secondary_keys, e.logic, e.content, e.constant, e.enabled,
		     e.position, e.sort_order, e.case_sensitive, e.whole_words, e.semantic, e.place, e.place_name
		 FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 WHERE b.world_id = ? AND b.enabled = 1 AND e.enabled = 1 AND e.person = '' AND e.place != 'yes'
		 ORDER BY e.sort_order, e.rowid LIMIT ?`,
		worldID, limit)
}

// SetPersonInfo records what the people pass learned about an entry: whether it is a person
// (yes or no), their name and where they are found.
func (s *Store) SetPersonInfo(ctx context.Context, entryID string, isPerson bool, name, place string) error {
	v := PersonNo
	if isPerson {
		v = PersonYes
	} else {
		name, place = "", ""
	}
	return s.affectOne(ctx, "recording person",
		`UPDATE lore_entries SET person = ?, person_name = ?, person_place = ? WHERE id = ?`,
		v, strings.TrimSpace(name), strings.TrimSpace(place), entryID)
}

// DismissPerson stops a lore person from being offered. Editing the entry does not bring
// them back.
func (s *Store) DismissPerson(ctx context.Context, entryID string) error {
	return s.affectOne(ctx, "dismissing person",
		`UPDATE lore_entries SET person = 'dismissed' WHERE id = ? AND person = 'yes'`, entryID)
}

// PersonEntries lists the entries of a world's enabled books known to be people, whether a
// character holds them or not.
func (s *Store) PersonEntries(ctx context.Context, worldID string) ([]PersonEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.lorebook_id, e.title, e.keys, e.content, e.person_name, e.person_place, e.person
		 FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 WHERE b.world_id = ? AND b.enabled = 1 AND e.enabled = 1 AND e.person = 'yes'
		 ORDER BY b.name COLLATE NOCASE, e.sort_order, e.rowid`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing lore people: %w", err)
	}
	defer rows.Close()
	out := []PersonEntry{}
	for rows.Next() {
		var p PersonEntry
		var keys string
		if err := rows.Scan(&p.ID, &p.LorebookID, &p.Title, &keys, &p.Content, &p.Name, &p.Place, &p.Status); err != nil {
			return nil, err
		}
		p.Keys = parseList(keys)
		out = append(out, p)
	}
	return out, rows.Err()
}

// PersonEntry reads one entry as a person, whatever the people pass made of it (the user may
// make a character of any entry), with the world its book belongs to.
func (s *Store) PersonEntry(ctx context.Context, entryID string) (PersonEntry, string, error) {
	var p PersonEntry
	var keys, worldID string
	err := s.db.QueryRowContext(ctx,
		`SELECT e.id, e.lorebook_id, e.title, e.keys, e.content, e.person_name, e.person_place, e.person, b.world_id
		 FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 WHERE e.id = ?`, entryID).
		Scan(&p.ID, &p.LorebookID, &p.Title, &keys, &p.Content, &p.Name, &p.Place, &p.Status, &worldID)
	if isNoRows(err) {
		return PersonEntry{}, "", ErrNotFound
	}
	if err != nil {
		return PersonEntry{}, "", fmt.Errorf("reading lore person: %w", err)
	}
	p.Keys = parseList(keys)
	return p, worldID, nil
}

// SetCharacterLore links a character to the lore entry they were made from ("" unlinks).
func (s *Store) SetCharacterLore(ctx context.Context, characterID, entryID string) error {
	return s.affectOne(ctx, "linking character to lore",
		`UPDATE characters SET lore_entry_id = ? WHERE id = ?`, entryID, characterID)
}

// CharacterLore maps each character of a world linked to a lore entry to that entry.
func (s *Store) CharacterLore(ctx context.Context, worldID string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, lore_entry_id FROM characters WHERE world_id = ? AND lore_entry_id != ''`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing character lore: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, entry string
		if err := rows.Scan(&id, &entry); err != nil {
			return nil, err
		}
		out[id] = entry
	}
	return out, rows.Err()
}

// LoreUnread counts a world's enabled entries the place pass has not read, and those the
// people pass has not read (an entry known to be a place is never read for people).
func (s *Store) LoreUnread(ctx context.Context, worldID string) (places, people int, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(e.place = ''), 0), COALESCE(SUM(e.person = '' AND e.place != 'yes'), 0)
		 FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 WHERE b.world_id = ? AND b.enabled = 1 AND e.enabled = 1`, worldID).Scan(&places, &people)
	return
}
