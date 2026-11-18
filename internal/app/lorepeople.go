package app

import (
	"context"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Characters from lorebooks. A background pass reads each lore entry once (after the place
// pass, under the same "grow from lore" switch) and records whether it describes one person
// who could walk into a scene. Those people are offered among the New Character screen's
// ideas; picking one fleshes the entry out into a whole card (the Conceive call, with the
// entry as the card to keep), which the user reviews before anything is stored. The entry
// stays and is linked to the character: while they are in the scene it is left out of the
// lore blocks, since their card says it. An entry naming somebody already in the cast is
// linked to them and never offered.

// KindPeople is the background step that reads the lorebooks for people.
const KindPeople = "people"

// StageReadingPeople is the stage shown while the people pass reads the lorebooks.
const StageReadingPeople = "people"

// peopleBatchesPerRun bounds the people pass in one background run.
const peopleBatchesPerRun = 2

// readPeople runs up to maxBatches of the people pass. It reports how many entries it read.
func (s *ChatService) readPeople(ctx context.Context, worldID string, maxBatches int) (int, error) {
	client := s.settings.llmClient()
	if client == nil {
		return 0, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	read, found := 0, 0
	for range maxBatches {
		if ctx.Err() != nil {
			break
		}
		batch, err := s.st.UnreadPeople(ctx, worldID, prompt.PeopleBatch)
		if err != nil {
			return read, codedStorageErr(err)
		}
		if len(batch) == 0 {
			break
		}
		cands := make([]prompt.PlaceCandidate, len(batch))
		for i, e := range batch {
			cands[i] = prompt.PlaceCandidate{Title: firstOf(e.Title, strings.Join(e.Keys, ", ")), Keys: e.Keys, Content: e.Content}
		}
		s.queue.stage(worldID, StageReadingPeople)
		msgs, grammar := prompt.BuildPeople(w.Name, cands)
		t := 0.1
		res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.People,
			Messages: msgs, MaxTokens: prompt.PeopleMaxTokens, Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
		})
		if err != nil {
			return read, err
		}
		if ctx.Err() != nil {
			break
		}
		answers, err := prompt.ParsePeople(res.Text, cands)
		s.capture(capture.Record{Purpose: capture.People, WorldID: worldID, MsgIdx: -1, Messages: msgs, Grammar: grammar},
			prompt.PeopleInput{WorldName: w.Name, Candidates: cands}, res.Text, answers, err)
		noted(ctx, func(n *ActivityEntry) { n.Capture, n.MsgIdx = capture.People, -1 })
		// An unreadable answer reads its batch as nobody, as memory saves an empty window,
		// rather than block every later entry behind it; the capture keeps it for replay.
		for i, e := range batch {
			a := answers[i] // an entry the answer skipped reads as "not a person"
			if err := s.st.SetPersonInfo(ctx, e.ID, a.Person, a.Name, a.At); err != nil {
				return read, codedStorageErr(err)
			}
			read++
			if a.Person {
				found++
				if err := s.linkLoreCast(ctx, worldID, e.ID, a.Name); err != nil {
					return read, err
				}
			}
		}
	}
	if read > 0 {
		noted(ctx, func(n *ActivityEntry) { n.Code, n.N, n.M = "peopleRead", read, found })
	}
	return read, nil
}

// linkLoreCast links a lore person to the character of that name, if the cast has one not
// linked yet: the entry then leaves the prompt while they are present, and is not offered.
func (s *ChatService) linkLoreCast(ctx context.Context, worldID, entryID, name string) error {
	cast, err := s.st.Characters(ctx, worldID)
	if err != nil {
		return codedStorageErr(err)
	}
	links, err := s.st.CharacterLore(ctx, worldID)
	if err != nil {
		return codedStorageErr(err)
	}
	for _, c := range cast {
		if !c.IsPlayer && links[c.ID] == "" && prompt.SameName(c.Name, name) {
			return codedStorageErr(s.st.SetCharacterLore(ctx, c.ID, entryID))
		}
	}
	return nil
}

// sceneLoreSkip lists the lore entries the scene's prompt already carries: the place's own
// entry, whose text is the location description, and those of the present characters made
// from lore, whose cards say it: the entry linked to them and any other entry the people pass
// found about somebody of their name (a book may describe a person twice).
func (s *ChatService) sceneLoreSkip(ctx context.Context, sc scene) []string {
	var skip []string
	if sc.location != nil && sc.location.LoreEntryID != "" {
		skip = append(skip, sc.location.LoreEntryID)
	}
	if len(sc.present) == 0 {
		return skip
	}
	links, err := s.st.CharacterLore(ctx, sc.world.ID)
	if err != nil {
		return skip
	}
	people, err := s.st.PersonEntries(ctx, sc.world.ID)
	if err != nil {
		people = nil
	}
	for _, c := range sc.present {
		e := links[c.ID]
		if e == "" {
			continue
		}
		skip = append(skip, e)
		for _, p := range people {
			if p.ID != e && prompt.SameName(p.Name, c.Name) {
				skip = append(skip, p.ID)
			}
		}
	}
	return skip
}

// lorePeople are the lore people worth offering: nobody of the cast holds them, by link or
// by name, and each once (a book may describe somebody in two entries: the first is offered).
func lorePeople(people []store.PersonEntry, cast []store.Character, links map[string]string) []store.PersonEntry {
	held := map[string]bool{}
	for _, e := range links {
		held[e] = true
	}
	var out []store.PersonEntry
	for _, p := range people {
		if held[p.ID] || inCast(p.Name, cast) || slices.ContainsFunc(out, func(o store.PersonEntry) bool { return prompt.SameName(o.Name, p.Name) }) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// lorePerson reads a lore entry of the world as a person to make a character of: one the
// people pass found, or any entry the user picks on the Lore screen (named then by its title,
// else its first key). An entry a character already holds is refused.
func (s *ChatService) lorePerson(ctx context.Context, worldID, entryID string) (store.PersonEntry, error) {
	p, w, err := s.st.PersonEntry(ctx, entryID)
	if err != nil || w != worldID {
		return store.PersonEntry{}, apperr.New(apperr.CodeNotFound, "lore entry not in world")
	}
	links, err := s.st.CharacterLore(ctx, worldID)
	if err != nil {
		return store.PersonEntry{}, codedStorageErr(err)
	}
	for _, e := range links {
		if e == entryID {
			return store.PersonEntry{}, apperr.New(apperr.CodeInvalidInput, "a character holds this entry")
		}
	}
	if strings.TrimSpace(p.Content) == "" {
		return store.PersonEntry{}, apperr.New(apperr.CodeInvalidInput, "the entry is empty")
	}
	if p.Name == "" {
		p.Name = strings.TrimSpace(p.Title)
		if p.Name == "" && len(p.Keys) > 0 {
			p.Name = strings.TrimSpace(p.Keys[0])
		}
	}
	return p, nil
}

// lorePlace finds the map place a lore person is said to be at: a place of that name (or
// one name holding the other), else the place drawn from a lore entry titled or keyed so.
func (s *ChatService) lorePlace(ctx context.Context, worldID, at string) string {
	at = strings.TrimSpace(at)
	if at == "" {
		return ""
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return ""
	}
	for _, l := range locs {
		if prompt.SameName(l.Name, at) || strings.EqualFold(l.Name, at) {
			return l.ID
		}
	}
	for _, l := range locs {
		if l.LoreEntryID == "" {
			continue
		}
		e, err := s.st.LoreEntry(ctx, l.LoreEntryID)
		if err != nil {
			continue
		}
		for _, k := range append([]string{e.Title}, e.Keys...) {
			if strings.EqualFold(strings.TrimSpace(k), at) {
				return l.ID
			}
		}
	}
	for _, l := range locs {
		if len([]rune(l.Name)) >= 4 && containsFold(at, l.Name) {
			return l.ID
		}
	}
	return ""
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// DraftFromLore fleshes a lore person out into a whole card: the entry is the card to keep,
// every fact of it written again, and what it leaves open is invented to fit the world (the
// lore the person calls up, the cast). They are placed where the entry says they are found,
// when that is on the map. Nothing is stored: the user reviews the card and keeps it through
// AdoptFromLore.
func (s *ChatService) DraftFromLore(ctx context.Context, worldID, entryID string) (Conceived, error) {
	var out Conceived
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		p, err := s.lorePerson(ctx, worldID, entryID)
		if err != nil {
			return err
		}
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		s.queue.stage(worldID, StageConceiving)
		out, err = s.draftLore(ctx, client, sc, p)
		return err
	})
	return out, err
}

// draftLore fleshes a lore person out inside a queue job that holds the model.
func (s *ChatService) draftLore(ctx context.Context, client *llm.Client, sc scene, p store.PersonEntry) (Conceived, error) {
	self := store.Character{Name: p.Name, Description: strings.TrimSpace(p.Content)}
	req := ConceiveRequest{PlaceID: s.lorePlace(ctx, sc.world.ID, p.Place), skipLore: p.ID}
	in, placeID, err := s.conceiveInput(ctx, sc, req, nil, &self)
	if err != nil {
		return Conceived{}, err
	}
	msgs, grammar := prompt.BuildConceive(in)
	t := 0.8
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Conceive,
		Messages: msgs, MaxTokens: prompt.ConceiveMaxTokens,
		Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
	})
	if ctx.Err() != nil {
		return Conceived{}, apperr.New(apperr.CodeLLMAborted, "stopped")
	}
	if err != nil {
		return Conceived{}, err
	}
	con, err := prompt.ParseConceive(res.Text, in)
	s.capture(capture.Record{Purpose: capture.Conceive, WorldID: sc.world.ID, MsgIdx: lastIdx(sc.msgs),
		Messages: msgs, Grammar: grammar}, in, res.Text, con, err)
	if err != nil {
		return Conceived{}, apperr.New(apperr.CodeLLMBadResponse, "%v", err)
	}
	out := conceivedOf(con, placeID)
	out.Fields.Name = p.Name
	return out, nil
}

// AdoptFromLore stores a lore person's reviewed card as AdoptCharacter does (state, past as
// memory only they hold, their place, how they look) and links them to the entry.
func (s *ChatService) AdoptFromLore(ctx context.Context, worldID, entryID string, c Conceived, bringIn bool) (Adopted, error) {
	if blank(c.Fields.Name) {
		return Adopted{}, apperr.New(apperr.CodeInvalidInput, "character name is empty")
	}
	p, err := s.lorePerson(ctx, worldID, entryID)
	if err != nil {
		return Adopted{}, err
	}
	var out Adopted
	err = s.queue.run(ctx, worldID, func(ctx context.Context) error {
		out, err = s.adoptLore(ctx, worldID, p, c, bringIn)
		return err
	})
	return out, err
}

// adoptLore stores a lore person's card inside a queue job: linked to the entry, placed, and
// with how they look drafted for the image prompts.
func (s *ChatService) adoptLore(ctx context.Context, worldID string, p store.PersonEntry, c Conceived, bringIn bool) (Adopted, error) {
	var out Adopted
	ch, err := s.storeConceived(ctx, worldID, c)
	if err != nil {
		return out, err
	}
	out.Character = ch
	if err := s.st.SetCharacterLore(ctx, ch.ID, p.ID); err != nil {
		return out, codedStorageErr(err)
	}
	// An entry the people pass missed is a person now: their other entries go by this name.
	if p.Status != store.PersonYes {
		if err := s.st.SetPersonInfo(ctx, p.ID, true, ch.Name, p.Place); err != nil {
			return out, codedStorageErr(err)
		}
	}
	if c.PlaceID != "" {
		if out.Present, err = s.placeNew(ctx, worldID, ch.ID, c.PlaceID, bringIn); err != nil {
			return out, err
		}
	}
	if client := s.settings.llmClient(); client != nil {
		s.seedAppearance(ctx, client, ch.ID)
	}
	out.Character, _ = s.st.Character(ctx, ch.ID)
	return out, nil
}

// LoreHolders maps each lore entry a character holds (was made from, or found in) to that
// character's name, for the Lore screen.
func (s *LoreService) LoreHolders(ctx context.Context, worldID string) (map[string]string, error) {
	links, err := s.chat.st.CharacterLore(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	cast, err := s.chat.st.Characters(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	out := map[string]string{}
	for _, c := range cast {
		if e := links[c.ID]; e != "" {
			out[e] = c.Name
		}
	}
	return out, nil
}

// DismissLorePerson stops a lore person from being offered. Editing the entry does not bring
// them back.
func (s *CharacterService) DismissLorePerson(ctx context.Context, worldID, entryID string) error {
	_, w, err := s.st.PersonEntry(ctx, entryID)
	if err != nil || w != worldID {
		return apperr.New(apperr.CodeNotFound, "lore person not in world")
	}
	return codedStorageErr(s.st.DismissPerson(ctx, entryID))
}

// EventLoreReading reports how far "Read the lorebooks now" has come.
const EventLoreReading = "lore.reading"

// LoreReading is the payload of EventLoreReading: what is being read (places, then people)
// and how many entries are left of it.
type LoreReading struct {
	WorldID string `json:"worldId"`
	Phase   string `json:"phase"`
	Left    int    `json:"left"`
}

// LoreReadStatus says how much of a world's lore the background passes have yet to read.
type LoreReadStatus struct {
	Places int `json:"places"`
	People int `json:"people"`
	// Found is how many people the lore holds that nobody of the cast is yet.
	Found int `json:"found"`
}

// ReadStatus says how much of the lore is left to read, for the Lore screen.
func (s *LoreService) ReadStatus(ctx context.Context, worldID string) (LoreReadStatus, error) {
	st := s.chat.st
	places, people, err := st.LoreUnread(ctx, worldID)
	if err != nil {
		return LoreReadStatus{}, codedStorageErr(err)
	}
	out := LoreReadStatus{Places: places, People: people}
	found, err := st.PersonEntries(ctx, worldID)
	if err != nil {
		return out, codedStorageErr(err)
	}
	cast, err := st.Characters(ctx, worldID)
	if err != nil {
		return out, codedStorageErr(err)
	}
	links, err := st.CharacterLore(ctx, worldID)
	if err != nil {
		return out, codedStorageErr(err)
	}
	out.Found = len(lorePeople(found, cast, links))
	return out, nil
}

// ReadAll reads every lore entry the background passes have not reached, places first and
// then people, at once rather than a few a turn, reporting how many are left as it goes
// (EventLoreReading). Places are not drawn: the map and the cast still grow as the story
// reaches them. The user waits; Stop keeps what was read.
func (s *LoreService) ReadAll(ctx context.Context, worldID string) (LoreReadStatus, error) {
	c := s.chat
	err := c.queue.run(ctx, worldID, func(ctx context.Context) error {
		for _, phase := range []struct {
			name string
			read func(context.Context, string, int) (int, error)
		}{{"places", c.readPlaces}, {"people", c.readPeople}} {
			retries := 0
			for ctx.Err() == nil {
				places, people, err := c.st.LoreUnread(ctx, worldID)
				if err != nil {
					return codedStorageErr(err)
				}
				left := places
				if phase.name == "people" {
					left = people
				}
				c.queue.report(EventLoreReading, LoreReading{WorldID: worldID, Phase: phase.name, Left: left})
				if left == 0 {
					break
				}
				n, err := phase.read(ctx, worldID, 1)
				if apperr.CodeOf(err) == apperr.CodeLLMBadResponse && retries < 2 {
					retries++ // the same batch again; a third unreadable answer stops
					continue
				}
				if err != nil {
					return err
				}
				retries = 0
				if n == 0 {
					break
				}
			}
		}
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		return nil
	})
	if err != nil {
		return LoreReadStatus{}, err
	}
	return s.ReadStatus(ctx, worldID)
}
