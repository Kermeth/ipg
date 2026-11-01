package preset

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ErrNotAPreset means the JSON is not a SillyTavern chat-completion preset.
var ErrNotAPreset = errors.New("not a chat-completion preset")

// Import limits. A preset is a file from somebody else.
const (
	maxImportBytes = 4 << 20
	maxBlocks      = 400
	// maxImportReply caps the reply length an import may set: presets written for hosted
	// models ask for 8k-token replies, which would leave a 16k local window half empty.
	maxImportReply = 1200
)

// Warning codes, translated by the frontend as "presetWarn.<code>".
const (
	WarnUnsupportedMacros = "unsupportedMacros" // Detail: comma-separated block names
	WarnContextIgnored    = "contextIgnored"    // Detail: the preset's context size
	WarnReplyClamped      = "replyClamped"      // Detail: the preset's reply length
	WarnAddedAppMarkers   = "addedAppMarkers"   // Detail: count
)

// Warning is something the import changed or could not carry over.
type Warning struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

type stPrompt struct {
	Identifier        string `json:"identifier"`
	Name              string `json:"name"`
	Role              string `json:"role"`
	Content           string `json:"content"`
	Marker            bool   `json:"marker"`
	InjectionPosition int    `json:"injection_position"`
	InjectionDepth    int    `json:"injection_depth"`
	Enabled           *bool  `json:"enabled"`
}

type stOrder struct {
	CharacterID json.RawMessage `json:"character_id"`
	Order       []struct {
		Identifier string `json:"identifier"`
		Enabled    bool   `json:"enabled"`
	} `json:"order"`
}

type stPreset struct {
	Temperature       *float64   `json:"temperature"`
	TopP              *float64   `json:"top_p"`
	TopK              *float64   `json:"top_k"`
	MinP              *float64   `json:"min_p"`
	FrequencyPenalty  *float64   `json:"frequency_penalty"`
	PresencePenalty   *float64   `json:"presence_penalty"`
	RepetitionPenalty *float64   `json:"repetition_penalty"`
	MaxTokens         int        `json:"openai_max_tokens"`
	MaxContext        int        `json:"openai_max_context"`
	Prompts           []stPrompt `json:"prompts"`
	PromptOrder       []stOrder  `json:"prompt_order"`
	Impersonation     string     `json:"impersonation_prompt"`
	ContinueNudge     string     `json:"continue_nudge_prompt"`
	ContinuePrefill   bool       `json:"continue_prefill"`
}

var (
	// stateMacro finds macros this app does not run: ST's chat variables and conditionals.
	stateMacro = regexp.MustCompile(`(?i)\{\{\s*/?(setvar|getvar|addvar|incvar|decvar|setglobalvar|getglobalvar|if|else)\b`)
	pickLabel  = regexp.MustCompile(`(?i)\[\s*pick\s*1\s*:?\s*([^\]]*)\]`)
	headerRule = regexp.MustCompile(`[═━─=]{3,}`)
)

// stIdentifiers maps SillyTavern's built-in identifiers to how this app treats them. The four
// with content are ordinary blocks; the rest are markers this app fills.
var stMarkers = map[string]bool{
	MarkerWorldInfoBefore: true, MarkerPersonaDescription: true, MarkerCharDescription: true,
	MarkerCharPersonality: true, MarkerScenario: true, MarkerWorldInfoAfter: true,
	MarkerDialogueExamples: true, MarkerChatHistory: true,
}

// Import reads a SillyTavern chat-completion preset. name is used when the file carries none
// (ST stores the name only in the file name).
func Import(data []byte, name string) (Preset, []Warning, error) {
	if len(data) == 0 || len(data) > maxImportBytes {
		return Preset{}, nil, ErrNotAPreset
	}
	var st stPreset
	if err := json.Unmarshal(data, &st); err != nil {
		return Preset{}, nil, fmt.Errorf("%w: %v", ErrNotAPreset, err)
	}
	if len(st.Prompts) == 0 || len(st.Prompts) > maxBlocks {
		return Preset{}, nil, fmt.Errorf("%w: %d prompts", ErrNotAPreset, len(st.Prompts))
	}

	byID := map[string]stPrompt{}
	for _, p := range st.Prompts {
		if p.Identifier != "" {
			byID[p.Identifier] = p
		}
	}

	type entry struct {
		id      string
		enabled bool
	}
	var order []entry
	if o := chooseOrder(st.PromptOrder); o != nil {
		for _, e := range o.Order {
			order = append(order, entry{e.Identifier, e.Enabled})
		}
	} else {
		for _, p := range st.Prompts {
			on := true
			if p.Enabled != nil {
				on = *p.Enabled
			}
			order = append(order, entry{p.Identifier, on})
		}
	}

	out := Preset{Name: strings.TrimSpace(name)}
	var warnings []Warning
	var unsupported []string
	section := ""
	pair := 0
	seen := map[string]bool{}
	for _, e := range order {
		p, ok := byID[e.id]
		if !ok || seen[e.id] {
			continue
		}
		seen[e.id] = true
		blockName := strings.TrimSpace(p.Name)
		if blockName == "" {
			blockName = p.Identifier
		}

		// "══ SECTION ══" blocks are headings. An empty one is only a heading.
		if headerRule.MatchString(blockName) {
			section = strings.TrimSpace(headerRule.ReplaceAllString(blockName, ""))
			if strings.TrimSpace(p.Content) == "" {
				continue
			}
		}

		b := Prompt{
			Identifier: p.Identifier,
			Name:       blockName,
			Role:       p.Role,
			Content:    p.Content,
			Enabled:    e.enabled,
			Section:    section,
		}
		if stMarkers[p.Identifier] || (p.Marker && strings.TrimSpace(p.Content) == "") {
			b.Marker = true
			b.Content = ""
			b.Section = SectionContext
		}
		if p.InjectionPosition == PositionInChat {
			b.Position = PositionInChat
			b.Depth = p.InjectionDepth
		}
		if m := pickLabel.FindStringSubmatch(blockName); m != nil {
			label := strings.TrimSpace(m[1])
			switch {
			case strings.Contains(label, "↓"):
				pair++
				b.Group = "pair" + strconv.Itoa(pair)
			case strings.Contains(label, "↑"):
				b.Group = "pair" + strconv.Itoa(pair)
			default:
				b.Group = strings.ToLower(label)
			}
		}
		if !b.Marker && stateMacro.MatchString(b.Content) {
			unsupported = append(unsupported, blockName)
		}
		out.Prompts = append(out.Prompts, b)
	}
	if len(out.Prompts) == 0 {
		return Preset{}, nil, fmt.Errorf("%w: no usable prompts", ErrNotAPreset)
	}
	if len(unsupported) > 0 {
		warnings = append(warnings, Warning{WarnUnsupportedMacros, strings.Join(unsupported, ", ")})
	}

	// The app's own markers go just before the chat history, so the world, the scene and memory
	// still reach the model.
	added := 0
	for _, m := range AppMarkers {
		if out.Find(m.Identifier) != nil {
			continue
		}
		at := len(out.Prompts)
		for i, b := range out.Prompts {
			if b.Identifier == MarkerChatHistory {
				at = i
				break
			}
		}
		out.Prompts = append(out.Prompts[:at], append([]Prompt{m}, out.Prompts[at:]...)...)
		added++
	}
	if added > 0 {
		warnings = append(warnings, Warning{WarnAddedAppMarkers, strconv.Itoa(added)})
	}

	out.Samplers = Samplers{
		Temperature:       st.Temperature,
		TopP:              st.TopP,
		MinP:              st.MinP,
		FrequencyPenalty:  st.FrequencyPenalty,
		PresencePenalty:   st.PresencePenalty,
		RepetitionPenalty: st.RepetitionPenalty,
		MaxTokens:         st.MaxTokens,
	}
	if st.TopK != nil && *st.TopK > 0 {
		k := int(*st.TopK)
		out.Samplers.TopK = &k
	}
	if out.Samplers.MaxTokens > maxImportReply {
		warnings = append(warnings, Warning{WarnReplyClamped, strconv.Itoa(out.Samplers.MaxTokens)})
		out.Samplers.MaxTokens = maxImportReply
	}
	// The preset's context size was chosen for whatever model its author used; the connected
	// server's real window is the one that matters, so it is left to the server.
	if st.MaxContext > 0 {
		warnings = append(warnings, Warning{WarnContextIgnored, strconv.Itoa(st.MaxContext)})
	}
	out.ContinueNudge = st.ContinueNudge
	out.ContinuePrefill = st.ContinuePrefill
	out.ImpersonationPrompt = st.Impersonation
	return out.Normalise(), warnings, nil
}

// chooseOrder picks the prompt order ST uses for chat completion: character 100001, else the
// longest list.
func chooseOrder(orders []stOrder) *stOrder {
	if len(orders) == 0 {
		return nil
	}
	for i := range orders {
		if strings.Trim(string(orders[i].CharacterID), `"`) == "100001" {
			return &orders[i]
		}
	}
	sorted := make([]*stOrder, len(orders))
	for i := range orders {
		sorted[i] = &orders[i]
	}
	sort.SliceStable(sorted, func(i, j int) bool { return len(sorted[i].Order) > len(sorted[j].Order) })
	return sorted[0]
}
