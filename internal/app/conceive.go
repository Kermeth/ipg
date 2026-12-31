package app

import (
	"context"
	"math/rand/v2"
	"strings"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/inspire"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// A new character from an idea: the user's line, rolled ingredients (internal/inspire), a
// spark's pitch, or a gap in the world. Conceive asks the model for a whole card and stores
// nothing; AdoptCharacter writes what the user kept, with the same seeding an imported
// card's tidy does (state, past as memory, bonds), places them on the map and drafts how
// they look for the image prompts.

// StageConceiving is the stage shown while a character is invented.
const StageConceiving = "conceiving"

// conceiveLoreRunes caps the lore an idea brings into the call.
const conceiveLoreRunes = 2400

// ConceiveRequest is what a new character is invented from. Every field may be empty but
// not all of them: an idea, a name or traits at least.
type ConceiveRequest struct {
	Idea string `json:"idea"`
	Name string `json:"name"`
	// Traits are rolled rows by table id (inspire.Tables); the text is Go's, never the screen's.
	Traits map[string]int `json:"traits"`
	// PlaceID is a map place they belong to.
	PlaceID string `json:"placeId"`
	// BondTo is a cast name or "{{user}}", Bond what they are to them.
	BondTo string `json:"bondTo"`
	Bond   string `json:"bond"`
	// skipLore is a lore entry left out of the lore the call reads: the one a lore person is
	// fleshed out from, which their card already carries.
	skipLore string
}

// Conceived is a proposed character, nothing of it stored.
type Conceived struct {
	Fields    store.CharacterFields `json:"fields"`
	Outfit    string                `json:"outfit"`
	Inventory []string              `json:"inventory"`
	Backstory []prompt.Past         `json:"backstory"`
	PlaceID   string                `json:"placeId"`
}

// RollTraits rolls the inspiration tables for the world's setting (InspireSetting), keeping
// the locked rows. No model call.
func (s *CharacterService) RollTraits(ctx context.Context, worldID string, locked map[string]int) ([]inspire.Trait, error) {
	setting, err := s.InspireSetting(ctx, worldID)
	if err != nil {
		return nil, err
	}
	return inspire.Roll(locked, setting.Setting, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))), nil
}

// InspireSettingView is the setting a world's ingredients are rolled for, and whether it was
// guessed from the world's description rather than chosen.
type InspireSettingView struct {
	Setting string `json:"setting"`
	Guessed bool   `json:"guessed"`
}

func inspireSettingKey(worldID string) string { return "inspire.setting." + worldID }

// InspireSetting is the setting a world's ingredients are rolled for: the user's choice, or,
// until they choose, a guess from the world's name and description ("" for rows that fit any
// world).
func (s *CharacterService) InspireSetting(ctx context.Context, worldID string) (InspireSettingView, error) {
	const unset = "?"
	v, err := s.st.Setting(ctx, inspireSettingKey(worldID), unset)
	if err != nil {
		return InspireSettingView{}, codedStorageErr(err)
	}
	if v != unset && inspire.ValidSetting(v) {
		return InspireSettingView{Setting: v}, nil
	}
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return InspireSettingView{}, codedStorageErr(err)
	}
	return InspireSettingView{Setting: inspire.Guess(w.Name + "\n" + w.Description), Guessed: true}, nil
}

// SetInspireSetting chooses the setting a world's ingredients are rolled for: one of
// inspire.Settings, or "" for rows that fit any world.
func (s *CharacterService) SetInspireSetting(ctx context.Context, worldID, setting string) error {
	if !inspire.ValidSetting(setting) {
		return apperr.New(apperr.CodeInvalidInput, "unknown setting")
	}
	return codedStorageErr(s.st.SetSetting(ctx, inspireSettingKey(worldID), setting))
}

// Conceive invents a character from the request, to fit the world: the lore the idea
// activates and the cast are in the call. Nothing is stored.
func (s *ChatService) Conceive(ctx context.Context, worldID string, req ConceiveRequest) (Conceived, error) {
	traits := inspire.Resolve(req.Traits)
	if blank(req.Idea) && blank(req.Name) && len(traits) == 0 {
		return Conceived{}, apperr.New(apperr.CodeInvalidInput, "nothing to invent from")
	}
	var out Conceived
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		out, err = s.conceiveIn(ctx, client, sc, req, traits)
		return err
	})
	return out, err
}

// conceiveIn invents a character inside a queue job that already holds the model.
func (s *ChatService) conceiveIn(ctx context.Context, client *llm.Client, sc scene, req ConceiveRequest, traits []inspire.Trait) (Conceived, error) {
	in, placeID, err := s.conceiveInput(ctx, sc, req, traits, nil)
	if err != nil {
		return Conceived{}, err
	}
	s.queue.stage(sc.world.ID, StageConceiving)
	msgs, grammar := prompt.BuildConceive(in)
	t := 0.9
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
	c, err := prompt.ParseConceive(res.Text, in)
	s.capture(capture.Record{Purpose: capture.Conceive, WorldID: sc.world.ID, MsgIdx: lastIdx(sc.msgs),
		Messages: msgs, Grammar: grammar}, in, res.Text, c, err)
	if err != nil {
		return Conceived{}, apperr.New(apperr.CodeLLMBadResponse, "%v", err)
	}
	return conceivedOf(c, placeID), nil
}

// conceiveInput gathers what a character is invented from, and the place id it names.
// self, when set, is the existing character being fleshed out: their card is kept as given
// facts, and they are not listed as somebody else in the cast.
func (s *ChatService) conceiveInput(ctx context.Context, sc scene, req ConceiveRequest, traits []inspire.Trait, self *store.Character) (prompt.ConceiveInput, string, error) {
	in := prompt.ConceiveInput{
		WorldName: sc.world.Name, WorldDescription: sc.world.Description, WorldRules: sc.world.Rules, PlayerName: sc.player.Name,
		Idea: strings.TrimSpace(req.Idea), Name: strings.TrimSpace(req.Name), Bond: strings.TrimSpace(req.Bond),
	}
	for _, t := range traits {
		in.Traits = append(in.Traits, t.Prompt())
	}
	locs, err := s.st.Locations(ctx, sc.world.ID)
	if err != nil {
		return in, "", codedStorageErr(err)
	}
	locName := placeNames(locs)
	placeID := ""
	if n, ok := locName[req.PlaceID]; ok {
		in.Place, placeID = n, req.PlaceID
	}
	for _, c := range sc.cast {
		if c.IsPlayer || (self != nil && c.ID == self.ID) {
			continue
		}
		in.Cast = append(in.Cast, prompt.OpeningChar{Name: c.Name, Core: prompt.CoreOf(toPromptChar(c), plainEx(c, sc)), Where: locName[c.LocationID]})
		if prompt.SameName(req.BondTo, c.Name) {
			in.BondTo = c.Name
		}
	}
	if prompt.BondIsPlayer(req.BondTo) {
		in.BondTo = "{{user}}"
	}
	if in.BondTo == "" {
		in.Bond = ""
	}
	// The world's lore, as the idea calls it up: its names and customs are what make a new
	// person belong.
	seed := strings.Join(nonBlank(in.Idea, in.Name, strings.Join(in.Traits, "\n"), in.Place, in.Bond), "\n")
	if self != nil {
		e := &prompt.ExistingCard{Description: self.Description, Personality: self.Personality, Core: self.Core,
			Examples: strings.TrimSpace(strings.ReplaceAll(self.MesExample, "<START>", ""))}
		for _, b := range self.Bonds {
			e.Bonds = append(e.Bonds, b.With+": "+b.Bond)
		}
		e.Player = self.IsPlayer
		in.Existing, in.Name = e, self.Name
		seed = strings.Join(nonBlank(seed, self.Name, self.Core, self.Description, self.Personality), "\n")
	}
	in.Lore, _ = s.seededLore(ctx, sc.world.ID, seed, conceiveLoreRunes, req.skipLore)
	// Only KoboldCpp enforces the grammar; anywhere else the prompt must state the shape.
	if info, _ := s.settings.serverInfo(ctx); !info.Kobold {
		in.Shape = true
	}
	return in, placeID, nil
}

// seededLore is the lore that words from outside the story call up, such as the user's idea, cut
// to maxRunes, and the entries hit.
func (s *ChatService) seededLore(ctx context.Context, worldID, seed string, maxRunes int, skip ...string) (string, []LoreHit) {
	lr := s.loreBlocks(ctx, worldID, []store.Message{{Role: store.RoleNarrator, Content: seed}}, s.lazyEmbed(ctx, seed), skip...)
	return clipRunes(strings.TrimSpace(strings.Join(nonBlank(lr.before, lr.after), "\n\n")), maxRunes), lr.hits
}

// conceivedOf turns the model's character into the fields the review screen edits.
func conceivedOf(c prompt.Conception, placeID string) Conceived {
	f := store.CharacterFields{
		Name: c.Name, Description: c.Description, Personality: c.Personality, Core: c.Core,
		AlternateGreetings: []string{}, Strengths: c.Strengths, Weaknesses: c.Weaknesses,
		MesExample: prompt.ExampleBlock(c.Examples), Bonds: []store.Bond{},
	}
	for _, b := range c.Bonds {
		f.Bonds = append(f.Bonds, store.Bond{With: b.With, Bond: b.Bond, Closeness: b.Closeness})
	}
	f.Bonds = store.CleanBonds(f.Bonds)
	inv := c.Inventory
	if inv == nil {
		inv = []string{}
	}
	past := c.Backstory
	if past == nil {
		past = []prompt.Past{}
	}
	return Conceived{Fields: f, Outfit: c.Outfit, Inventory: inv, Backstory: past, PlaceID: placeID}
}

// Adopted is a new character, and whether they came into the scene.
type Adopted struct {
	Character store.Character `json:"character"`
	Present   bool            `json:"present"`
}

// AdoptCharacter stores a conceived character as the user left it: the card, what they wear
// and carry, their past as memory only they hold, and their place on the map. A place that is
// where the scene is brings them into it only with bringIn; otherwise they wait offstage, since
// presence and position move together. How they look is drafted for the image prompts last,
// and a failure there costs only that.
func (s *ChatService) AdoptCharacter(ctx context.Context, worldID string, c Conceived, bringIn bool) (Adopted, error) {
	if blank(c.Fields.Name) {
		return Adopted{}, apperr.New(apperr.CodeInvalidInput, "character name is empty")
	}
	var out Adopted
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		ch, err := s.storeConceived(ctx, worldID, c)
		if err != nil {
			return err
		}
		out.Character = ch
		if c.PlaceID != "" {
			if out.Present, err = s.placeNew(ctx, worldID, ch.ID, c.PlaceID, bringIn); err != nil {
				return err
			}
		}
		if client := s.settings.llmClient(); client != nil {
			s.queue.stage(worldID, StageConceiving)
			s.seedAppearance(ctx, client, ch.ID)
		}
		out.Character, _ = s.st.Character(ctx, ch.ID)
		return nil
	})
	return out, err
}

// storeConceived writes a conceived character's card, state and past, placed nowhere.
func (s *ChatService) storeConceived(ctx context.Context, worldID string, c Conceived) (store.Character, error) {
	f := c.Fields
	f.Name = strings.TrimSpace(f.Name)
	f.Scenario, f.FirstMes, f.AlternateGreetings = "", "", []string{}
	f.Bonds = store.CleanBonds(f.Bonds)
	ch, err := s.st.CreateCharacter(ctx, worldID, f, "")
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	var inv []string
	for _, x := range c.Inventory {
		if x = strings.TrimSpace(x); x != "" {
			inv = append(inv, x)
		}
	}
	if err := s.seedCardState(ctx, ch, strings.TrimSpace(c.Outfit), inv); err != nil {
		return ch, err
	}
	var past []prompt.Past
	for _, p := range c.Backstory {
		if p.Text = strings.TrimSpace(p.Text); p.Text != "" {
			p.Importance = min(max(p.Importance, 1), 10)
			past = append(past, p)
		}
	}
	return ch, s.addBackstory(ctx, ch, ch.Name, past)
}

// placeNew puts a new character at a map place. Where the scene is, that means joining it,
// which only bringIn allows; otherwise they stay offstage. It reports whether they joined.
func (s *ChatService) placeNew(ctx context.Context, worldID, characterID, locationID string, bringIn bool) (bool, error) {
	l, err := s.st.Location(ctx, locationID)
	if err != nil || l.WorldID != worldID {
		return false, nil
	}
	open, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	if open.LocationID != "" && open.LocationID == locationID {
		if !bringIn {
			return false, nil
		}
		return true, codedStorageErr(joinScene(ctx, s.st, worldID, open, characterID))
	}
	return false, codedStorageErr(s.st.SetCharacterLocation(ctx, characterID, locationID))
}

// nonBlank keeps the strings that are not blank, trimmed.
func nonBlank(parts ...string) []string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// clipRunes cuts s to at most n runes.
func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// StageSparking is the stage shown while three people are proposed.
const StageSparking = "sparking"

// sparksTimeout bounds the call that proposes them.
const sparksTimeout = 120 * time.Second

// Spark is a proposed person, with the map place's id when it names one.
type Spark struct {
	prompt.SparkCard
	PlaceID string `json:"placeId"`
}

// SuggestCharacters proposes three people who could join the world, pulled in different
// directions (prompt.SparkDirections), from the world, the map (empty places first), the
// cast, the open threads, the lore's titles, the user's wish and any rolled traits. It works
// before the story begins and changes nothing.
func (s *ChatService) SuggestCharacters(ctx context.Context, worldID, hint string, traits map[string]int) ([]Spark, error) {
	var out []Spark
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		in, placeIDs, err := s.sparksInput(ctx, sc, hint, inspire.Resolve(traits))
		if err != nil {
			return err
		}
		s.queue.stage(worldID, StageSparking)
		msgs, grammar := prompt.BuildSparks(in)
		cctx, cancel := context.WithTimeout(ctx, sparksTimeout)
		defer cancel()
		t := 1.0
		res, err := client.Chat(cctx, llm.ChatRequest{Purpose: capture.Sparks,
			Messages: msgs, MaxTokens: prompt.SparksMaxTokens,
			Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
		})
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil {
			return err
		}
		cards := prompt.ParseSparks(res.Text, in)
		s.capture(capture.Record{Purpose: capture.Sparks, WorldID: worldID, MsgIdx: lastIdx(sc.msgs),
			Messages: msgs, Grammar: grammar}, in, res.Text, cards, nil)
		if len(cards) == 0 {
			return apperr.New(apperr.CodeLLMBadResponse, "no usable spark")
		}
		for _, c := range cards {
			out = append(out, Spark{SparkCard: c, PlaceID: placeIDs[c.Place]})
		}
		return nil
	})
	return out, err
}

// sparksInput gathers what the sparks are proposed from, and the place ids by name.
func (s *ChatService) sparksInput(ctx context.Context, sc scene, hint string, traits []inspire.Trait) (prompt.SparksInput, map[string]string, error) {
	in := prompt.SparksInput{
		WorldName: sc.world.Name, WorldDescription: sc.world.Description, PlayerName: sc.player.Name,
		Hint: strings.TrimSpace(hint),
	}
	for _, t := range traits {
		in.Traits = append(in.Traits, t.Prompt())
	}
	locs, err := s.st.Locations(ctx, sc.world.ID)
	if err != nil {
		return in, nil, codedStorageErr(err)
	}
	residents := map[string]int{}
	for _, c := range sc.cast {
		if !c.IsPlayer && c.LocationID != "" {
			residents[c.LocationID]++
		}
	}
	ids, names := map[string]string{}, map[string]string{}
	for _, l := range labelled(locs) {
		ids[l.Name], names[l.ID] = l.ID, l.Name
		in.Places = append(in.Places, prompt.SparkPlace{Name: l.Name, Residents: residents[l.ID]})
	}
	for _, c := range sc.cast {
		if !c.IsPlayer {
			in.Cast = append(in.Cast, prompt.OpeningChar{Name: c.Name, Core: prompt.CoreOf(toPromptChar(c), plainEx(c, sc)), Where: names[c.LocationID]})
		}
	}
	threads, err := s.st.Threads(ctx, sc.world.ID)
	if err != nil {
		return in, nil, codedStorageErr(err)
	}
	for _, t := range threads {
		if t.Status == store.ThreadOpen && len(in.Threads) < prompt.PromptThreads {
			in.Threads = append(in.Threads, t.Text)
		}
	}
	// A wish (or traits) calls up the lore it touches, sent whole; every other entry of an
	// enabled book goes by title and the gist of its first sentence, within tight caps.
	shown := map[string]bool{}
	if seed := strings.Join(nonBlank(in.Hint, strings.Join(in.Traits, "\n")), "\n"); seed != "" {
		text, hits := s.seededLore(ctx, sc.world.ID, seed, prompt.MaxSparkLoreText)
		in.LoreText = text
		for _, h := range hits {
			shown[h.ID] = !h.Dropped
		}
	}
	books, err := s.st.Lorebooks(ctx, sc.world.ID)
	if err != nil {
		return in, nil, codedStorageErr(err)
	}
	enabled := map[string]bool{}
	for _, b := range books {
		enabled[b.ID] = b.Enabled
	}
	if entries, err := s.st.WorldLore(ctx, sc.world.ID); err == nil {
		for _, e := range entries {
			if e.Enabled && enabled[e.LorebookID] && !shown[e.ID] && strings.TrimSpace(e.Title) != "" {
				in.Lore = append(in.Lore, prompt.SparkLore{Title: strings.TrimSpace(e.Title), Gist: prompt.LoreGist(e.Content)})
			}
		}
	}
	return in, ids, nil
}
