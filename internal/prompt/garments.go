package prompt

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Garments are what someone wears, piece by piece, so the story keeps track of a shirt left
// open or boots by the door: a one-phrase outfit rewritten whole could not say that. The
// tracker pass reports changes to single garments and Go keeps the rest.

// Garment states.
const (
	GarmentWorn = "worn"
	GarmentOpen = "open" // on, but undone, pushed aside or pulled down
	GarmentOff  = "off"
)

// Garment is one piece of clothing. Scene stamps an "off" or "open" garment with the scene it
// changed in: it shows so only there, so a shirt on the floor is forgotten and an open one is
// done up again once the story moves on.
type Garment struct {
	Item  string `json:"item"`
	State string `json:"state"`
	Where string `json:"where,omitempty"`
	Scene string `json:"scene,omitempty"`
}

// Limits on garments.
const (
	MaxGarments     = 14
	MaxGarmentItem  = 50
	MaxGarmentWhere = 40
	// MaxClothesPerPass caps how many garments one pass may change.
	MaxClothesPerPass = 10
)

// GarmentState reads a state the way a model may write it, or "" when it is none of them.
func GarmentState(s string) string {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(s), ".!\"'")) {
	case "worn", "on", "wearing", "put on", "dressed", "puesto", "puesta", "llevado", "llevada":
		return GarmentWorn
	case "open", "opened", "undone", "unbuttoned", "unlaced", "unzipped", "loosened", "pushed aside",
		"pulled down", "pulled up", "pulled aside", "half off", "askew", "hiked up", "slipping",
		"abierto", "abierta", "desabrochado", "desabrochada", "bajado", "bajada", "subido", "subida", "apartado", "apartada":
		return GarmentOpen
	case "off", "removed", "taken off", "took off", "discarded", "dropped", "shed", "stripped", "unworn",
		"quitado", "quitada", "fuera", "en el suelo":
		return GarmentOff
	}
	return ""
}

// Clothes is a pass's garment changes, decoded leniently: one entry of the wrong shape is
// skipped rather than losing the whole answer, and {"shirt": "off"} is read too.
type Clothes []Garment

// UnmarshalJSON never fails.
func (c *Clothes) UnmarshalJSON(b []byte) error {
	*c = nil
	var list []json.RawMessage
	if json.Unmarshal(b, &list) == nil {
		for _, raw := range list {
			var m map[string]any
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			*c = append(*c, Garment{
				Item:  firstString(m, "item", "name", "garment", "piece"),
				State: firstString(m, "state", "status"),
				Where: firstString(m, "where", "location", "place"),
			})
		}
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) == nil {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if s, ok := m[k].(string); ok {
				*c = append(*c, Garment{Item: k, State: s})
			}
		}
	}
	return nil
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok {
			return s
		}
	}
	return ""
}

// parseClothes cleans a pass's garment changes: a name, a known state, a short where for an
// "off" garment only, each garment once.
func parseClothes(in Clothes) []Garment {
	var out []Garment
	for _, g := range in {
		item := clip(&g.Item, MaxGarmentItem)
		state := GarmentState(g.State)
		// A placeholder copied from the answer's shape ("...") names nothing.
		if item == nil || state == "" || len(itemWords(*item)) == 0 || notAnItem(*item) {
			continue
		}
		ng := Garment{Item: *item, State: state}
		if state == GarmentOff {
			if w := clip(&g.Where, MaxGarmentWhere); w != nil {
				ng.Where = *w
			}
		}
		if garmentIndex(out, ng.Item) >= 0 {
			continue
		}
		out = append(out, ng)
		if len(out) == MaxClothesPerPass {
			break
		}
	}
	return out
}

// ApplyClothes applies a pass's changes to someone's garments: a known garment takes its new
// state, an unknown one is added (a garment that comes off was being worn all along). An
// "off" or "open" garment is stamped with scene. Garments are first read as they show in
// scene (VisibleGarments), and past MaxGarments the oldest "off" ones go first.
func ApplyClothes(cur, changes []Garment, scene string) []Garment {
	out := VisibleGarments(cur, scene)
	for _, ch := range changes {
		g := Garment{Item: ch.Item, State: ch.State}
		if g.State == GarmentOff {
			g.Where = ch.Where
		}
		if g.State != GarmentWorn {
			g.Scene = scene
		}
		if i := garmentIndex(out, ch.Item); i >= 0 {
			g.Item = out[i].Item // the list's own spelling
			out[i] = g
			continue
		}
		out = append(out, g)
	}
	for len(out) > MaxGarments {
		i := slices.IndexFunc(out, func(g Garment) bool { return g.State == GarmentOff })
		if i < 0 {
			i = 0
		}
		out = slices.Delete(out, i, i+1)
	}
	return out
}

// VisibleGarments is someone's garments as they show in scene: one that came off in another
// scene is gone, and one left open in another scene is worn again. Nothing is written: the
// stamps alone hide them, like positions.
func VisibleGarments(gs []Garment, scene string) []Garment {
	out := []Garment{}
	for _, g := range gs {
		if g.State != GarmentWorn && g.Scene != scene {
			if g.State == GarmentOff {
				continue
			}
			g = Garment{Item: g.Item, State: GarmentWorn}
		}
		out = append(out, g)
	}
	return out
}

// garmentIndex finds a garment by name: exactly, else when every word of one name is in the
// other ("shirt" is the "linen shirt", and so is "white linen shirt").
func garmentIndex(gs []Garment, name string) int {
	names := make([]string, len(gs))
	for i, g := range gs {
		names[i] = g.Item
	}
	if i := itemIndex(names, name); i >= 0 {
		return i
	}
	want := itemWords(name)
	for i, n := range names {
		have := itemWords(n)
		if len(have) > 0 && !slices.ContainsFunc(have, func(w string) bool { return !slices.Contains(want, w) }) {
			return i
		}
	}
	return -1
}

var outfitSplit = regexp.MustCompile(`\s*(?:[,;&]|\band\b|\by\b|\be\b)\s*`)

// SplitOutfit turns an outfit phrase into garments, all worn: "a linen shirt, a wool skirt
// and boots" is three. Used where only a phrase is known (a card's outfit, older worlds).
func SplitOutfit(phrase string) []Garment {
	out := []Garment{}
	for _, part := range outfitSplit.Split(strings.TrimSpace(phrase), -1) {
		part = strings.Trim(part, " .")
		if p := clip(&part, MaxGarmentItem); p != nil && garmentIndex(out, *p) < 0 {
			out = append(out, Garment{Item: *p, State: GarmentWorn})
		}
		if len(out) == MaxGarments {
			break
		}
	}
	return out
}

// OutfitPhrase is the outfit in one phrase, from what is still on: the short form image
// prompts and the screen use.
func OutfitPhrase(gs []Garment) string {
	var parts []string
	for _, g := range gs {
		switch g.State {
		case GarmentWorn:
			parts = append(parts, g.Item)
		case GarmentOpen:
			parts = append(parts, g.Item+" (open)")
		}
	}
	return strings.Join(parts, ", ")
}

// GarmentsInFlux says some garment is open or off: clothes are changing in this scene.
func GarmentsInFlux(gs []Garment) bool {
	return slices.ContainsFunc(gs, func(g Garment) bool { return g.State != GarmentWorn })
}

// clothesText is what someone wears, for a state line: what is on, what is open, and what
// came off here and where it is.
func clothesText(gs []Garment) string {
	var on, off []string
	for _, g := range gs {
		switch g.State {
		case GarmentWorn:
			on = append(on, g.Item)
		case GarmentOpen:
			on = append(on, g.Item+" (open)")
		case GarmentOff:
			if g.Where != "" {
				off = append(off, g.Item+" ("+g.Where+")")
			} else {
				off = append(off, g.Item)
			}
		}
	}
	var parts []string
	if len(on) > 0 {
		parts = append(parts, "wearing: "+strings.Join(on, ", "))
	} else if len(off) > 0 {
		parts = append(parts, "wearing: nothing")
	}
	if len(off) > 0 {
		parts = append(parts, "taken off: "+strings.Join(off, ", "))
	}
	return strings.Join(parts, "; ")
}

// Dress is what one person wears, for the story prompt.
type Dress struct {
	Name     string
	Garments []Garment
}

// DressHeader opens the block of what everyone wears, sent while clothes are changing.
const DressHeader = "[What everyone wears, as last tracked. If the newest lines changed it, the lines win:"

// DressLines are what people wear, for the depth-0 block; nil while nobody's clothes are
// changing (all worn), when the trackers block carries them as usual.
func DressLines(people []Dress) []Dress {
	if !slices.ContainsFunc(people, func(d Dress) bool { return GarmentsInFlux(d.Garments) }) {
		return nil
	}
	return people
}

func (in Input) dressBlock() string {
	var lines []string
	for _, d := range in.Dress {
		if t := clothesText(d.Garments); t != "" && d.Name != "" {
			lines = append(lines, "- "+d.Name+": "+t)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return DressHeader + "\n" + strings.Join(lines, "\n") + "]"
}
