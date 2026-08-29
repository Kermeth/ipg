package app

import (
	"context"
	"fmt"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/kobold"
	"ipg/internal/store"
)

// following the prose when it walks the player somewhere else.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

// MaxDestinations is how many places one beat may be asked about.
//
// A prompt budget, like MaxPressures: four names and the paragraph itself is a short question,
// and a beat that names five places is one where the wrong answer is likeliest anyway. The
// scan takes them in the campaign's own order rather than ranking them, because there is no
// honest ranking — a place mentioned once at the end is exactly as likely to be where they
// ended up as one mentioned three times in the middle.
const MaxDestinations = 4

// followPlace moves the scene when the beat that was just written moved the player.
//
// Two gates, and the first is free. placesNamedIn is a Go scan of the finished prose, so the
// model is asked nothing at all on the great majority of beats — the ones that name nowhere
// but where the player already is. Only when another place is named does the wayfinder run,
// and only to answer the question the scan cannot: whether it was gone to or merely mentioned.
//
// Best-effort and deliberately silent, like applyMoveCost above it. The beat has been written,
// streamed and stored; failing the turn now, over the question of which room it happened in,
// would be the worst possible moment to raise an error.
//
// No system turn is written, unlike PlaceService.Travel. Travel writes one because a click
// leaves no trace in the transcript and the Narrator would otherwise never learn of it; here
// the paragraph the player just read IS the record, and a bare "The Cellar." underneath it
// says the same thing again in a worse voice.
//
// A place the story has invented but the map has never held is not reachable from here, on
// purpose: the chronicler already proposes places at scene end, and they land in the review as
// ephemeral rows a player accepts. Creating one mid-turn would put a room nobody has agreed to
// under every roll made in it.
func (s *SessionService) followPlace(
	ctx context.Context, client *kobold.Client, campaignID string,
	pc store.Character, scene store.Scene, here store.Place, said, beat string,
) {
	places, err := s.st.Places(ctx, campaignID)
	if err != nil || len(places) == 0 {
		return
	}
	// Both texts, because either one naming a place is reason enough to ask. The player's line
	// is the half that survives a Narrator writing "the basement" for the Salt Cellar, and it
	// is free: it is already in hand, and it does not decide anything by itself.
	named := placesNamedIn(said+"\n"+beat, places, here.ID, MaxDestinations)
	if len(named) == 0 {
		return
	}

	candidates := make([]agents.Destination, 0, len(named))
	for i := range named {
		candidates = append(candidates, agents.Destination{
			Handle: fmt.Sprintf("p%d", i+1), Name: named[i].Name,
			Description: firstWords(named[i].Description, MaxPlaceWords),
		})
	}

	s.stage(campaignID, StageMoving)
	handle, err := agents.NewWayfinder(client).Where(ctx, agents.WayfinderInput{
		CharacterName: pc.Name, Here: here.Name, Candidates: candidates,
		Said: said, Beat: beat,
	})
	if err != nil || handle == "" {
		return
	}
	for i, c := range candidates {
		if c.Handle != handle {
			continue
		}
		// The scene is repointed and nothing else. A scene is not ended by walking out of a
		// room: EndScene chronicles, expires, prunes and opens the next one, which is a
		// transition the player asks for.
		_ = s.st.SetScenePlace(ctx, campaignID, scene.ID, named[i].ID)
		return
	}
}

// MinPlaceWord is how long a single word of a place's name must be to stand in for the whole
// of it.
//
// Five, and the number is doing real work at both ends. Prose does not repeat proper nouns:
// asked to go down into the Salt Cellar, a real Narrator wrote a beat about "the weeping stone
// walls of the cellar" and never used the name again, so a scan matching only whole names
// found nothing and the scene stayed in the taproom — the exact defect this whole path exists
// to fix, reintroduced by the gate in front of it. Four would admit `keep`, `gate`, `road`,
// `hall` and `well`, which are ordinary English words before they are places, and a campaign
// with a keep in it would pay a call on every beat that told somebody to keep quiet.
const MinPlaceWord = 5

// MaxPlaceWords is how much of a place's description the wayfinder is shown.
//
// A place's description is authored prose with no limit on it, and this prompt is otherwise a
// paragraph and a short list. The first line of a description is what says what the room IS,
// which is the whole of what this agent needs it for.
const MaxPlaceWords = 25

// firstWords trims to at most n words, without cutting a word in half.
func firstWords(text string, n int) string {
	words := strings.Fields(text)
	if len(words) <= n {
		return strings.Join(words, " ")
	}
	return strings.Join(words[:n], " ") + "…"
}

// placesNamedIn returns the places the beat names, minus the one it is already set in.
//
// agents.Mentions is what decides, which is the same function and the same boundary rule that
// decides who is in the room: a match has to be a whole word, so "the Deep Cellar" does not
// match "Cellar Nook", and articles and case are ignored, so prose that says "the drowned
// crow" finds a place recorded as "The Drowned Crow".
//
// Two passes, whole names before single words, because the cap is a prompt budget and a place
// the beat actually named is better evidence than one it half named.
//
// The gate is deliberately loose. A false positive costs one ~0.84s call whose answer is
// "still here" — measured 0 wrong in 20 on beats that only mention a place — while a false
// negative costs the entire feature on that beat, silently. This scan decides whether asking
// is worth a second; it decides nothing about the world.
func placesNamedIn(beat string, places []store.Place, hereID string, limit int) []store.Place {
	out := make([]store.Place, 0, limit)
	seen := map[string]bool{}
	add := func(pl store.Place) {
		if len(out) >= limit || seen[pl.ID] {
			return
		}
		seen[pl.ID] = true
		out = append(out, pl)
	}

	eligible := make([]store.Place, 0, len(places))
	for _, pl := range places {
		if pl.ID != hereID && pl.Name != "" {
			eligible = append(eligible, pl)
		}
	}
	// One preparation of the beat for both sweeps: whole names first, then single words, which
	// is why the loops are separate and why the passage would otherwise be converted once per
	// place and then once per word of every place.
	hay := agents.NewHaystack(beat)
	for _, pl := range eligible {
		if hay.Mentions(pl.Name) {
			add(pl)
		}
	}
	for _, pl := range eligible {
		for _, word := range strings.Fields(pl.Name) {
			if len([]rune(word)) >= MinPlaceWord && hay.Mentions(word) {
				add(pl)
				break
			}
		}
	}
	return out
}
