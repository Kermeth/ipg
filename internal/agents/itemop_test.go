package agents

import (
	"strings"
	"testing"

	"ipg/internal/rules"
)

// The owner decides which catalog corrects an op, and a thing is the fourth branch.
func TestThingOpsUseTheItemCatalog(t *testing.T) {
	ops := normalizeOps([]rules.TagOp{
		// Known to the item catalog: kept, with polarity, label and scope from there.
		{Op: rules.OpAdd, Owner: "i1", Slug: "broken", Polarity: 1},
		// A condition of a PERSON. A sword that is wounded would carry an until-healed tag no
		// healing path reaches.
		{Op: rules.OpAdd, Owner: "i1", Slug: "wounded", Polarity: -1},
		// A condition of a ROOM. Nor is a sword crowded.
		{Op: rules.OpAdd, Owner: "i2", Slug: "crowded", Polarity: -1},
		// Coined. Refused outright, unlike an authored place condition — an invented state
		// would have an invented `suppresses`, and there is nowhere to put one.
		{Op: rules.OpAdd, Owner: "i1", Slug: "haunted", Polarity: -1},
	}, "en")

	if len(ops) != 1 {
		t.Fatalf("got %d ops, want 1: %+v", len(ops), ops)
	}
	if ops[0].Slug != "broken" {
		t.Errorf("kept %q, want broken", ops[0].Slug)
	}
	// The catalog overrules the model: broken is a loss whatever was asked for.
	if ops[0].Polarity != -1 {
		t.Errorf("polarity = %d, want -1 from the catalog", ops[0].Polarity)
	}
	// Campaign, unlike a place condition's scene scope. A room recovers on its own and a
	// snapped strap does not; repair is an action, not a boundary.
	if ops[0].Scope != rules.ScopeCampaign {
		t.Errorf("scope = %q, want %q", ops[0].Scope, rules.ScopeCampaign)
	}
}

// And the other way round: an item state aimed at a person is not a sentence.
func TestItemSlugsDoNotLandOnPeople(t *testing.T) {
	ops := normalizeOps([]rules.TagOp{
		{Op: rules.OpAdd, Owner: rules.OwnerTarget, Slug: "rusted", Polarity: -1},
	}, "en")
	// NormalizeOp does not know the slug, so it survives as an invented condition rather than
	// being refused. What must NOT happen is it arriving with the item catalog's campaign
	// lifetime, which nothing in the game expires.
	for _, op := range ops {
		if op.Scope == rules.ScopeCampaign {
			t.Errorf("an item slug on a person took campaign scope: %+v", op)
		}
	}
}

// A miss must not repair anything. Every entry in the item catalog is negative, so this covers
// the whole of it — and a roll that fails and unbreaks your sword is a roll with no downside.
func TestMissMayNotRepairAnything(t *testing.T) {
	kept := dropRelief([]rules.TagOp{
		{Op: rules.OpRemove, Owner: "i1", Slug: "broken"},
		{Op: rules.OpRemove, Owner: "i1", Slug: "filthy"},
		// Breaking something on a miss is a real cost and survives.
		{Op: rules.OpAdd, Owner: "i1", Slug: "broken", Polarity: -1},
	})
	for _, op := range kept {
		if op.Op == rules.OpRemove {
			t.Errorf("a miss repaired something: %+v", op)
		}
	}
	if len(kept) != 1 {
		t.Fatalf("kept %+v, want only the break", kept)
	}
}

// Handles become real ids before the plan leaves this package, because resolveOwner treats an
// owner it does not recognise as a literal entity id — so `i1` reaching rules.Resolve would
// write a state onto an owner nothing holds.
func TestItemHandlesResolveToRealIDs(t *testing.T) {
	items := []ItemHandle{{ID: "itm_aaa", Name: "a plain sword"}, {ID: "itm_bbb", Name: "a coat"}}
	got := resolveItemOwners([]rules.TagOp{
		{Op: rules.OpAdd, Owner: "i1", Slug: "broken"},
		{Op: rules.OpAdd, Owner: "i2", Slug: "filthy"},
		// Nobody is carrying a third thing. Dropped rather than passed through: the grammar
		// makes this unemittable, and this is what holds when the grammar was discarded, which
		// KoboldCpp does silently.
		{Op: rules.OpAdd, Owner: "i9", Slug: "broken"},
		// Everything else is left exactly as it was.
		{Op: rules.OpAdd, Owner: rules.OwnerTarget, Slug: "wounded"},
		{Op: rules.OpAdd, Owner: rules.OwnerScene, Slug: "on-fire"},
	}, items)

	if len(got) != 4 {
		t.Fatalf("got %d ops, want 4: %+v", len(got), got)
	}
	if got[0].Owner != "itm_aaa" || got[1].Owner != "itm_bbb" {
		t.Errorf("handles did not resolve: %+v", got)
	}
	if got[2].Owner != rules.OwnerTarget || got[3].Owner != rules.OwnerScene {
		t.Errorf("a symbolic owner was rewritten: %+v", got)
	}
}

// A store id begins with a prefix that has letters after the first character, so it cannot be
// mistaken for a handle — which matters because isItemHandle matches on shape, parsePlan
// having no item list in front of it.
func TestIsItemHandleDoesNotMatchStoreIDs(t *testing.T) {
	for _, yes := range []string{"i1", "i2", "i10"} {
		if !isItemHandle(yes) {
			t.Errorf("isItemHandle(%q) = false", yes)
		}
	}
	for _, no := range []string{"", "i", "itm_9f2c1a7b40de", "actor", "target", "scene", "t1", "i1a"} {
		if isItemHandle(no) {
			t.Errorf("isItemHandle(%q) = true", no)
		}
	}
}

// A thing nobody is carrying is UNEMITTABLE rather than merely discouraged — the discipline
// AllowedMoves established. And a turn with nothing carried gets the grammar this agent has
// always had, so the common case costs nothing.
func TestItemHandlesAreEnumeratedIntoTheGrammar(t *testing.T) {
	bare := buildSkillCheckGrammar(nil, nil, false)
	if strings.Contains(bare, `\"i1\"`) {
		t.Errorf("an empty item list still offered a handle:\n%s", bare)
	}
	if bare != SkillCheckGrammar {
		t.Error("the no-items grammar drifted from the package var")
	}

	withItems := buildSkillCheckGrammar([]string{"i1", "i2"}, nil, false)
	for _, want := range []string{`\"actor\"`, `\"target\"`, `\"scene\"`, `\"i1\"`, `\"i2\"`} {
		if !strings.Contains(withItems, want) {
			t.Errorf("owner rule is missing %s:\n%s", want, withItems)
		}
	}
	if strings.Contains(withItems, `\"i3\"`) {
		t.Errorf("the grammar offered a handle nobody holds:\n%s", withItems)
	}
}

// The referee is told what is already true of a thing, so it does not spend a consequence
// proposing a break that has already happened.
func TestTheItemBlockShowsWhatIsAlreadyTrue(t *testing.T) {
	got := itemBlock([]ItemHandle{
		{ID: "itm_aaa", Name: "a plain sword", States: []rules.Tag{{Slug: "blunt", Label: "blunt"}}},
		{ID: "itm_bbb", Name: "a wool coat"},
	})
	if !strings.Contains(got, "a plain sword (id: i1)") {
		t.Errorf("no handle for the sword:\n%s", got)
	}
	if !strings.Contains(got, "blunt") {
		t.Errorf("the sword's state went unmentioned:\n%s", got)
	}
	if !strings.Contains(got, "a wool coat (id: i2)") {
		t.Errorf("no handle for the coat:\n%s", got)
	}
	if itemBlock(nil) != "" {
		t.Error("an empty list produced a section")
	}
}

// Carrying nothing must leave this prompt exactly as it was before items existed: no handles,
// no vocabulary, and no paragraph inviting an answer the engine would then reject.
func TestCarryingNothingLeavesThePromptAlone(t *testing.T) {
	s := &SkillCheck{}
	in := SkillCheckInput{ActorName: "Kell", NarrativeLang: "en"}
	got := s.systemPrompt(in)
	if strings.Contains(got, "What the player is carrying") {
		t.Errorf("an empty inventory produced a section:\n%s", got)
	}
	if strings.Contains(got, "What may happen to a thing") {
		t.Errorf("an empty inventory produced a vocabulary:\n%s", got)
	}
}
