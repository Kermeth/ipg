package prompt

import (
	"strings"

	"ipg/internal/llm"
)

// PickInput is what the speaker pick sees: who could answer and the last few lines.
type PickInput struct {
	PlayerName string
	// Candidates are the present characters who could answer. The narrator is always added.
	Candidates []Character
	Recent     []Line // oldest first; a handful is enough
}

// PickRequest is one short, constrained call.
type PickRequest struct {
	Messages []llm.Message
	// Grammar restricts the answer to one of Names (KoboldCpp/llama.cpp); ignored elsewhere,
	// which is why ParsePick tolerates prose around the name.
	Grammar string
	// Names are the valid answers in order; the narrator is last.
	Names []string
}

// PickMaxTokens is enough for any name.
const PickMaxTokens = 16

// BuildPick assembles the speaker-pick call.
func BuildPick(in PickInput) PickRequest {
	names := make([]string, 0, len(in.Candidates)+1)
	var cast strings.Builder
	for _, c := range in.Candidates {
		names = append(names, c.Name)
		cast.WriteString("- " + c.Name)
		if s := firstSentence(Expand(c.Description, Vars{"char": c.Name, "user": in.PlayerName})); s != "" {
			cast.WriteString(": " + s)
		}
		cast.WriteString("\n")
	}
	names = append(names, NarratorName)
	cast.WriteString("- " + NarratorName + ": describes the world, events, and anyone without a card\n")

	var transcript strings.Builder
	for _, l := range in.Recent {
		name := l.Name
		if name == "" && l.Role == LineNarrator {
			name = NarratorName
		}
		if name == "" && l.Role == LinePlayer {
			name = in.PlayerName
		}
		transcript.WriteString(name + ": " + strings.TrimSpace(l.Content) + "\n")
	}

	system := "You direct a roleplay. Decide who should respond to " + in.PlayerName +
		"'s latest message. Pick the character it is addressed to, or the one with the most " +
		"reason to react. Pick " + NarratorName + " when the message is an action on the world, " +
		"a question about the surroundings, or addressed to nobody present. Answer with the name only."
	user := "Characters who can respond:\n" + cast.String() + "\nRecent lines:\n" + transcript.String() +
		"\nWho responds next? Answer with exactly one name from: " + strings.Join(names, ", ") + "."

	alts := make([]string, len(names))
	for i, n := range names {
		alts[i] = gbnfLiteral(n)
	}
	return PickRequest{
		Messages: []llm.Message{{Role: llm.RoleSystem, Content: system}, {Role: llm.RoleUser, Content: user}},
		Grammar:  "root ::= " + strings.Join(alts, " | "),
		Names:    names,
	}
}

// ParsePick finds which name an answer chose, or -1. Exact match first, then the earliest
// mention, because a model without the grammar may wrap the name in a sentence.
func ParsePick(answer string, names []string) int {
	a := strings.ToLower(strings.Trim(strings.TrimSpace(answer), `"'.*:`))
	for i, n := range names {
		if a == strings.ToLower(n) {
			return i
		}
	}
	best, at := -1, len(a)+1
	for i, n := range names {
		if j := strings.Index(a, strings.ToLower(n)); j >= 0 && j < at {
			best, at = i, j
		}
	}
	return best
}

// gbnfLiteral quotes a string as a GBNF terminal.
func gbnfLiteral(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + r.Replace(s) + `"`
}

// NextInput is what the "who speaks next" pick sees in a conversation between characters.
type NextInput struct {
	PlayerName string
	// Candidates are the characters who may speak next (the last speaker excluded).
	Candidates []Character
	// AllowPlayer offers the player as an answer, meaning "stop: it is the player's turn".
	AllowPlayer bool
	Recent      []Line
}

// BuildNext assembles the pick that keeps a conversation between characters going. Names
// holds the candidates, then the player when allowed.
func BuildNext(in NextInput) PickRequest {
	names := make([]string, 0, len(in.Candidates)+1)
	var cast strings.Builder
	for _, c := range in.Candidates {
		names = append(names, c.Name)
		cast.WriteString("- " + c.Name)
		if s := firstSentence(Expand(c.Description, Vars{"char": c.Name, "user": in.PlayerName})); s != "" {
			cast.WriteString(": " + s)
		}
		cast.WriteString("\n")
	}
	if in.AllowPlayer {
		names = append(names, in.PlayerName)
		cast.WriteString("- " + in.PlayerName + ": the user's character; pick them when someone has just asked them " +
			"something, the talk has turned to them, or the exchange has run its course\n")
	}
	var transcript strings.Builder
	for _, l := range in.Recent {
		name := l.Name
		if name == "" && l.Role == LineNarrator {
			name = NarratorName
		}
		if name == "" && l.Role == LinePlayer {
			name = in.PlayerName
		}
		transcript.WriteString(name + ": " + strings.TrimSpace(l.Content) + "\n")
	}
	system := "You direct a roleplay scene where characters talk among themselves. Decide who speaks next: " +
		"the character the last line was aimed at, or the one with the most reason to react. Answer with the name only."
	user := "Who can speak next:\n" + cast.String() + "\nRecent lines:\n" + transcript.String() +
		"\nWho speaks next? Answer with exactly one name from: " + strings.Join(names, ", ") + "."
	alts := make([]string, len(names))
	for i, n := range names {
		alts[i] = gbnfLiteral(n)
	}
	return PickRequest{
		Messages: []llm.Message{{Role: llm.RoleSystem, Content: system}, {Role: llm.RoleUser, Content: user}},
		Grammar:  "root ::= " + strings.Join(alts, " | "),
		Names:    names,
	}
}
