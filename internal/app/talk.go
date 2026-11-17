package app

import (
	"context"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// talkTurns bounds one "let them talk": the characters present answer each other at most this
// many times before the player gets the floor back.
const talkTurns = 3

// LetThemTalk lets the characters present carry the conversation for up to talkTurns replies,
// without the player saying anything. Each reply goes to whoever should speak next among the
// others (never the last speaker twice running); it stops early when that pick says it is the
// player's turn, when a roll is waiting, or on Stop. It needs at least two characters present.
func (s *ChatService) LetThemTalk(ctx context.Context, worldID string) (ChatView, error) {
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		if err := s.st.ClearPendingRoll(ctx, worldID); err != nil {
			return codedStorageErr(err)
		}
		for i := range talkTurns {
			if ctx.Err() != nil {
				return nil
			}
			if _, err := s.st.PendingRollOf(ctx, worldID); err == nil {
				return nil // a reply asked the player to roll: their turn
			}
			sc, err := s.load(ctx, worldID)
			if err != nil {
				return err
			}
			if len(sc.present) < 2 {
				if i == 0 {
					return apperr.New(apperr.CodeInvalidInput, "needs two characters present")
				}
				return nil
			}
			sp, ok := s.pickNext(ctx, sc, i == 0)
			if !ok {
				return nil
			}
			if err := s.reply(ctx, worldID, sp); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return ChatView{}, err
	}
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// pickNext chooses who speaks next in a conversation among the characters present: anyone but
// whoever spoke last, or the player (meaning stop) unless the player spoke last or this is the
// chain's first reply. Pressing "Let them talk" asks for at least one: offered the player
// after a narrator's line, a local model stopped at once and the button did nothing. It
// reports false to stop, which is also the answer to any failure: an aborted chain costs
// nothing.
func (s *ChatService) pickNext(ctx context.Context, sc scene, first bool) (speaker, bool) {
	lastSpeaker, playerLast := "", false
	for i := len(sc.msgs) - 1; i >= 0; i-- {
		if m := sc.msgs[i]; m.Role != store.RoleSystem {
			lastSpeaker, playerLast = m.SpeakerID, m.Role == store.RolePlayer
			break
		}
	}
	var cands []store.Character
	for _, c := range sc.present {
		if c.ID != lastSpeaker {
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 {
		return speaker{}, false
	}
	allowStop := !playerLast && !first
	if len(cands) == 1 && !allowStop {
		c := cands[0]
		return speaker{char: &c}, true
	}
	client := s.settings.llmClient()
	if client == nil {
		return speaker{}, false
	}
	in := prompt.NextInput{PlayerName: sc.player.Name, AllowPlayer: allowStop}
	for _, c := range cands {
		in.Candidates = append(in.Candidates, toPromptChar(c))
	}
	lines := toLines(sc.msgs)
	if len(lines) > pickRecent {
		lines = lines[len(lines)-pickRecent:]
	}
	in.Recent = lines
	req := prompt.BuildNext(in)
	s.queue.stage(sc.world.ID, StagePicking)
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	t := 0.0
	res, err := client.Chat(pctx, llm.ChatRequest{Purpose: capture.Next,
		Messages: req.Messages, MaxTokens: prompt.PickMaxTokens, Samplers: llm.Samplers{Temperature: &t}, Grammar: req.Grammar,
	})
	if err != nil {
		return speaker{}, false
	}
	i := prompt.ParsePick(res.Text, req.Names)
	s.capture(capture.Record{Purpose: capture.Next, WorldID: sc.world.ID, MsgIdx: lastIdx(sc.msgs),
		Messages: req.Messages, Grammar: req.Grammar}, in, res.Text, i, nil)
	if i < 0 || i >= len(cands) {
		return speaker{}, false // the player, or nothing usable
	}
	c := cands[i]
	return speaker{char: &c}, true
}
