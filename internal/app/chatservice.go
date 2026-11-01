package app

import (
	"context"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/preset"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// ChatService runs play in a world: the transcript, who is present, and every generation.
type ChatService struct {
	st       *store.Store
	settings *SettingsService
	queue    *modelQueue
}

// NewChatService builds the service. The queue is shared with every other service that calls
// the model.
func NewChatService(st *store.Store, settings *SettingsService, queue *modelQueue) *ChatService {
	return &ChatService{st: st, settings: settings, queue: queue}
}

// ServiceStartup captures the app handle used to emit streaming events.
func (s *ChatService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	s.queue.setEmitter(wailsEmitter())
	return nil
}

// CastEntry is a character with whether they are in the current scene.
type CastEntry struct {
	store.Character
	Present bool `json:"present"`
}

// ChatView is everything the chat screen draws.
type ChatView struct {
	World    store.World     `json:"world"`
	SceneID  string          `json:"sceneId"`
	Messages []store.Message `json:"messages"`
	Cast     []CastEntry     `json:"cast"`
	PlayerID string          `json:"playerId"`
	Busy     bool            `json:"busy"`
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
	msgs, err := s.st.SceneMessages(ctx, sc.ID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	cast, err := s.castOf(ctx, worldID, sc.ID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	return ChatView{
		World:    w,
		SceneID:  sc.ID,
		Messages: msgs,
		Cast:     cast,
		PlayerID: player.ID,
		Busy:     s.queue.q.Busy(),
	}, nil
}

// castOf lists the world's characters with their presence in a scene.
func (s *ChatService) castOf(ctx context.Context, worldID, sceneID string) ([]CastEntry, error) {
	chars, err := s.st.Characters(ctx, worldID)
	if err != nil {
		return nil, err
	}
	present, err := s.st.PresentIDs(ctx, sceneID)
	if err != nil {
		return nil, err
	}
	in := map[string]bool{}
	for _, id := range present {
		in[id] = true
	}
	out := make([]CastEntry, 0, len(chars))
	for _, c := range chars {
		out = append(out, CastEntry{Character: c, Present: in[c.ID] && !c.IsPlayer})
	}
	return out, nil
}

// refuseWhileBusy guards every write to the transcript: a generation in flight is reading it.
func (s *ChatService) refuseWhileBusy() error {
	if s.queue.q.Busy() {
		return apperr.New(apperr.CodeBusy, "a generation is running")
	}
	return nil
}

// SetPresent brings a character into the scene or sends them out. The first character to
// arrive in an empty scene greets with their card's first message, and its alternate
// greetings become swipes, as SillyTavern does.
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
	if err := s.st.SetPresence(ctx, worldID, sc.ID, characterID, present); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	if present {
		if err := s.greet(ctx, worldID, sc.ID, c); err != nil {
			return ChatView{}, codedStorageErr(err)
		}
	}
	return s.View(ctx, worldID)
}

// greet posts a character's first message when the scene has nothing in it yet.
func (s *ChatService) greet(ctx context.Context, worldID, sceneID string, c store.Character) error {
	if strings.TrimSpace(c.FirstMes) == "" {
		return nil
	}
	msgs, err := s.st.SceneMessages(ctx, sceneID)
	if err != nil || len(msgs) > 0 {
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
	if _, err := s.st.SetSwipes(ctx, m.ID, m.Swipes, index); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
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
	swipes := append([]string(nil), m.Swipes...)
	swipes[m.ActiveSwipe] = strings.TrimSpace(text)
	if _, err := s.st.SetSwipes(ctx, m.ID, swipes, m.ActiveSwipe); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// Delete removes a message from the transcript.
func (s *ChatService) Delete(ctx context.Context, worldID, messageID string) (ChatView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return ChatView{}, err
	}
	if _, err := s.messageIn(ctx, worldID, messageID); err != nil {
		return ChatView{}, err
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

// activePreset is the preset generations use. M3 makes it selectable.
func (s *ChatService) activePreset(context.Context, string) preset.Preset { return preset.Default() }
