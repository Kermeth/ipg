package agents

import (
	"strings"

	"ipg/internal/kobold"
)

// NarrationCue is what the Narrator's own beats are called when somebody ELSE is reading them.
//
// The same word the play screen puts beside those lines, so an author comparing a prompt dump
// with the transcript in front of them sees one vocabulary rather than two.
const NarrationCue = "Narrator"

// transcriptMessages renders this scene's turns as chat messages, attributing every line that
// is not the reading agent's own.
//
// Until this existed the transcript reached a prompt ANONYMOUS. store.Turn has carried a
// Speaker since the first milestone — it is why reopening a campaign does not turn every past
// line into an unattributed one — and buildInput dropped it on the floor, keeping only the role
// and the text. Both message builders then collapsed everything that was not the player into
// kobold.RoleAssistant. So a scene with two characters in it reached the model as an
// undifferentiated run of assistant messages: the Narrator's beats, Sera's dialogue, Torvin's
// dialogue and the engine's own travel lines, identical in shape, with no owner on any of them.
// The reported symptom is the obvious one — a cast that confuses who did what — and it gets
// worse the more people are in the room, which is to say precisely where dialogue matters most.
//
// The agent's OWN lines are deliberately left bare, and that is the load-bearing half. Naming
// every line including the reader's would be simpler to explain, but it would put "Torvin:" in
// front of the pattern immediately behind the point of generation, and a model continues the
// pattern in front of it — the finding personReminder was written for, one layer down. Bare
// self-lines mean the correct shape is the one being continued, so the cue has to be argued
// INTO the output rather than out of it. cueStripper is the guard for what still leaks.
//
// Nobody said a system turn, so nothing is put in front of one. PlaceService.Travel writes it
// as a statement of fact about the world rather than as something an agent generated, and
// labelling it here would attribute it to whoever the label named. It is also the one kind of
// line that could not be mistaken for a character's: no dialogue, no deeds, one clause about
// a place.
//
// MEASURED, five runs per arm on a 26B Q4 — TestLiveAttributionAcrossACast, where the table
// lives. Asked which of two present characters had said a thing, the anonymous transcript
// answered with somebody who was never in the scene ("the boy", "the woodcutter") or claimed it
// itself, 5 runs out of 5; named, it answered correctly 5 out of 5. Note what the failure was:
// not the wrong one of two, but an INVENTED witness — with nothing saying who said what there
// was no question there to get wrong, so it made one up. The cost measured 0 in 30: not one
// generation copied the cue onto the front of its own reply.
//
// selfRole and selfName say whose voice is reading. The Narrator passes its role and no name,
// having only one voice; an NPC passes theirs, because an npc turn by somebody else is exactly
// the line this exists to distinguish.
func transcriptMessages(history []Exchange, selfRole, selfName string) []kobold.Message {
	msgs := make([]kobold.Message, 0, len(history))
	for _, e := range history {
		if e.Role == "player" {
			msgs = append(msgs, kobold.Message{Role: kobold.RoleUser, Content: e.Content})
			continue
		}
		content := e.Content
		if !isSelf(e, selfRole, selfName) {
			if cue := lineCue(e); cue != "" {
				content = cue + ": " + e.Content
			}
		}
		msgs = append(msgs, kobold.Message{Role: kobold.RoleAssistant, Content: content})
	}
	return msgs
}

// isSelf reports whether this line was written in the voice now reading it.
func isSelf(e Exchange, selfRole, selfName string) bool {
	if e.Role != selfRole {
		return false
	}
	if strings.TrimSpace(selfName) == "" {
		return true
	}
	return SameName(e.Speaker, selfName)
}

// lineCue is the name to put in front of somebody else's line.
//
// An npc turn with no speaker on it is left bare rather than given an invented label. Every row
// written since store.Turn.Speaker existed carries one, so this is a transcript from before it
// did, and "NPC" in front of a line is not attribution — it is the anonymity this function
// exists to remove, spelled differently.
func lineCue(e Exchange) string {
	switch e.Role {
	case "npc":
		return strings.TrimSpace(e.Speaker)
	case "narrator":
		return NarrationCue
	}
	return ""
}

// transcriptRule tells the reader what the names in front of the lines mean.
//
// One sentence, and it has to be there: once self-lines are bare and everyone else's are named,
// "bare" carries meaning, and a convention nothing states is one the model has to infer — which
// is the guess this whole change exists to spare it.
//
// Phrased around what is IN the transcript rather than around the roles behind it, because the
// agent reading it has no notion of a role. It sees text.
//
// narrationCued is false for the Narrator, who never meets its own label: its beats are the
// bare ones. Naming a cue that cannot appear would be one more thing in the prompt that is not
// true of the prompt.
func transcriptRule(self string, narrationCued bool) string {
	who := "was written by that person"
	if narrationCued {
		who += ", and " + NarrationCue + " means the world itself"
	}
	return "In what follows, a line beginning with a name and a colon " + who + ". Lines with " +
		"no name in front of them are " + self + ". Never write a name and a colon in front of " +
		"your own."
}

// cueStripper takes a speaker cue back off the front of a generation.
//
// The transcript now teaches a shape — "Sera: ..." — and the shape sits closer to the point of
// generation than any instruction can, which is the whole reason self-lines are bare. Bare
// self-lines make the leak rare; they cannot make it impossible, and a leaked "Torvin:" is not
// a cosmetic defect: it is streamed to the screen a character at a time and then stored, so it
// enters the next turn's transcript as evidence that this is how lines are written here.
//
// A stop sequence is the wrong tool and would be worse than nothing. The cue appears at the
// very START of the reply, so a stop on it truncates the generation to the empty string and
// the turn reports that the model returned nothing.
//
// It buffers only while the text so far is still a PREFIX of some cue, so the cost on a normal
// generation is holding a handful of characters for one frame — bounded by the longest cue, and
// released the moment the text can no longer become one.
type cueStripper struct {
	cues []string
	out  func(string) error
	held strings.Builder
	done bool
	// trimming eats the space between a stripped cue and the reply. The cue and the space
	// after it need not arrive in the same frame, so this outlives the decision that set it.
	trimming bool
}

// newCueStripper wraps onChunk. Blank cues are dropped, so a walk-on with no name costs nothing.
func newCueStripper(onChunk func(string) error, cues ...string) *cueStripper {
	kept := make([]string, 0, len(cues))
	for _, c := range cues {
		if c = strings.TrimSpace(c); c != "" {
			kept = append(kept, strings.ToLower(c+":"))
		}
	}
	return &cueStripper{cues: kept, out: onChunk}
}

func (s *cueStripper) write(chunk string) error {
	if s.done || len(s.cues) == 0 {
		if s.trimming {
			if chunk = strings.TrimLeft(chunk, " \t"); chunk == "" {
				return nil
			}
			s.trimming = false
		}
		return s.out(chunk)
	}
	s.held.WriteString(chunk)
	text := strings.TrimLeft(s.held.String(), " \t\r\n")
	if text == "" {
		return nil // still nothing but whitespace to judge
	}
	lower := strings.ToLower(text)
	if len(lower) != len(text) {
		// Lowercasing changed the byte length, so an index into one is not an index into the
		// other. Vanishingly rare and not worth a rune walk for: pass the text through
		// unstripped rather than cut it in the wrong place.
		s.done = true
		return s.out(s.held.String())
	}
	for _, cue := range s.cues {
		if strings.HasPrefix(lower, cue) {
			s.done, s.trimming = true, true
			rest := strings.TrimLeft(text[len(cue):], " \t")
			if rest == "" {
				return nil
			}
			s.trimming = false
			return s.out(rest)
		}
	}
	for _, cue := range s.cues {
		if strings.HasPrefix(cue, lower) {
			return nil // could still become the cue; hold
		}
	}
	s.done = true
	return s.out(s.held.String())
}

// flush releases anything still held when the stream ended mid-cue.
//
// Without it a reply of exactly "Tor" — a model that stopped early, or a name that is a whole
// short reply — would be swallowed. Held text is emitted verbatim: a partial cue is not a cue.
func (s *cueStripper) flush() error {
	if s.done || s.held.Len() == 0 {
		return nil
	}
	s.done = true
	return s.out(s.held.String())
}
