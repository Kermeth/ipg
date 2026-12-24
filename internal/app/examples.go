package app

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/lore"
	"ipg/internal/portrait"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Example worlds ship inside the app as readable specs (examples/<id>.json), with optional
// portraits beside them (examples/<id>/<file>), and are built on request with the same store
// calls a tidied card import makes: the cards in their tidied shape, what they wear and carry
// as tracked state, their past as memories only they hold, the map with its parts and ways,
// a lorebook and an unheard rumour. A spec, not an exported archive, so the text stays easy to
// edit and nothing drifts with the schema; a portrait that is missing is simply not set.

//go:embed examples
var examplesFS embed.FS

// ExampleWorld is a world that ships with the app, ready to add.
type ExampleWorld struct {
	ID string `json:"id"`
	// Language is the story's language, as a locale code ("es").
	Language string `json:"language"`
	Name     string `json:"name"`
	Blurb    string `json:"blurb"`
}

type exampleSpec struct {
	ID          string `json:"id"`
	Language    string `json:"language"`
	Name        string `json:"name"`
	Blurb       string `json:"blurb"`
	Description string `json:"description"`
	// Pictures is the example whose folder holds the pictures, when it is not this one's own:
	// the same world in another language shares them.
	Pictures string `json:"pictures"`
	// Opening is the wish the Begin panel offers for the first scene: where, when and with
	// whom, never naming the player, whose character is their own. StartHour is the hour the
	// story starts at (the app's default is 8), so the clock agrees with it.
	Opening   string `json:"opening"`
	StartHour int    `json:"startHour"`
	// MapImage is a picture under the map (examples/<id>/<file>), laid from the origin at one
	// unit per pixel as MapService.SetMapBackground does, so places are given in its pixels.
	// A missing file leaves the map bare.
	MapImage string `json:"mapImage"`
	Lore     struct {
		Name    string `json:"name"`
		Entries []struct {
			Title    string   `json:"title"`
			Keys     []string `json:"keys"`
			Content  string   `json:"content"`
			Constant bool     `json:"constant"`
			// NotAPlace marks an entry the place pass would take for a place the spec
			// already draws under another name: read for "Durnhal y los enanos", it grew a
			// "Durnhal" beside "Ruinas de Durnhal". Linking it to the place instead would hide
			// it while the scene is there, and it tells of more than the place.
			NotAPlace bool `json:"notAPlace"`
		} `json:"entries"`
	} `json:"lore"`
	Places []struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		X           float64  `json:"x"`
		Y           float64  `json:"y"`
		Indoors     bool     `json:"indoors"`
		Spots       []string `json:"spots"`
	} `json:"places"`
	Ways []struct {
		From    string `json:"from"`
		To      string `json:"to"`
		Minutes int    `json:"minutes"`
	} `json:"ways"`
	Characters []exampleCharacter `json:"characters"`
	Rumour     *struct {
		Text  string `json:"text"`
		Place string `json:"place"`
	} `json:"rumour"`
}

type exampleCharacter struct {
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Personality string        `json:"personality"`
	Core        string        `json:"core"`
	Strengths   []string      `json:"strengths"`
	Weaknesses  []string      `json:"weaknesses"`
	Examples    []string      `json:"examples"`
	Bonds       []store.Bond  `json:"bonds"`
	Appearance  string        `json:"appearance"`
	OutfitTags  string        `json:"outfitTags"`
	Outfit      string        `json:"outfit"`
	Inventory   []string      `json:"inventory"`
	Place       string        `json:"place"`
	Portrait    string        `json:"portrait"`
	Past        []prompt.Past `json:"past"`
}

// picture is the path of one of the spec's pictures.
func (sp exampleSpec) picture(file string) string {
	dir := sp.Pictures
	if dir == "" {
		dir = sp.ID
	}
	return path.Join("examples", dir, file)
}

// exampleSpecs reads every spec that ships, by name.
func exampleSpecs() ([]exampleSpec, error) {
	files, err := fs.Glob(examplesFS, "examples/*.json")
	if err != nil {
		return nil, err
	}
	var out []exampleSpec
	for _, f := range files {
		raw, err := examplesFS.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var sp exampleSpec
		if err := json.Unmarshal(raw, &sp); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Examples lists the worlds that ship with the app.
func (s *WorldService) Examples() ([]ExampleWorld, error) {
	specs, err := exampleSpecs()
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, err)
	}
	out := make([]ExampleWorld, len(specs))
	for i, sp := range specs {
		out[i] = ExampleWorld{ID: sp.ID, Language: sp.Language, Name: sp.Name, Blurb: sp.Blurb}
	}
	return out, nil
}

// AddExample builds a shipped world as a new world of the user's, and returns it. Adding it
// twice makes two worlds. A failure part way removes what was built.
func (s *WorldService) AddExample(ctx context.Context, id string) (store.World, error) {
	specs, err := exampleSpecs()
	if err != nil {
		return store.World{}, apperr.Wrap(apperr.CodeInternal, err)
	}
	for _, sp := range specs {
		if sp.ID != id {
			continue
		}
		w, err := buildExample(ctx, s.st, sp)
		if err != nil {
			if w.ID != "" {
				_ = s.st.DeleteWorld(context.WithoutCancel(ctx), w.ID)
			}
			return store.World{}, codedStorageErr(err)
		}
		return s.Get(ctx, w.ID)
	}
	return store.World{}, apperr.New(apperr.CodeNotFound, "no example %q", id)
}

// buildExample writes a spec into the store. It returns the world as soon as it exists, so a
// caller can remove it after a later failure.
func buildExample(ctx context.Context, st *store.Store, sp exampleSpec) (store.World, error) {
	w, err := st.CreateWorld(ctx, sp.Name, sp.Description)
	if err != nil {
		return store.World{}, err
	}
	if sp.StartHour > 0 {
		if err := st.SetClock(ctx, w.ID, sp.StartHour*60, ""); err != nil {
			return w, err
		}
	}
	if sp.Opening != "" {
		if err := st.SetSetting(ctx, openingHintKey(w.ID), sp.Opening); err != nil {
			return w, err
		}
	}
	if len(sp.Lore.Entries) > 0 {
		b, err := st.CreateLorebook(ctx, defaultBook(w.ID, sp.Lore.Name))
		if err != nil {
			return w, err
		}
		for i, e := range sp.Lore.Entries {
			saved, err := st.SaveLoreEntry(ctx, store.LoreEntry{
				LorebookID: b.ID, Title: e.Title, Keys: e.Keys, Content: e.Content, Constant: e.Constant,
				Enabled: true, WholeWords: true, Logic: lore.AndAny, Position: lore.Before, Order: 100 + i,
			})
			if err != nil {
				return w, err
			}
			if e.NotAPlace {
				if err := st.SetPlaceInfo(ctx, saved.ID, store.PlaceInfo{}); err != nil {
					return w, err
				}
			}
		}
	}
	if err := setExampleMap(ctx, st, w.ID, sp); err != nil {
		return w, err
	}
	places := map[string]string{}
	for _, p := range sp.Places {
		l, err := st.CreateLocation(ctx, w.ID, p.Name, p.Description, p.X, p.Y)
		if err != nil {
			return w, err
		}
		places[p.Name] = l.ID
		if len(p.Spots) > 0 {
			if err := st.SetSpots(ctx, l.ID, p.Spots); err != nil {
				return w, err
			}
		}
		if p.Indoors {
			if err := st.SetIndoors(ctx, l.ID, true); err != nil {
				return w, err
			}
		}
	}
	placeOf := func(name string) (string, error) {
		if id, ok := places[name]; ok {
			return id, nil
		}
		return "", fmt.Errorf("example %s: no place %q", sp.ID, name)
	}
	for _, way := range sp.Ways {
		a, err := placeOf(way.From)
		if err != nil {
			return w, err
		}
		b, err := placeOf(way.To)
		if err != nil {
			return w, err
		}
		if err := st.Connect(ctx, w.ID, a, b, way.Minutes); err != nil {
			return w, err
		}
	}
	for _, ec := range sp.Characters {
		if err := buildExampleCharacter(ctx, st, w.ID, sp, ec, placeOf); err != nil {
			return w, err
		}
	}
	if r := sp.Rumour; r != nil && strings.TrimSpace(r.Text) != "" {
		t := store.Thread{WorldID: w.ID, Text: r.Text, Status: store.ThreadSeed, Origin: store.ThreadFromSeed}
		if r.Place != "" {
			if t.LocationID, err = placeOf(r.Place); err != nil {
				return w, err
			}
		}
		if _, err := st.AddThread(ctx, t); err != nil {
			return w, err
		}
	}
	return w, nil
}

// setExampleMap lays the spec's map picture under the map, as SetMapBackground does.
func setExampleMap(ctx context.Context, st *store.Store, worldID string, sp exampleSpec) error {
	if sp.MapImage == "" {
		return nil
	}
	raw, err := examplesFS.ReadFile(sp.picture(sp.MapImage))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	img, err := portrait.DecodeMap(raw)
	if err != nil {
		return fmt.Errorf("example map %s: %w", sp.MapImage, err)
	}
	data, _, _, err := portrait.NormalizeMapImage(img)
	if err != nil {
		return fmt.Errorf("example map %s: %w", sp.MapImage, err)
	}
	b := img.Bounds()
	_, err = st.SetMapImage(ctx, worldID, portrait.MIME, data, 0, 0, float64(b.Dx()), float64(b.Dy()))
	return err
}

func buildExampleCharacter(ctx context.Context, st *store.Store, worldID string, sp exampleSpec, ec exampleCharacter,
	placeOf func(string) (string, error)) error {
	c, err := st.CreateCharacter(ctx, worldID, store.CharacterFields{
		Name: ec.Name, Description: ec.Description, Personality: ec.Personality, Core: ec.Core,
		MesExample: prompt.ExampleBlock(ec.Examples), Strengths: ec.Strengths, Weaknesses: ec.Weaknesses,
		Bonds: ec.Bonds,
	}, "")
	if err != nil {
		return err
	}
	if ec.Appearance != "" {
		if err := st.SetCharacterAppearance(ctx, c.ID, ec.Appearance); err != nil {
			return err
		}
	}
	if ec.OutfitTags != "" {
		if err := st.SetCharacterOutfit(ctx, c.ID, ec.OutfitTags, ec.Outfit); err != nil {
			return err
		}
	}
	if ec.Outfit != "" || len(ec.Inventory) > 0 {
		if err := st.SetState(ctx, store.CharacterState{CharacterID: c.ID, Outfit: ec.Outfit, Inventory: ec.Inventory}); err != nil {
			return err
		}
	}
	for _, p := range ec.Past {
		if _, err := st.AddEvent(ctx, worldID, store.NewEvent{
			Kind: "other", Importance: p.Importance, Text: p.Text, Characters: []string{ec.Name},
			Persist: true, Origin: store.OriginCard, Witnesses: []string{c.ID},
		}); err != nil {
			return err
		}
	}
	if ec.Place != "" {
		loc, err := placeOf(ec.Place)
		if err != nil {
			return err
		}
		if err := st.SetCharacterLocation(ctx, c.ID, loc); err != nil {
			return err
		}
	}
	if ec.Portrait == "" {
		return nil
	}
	raw, err := examplesFS.ReadFile(sp.picture(ec.Portrait))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	small, err := portrait.Normalize(raw)
	if err != nil {
		return fmt.Errorf("example portrait %s: %w", ec.Portrait, err)
	}
	if err := keepStageImage(ctx, st, c.ID, raw); err != nil {
		return err
	}
	_, err = st.SetPortrait(ctx, c.ID, portrait.MIME, small)
	return err
}
