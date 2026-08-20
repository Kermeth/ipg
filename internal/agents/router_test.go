package agents

import "testing"

// A router that names someone who is not there would put words in an absent character's
// mouth, so an unmatched target must fall back to narration.
func TestContainsFoldMatchesPresentCharacters(t *testing.T) {
	present := []string{"Torvin", "the barkeep"}

	for _, name := range []string{"Torvin", "torvin", "  TORVIN  ", "the barkeep"} {
		if !containsFold(present, name) {
			t.Errorf("%q should match a present character", name)
		}
	}
	for _, name := range []string{"", "Aria", "the smith"} {
		if containsFold(present, name) {
			t.Errorf("%q should not match", name)
		}
	}
}
