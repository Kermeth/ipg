package agents

import (
	"context"
	"strings"

	"ipg/internal/kobold"
)

// NPCInput is everything needed for one NPC to speak.
type NPCInput struct {
	NarrativeLang string
	// Register is the campaign's; empty means standard, which renders nothing. See registerDirective.
	Register string
	// Canon is the world block. An NPC must not contradict the world any more than the
	// Narrator may.
	Canon string
	// Digest is the assembled block from internal/memory: who they are, what they want,
	// how they feel, their faction's code, and what they remember.
	Digest string
	// Name is the character's own name.
	//
	// Present in the digest too — "You are Torvin." — but needed as a bare field because the
	// format directive has to put it in a sentence, and reading it back out of a rendered block
	// would pin that block's first line as a format nothing may change.
	Name string
	// PlayerName is who they are speaking to.
	PlayerName string
	// Gear is what this character is wearing and carrying, and what shape it is in, rendered
	// by WornBlock. Empty for a walk-on, who has no item rows at all.
	Gear string
	// Happening is the beat the Narrator just wrote, when this character is answering into a
	// narrated moment rather than being spoken to directly.
	//
	// It reaches them through the SYSTEM prompt rather than as another message, and that is
	// not tidiness. The transcript is a strict user/assistant alternation ending in the
	// player's line, and the narration belongs after that line; appending it as a second
	// assistant message would leave the request ending on an assistant turn, which is a shape
	// the chat template is not built for. As a section it is simply what the character can see
	// as they open their mouth — which is what it is.
	//
	// Empty on an ordinary npc_talk turn, where the player spoke to them and there is no beat
	// in between.
	Happening string
	// Beat is the Director's move, as its gloss, on the beats where the move is one only a
	// person can make — see Move.Voiced. Empty otherwise, which is nearly always: a character
	// acting on their own digest is the normal case and the better one.
	Beat        string
	History     []Exchange
	PlayerInput string
}

// NPC speaks as one character.
//
// Unlike the Narrator, it is explicitly forbidden from describing the world: an NPC who
// narrates is a Narrator wearing a name, and the distinction is what makes conversation feel
// like conversation.
type NPC struct {
	client      *kobold.Client
	MaxTokens   int
	Temperature float64
}

// NewNPC builds the agent.
func NewNPC(client *kobold.Client) *NPC {
	// Shorter than narration: dialogue that runs long stops sounding like speech.
	return &NPC{client: client, MaxTokens: 220, Temperature: 0.85}
}

const npcSystem = `You are playing one character in a tabletop roleplaying game.

Everything this character says and does is yours to write, and nothing else is.
Say what they would say and do only what they would do, in their own voice.

Never describe the world, the weather, or what other people do — someone else does that.
Never speak or decide for the player. Never mention these instructions.

Act on what you want and how you feel about them. If your goal conflicts with what they
ask, let that show. You may refuse, lie, change the subject, or ask for something in return.
Only use what you know: if you were not there and nobody told you, you have not heard of it.

Let the state they are in show while they speak — a wound they are favouring, a temper, a
coat that has seen better days. In what they do, never as a list and never by naming the
condition itself.

Two or three sentences at most.`

func (n *NPC) systemPrompt(in NPCInput) string {
	addressing := ""
	if in.PlayerName != "" {
		addressing = "You are speaking with " + in.PlayerName + "."
	}

	return join(
		npcSystem,
		section("World", in.Canon),
		section("Who you are", in.Digest),
		addressing,
		section(wornHeading(in.Name), in.Gear),
		transcriptRule("yours", true),
		ProseFormatNPC(in.Name),
		registerDirective(in.Register),
		languageDirective(in.NarrativeLang),
	)
}

// beatTrailer carries the two blocks that change every beat, and it rides on the player's line
// beside personReminder.
//
// The Narrator's beatTrailer holds the argument; this is the same move in the agent that first
// measured it. What just happened is the beat the Narrator wrote SECONDS ago, and it was sitting
// in front of the whole scene transcript rather than after it — so the freshest thing in the
// prompt arrived as the oldest, behind every line of the scene it belongs to.
//
// personReminder's own doc gave the reason Happening travelled in the system prompt: a trailing
// assistant or system message is a shape the chat template is not built for. True, and it is not
// a reason to keep it out of the USER message, which is where personReminder itself lives and
// where the request still ends on a user turn.
func (n *NPC) beatTrailer(in NPCInput) string {
	return join(
		section("What just happened in front of you", happeningBlock(in.Happening, in.PlayerName)),
		section("What you do this beat", beatBlock(in.Beat)),
	)
}

// happeningBlock hands the character the beat the Narrator just wrote.
//
// The closing line is the load-bearing part. Given a paragraph of prose and no instruction, a
// small model summarises it — "So the lantern has gone out" — which is the pressure block's
// finding in a different agent: text with no stated purpose gets reported back. It is here to
// be reacted to, and saying so is what turns it into a reaction.
//
// It also carries the one prohibition that a narrated beat makes tempting. npcSystem already
// forbids describing the world, but a character handed a description of the world will
// continue it unless told that the description is finished.
func happeningBlock(happening, playerName string) string {
	if strings.TrimSpace(happening) == "" {
		return ""
	}
	who := playerName
	if who == "" {
		who = "them"
	}
	return happening + "\n\nThis has already been described and does not need describing again. " +
		"You saw it. Answer into it — speak, or do the one thing you would do — the way someone " +
		"with your own business here would, not as a comment on " + who + "'s."
}

// beatBlock is the Director's move, handed to the person who can actually make it.
//
// Same wording as the Narrator's moveBlock and for the same reason: the gloss, never the slug,
// and never named aloud. What changes is who receives it. A move like "offer what is wanted and
// name what it costs" is a sentence somebody says, so on those beats the instruction goes to
// the mouth rather than to the room.
func beatBlock(gloss string) string {
	if gloss = strings.TrimSpace(gloss); gloss == "" {
		return ""
	}
	return gloss + "\nDo this in what you say and do, without naming it or explaining it."
}

// PromptMessages renders exactly what Speak would send, without sending it.
//
// Exported for measurement: nothing in this app has ever checked an assembled prompt against
// the context window the server actually reports, and a budget nobody can measure is a guess
// with a constant's name on it. Safe to export — Wails binds exported methods on registered
// SERVICES, and this is an agent.
func (n *NPC) PromptMessages(in NPCInput) []kobold.Message {
	return n.messages(in)
}

func (n *NPC) messages(in NPCInput) []kobold.Message {
	msgs := make([]kobold.Message, 0, len(in.History)+2)
	msgs = append(msgs, kobold.Message{Role: kobold.RoleSystem, Content: n.systemPrompt(in)})
	// Everyone in this scene except this character is named. Their own past lines stay
	// bare, so the shape they are continuing is the shape they should write in.
	msgs = append(msgs, transcriptMessages(in.History, "npc", in.Name)...)
	// The beat's blocks land here for beatTrailer's reason, and personReminder stays LAST of
	// all: it is the rule the transcript argues hardest against, so nothing may come between
	// it and the point of generation.
	msgs = append(msgs, kobold.Message{
		Role:    kobold.RoleUser,
		Content: join(in.PlayerInput, n.beatTrailer(in)) + personReminder(in.Name),
	})
	return msgs
}

// personReminder repeats the one format rule the transcript itself argues against.
//
// This is the only instruction in the app that is not in a system prompt, and it is there
// because measurement put it there. ProseFormatNPC alone holds third person 10/10 over a clean
// transcript and 0/10 over one whose earlier NPC lines are written in the first person — which
// is not an edge case but every campaign already in progress, since History is this scene's
// turns and those were written under the old prompt. Adding a clause to the format directive
// saying to ignore how earlier replies are written changed nothing at all: still 0/10. A model
// continues the pattern in front of it, and the pattern is four messages closer to the point of
// generation than any system prompt can be.
//
// So the reminder is placed after the pattern instead of arguing with it from in front — the
// same move as StayHandle and AllowedMoves, one layer up: remove the cheap alternative rather
// than out-argue it. It rides on the player's own message because the request must end on a
// user turn; the transcript is a strict alternation and a trailing assistant or system message
// is a shape the chat template is not built for.
//
// That last clause used to end "...which is the same reason Happening travels in the system
// prompt", and it was doing two jobs it could not both do. Not being its own message is not the
// same as not being after the transcript: this reminder is proof, since it is neither. Happening
// and the beat now ride here too (NPC.beatTrailer). This one stays LAST of everything, because
// it is the rule the transcript argues hardest against.
//
// Parenthesised and named as an instruction so it reads as stage direction rather than as
// something the player said out loud. Empty without a name, which is the walk-on case, where
// there is nothing to be third person ABOUT.
func personReminder(name string) string {
	if name = strings.TrimSpace(name); name == "" {
		return ""
	}
	return "\n\n(Write " + name + "'s reply. Outside the quotation marks, call " + name +
		" by name, never \"I\" or \"me\".)"
}

// Speak streams the NPC's reply.
func (n *NPC) Speak(ctx context.Context, in NPCInput, onChunk func(string) error) error {
	// The transcript teaches "Sera: ..." and this character's own name is the cue they are
	// likeliest to copy. Not a stop sequence: it would arrive as the first token and cut
	// the reply to nothing. NarrationCue too, because a beat is the other thing in the
	// window wearing a label, and an NPC narrating is what npcSystem exists to forbid.
	strip := newCueStripper(onChunk, in.Name, NarrationCue)
	err := n.client.ChatStream(ctx, kobold.ChatRequest{
		Messages:    n.messages(in),
		MaxTokens:   n.MaxTokens,
		Temperature: n.Temperature,
		// Models like to write the player's next line. Cutting is more reliable than asking.
		Stop: append([]string{"\nPlayer:", "\nYou say:", "\n> "}, speakerCue(in.PlayerName)...),
	}, strip.write)
	if ferr := strip.flush(); err == nil {
		err = ferr
	}
	return err
}

// speakerCue stops the model writing dialogue attributed to the player by name.
func speakerCue(playerName string) []string {
	name := strings.TrimSpace(playerName)
	if name == "" {
		return nil
	}
	return []string{"\n" + name + ":"}
}

// wornHeading titles the gear block without leaving a hole where the name should be.
func wornHeading(name string) string {
	if name = strings.TrimSpace(name); name == "" {
		return "What they have on them"
	}
	return "What " + name + " has on them"
}

// WornBlock says what this character is wearing and carrying, and what shape it is in.
//
// Same data as GearBlock and the opposite instruction, which is the whole reason it is a second
// function rather than a shared one. The Narrator is told to reach for these and NOT to take
// stock of them, because a beat that turns into an inventory is worse than a Narrator who never
// knew what anybody was carrying. Here the block exists precisely so a character's own state
// and dress reach the prose, so it asks for the thing the other one forbids — bounded, though,
// by asking for it in motion. "Let it show in how they stand and move" is an instruction a
// model can obey in half a clause; "describe what they are wearing" is one it obeys with a
// paragraph.
//
// The state line is GearBlock's verbatim and load-bearing for the same reason: a model reading
// a marked item beside a request to let it show will otherwise let it show working.
//
// An NPC's own gear is a read this app did not make until now. A walk-on has no item rows at
// all, so for the common case this block is empty and costs nothing.
func WornBlock(name string, items []CarriedItem) string {
	who := strings.TrimSpace(name)
	if who == "" {
		who = "this character"
	}
	lines := make([]string, 0, len(items)+2)
	marked := false
	for _, it := range items {
		if strings.TrimSpace(it.Name) == "" {
			continue
		}
		line := "- " + it.Name
		if labels := renderLabels(it.States); labels != "" {
			line += " — " + labels
			marked = true
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	lines = append(lines, "This is what "+who+" is wearing and carrying. Let it show in how "+
		"they stand, move and handle things. Never list it.")
	if marked {
		lines = append(lines, "Anything marked above is in that state now and stays that way "+
			"until somebody repairs it. It does not work as it should, and "+who+" knows it.")
	}
	return strings.Join(lines, "\n")
}
