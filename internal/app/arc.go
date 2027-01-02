package app

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/dice"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Character arcs (prompt/arc.go, store/arc.go): one background call per ended scene reads its
// events and the people in it, and writes how they grew beside their cards, which are never
// touched. Lasting changes and wants reach the character anchor, reflections are memory,
// opinions sit with the bonds, earned knacks and scars count in rolls. The player gets earned
// tags only, as offers the user accepts or declines.
//
// A pass goes stale with its scene's events, exactly like a summary: re-extraction, windows
// marked dirty and hand edits of the scene's events delete it (store), and the next run reads
// the scene again. Rows the user wrote or edited are theirs and nothing replaces them.

// arcsPerRun bounds the background: one scene per reply works off a backlog.
const arcsPerRun = 1

// StageGrowing is the stage shown while a scene is read for growth.
const StageGrowing = "growing"

// EventArc says a world's character arcs changed (an offer may be waiting).
const EventArc = "arc.updated"

// ArcUpdated is the payload of EventArc.
type ArcUpdated struct {
	WorldID string `json:"worldId"`
	// Offers is how many earned tags now wait for the player's answer.
	Offers int `json:"offers"`
}

// GrowthOptions say what the arc pass does. They are app-wide, like memory's.
type GrowthOptions struct {
	// On runs the arc pass after each ended scene (with memory's background mode).
	On       bool `json:"on"`
	Opinions bool `json:"opinions"`
	Tags     bool `json:"tags"`
	// PlayerTags offers the player earned tags too.
	PlayerTags bool `json:"playerTags"`
	Wants      bool `json:"wants"`
}

const growthOptionsKey = "growth.options"

func defaultGrowthOptions() GrowthOptions {
	return GrowthOptions{On: true, Opinions: true, Tags: true, PlayerTags: true, Wants: true}
}

func loadGrowthOptions(ctx context.Context, st *store.Store) GrowthOptions {
	o := defaultGrowthOptions()
	if raw, err := st.Setting(ctx, growthOptionsKey, ""); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &o)
	}
	return o
}

func saveGrowthOptions(ctx context.Context, st *store.Store, o GrowthOptions) error {
	raw, _ := json.Marshal(o)
	return st.SetSetting(ctx, growthOptionsKey, string(raw))
}

// arcSinceKey holds the message index after which ended scenes are read in the background:
// switching growth on for a long campaign does not queue a call for every old scene.
func arcSinceKey(worldID string) string { return "arc.since." + worldID }

// arcSince is the index after which a scene must end to be read, set on first use to just
// before the latest ended scene (so the scene that just ended is read). -1 reads everything.
func (s *ChatService) arcSince(ctx context.Context, worldID string, spans []store.SceneSpan) int {
	if raw, err := s.st.Setting(ctx, arcSinceKey(worldID), ""); err == nil && raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			return n
		}
	}
	since := -1
	if len(spans) > 1 {
		since = spans[len(spans)-2].ToIdx
	}
	_ = s.st.SetSetting(ctx, arcSinceKey(worldID), strconv.Itoa(since))
	return since
}

// arcNext reads the oldest ended scene that is ready (fully extracted, no dirty window) and
// has no pass yet. With all, it ignores arcSince (the Memory screen's backlog button). It
// reports whether it did anything.
func (s *ChatService) arcNext(ctx context.Context, worldID string, all bool) (bool, error) {
	spans, err := s.st.EndedScenes(ctx, worldID)
	if err != nil || len(spans) == 0 {
		return false, codedStorageErr(err)
	}
	since := -1
	if !all {
		since = s.arcSince(ctx, worldID, spans)
	}
	cursor, err := s.st.ExtractedIdx(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	windows, err := s.st.Windows(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	dirty := map[string]bool{}
	for _, w := range windows {
		dirty[w.SceneID] = dirty[w.SceneID] || w.Dirty
	}
	done, err := s.st.ArcPassScenes(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	for _, span := range spans {
		if done[span.ID] || span.ToIdx <= since || span.ToIdx > cursor || dirty[span.ID] {
			continue
		}
		return true, s.readArc(ctx, worldID, span)
	}
	return false, nil
}

// arcPlan is one scene's arc input with the ids behind its indexes.
type arcPlan struct {
	in     prompt.ArcInput
	span   store.SceneSpan
	events []store.Event       // in.Events, in order
	people []store.Character   // in.People, in order
	lines  [][]store.ArcRow    // per person, behind ArcPerson.Lines
	rolls  [][]store.ArcRoll   // per person, this scene
	state  map[string]arcState // live rows by character
}

// arcState is one character's live arc.
type arcState struct {
	changes  []store.ArcRow
	tags     []store.ArcRow // knacks and scars
	wants    []store.ArcRow // every live one; a goal written by hand can sit under a newer one
	opinions []store.ArcRow
	declined []store.ArcRow
	offers   []store.ArcRow
}

// want is the current goal, the newest of wants, or nil.
func (st arcState) want() *store.ArcRow {
	if len(st.wants) == 0 {
		return nil
	}
	return &st.wants[len(st.wants)-1]
}

// arcStates groups a world's rows by character.
func arcStates(rows []store.ArcRow) map[string]arcState {
	out := map[string]arcState{}
	for _, r := range rows {
		st := out[r.CharacterID]
		switch {
		case r.Status == store.ArcDeclined:
			st.declined = append(st.declined, r)
		case r.Status == store.ArcOffered && r.ReplacedBy == "":
			st.offers = append(st.offers, r)
		case !r.Live():
		case r.Kind == store.ArcChange:
			st.changes = append(st.changes, r)
		case r.Kind == store.ArcKnack || r.Kind == store.ArcScar:
			st.tags = append(st.tags, r)
		case r.Kind == store.ArcWant:
			st.wants = append(st.wants, r)
		case r.Kind == store.ArcOpinion:
			st.opinions = append(st.opinions, r)
		}
		out[r.CharacterID] = st
	}
	return out
}

// planArc gathers one scene: its chat events, who witnessed enough of them (at most
// prompt.MaxArcCast, most witnessed first), the player when they may earn a tag, their rolls.
func (s *ChatService) planArc(ctx context.Context, sc scene, span store.SceneSpan, opts GrowthOptions) (arcPlan, error) {
	worldID := sc.world.ID
	p := arcPlan{span: span}
	evs, err := s.st.Events(ctx, worldID)
	if err != nil {
		return p, codedStorageErr(err)
	}
	reflections := map[string][]string{}
	later := map[string]bool{}
	for _, e := range evs {
		if e.FromIdx > span.ToIdx {
			later[e.ID] = true
			continue
		}
		if e.SceneID == span.ID && e.Origin == store.OriginChat {
			p.events = append(p.events, e)
		}
		if e.Origin == store.OriginReflection && len(e.Witnesses) == 1 {
			reflections[e.Witnesses[0]] = append(reflections[e.Witnesses[0]], e.Text)
		}
	}
	rows, err := s.st.ArcRows(ctx, worldID)
	if err != nil {
		return p, codedStorageErr(err)
	}
	p.state = arcStates(rows)
	past, err := s.st.ArcRolls(ctx, worldID)
	if err != nil {
		return p, codedStorageErr(err)
	}
	msgs, err := s.st.MessagesBetween(ctx, worldID, span.FromIdx, span.ToIdx)
	if err != nil {
		return p, codedStorageErr(err)
	}
	sceneRolls := map[string][]store.ArcRoll{}
	for _, m := range msgs {
		for _, line := range strings.Split(m.Content, "\n") {
			who, action, band, ok := dice.ParseRollLine(line)
			if !ok {
				continue
			}
			for _, c := range sc.cast {
				if prompt.SameName(who, c.Name) {
					sceneRolls[c.ID] = append(sceneRolls[c.ID], store.ArcRoll{CharacterID: c.ID, Action: action, Band: band})
					break
				}
			}
		}
	}

	type cand struct {
		c   store.Character
		saw []int
	}
	var cands []cand
	var player *cand
	for _, c := range sc.cast {
		var saw []int
		for i, e := range p.events {
			if slices.Contains(e.Witnesses, c.ID) {
				saw = append(saw, i)
			}
		}
		switch {
		case c.IsPlayer:
			st := p.state[c.ID]
			if opts.Tags && opts.PlayerTags && len(saw) > 0 && (len(sceneRolls[c.ID]) > 0 || hasKind(st.tags, store.ArcScar)) {
				player = &cand{c, saw}
			}
		case len(saw) >= min(prompt.MinArcEvents, len(p.events)) && len(saw) > 0:
			cands = append(cands, cand{c, saw})
		}
	}
	slices.SortStableFunc(cands, func(a, b cand) int { return len(b.saw) - len(a.saw) })
	if len(cands) > prompt.MaxArcCast {
		cands = cands[:prompt.MaxArcCast]
	}
	if player != nil {
		cands = append(cands, *player)
	}
	// A short view can lose what was actually taken or damaged. To tell
	// restitution from a new favour, supply one earlier cause, but only
	// when everyone in this shared growth call witnessed it.
	sharedCause := func(r store.ArcRow) string {
		for i := len(evs) - 1; i >= 0; i-- {
			e := evs[i]
			if e.Origin != store.OriginChat || e.ToIdx >= span.FromIdx || !slices.Contains(r.Causes, e.ID) {
				continue
			}
			if !slices.ContainsFunc(cands, func(cd cand) bool { return !slices.Contains(e.Witnesses, cd.c.ID) }) {
				return clipText(expandUser(e.Text, sc.player.Name), prompt.MaxArcText)
			}
		}
		return ""
	}

	in := prompt.ArcInput{PlayerName: sc.player.Name, Opinions: opts.Opinions, Tags: opts.Tags, Wants: opts.Wants}
	if span.LocationID != "" {
		if l, err := s.st.Location(ctx, span.LocationID); err == nil {
			in.Place = l.Name
		}
	}
	for _, c := range sc.cast {
		if !c.IsPlayer {
			in.KnownPeople = append(in.KnownPeople, c.Name)
		}
	}
	for _, e := range p.events {
		in.Events = append(in.Events, prompt.ArcEvent{Text: expandUser(e.Text, sc.player.Name), Importance: e.Importance, Characters: e.Characters})
	}
	names := map[string]string{}
	for _, c := range sc.cast {
		names[c.ID] = c.Name
	}
	isLater := func(r store.ArcRow) bool {
		return slices.ContainsFunc(r.Causes, func(id string) bool { return later[id] })
	}
	for _, cd := range cands {
		c, st := cd.c, p.state[cd.c.ID]
		ex := func(t string) string {
			return strings.TrimSpace(prompt.Expand(t, prompt.Vars{"char": c.Name, "user": sc.player.Name}))
		}
		per := prompt.ArcPerson{Name: c.Name, Player: c.IsPlayer, Saw: cd.saw, CardTags: append(append([]string{}, c.Strengths...), c.Weaknesses...)}
		var lines []store.ArcRow
		if !c.IsPlayer {
			per.Core = prompt.CoreOf(toPromptChar(c), ex)
			for _, b := range c.Bonds {
				with := b.With
				if prompt.BondIsPlayer(with) {
					with = sc.player.Name
				}
				per.Bonds = append(per.Bonds, with+": "+ex(b.Bond))
			}
			for _, r := range st.changes {
				line := prompt.ArcLine{Kind: prompt.ArcKindChange, Pinned: true}
				if r.AboutID == "" || r.AboutID == sc.player.ID || r.AboutID == c.ID {
					line.Text = ex(r.Text)
					line.Pinned = r.Pinned || r.PassID == ""
					line.Toward = r.Toward(sc.player.ID)
					line.Basis = r.DecisionBasis
				}
				per.Lines = append(per.Lines, line)
				lines = append(lines, r)
			}
			// Reading a backlog or correcting an earlier scene must neither
			// reveal nor undo a later decision. Reserve its slot without
			// showing the text. Do the same for a different player character.
			view := per.PlayerView(sc.player.Name)
			for i, r := range st.changes {
				if isLater(r) {
					per.Lines[i] = prompt.ArcLine{Kind: prompt.ArcKindChange, Pinned: true, Toward: i == view}
				}
			}
			if view >= 0 && per.Lines[view].Basis == "breach" && !per.Lines[view].Pinned {
				per.PriorBreach = sharedCause(st.changes[view])
			}
			if want := st.want(); want != nil {
				per.WantFixed = want.Pinned || isLater(*want)
				if !isLater(*want) {
					per.Want = ex(want.Text)
				}
				if want.PassID == "" && !per.WantFixed {
					// A goal written by hand has no event to date it: only the latest ended
					// scene may end it, never one from before it was written.
					spans, err := s.st.EndedScenes(ctx, worldID)
					if err != nil {
						return p, codedStorageErr(err)
					}
					per.WantFixed = len(spans) == 0 || spans[len(spans)-1].ID != span.ID
				}
			}
			if rs := reflections[c.ID]; len(rs) > 0 {
				per.Reflections = rs[max(0, len(rs)-3):]
			}
			for _, o := range st.opinions {
				if n := names[o.AboutID]; n != "" {
					per.Opinions = append(per.Opinions, prompt.ArcOpinion{Of: n, Text: ex(o.Text), Closeness: o.Closeness})
				}
			}
		}
		for _, r := range st.tags {
			per.Lines = append(per.Lines, prompt.ArcLine{Kind: r.Kind, Text: r.Text, Pinned: r.Pinned})
			lines = append(lines, r)
		}
		for _, r := range append(append([]store.ArcRow{}, st.declined...), st.offers...) {
			per.Declined = append(per.Declined, r.Text)
		}
		for _, r := range sceneRolls[c.ID] {
			per.Rolls = append(per.Rolls, prompt.ArcRoll{Action: r.Action, Band: r.Band})
		}
		for _, r := range past {
			if r.CharacterID == c.ID {
				per.PastRolls = append(per.PastRolls, prompt.ArcRoll{Action: r.Action, Band: r.Band})
			}
		}
		in.People = append(in.People, per)
		p.people = append(p.people, c)
		p.lines = append(p.lines, lines)
		p.rolls = append(p.rolls, sceneRolls[c.ID])
	}
	p.in = in
	return p, nil
}

func hasKind(rows []store.ArcRow, kind string) bool {
	for _, r := range rows {
		if r.Kind == kind {
			return true
		}
	}
	return false
}

// expandUser writes the player's name for {{user}} (card events keep the macro).
func expandUser(s, player string) string {
	return prompt.Expand(s, prompt.Vars{"user": player})
}

// readArc makes the call for one scene and saves what it gives. A scene that reads nobody
// still gets an (empty) pass, so it is not looked at again.
func (s *ChatService) readArc(ctx context.Context, worldID string, span store.SceneSpan) error {
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return err
	}
	opts := loadGrowthOptions(ctx, s.st)
	p, err := s.planArc(ctx, sc, span, opts)
	if err != nil {
		return err
	}
	npcs := 0
	for _, c := range p.people {
		if !c.IsPlayer {
			npcs++
		}
	}
	w := store.ArcPassWrite{SceneID: span.ID}
	for _, rs := range p.rolls {
		w.Rolls = append(w.Rolls, rs...)
	}
	if len(p.people) == 0 || (npcs == 0 && !opts.Tags) {
		_, err := s.st.SaveArcPass(ctx, worldID, w)
		return codedStorageErr(err)
	}
	client := s.settings.llmClient()
	if client == nil {
		return apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	// Only KoboldCpp enforces the grammar; anywhere else the prompt must state the shape.
	if info, _ := s.settings.serverInfo(ctx); !info.Kobold {
		p.in.Shape = true
	}
	s.queue.stage(worldID, StageGrowing)
	msgs, grammar := prompt.BuildArc(p.in)
	t := 0.4
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Arc,
		Messages: msgs, MaxTokens: prompt.ArcMaxTokens(p.in), Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
	})
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return apperr.New(apperr.CodeLLMAborted, "arc stopped")
	}
	out := prompt.ParseArc(res.Text, p.in)
	s.capture(capture.Record{Purpose: capture.Arc, WorldID: worldID, MsgIdx: span.ToIdx, Messages: msgs, Grammar: grammar},
		p.in, res.Text, out, nil)
	noted(ctx, func(n *ActivityEntry) { n.Capture, n.MsgIdx = capture.Arc, span.ToIdx })

	offers, items, names := s.arcWrite(&w, p, out, sc)
	if _, err := s.st.SaveArcPass(ctx, worldID, w); err != nil {
		return codedStorageErr(err)
	}
	if len(w.Reflections) > 0 {
		s.mem.invalidate(worldID)
		s.queue.report(EventMemory, MemoryUpdated{WorldID: worldID})
	}
	if items > 0 || offers > 0 {
		s.queue.report(EventArc, ArcUpdated{WorldID: worldID, Offers: s.offerCount(ctx, worldID)})
		noted(ctx, func(n *ActivityEntry) {
			n.Code, n.N, n.M, n.Names, n.From, n.To = "grew", items, offers, names, span.FromIdx, span.ToIdx
		})
	}
	return nil
}

// arcWrite turns the parsed answer into rows of the pass. It returns how many offers and other
// items it wrote and the names of who grew.
func (s *ChatService) arcWrite(w *store.ArcPassWrite, p arcPlan, out prompt.ArcResult, sc scene) (offers, items int, names []string) {
	causes := func(idx []int) []string {
		var ids []string
		for _, i := range idx {
			ids = append(ids, p.events[i].ID)
		}
		return ids
	}
	oldestUnpinned := func(rows []store.ArcRow, gone []string) string {
		for _, r := range rows {
			if !r.Pinned && !slices.Contains(gone, r.ID) {
				return r.ID
			}
		}
		return ""
	}
	for _, o := range out.People {
		c := p.people[o.Person]
		st := p.state[c.ID]
		before := len(w.Rows) + len(w.Reflections) + len(w.Replaces)
		if r := o.Reflection; r != nil {
			e := store.NewEvent{
				SceneID: p.span.ID, LocationID: p.span.LocationID, Kind: "other", Importance: 6, Persist: true,
				Text: r.Text, Characters: []string{c.Name}, Witnesses: []string{c.ID}, FromIdx: p.span.ToIdx, ToIdx: p.span.FromIdx,
			}
			for _, i := range r.Events {
				ev := p.events[i]
				e.Importance = max(e.Importance, ev.Importance)
				e.FromIdx, e.ToIdx, e.Clock = min(e.FromIdx, ev.FromIdx), max(e.ToIdx, ev.ToIdx), ev.Clock
			}
			w.Reflections = append(w.Reflections, e)
		}
		// Reserve explicit replacements before making room. Otherwise a
		// first view at the cap could retire the line another change updates.
		per := p.in.People[o.Person]
		view := per.PlayerView(p.in.PlayerName)
		var expendable []store.ArcRow
		for i, old := range p.lines[o.Person] {
			if old.Kind == store.ArcChange && i != view && !per.Lines[i].Pinned && (o.Change == nil || i != o.Change.Replaces) {
				expendable = append(expendable, old)
			}
		}
		live := len(st.changes)
		// What a goal's ending did to them is a change of their own, about themselves.
		var ending *prompt.ArcChange
		if o.WantEnd != nil && o.WantEnd.Text != "" {
			ending = &prompt.ArcChange{ArcCited: o.WantEnd.ArcCited, Replaces: -1}
		}
		endNote := ""
		for _, ch := range []*prompt.ArcChange{o.Toward, ending, o.Change} {
			if ch == nil {
				continue
			}
			row := store.NewArcRow{CharacterID: c.ID, Kind: store.ArcChange, Text: ch.Text, Causes: causes(ch.Events)}
			if ch == o.Toward {
				row.AboutID = sc.player.ID
				row.DecisionBasis = ch.Basis
			}
			if ch == ending || (ch == o.Change && ch.Replaces >= 0 && p.lines[o.Person][ch.Replaces].AboutID == c.ID) {
				row.AboutID = c.ID // private, and still so when a later change updates it
			}
			switch {
			case ch.Replaces >= 0:
				w.Replaces = append(w.Replaces, p.lines[o.Person][ch.Replaces].ID)
			case live >= prompt.MaxArcLines:
				retire := oldestUnpinned(expendable, w.Replaces)
				if retire == "" {
					continue
				}
				w.Replaces = append(w.Replaces, retire)
			default:
				live++
			}
			w.Rows = append(w.Rows, row)
			if ch == ending {
				endNote = ch.Text
			}
		}
		for _, op := range o.Opinions {
			about := p.people[op.Of]
			w.Rows = append(w.Rows, store.NewArcRow{CharacterID: c.ID, Kind: store.ArcOpinion, AboutID: about.ID,
				Closeness: op.Closeness, Text: op.Text, Causes: causes(op.Events)})
			for _, old := range st.opinions {
				if old.AboutID == about.ID && old.PassID != "" {
					w.Replaces = append(w.Replaces, old.ID)
				}
			}
		}
		if tg := o.Tag; tg != nil {
			row := store.NewArcRow{CharacterID: c.ID, Kind: tg.Kind, Text: tg.Text, Causes: causes(tg.Events)}
			if tg.Roll >= 0 {
				r := p.rolls[o.Person][tg.Roll]
				row.Note = r.Action + ": " + dice.Label(r.Band)
			}
			switch {
			case c.IsPlayer:
				// The player's tags wait for the user; accepting applies them (and any heal).
				row.Status = store.ArcOffered
				w.Rows = append(w.Rows, row)
				offers++
			case tg.Kind == prompt.ArcKindHeal:
				w.Replaces = append(w.Replaces, p.lines[o.Person][tg.Heals].ID)
			default:
				w.Rows = append(w.Rows, row)
				if len(st.tags) >= prompt.MaxEarnedTags {
					if id := oldestUnpinned(st.tags, w.Replaces); id != "" {
						w.Replaces = append(w.Replaces, id)
					}
				}
			}
		}
		if end, want := o.WantEnd, st.want(); end != nil && want != nil {
			w.Rows = append(w.Rows, store.NewArcRow{CharacterID: c.ID, Kind: end.How, Text: want.Text, Note: endNote, Causes: causes(end.Events)})
		}
		if o.WantEnd != nil || o.Want != nil {
			// All of them: an older one left live would come back once this one is gone.
			for _, old := range st.wants {
				if !old.Pinned {
					w.Replaces = append(w.Replaces, old.ID)
				}
			}
		}
		if wt := o.Want; wt != nil {
			w.Rows = append(w.Rows, store.NewArcRow{CharacterID: c.ID, Kind: store.ArcWant, Text: wt.Text, Causes: causes(wt.Events)})
		}
		if n := len(w.Rows) + len(w.Reflections) + len(w.Replaces); n > before {
			names = append(names, c.Name)
			if !c.IsPlayer {
				items += n - before
			}
		}
	}
	return offers, items, names
}

// offerCount is how many earned tags wait for the player's answer.
func (s *ChatService) offerCount(ctx context.Context, worldID string) int {
	rows, err := s.st.ArcRows(ctx, worldID)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range rows {
		if r.Status == store.ArcOffered && r.ReplacedBy == "" {
			n++
		}
	}
	return n
}

// arcLook is what the story prompt shows of everyone's arc, decided per turn.
type arcLook struct {
	states map[string]arcState
	names  map[string]string
	player string
	// known are the cause events the rememberer witnessed.
	known map[string]bool
	self  string // the speaker's id: their own lines need no witness
}

// loadArcLook reads the world's arc for one generation. viewer is who the prompt is for: the
// speaker, or the player for the narrator and impersonation.
func (s *ChatService) loadArcLook(ctx context.Context, sc scene, viewer, self string) arcLook {
	look := arcLook{states: map[string]arcState{}, names: map[string]string{}, known: map[string]bool{}, self: self, player: sc.player.ID}
	if !loadGrowthOptions(ctx, s.st).On {
		return look
	}
	rows, err := s.st.ArcRows(ctx, sc.world.ID)
	if err != nil || len(rows) == 0 {
		return look
	}
	look.states = arcStates(rows)
	for _, c := range sc.cast {
		look.names[c.ID] = c.Name
	}
	var ids []string
	for _, r := range rows {
		if r.CharacterID != self && r.Live() {
			ids = append(ids, r.Causes...)
		}
	}
	if viewer != "" {
		look.known, _ = s.st.WitnessedBy(ctx, []string{viewer}, ids)
	}
	return look
}

// sees keeps the speaker's view of the current player private. Other rows
// show to their owner and to viewers who witnessed every cause, or to everyone
// when written by hand with no causes.
func (l arcLook) sees(r store.ArcRow) bool {
	// A view can carry forward an earlier breach even when the new cause
	// is public. Witnessing the latest act alone doesn't reveal that history.
	// What a goal's ending did to someone gives away the goal, so it is private too.
	if r.Private() {
		return r.CharacterID == l.self && (r.Toward(l.player) || r.AboutID == l.self)
	}
	if r.CharacterID == l.self {
		return true
	}
	if len(r.Causes) == 0 {
		return r.PassID == "" || (l.self == "" && r.CharacterID == l.player)
	}
	// The text may combine several events. A single shared cause does
	// not make the others safe to disclose.
	for _, e := range r.Causes {
		if !l.known[e] {
			return false
		}
	}
	return true
}

// dress adds lasting changes (pins, the speaker's view of the player, then
// newest), want, opinions and earned tags. Tags always count for dice.
func (l arcLook) dress(pc prompt.Character, c store.Character) prompt.Character {
	st, ok := l.states[c.ID]
	if !ok {
		return pc
	}
	var pinned, view, rest []string
	for i := len(st.changes) - 1; i >= 0; i-- {
		r := st.changes[i]
		if !l.sees(r) {
			continue
		}
		if r.Toward(l.player) && pc.PlayerView == "" {
			pc.PlayerView = r.Text
			pc.DecisionBasis = r.DecisionBasis
		}
		if r.Pinned {
			pinned = append(pinned, r.Text)
		} else if r.Toward(l.player) {
			view = append(view, r.Text)
		} else {
			rest = append(rest, r.Text)
		}
	}
	pc.Lately = append(append(pinned, view...), rest...)
	// Watching the same incident does not tell another writer what its
	// owner now thinks or wants. Scene suggestions use sees separately.
	if c.ID == l.self {
		if want := st.want(); want != nil {
			pc.Want = want.Text
		}
		for _, o := range st.opinions {
			if n := l.names[o.AboutID]; n != "" {
				pc.Opinions = append(pc.Opinions, prompt.Opinion{Of: n, Text: o.Text})
			}
		}
	}
	str, weak := earnedTags(st, l.sees)
	pc.Strengths = append(append([]string{}, pc.Strengths...), str...)
	pc.Weaknesses = append(append([]string{}, pc.Weaknesses...), weak...)
	return pc
}

func earnedTags(st arcState, visible func(store.ArcRow) bool) (strengths, weaknesses []string) {
	for _, r := range st.tags {
		if visible != nil && !visible(r) {
			continue
		}
		if r.Kind == store.ArcKnack {
			strengths = append(strengths, r.Text)
		} else {
			weaknesses = append(weaknesses, r.Text)
		}
	}
	return strengths, weaknesses
}

// withEarned is a character with their earned knacks and scars added to the card's strengths
// and weaknesses, for a roll. A copy: the card is never written with them.
func (s *ChatService) withEarned(ctx context.Context, c store.Character) store.Character {
	if !loadGrowthOptions(ctx, s.st).On {
		return c
	}
	rows, err := s.st.ArcRows(ctx, c.WorldID)
	if err != nil {
		return c
	}
	str, weak := earnedTags(arcStates(rows)[c.ID], nil)
	c.Strengths = append(append([]string{}, c.Strengths...), str...)
	c.Weaknesses = append(append([]string{}, c.Weaknesses...), weak...)
	return c
}
