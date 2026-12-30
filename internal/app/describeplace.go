package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// StageDescribing is the stage shown while a place is described.
const StageDescribing = "describingplace"

// How much of what was told at a place its description is written from: the first messages, where
// an arrival is described, and the latest.
const (
	placeStoryFirst = 4
	placeStoryLast  = 8
	placeStoryRunes = 1200
)

// DescribePlace suggests a description of a place, whether it is indoors, and parts it lacks,
// from what the story has told there and the user's wish. description is what the Map panel holds
// now, reworked when there is any. Nothing is stored: the panel offers each part to keep.
func (s *ChatService) DescribePlace(ctx context.Context, locationID, description, wish string) (prompt.BackdropReading, error) {
	l, err := s.st.Location(ctx, locationID)
	if err != nil {
		return prompt.BackdropReading{}, codedStorageErr(err)
	}
	var out prompt.BackdropReading
	err = s.queue.run(ctx, l.WorldID, func(ctx context.Context) error {
		l.Description = description
		var err error
		out, err = s.describePlace(ctx, l, wish)
		return err
	})
	return out, err
}

func (s *ChatService) describePlace(ctx context.Context, l store.Location, wish string) (prompt.BackdropReading, error) {
	none := prompt.BackdropReading{}
	client := s.settings.llmClient()
	if client == nil {
		return none, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	w, err := s.st.World(ctx, l.WorldID)
	if err != nil {
		return none, codedStorageErr(err)
	}
	in := prompt.DescribePlaceInput{WorldName: w.Name, WorldDescription: w.Description, WorldRules: w.Rules,
		Place: l.Name, Description: strings.TrimSpace(l.Description), Spots: l.Spots, Wish: clipRunes(strings.TrimSpace(wish), 800)}
	if l.ParentID != "" {
		holder, err := s.st.Location(ctx, l.ParentID)
		if err != nil {
			return none, codedStorageErr(err)
		}
		in.Holder, in.HolderAbout = holder.Name, holder.Description
	}
	chars, err := s.st.Characters(ctx, l.WorldID)
	if err != nil {
		return none, codedStorageErr(err)
	}
	player := ""
	for _, c := range chars {
		in.People = append(in.People, c.Name)
		if c.IsPlayer {
			player = c.Name
		}
	}
	msgs, err := s.st.LocationStory(ctx, l.ID, placeStoryFirst, placeStoryLast)
	if err != nil {
		return none, codedStorageErr(err)
	}
	for _, m := range msgs {
		if text := clipRunes(strings.TrimSpace(m.Content), placeStoryRunes); text != "" {
			in.Story = append(in.Story, speakerOf(m, scene{player: store.Character{Name: player}})+": "+text)
		}
	}
	seed := strings.Join(nonBlank(l.Name, in.Holder, in.Description, in.Wish), "\n")
	in.Lore, _ = s.seededLore(ctx, l.WorldID, seed, conceiveLoreRunes)
	if info, _ := s.settings.serverInfo(ctx); !info.Kobold {
		in.Shape = true
	}

	s.queue.stage(l.WorldID, StageDescribing)
	ask, grammar := prompt.BuildDescribePlace(in)
	t := 0.6
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.DescribePlace, Messages: ask,
		MaxTokens: prompt.DescribePlaceMaxTokens, Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar})
	if ctx.Err() != nil {
		return none, apperr.New(apperr.CodeLLMAborted, "stopped")
	}
	if err != nil {
		return none, err
	}
	out, err := prompt.ParseDescribePlace(res.Text, in)
	s.capture(capture.Record{Purpose: capture.DescribePlace, WorldID: l.WorldID, MsgIdx: -1, Messages: ask, Grammar: grammar},
		in, res.Text, out, err)
	if err != nil {
		return none, apperr.New(apperr.CodeLLMBadResponse, "%v", err)
	}
	return out, nil
}

// undescribedKey holds the ids of the places added by going to them (GoToNewPlace) that wait for
// a description. Only those are described unasked.
func undescribedKey(worldID string) string { return "places.undescribed." + worldID }

func undescribed(ctx context.Context, st *store.Store, worldID string) []string {
	v, _ := st.Setting(ctx, undescribedKey(worldID), "")
	var ids []string
	if v == "" || json.Unmarshal([]byte(v), &ids) != nil {
		return nil
	}
	return ids
}

func setUndescribed(ctx context.Context, st *store.Store, worldID string, ids []string) error {
	b, _ := json.Marshal(ids)
	return st.SetSetting(ctx, undescribedKey(worldID), string(b))
}

// describeNext describes one waiting place, once the story has told of it and moved on: while
// the arrival is the last thing said it may still be regenerated. A place described by hand
// meanwhile, or gone, waits no more, nor does one whose answer was of no use.
func (s *ChatService) describeNext(ctx context.Context, worldID string) error {
	for _, id := range undescribed(ctx, s.st, worldID) {
		settle := func(st *store.Store) error {
			return setUndescribed(ctx, st, worldID, slices.DeleteFunc(undescribed(ctx, st, worldID), func(x string) bool { return x == id }))
		}
		l, err := s.st.Location(ctx, id)
		if err != nil && apperr.CodeOf(codedStorageErr(err)) != apperr.CodeNotFound {
			return codedStorageErr(err)
		}
		if err != nil || !blank(l.Description) {
			if err := settle(s.st); err != nil {
				return codedStorageErr(err)
			}
			continue
		}
		told, err := s.toldOf(ctx, l)
		if err != nil {
			return codedStorageErr(err)
		}
		if !told {
			continue
		}
		got, err := s.describePlace(ctx, l, "")
		noted(ctx, func(n *ActivityEntry) { n.Capture, n.MsgIdx = capture.DescribePlace, -1 })
		if err != nil {
			if apperr.CodeOf(err) == apperr.CodeLLMBadResponse {
				_ = settle(s.st)
			}
			return err
		}
		if err := s.st.Atomic(ctx, func(tx *store.Store) error {
			// Written by hand while the model wrote: theirs stands.
			now, err := tx.Location(ctx, id)
			if err != nil {
				return err
			}
			if blank(now.Description) {
				if err := tx.UpdateLocation(ctx, id, now.Name, got.Description); err != nil {
					return err
				}
				if err := tx.SetSpots(ctx, id, cleanSpots(append(now.Spots, got.Spots...))); err != nil {
					return err
				}
				if got.Indoors {
					if err := tx.SetIndoors(ctx, id, true); err != nil {
						return err
					}
				}
			}
			return settle(tx)
		}); err != nil {
			return codedStorageErr(err)
		}
		noted(ctx, func(n *ActivityEntry) { n.Code, n.Names = "described", []string{l.Name} })
		s.queue.report(EventMap, MapUpdated{WorldID: worldID})
		return nil
	}
	return nil
}

// toldOf reports whether something was told at a place and the player has carried on from it, by
// a line of theirs or by leaving.
func (s *ChatService) toldOf(ctx context.Context, l store.Location) (bool, error) {
	msgs, err := s.st.LocationStory(ctx, l.ID, placeStoryFirst, placeStoryLast)
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(msgs, func(m store.Message) bool { return m.Role != store.RolePlayer })
	if i < 0 {
		return false, nil
	}
	if slices.ContainsFunc(msgs[i:], func(m store.Message) bool { return m.Role == store.RolePlayer }) {
		return true, nil
	}
	open, err := s.st.OpenScene(ctx, l.WorldID)
	return open.LocationID != l.ID, err
}
