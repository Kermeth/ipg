// Package dice is the app's light resolution system: 2d6 in three bands, a small modifier
// from difficulty and the roller's own strengths and weaknesses, and the inline marker the
// model writes to ask for a roll. Go rolls; the model only asks and narrates. Pure.
package dice

import (
	"fmt"
	"regexp"
	"strings"
)

// Bands.
const (
	Hit     = "hit"     // 10+: it works
	Partial = "partial" // 7-9: it works, at a cost
	Miss    = "miss"    // 6-: it fails
)

// Difficulties and what they add.
var difficulty = map[string]int{"easy": 1, "normal": 0, "hard": -1}

// MaxTags caps what strengths and weaknesses can add together, either way.
const MaxTags = 2

// BandOf names the band a total falls in.
func BandOf(total int) string {
	switch {
	case total >= 10:
		return Hit
	case total >= 7:
		return Partial
	}
	return Miss
}

// Meaning tells the model how to narrate a band.
func Meaning(band string) string {
	switch band {
	case Hit:
		return "it works as intended"
	case Partial:
		return "it works, but with a cost, a complication or a hard choice"
	}
	return "it fails, and the situation gets worse"
}

// Label is a band in words, for the transcript.
func Label(band string) string {
	switch band {
	case Hit:
		return "success"
	case Partial:
		return "success at a cost"
	}
	return "failure"
}

// Roll derives two dice from the world seed, the message index and the roll's ordinal within
// that message. Nothing is stored: the same inputs always roll the same, so regenerating a
// reply can never reroll it.
func Roll(seed uint64, idx, ordinal int) [2]int {
	x := splitmix(seed ^ splitmix(uint64(idx)<<20^uint64(ordinal)))
	return [2]int{int(x%6) + 1, int((x>>32)%6) + 1}
}

func splitmix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// Part is one contribution to a modifier.
type Part struct {
	Label string `json:"label"`
	Value int    `json:"value"`
}

// Check is a roll about to be made: who, what, and the modifier with its parts.
type Check struct {
	Who        string `json:"who"`
	Action     string `json:"action"`
	Difficulty string `json:"difficulty"`
	Modifier   int    `json:"modifier"`
	Parts      []Part `json:"parts"`
}

// NewCheck works out the modifier. tags are what the model said applies; only those that match
// one of the roller's own strengths (+1) or weaknesses (-1) count, and together they are
// capped at ±MaxTags.
func NewCheck(who, action, diff string, tags, strengths, weaknesses []string) Check {
	diff = strings.ToLower(strings.TrimSpace(diff))
	if _, ok := difficulty[diff]; !ok {
		diff = "normal"
	}
	c := Check{Who: who, Action: action, Difficulty: diff}
	if v := difficulty[diff]; v != 0 {
		c.Parts = append(c.Parts, Part{Label: diff, Value: v})
	}
	seen := map[string]bool{}
	tagSum := 0
	for _, t := range tags {
		if s, ok := match(t, strengths); ok && !seen[s] {
			seen[s] = true
			c.Parts = append(c.Parts, Part{Label: s, Value: 1})
			tagSum++
		} else if w, ok := match(t, weaknesses); ok && !seen[w] {
			seen[w] = true
			c.Parts = append(c.Parts, Part{Label: w, Value: -1})
			tagSum--
		}
	}
	c.Modifier = difficulty[diff] + min(max(tagSum, -MaxTags), MaxTags)
	return c
}

// match finds the roller's tag a named tag refers to: equal ignoring case, or either
// containing the other ("swords" and "swordplay" do not match, "sword" and "swordplay" do).
func match(tag string, own []string) (string, bool) {
	t := strings.ToLower(strings.TrimSpace(tag))
	if len(t) < 3 {
		return "", false
	}
	for _, o := range own {
		l := strings.ToLower(strings.TrimSpace(o))
		if l == "" {
			continue
		}
		if l == t || strings.Contains(l, t) || strings.Contains(t, l) {
			return o, true
		}
	}
	return "", false
}

// Result is a roll made.
type Result struct {
	Check
	Dice  [2]int `json:"dice"`
	Total int    `json:"total"`
	Band  string `json:"band"`
}

// Resolve rolls a check.
func Resolve(c Check, seed uint64, idx, ordinal int) Result {
	d := Roll(seed, idx, ordinal)
	total := d[0] + d[1] + c.Modifier
	return Result{Check: c, Dice: d, Total: total, Band: BandOf(total)}
}

// RollPrefix starts every roll line in the transcript, so the UI can show it as a roll.
const RollPrefix = "[🎲 "

// Spanish words a roll line uses in a Spanish story (see LineIn): the model reads the line in
// the history and memory extracts it, so an English one pulls both toward English.
var (
	spanishDifficulty = map[string]string{"easy": "fácil", "normal": "normal", "hard": "difícil"}
	spanishLabel      = map[string]string{Hit: "éxito", Partial: "éxito con un coste", Miss: "fallo"}
)

// Line records a roll in the transcript, readable by the model and the player:
// "[🎲 Aria — pick the lock (hard): 4 + 3 (−1) = 6, failure]". The dice, then the modifier in
// brackets, so the two never read as three dice.
func (r Result) Line() string { return r.LineIn("") }

// LineIn is Line in the story's language: "Spanish" words the difficulty and the band in
// Spanish ("(difícil): 4 + 3 (−1) = 6, fallo"); anything else is English. ParseRollLine reads
// both.
func (r Result) LineIn(lang string) string {
	mod := ""
	if r.Modifier > 0 {
		mod = fmt.Sprintf(" (+%d)", r.Modifier)
	} else if r.Modifier < 0 {
		mod = fmt.Sprintf(" (−%d)", -r.Modifier)
	}
	diff, label := r.Difficulty, Label(r.Band)
	if lang == "Spanish" {
		if d, ok := spanishDifficulty[diff]; ok {
			diff = d
		}
		label = spanishLabel[r.Band]
	}
	return fmt.Sprintf("%s%s — %s (%s): %d + %d%s = %d, %s]", RollPrefix, r.Who, r.Action, diff,
		r.Dice[0], r.Dice[1], mod, r.Total, label)
}

// BackOffLine records a roll the player declined.
func BackOffLine(who, action string) string { return BackOffLineIn(who, action, "") }

// BackOffLineIn is BackOffLine in the story's language (see LineIn).
func BackOffLineIn(who, action, lang string) string {
	if lang == "Spanish" {
		return fmt.Sprintf("%s%s se echa atrás: %s]", RollPrefix, who, action)
	}
	return fmt.Sprintf("%s%s backs off from: %s]", RollPrefix, who, action)
}

// Odds are the chances of each band at a modifier, in percent (they sum to 100).
type Odds struct {
	Hit     int `json:"hit"`
	Partial int `json:"partial"`
	Miss    int `json:"miss"`
}

// OddsFor counts the 36 outcomes of 2d6.
func OddsFor(mod int) Odds {
	var n [3]int
	for a := 1; a <= 6; a++ {
		for b := 1; b <= 6; b++ {
			switch BandOf(a + b + mod) {
			case Hit:
				n[0]++
			case Partial:
				n[1]++
			default:
				n[2]++
			}
		}
	}
	hit := (n[0]*100 + 18) / 36
	partial := (n[1]*100 + 18) / 36
	return Odds{Hit: hit, Partial: partial, Miss: 100 - hit - partial}
}

// Marker is a roll the model asked for.
type Marker struct {
	Who        string
	Action     string
	Difficulty string
	Tags       []string
}

// markerRe finds a roll marker; the closing brackets are optional because "]]" is sent as a
// stop sequence, and servers leave a stop sequence out of the text.
var markerRe = regexp.MustCompile(`(?is)\[\[\s*roll\s*:(.*?)(\]\]|$)`)

// Split finds the first roll marker in a reply: the prose before it, the marker, and whether
// there was one. Anything after the marker is dropped: the reply stops where the dice decide.
func Split(text string) (string, Marker, bool) {
	loc := markerRe.FindStringSubmatchIndex(text)
	if loc == nil {
		return text, Marker{}, false
	}
	body := text[loc[2]:loc[3]]
	fields := strings.Split(body, "|")
	get := func(i int) string {
		if i < len(fields) {
			return strings.Join(strings.Fields(fields[i]), " ")
		}
		return ""
	}
	m := Marker{Who: get(0), Action: get(1), Difficulty: strings.ToLower(get(2))}
	for _, t := range strings.Split(get(3), ",") {
		if t = strings.TrimSpace(t); t != "" && !strings.EqualFold(t, "none") {
			m.Tags = append(m.Tags, t)
		}
	}
	if m.Action == "" {
		m.Action = "try their luck"
	}
	return strings.TrimRight(text[:loc[0]], " \t\r\n"), m, true
}

// Unfinished reports whether text ends inside what could still become a marker, so a stream
// can hold it back rather than show half a marker.
func Unfinished(text string) bool {
	i := strings.LastIndex(text, "[[")
	return i >= 0 && !strings.Contains(text[i:], "]]")
}

// Strip removes every marker from text: a continuation after a roll may not ask for another.
func Strip(text string) string {
	return strings.TrimSpace(markerRe.ReplaceAllString(text, ""))
}

// Match finds which of own a named tag refers to, by the rule rolls use (see match).
func Match(tag string, own []string) (string, bool) { return match(tag, own) }

// rollLine reads a Line back, in either language: who, action, then the band's label at the end.
var rollLine = regexp.MustCompile(`^\[🎲 (.+?) — (.+) \([\p{L} ]+\): \d+ \+ \d+(?: \([+−]\d+\))? = -?\d+, (.+)\]$`)

// ParseRollLine reads who rolled for what and the band from a roll line (see Line and
// LineIn). A backed-off roll, or anything else, is not one.
func ParseRollLine(s string) (who, action, band string, ok bool) {
	m := rollLine.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", "", "", false
	}
	for _, b := range []string{Hit, Partial, Miss} {
		if m[3] == Label(b) || m[3] == spanishLabel[b] {
			return m[1], m[2], b, true
		}
	}
	return "", "", "", false
}
