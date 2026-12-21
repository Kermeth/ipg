package app

import (
	"slices"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// The editor submits a whole row. Record only what the player changed, so
// correcting an item doesn't also confirm a model-generated mood or outfit.
func editedFrom(old, next store.CharacterState, sceneID string, from int) store.StateEdits {
	e := old.EditedFrom
	if !slices.Equal(old.Inventory, next.Inventory) {
		e.Inventory = from
	}
	if !slices.Equal(storeGarmentsOf(visibleGarments(old, sceneID)), storeGarmentsOf(visibleGarments(next, sceneID))) {
		e.Outfit = from
	}
	if old.Position != next.Position || old.Spot != next.Spot || old.PositionIdx != next.PositionIdx || old.PositionScene != next.PositionScene {
		e.Position = from
	}
	if old.Mood != next.Mood {
		e.Mood = from
	}
	if old.Relation != next.Relation {
		e.Relation = from
	}
	if old.Closeness != next.Closeness {
		e.Closeness = from
	}
	return e
}

func editedSpots(states map[string]store.CharacterState, sceneID string, through int) []string {
	var out []string
	for _, st := range states {
		if st.EditedFrom.Position > through && st.PositionScene == sceneID && st.Spot != "" {
			out = append(out, st.Spot)
		}
	}
	slices.Sort(out)
	return out
}

// A tracker pass must fall on one side of an edit. A cut in a gap of
// deleted or hidden messages still separates the two surviving lines.
func editBoundary(states map[string]store.CharacterState, threads []store.Thread, start, end int) int {
	cut := end + 1
	check := func(at int) {
		if at > start && at < cut {
			cut = at
		}
	}
	for _, st := range states {
		e := st.EditedFrom
		check(e.Inventory)
		check(e.Outfit)
		check(e.Position)
		check(e.Mood)
		check(e.Relation)
		check(e.Closeness)
	}
	for _, t := range threads {
		check(t.EditedFrom)
	}
	return cut
}

// For undo, take later hand edits from the current row. When composing an
// earlier tracking request use empty fields instead to avoid showing future
// facts. Both operations use the same message counter as the transcript.
func keepEdits(dst, src store.CharacterState, e store.StateEdits, through int) store.CharacterState {
	if e.Inventory > through {
		dst.Inventory = src.Inventory
	}
	if e.Outfit > through {
		dst.Outfit, dst.Garments, dst.GarmentsScene = src.Outfit, src.Garments, src.GarmentsScene
	}
	if e.Position > through {
		dst.Position, dst.PositionScene, dst.PositionIdx, dst.Spot = src.Position, src.PositionScene, src.PositionIdx, src.Spot
	}
	if e.Mood > through {
		dst.Mood = src.Mood
	}
	if e.Relation > through {
		dst.Relation = src.Relation
	}
	if e.Closeness > through {
		dst.Closeness = src.Closeness
	}
	return dst
}

// Filter the parsed delta too. The activity panel and the undo record
// describe only changes the pass was allowed to make.
func respectEdits(changes []prompt.CharDelta, byName map[string]store.Character, states map[string]store.CharacterState, through int) []prompt.CharDelta {
	out := changes[:0]
	for _, d := range changes {
		e := states[byName[d.Name].ID].EditedFrom
		if e.Inventory > through {
			d.Gained, d.Lost = nil, nil
		}
		if e.Outfit > through {
			d.Outfit, d.Clothes = nil, nil
		}
		if e.Position > through {
			d.Position, d.Spot = nil, nil
		}
		if e.Mood > through {
			d.Mood = nil
		}
		if e.Relation > through {
			d.Relation = nil
		}
		if e.Closeness > through {
			d.Closeness = 0
		}
		if !d.Empty() {
			out = append(out, d)
		}
	}
	return out
}
