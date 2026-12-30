package app

import (
	"context"
	"strings"

	"ipg/internal/world"
)

// EventScene says a new scene has begun: the story's opening, a journey's arrival, or a scene
// ended without travel. The screen shows its title card over the stage and reloads, so the
// new place and company are up before the narrator has written a word. The prompts never see
// any of it.
const EventScene = "scene.started"

// Kinds of new scene.
const (
	SceneKindOpening = "opening"
	SceneKindTravel  = "travel"
	SceneKindScene   = "scene"
)

// SceneStarted is the payload of EventScene.
type SceneStarted struct {
	WorldID string `json:"worldId"`
	SceneID string `json:"sceneId"`
	Kind    string `json:"kind"`
	// Title is the scene's own title (a chosen card's), or "".
	Title string `json:"title"`
	World string `json:"world"`
	// Place is where the scene is, or "".
	Place string `json:"place"`
	// Elapsed is the minutes that passed since the scene before (a journey's included).
	Elapsed int         `json:"elapsed"`
	Clock   world.Clock `json:"clock"`
	// Within says the scene moved inside one outermost place, from room to room: no title card.
	Within bool `json:"within"`
}

// announceScene tells the screen a scene has begun, from the scene as it now stands, and keeps
// its title for the scene trail.
func (s *ChatService) announceScene(ctx context.Context, sc scene, kind, title string, elapsed int, within bool) {
	if title = strings.TrimSpace(title); title != "" {
		_ = s.st.SetSceneTitle(ctx, sc.sceneID, title)
	}
	place := ""
	if sc.location != nil {
		place = sc.location.Name
	}
	s.queue.report(EventScene, SceneStarted{
		WorldID: sc.world.ID, SceneID: sc.sceneID, Kind: kind, Title: title, World: sc.world.Name,
		Place: place, Elapsed: max(elapsed, 0), Clock: sc.clock, Within: within,
	})
}
