package prompt

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"ipg/internal/llm"
)

// A scene summary is the chapter layer above events: a few sentences on what an ended scene
// changed, written from its events (never from the transcript) and witnessed like them. It
// rides at the top of the recent block, so a finished scene costs one line there instead of
// all its events.

// SummaryInput is one scene to summarise.
type SummaryInput struct {
	PlayerName string
	Place      string
	// From and To are the story times of its first and last events, in words, or "".
	From string
	To   string
	// Witnesses are the people the summary is for: the player and everyone who saw the whole
	// scene as the player did.
	Witnesses []string
	// Events are the scene as the player saw it, oldest first.
	Events []SummaryEvent
	// KnownPeople is the cast, so the summary can be kept to the people of the scene.
	KnownPeople []string
}

// SummaryEvent is one event fed to a summary.
type SummaryEvent struct {
	Text       string
	Characters []string
}

// Summary is a parsed summary.
type Summary struct {
	Text     string   `json:"summary"`
	Keywords []string `json:"keywords"`
}

// Limits on a summary.
const (
	SummaryMaxTokens = 260
	MaxSummaryChars  = 600
	MaxSummaryKeys   = 8
	// MinSummaryEvents is the fewest events a scene needs to be worth a summary; smaller
	// scenes fit the recent block as they are.
	MinSummaryEvents = 4
)

// BuildSummary assembles the call and its grammar.
func BuildSummary(in SummaryInput) ([]llm.Message, string) {
	var texts []string
	for _, e := range in.Events {
		texts = append(texts, e.Text)
	}
	lang := StoryLanguage(texts...)
	system := strings.Join([]string{
		"You keep the long-term memory of a roleplay. Below are the events of one finished scene, in order. " +
			"Summarise the scene as JSON, " + inLanguage(lang, "in the language the events are written in") +
			" (summary and keywords alike; names stay exactly as written).",
		"- summary: 2 to 4 sentences, past tense, third person, with names (write " + in.PlayerName + ", never \"you\"). " +
			"Say what changed: decisions, revelations, promises, bargains, injuries, and how people now stand with each other. " +
			"Do not retell every step, and add nothing the events do not say.",
		"- keywords: up to 6 words someone might later search for this scene by.",
	}, "\n")
	var u strings.Builder
	if in.Place != "" {
		u.WriteString("Place: " + in.Place + "\n")
	}
	switch {
	case in.From != "" && in.To != "" && in.From != in.To:
		u.WriteString("Time: " + in.From + " to " + in.To + "\n")
	case in.To != "":
		u.WriteString("Time: " + in.To + "\n")
	}
	u.WriteString("There: " + strings.Join(in.Witnesses, ", ") + "\n\nEvents:\n")
	for _, e := range in.Events {
		u.WriteString("- " + e.Text + "\n")
	}
	u.WriteString("\nAnswer with the JSON object only." + languageReminder(lang))
	grammar := strings.Join([]string{
		`root ::= "{" ws "\"summary\":" ws str "," ws "\"keywords\":" ws strs ws "}"`,
		`strs ::= "[" ws ( str ( "," ws str )* )? ws "]"`,
		`str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""`,
		`ws ::= [ \t\n]*`,
	}, "\n")
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, grammar
}

// sentenceEnd splits prose after ., ! or ? (and a closing quote) followed by a space.
var sentenceEnd = regexp.MustCompile(`([.!?]["”’']?)\s+`)

// ParseSummary reads the answer as untrusted text. JSON is expected; plain prose is taken as
// the summary. A sentence naming someone of the cast who is neither a witness nor in the
// events is dropped (a small model invents who was there), and the text is clipped. An empty
// summary means the scene gets none.
func ParseSummary(answer string, in SummaryInput) Summary {
	s := strings.TrimSpace(answer)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
	var raw Summary
	if i := strings.Index(s, "{"); i >= 0 {
		body := s[i:]
		if json.Unmarshal([]byte(body), &raw) != nil {
			if j := strings.LastIndex(body, "}"); j < 0 || json.Unmarshal([]byte(body[:j+1]), &raw) != nil {
				_ = json.Unmarshal([]byte(llm.CloseJSON(body)), &raw)
			}
		}
	} else {
		raw.Text = s
	}

	allowed := map[string]bool{}
	for _, n := range append(append([]string{in.PlayerName}, in.Witnesses...), eventPeople(in)...) {
		allowed[strings.ToLower(strings.TrimSpace(n))] = true
	}
	var strangers []*regexp.Regexp
	for _, n := range in.KnownPeople {
		if allowed[strings.ToLower(strings.TrimSpace(n))] || strings.TrimSpace(n) == "" {
			continue
		}
		// Someone the events name is part of the scene, whatever their characters list says.
		re, named := nameRegexp(n), false
		for _, e := range in.Events {
			named = named || re.MatchString(e.Text)
		}
		if !named {
			strangers = append(strangers, re)
		}
	}
	text := strings.Join(strings.Fields(raw.Text), " ")
	var kept []string
	for _, sent := range splitSentences(text) {
		named := false
		for _, re := range strangers {
			named = named || re.MatchString(sent)
		}
		if !named {
			kept = append(kept, sent)
		}
	}
	text = strings.Join(kept, " ")
	if r := []rune(text); len(r) > MaxSummaryChars {
		text = string(r[:MaxSummaryChars])
		if i := strings.LastIndexAny(text, ".!?"); i > MaxSummaryChars/2 {
			text = text[:i+1]
		}
	}
	out := Summary{Text: strings.TrimSpace(text)}
	seen := map[string]bool{}
	for _, k := range raw.Keywords {
		k = strings.TrimSpace(k)
		if k == "" || seen[strings.ToLower(k)] || len(out.Keywords) == MaxSummaryKeys {
			continue
		}
		seen[strings.ToLower(k)] = true
		out.Keywords = append(out.Keywords, k)
	}
	return out
}

func eventPeople(in SummaryInput) []string {
	var out []string
	for _, e := range in.Events {
		out = append(out, e.Characters...)
	}
	return out
}

// nameRegexp matches a person by their full name or, for a name of several words, the first
// (as people are called in prose), as whole words, with namedIn's rule for case: a name
// written with a capital needs one ("mira", the verb, is not Mira).
func nameRegexp(name string) *regexp.Regexp {
	alts := []string{properName(strings.TrimSpace(name))}
	if f := strings.Fields(name); len(f) > 1 && len([]rune(f[0])) >= 3 {
		alts = append(alts, properName(f[0]))
	}
	return regexp.MustCompile(`(^|[^\pL\pN])(` + strings.Join(alts, "|") + `)($|[^\pL\pN])`)
}

// properName is a pattern for a name: its capital as written, the rest in any case.
func properName(name string) string {
	first, size := utf8.DecodeRuneInString(name)
	if size == 0 || !unicode.IsUpper(first) {
		return "(?i:" + regexp.QuoteMeta(name) + ")"
	}
	return regexp.QuoteMeta(name[:size]) + "(?i:" + regexp.QuoteMeta(name[size:]) + ")"
}

func splitSentences(text string) []string {
	if text == "" {
		return nil
	}
	marked := sentenceEnd.ReplaceAllString(text, "$1\x00")
	var out []string
	for _, s := range strings.Split(marked, "\x00") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
