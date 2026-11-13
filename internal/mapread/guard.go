package mapread

import (
	"math"
	"strings"
)

// Thresholds for an answer that looks invented. Measured: a model that cannot read the labels
// lists made-up names in alphabetical order and gives many of them one point.
const (
	// stackedAt is how many readings on one point make an answer suspicious; stackCell is the
	// size of that point, on the 0-Scale axes.
	stackedAt = 3
	stackCell = 10.0
	// sortedFrom is how many names in a row in alphabetical order make an answer suspicious.
	// Real readings follow the picture, not the alphabet: eight in order by chance is 1 in
	// 40320.
	sortedFrom = 8
)

// Why an answer was thrown away.
const (
	ReasonStacked = "stacked"
	ReasonSorted  = "sorted"
)

// Suspicious says a section's answer looks invented rather than read, and why: many names on
// one point, or a long run of names in alphabetical order. Readings outside the axes are
// ignored here (Merge drops them).
func Suspicious(readings []Reading) (bool, string) {
	cells := map[[2]int]int{}
	for _, r := range readings {
		if !inRange(r) {
			continue
		}
		c := [2]int{int(math.Floor(r.X / stackCell)), int(math.Floor(r.Y / stackCell))}
		if cells[c]++; cells[c] >= stackedAt {
			return true, ReasonStacked
		}
	}
	run, prev := 0, ""
	for _, r := range readings {
		n := strings.ToLower(strings.TrimSpace(r.Name))
		if n == "" {
			continue
		}
		if run > 0 && n >= prev {
			run++
		} else {
			run = 1
		}
		if run >= sortedFrom {
			return true, ReasonSorted
		}
		prev = n
	}
	return false, ""
}

// inRange says a reading lies on the section's axes.
func inRange(r Reading) bool {
	return r.X >= 0 && r.X <= Scale && r.Y >= 0 && r.Y <= Scale && !math.IsNaN(r.X) && !math.IsNaN(r.Y)
}
