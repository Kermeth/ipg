package prompt

import (
	"regexp"
	"slices"
	"strings"

	"ipg/internal/llm"
	"ipg/internal/preset"
)

// Character is what the builder needs to know about one person.
type Character struct {
	ID          string
	Name        string
	Description string
	Personality string
	// Core is one line of who they are; empty derives it (see CoreOf).
	Core string
	// Role is what the story calls them by when not by name ("innkeeper at Rusty Anchor").
	Role       string
	Scenario   string
	MesExample string
	// Strengths and weaknesses count for dice rolls.
	Strengths  []string
	Weaknesses []string
	// Bonds are who they are to others from before the story.
	Bonds []Bond
	// Lately are their lasting changes (the arc pass), as far as whoever this prompt is for
	// may know them, most important first; Want is what they are after now. Opinions are what
	// they now think of others (shown only for people present).
	Lately []string
	// PlayerView is the speaker's own standing decision about the current
	// player. It is also part of Lately for the card and older presets.
	PlayerView    string
	DecisionBasis string
	Want          string
	Opinions      []Opinion
}

// Opinion is what one character now thinks of another.
type Opinion struct {
	Of   string
	Text string
}

// NarratorName is how the narrator appears in transcripts and prompts.
const NarratorName = "Narrator"

// Narrator is the pseudo-character who answers when no one in particular is addressed.
func Narrator() Character {
	return Character{
		Name: NarratorName,
		Description: "The Narrator voices the world itself: places, weather, crowds, events, and " +
			"every character who is present but has no card of their own. The Narrator describes " +
			"what {{user}} perceives and how the world responds, and lets named characters speak " +
			"for themselves.",
	}
}

// Exit is a way on from the current location.
type Exit struct {
	Name    string
	Minutes int
	// Took is how long the journey takes, in words; Dir which way it lies ("north"), or "".
	Took string
	Dir  string
}

// Position is where one person is within the scene's place, and how.
type Position struct {
	Name string
	// Spot is the named part of the place ("bar"), At the phrase; either may be "".
	Spot string
	At   string
}

// PositionsHeader opens the positions block.
const PositionsHeader = "[Where everyone is, as last tracked. If the newest lines moved someone, the lines win:"

// positionsBlock lists where people are, or "" when nobody's position is known.
func (in Input) positionsBlock() string {
	var lines []string
	for _, p := range in.Positions {
		at, spot := strings.TrimSpace(p.At), strings.TrimSpace(p.Spot)
		switch {
		case p.Name == "" || (at == "" && spot == ""):
			continue
		case spot != "" && at != "":
			at = spot + " · " + at
		case spot != "":
			at = spot
		}
		lines = append(lines, "- "+p.Name+": "+at)
	}
	if len(lines) == 0 {
		return ""
	}
	return PositionsHeader + "\n" + strings.Join(lines, "\n") + "]"
}

// AvoidHeader opens the note naming overused phrases.
const AvoidHeader = "[Phrases the story has used too often; write around them with fresh words:"

// avoidBlock names the phrases to avoid, or "" for none.
func (in Input) avoidBlock() string {
	var quoted []string
	for _, p := range in.Avoid {
		if p = strings.TrimSpace(p); p != "" {
			quoted = append(quoted, `"`+p+`"`)
		}
	}
	if len(quoted) == 0 {
		return ""
	}
	return AvoidHeader + " " + strings.Join(quoted, ", ") + "]"
}

// anchorOn reports whether the active preset sends the character anchor.
func (in Input) anchorOn() bool {
	p := in.Preset.Find(preset.MarkerCharAnchor)
	return p != nil && p.Enabled
}

// Line is one history entry.
type Line struct {
	SpeakerID string
	Name      string
	// Role is a store role: player, character, narrator or system.
	Role    string
	Content string
}

// Store roles, mirrored so this package needs no import of internal/store.
const (
	LinePlayer    = "player"
	LineCharacter = "character"
	LineNarrator  = "narrator"
	LineSystem    = "system"
)

// Input is everything one generation is built from.
type Input struct {
	Preset preset.Preset

	WorldName        string
	WorldDescription string
	// WorldRules is what is always true in the world, one rule a line (see worldRulesBlock).
	WorldRules string
	// Location is where the scene takes place ("" when the map does not say), with its
	// description and the ways on from it.
	Location            string
	LocationDescription string
	// Inside names the places it lies in, the nearest first, and InsideAbout describes the
	// nearest.
	Inside      []string
	InsideAbout string
	Exits       []Exit
	// Spots are the location's named parts ("bar", "hearth"), shown with it.
	Spots []string
	// NotHere names cast the player knows who are not in the scene, never where they are.
	NotHere []string
	// Now is the story time in words ("Day 2, 14:20 (afternoon)"), or "".
	Now string

	Speaker   Character
	Narrating bool // the speaker is the narrator
	Player    Character
	// Present is everyone in the scene except the player, the speaker included.
	Present []Character

	History []Line // oldest first
	// Prefill, when set, is a partial reply to continue: sent as the final assistant message.
	// The caller sets it only on KoboldCpp; elsewhere a continuation is nudged (EndOnUser).
	Prefill string
	// EndOnUser makes the request end on a user turn (see endOnUser). Set off KoboldCpp:
	// hosted models such as Gemini refuse a request that ends on the assistant's.
	EndOnUser bool

	// MemoryRecall and MemoryRecent fill their markers (M5). LoreBefore and LoreAfter fill the
	// world-info markers (M6).
	MemoryRecall string
	MemoryRecent string
	LoreBefore   string
	LoreAfter    string
	// Trackers is the app's compact state block (time, scene, wardrobe, relationships).
	Trackers string
	// Positions says where people are within the place, the player first. They change
	// nearly every reply, so they ride with the character anchor at depth 0, or in the
	// trackers block when the preset has the anchor off.
	Positions []Position
	// News is what a returning character may bring up in their first reply; it goes last.
	News string
	// Avoid names phrases the story has overused, for servers that cannot ban them; it rides
	// with the anchor at depth 0 like the positions, or in the trackers block without it.
	Avoid []string
	// Dress is what everyone present wears, garment by garment, sent at depth 0 with the
	// positions while clothes are changing (see DressLines); the trackers block then leaves
	// clothes out.
	Dress []Dress

	// Attempt says the player's line this reply answers attempts something (Attempts), so the
	// reply is reminded to ask for a roll rather than decide it (AttemptRule). The caller sets
	// it only when the reply may roll and the preset teaches the marker.
	Attempt bool

	// Nudge, when set, is a final instruction after everything else: the preset's continue
	// nudge, or its impersonation prompt.
	Nudge string
	// Impersonate writes the player's next turn instead of the speaker's: the speaker's
	// post-history reminder is dropped and the reply must not write for anyone else.
	Impersonate bool

	ContextSize int
	MaxTokens   int
	// Count measures text in tokens. Defaults to llm.Estimate.
	Count func(string) int
}

// Output is the assembled request.
type Output struct {
	Messages []llm.Message
	// Stop lists "\nName:" for everyone but the speaker, most important first. Servers cap
	// stop lists differently, so the caller decides how many to send.
	Stop []string
	// Others are the names the speaker must not write for, for CleanReply and Cutoff.
	Others []string
	// HistoryUsed and HistoryDropped report how much history fitted the budget.
	HistoryUsed    int
	HistoryDropped int
	// Tokens is the estimated size of the prompt.
	Tokens int
	// Blocks is what each preset block cost, in prompt order, for the preview.
	Blocks []BlockCost
}

// BlockCost is one rendered preset block's estimated size.
type BlockCost struct {
	Identifier string `json:"identifier"`
	Name       string `json:"name"`
	Tokens     int    `json:"tokens"`
}

// perMessage approximates the chat template's overhead per message.
const perMessage = 4

// Build assembles the messages.
func Build(in Input) Output {
	count := in.Count
	if count == nil {
		count = llm.Estimate
	}
	vars := Vars{
		"char":     in.Speaker.Name,
		"user":     in.Player.Name,
		"world":    in.WorldName,
		"location": in.Location,
	}
	ex := func(s string) string { return strings.TrimSpace(Expand(s, vars)) }
	// Card macros, for presets that place the card themselves instead of using markers.
	vars["description"] = ex(in.Speaker.Description)
	vars["personality"] = ex(in.Speaker.Personality)
	vars["scenario"] = ex(in.Speaker.Scenario)
	vars["persona"] = ex(in.Player.Description)
	vars["mesexamples"] = dialogueExamples(ex(in.Speaker.MesExample), in.Speaker.Name, FormatsProse(in.Preset))
	vars["core"] = CoreOf(in.Speaker, ex)
	var group, notChar []string
	if in.Player.Name != "" {
		group = append(group, in.Player.Name)
		notChar = append(notChar, in.Player.Name)
	}
	for _, c := range in.Present {
		group = append(group, c.Name)
		if c.ID != in.Speaker.ID || in.Narrating {
			notChar = append(notChar, c.Name)
		}
	}
	vars["group"] = strings.Join(group, ", ")
	vars["rolltags"] = in.rollTags()
	vars["notchar"] = strings.Join(notChar, ", ")

	// The default main prompt, for {{original}} inside a card's own system prompt.
	vars["original"] = ""
	for _, p := range in.Preset.Prompts {
		if p.Identifier == "main" {
			vars["original"] = Expand(p.Content, vars)
		}
	}

	type block struct {
		role    string
		content string
	}
	var before, after []block // around the chat history
	type injection struct {
		block
		depth int
	}
	var injections []injection
	var costs []BlockCost
	historyPlaced := false

	for _, p := range in.Preset.Prompts {
		if !p.Enabled {
			continue
		}
		role := normaliseRole(p.Role)
		if p.Identifier == preset.MarkerChatHistory {
			historyPlaced = true
			continue
		}
		var content string
		if p.Marker {
			content = in.marker(p.Identifier, ex)
		} else {
			content = ex(p.Content)
		}
		if in.Impersonate && p.Identifier == "postHistory" {
			continue
		}
		if content == "" {
			continue
		}
		costs = append(costs, BlockCost{p.Identifier, p.Name, count(content) + perMessage})
		b := block{role, content}
		switch {
		case p.Position == preset.PositionInChat:
			injections = append(injections, injection{b, max(p.Depth, 0)})
		case historyPlaced:
			after = append(after, b)
		default:
			before = append(before, b)
		}
	}

	// History, mapped to roles from the speaker's point of view.
	hist := make([]llm.Message, 0, len(in.History))
	for _, l := range in.History {
		hist = append(hist, in.historyMessage(l))
	}

	// Budget: everything that is not history first, then history newest-first.
	size := func(m llm.Message) int { return count(m.Content) + perMessage }
	fixed := 0
	for _, b := range before {
		fixed += count(b.content) + perMessage
	}
	for _, b := range after {
		fixed += count(b.content) + perMessage
	}
	for _, j := range injections {
		fixed += count(j.content) + perMessage
	}
	if in.Prefill != "" {
		fixed += count(in.Prefill) + perMessage
	}
	nudge := ex(in.Nudge)
	if nudge != "" {
		fixed += count(nudge) + perMessage
	}
	rule := in.worldRulesBlock(ex)
	if rule != "" {
		costs = append(costs, BlockCost{BlockWorldRules, "World rules", count(rule) + perMessage})
	}
	rule = strings.TrimSpace(rule + "\n" + in.narratorRule())
	if in.Attempt && !in.Impersonate && in.Player.Name != "" {
		rule = strings.TrimSpace(rule + "\n" + AttemptRule(in.Player.Name))
	}
	if in.News != "" && !in.Impersonate {
		rule = strings.TrimSpace(rule + "\n" + in.News)
	}
	if l := in.languageRule(); l != "" {
		rule = strings.TrimSpace(rule + "\n" + l)
	}
	if rule != "" {
		fixed += count(rule) + perMessage
	}
	ctx := in.ContextSize
	if ctx <= 0 {
		ctx = preset.DefaultContext
	}
	reply := in.MaxTokens
	if reply <= 0 {
		reply = preset.DefaultMaxTokens
	}
	room := ctx - reply - fixed
	keep := 0
	used := 0
	for i := len(hist) - 1; i >= 0; i-- {
		n := size(hist[i])
		if used+n > room {
			break
		}
		used += n
		keep++
	}
	hist = hist[len(hist)-keep:]

	// In-chat injections, counted from the end of the kept history.
	for _, j := range injections {
		at := len(hist) - j.depth
		if at < 0 {
			at = 0
		}
		msg := llm.Message{Role: j.role, Content: j.content}
		hist = append(hist[:at], append([]llm.Message{msg}, hist[at:]...)...)
	}

	var msgs []llm.Message
	for _, b := range before {
		msgs = append(msgs, llm.Message{Role: b.role, Content: b.content})
	}
	msgs = append(msgs, hist...)
	for _, b := range after {
		msgs = append(msgs, llm.Message{Role: b.role, Content: b.content})
	}
	if rule != "" {
		msgs = append(msgs, llm.Message{Role: llm.RoleSystem, Content: rule})
	}
	if nudge != "" {
		msgs = append(msgs, llm.Message{Role: llm.RoleSystem, Content: nudge})
	}
	if in.EndOnUser {
		msgs = endOnUser(msgs, len(before))
	}
	msgs = squash(msgs)
	if in.Prefill != "" {
		msgs = append(msgs, llm.Message{Role: llm.RoleAssistant, Content: in.Prefill})
	}

	others := in.others()
	stop := make([]string, 0, len(others))
	for _, n := range others {
		stop = append(stop, "\n"+n+":")
	}
	return Output{
		Messages:       msgs,
		Stop:           stop,
		Others:         others,
		HistoryUsed:    keep,
		HistoryDropped: len(in.History) - keep,
		Tokens:         fixed + used,
		Blocks:         costs,
	}
}

// marker renders one marker block, or "" when there is nothing to say.
func (in Input) marker(id string, ex func(string) string) string {
	sp := in.Speaker
	switch id {
	case preset.MarkerCharDescription:
		d := ex(sp.Description)
		if t := in.bondLines(sp, ex); t != "" {
			d = strings.TrimSpace(d + "\n\n" + t)
		}
		if !in.anchorOn() {
			if t := joinLately(sp.Lately, ex, MaxArcLines); t != "" {
				d = strings.TrimSpace(d + "\n\nHow the story has changed " + sp.Name + ": " + t + ".")
			}
			if w := ex(sp.Want); w != "" && !in.Narrating && !in.Impersonate {
				d = strings.TrimSpace(d + "\n\nWants now: " + w)
			}
		}
		if t := in.opinionLines(sp, ex); t != "" {
			d = strings.TrimSpace(d + "\n\n" + t)
		}
		if d != "" {
			return "About " + sp.Name + ":\n" + d
		}
	case preset.MarkerCharPersonality:
		if p := ex(sp.Personality); p != "" {
			return sp.Name + "'s personality: " + p
		}
	case preset.MarkerScenario:
		if s := ex(sp.Scenario); s != "" {
			return "Scenario: " + s
		}
	case preset.MarkerPersonaDescription:
		if d := ex(in.Player.Description); d != "" {
			return "About " + in.Player.Name + ": " + d
		}
	case preset.MarkerWorldDescription:
		if d := ex(in.WorldDescription); d != "" {
			return "The world, " + in.WorldName + ": " + d
		}
	case preset.MarkerLocationDescription:
		return in.locationBlock(ex)
	case preset.MarkerPresentCast:
		return in.presentCast(ex)
	case preset.MarkerDialogueExamples:
		return dialogueExamples(ex(sp.MesExample), sp.Name, FormatsProse(in.Preset))
	case preset.MarkerCharAnchor:
		return in.anchor(ex)
	case preset.MarkerTrackers:
		return in.trackerBlock()
	case preset.MarkerMemoryRecall:
		// Events may carry card macros: a tidied card's backstory keeps {{user}}.
		return ex(in.MemoryRecall)
	case preset.MarkerMemoryRecent:
		return ex(in.MemoryRecent)
	case preset.MarkerWorldInfoBefore:
		return strings.TrimSpace(in.LoreBefore)
	case preset.MarkerWorldInfoAfter:
		return strings.TrimSpace(in.LoreAfter)
	}
	return ""
}

// placeLine is the scene's place and what it lies in: "Kitchen, in Apartment, in Durnhal".
func (in Input) placeLine() string {
	return strings.Join(append([]string{in.Location}, in.Inside...), ", in ")
}

// locationBlock describes where the scene is and the ways on from there.
func (in Input) locationBlock(ex func(string) string) string {
	if in.Location == "" {
		return ""
	}
	s := "Current location: " + in.placeLine()
	if d := ex(in.LocationDescription); d != "" {
		s += "\n" + d
	}
	if d := ex(in.InsideAbout); d != "" && len(in.Inside) > 0 {
		s += "\nAbout " + in.Inside[0] + ", which it is in: " + d
	}
	if len(in.Exits) > 0 {
		ways := make([]string, len(in.Exits))
		for i, e := range in.Exits {
			ways[i] = e.Name
			if how := strings.Join(slices.DeleteFunc([]string{e.Dir, e.Took}, func(s string) bool { return s == "" }), ", "); how != "" {
				ways[i] += " (" + how + ")"
			}
		}
		s += "\nWays on from here: " + strings.Join(ways, ", ") + "."
	}
	if len(in.Spots) > 0 {
		s += "\nParts of this place: " + strings.Join(in.Spots, ", ") + "."
	}
	return s
}

// StoryStateHeader opens the tracker block. It says who owns the facts, because the built-in
// preset has no separate rule about them.
const StoryStateHeader = "[Story state, kept by the app. Stay consistent with it.]"

// NotHereNote follows the "Not here" names: they exist, but are not in the scene.
const NotHereNote = " (they are elsewhere: they may be spoken of or arrive, but are not present now)"

// MaxNotHere caps the "Not here" names, the most recently seen first.
const MaxNotHere = 6

// trackerBlock is the app's compact story state: time, place and who is here, then whatever
// else the trackers hold. The app owns these facts; the model only reads them.
func (in Input) trackerBlock() string {
	var lines []string
	if in.Now != "" {
		lines = append(lines, "Time: "+in.Now)
	}
	if in.Location != "" {
		lines = append(lines, "Place: "+in.placeLine())
	}
	if in.Now != "" || in.Location != "" {
		names := []string{}
		if in.Player.Name != "" {
			names = append(names, in.Player.Name)
		}
		for _, c := range in.Present {
			names = append(names, c.Name)
		}
		if len(names) > 0 {
			lines = append(lines, "Here: "+strings.Join(names, ", "))
		}
		if len(in.NotHere) > 0 {
			lines = append(lines, "Not here: "+strings.Join(in.NotHere, ", ")+NotHereNote)
		}
	}
	if t := strings.TrimSpace(in.Trackers); t != "" {
		lines = append(lines, t)
	}
	if !in.anchorOn() {
		if c := in.consequenceBlock(); c != "" {
			lines = append(lines, c)
		}
		if p := in.positionsBlock(); p != "" {
			lines = append(lines, p)
		}
		if d := in.dressBlock(); d != "" {
			lines = append(lines, d)
		}
		if a := in.avoidBlock(); a != "" {
			lines = append(lines, a)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return StoryStateHeader + "\n" + strings.Join(lines, "\n")
}

// rollTags lists the dice strengths and weaknesses of the player and everyone present.
func (in Input) rollTags() string {
	var lines []string
	add := func(c Character) {
		var parts []string
		if len(c.Strengths) > 0 {
			parts = append(parts, "strengths: "+strings.Join(c.Strengths, ", "))
		}
		if len(c.Weaknesses) > 0 {
			parts = append(parts, "weaknesses: "+strings.Join(c.Weaknesses, ", "))
		}
		if len(parts) > 0 {
			lines = append(lines, "- "+c.Name+": "+strings.Join(parts, "; "))
		}
	}
	if in.Player.Name != "" {
		add(in.Player)
	}
	for _, c := range in.Present {
		add(c)
	}
	if len(lines) == 0 {
		return "- none noted"
	}
	return strings.Join(lines, "\n")
}

// narratorRule keeps the narrator's hands off carded characters' lines: they speak in their
// own turns. It goes last (before any nudge), where small models follow rules best. Empty
// unless the narrator is writing with carded characters present.
func (in Input) narratorRule() string {
	if !in.Narrating || in.Impersonate || len(in.Present) == 0 {
		return ""
	}
	names := make([]string, len(in.Present))
	for i, c := range in.Present {
		names[i] = c.Name
	}
	list := names[0]
	if len(names) > 1 {
		list = strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
	return "[As the Narrator you may describe what " + list + " do, briefly, but write no spoken lines for them " +
		"and no thoughts: they speak for themselves in their own turns. Voice only the world and people without names here.]"
}

// presentCast lists who else is in the scene, one line each.
func (in Input) presentCast(ex func(string) string) string {
	var lines []string
	if in.Player.Name != "" {
		line := "- " + in.Player.Name + " (played by the user)"
		if t := in.bondsHere(in.Player); t != "" {
			line += " " + t
		}
		lines = append(lines, line)
	}
	for _, c := range in.Present {
		if c.ID == in.Speaker.ID && !in.Narrating {
			continue
		}
		line := "- " + c.Name
		if s := CoreOf(c, in.exFor(c)); s != "" {
			if !in.anchorOn() {
				// With the anchor off, how the story changed them rides here instead.
				s = withLately(s, c, in.exFor(c), MaxOthersLately)
			}
			line += ": " + s
		}
		if t := in.bondsHere(c); t != "" {
			line += " " + t
		}
		if t := in.opinionsHere(c); t != "" {
			line += " " + t
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	return "Present in the scene:\n" + strings.Join(lines, "\n")
}

// historyMessage maps one line to a chat message from the speaker's point of view: their own
// lines are the assistant's, everyone else speaks as the user with their name in front.
func (in Input) historyMessage(l Line) llm.Message {
	mine := (in.Narrating && l.Role == LineNarrator) ||
		(!in.Narrating && l.Role == LineCharacter && l.SpeakerID != "" && l.SpeakerID == in.Speaker.ID)
	if mine {
		return llm.Message{Role: llm.RoleAssistant, Content: l.Content}
	}
	if l.Role == LineSystem {
		return llm.Message{Role: llm.RoleSystem, Content: l.Content}
	}
	name := l.Name
	if name == "" {
		switch l.Role {
		case LineNarrator:
			name = NarratorName
		case LinePlayer:
			name = in.Player.Name
		}
	}
	if name == "" {
		return llm.Message{Role: llm.RoleUser, Content: l.Content}
	}
	return llm.Message{Role: llm.RoleUser, Content: name + ": " + l.Content}
}

// others is everyone the speaker must not write for: the player first, then the present cast,
// then the narrator.
func (in Input) others() []string {
	var out []string
	if in.Impersonate {
		// Writing as the player: everyone else is off limits, the speaker included.
		seen := map[string]bool{strings.ToLower(in.Player.Name): true}
		add := func(n string) {
			n = strings.TrimSpace(n)
			if n != "" && !seen[strings.ToLower(n)] {
				seen[strings.ToLower(n)] = true
				out = append(out, n)
			}
		}
		add(in.Speaker.Name)
		for _, c := range in.Present {
			add(c.Name)
		}
		add(NarratorName)
		return out
	}
	seen := map[string]bool{strings.ToLower(in.Speaker.Name): true}
	add := func(n string) {
		n = strings.TrimSpace(n)
		if n == "" || seen[strings.ToLower(n)] {
			return
		}
		seen[strings.ToLower(n)] = true
		out = append(out, n)
	}
	add(in.Player.Name)
	for _, c := range in.Present {
		add(c.Name)
	}
	if !in.Narrating {
		add(NarratorName)
	}
	return out
}

// continueTurn is the user turn endOnUser adds when nothing after the assistant's last
// message could speak as the user.
const continueTurn = "[Continue.]"

// endOnUser makes the request end on a user turn. Hosted servers lift every system message
// into the system prompt, so the turn they see last is the last one that is not a system
// message, and some refuse it being the assistant's (Gemini behind OpenRouter: "Requests
// ending with a model turn are not supported"). When it is the assistant's (a continuation,
// a roll's outcome, the narrator writing after itself) or there is none (an opening), the
// system blocks after it speak as the user instead, keeping their words and their place; the
// preset's lead (the first head messages) stays the system prompt. With nothing to turn, a
// bare continueTurn is added.
func endOnUser(msgs []llm.Message, head int) []llm.Message {
	last := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != llm.RoleSystem && strings.TrimSpace(msgs[i].Content) != "" {
			last = i
			break
		}
	}
	if last >= 0 && msgs[last].Role == llm.RoleUser {
		return msgs
	}
	turned := false
	for i := max(last+1, head); i < len(msgs); i++ {
		if strings.TrimSpace(msgs[i].Content) != "" {
			msgs[i].Role = llm.RoleUser
			turned = true
		}
	}
	if !turned {
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: continueTurn})
	}
	return msgs
}

// squash merges adjacent messages with the same role. Many local chat templates reject or
// mangle consecutive same-role turns and several system messages in a row.
func squash(msgs []llm.Message) []llm.Message {
	out := make([]llm.Message, 0, len(msgs))
	for _, m := range msgs {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Role == m.Role {
			out[n-1].Content += "\n\n" + m.Content
			continue
		}
		out = append(out, m)
	}
	return out
}

func normaliseRole(r string) string {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case llm.RoleUser:
		return llm.RoleUser
	case llm.RoleAssistant:
		return llm.RoleAssistant
	}
	return llm.RoleSystem
}

var startMarker = regexp.MustCompile(`(?i)<\s*START\s*>`)

// FormatsProse reports whether the preset's Formatting block (the built-in's *narration* and
// "dialogue" rule) is on. Imported presets have their own conventions and are left alone.
func FormatsProse(ps preset.Preset) bool {
	for _, p := range ps.Prompts {
		if p.Identifier == "formatting" {
			return p.Enabled
		}
	}
	return false
}

// TeachesDice reports whether the preset's Dice block, which teaches the roll marker, is on.
func TeachesDice(ps preset.Preset) bool {
	for _, p := range ps.Prompts {
		if p.Identifier == "dice" {
			return p.Enabled
		}
	}
	return false
}

// exampleSpeaker finds the "Name:" a line of example dialogue opens with.
var exampleSpeaker = regexp.MustCompile(`^([^:"*“”\n]{1,40}):\s*(.*)$`)

// formatExample puts one block of example dialogue in the convention replies are held to,
// since a model copies its examples more closely than any rule. What follows a "Name:" with
// no quotes or asterisks is speech and gets quoted; anything else goes through FormatProse,
// as a reply would. A line with no speaker is narration.
func formatExample(block string) string {
	lines := strings.Split(block, "\n")
	for i, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if m := exampleSpeaker.FindStringSubmatch(l); m != nil {
			body := strings.TrimSpace(m[2])
			switch {
			case body == "":
			case !strings.ContainsAny(body, "\"*“”"):
				body = `"` + body + `"`
			default:
				body = FormatProse(body)
			}
			lines[i] = m[1] + ": " + body
			continue
		}
		lines[i] = FormatProse(l)
	}
	return strings.Join(lines, "\n")
}

// ExampleBlock stores example lines a model wrote for a card as one SillyTavern block, each
// already in the reply convention, so the editor shows what the model will see.
func ExampleBlock(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = formatExample("{{char}}: " + strings.TrimSpace(l))
	}
	return "<START>\n" + strings.Join(out, "\n")
}

// dialogueExamples formats a card's example dialogue, one block per <START>, in the reply
// convention when the preset asks for it.
func dialogueExamples(s, name string, format bool) string {
	var parts []string
	for _, p := range startMarker.Split(s, -1) {
		if p = strings.TrimSpace(p); p != "" {
			if format {
				p = formatExample(p)
			}
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Example dialogue: how " + name + " talks (voice and manner to keep; not events that happened):\n" + strings.Join(parts, "\n\n")
}

// firstSentence takes a description's opening sentence, capped, for a one-line summary.
func firstSentence(s string) string {
	s = strings.Join(strings.Fields(proseFrom(s)), " ")
	if i := strings.IndexAny(s, ".!?"); i >= 0 {
		s = s[:i+1]
	}
	if r := []rune(s); len(r) > 140 {
		s = string(r[:140]) + "…"
	}
	return s
}

// proseFrom skips the lines a card opens with that are not a sentence about the character:
// markdown headings, rules, "female | human | sorceress" tag rows and quoted lines of
// dialogue. It returns the text from the first other line, or all of it when every line is
// such a line.
func proseFrom(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.TrimSpace(l)
		switch {
		case l == "",
			strings.HasPrefix(l, "#"),
			strings.Trim(l, "-=*_~ ") == "",
			strings.Contains(l, "|"),
			strings.ContainsRune(`"“«'`, []rune(l)[0]):
			continue
		}
		return strings.Join(lines[i:], "\n")
	}
	return s
}

// exFor expands macros in another character's own text, with {{char}} as that character.
func (in Input) exFor(c Character) func(string) string {
	return func(s string) string {
		return strings.TrimSpace(Expand(s, Vars{"char": c.Name, "user": in.Player.Name, "world": in.WorldName, "location": in.Location}))
	}
}

// maxCore caps a core line, written or derived: a line, not a second description.
const maxCore = 300

// CoreOf is one line of who a character is: their card's core, or else the first sentence
// of the description with the personality after it.
func CoreOf(c Character, ex func(string) string) string {
	s := strings.Join(strings.Fields(ex(c.Core)), " ")
	if s == "" {
		s = firstSentence(ex(c.Description))
		if p := strings.Join(strings.Fields(ex(c.Personality)), " "); p != "" {
			if s != "" {
				s = strings.TrimRight(s, ".!?…") + "; "
			}
			s += p
		}
	}
	// Known by a role, they are named with it, so "the innkeeper" in the story is them.
	if h := RoleHead(c.Role); h != "" && !strings.Contains(strings.ToLower(s), h) {
		s = strings.TrimSpace(c.Role + "; " + s)
		s = strings.TrimSuffix(s, ";")
	}
	if r := []rune(s); len(r) > maxCore {
		s = string(r[:maxCore]) + "…"
	}
	return s
}

// anchor restates, after the chat history, who the speaker is and who everyone else is, so
// the card is not 9k tokens behind the model when it writes and earlier replies that wandered
// do not become the character. Small models follow the end of the prompt best.
func (in Input) anchor(ex func(string) string) string {
	var parts []string
	for _, p := range []string{in.whoAnchor(ex), in.consequenceBlock(), in.positionsBlock(), in.dressBlock(), in.avoidBlock()} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "\n")
}

// Only the speaker's own saved view can specialise this reminder. Never
// infer a decision from events outside their witness scope.
func (in Input) consequenceBlock() string {
	n, p := in.Speaker.Name, in.Player.Name
	if in.Narrating || in.Impersonate || n == "" || p == "" || n == p {
		return ""
	}
	knowledge := "[Answer from " + n + "'s own knowledge. A question about someone else's conversation doesn't put " +
		n + " there. For details never learned, say plainly that you don't know. Don't invent a past exchange or a substitute answer.\n"
	card := in.Preset.Find(preset.MarkerCharDescription)
	if view := in.exFor(in.Speaker)(in.Speaker.PlayerView); view != "" && (in.anchorOn() || (card != nil && card.Enabled)) {
		return knowledge + n + "'s standing decision about " + p + ": " + view + "\n" +
			"Apply this only when the choice involves similar stakes and no later deeds changed it. " +
			in.decisionRule() + " Keep settled matters settled.]"
	}
	return knowledge +
		"If " + n + " must decide whether to rely on " + p + ", follow their history in order. " +
		"Let deeds change what " + n + " actually agrees to, in character. An unrepaired betrayal or broken promise " +
		"is a reason to refuse the risk outright, even after an apology. Restitution may warrant a supervised trial. " +
		"Give proven loyalty its due. Kept promises or repeated costly acts of repair earn real responsibility " +
		"without extra conditions. Keep settled matters settled.]"
}

// Choose one instruction from the evidence behind the current view. An
// unknown or older value leaves the meaning entirely to the saved text.
func (in Input) decisionRule() string {
	n, p := in.Speaker.Name, in.Player.Name
	switch in.Speaker.DecisionBasis {
	case "breach":
		return "Trust was broken. If asked to put something valuable or someone's safety in " + p +
			"'s hands again, " + n + " refuses that risk and retains control. A warning followed by handing it over would still be full trust."
	case "amends":
		return "The harm was repaired. If willing, " + n + " offers a limited trial with a concrete safeguard such as shared control or supervision. A warning alone offers no protection."
	case "proof":
		return p + " has demonstrated reliability. Let " + n + " entrust comparable responsibility to " + p +
			" without inventing new hurdles, where consistent with the decision above."
	case "assurance":
		return "A promise expresses intent. Wait for follow-through before treating it as proof of reliability."
	default:
		return "Follow through in what " + n + " actually does. If the request crosses a limit, decline it or keep control."
	}
}

// whoAnchor restates who the speaker and the others are.
func (in Input) whoAnchor(ex func(string) string) string {
	if in.Impersonate {
		return ""
	}
	var others []string
	for _, c := range in.Present {
		if c.ID == in.Speaker.ID && !in.Narrating {
			continue
		}
		if s := CoreOf(c, in.exFor(c)); s != "" {
			others = append(others, "- "+c.Name+": "+withLately(s, c, in.exFor(c), MaxOthersLately))
		}
	}
	var b strings.Builder
	if in.Narrating {
		if len(others) == 0 {
			return ""
		}
		b.WriteString("[Who is who here, as the story established. Keep each of them exactly so:\n")
		b.WriteString(strings.Join(others, "\n"))
		b.WriteString("]")
		return b.String()
	}
	core := CoreOf(in.Speaker, ex)
	lately := joinLately(in.Speaker.Lately, ex, MaxArcLines)
	want := ex(in.Speaker.Want)
	if core == "" && lately == "" && want == "" {
		return ""
	}
	n := in.Speaker.Name
	b.WriteString("[Who " + n + " is:")
	if core != "" {
		b.WriteString(" " + core)
	}
	b.WriteByte('\n')
	grown := false
	if lately != "" {
		b.WriteString("Lately: " + lately + "\n")
		grown = true
	}
	if want != "" {
		b.WriteString("Wants now: " + want + "\n")
		grown = true
	}
	b.WriteString("Write " + n + " as exactly this person: their role, what they know and believe, what they want, " +
		"and their own way of talking. If earlier replies drifted from this, " + n + " is still this person now")
	if grown {
		b.WriteString(", as the story has changed them.")
	} else {
		b.WriteString(".")
	}
	if len(others) > 0 {
		b.WriteString(" The others here, whom " + n + " sees as they are:\n" + strings.Join(others, "\n"))
	}
	b.WriteString("]")
	return b.String()
}
