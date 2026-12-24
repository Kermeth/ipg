package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/preset"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Refining a card before (or after) it joins the story: Rework rewrites one field by the
// user's instruction, and Interview lets the user talk with the character to hear their
// voice. Both work on the card as the screen holds it, unsaved edits included, and store
// nothing.

// Stages shown while a card is refined.
const (
	StageReworking    = "reworking"
	StageInterviewing = "interviewing"
)

// EventInterview streams an interview reply. It is not chat.stream, so an open chat never
// takes it for a story reply.
const EventInterview = "interview.stream"

// InterviewStream is a piece of an interview reply.
type InterviewStream struct {
	WorldID string `json:"worldId"`
	Chunk   string `json:"chunk"`
	Reset   bool   `json:"reset"`
}

// ReworkRequest is a card as the screen holds it and the field to rewrite.
type ReworkRequest struct {
	Fields      store.CharacterFields `json:"fields"`
	Field       string                `json:"field"`
	Instruction string                `json:"instruction"`
}

// Rework rewrites one field of a card by the user's instruction and returns its new text
// (for examples, the example block). Nothing is stored: the screen puts it in the field.
func (s *ChatService) Rework(ctx context.Context, worldID string, req ReworkRequest) (string, error) {
	if !slices.Contains(prompt.ReworkFields, req.Field) || blank(req.Instruction) {
		return "", apperr.New(apperr.CodeInvalidInput, "unknown field or no instruction")
	}
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	var out string
	err = s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		f := req.Fields
		in := prompt.ReworkInput{WorldName: w.Name, Name: f.Name, Description: f.Description, Personality: f.Personality,
			Core: f.Core, Examples: f.MesExample, Field: req.Field, Instruction: strings.TrimSpace(req.Instruction)}
		s.queue.stage(worldID, StageReworking)
		msgs, grammar := prompt.BuildRework(in)
		t := 0.8
		res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Rework,
			Messages: msgs, MaxTokens: prompt.ReworkMaxTokens,
			Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
		})
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil {
			return err
		}
		text, err := prompt.ParseRework(res.Text, in)
		s.capture(capture.Record{Purpose: capture.Rework, WorldID: worldID, MsgIdx: -1,
			Messages: msgs, Grammar: grammar}, in, res.Text, text, err)
		if err != nil {
			return apperr.New(apperr.CodeLLMBadResponse, "%v", err)
		}
		out = text
		return nil
	})
	return out, err
}

// InterviewLine is one line of an interview: the player's question, or the character's answer.
type InterviewLine struct {
	Player bool   `json:"player"`
	Text   string `json:"text"`
}

// InterviewRequest is a card as the screen holds it and the talk so far, ending on the
// player's line.
type InterviewRequest struct {
	Fields store.CharacterFields `json:"fields"`
	Lines  []InterviewLine       `json:"lines"`
}

// interviewNudge keeps an interview's answers short: the user is hearing a voice, not
// reading a scene.
const interviewNudge = "[This is a short conversation to get to know {{char}}. Answer as {{char}} in a few lines: " +
	"mostly what they say, with a brief action. No long narration.]"

// maxInterviewLines bounds the talk an interview carries.
const maxInterviewLines = 40

// Interview writes the character's answer to the talk so far, through the active preset with
// the card as it stands, the player as the one they talk to, and nothing of the story: no
// memory, trackers, positions, lore or place, and no rolls. The answer streams as
// interview.stream and is returned; nothing is stored.
func (s *ChatService) Interview(ctx context.Context, worldID string, req InterviewRequest) (string, error) {
	if blank(req.Fields.Name) || len(req.Lines) == 0 || !req.Lines[len(req.Lines)-1].Player {
		return "", apperr.New(apperr.CodeInvalidInput, "nothing to answer")
	}
	var out string
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		s.queue.stage(worldID, StageInterviewing)
		chat, fin := s.interviewPlan(ctx, sc, req)
		chat.Purpose = "interview"
		send := func(e InterviewStream) { s.queue.report(EventInterview, e) }
		send(InterviewStream{WorldID: worldID, Reset: true})
		var reply strings.Builder
		var filter prompt.ThinkFilter
		_, err = client.ChatStream(ctx, chat, func(chunk string) error {
			r, _ := filter.Feed(chunk)
			if r != "" {
				reply.WriteString(r)
				send(InterviewStream{WorldID: worldID, Chunk: r})
			}
			if prompt.Cutoff(reply.String(), fin.Others) >= 0 {
				return errCut
			}
			return nil
		})
		if err != nil && !errors.Is(err, errCut) {
			if ctx.Err() != nil {
				return apperr.New(apperr.CodeLLMAborted, "stopped")
			}
			return err
		}
		r, _ := filter.Flush()
		reply.WriteString(r)
		done := prompt.FinishReply(reply.String(), fin)
		s.capture(capture.Record{Purpose: capture.Reply, WorldID: worldID, MsgIdx: -1, Messages: chat.Messages},
			fin, reply.String(), done, nil)
		if done.Text == "" {
			return apperr.New(apperr.CodeLLMBadResponse, "empty reply")
		}
		out = done.Text
		return nil
	})
	return out, err
}

// interviewPlan builds an interview's request: the story prompt's builder, fed only the card,
// the player and the talk.
func (s *ChatService) interviewPlan(ctx context.Context, sc scene, req InterviewRequest) (llm.ChatRequest, prompt.ReplyInput) {
	ps := loadActivePreset(ctx, s.st)
	info, _ := s.settings.serverInfo(ctx)
	ctxSize := ps.Samplers.ContextSize
	if ctxSize <= 0 {
		ctxSize = info.MaxContext
	}
	if ctxSize <= 0 {
		ctxSize = preset.DefaultContext
	}
	maxTokens := ps.Samplers.MaxTokens
	if maxTokens <= 0 {
		maxTokens = preset.DefaultMaxTokens
	}
	f := req.Fields
	ch := store.Character{ID: "interview", WorldID: sc.world.ID, Name: strings.TrimSpace(f.Name), Description: f.Description,
		Personality: f.Personality, Core: f.Core, MesExample: f.MesExample, Strengths: f.Strengths, Weaknesses: f.Weaknesses,
		Bonds: f.Bonds}
	speaker := toPromptChar(ch)
	lines := req.Lines
	if len(lines) > maxInterviewLines {
		lines = lines[len(lines)-maxInterviewLines:]
	}
	var history []prompt.Line
	for _, l := range lines {
		if blank(l.Text) {
			continue
		}
		if l.Player {
			history = append(history, prompt.Line{SpeakerID: sc.player.ID, Name: sc.player.Name, Role: prompt.LinePlayer, Content: l.Text})
		} else {
			history = append(history, prompt.Line{SpeakerID: ch.ID, Name: ch.Name, Role: prompt.LineCharacter, Content: l.Text})
		}
	}
	out := prompt.Build(prompt.Input{
		Preset: ps, WorldName: sc.world.Name, WorldDescription: sc.world.Description, WorldRules: sc.world.Rules,
		Speaker: speaker, Player: toPromptChar(sc.player), Present: []prompt.Character{speaker},
		History: history, ContextSize: ctxSize, MaxTokens: maxTokens, Nudge: interviewNudge,
		EndOnUser: !info.Kobold,
	})
	stop := out.Stop
	limit := 4
	if info.Kobold {
		limit = 16
	}
	if len(stop) > limit {
		stop = stop[:limit]
	}
	return llm.ChatRequest{Messages: out.Messages, MaxTokens: maxTokens, Samplers: samplersOf(ps.Samplers), Stop: stop},
		prompt.ReplyInput{Writer: ch.Name, Others: out.Others, Formats: formatsProse(ps)}
}
