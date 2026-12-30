package app

import (
	"context"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// StageInventingPlaces is the stage shown while places are made from an idea.
const StageInventingPlaces = "inventingplaces"

// inventedGap is the clear space between a map's places and rooms added beside them.
const inventedGap = 180

// InventRequest asks for places from the user's own words.
type InventRequest struct {
	// ParentID is the place whose map they go on, "" for the world's own.
	ParentID string `json:"parentId"`
	// Fill lays out the inside of ParentID; otherwise a new place is made on its map.
	Fill bool   `json:"fill"`
	Idea string `json:"idea"`
	// Size is prompt.SizeOne, SizeSmall, SizeMedium or SizeLarge.
	Size string `json:"size"`
}

// InventedRoom is a room to review, and where its map draws it.
type InventedRoom struct {
	prompt.MadeRoom
	X float64 `json:"x"`
	Y float64 `json:"y"`
	// Skip leaves the room out: what it led to is reached from what led to it.
	Skip bool `json:"skip"`
}

// Invented is what was made, to be reviewed and handed back to AddInventedPlaces.
type Invented struct {
	ParentID string `json:"parentId"`
	Fill     bool   `json:"fill"`
	// Name, About and Indoors are the new place's; empty when an existing one is filled.
	Name    string         `json:"name"`
	About   string         `json:"about"`
	Indoors bool           `json:"indoors"`
	Rooms   []InventedRoom `json:"rooms"`
	// NearID, when set, is a place on the same map with a way to the new one, taking NearMinutes.
	NearID      string `json:"nearId"`
	NearMinutes int    `json:"nearMinutes"`
}

// InventedAdded is the map with them on it, and the new or filled place.
type InventedAdded struct {
	View    MapView `json:"view"`
	PlaceID string  `json:"placeId"`
}

// InventPlaces makes one place, or a small map, from an idea, to fit the world. Nothing is stored.
func (s *ChatService) InventPlaces(ctx context.Context, worldID string, req InventRequest) (Invented, error) {
	req.Idea = strings.TrimSpace(req.Idea)
	if !prompt.ValidSize(req.Size) || (req.Fill && (req.ParentID == "" || req.Size == prompt.SizeOne)) || (!req.Fill && req.Idea == "") {
		return Invented{}, apperr.New(apperr.CodeInvalidInput, "nothing to make places from")
	}
	var out Invented
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		w, err := s.st.World(ctx, worldID)
		if err != nil {
			return codedStorageErr(err)
		}
		locs, err := s.st.Locations(ctx, worldID)
		if err != nil {
			return codedStorageErr(err)
		}
		in := prompt.MakePlacesInput{WorldName: w.Name, WorldDescription: w.Description, WorldRules: w.Rules,
			Idea: clipRunes(req.Idea, 1500), Size: req.Size, Fill: req.Fill}
		found := req.ParentID == ""
		for _, l := range locs {
			if l.ID == req.ParentID {
				in.Holder, in.HolderAbout, found = l.Name, l.Description, true
			}
			if l.ParentID == req.ParentID {
				in.Taken = append(in.Taken, l.Name)
			}
		}
		if !found {
			return apperr.New(apperr.CodeNotFound, "location not in world")
		}
		if len(in.Taken) > maxListedPlaces {
			in.Taken = in.Taken[:maxListedPlaces]
		}
		seed := strings.Join(nonBlank(in.Idea, in.Holder, in.HolderAbout), "\n")
		lr := s.loreBlocks(ctx, worldID, []store.Message{{Role: store.RoleNarrator, Content: seed}}, s.lazyEmbed(ctx, seed), "")
		in.Lore = clipRunes(strings.TrimSpace(strings.Join(nonBlank(lr.before, lr.after), "\n\n")), conceiveLoreRunes)
		if info, _ := s.settings.serverInfo(ctx); !info.Kobold {
			in.Shape = true
		}

		s.queue.stage(worldID, StageInventingPlaces)
		msgs, grammar := prompt.BuildMakePlaces(in)
		t := 0.9
		res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.MakePlaces, Messages: msgs,
			MaxTokens: prompt.MakePlacesMaxTokens(req.Size), Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar})
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil {
			return err
		}
		made, err := prompt.ParseMakePlaces(res.Text, in)
		s.capture(capture.Record{Purpose: capture.MakePlaces, WorldID: worldID, MsgIdx: -1, Messages: msgs, Grammar: grammar},
			in, res.Text, made, err)
		if err != nil {
			return apperr.New(apperr.CodeLLMBadResponse, "%v", err)
		}
		out = Invented{ParentID: req.ParentID, Fill: req.Fill, Name: made.Name, About: made.About, Indoors: made.Indoors,
			Rooms: laidOut(made.Rooms), NearMinutes: prompt.DefaultNewPlaceMinutes}
		return nil
	})
	return out, err
}

// laidOut draws a made map: each room one step further from the way in than what leads to it,
// then settled as Tidy settles a map.
func laidOut(rooms []prompt.MadeRoom) []InventedRoom {
	nodes := make([]world.LayoutNode, len(rooms))
	var edges []world.LayoutEdge
	depth, inRow := make([]int, len(rooms)), map[int]int{}
	for i, r := range rooms {
		for _, f := range r.From {
			if depth[i] == 0 || depth[f]+1 < depth[i] {
				depth[i] = depth[f] + 1
			}
			edges = append(edges, world.LayoutEdge{A: f, B: i, Minutes: r.Minutes})
		}
		d := depth[i]
		nodes[i] = world.LayoutNode{X: float64(140 + 170*d), Y: float64(120 + 130*inRow[d] + 40*(d%2)), Label: world.LabelWidth(r.Name)}
		inRow[d]++
	}
	out := make([]InventedRoom, len(rooms))
	for i, p := range world.Layout(nodes, edges) {
		out[i] = InventedRoom{MadeRoom: rooms[i], X: p.X, Y: p.Y}
	}
	return out
}

// keptRooms are the rooms not skipped, each reached from the kept rooms that lead to it past any
// skipped one, so leaving a room out never cuts off those beyond it.
func keptRooms(rooms []InventedRoom) []InventedRoom {
	at := make([]int, len(rooms)) // index among the kept, or -1
	leads := make([][]int, len(rooms))
	var out []InventedRoom
	for i, r := range rooms {
		var from []int
		for _, f := range r.From {
			if f < 0 || f >= i {
				continue // only earlier rooms lead anywhere
			}
			reach := leads[f]
			if at[f] >= 0 {
				reach = []int{at[f]}
			}
			for _, k := range reach {
				if !slices.Contains(from, k) {
					from = append(from, k)
				}
			}
		}
		at[i], leads[i] = -1, from
		if r.Skip {
			continue
		}
		if len(from) == 0 && len(out) > 0 {
			from = []int{0} // the way in was skipped: the first room kept is it now
		}
		at[i] = len(out)
		r.From = from
		out = append(out, r)
	}
	return out
}

// AddInventedPlaces stores what the user reviewed: the new place on its map, the rooms on the
// map inside it, and their ways, all or nothing. Only the first room leads out. Rooms added to a
// map that has places go beside them; nothing there moves. UndoMapImport takes it all back.
func (s *ChatService) AddInventedPlaces(ctx context.Context, worldID string, in Invented) (InventedAdded, error) {
	if err := s.queue.clear(); err != nil {
		return InventedAdded{}, err
	}
	if _, err := s.st.World(ctx, worldID); err != nil {
		return InventedAdded{}, codedStorageErr(err)
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return InventedAdded{}, codedStorageErr(err)
	}
	onMap := func(id, parent string) bool {
		return slices.ContainsFunc(locs, func(l store.Location) bool { return l.ID == id && (parent == "*" || l.ParentID == parent) })
	}
	rooms := keptRooms(in.Rooms)
	if (in.ParentID != "" && !onMap(in.ParentID, "*")) || (in.NearID != "" && !onMap(in.NearID, in.ParentID)) {
		return InventedAdded{}, apperr.New(apperr.CodeNotFound, "location not in world")
	}
	if in.Fill && (in.ParentID == "" || len(rooms) == 0) {
		return InventedAdded{}, apperr.New(apperr.CodeInvalidInput, "no rooms to add")
	}
	// Two places of one name on one map could not be told apart by any prompt.
	names := map[string]bool{}
	fresh := func(name string) bool {
		k := strings.ToLower(strings.Join(strings.Fields(name), " "))
		had := names[k]
		names[k] = true
		return k != "" && !had
	}
	for _, l := range locs {
		if l.ParentID == in.ParentID {
			fresh(l.Name)
		}
	}
	if !in.Fill {
		if !fresh(in.Name) {
			return InventedAdded{}, apperr.New(apperr.CodeInvalidInput, "name taken")
		}
		clear(names)
	}
	for _, r := range rooms {
		if !fresh(r.Name) {
			return InventedAdded{}, apperr.New(apperr.CodeInvalidInput, "name taken")
		}
	}

	var undo mapImportUndo
	holder := in.ParentID
	err = s.st.Atomic(ctx, func(tx *store.Store) error {
		connect := func(a, b string, minutes int) error {
			undo.Connections = append(undo.Connections, [2]string{a, b})
			return tx.Connect(ctx, worldID, a, b, max(minutes, 0))
		}
		create := func(parent, name, about string, indoors bool, at world.Point) (string, error) {
			l, err := tx.CreateLocationIn(ctx, worldID, parent, clipRunes(strings.Join(strings.Fields(name), " "), 60), about, at.X, at.Y, "", "")
			if err != nil {
				return "", err
			}
			undo.Created = append(undo.Created, l.ID)
			if indoors {
				err = tx.SetIndoors(ctx, l.ID, true)
			}
			return l.ID, err
		}
		var dx float64
		if in.Fill {
			dx = besideMap(pointsOn(locs, in.ParentID), rooms)
		} else {
			var near []world.Point
			if p := drawnOn(locs, in.ParentID, in.NearID); p != nil && in.NearID != "" {
				near = []world.Point{*p}
			}
			id, err := create(in.ParentID, in.Name, in.About, in.Indoors, world.Place("", near, nil, pointsOn(locs, in.ParentID), in.Name))
			if err != nil {
				return err
			}
			if in.NearID != "" {
				err = connect(id, in.NearID, in.NearMinutes)
			} else if in.ParentID != "" {
				err = connect(id, in.ParentID, wayInMinutes)
			}
			if err != nil {
				return err
			}
			holder = id
		}
		ids := make([]string, len(rooms))
		for i, r := range rooms {
			var err error
			if ids[i], err = create(holder, r.Name, r.About, r.Indoors, world.Point{X: r.X + dx, Y: r.Y}); err != nil {
				return err
			}
			if err := tx.SetSpots(ctx, ids[i], cleanSpots(r.Spots)); err != nil {
				return err
			}
			if i == 0 {
				if err := connect(ids[0], holder, wayInMinutes); err != nil {
					return err
				}
			}
			for _, f := range r.From {
				if err := connect(ids[f], ids[i], r.Minutes); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return InventedAdded{}, codedStorageErr(err)
	}
	saveMapUndo(ctx, s.st, worldID, undo)
	s.queue.report(EventMap, MapUpdated{WorldID: worldID})
	v, err := NewMapService(s.st, s.queue).View(ctx, worldID)
	return InventedAdded{View: v, PlaceID: holder}, err
}

// besideMap is how far right to move new rooms so that they clear what the map already shows.
func besideMap(there []world.Point, rooms []InventedRoom) float64 {
	if len(there) == 0 || len(rooms) == 0 {
		return 0
	}
	right := slices.MaxFunc(there, func(a, b world.Point) int { return int(a.X - b.X) }).X
	left := slices.MinFunc(rooms, func(a, b InventedRoom) int { return int(a.X - b.X) }).X
	return max(right+inventedGap-left, 0)
}
