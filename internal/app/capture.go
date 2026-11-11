package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// The replay bench: while the user has it on, every structured model call keeps what its
// parser was given, the raw answer and what the parser made of it (internal/capture), so the
// parsers can be replayed against real answers (internal/prompt's TestReplay). Saving never
// fails or slows a call.

// capture saves one call. rec carries the purpose, world, message and request; input and
// parsed are the parser's input and output, perr its error.
func (s *ChatService) capture(rec capture.Record, input any, raw string, parsed any, perr error) {
	r := s.settings.rec
	if !r.On() {
		return
	}
	rec.Raw = raw
	if b, err := json.Marshal(input); err == nil {
		rec.Input = b
	}
	if parsed != nil {
		if b, err := json.Marshal(parsed); err == nil {
			rec.Parsed = b
		}
	}
	if perr != nil {
		rec.Error = perr.Error()
	}
	rec.Model = s.settings.modelName()
	r.Save(rec)
}

// lastIdx is the index of the latest message, or -1.
func lastIdx(msgs []store.Message) int {
	if n := len(msgs); n > 0 {
		return msgs[n-1].Idx
	}
	return -1
}

// FlagCapture marks the kept answer of a call as wrong, with what was wrong in the user's
// words, and copies it to the flagged folder for the replay bench. purpose names the call
// (tracker, extract, meanwhile, reply, …) and msgIdx the message it was about (-1: the latest
// of that call).
func (s *ChatService) FlagCapture(ctx context.Context, worldID, purpose string, msgIdx int, note string) error {
	if !slices.Contains(capture.Purposes, purpose) {
		return apperr.New(apperr.CodeInvalidInput, "unknown capture purpose")
	}
	s.settings.rec.Wait()
	_, err := s.settings.rec.Flag(worldID, purpose, msgIdx, note)
	return flagErr(err)
}

// FlagReply marks the kept answer behind a message as wrong: the latest reply whose finished
// text is the message's shown text (a continued one: whose text it ends with), else, for a
// message edited since, the latest reply written after the message before it.
func (s *ChatService) FlagReply(ctx context.Context, worldID, messageID, note string) error {
	m, err := s.st.Message(ctx, messageID)
	if err != nil || m.WorldID != worldID {
		return apperr.New(apperr.CodeNotFound, "no such message")
	}
	before, err := s.st.MessagesBefore(ctx, worldID, m.Idx, 1)
	if err != nil {
		return codedStorageErr(err)
	}
	prev := lastIdx(before)
	text := strings.TrimSpace(m.Content)
	s.settings.rec.Wait()
	_, err = s.settings.rec.FlagMatch(worldID, capture.Reply, func(r capture.Record) bool {
		var f prompt.FinishedReply
		_ = json.Unmarshal(r.Parsed, &f)
		t := strings.TrimSpace(f.Text)
		return t != "" && (t == text || strings.HasSuffix(text, t))
	}, note)
	if errors.Is(err, capture.ErrNotFound) {
		_, err = s.settings.rec.FlagMatch(worldID, capture.Reply, func(r capture.Record) bool {
			return r.MsgIdx >= prev && r.MsgIdx < m.Idx
		}, note)
	}
	return flagErr(err)
}

func flagErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, capture.ErrNotFound):
		return apperr.New(apperr.CodeNotFound, "no kept answer for that call")
	}
	return apperr.Wrap(apperr.CodeStorage, err)
}
