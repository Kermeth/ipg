package app

import (
	"context"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/store"
)

// who is in the room, and how the cast is looked up by name or id.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

// presentIn approximates who is in the room.
//
// Presence is APPROXIMATED, because the schema has no presence: store.NPCs returns the whole
// campaign cast and nothing anywhere records who is in the room — the scene opening papers
// over the same hole with "may still be nearby, if it makes sense that they are". Whoever has
// spoken in this scene is certainly here; failing that, whoever this scene's prose has NAMED
// is very probably here. Both are better than handing the Narrator thirty strangers, and both
// are replaced by a real presence model when places land.
//
// Best-effort throughout: this is enrichment, and a storage hiccup must cost pressure rather
// than the turn.
func (s *SessionService) presentIn(
	ctx context.Context, campaignID, sceneID string, turns []store.Turn, limit int,
) []store.Character {
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil || len(npcs) == 0 {
		return nil
	}
	// Best-effort like everything else on this path: a storage hiccup reading the absences
	// costs the correction for one turn, and must not cost the turn.
	absent, _ := s.st.AbsentIn(ctx, sceneID)
	return presentAmong(npcs, turns, absent, limit)
}

// presentAmong is the pure half of presentIn: who, out of this cast, this scene has been
// about.
//
// Separated out because the referee needs the same answer inside resolveCheck, which has
// already loaded the cast — and because two definitions of "who is in the room" is how the
// rail, the pressure block and the target list start disagreeing with each other.
//
// `absent` is the player's own correction (store.SetAbsent), and it beats the scan: the
// transcript goes on naming somebody for the rest of the scene after they have walked out of
// it, which is the one failure of this approximation that the person playing can see and the
// engine cannot.
func presentAmong(
	npcs []store.Character, turns []store.Turn, absent map[string]bool, limit int,
) []store.Character {
	// Newest first: the people the scene has been about most recently are the ones worth
	// spending prompt on.
	seen := map[string]bool{}
	present := make([]store.Character, 0, limit)
	add := func(npc store.Character) {
		// The player's correction is applied INSIDE the scan rather than over the result, so
		// somebody who has been sent out does not occupy one of the `limit` places and push
		// out somebody who is actually here.
		if seen[npc.ID] || absent[npc.ID] || len(present) >= limit {
			return
		}
		seen[npc.ID] = true
		present = append(present, npc)
	}
	for i := len(turns) - 1; i >= 0 && len(present) < limit; i-- {
		t := turns[i]
		if t.Role == store.RoleNPC && t.Speaker != "" {
			if npc, ok := findByName(npcs, t.Speaker); ok {
				add(npc)
			}
		}
		// Prepared ONCE per turn and asked once per character. agents.Mentions lowercases the
		// passage and converts it to runes on every call, and this loop asks it |cast| times
		// about the same text — and runs twice a turn, for the rail and for the prompt.
		hay := agents.NewHaystack(t.Content)
		for _, npc := range npcs {
			if hay.Mentions(npc.Name) {
				add(npc)
			}
		}
	}

	return present
}

// npcsOf is store.NPCs with the error folded into an empty cast.
//
// Every caller here is best-effort enrichment: a cast that fails to load costs the pressure
// block and the target list for one turn, and must never cost the turn itself.
func npcsOf(ctx context.Context, st *store.Store, campaignID string) []store.Character {
	npcs, err := st.NPCs(ctx, campaignID)
	if err != nil {
		return nil
	}
	return npcs
}

// offstage reports whether a name belongs to somebody the cast already holds who is NOT in
// this scene.
//
// It is the one thing standing between a MENTION and a summons. The player recounting how
// they lifted a map off a guard three scenes ago names a real character, and both the router
// and the referee will happily answer with that name — at which point walkOn finds the
// existing row by name and hands it back, and a guard who is two districts away is suddenly
// in the room taking a swing. The walk-on path exists to bring somebody INTO being, not to
// bring somebody BACK: a name nobody holds is a person the Narrator just introduced, and a
// name the cast holds but the scene does not is somebody who is elsewhere.
//
// Deliberately keyed on presence rather than on tense. A model reading "the guard I stole the
// map from" may or may not decide that is an attempt; whether that guard is standing here is
// a question Go can answer without asking anybody.
func offstage(npcs, present []store.Character, name string) bool {
	if name == "" {
		return false
	}
	known := false
	for _, npc := range npcs {
		if agents.SameName(npc.Name, name) {
			known = true
			break
		}
	}
	if !known {
		return false
	}
	for _, npc := range present {
		if agents.SameName(npc.Name, name) {
			return false
		}
	}
	return true
}

// SetPresence corrects who the engine believes is in the current scene.
//
// Presence is APPROXIMATED — there is no presence model, and `presentAmong` reads the scene's
// own turns for it — and the approximation has one failure the player can see and the engine
// cannot: the transcript goes on naming somebody for the rest of the scene after they have
// walked out of it. So they stay in the rail, they go on pressing the Narrator with what they
// want, and the router and the referee go on being allowed to reach them.
//
// This is not a fictional event and no system turn is written for it, unlike PlaceService.
// Travel. That line would have to say "X leaves" in the campaign's narrative language, and Go
// writes no narrative prose anywhere in this app — it is the reason the chronicler's
// disposition reason is left alone. The player is correcting what the engine believes about
// the room; if they want the story to say she left, they type it.
//
// Scoped to the scene, so a new one starts from the transcript again, and REVERSIBLE, which
// is why store.ClearAbsent deletes the row rather than flagging it: a control that looks like
// an undo and is not is worse than no control.
func (s *SessionService) SetPresence(ctx context.Context, campaignID, entityID string, here bool) error {
	// Refused rather than queued, exactly as EditTurn is: a turn in flight is building its
	// prompt from this list, and moving somebody out of the room underneath it would mean the
	// beat and the rail describing two different scenes.
	if s.queueFor(campaignID).Busy() {
		return apperr.New(apperr.CodeBusy, "a turn is in progress")
	}
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	// The player character is deliberately unreachable here, and not merely unlisted: they are
	// in every scene they are playing by definition, and a row saying otherwise would empty
	// the pressure block and take the actor out of their own skill checks.
	if _, ok := findByID(npcs, entityID); !ok {
		return apperr.New(apperr.CodeInvalidInput, "no such character in this scene's cast")
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}

	// Never `return codedStorageErr(x)` on a path where x can be nil: Wrap returns a typed
	// *apperr.Error, and a nil one boxed into an error interface is not nil.
	if here {
		if err := s.st.ClearAbsent(ctx, scene.ID, entityID); err != nil {
			return codedStorageErr(err)
		}
		return nil
	}
	// The campaign's counter rather than the scene's start, so the row records WHEN in the
	// scene they were sent out. One small read on a click, which is not a turn.
	at := scene.StartedTurn
	if c, err := s.st.Campaign(ctx, campaignID); err == nil {
		at = c.TurnCounter
	}
	if err := s.st.SetAbsent(ctx, scene.ID, entityID, at); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// findByID resolves a store id against the cast. Separate from findByName because ids are
// exact and names are not: matching a name forgives case and articles, and forgiving anything
// about an id would only mean matching the wrong character.
func findByID(npcs []store.Character, id string) (store.Character, bool) {
	if id == "" {
		return store.Character{}, false
	}
	for _, npc := range npcs {
		if npc.ID == id {
			return npc, true
		}
	}
	return store.Character{}, false
}

// findByName resolves the router's target to a character, matching case-insensitively
// because the model echoes the name as it appeared in the player's sentence.
func findByName(npcs []store.Character, name string) (store.Character, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return store.Character{}, false
	}
	for _, n := range npcs {
		if strings.EqualFold(strings.TrimSpace(n.Name), name) {
			return n, true
		}
	}
	return store.Character{}, false
}
