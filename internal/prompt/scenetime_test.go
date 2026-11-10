package prompt

import "testing"

func TestFitSceneHoursFollowsThePitch(t *testing.T) {
	evening := 20 * 60 // Day 1, 20:00
	for _, c := range []struct {
		name         string
		title, pitch string
		hours, clock int
		journey      int
		want         int
	}{
		{"breakfast straight on after an evening", "", "The breakfast rush fills the inn.", 0, evening, 0, 12},
		{"already agrees", "", "Morning light on the docks.", 12, evening, 0, 12},
		{"no time words", "", "Rin waits by the fire.", 0, evening, 0, 0},
		{"same part of day now", "", "The evening crowd grows loud.", 0, evening, 0, 0},
		{"a night's sleep means morning", "A Rough Night's Sleep", "", 0, evening, 0, 12},
		{"wakes", "", "Aria wakes to shouting below.", 2, evening, 0, 12},
		{"last night is behind us", "", "Still sore from last night, Rin pours tea.", 0, evening, 0, 0},
		{"the pitch wins over the title", "Night Watch", "Dawn breaks over the walls.", 0, evening, 0, 10},
		{"a week later", "", "A week later, the harbour is quiet.", 0, evening, 0, 168},
		{"a week later, in the morning", "", "A week later, morning fog on the harbour.", 0, evening, 0, 180},
		{"days later", "", "Three days later a letter arrives.", 4, evening, 0, 48},
		{"the next day", "", "The next day, a stranger comes asking.", 0, 10 * 60, 0, 22},
		{"the next morning", "", "The next morning Odo is gone.", 0, 6 * 60, 0, 26},
		{"journey counts", "", "They reach the tower by dusk.", 0, 14 * 60, 120, 3},
		{"capped", "", "Weeks later, at dawn.", MaxSceneHours, evening, 0, MaxSceneHours},
	} {
		if got := fitSceneHours(c.title, c.pitch, c.hours, c.clock, c.journey); got != c.want {
			t.Errorf("%s: hours = %d, want %d", c.name, got, c.want)
		}
	}
}
