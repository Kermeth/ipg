// Package canon assembles authored world rules and faction tenets into the block that
// leads every prompt.
//
// Pure: it takes entries and a token counter and returns text. It never touches the
// database or the network, so budget behaviour is testable without either.
package canon

import (
	"fmt"
	"sort"
	"strings"
)

// Entry is one piece of canon competing for room in the prompt.
type Entry struct {
	// Kind is the world-rule kind, or "tenet" for a faction's article.
	Kind string `json:"kind"`
	Text string `json:"text"`
	// Weight orders inclusion, 1..5, heaviest first.
	Weight int `json:"weight"`
	// Source is the faction name for a tenet, empty for a world rule.
	Source string `json:"source"`
}

// Block is the rendered canon plus the accounting the authoring UI shows.
type Block struct {
	Text     string `json:"text"`
	Tokens   int    `json:"tokens"`
	Budget   int    `json:"budget"`
	Included int    `json:"included"`
	// Omitted counts entries that did not fit. Anything above zero means the player is
	// writing canon the model will never see, which the UI must surface rather than hide.
	Omitted int `json:"omitted"`
}

// OverBudget reports whether canon had to be trimmed.
func (b Block) OverBudget() bool { return b.Omitted > 0 }

// Counter measures text in tokens. Backed by KoboldCpp's tokeniser when a server is
// reachable, and by Estimate otherwise.
type Counter func(string) (int, error)

// Estimate approximates tokens from character count for when no server is available.
//
// Deliberately pessimistic at ~3.5 characters per token: under-estimating would let canon
// silently overrun the real budget and push memory out of the prompt, whereas
// over-estimating merely trims one entry early.
func Estimate(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	return (len(s)*10)/35 + 1, nil
}

// Build renders canon under a token budget, heaviest entries first.
//
// Ties are broken by the order given, so the caller controls precedence within a weight.
// An entry that does not fit is skipped rather than truncated — half a world rule is worse
// than none, since it can read as a contradiction of the rule it came from.
func Build(entries []Entry, budget int, count Counter) (Block, error) {
	if count == nil {
		count = Estimate
	}
	block := Block{Budget: budget}
	if len(entries) == 0 || budget <= 0 {
		block.Omitted = len(entries)
		return block, nil
	}

	ordered := make([]Entry, len(entries))
	copy(ordered, entries)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Weight > ordered[j].Weight
	})

	var lines []string
	used := 0
	for _, e := range ordered {
		line := render(e)
		n, err := count(line)
		if err != nil {
			return Block{}, fmt.Errorf("counting tokens: %w", err)
		}
		if used+n > budget {
			block.Omitted++
			continue
		}
		lines = append(lines, line)
		used += n
		block.Included++
	}

	block.Text = strings.Join(lines, "\n")
	block.Tokens = used
	return block, nil
}

// render formats one entry for the prompt. Kind is included because "this is a law of the
// world" and "this is a tone note" ask for different things from the model.
func render(e Entry) string {
	text := strings.TrimSpace(e.Text)
	if e.Source != "" {
		return fmt.Sprintf("- [%s: %s] %s", e.Kind, e.Source, text)
	}
	return fmt.Sprintf("- [%s] %s", e.Kind, text)
}
