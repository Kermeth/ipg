// Package preset models a chat-completion preset: an ordered list of prompt blocks, each with a
// role and either a place in the sequence or a depth inside the chat history, plus samplers.
// Markers are blocks whose content the prompt builder supplies (the character's description,
// the chat history, memory, and so on).
//
// Blocks are grouped for the editor: Section is a heading, and blocks sharing a Group are
// alternatives of which at most one is enabled (a "pick one", like a radio button).
//
// Pure: no I/O.
package preset

import "strings"

// Marker identifiers. The first group is SillyTavern's own; the second is this app's, for the
// things ST has no slot for. An unknown marker renders as nothing.
const (
	MarkerWorldInfoBefore    = "worldInfoBefore"
	MarkerPersonaDescription = "personaDescription"
	MarkerCharDescription    = "charDescription"
	MarkerCharPersonality    = "charPersonality"
	MarkerScenario           = "scenario"
	MarkerWorldInfoAfter     = "worldInfoAfter"
	MarkerDialogueExamples   = "dialogueExamples"
	MarkerChatHistory        = "chatHistory"

	MarkerWorldDescription    = "worldDescription"
	MarkerLocationDescription = "locationDescription"
	MarkerPresentCast         = "presentCast"
	MarkerTrackers            = "trackers"
	MarkerMemoryRecall        = "memoryRecall"
	MarkerMemoryRecent        = "memoryRecent"
	// MarkerCharAnchor restates who the speaker and the others present are, after the chat
	// history, against character drift. Every preset has one (see Normalise).
	MarkerCharAnchor = "charAnchor"
)

// anchorBlock is the character anchor as Normalise adds it: in the chat at depth 0, so it
// comes after the history and before the length, format and reminder blocks that follow it.
var anchorBlock = Prompt{Identifier: MarkerCharAnchor, Name: "Character anchor", Role: "system", Marker: true,
	Enabled: true, Position: PositionInChat, Depth: 0, Section: SectionEnd,
	Hint: "Who the speaker and everyone present are, restated after the history so long stories do not wear them away."}

// AppMarkers are the markers this app fills that a SillyTavern preset will not have. Import adds
// any that are missing just before the chat history, so an imported preset still carries the
// world, the scene and memory.
var AppMarkers = []Prompt{
	{Identifier: MarkerWorldDescription, Name: "World", Role: "system", Marker: true, Enabled: true, Section: SectionContext},
	{Identifier: MarkerLocationDescription, Name: "Location", Role: "system", Marker: true, Enabled: true, Section: SectionContext},
	{Identifier: MarkerPresentCast, Name: "Present cast", Role: "system", Marker: true, Enabled: true, Section: SectionContext},
	{Identifier: MarkerTrackers, Name: "Trackers", Role: "system", Marker: true, Enabled: true, Section: SectionContext},
	{Identifier: MarkerMemoryRecall, Name: "Recalled memories", Role: "system", Marker: true, Enabled: true, Section: SectionContext},
	{Identifier: MarkerMemoryRecent, Name: "Recent events", Role: "system", Marker: true, Enabled: true, Section: SectionContext},
}

// Injection positions, as ST numbers them.
const (
	// PositionRelative places a block where it sits in the order.
	PositionRelative = 0
	// PositionInChat inserts a block into the chat history, Depth messages from the end.
	PositionInChat = 1
)

// Prompt is one block.
type Prompt struct {
	Identifier string `json:"identifier"`
	Name       string `json:"name"`
	Role       string `json:"role"` // system | user | assistant
	Content    string `json:"content"`
	Marker     bool   `json:"marker"`
	Enabled    bool   `json:"enabled"`
	Position   int    `json:"position"`
	Depth      int    `json:"depth"`
	// Section is the editor heading this block sits under.
	Section string `json:"section"`
	// Group names a pick-one set: at most one block with the same Group is enabled.
	Group string `json:"group"`
	// Hint is a one-line explanation for the editor.
	Hint string `json:"hint"`
}

// Samplers are pointers so "unset" (server default) and zero stay different.
type Samplers struct {
	Temperature       *float64 `json:"temperature"`
	TopP              *float64 `json:"topP"`
	TopK              *int     `json:"topK"`
	MinP              *float64 `json:"minP"`
	FrequencyPenalty  *float64 `json:"frequencyPenalty"`
	PresencePenalty   *float64 `json:"presencePenalty"`
	RepetitionPenalty *float64 `json:"repetitionPenalty"`
	// MaxTokens is the reply length. ContextSize is the whole window; zero means "ask the
	// server", falling back to DefaultContext.
	MaxTokens   int `json:"maxTokens"`
	ContextSize int `json:"contextSize"`
}

// Preset is a named, ordered set of blocks plus samplers and the prompts for side actions.
type Preset struct {
	Name     string   `json:"name"`
	Prompts  []Prompt `json:"prompts"`
	Samplers Samplers `json:"samplers"`
	// ContinueNudge asks the model to carry on the last reply. Used unless ContinuePrefill is
	// set and the server is KoboldCpp, in which case the partial reply is sent as the final
	// assistant message instead; hosted servers refuse that or answer it afresh.
	ContinueNudge   string `json:"continueNudge"`
	ContinuePrefill bool   `json:"continuePrefill"`
	// ImpersonationPrompt asks the model to write the user's next turn.
	ImpersonationPrompt string `json:"impersonationPrompt"`
}

// DefaultContext is the window assumed when neither the preset nor the server says.
const DefaultContext = 8192

// DefaultMaxTokens is the reply length when the preset does not say.
const DefaultMaxTokens = 400

// Normalise enforces the pick-one rule (the first enabled block of a group wins), fills empty
// roles, and guarantees a chat history marker so a preset can never send no history at all.
func (p Preset) Normalise() Preset {
	out := p
	out.Prompts = make([]Prompt, 0, len(p.Prompts))
	picked := map[string]bool{}
	hasHistory := false
	for _, b := range p.Prompts {
		b.Identifier = strings.TrimSpace(b.Identifier)
		if b.Identifier == "" {
			continue
		}
		switch b.Role {
		case "system", "user", "assistant":
		default:
			b.Role = "system"
		}
		if b.Depth < 0 {
			b.Depth = 0
		}
		if b.Group != "" && b.Enabled {
			if picked[b.Group] {
				b.Enabled = false
			}
			picked[b.Group] = true
		}
		if b.Identifier == MarkerChatHistory {
			b.Marker = true
			b.Enabled = true
			hasHistory = true
		}
		out.Prompts = append(out.Prompts, b)
	}
	if !hasHistory {
		out.Prompts = append(out.Prompts, Prompt{Identifier: MarkerChatHistory, Name: "Chat history",
			Role: "system", Marker: true, Enabled: true, Section: SectionContext})
	}
	// Presets from before the anchor, and imported ones, get it right after the history. One
	// that has it keeps it as it is, switched off included.
	if out.Find(MarkerCharAnchor) == nil {
		at := len(out.Prompts)
		for i, b := range out.Prompts {
			if b.Identifier == MarkerChatHistory {
				at = i + 1
				break
			}
		}
		out.Prompts = append(out.Prompts[:at], append([]Prompt{anchorBlock}, out.Prompts[at:]...)...)
	}
	if strings.TrimSpace(out.ContinueNudge) == "" {
		out.ContinueNudge = defaultContinueNudge
	}
	if strings.TrimSpace(out.ImpersonationPrompt) == "" {
		out.ImpersonationPrompt = defaultImpersonation
	}
	return out
}

// Find returns the block with an identifier, or nil.
func (p *Preset) Find(id string) *Prompt {
	for i := range p.Prompts {
		if p.Prompts[i].Identifier == id {
			return &p.Prompts[i]
		}
	}
	return nil
}

// Merge adds to p every block of from that p lacks (by identifier), each placed before the
// next block of from that p has, or before the chat history when none follows. Existing blocks
// are left exactly as they are.
func Merge(p, from Preset) Preset {
	has := map[string]bool{}
	for _, b := range p.Prompts {
		has[b.Identifier] = true
	}
	for i, b := range from.Prompts {
		if has[b.Identifier] {
			continue
		}
		at := -1
		for _, next := range from.Prompts[i+1:] {
			if !has[next.Identifier] {
				continue
			}
			for j, x := range p.Prompts {
				if x.Identifier == next.Identifier {
					at = j
					break
				}
			}
			break
		}
		if at < 0 {
			at = len(p.Prompts)
			for j, x := range p.Prompts {
				if x.Identifier == MarkerChatHistory {
					at = j
					break
				}
			}
		}
		p.Prompts = append(p.Prompts[:at], append([]Prompt{b}, p.Prompts[at:]...)...)
		has[b.Identifier] = true
	}
	return p
}
