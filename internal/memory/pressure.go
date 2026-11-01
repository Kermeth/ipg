package memory

import (
	"fmt"
	"strings"
)

// Pressure is what one character in the scene wants, for an agent describing the world
// rather than being that character.
//
// It exists because the Narrator could not push. Everything about what people want lived in
// the NPC's own digest, so the agent writing the scene knew the player's goal and nobody
// else's, and a world with no wants in it can only react.
type Pressure struct {
	Name string
	// Wants is the character's short-term goal, or their long-term one when there is no
	// short-term goal to report.
	Wants string
	// Blocked marks a want the world is currently frustrating. Worth saying: a blocked goal
	// is a character about to try something else.
	Blocked bool
	// NextStep is what they intend to do about it.
	NextStep string
	// Disposition is their feeling toward the player, -3..3.
	Disposition int
	// Closeness is how far past strangers they and the player are, 0..3. A separate clause
	// from the feeling because they are separate things: "distrusts Kess; is close to Kess" is
	// a person worth writing a scene about, and folding the two into one word would lose it.
	Closeness int
}

// Pressures renders the block, one line per character, in the order given.
//
// Third person throughout, and the player is NAMED in every line. The digest says "you
// distrust them" because it is spoken to the character; this is spoken to an agent looking at
// them from outside, and the same pronoun collision that governs every other prompt here
// applies with more force when three people are in the sentence.
//
// A character with nothing to want and no feeling about the player contributes nothing and is
// skipped: a line reading "Old Marrin —" is an invitation to invent a motive.
func Pressures(ps []Pressure, playerName string) string {
	if playerName == "" {
		playerName = "the player character"
	}
	lines := make([]string, 0, len(ps))
	for _, p := range ps {
		if line := pressureLine(p, playerName); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func pressureLine(p Pressure, playerName string) string {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return ""
	}

	var clauses []string
	if want := strings.TrimSpace(p.Wants); want != "" {
		if p.Blocked {
			// Said plainly rather than as a status word, because "blocked" is a state the
			// Narrator can spend and "goal_status: blocked" is a field name.
			clauses = append(clauses, "wants "+trimStop(want)+", and is not getting it")
		} else {
			clauses = append(clauses, "wants "+trimStop(want))
		}
	}
	if next := strings.TrimSpace(p.NextStep); next != "" {
		clauses = append(clauses, "next: "+trimStop(next))
	}
	if feeling := dispositionToward(p.Disposition, playerName); feeling != "" {
		clauses = append(clauses, feeling)
	}
	if near := closenessToward(p.Closeness, playerName); near != "" {
		clauses = append(clauses, near)
	}
	if len(clauses) == 0 {
		return ""
	}
	return fmt.Sprintf("%s — %s.", name, strings.Join(clauses, "; "))
}

// closenessToward renders how close somebody has become from outside them.
//
// Shares its bands with closenessWord through closenessBand, dispositionToward's arrangement
// and its reason. Strangers render as nothing at all, exactly as a neutral feeling does:
// almost everybody in a campaign is a stranger, and a clause saying so on every line of every
// pressure block is prompt spent announcing the default.
func closenessToward(v int, playerName string) string {
	switch closenessBand(v) {
	case bandFamiliar:
		return "is no longer a stranger to " + playerName
	case bandClose:
		return "is close to " + playerName
	case bandIntimate:
		return "is intimate with " + playerName
	default:
		return ""
	}
}

// dispositionToward renders a feeling from outside the character who holds it.
//
// Shares its bands with dispositionWord through dispositionBand, so the digest and the
// Narrator can never disagree about what a -2 is. Neutral renders as nothing at all: "has no
// strong feeling" is a line of prompt spent saying there is nothing to spend.
func dispositionToward(v int, playerName string) string {
	switch dispositionBand(v) {
	case bandHates:
		return "hates " + playerName
	case bandDistrusts:
		return "distrusts " + playerName
	case bandWary:
		return "is wary of " + playerName
	case bandWarm:
		return "is warm toward " + playerName
	case bandTrusts:
		return "trusts " + playerName
	case bandDevoted:
		return "is devoted to " + playerName
	default:
		return ""
	}
}

// trimStop drops a trailing full stop so a clause can be joined with others without
// punctuation piling up mid-sentence.
func trimStop(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), ".")
}
