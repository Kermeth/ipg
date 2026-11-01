// Package memory assembles what an entity knows into the compact block that precedes their
// speech.
//
// The governing idea: memory is WRITTEN, not remembered. The model never recalls anything —
// a background pass records structured state, and at speaking time an NPC is handed a digest
// built from the database. That is the only design that survives a 16k window across a
// fifty-session campaign.
//
// Pure, like internal/canon: it takes data and a token counter and returns text.
package memory

import (
	"fmt"
	"sort"
	"strings"

	"ipg/internal/rules"
)

// Counter measures text in tokens.
type Counter func(string) (int, error)

// Faction is the part of a faction that reaches a member's digest.
type Faction struct {
	Name string
	// Tenets are the articles of its code, heaviest first. These are why authoring a
	// faction once shapes every member without writing each NPC.
	Tenets []string
	// Standing is the player's reputation with the faction; members inherit it.
	Standing       int
	StandingReason string
	Rank           string
}

// Episode is a specific remembered event. Populated by the chronicler from M7.
type Episode struct {
	Text     string
	Salience int
	Turn     int
}

// Fact is something the entity witnessed or was told. Witness filtering happens before this
// point: whatever arrives here, the NPC knows.
type Fact struct {
	Text     string
	Salience int
	Turn     int
}

// DigestInput is everything known about one entity.
type DigestInput struct {
	Name    string
	Persona string
	Voice   string

	// Card is the authored description: appearance, manner, beliefs, fears and the rest.
	// Rendered under its own sub-budget, so it and the memories cannot starve each other.
	Card Card

	// PlayerName is who this entity is speaking to. Named explicitly because "them" is
	// ambiguous: a model reading "you hate them" beside a reason like "you burned his forge"
	// cannot tell which "you" is which, and aims the feeling at the wrong character.
	PlayerName string

	LongTermGoal      string
	ShortTermGoal     string
	GoalStatus        string
	NextStep          string
	Disposition       int
	DispositionReason string
	// Closeness is 0..3, how far past strangers this character and the player are. Rendered
	// beside the disposition line and as WORDS, never as a number, for the reason every other
	// stored feeling in this app is: "you have been through something with them" drives
	// behaviour and "2" does not.
	//
	// A second axis rather than more range on the first, because the two can disagree: a
	// character can distrust the player and still be close to them, and that is the most
	// interesting row in the table rather than a contradiction to be normalized away.
	Closeness int

	// Tags currently on the entity. Campaign-scoped ones double as relationship memory:
	// distrusts-you(-1) is both a fact about the NPC and a penalty on persuading them.
	Tags []rules.Tag

	Factions []Faction
	Episodes []Episode
	Facts    []Fact

	// CurrentTurn drives recency decay in ranking.
	CurrentTurn int
}

// Digest is the rendered block plus its accounting.
type Digest struct {
	Text    string `json:"text"`
	Tokens  int    `json:"tokens"`
	Budget  int    `json:"budget"`
	Omitted int    `json:"omitted"`
}

// DefaultBudget is the token ceiling for one NPC digest.
//
// An NPC's digest competes with canon, the transcript and the player's input for the same
// window. The arithmetic: identity ~40, goals ~40, disposition ~35, one faction with three
// tenets ~80, tags ~20, five memories ~125 — about 340 — plus CardBudget's 220, leaving ~140
// of headroom. Against canon's 600 and a twelve-turn transcript that is comfortable on an
// 8k window and untroubling on 16k.
const DefaultBudget = 700

// Build renders the digest under a token budget.
//
// Sections are added in priority order, and one that does not fit is SKIPPED while the scan
// continues — a lighter section further down is still worth having, which is canon's rule for
// the same reason. Identity and goals are what make an NPC themselves; an extra remembered
// episode is a bonus. Memories are added one line at a time so a long tail degrades gracefully
// rather than dropping the section wholesale.
func Build(in DigestInput, budget int, count Counter) (Digest, error) {
	if count == nil {
		count = estimate
	}
	d := Digest{Budget: budget}
	if budget <= 0 {
		return d, nil
	}

	var b strings.Builder
	used := 0

	// add appends a block when it fits, reporting whether it did.
	add := func(text string) (bool, error) {
		if strings.TrimSpace(text) == "" {
			return true, nil
		}
		n, err := count(text)
		if err != nil {
			return false, fmt.Errorf("counting tokens: %w", err)
		}
		if used+n > budget {
			d.Omitted++
			return false, nil
		}
		b.WriteString(text)
		used += n
		return true, nil
	}

	// 1. Identity — without this the model has nobody to be.
	if _, err := add(identity(in)); err != nil {
		return Digest{}, err
	}
	// 2. The card, under its own sub-budget so it and the memories cannot starve each other.
	// A field that does not fit is skipped and the scan continues, so a short "Fears" still
	// lands after a long "Background" was refused.
	cardUsed := 0
	for _, line := range cardLines(in.Card, npcCardOrder, true) {
		n, err := count(line)
		if err != nil {
			return Digest{}, fmt.Errorf("counting tokens: %w", err)
		}
		if cardUsed+n > CardBudget || used+n > budget {
			d.Omitted++
			continue
		}
		b.WriteString(line)
		used += n
		cardUsed += n
	}

	// 3. What they want, and 4. how they feel about the player: the two things that make an
	// NPC act rather than merely answer.
	if _, err := add(goals(in)); err != nil {
		return Digest{}, err
	}
	if _, err := add(disposition(in)); err != nil {
		return Digest{}, err
	}
	if _, err := add(closeness(in)); err != nil {
		return Digest{}, err
	}
	// 5. Their faction's code, which shapes behaviour they never had written for them.
	if _, err := add(factions(in)); err != nil {
		return Digest{}, err
	}
	// 6. Conditions currently on them.
	if _, err := add(tags(in)); err != nil {
		return Digest{}, err
	}

	// 7. Memories, ranked and added one at a time so the tail degrades gracefully.
	//
	// The header travels with the first memory rather than as a line of its own. Before the
	// card existed the budget almost never ran out before it; with 220 tokens of card ahead of
	// it, "the header fits and no memory does" becomes the common case — and a heading with
	// nothing under it is exactly the invitation to invent that empty sections are avoided for.
	lines := rankedMemories(in)
	for i, line := range lines {
		if i == 0 {
			line = memoryHeader + line
		}
		if ok, err := add(line); err != nil {
			return Digest{}, err
		} else if !ok {
			// add counted this one; the rest of the tail is omitted too. Counting only the
			// first made Omitted a boolean wearing an integer's clothes.
			d.Omitted += len(lines) - i - 1
			break
		}
	}

	d.Text = strings.TrimRight(b.String(), "\n")
	d.Tokens = used
	return d, nil
}

func identity(in DigestInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %s.\n", in.Name)
	if in.Persona != "" {
		fmt.Fprintf(&b, "%s\n", in.Persona)
	}
	if in.Voice != "" {
		fmt.Fprintf(&b, "You speak like this: %s\n", in.Voice)
	}
	return b.String()
}

func goals(in DigestInput) string {
	if in.LongTermGoal == "" && in.ShortTermGoal == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nWhat you want:\n")
	if in.LongTermGoal != "" {
		fmt.Fprintf(&b, "- Above all: %s\n", in.LongTermGoal)
	}
	if in.ShortTermGoal != "" {
		status := in.GoalStatus
		if status == "" {
			status = "active"
		}
		fmt.Fprintf(&b, "- Right now: %s (%s)\n", in.ShortTermGoal, status)
	}
	if in.NextStep != "" {
		fmt.Fprintf(&b, "- Your next move: %s\n", in.NextStep)
	}
	return b.String()
}

// disposition renders the feeling in words rather than a number: a model acts on "you
// distrust them" far more reliably than on "-2".
// The player is named rather than called "them". Measured against a real model: with an
// anonymous pronoun it aimed the feeling at whichever character the reason mentioned instead
// of at the person standing in front of it, because "you" in the reason (the player) and
// "you" in the digest (the NPC) collide.
func disposition(in DigestInput) string {
	if in.Disposition == 0 && in.DispositionReason == "" {
		return ""
	}
	who := in.PlayerName
	if who == "" {
		who = "the person you are speaking to"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "\nHow you feel about %s, and only %s: %s",
		who, who, dispositionWord(in.Disposition))
	if in.DispositionReason != "" {
		fmt.Fprintf(&b, "\nThis is because %s %s.",
			who, strings.TrimSuffix(strings.TrimSpace(in.DispositionReason), "."))
	}
	b.WriteString("\n")
	return b.String()
}

// closeness renders how far past strangers this character and the player are, in words.
//
// A section of its own rather than a clause on the disposition line, because the two are
// independent: rendering "you distrust them, and you are close to them" as one sentence invites
// a model to reconcile them, and the whole reason there are two axes is that they need not
// agree. Renders NOTHING at zero, exactly as a neutral disposition renders nothing in the
// pressure block — strangers are the default, and a line announcing it would be a fact about
// everybody the player has never met.
//
// It names the player twice, disposition's rule and disposition's reason: "you" meaning the
// player and "you" meaning the character collide, and this line is about the two of them.
func closeness(in DigestInput) string {
	who := in.PlayerName
	if who == "" {
		who = "the person you are speaking to"
	}
	// The "nothing at strangers" rule lives in closenessWord, beside the other three
	// renderings and in the same switch, exactly where closenessToward keeps it. Testing the
	// band here as well would be the rule written twice, and would leave closenessWord with
	// an arm no input could reach.
	word := closenessWord(in.Closeness, who)
	if word == "" {
		return ""
	}
	return fmt.Sprintf("\nHow close you and %s have become: %s\n",
		who, word)
}

// Closeness bands. One table, two renderings, dispositionBand's arrangement and its reason:
// the digest speaks to the character who holds the feeling and the pressure block describes
// them from outside, and separate thresholds would let the two disagree about what a 2 is.
type closeBand int

const (
	bandStrangers closeBand = iota
	bandFamiliar
	bandClose
	bandIntimate
)

func closenessBand(v int) closeBand {
	switch {
	case v <= 0:
		return bandStrangers
	case v == 1:
		return bandFamiliar
	case v == 2:
		return bandClose
	default:
		return bandIntimate
	}
}

func closenessWord(v int, who string) string {
	switch closenessBand(v) {
	case bandFamiliar:
		return "you are no longer strangers"
	case bandClose:
		return "you have become close to " + who
	case bandIntimate:
		return "you and " + who + " are intimate"
	default:
		// Strangers render as nothing at all, as a neutral feeling does in the pressure block:
		// almost everybody in a campaign is a stranger, and a line announcing it on every
		// digest is prompt spent stating the default.
		return ""
	}
}

// Disposition bands. One table, two renderings: the digest speaks to the character who holds
// the feeling (dispositionWord), the Narrator's pressure block describes them from outside
// (dispositionToward). Splitting the thresholds would let the two disagree about what a -2 is.
type dispBand int

const (
	bandHates dispBand = iota
	bandDistrusts
	bandWary
	bandNeutral
	bandWarm
	bandTrusts
	bandDevoted
)

func dispositionBand(v int) dispBand {
	switch {
	case v <= -3:
		return bandHates
	case v == -2:
		return bandDistrusts
	case v == -1:
		return bandWary
	case v == 0:
		return bandNeutral
	case v == 1:
		return bandWarm
	case v == 2:
		return bandTrusts
	default:
		return bandDevoted
	}
}

func dispositionWord(v int) string {
	switch dispositionBand(v) {
	case bandHates:
		return "you hate them"
	case bandDistrusts:
		return "you distrust them"
	case bandWary:
		return "you are wary of them"
	case bandNeutral:
		return "you have no strong feeling"
	case bandWarm:
		return "you are warm toward them"
	case bandTrusts:
		return "you trust them"
	default:
		return "you are devoted to them"
	}
}

func factions(in DigestInput) string {
	if len(in.Factions) == 0 {
		return ""
	}
	var b strings.Builder
	for _, f := range in.Factions {
		b.WriteString("\n")
		if f.Rank != "" {
			fmt.Fprintf(&b, "You are %s of %s. Its code:\n", f.Rank, f.Name)
		} else {
			fmt.Fprintf(&b, "You belong to %s. Its code:\n", f.Name)
		}
		for _, t := range f.Tenets {
			fmt.Fprintf(&b, "- %s\n", t)
		}
		if f.Standing != 0 {
			fmt.Fprintf(&b, "%s %s", f.Name, standingClause(f.Standing))
			if f.StandingReason != "" {
				fmt.Fprintf(&b, " — %s", f.StandingReason)
			}
			b.WriteString(".\n")
		}
	}
	return b.String()
}

// standingClause renders the faction's collective view of the player as a sentence, for the
// same reason disposition is worded rather than numbered: a model acts on meaning, not on an
// integer it has to interpret.
func standingClause(v int) string {
	switch {
	case v <= -2:
		return "considers them an enemy"
	case v == -1:
		return "is wary of them"
	case v == 1:
		return "thinks well of them"
	default:
		return "holds them in high regard"
	}
}

func tags(in DigestInput) string {
	if len(in.Tags) == 0 {
		return ""
	}
	parts := make([]string, 0, len(in.Tags))
	for _, t := range in.Tags {
		sign := "+"
		if t.Polarity < 0 {
			sign = "-"
		}
		parts = append(parts, sign+t.Label)
	}
	return "\nCurrently affecting you: " + strings.Join(parts, ", ") + "\n"
}

// memoryHeader introduces the remembered lines. Kept separate from them so it can be attached
// to the first one and never appear alone.
const memoryHeader = "\nWhat you remember:\n"

// rankedMemories orders episodes and facts by salience weighted against recency, so an NPC
// recalls the three things that mattered rather than everything that happened.
func rankedMemories(in DigestInput) []string {
	type scored struct {
		text  string
		score float64
	}
	var all []scored

	for _, e := range in.Episodes {
		all = append(all, scored{"- " + e.Text + "\n", score(e.Salience, e.Turn, in.CurrentTurn)})
	}
	for _, f := range in.Facts {
		all = append(all, scored{"- " + f.Text + "\n", score(f.Salience, f.Turn, in.CurrentTurn)})
	}
	if len(all) == 0 {
		return nil
	}

	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })

	// Memories only. The header is Build's to attach, to the first line that actually
	// fits; prepending it here as well put "What you remember:" in every digest TWICE,
	// and made the header count as a memory in the Omitted tally.
	out := make([]string, 0, len(all))
	for _, s := range all {
		out = append(out, s.text)
	}
	return out
}

// score weights salience against age. Recency decays gently so a vivid memory from twenty
// turns ago still beats a trivial one from last turn — which is how memory actually works,
// and what keeps an NPC's defining moments defining.
func score(salience, turn, now int) float64 {
	if salience < 1 {
		salience = 1
	}
	age := now - turn
	if age < 0 {
		age = 0
	}
	return float64(salience) * (1.0 / (1.0 + float64(age)/25.0))
}

// estimate approximates tokens when no tokeniser is available, erring high for the same
// reason canon does: under-counting silently overruns the real window.
func estimate(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	return (len(s)*10)/35 + 1, nil
}
