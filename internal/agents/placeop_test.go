package agents

import (
	"strings"
	"testing"

	"ipg/internal/rules"
)

// The owner decides which catalog corrects an op, and that is the whole of what keeps the
// three catalogs disjoint at this boundary.
func TestRoomOpsUseThePlaceCatalog(t *testing.T) {
	ops := normalizeOps([]rules.TagOp{
		// Known to the place catalog: kept, with polarity and label from there.
		{Op: rules.OpAdd, Owner: rules.OwnerScene, Slug: "pitch-dark", Polarity: 1},
		// A condition of a PERSON. A room that is wounded would carry an until-healed tag no
		// healing path in the game reaches.
		{Op: rules.OpAdd, Owner: rules.OwnerScene, Slug: "wounded", Polarity: -1},
		// Coined. An author may invent a place condition; a roll may not, because the polarity
		// would be the model's and it applies to every roll made in the room.
		{Op: rules.OpAdd, Owner: rules.OwnerScene, Slug: "haunted", Polarity: -1},
	}, "en")

	if len(ops) != 1 {
		t.Fatalf("got %d ops, want 1: %+v", len(ops), ops)
	}
	if ops[0].Slug != "pitch-dark" {
		t.Errorf("kept %q, want pitch-dark", ops[0].Slug)
	}
	// The catalog overrules the model: pitch-dark is a hindrance whatever was asked for.
	if ops[0].Polarity != -1 {
		t.Errorf("polarity = %d, want -1 from the catalog", ops[0].Polarity)
	}
	// Scene, not campaign. A brazier going over must not leave a tavern burning for the rest
	// of the campaign, which is what campaign scope would mean: ExpiresAt never clears it.
	if ops[0].Scope != rules.ScopeScene {
		t.Errorf("scope = %q, want %q", ops[0].Scope, rules.ScopeScene)
	}
}

// And the other way round: a place condition aimed at a person is not a sentence.
func TestPlaceSlugsDoNotLandOnPeople(t *testing.T) {
	ops := normalizeOps([]rules.TagOp{
		{Op: rules.OpAdd, Owner: rules.OwnerTarget, Slug: "on-fire", Polarity: -1},
	}, "en")
	// NormalizeOp does not know the slug, so it survives as an invented condition rather than
	// being refused — what must NOT happen is it arriving with the place catalog's meaning and
	// a campaign lifetime. Scene scope is DefaultScope, which is the safe answer for a coinage.
	for _, op := range ops {
		if op.Scope == rules.ScopeCampaign {
			t.Errorf("a place slug on a person took campaign scope: %+v", op)
		}
	}
}

// A miss lifting a room's penalty is the dropRelief defect one rung wider: the roll cannot
// fail, and the relief is bigger because a place condition sits on every roll made there.
func TestMissMayNotLightTheRoom(t *testing.T) {
	kept := dropRelief([]rules.TagOp{
		{Op: rules.OpRemove, Owner: rules.OwnerScene, Slug: "pitch-dark"},
		// Removing something that HELPED is a real cost of missing, in a room as on a person.
		{Op: rules.OpRemove, Owner: rules.OwnerScene, Slug: "defensible"},
	})
	if len(kept) != 1 {
		t.Fatalf("got %d ops, want 1: %+v", len(kept), kept)
	}
	if kept[0].Slug != "defensible" {
		t.Errorf("kept %q, want defensible", kept[0].Slug)
	}
}

// The room's vocabulary is a separate section from the people's, and absent when the scene is
// nowhere named: a room with no row cannot hold a tag, so inviting the referee to change one
// would be inviting an op Resolve then rejects.
func TestPlaceVocabularySection(t *testing.T) {
	agent := &SkillCheck{}
	with := agent.systemPrompt(SkillCheckInput{
		ActorName:       "Bran",
		Vocabulary:      []string{"wounded"},
		PlaceVocabulary: rules.PlaceConditionSlugs(),
	})
	if !strings.Contains(with, "pitch-dark") {
		t.Error("the room's vocabulary should be offered when there is a room")
	}
	if !strings.Contains(with, `"scene"`) {
		t.Error("the prompt should name the scene owner")
	}

	without := agent.systemPrompt(SkillCheckInput{
		ActorName:  "Bran",
		Vocabulary: []string{"wounded"},
	})
	if strings.Contains(without, "What a roll may make true of the room") {
		t.Error("the room section should be omitted when the scene is nowhere named")
	}
}
