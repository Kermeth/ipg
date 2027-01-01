package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A world archive is every row that belongs to one world, table by table, read and written
// generically from the live schema: a column added by a later migration is carried along with
// no change here, an archive from an older version imports with defaults for what it lacks,
// and columns this version does not know are skipped. Ids are all replaced on import, so the
// same archive can be imported any number of times.
//
// Left out on purpose: embeddings (they belong to a model and are rebuilt in the background),
// tracker undo history (its snapshots hold ids inside JSON that cannot be remapped safely),
// and everything app-wide (presets, settings).

// ArchiveFormat names the file format.
const ArchiveFormat = "ipg-world"

// ArchiveVersion is bumped when the archive's own shape changes (not the schema's).
const ArchiveVersion = 1

// ErrNotAnArchive means the data is not a world archive.
var ErrNotAnArchive = errors.New("not a world archive")

// Archive is a world export.
type Archive struct {
	Format     string                      `json:"format"`
	Version    int                         `json:"version"`
	Schema     int                         `json:"schema"`
	ExportedAt int64                       `json:"exportedAt"`
	Tables     map[string][]map[string]any `json:"tables"`
}

// archiveTable says how one table belongs to a world and which of its columns are ids.
type archiveTable struct {
	name string
	// where selects the world's rows, with the world id as its only argument.
	where string
	// own is the table's id column, given a fresh id with prefix on import ("" for none).
	own    string
	prefix string
	// refs maps id columns to the table whose ids they hold.
	refs map[string]string
	// nullRefs are reference columns that become NULL, not "", when what they point at is gone.
	nullRefs map[string]bool
}

// archiveTables is the world's tables in an order that satisfies every foreign key on insert.
var archiveTables = []archiveTable{
	{name: "worlds", where: "id = ?", own: "id", prefix: prefixWorld,
		refs: map[string]string{"meanwhile_scene": "scenes"}},
	{name: "locations", where: "world_id = ?", own: "id", prefix: prefixLocation,
		refs:     map[string]string{"world_id": "worlds", "parent_id": "locations", "lore_entry_id": "lore_entries", "origin_msg": "messages"},
		nullRefs: map[string]bool{"parent_id": true}},
	{name: "connections", where: "world_id = ?",
		refs: map[string]string{"world_id": "worlds", "a": "locations", "b": "locations"}},
	{name: "characters", where: "world_id = ?", own: "id", prefix: prefixCharacter,
		refs:     map[string]string{"world_id": "worlds", "location_id": "locations", "lore_entry_id": "lore_entries"},
		nullRefs: map[string]bool{"location_id": true}},
	{name: "character_expressions", where: "character_id IN (SELECT id FROM characters WHERE world_id = ?)",
		refs: map[string]string{"character_id": "characters"}},
	{name: "character_state", where: "character_id IN (SELECT id FROM characters WHERE world_id = ?)",
		refs: map[string]string{"character_id": "characters", "position_scene": "scenes", "garments_scene": "scenes"}},
	{name: "scenes", where: "world_id = ?", own: "id", prefix: prefixScene,
		refs:     map[string]string{"world_id": "worlds", "location_id": "locations"},
		nullRefs: map[string]bool{"location_id": true}},
	{name: "scene_presence", where: "scene_id IN (SELECT id FROM scenes WHERE world_id = ?)",
		refs: map[string]string{"scene_id": "scenes", "character_id": "characters"}},
	{name: "arc_passes", where: "world_id = ?", own: "id", prefix: prefixArcPass,
		refs: map[string]string{"world_id": "worlds", "scene_id": "scenes"}},
	{name: "messages", where: "world_id = ?", own: "id", prefix: prefixMessage,
		refs:     map[string]string{"world_id": "worlds", "scene_id": "scenes", "speaker_id": "characters"},
		nullRefs: map[string]bool{"speaker_id": true}},
	{name: "memory_windows", where: "world_id = ?", own: "id", prefix: prefixWindow,
		refs: map[string]string{"world_id": "worlds", "scene_id": "scenes"}},
	{name: "events", where: "world_id = ?", own: "id", prefix: prefixEvent,
		refs: map[string]string{"world_id": "worlds", "window_id": "memory_windows", "scene_id": "scenes",
			"location_id": "locations", "arc_pass": "arc_passes"},
		nullRefs: map[string]bool{"window_id": true, "arc_pass": true}},
	{name: "event_witnesses", where: "event_id IN (SELECT id FROM events WHERE world_id = ?)",
		refs: map[string]string{"event_id": "events", "character_id": "characters"}},
	{name: "arc_rolls", where: "pass_id IN (SELECT id FROM arc_passes WHERE world_id = ?)",
		refs: map[string]string{"pass_id": "arc_passes", "character_id": "characters"}},
	{name: "character_arc", where: "world_id = ?", own: "id", prefix: prefixArc,
		refs: map[string]string{"world_id": "worlds", "character_id": "characters", "about_id": "characters",
			"pass_id": "arc_passes", "replaced_by": "arc_passes"},
		nullRefs: map[string]bool{"about_id": true, "pass_id": true, "replaced_by": true}},
	{name: "arc_causes", where: "arc_id IN (SELECT id FROM character_arc WHERE world_id = ?)",
		refs: map[string]string{"arc_id": "character_arc", "event_id": "events"}},
	{name: "memory_suggestions", where: "world_id = ?", own: "id", prefix: prefixSuggestion,
		refs: map[string]string{"world_id": "worlds", "message_id": "messages", "location_id": "locations"}},
	{name: "suggestion_scenes", where: "suggestion_id IN (SELECT id FROM memory_suggestions WHERE world_id = ?)",
		refs: map[string]string{"suggestion_id": "memory_suggestions", "scene_id": "scenes"}},
	{name: "pending_rolls", where: "world_id = ?",
		refs: map[string]string{"world_id": "worlds", "message_id": "messages", "speaker_id": "characters"}},
	{name: "lorebooks", where: "world_id = ?", own: "id", prefix: prefixLorebook,
		refs: map[string]string{"world_id": "worlds"}},
	{name: "lore_entries", where: "lorebook_id IN (SELECT id FROM lorebooks WHERE world_id = ?)", own: "id", prefix: prefixLoreEntry,
		refs: map[string]string{"lorebook_id": "lorebooks"}},
	{name: "threads", where: "world_id = ?", own: "id", prefix: prefixThread,
		refs:     map[string]string{"world_id": "worlds", "location_id": "locations"},
		nullRefs: map[string]bool{"location_id": true}},
}

// ExportWorld reads every row of a world into an archive.
func (s *Store) ExportWorld(ctx context.Context, worldID string) (Archive, error) {
	if _, err := s.World(ctx, worldID); err != nil {
		return Archive{}, err
	}
	a := Archive{Format: ArchiveFormat, Version: ArchiveVersion, ExportedAt: time.Now().Unix(), Tables: map[string][]map[string]any{}}
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&a.Schema)
	for _, t := range archiveTables {
		rows, err := s.db.QueryContext(ctx, `SELECT * FROM `+t.name+` WHERE `+t.where, worldID)
		if err != nil {
			return Archive{}, fmt.Errorf("exporting %s: %w", t.name, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return Archive{}, err
		}
		list := []map[string]any{}
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return Archive{}, err
			}
			row := map[string]any{}
			for i, c := range cols {
				row[c] = vals[i] // []byte becomes base64 in JSON
			}
			list = append(list, row)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return Archive{}, err
		}
		a.Tables[t.name] = list
	}
	return a, nil
}

// MarshalArchive writes an archive as indented JSON.
func MarshalArchive(a Archive) ([]byte, error) {
	return json.MarshalIndent(a, "", " ")
}

// ParseArchive reads an archive, keeping numbers exact (a world seed does not fit a float).
func ParseArchive(data []byte) (Archive, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var a Archive
	if err := dec.Decode(&a); err != nil || a.Format != ArchiveFormat || len(a.Tables["worlds"]) != 1 {
		return Archive{}, ErrNotAnArchive
	}
	if a.Version > ArchiveVersion {
		return Archive{}, fmt.Errorf("%w: made by a newer version of the app", ErrNotAnArchive)
	}
	return a, nil
}

// ImportWorld writes an archive as a new world with fresh ids, in one transaction, and returns
// the new world's id. A name already in use gets " (imported)" added.
func (s *Store) ImportWorld(ctx context.Context, a Archive) (string, error) {
	// Fresh ids for every row that has one, before anything is written: references run in
	// every direction (a location names a lore entry, a world names a scene).
	ids := map[string]map[string]string{}
	for _, t := range archiveTables {
		if t.own == "" {
			continue
		}
		ids[t.name] = map[string]string{}
		for _, row := range a.Tables[t.name] {
			old := text(row[t.own])
			if old == "" {
				continue
			}
			nid, err := newID(t.prefix)
			if err != nil {
				return "", err
			}
			ids[t.name][old] = nid
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	// A place may be written before the one it lies inside; every reference is checked at the
	// commit instead. The setting ends with the transaction.
	if _, err := tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
		return "", err
	}

	var worldID string
	for _, t := range archiveTables {
		cols, err := tableColumns(ctx, tx, t.name)
		if err != nil {
			return "", err
		}
		for _, row := range a.Tables[t.name] {
			names := make([]string, 0, len(row))
			vals := make([]any, 0, len(row))
			for col, v := range row {
				typ, ok := cols[col]
				if !ok {
					continue // a column this version does not have
				}
				switch {
				case col == t.own:
					v = ids[t.name][text(v)]
				case t.refs[col] != "":
					v = remap(ids[t.refs[col]], v, t.nullRefs[col])
				}
				v = fromJSON(v, typ)
				names = append(names, col)
				vals = append(vals, v)
			}
			if t.name == "connections" {
				// Stored with a < b; fresh ids may come out the other way round.
				ai, bi := -1, -1
				for i, n := range names {
					switch n {
					case "a":
						ai = i
					case "b":
						bi = i
					}
				}
				if ai >= 0 && bi >= 0 && text(vals[ai]) > text(vals[bi]) {
					vals[ai], vals[bi] = vals[bi], vals[ai]
				}
			}
			if t.name == "worlds" {
				worldID = ids["worlds"][text(row["id"])]
				for i, n := range names {
					if n == "name" {
						vals[i] = s.freeWorldName(ctx, tx, text(vals[i]))
					}
				}
			}
			q := `INSERT INTO ` + t.name + ` (` + strings.Join(names, ", ") + `) VALUES (` +
				strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ") + `)`
			if _, err := tx.ExecContext(ctx, q, vals...); err != nil {
				return "", fmt.Errorf("importing %s: %w", t.name, err)
			}
		}
	}
	// The keyword index is derived from the events, so it is rebuilt rather than carried.
	rows, err := tx.QueryContext(ctx, `SELECT id, text, keywords, characters FROM events WHERE world_id = ?`, worldID)
	if err != nil {
		return "", err
	}
	type ev struct{ id, text, keys, chars string }
	var evs []ev
	for rows.Next() {
		var e ev
		if err := rows.Scan(&e.id, &e.text, &e.keys, &e.chars); err != nil {
			rows.Close()
			return "", err
		}
		evs = append(evs, e)
	}
	rows.Close()
	for _, e := range evs {
		words := append(parseList(e.keys), parseList(e.chars)...)
		if _, err := tx.ExecContext(ctx, `INSERT INTO events_fts (event_id, text, keywords) VALUES (?, ?, ?)`,
			e.id, e.text, strings.Join(words, " ")); err != nil {
			return "", fmt.Errorf("indexing events: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE worlds SET updated_at = ? WHERE id = ?`, time.Now().Unix(), worldID); err != nil {
		return "", err
	}
	return worldID, tx.Commit()
}

// tableColumns maps a table's columns to their declared types.
func tableColumns(ctx context.Context, tx *sql.Tx, table string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name, type FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			return nil, err
		}
		out[name] = strings.ToUpper(typ)
	}
	return out, rows.Err()
}

// freeWorldName returns name, or name with " (imported)" (and a number) when it is taken.
func (s *Store) freeWorldName(ctx context.Context, tx *sql.Tx, name string) string {
	taken := func(n string) bool {
		var c int
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM worlds WHERE name = ?`, n).Scan(&c)
		return c > 0
	}
	if !taken(name) {
		return name
	}
	for i := 1; ; i++ {
		n := name + " (imported)"
		if i > 1 {
			n = fmt.Sprintf("%s (imported %d)", name, i)
		}
		if !taken(n) {
			return n
		}
	}
}

// remap swaps an old id for its new one. An empty reference stays empty; one to a row the
// archive does not hold becomes NULL or "" so it cannot point at something else.
func remap(m map[string]string, v any, null bool) any {
	old := text(v)
	if v == nil || old == "" {
		return v
	}
	if nid, ok := m[old]; ok {
		return nid
	}
	if null {
		return nil
	}
	return ""
}

// fromJSON turns a decoded JSON value back into what the column holds: exact integers from
// json.Number, and bytes from the base64 a BLOB was written as.
func fromJSON(v any, typ string) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil {
			return f
		}
		return string(x)
	case string:
		if typ == "BLOB" {
			if b, err := base64.StdEncoding.DecodeString(x); err == nil {
				return b
			}
		}
		return x
	case []byte:
		if typ != "BLOB" {
			return string(x)
		}
	}
	return v
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case json.Number:
		return string(x)
	}
	return fmt.Sprint(v)
}
