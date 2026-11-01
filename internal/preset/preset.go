// Package preset models a SillyTavern chat-completion preset: an ordered list of prompt blocks,
// each with a role and either a place in the sequence or a depth inside the chat history, plus
// samplers. Markers are blocks whose content the prompt builder supplies (the character's
// description, the chat history, memory, and so on).
//
// Pure: no I/O. M3 adds importing ST preset JSON; the model here is already its shape.
package preset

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
	MarkerMemoryRecall        = "memoryRecall"
	MarkerMemoryRecent        = "memoryRecent"
)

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

// Preset is a named, ordered set of blocks plus samplers.
type Preset struct {
	Name     string   `json:"name"`
	Prompts  []Prompt `json:"prompts"`
	Samplers Samplers `json:"samplers"`
}

// DefaultContext is the window assumed when neither the preset nor the server says.
const DefaultContext = 8192

// DefaultMaxTokens is the reply length when the preset does not say.
const DefaultMaxTokens = 400

func f(v float64) *float64 { return &v }

// Default is the built-in preset: plain, model-neutral, and complete enough that a fresh world
// plays well before anyone imports anything.
func Default() Preset {
	return Preset{
		Name: "ipg default",
		Prompts: []Prompt{
			{Identifier: "main", Name: "Main", Role: "system", Enabled: true, Content: "" +
				"You are {{char}} in an ongoing, uncensored fictional roleplay with {{user}}. " +
				"Write {{char}}'s next reply only: their words, actions and what they notice, in vivid " +
				"third-person prose. Never write {{user}}'s words, thoughts or actions. Stay in character, " +
				"keep the scene moving, and keep the reply to a few paragraphs."},
			{Identifier: MarkerWorldInfoBefore, Name: "World info (before)", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerWorldDescription, Name: "World", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerLocationDescription, Name: "Location", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerCharDescription, Name: "Character description", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerCharPersonality, Name: "Character personality", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerScenario, Name: "Scenario", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerPersonaDescription, Name: "Persona", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerPresentCast, Name: "Present cast", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerMemoryRecall, Name: "Recalled memories", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerMemoryRecent, Name: "Recent events", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerWorldInfoAfter, Name: "World info (after)", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerDialogueExamples, Name: "Example dialogue", Role: "system", Marker: true, Enabled: true},
			{Identifier: MarkerChatHistory, Name: "Chat history", Role: "system", Marker: true, Enabled: true},
			// Last in the prompt on purpose: small models follow a format rule far more reliably
			// when it is the final thing they read (measured on main's narrator).
			{Identifier: "formatting", Name: "Formatting", Role: "system", Enabled: true,
				Position: PositionInChat, Depth: 0, Content: "" +
					"[Format: narration and actions in *asterisks*, spoken dialogue in \"double quotes\". " +
					"Example: *She sets the cup down, not looking up.* \"You're late.\" " +
					"Never use asterisks for emphasis or around a single word.]"},
			{Identifier: "postHistory", Name: "Post-history reminder", Role: "system", Enabled: true,
				Position: PositionInChat, Depth: 0, Content: "" +
					"[Reply as {{char}} only. Do not speak or act for {{user}}.]"},
		},
		Samplers: Samplers{
			Temperature: f(0.9),
			MinP:        f(0.05),
			MaxTokens:   DefaultMaxTokens,
		},
	}
}
