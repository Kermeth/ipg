// Package world holds the pure rules of a world's shape: story time and the map graph.
package world

import (
	"fmt"
	"strings"
	"time"
)

// MinutesPerDay is the length of a story day.
const MinutesPerDay = 24 * 60

// DateLayout is how a calendar start date is written.
const DateLayout = "2006-01-02"

// Parts of the day. They are keys: the frontend translates them, and the prompt uses them as
// they are.
const (
	PartNight     = "night"
	PartDawn      = "dawn"
	PartMorning   = "morning"
	PartMidday    = "midday"
	PartAfternoon = "afternoon"
	PartEvening   = "evening"
)

// Clock is one moment of story time, broken down for display.
type Clock struct {
	Minutes int `json:"minutes"`
	// Day counts from 1.
	Day    int    `json:"day"`
	Hour   int    `json:"hour"`
	Minute int    `json:"minute"`
	Part   string `json:"part"`
	// Date is the calendar date (YYYY-MM-DD) when the world has a calendar, else "".
	Date string `json:"date"`
	// CalendarStart is the date of day 1, or "".
	CalendarStart string `json:"calendarStart"`
}

// At breaks minutes down. calendarStart is the date of day 1, or "" for numbered days; an
// unparseable one is treated as "".
func At(minutes int, calendarStart string) Clock {
	if minutes < 0 {
		minutes = 0
	}
	c := Clock{
		Minutes: minutes,
		Day:     minutes/MinutesPerDay + 1,
		Hour:    minutes % MinutesPerDay / 60,
		Minute:  minutes % 60,
	}
	c.Part = PartOf(c.Hour)
	if start, err := ParseDate(calendarStart); err == nil && !start.IsZero() {
		c.CalendarStart = calendarStart
		c.Date = start.AddDate(0, 0, c.Day-1).Format(DateLayout)
	}
	return c
}

// PartOf names the part of the day an hour falls in.
func PartOf(hour int) string {
	switch {
	case hour < 5:
		return PartNight
	case hour < 7:
		return PartDawn
	case hour < 12:
		return PartMorning
	case hour < 14:
		return PartMidday
	case hour < 18:
		return PartAfternoon
	case hour < 22:
		return PartEvening
	}
	return PartNight
}

// ParseDate reads a calendar start date. "" is valid and means no calendar (the zero time).
func ParseDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(DateLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("calendar date %q is not YYYY-MM-DD", s)
	}
	return t, nil
}

// String describes the moment in English, for prompts: "Day 3, 14:20 (afternoon)", or with a
// calendar "Tuesday 14 March 1892, 14:20 (afternoon)".
func (c Clock) String() string {
	hm := fmt.Sprintf("%02d:%02d (%s)", c.Hour, c.Minute, c.Part)
	if c.Date != "" {
		if t, err := time.Parse(DateLayout, c.Date); err == nil {
			return fmt.Sprintf("%s %d %s %d, %s", t.Weekday(), t.Day(), t.Month(), t.Year(), hm)
		}
	}
	return fmt.Sprintf("Day %d, %s", c.Day, hm)
}

// Duration describes a span of story time in English: "10 minutes", "1 hour 30 minutes",
// "2 days 3 hours".
func Duration(minutes int) string {
	if minutes <= 0 {
		return "no time"
	}
	d, h, m := minutes/MinutesPerDay, minutes%MinutesPerDay/60, minutes%60
	var parts []string
	unit := func(n int, one, many string) {
		if n == 1 {
			parts = append(parts, "1 "+one)
		} else if n > 1 {
			parts = append(parts, fmt.Sprintf("%d %s", n, many))
		}
	}
	unit(d, "day", "days")
	unit(h, "hour", "hours")
	if d == 0 {
		unit(m, "minute", "minutes")
	}
	return strings.Join(parts, " ")
}

// Short describes the moment without minutes, for dating memories: "Day 3, afternoon", or with
// a calendar "14 March 1892, afternoon".
func (c Clock) Short() string {
	if c.Date != "" {
		if t, err := time.Parse(DateLayout, c.Date); err == nil {
			return fmt.Sprintf("%d %s %d, %s", t.Day(), t.Month(), t.Year(), c.Part)
		}
	}
	return fmt.Sprintf("Day %d, %s", c.Day, c.Part)
}
