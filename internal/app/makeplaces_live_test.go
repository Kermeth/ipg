package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"ipg/internal/prompt"
)

// TestLiveInventPlaces makes places with the real model and logs them for a read. It fails when a
// map has fewer rooms than its size asks, a room says nothing, or a Spanish idea is answered in
// English.
func TestLiveInventPlaces(t *testing.T) {
	only := os.Getenv("IPG_INVENT")
	r := newLiveRig(t, TrackerOptions{}, false)
	for _, x := range []struct {
		name, idea, size string
		fill             bool
		least            int
	}{
		{"one", "a lighthouse whose keeper went mad", prompt.SizeOne, false, 0},
		{"small", "an old smugglers' dungeon under the lake, half flooded", prompt.SizeSmall, false, 3},
		{"fill", "", prompt.SizeSmall, true, 3},
		{"large", "a buried temple of a forgotten sea god, full of traps", prompt.SizeLarge, false, 10},
		{"medium", "a rich merchant's town house, three floors and a cellar", prompt.SizeMedium, false, 6},
		{"spanish", "una mazmorra pequeña bajo el castillo, con una prisión que nadie ha abierto en cien años y una bodega", prompt.SizeSmall, false, 3},
	} {
		if only != "" && !strings.Contains(only, x.name) {
			continue
		}
		req := InventRequest{Idea: x.idea, Size: x.size, Fill: x.fill}
		if x.fill {
			req.ParentID = r.tavern.ID
		}
		start := time.Now()
		got, err := r.chat.InventPlaces(r.ctx, r.w.ID, req)
		if err != nil {
			t.Errorf("%s: %v", x.name, err)
			continue
		}
		t.Logf("== %s (%s): %s — %s", x.name, time.Since(start).Round(time.Second), got.Name, got.About)
		text := got.About
		for i, room := range got.Rooms {
			t.Logf("  %d %s %v from %v, %d min, indoors %v, at %.0f,%.0f: %s", i, room.Name, room.Spots, room.From, room.Minutes, room.Indoors, room.X, room.Y, room.About)
			text += " " + room.About
			if room.About == "" {
				t.Errorf("%s: %s says nothing", x.name, room.Name)
			}
		}
		if x.size == prompt.SizeLarge {
			leads := map[int]int{}
			for _, room := range got.Rooms {
				for _, f := range room.From {
					leads[f]++
				}
			}
			forks := 0
			for _, n := range leads {
				if n > 1 {
					forks++
				}
			}
			if t.Logf("%d forks", forks); forks < 2 {
				t.Errorf("%s: %d forks: a line, not a map", x.name, forks)
			}
		}
		if len(got.Rooms) < x.least {
			t.Errorf("%s: %d rooms", x.name, len(got.Rooms))
		}
		if x.name == "spanish" && prompt.StoryLanguage(text) != "Spanish" {
			t.Errorf("%s: written in %q", x.name, prompt.StoryLanguage(text))
		}
	}
}
