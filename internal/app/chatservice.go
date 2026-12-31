package app

import (
	"context"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/store"
	"ipg/internal/world"
)

// ChatService runs play in a world: the transcript, who is present, and every generation.
type ChatService struct {
	st       *store.Store
	settings *SettingsService
	queue    *modelQueue
	mem      *memoryEngine
	activity *activityLog
}

// NewChatService builds the service. The queue is shared with every other service that calls
// the model.
func NewChatService(st *store.Store, settings *SettingsService, queue *modelQueue) *ChatService {
	return &ChatService{st: st, settings: settings, queue: queue, mem: newMemoryEngine(), activity: newActivityLog()}
}

// ServiceStartup captures the app handle used to emit streaming events.
func (s *ChatService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	s.queue.setEmitter(wailsEmitter())
	return nil
}

// CastEntry is a character with whether they are in the current scene and where they are.
type CastEntry struct {
	store.Character
	Present bool `json:"present"`
	// LocationName names LocationID, or is "" when offstage.
	LocationName string `json:"locationName"`
	// Position is where they are within the scene's place, for the player and those present
	// ("" when not known).
	Position string `json:"position"`
	// Spot is the named part of the place they are in ("" when not known).
	Spot string `json:"spot"`
}

// ChatView is everything the chat screen draws.
type ChatView struct {
	World    store.World     `json:"world"`
	SceneID  string          `json:"sceneId"`
	Messages []store.Message `json:"messages"`
	Cast     []CastEntry     `json:"cast"`
	PlayerID string          `json:"playerId"`
	Busy     bool            `json:"busy"`
	// Messages holds only the latest viewWindow of the open scene; HasOlder says the scene
	// has more (see Older). Past scenes are read through Scenes and Older.
	HasOlder bool `json:"hasOlder"`
	// Started says the world's transcript has anything in it, in any scene: an open scene
	// with no messages yet is not a story waiting to begin.
	Started bool `json:"started"`
	// OpeningHint is the wish for the opening kept for a story not yet begun (an example
	// world ships one), for the Begin panel to offer; empty once it has begun.
	OpeningHint string `json:"openingHint"`
	// PlayerUnnamed says the player still has the name a world starts them with, so the Begin
	// panel asks for one (CharacterService.NamePlayer).
	PlayerUnnamed bool `json:"playerUnnamed"`
	// Previous is the scene before the open one, for the screen's "Previously" card, or null.
	Previous *PreviousScene `json:"previous"`
	// Pending is the roll the last reply is waiting on, or null.
	Pending *PendingRollView `json:"pending"`
	// Offers are earned tags waiting for the player's answer (character arcs).
	Offers []ArcEntry `json:"offers"`
	// Location is where the scene takes place, or null before the map says.
	Location     *store.Location `json:"location"`
	Clock        world.Clock     `json:"clock"`
	Destinations []Destination   `json:"destinations"`
	// NewPlaceOn are the maps a place made on the go could be put on, from the one inside the
	// scene's place out to the world's own.
	NewPlaceOn []MapLevel `json:"newPlaceOn"`
	// Mentioned are the people the story has named who have no card: no place is offered by
	// their name.
	Mentioned []string `json:"mentioned"`
}

// Played says whether the player has written a message in any world: until then the chat shows
// its first tips. The screen asks only while a story holds no message of theirs.
func (s *ChatService) Played(ctx context.Context) (bool, error) {
	yes, err := s.st.Played(ctx)
	return yes, codedStorageErr(err)
}

// View returns the chat screen's state, creating the player and the scene if needed.
func (s *ChatService) View(ctx context.Context, worldID string) (ChatView, error) {
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	player, err := ensurePlayer(ctx, s.st, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	sc, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	msgs, err := s.st.LatestSceneMessages(ctx, sc.ID, viewWindow)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	total, err := s.st.CountSceneMessages(ctx, sc.ID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	started := len(msgs) > 0
	if !started {
		if started, err = s.st.HasMessages(ctx, worldID); err != nil {
			return ChatView{}, codedStorageErr(err)
		}
	}
	cast, err := castOf(ctx, s.st, worldID, sc.ID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	conns, err := s.st.Connections(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	v := ChatView{
		World:         w,
		SceneID:       sc.ID,
		Messages:      msgs,
		Cast:          cast,
		PlayerID:      player.ID,
		Busy:          s.queue.foregroundBusy(),
		HasOlder:      total > len(msgs),
		Started:       started,
		PlayerUnnamed: player.Name == defaultPlayerName,
		Clock:         world.At(w.Clock, w.CalendarStart),
		Destinations:  destinations(sc.LocationID, locs, conns),
		NewPlaceOn:    mapLevels(sc.LocationID, locs),
	}
	for i := range locs {
		if locs[i].ID == sc.LocationID {
			v.Location = &locs[i]
		}
	}
	if v.Mentioned, err = s.st.SuggestedNames(ctx, worldID, "person"); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	if !started {
		if v.OpeningHint, err = s.st.Setting(ctx, openingHintKey(worldID), ""); err != nil {
			return ChatView{}, codedStorageErr(err)
		}
	}
	if started {
		if prev, err := s.previousScene(ctx, w, sc.ID, locs); err == nil {
			v.Previous = prev
		}
	}
	if p, err := s.st.PendingRollOf(ctx, worldID); err == nil {
		pv := pendingView(p, s.withEarned(ctx, player))
		v.Pending = &pv
	}
	if offers, err := NewArcService(s).Offers(ctx, worldID); err == nil {
		v.Offers = offers
	}
	return v, nil
}

// castOf lists the world's characters with their presence in a scene and where they are.
func castOf(ctx context.Context, st *store.Store, worldID, sceneID string) ([]CastEntry, error) {
	chars, err := st.Characters(ctx, worldID)
	if err != nil {
		return nil, err
	}
	present, err := st.PresentIDs(ctx, sceneID)
	if err != nil {
		return nil, err
	}
	locs, err := st.Locations(ctx, worldID)
	if err != nil {
		return nil, err
	}
	names := placeNames(locs)
	in := map[string]bool{}
	for _, id := range present {
		in[id] = true
	}
	states, err := st.States(ctx, worldID)
	if err != nil {
		return nil, err
	}
	joined, err := st.Joined(ctx, sceneID)
	if err != nil {
		return nil, err
	}
	out := make([]CastEntry, 0, len(chars))
	for _, c := range chars {
		e := CastEntry{Character: c, Present: in[c.ID] && !c.IsPlayer, LocationName: names[c.LocationID]}
		if e.Present || c.IsPlayer {
			e.Position = visiblePosition(states[c.ID], sceneID, joined)
			e.Spot = visibleSpot(states[c.ID], sceneID, joined)
		}
		out = append(out, e)
	}
	return out, nil
}

// refuseWhileBusy guards every write to the transcript: a generation in flight is reading it.
// Background work (the tracker pass) is stopped instead.
func (s *ChatService) refuseWhileBusy() error { return s.queue.clear() }

// SetPresent brings a character into the scene or sends them out (offstage, when the scene
// has a location). Arriving posts nothing: card greetings are not used, and a story opens
// with Begin.
func (s *ChatService) SetPresent(ctx context.Context, worldID, characterID string, present bool) (ChatView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return ChatView{}, err
	}
	c, err := s.st.Character(ctx, characterID)
	if err != nil || c.WorldID != worldID {
		return ChatView{}, apperr.New(apperr.CodeNotFound, "character not in world")
	}
	if c.IsPlayer {
		return ChatView{}, apperr.New(apperr.CodeInvalidInput, "the player is always present")
	}
	sc, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	move := leaveScene
	if present {
		move = joinScene
	}
	if err := move(ctx, s.st, worldID, sc, characterID); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// Swipe shows another of a message's swipes. Going past the last one is Regenerate's job.
func (s *ChatService) Swipe(ctx context.Context, worldID, messageID string, index int) (ChatView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return ChatView{}, err
	}
	m, err := s.messageIn(ctx, worldID, messageID)
	if err != nil {
		return ChatView{}, err
	}
	if index < 0 || index >= len(m.Swipes) {
		return ChatView{}, apperr.New(apperr.CodeInvalidInput, "no swipe %d", index)
	}
	if index == m.ActiveSwipe {
		return s.View(ctx, worldID)
	}
	if err := s.revise(ctx, m, func(tx *store.Store) error {
		_, err := tx.SetSwipes(ctx, m.ID, m.Swipes, index)
		return err
	}); err != nil {
		return ChatView{}, err
	}
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// Edit rewrites the shown swipe of a message.
func (s *ChatService) Edit(ctx context.Context, worldID, messageID, text string) (ChatView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return ChatView{}, err
	}
	if blank(text) {
		return ChatView{}, apperr.New(apperr.CodeInvalidInput, "message is empty")
	}
	m, err := s.messageIn(ctx, worldID, messageID)
	if err != nil {
		return ChatView{}, err
	}
	text = strings.TrimSpace(text)
	if text == m.Content {
		return s.View(ctx, worldID)
	}
	swipes := append([]string(nil), m.Swipes...)
	swipes[m.ActiveSwipe] = text
	if err := s.revise(ctx, m, func(tx *store.Store) error {
		_, err := tx.SetSwipes(ctx, m.ID, swipes, m.ActiveSwipe)
		return err
	}); err != nil {
		return ChatView{}, err
	}
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// Delete removes a message from the transcript.
func (s *ChatService) Delete(ctx context.Context, worldID, messageID string) (ChatView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return ChatView{}, err
	}
	m, err := s.messageIn(ctx, worldID, messageID)
	if err != nil {
		return ChatView{}, err
	}
	if err := s.revise(ctx, m, func(tx *store.Store) error {
		return tx.DeleteMessage(ctx, m.ID)
	}); err != nil {
		return ChatView{}, err
	}
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// Abort stops the generation in flight, keeping whatever was written so far.
func (s *ChatService) Abort() { s.queue.q.Abort() }

// messageIn reads a message and checks it belongs to the world.
func (s *ChatService) messageIn(ctx context.Context, worldID, id string) (store.Message, error) {
	m, err := s.st.Message(ctx, id)
	if err != nil {
		return store.Message{}, codedStorageErr(err)
	}
	if m.WorldID != worldID {
		return store.Message{}, apperr.New(apperr.CodeNotFound, "message not in world")
	}
	return m, nil
}

// viewWindow is how many of the latest messages the chat screen gets with every view.
const viewWindow = 150

// olderPage caps one page of older messages.
const olderPage = 200

// OlderMessages is a page of the transcript before what the screen has.
type OlderMessages struct {
	Messages []store.Message `json:"messages"`
	HasOlder bool            `json:"hasOlder"`
}

// Older returns up to limit messages of a scene ("" for the open one) before the message
// index before, oldest first: the chat screen pages back through the scene it shows, and the
// scene reader through a past one.
func (s *ChatService) Older(ctx context.Context, worldID, sceneID string, before, limit int) (OlderMessages, error) {
	limit = min(max(limit, 1), olderPage)
	id, err := s.sceneIn(ctx, worldID, sceneID)
	if err != nil {
		return OlderMessages{}, err
	}
	msgs, err := s.st.SceneMessagesBefore(ctx, id, before, limit+1)
	if err != nil {
		return OlderMessages{}, codedStorageErr(err)
	}
	out := OlderMessages{Messages: msgs}
	if len(msgs) > limit {
		out.Messages, out.HasOlder = msgs[1:], true
	}
	return out, nil
}

// Message returns one message of a world, for the screen to refresh an older one it shows.
func (s *ChatService) Message(ctx context.Context, worldID, id string) (store.Message, error) {
	return s.messageIn(ctx, worldID, id)
}
