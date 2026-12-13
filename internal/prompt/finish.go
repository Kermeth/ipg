package prompt

import (
	"strings"

	"ipg/internal/dice"
)

// ReplyInput is how a streamed reply is finished: whose reply it is, who else is present,
// and which of the cleanups apply. It is what a reply capture records, so the replay bench
// runs the same steps as a turn.
type ReplyInput struct {
	// Writer is whose name the reply is cleaned against (the speaker, or the player when
	// writing for them).
	Writer string `json:"writer"`
	// Others are the other present names a reply must not speak for.
	Others []string `json:"others"`
	// Continue joins the text to a reply already there: no cleanup of a leading name.
	Continue bool `json:"continue,omitempty"`
	// Formats applies the *narration* / "dialogue" format.
	Formats bool `json:"formats,omitempty"`
	// Rolls keeps a roll marker (cut off and returned); otherwise markers are stripped.
	Rolls bool `json:"rolls,omitempty"`
	// Cut says the reply stopped at the length limit: it is trimmed to its last whole
	// sentence (TrimIncomplete).
	Cut bool `json:"cut,omitempty"`
}

// FinishedReply is a finished reply: the story text, reasoning that arrived inline, and a roll
// the reply asked for.
type FinishedReply struct {
	Text      string       `json:"text"`
	Reasoning string       `json:"reasoning,omitempty"`
	Roll      *dice.Marker `json:"roll,omitempty"`
}

// FinishReply turns the streamed text (think blocks already filtered as they arrived) into
// what is stored.
func FinishReply(raw string, in ReplyInput) FinishedReply {
	// A reply whose opening think tag came from the chat template only shows the closing one.
	extra, raw := SplitThink(raw)
	out := FinishedReply{Reasoning: extra}
	if in.Rolls {
		if before, m, ok := dice.Split(raw); ok {
			raw, out.Roll = before, &m
		}
	} else {
		raw = dice.Strip(raw)
	}
	if in.Continue {
		// A continuation must not have its first word mistaken for a speaker label.
		out.Text = strings.TrimRight(raw, " \t\r\n")
		if i := Cutoff(out.Text, in.Others); i >= 0 {
			out.Text = out.Text[:i]
		}
		if in.Cut && out.Roll == nil {
			out.Text = TrimIncomplete(out.Text)
		}
		return out
	}
	out.Text = CleanReply(raw, in.Writer, in.Others)
	// A reply that asked for a roll stopped at the marker, not mid-sentence.
	if in.Cut && out.Roll == nil {
		out.Text = TrimIncomplete(out.Text)
	}
	if in.Formats {
		out.Text = FormatProse(out.Text)
	}
	return out
}
