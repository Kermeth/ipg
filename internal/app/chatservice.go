package app

import (
	"context"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/prompt"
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
}

// ChatView is everything the chat screen draws.
type ChatView struct {
	World    store.World     `json:"world"`
	SceneID  string          `json:"sceneId"`
	Messages []store.Message `json:"messages"`
	Cast     []CastEntry     `json:"cast"`
	PlayerID string          `json:"playerId"`
	Busy     bool            `json:"busy"`
	// Messages holds only the latest viewWindow; HasOlder says there are more (see Older).
	HasOlder bool `json:"hasOlder"`
	// Pending is the roll the last reply is waiting on, or null.
	Pending *PendingRollView `json:"pending"`
	// Location is where the scene takes place, or null before the map says.
	Location     *store.Location `json:"location"`
	Clock        world.Clock     `json:"clock"`
	Destinations []Destination   `json:"destinations"`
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
	msgs, err := s.st.LatestMessages(ctx, worldID, viewWindow)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	total, err := s.st.CountMessages(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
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
		World:        w,
		SceneID:      sc.ID,
		Messages:     msgs,
		Cast:         cast,
		PlayerID:     player.ID,
		Busy:         s.queue.foregroundBusy(),
		HasOlder:     total > len(msgs),
		Clock:        world.At(w.Clock, w.CalendarStart),
		Destinations: destinations(sc.LocationID, locs, conns),
	}
	for i := range locs {
		if locs[i].ID == sc.LocationID {
			v.Location = &locs[i]
		}
	}
	if p, err := s.st.PendingRollOf(ctx, worldID); err == nil {
		pv := pendingView(p, player)
		v.Pending = &pv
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
	names := map[string]string{}
	for _, l := range locs {
		names[l.ID] = l.Name
	}
	in := map[string]bool{}
	for _, id := range present {
		in[id] = true
	}
	out := make([]CastEntry, 0, len(chars))
	for _, c := range chars {
		out = append(out, CastEntry{Character: c, Present: in[c.ID] && !c.IsPlayer, LocationName: names[c.LocationID]})
	}
	return out, nil
}

// refuseWhileBusy guards every write to the transcript: a generation in flight is reading it.
// Background work (the tracker pass) is stopped instead.
func (s *ChatService) refuseWhileBusy() error { return s.queue.clear() }

// SetPresent brings a character into the scene or sends them out (offstage, when the scene
// has a location). The first character to arrive in a world with an empty transcript greets
// with their card's first message, and its alternate greetings become swipes, as SillyTavern
// does.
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
	if present {
		if err := s.greet(ctx, worldID, sc.ID, c); err != nil {
			return ChatView{}, codedStorageErr(err)
		}
	}
	return s.View(ctx, worldID)
}

// greet posts a character's first message when the world's transcript is empty. A card's
// greeting opens a story; it would make no sense on arriving in a later scene.
func (s *ChatService) greet(ctx context.Context, worldID, sceneID string, c store.Character) error {
	if strings.TrimSpace(c.FirstMes) == "" {
		return nil
	}
	if has, err := s.st.HasMessages(ctx, worldID); err != nil || has {
		return err
	}
	player, err := ensurePlayer(ctx, s.st, worldID)
	if err != nil {
		return err
	}
	vars := prompt.Vars{"char": c.Name, "user": player.Name}
	swipes := []string{strings.TrimSpace(prompt.Expand(c.FirstMes, vars))}
	for _, g := range c.AlternateGreetings {
		swipes = append(swipes, strings.TrimSpace(prompt.Expand(g, vars)))
	}
	_, err = s.st.AppendMessage(ctx, store.NewMessage{
		WorldID: worldID, SceneID: sceneID, Role: store.RoleCharacter,
		SpeakerID: c.ID, SpeakerName: c.Name, Swipes: swipes,
	})
	return err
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
	if err := s.retrack(ctx, worldID, m); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	if _, err := s.st.SetSwipes(ctx, m.ID, m.Swipes, index); err != nil {
		return ChatView{}, codedStorageErr(err)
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
	if err := s.retrack(ctx, worldID, m); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	swipes := append([]string(nil), m.Swipes...)
	swipes[m.ActiveSwipe] = strings.TrimSpace(text)
	if _, err := s.st.SetSwipes(ctx, m.ID, swipes, m.ActiveSwipe); err != nil {
		return ChatView{}, codedStorageErr(err)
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
	if err := s.retrack(ctx, worldID, m); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	if err := s.st.DeleteMessage(ctx, messageID); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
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

// Older returns up to limit messages before the message index before, oldest first, for the
// chat screen to show as the user scrolls up.
func (s *ChatService) Older(ctx context.Context, worldID string, before, limit int) (OlderMessages, error) {
	limit = min(max(limit, 1), olderPage)
	msgs, err := s.st.MessagesBefore(ctx, worldID, before, limit+1)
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
