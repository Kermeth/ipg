package prompt

import (
	"regexp"
	"strings"
)

// A small model often gives a card's hours that disagree with its own pitch: a breakfast scene
// "straight on" after an evening. fitSceneHours reads the time words in the title and pitch and
// moves the hours just far enough to agree with them. The pitch is what the player reads and
// what the narrator writes from, so it wins over the number.

// minutesPerDay mirrors world.MinutesPerDay; prompt stays free of the world package.
const minutesPerDay = 24 * 60

// dayPartOf names the part of the day an hour falls in, as world.PartOf does.
func dayPartOf(hour int) string {
	switch {
	case hour < 5:
		return "night"
	case hour < 7:
		return "dawn"
	case hour < 12:
		return "morning"
	case hour < 14:
		return "midday"
	case hour < 18:
		return "afternoon"
	case hour < 22:
		return "evening"
	}
	return "night"
}

// partHour is the hour a scene set in that part of the day opens at.
var partHour = map[string]int{
	"dawn": 6, "morning": 8, "midday": 12, "afternoon": 15, "evening": 19, "night": 22,
}

// timeCues name a part of the day. Phrases come before the words inside them, so "a night's
// sleep" means the morning after, not the night.
var timeCues = []struct {
	re   *regexp.Regexp
	part string
}{
	{regexp.MustCompile(`\bnight'?s (?:sleep|rest)\b|\b(?:wakes?|waking|woken|awakens?|slept)\b`), "morning"},
	{regexp.MustCompile(`\b(?:dawn|sunrise|daybreak|first light|cock-?crow)\b`), "dawn"},
	{regexp.MustCompile(`\b(?:morning|breakfast)\b`), "morning"},
	{regexp.MustCompile(`\b(?:noon|midday|lunch|luncheon)\b`), "midday"},
	{regexp.MustCompile(`\bafternoon\b`), "afternoon"},
	{regexp.MustCompile(`\b(?:evening|dusk|sunset|twilight|supper|dinner)\b`), "evening"},
	{regexp.MustCompile(`\b(?:night|midnight|nightfall)\b`), "night"},
}

// pastCue before a time word means it is behind us ("last night", "the previous evening").
var pastCue = regexp.MustCompile(`\b(?:last|yesterday'?s?|previous|earlier|this past)\s+$`)

var (
	weekCue    = regexp.MustCompile(`\b(?:a|one|1) week (?:later|passes|has passed|goes by|on)\b|\bweeks? (?:later|pass|passes|go by|have passed)\b`)
	daysCue    = regexp.MustCompile(`\bdays (?:later|pass|have passed|go by|on)\b|\b(?:few|several|couple of) days\b`)
	nextDayCue = regexp.MustCompile(`\b(?:tomorrow|next day|following day|next morning|following morning|next evening|next afternoon|day after)\b`)
)

// sceneTimeCue reads the time words in text: the part of the day the scene opens in ("" when
// it names none), the fewest hours it implies, and whether it opens on a later day.
func sceneTimeCue(text string) (part string, atLeast int, nextDay bool) {
	t := strings.ToLower(text)
	t = strings.NewReplacer("’", "'", "‘", "'").Replace(t)
	best := -1
	for _, c := range timeCues {
		for _, m := range c.re.FindAllStringIndex(t, -1) {
			if pastCue.MatchString(t[:m[0]]) {
				continue
			}
			if best < 0 || m[0] < best {
				best, part = m[0], c.part
			}
			break
		}
	}
	switch {
	case weekCue.MatchString(t):
		atLeast = 7 * 24
	case daysCue.MatchString(t):
		atLeast = 2 * 24
	}
	nextDay = nextDayCue.MatchString(t)
	return part, atLeast, nextDay
}

// fitSceneHours returns hours that agree with the card's time words. clock is the story clock
// in minutes since day 1 began, and journey the minutes the card's move takes on top of its
// hours. Hours already in agreement are kept.
func fitSceneHours(title, pitch string, hours, clock, journey int) int {
	part, atLeast, nextDay := sceneTimeCue(pitch)
	if part == "" && atLeast == 0 && !nextDay {
		part, atLeast, nextDay = sceneTimeCue(title)
	}
	if nextDay && part == "" {
		// "The next day" with no hour opens in its morning, not at midnight.
		part = "morning"
	}
	start := clock + max(journey, 0)
	at := func(h int) int { return start + h*60 }
	h := max(hours, atLeast)
	if nextDay && at(h)/minutesPerDay == clock/minutesPerDay {
		// The first moment of the next day; the part of the day below moves it on from there.
		h += ceilDiv((clock/minutesPerDay+1)*minutesPerDay-at(h), 60)
	}
	if part != "" {
		if a := at(h); dayPartOf(a%minutesPerDay/60) != part {
			target := partHour[part] * 60
			wait := (target - a%minutesPerDay + minutesPerDay) % minutesPerDay
			h += ceilDiv(wait, 60)
		}
	}
	return min(h, MaxSceneHours)
}

func ceilDiv(a, b int) int {
	if a <= 0 {
		return 0
	}
	return (a + b - 1) / b
}
