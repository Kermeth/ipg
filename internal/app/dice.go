package app

import (
	"context"
	"fmt"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/dice"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Dice: the model writes [[roll: who | action | difficulty | tags]] and stops; Go rolls. An NPC's
// roll resolves at once and the reply continues in the same turn. The player's roll becomes a
// pending row and the turn ends; ResolveRoll continues the reply once they roll or back off.
// A roll derives from (world seed, message index, 0), so the same message always rolls the same.

// PendingRollView is the roll the player is asked to make, with its modifier and odds.
type PendingRollView struct {
	MessageID string `json:"messageId"`
	dice.Check
	Odds dice.Odds `json:"odds"`
}

func pendingView(p store.PendingRoll, player store.Character) PendingRollView {
	c := dice.NewCheck(player.Name, p.Action, p.Difficulty, p.Tags, player.Strengths, player.Weaknesses)
	return PendingRollView{MessageID: p.MessageID, Check: c, Odds: dice.OddsFor(c.Modifier)}
}

// rollLanguageLines is how many of the latest story messages say which language a roll line
// is written in.
const rollLanguageLines = 6

// rollLanguage is the story's language for a roll line (dice.Result.LineIn), read off the
// latest story messages and any text given (the action, the reply that asked for the roll).
func rollLanguage(msgs []store.Message, extra ...string) string {
	texts := append([]string(nil), extra...)
	for i, n := len(msgs)-1, 0; i >= 0 && n < rollLanguageLines; i-- {
		if msgs[i].Role != store.RoleSystem {
			texts = append(texts, msgs[i].Content)
			n++
		}
	}
	return prompt.StoryLanguage(texts...)
}

// settleRoll handles the roll a reply (message msgID, by sp) stopped at.
func (s *ChatService) settleRoll(ctx context.Context, worldID, msgID string, sp speaker, m dice.Marker) error {
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return err
	}
	msg, err := s.st.Message(ctx, msgID)
	if err != nil {
		return codedStorageErr(err)
	}
	r := s.npcRoll(ctx, sc, msg.Idx, m)
	if r == nil {
		return codedStorageErr(s.st.SetPendingRoll(ctx, pendingRoll(msg, sp, m)))
	}
	return s.continueAfterRoll(ctx, worldID, msgID, sp, r.LineIn(rollLanguage(sc.msgs, msg.Content, m.Action)), resultNudge(*r))
}

func pendingRoll(msg store.Message, sp speaker, m dice.Marker) store.PendingRoll {
	return store.PendingRoll{WorldID: msg.WorldID, MessageID: msg.ID, SpeakerID: sp.id(),
		Action: m.Action, Difficulty: m.Difficulty, Tags: m.Tags}
}

// npcRoll returns nil when the player must roll. It never writes the result:
// a replacement swipe can still fail while narrating the outcome.
func (s *ChatService) npcRoll(ctx context.Context, sc scene, idx int, m dice.Marker) *dice.Result {
	who := strings.TrimSpace(m.Who)
	if who == "" || strings.EqualFold(who, sc.player.Name) || strings.EqualFold(who, "you") ||
		strings.EqualFold(who, "{{user}}") || strings.EqualFold(who, "user") {
		return nil
	}
	var strengths, weaknesses []string
	for _, c := range sc.cast {
		if strings.EqualFold(c.Name, who) {
			if c.IsPlayer {
				return nil
			}
			c = s.withEarned(ctx, c)
			who, strengths, weaknesses = c.Name, c.Strengths, c.Weaknesses
			break
		}
	}
	// Someone in the cast, or someone the narrator voices without a card: roll for them now.
	r := dice.Resolve(dice.NewCheck(who, m.Action, m.Difficulty, m.Tags, strengths, weaknesses), sc.world.Seed, idx, 0)
	return &r
}

func resultNudge(r dice.Result) string {
	return fmt.Sprintf("[The dice decided: %s tried to %s and rolled %d, %s, so %s. Continue {{char}}'s reply "+
		"from exactly where it stopped, showing that outcome. Do not ask for another roll.]",
		r.Who, r.Action, r.Total, dice.Label(r.Band), dice.Meaning(r.Band))
}

func withRollLine(content, line string) string {
	text := strings.TrimSpace(content)
	if text != "" {
		text += "\n\n"
	}
	return text + line
}

// continueAfterRoll writes the roll line into the message and continues the reply from it.
func (s *ChatService) continueAfterRoll(ctx context.Context, worldID, msgID string, sp speaker, line, nudge string) error {
	msg, err := s.st.Message(ctx, msgID)
	if err != nil {
		return codedStorageErr(err)
	}
	text := withRollLine(msg.Content, line)
	swipes := append([]string(nil), msg.Swipes...)
	swipes[msg.ActiveSwipe] = text
	if _, err := s.st.SetSwipes(ctx, msgID, swipes, msg.ActiveSwipe); err != nil {
		return codedStorageErr(err)
	}
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return err
	}
	continued, err := s.narrateRoll(ctx, sc, sp, text, nudge)
	if continued != text {
		swipes[msg.ActiveSwipe] = continued
		if _, werr := s.st.SetSwipes(keepCtx(ctx), msgID, swipes, msg.ActiveSwipe); werr != nil {
			return codedStorageErr(werr)
		}
	}
	return keepPartial(err)
}

func (s *ChatService) narrateRoll(ctx context.Context, sc scene, sp speaker, text, nudge string) (string, error) {
	res, err := s.generate(ctx, genRequest{sc: sc, sp: sp, history: sc.msgs, mode: genContinue, noRoll: true, nudge: nudge})
	if res.text != "" {
		text += "\n\n" + strings.TrimLeft(res.text, " \n")
		if res.formats {
			text = prompt.FormatProse(text)
		}
	}
	return text, err
}

// ResolveRoll answers the roll the last reply is waiting on: roll it, or back off. Either way
// the reply continues from the result.
func (s *ChatService) ResolveRoll(ctx context.Context, worldID string, roll bool) (ChatView, error) {
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		p, err := s.st.PendingRollOf(ctx, worldID)
		if err != nil {
			return apperr.New(apperr.CodeNothingToRetry, "no roll is waiting")
		}
		if err := s.st.ClearPendingRoll(ctx, worldID); err != nil {
			return codedStorageErr(err)
		}
		msg, err := s.st.Message(ctx, p.MessageID)
		if err != nil {
			return codedStorageErr(err)
		}
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		sp := speaker{}
		if c, ok := sc.find(p.SpeakerID); ok && !c.IsPlayer {
			sp = speaker{char: &c}
		}
		lang := rollLanguage(sc.msgs, msg.Content, p.Action)
		if !roll {
			return s.continueAfterRoll(ctx, worldID, msg.ID, sp, dice.BackOffLineIn(sc.player.Name, p.Action, lang),
				"[{{user}} holds back and does not attempt it after all. Continue {{char}}'s reply from exactly where "+
					"it stopped, showing what happens instead. Do not ask for a roll.]")
		}
		pv := pendingView(p, s.withEarned(ctx, sc.player))
		r := dice.Resolve(pv.Check, sc.world.Seed, msg.Idx, 0)
		s.announceRoll(worldID, r)
		return s.continueAfterRoll(ctx, worldID, msg.ID, sp, r.LineIn(lang), resultNudge(r))
	})
	if err != nil {
		return ChatView{}, err
	}
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// RollManual rolls for the player by hand, with the strengths and weaknesses they chose, and
// records it in the transcript. The caller asks for a reply afterwards.
func (s *ChatService) RollManual(ctx context.Context, worldID, action, difficulty string, tags []string) (ChatView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return ChatView{}, err
	}
	action = strings.Join(strings.Fields(action), " ")
	if action == "" {
		return ChatView{}, apperr.New(apperr.CodeInvalidInput, "say what you attempt")
	}
	if err := s.st.ClearPendingRoll(ctx, worldID); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	player, err := ensurePlayer(ctx, s.st, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	sc, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	idx, err := s.st.NextIdx(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	player = s.withEarned(ctx, player)
	recent, err := s.st.LatestMessages(ctx, worldID, rollLanguageLines*2)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	r := dice.Resolve(dice.NewCheck(player.Name, action, difficulty, tags, player.Strengths, player.Weaknesses), w.Seed, idx, 0)
	if _, err := s.st.AppendMessage(ctx, store.NewMessage{
		WorldID: worldID, SceneID: sc.ID, Role: store.RoleSystem, Swipes: []string{r.LineIn(rollLanguage(recent, action))},
	}); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	s.announceRoll(worldID, r)
	return s.View(ctx, worldID)
}

// EventDice says the player's dice have just been rolled, so the screen can throw them while
// the reply goes on. The result is Go's; the animation only lands on it.
const EventDice = "dice.rolled"

// DiceRolled is the payload of EventDice.
type DiceRolled struct {
	WorldID string      `json:"worldId"`
	Result  dice.Result `json:"result"`
}

func (s *ChatService) announceRoll(worldID string, r dice.Result) {
	s.queue.report(EventDice, DiceRolled{WorldID: worldID, Result: r})
}
