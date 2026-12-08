package app

import (
	"slices"
	"strings"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// promptGarments are someone's garments as the prompt package works with them: the stored
// list, or, when nothing has been tracked piece by piece yet (a card's outfit, an older world),
// the outfit phrase split into garments. Garments that are off or open carry the list's scene.
func promptGarments(st store.CharacterState) []prompt.Garment {
	if len(st.Garments) == 0 {
		if strings.TrimSpace(st.Outfit) == "" {
			return []prompt.Garment{}
		}
		return prompt.SplitOutfit(st.Outfit)
	}
	out := make([]prompt.Garment, 0, len(st.Garments))
	for _, g := range st.Garments {
		pg := prompt.Garment{Item: g.Item, State: g.State, Where: g.Where}
		if g.State != prompt.GarmentWorn {
			pg.Scene = st.GarmentsScene
		}
		out = append(out, pg)
	}
	return out
}

// visibleGarments are the garments that show in a scene: what came off elsewhere is gone, and
// what was left open elsewhere is done up again.
func visibleGarments(st store.CharacterState, sceneID string) []prompt.Garment {
	return prompt.VisibleGarments(promptGarments(st), sceneID)
}

// visibleOutfit is the outfit phrase as it shows in a scene. The stored phrase is kept unless a
// garment left open in another scene reads as worn here, so an untouched phrase (one never
// split into garments, or written in this scene) is never respelt.
func visibleOutfit(st store.CharacterState, sceneID string) string {
	if st.GarmentsScene == sceneID || !slices.ContainsFunc(st.Garments, func(g store.Garment) bool {
		return g.State == prompt.GarmentOpen
	}) {
		return st.Outfit
	}
	return prompt.OutfitPhrase(visibleGarments(st, sceneID))
}

// withGarments sets a state's garments, written in sceneID, and the outfit phrase they make.
func withGarments(st store.CharacterState, gs []prompt.Garment, sceneID string) store.CharacterState {
	st.Garments = make([]store.Garment, 0, len(gs))
	for _, g := range gs {
		sg := store.Garment{Item: g.Item, State: g.State}
		if g.State == prompt.GarmentOff {
			sg.Where = g.Where
		}
		st.Garments = append(st.Garments, sg)
	}
	st.GarmentsScene = sceneID
	st.Outfit = prompt.OutfitPhrase(gs)
	return st
}

// storeGarmentsOf is the screen's form of garments.
func storeGarmentsOf(gs []prompt.Garment) []store.Garment {
	out := make([]store.Garment, 0, len(gs))
	for _, g := range gs {
		out = append(out, store.Garment{Item: g.Item, State: g.State, Where: g.Where})
	}
	return out
}

// cleanGarments reads garments edited by hand: a name, a known state, a where only for one
// that is off, each garment once, at most MaxGarments.
func cleanGarments(in []store.Garment) []prompt.Garment {
	clip := func(v string, n int) string {
		v = strings.Join(strings.Fields(v), " ")
		if r := []rune(v); len(r) > n {
			v = string(r[:n])
		}
		return v
	}
	var out []prompt.Garment
	seen := map[string]bool{}
	for _, g := range in {
		item, state := clip(g.Item, prompt.MaxGarmentItem), prompt.GarmentState(g.State)
		if item == "" || state == "" || seen[strings.ToLower(item)] {
			continue
		}
		seen[strings.ToLower(item)] = true
		pg := prompt.Garment{Item: item, State: state}
		if state == prompt.GarmentOff {
			pg.Where = clip(g.Where, prompt.MaxGarmentWhere)
		}
		out = append(out, pg)
		if len(out) == prompt.MaxGarments {
			break
		}
	}
	return out
}
