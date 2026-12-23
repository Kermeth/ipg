package app

import (
	"context"

	"ipg/internal/store"
)

// reunion is an NPC back in a scene with something to tell. Their own later
// off-screen life can push an event out of the recent block, and a greeting
// gives recall nothing to search for.
type reunion struct {
	who, scene   string
	from, joined int // message indexes: when they were last here, and when they came back
}

// reunionOf is nil for somebody who is not present.
func (s *ChatService) reunionOf(ctx context.Context, sc scene, who string) *reunion {
	joined, ok := sc.joined[who]
	if !ok {
		return nil
	}
	left, err := s.st.LeftBefore(ctx, sc.world.ID, who, joined)
	if err != nil {
		return nil
	}
	// An off-screen event carries the index of the latest message, which can
	// still be one from before they left.
	from := left - 1
	for i := len(sc.msgs) - 1; i >= 0; i-- {
		if sc.msgs[i].Idx < left {
			from = sc.msgs[i].Idx
			break
		}
	}
	return &reunion{who: who, scene: sc.sceneID, from: from, joined: joined}
}

// event picks one off-screen event from their absence, or "" once they have
// spoken: from then on it is in the conversation, or was left unsaid.
func (r *reunion) event(events []store.Event, history []store.Message) string {
	if r == nil {
		return ""
	}
	for _, m := range history {
		if m.SceneID == r.scene && m.Idx >= r.joined && m.SpeakerID == r.who {
			return ""
		}
	}
	// A focused step grew out of the story; ordinary errands often repeat.
	focused := func(e *store.Event) bool { return e.Kind == "relationship" || e.Kind == "action" }
	var best *store.Event
	for i := range events {
		e := &events[i]
		if e.Origin != store.OriginMeanwhile || e.ToIdx < r.from || e.ToIdx > r.joined ||
			len(e.Witnesses) < 2 { // a private step may be a secret
			continue
		}
		if best == nil || focused(e) && !focused(best) || focused(e) == focused(best) && e.Importance >= best.Importance {
			best = e
		}
	}
	if best == nil {
		return ""
	}
	return best.ID
}

func newsLine(name, player, text string) string {
	return "[Since " + name + " last saw " + player + ": " + text + " If " + player + " asks how things have been, " + name +
		" brings this up in their own words. If they would rather hide it, let that show.]"
}
