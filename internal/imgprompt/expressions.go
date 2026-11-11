package imgprompt

import "strings"

// expressionTags are the tags that draw each of SillyTavern's 28 expression labels. No set is
// contained in another (TestExpressionSetsAreDistinct), so LabelOf can tell them apart from a
// finished image's prompt. None holds "|", "{" or "}", which dynamic prompts read.
var expressionTags = map[string][]string{
	"admiration":     {"admiration", "sparkling eyes", "light smile"},
	"amusement":      {"amused", "smirk"},
	"anger":          {"angry", "frown", "clenched teeth"},
	"annoyance":      {"annoyed", "furrowed brow", "pout"},
	"approval":       {"approving", "light smile", "nod"},
	"caring":         {"caring", "gentle smile", "soft gaze"},
	"confusion":      {"confused", "head tilt", "raised eyebrow"},
	"curiosity":      {"curious", "head tilt", "wide eyes"},
	"desire":         {"seductive smile", "half-closed eyes", "blush", "parted lips"},
	"disappointment": {"disappointed", "frown", "looking down"},
	"disapproval":    {"disapproving", "frown", "narrowed eyes"},
	"disgust":        {"disgust", "wrinkled nose", "frown"},
	"embarrassment":  {"embarrassed", "blush", "looking away"},
	"excitement":     {"excited", "sparkling eyes", "open mouth", "smile"},
	"fear":           {"scared", "wide eyes", "trembling", "sweat"},
	"gratitude":      {"grateful", "smile", "closed eyes"},
	"grief":          {"crying", "tears", "sad"},
	"joy":            {"happy", "smile", "open mouth"},
	"love":           {"loving", "blush", "gentle smile"},
	"nervousness":    {"nervous", "sweatdrop", "wavy mouth"},
	"neutral":        {"expressionless", "closed mouth"},
	"optimism":       {"hopeful", "light smile", "looking up"},
	"pride":          {"smug", "confident"},
	"realization":    {"realization", "wide eyes", "parted lips"},
	"relief":         {"relieved", "light smile", "closed eyes"},
	"remorse":        {"guilty", "looking down", "frown"},
	"sadness":        {"sad", "frown", "tears"},
	"surprise":       {"surprised", "wide eyes", "open mouth"},
}

// ExpressionLabels are SillyTavern's labels, in its own order.
var ExpressionLabels = []string{
	"admiration", "amusement", "anger", "annoyance", "approval", "caring", "confusion", "curiosity",
	"desire", "disappointment", "disapproval", "disgust", "embarrassment", "excitement", "fear",
	"gratitude", "grief", "joy", "love", "nervousness", "neutral", "optimism", "pride",
	"realization", "relief", "remorse", "sadness", "surprise",
}

// ExpressionTags are the tags that draw a label; a label of the user's own is its own tag, and
// "" is none.
func ExpressionTags(label string) []string {
	label = Tag(label)
	if label == "" {
		return nil
	}
	if t, ok := expressionTags[label]; ok {
		return t
	}
	return []string{label}
}

// LabelOf finds which of labels an image was made for, from the prompt it carries: the label
// all of whose tags the prompt holds, the one with the most if several do. "" when none does,
// or when two match equally.
func LabelOf(prompt string, labels []string) string {
	have := map[string]bool{}
	for _, t := range Split(strings.NewReplacer("{", ",", "}", ",", "|", ",").Replace(prompt)) {
		have[t] = true
	}
	best, bestN, tie := "", 0, false
	for _, l := range labels {
		tags := ExpressionTags(l)
		if len(tags) == 0 {
			continue
		}
		all := true
		for _, t := range tags {
			all = all && have[t]
		}
		switch {
		case !all:
		case len(tags) > bestN:
			best, bestN, tie = Tag(l), len(tags), false
		case len(tags) == bestN:
			tie = true
		}
	}
	if tie {
		return ""
	}
	return best
}
