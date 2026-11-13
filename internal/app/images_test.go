package app

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/imgprompt"
	"ipg/internal/store"
)

func TestDraftAppearanceStoresTheTags(t *testing.T) {
	f := newChatFixture(t)
	c, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Mira", Description: "Look: short, red braid, a scar over one eye. Wears a sailor's coat."})
	f.model.looks = []string{`{"count": "1girl", "tags": ["red hair", "braid", "scar across eye", "sailor coat", "short"]}`}
	got, err := f.chat.DraftAppearance(f.ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Appearance != "1girl, red hair, braid, scar across eye, short" {
		t.Errorf("appearance = %q", got.Appearance)
	}
	// The editor's save keeps it, and hand edits are normalised.
	fields := fieldsOf(got)
	fields.Appearance = "  1girl,  red hair "
	next, err := f.chars.Update(f.ctx, c.ID, fields)
	if err != nil || next.Appearance != "1girl, red hair" {
		t.Errorf("saved = %q %v", next.Appearance, err)
	}
	if _, err := f.chat.DraftAppearance(f.ctx, mustCreate(t, f, "Blank").ID); err == nil {
		t.Error("a character with no description should be refused")
	}
}

func TestTidySeedsAnAppearanceOnlyWhenNoneIsWritten(t *testing.T) {
	f := newChatFixture(t)
	c, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Odo", Description: "A big barkeep with a bald head."})
	f.model.picks = []string{`{"people": [{"name": "Odo", "plays": "yes"}]}`, `{"description": "Who: Odo, a barkeep.\n\nLook: big, bald."}`}
	f.model.looks = []string{`{"count": "1boy", "tags": ["bald", "large build"]}`}
	res, err := f.chat.TidyCard(f.ctx, f.world.ID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Character.Appearance != "1boy, bald, large build" {
		t.Errorf("appearance = %q", res.Character.Appearance)
	}
	if n := len(f.model.lookRequests); n != 1 {
		t.Errorf("%d appearance calls", n)
	}
	if n := len(f.model.outfitRequests); n != 1 {
		t.Errorf("%d outfit calls", n)
	}

	// An unusable answer costs the appearance, not the tidy.
	d, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Ned", Description: "A thin clerk."})
	f.model.picks = []string{`{"people": [{"name": "Ned", "plays": "yes"}]}`, `{"description": "Who: Ned."}`}
	f.model.looks = []string{"no"}
	res, err = f.chat.TidyCard(f.ctx, f.world.ID, d.ID)
	if err != nil || !res.Character.HasOriginal || res.Character.Appearance != "" {
		t.Errorf("tidy with a bad look = %+v %v", res.Character, err)
	}
}

func TestCharacterPromptWearsTheTrackedOutfit(t *testing.T) {
	f := newChatFixture(t)
	img := NewImageService(f.st)
	c, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Mira", Appearance: "1girl, red hair"})
	if err := f.st.SetState(f.ctx, store.CharacterState{CharacterID: c.ID, Outfit: "a blue sailor coat"}); err != nil {
		t.Fatal(err)
	}
	got, err := img.CharacterPrompt(f.ctx, c.ID, "portrait", "joy", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p := got.Prompt; !strings.HasPrefix(p.Positive, "1girl, red hair, blue sailor coat, happy") || got.Detailed || got.Wearing != "a blue sailor coat" {
		t.Errorf("prompt = %+v", got)
	}
	got, err = img.CharacterPrompt(f.ctx, c.ID, "expressions", "", []string{"joy", "anger"})
	if p := got.Prompt; err != nil || len(p.Lines) != 2 || !strings.Contains(p.Positive, "{") {
		t.Errorf("expressions = %+v %v", p, err)
	}
	if _, err := img.CharacterPrompt(f.ctx, c.ID, "backdrop", "", nil); err == nil {
		t.Error("a character has no backdrop")
	}
}

func TestTheDetailedOutfitHoldsForTheOutfitItWasWrittenFor(t *testing.T) {
	f := newChatFixture(t)
	img := NewImageService(f.st)
	c, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Mira", Appearance: "1girl, red hair", Description: "Look: a navy sailor coat with brass buttons."})
	if err := f.st.SetState(f.ctx, store.CharacterState{CharacterID: c.ID, Outfit: "a  sailor coat"}); err != nil {
		t.Fatal(err)
	}
	f.model.outfits = []string{`{"tags": ["navy sailor coat", "brass buttons", "black boots", "smile"]}`}
	next, err := f.chat.DraftOutfit(f.ctx, c.ID)
	if err != nil || next.OutfitTags != "navy sailor coat, brass buttons, black boots" || next.OutfitFrom != "a sailor coat" {
		t.Fatalf("drafted = %q from %q, %v", next.OutfitTags, next.OutfitFrom, err)
	}
	got, _ := img.CharacterPrompt(f.ctx, c.ID, "sprite", "", nil)
	if !got.Detailed || got.Stale || !strings.Contains(got.Prompt.Positive, "red hair, navy sailor coat, brass buttons, black boots, full body") {
		t.Errorf("detailed = %+v", got)
	}

	// They change clothes: the detail is stale and the tracked phrase is used.
	if err := f.st.SetState(f.ctx, store.CharacterState{CharacterID: c.ID, Outfit: "a nightgown"}); err != nil {
		t.Fatal(err)
	}
	got, _ = img.CharacterPrompt(f.ctx, c.ID, "sprite", "", nil)
	if got.Detailed || !got.Stale || strings.Contains(got.Prompt.Positive, "brass") || !strings.Contains(got.Prompt.Positive, "nightgown") {
		t.Errorf("stale = %+v", got)
	}

	// A hand edit is written for what they wear now; clearing it forgets it.
	next, err = img.SaveOutfit(f.ctx, c.ID, " white  silk nightgown, bare feet ")
	if err != nil || next.OutfitTags != "white silk nightgown, bare feet" || next.OutfitFrom != "a nightgown" {
		t.Errorf("saved = %+v %v", next, err)
	}
	if got, _ = img.CharacterPrompt(f.ctx, c.ID, "portrait", "", nil); !got.Detailed {
		t.Errorf("hand edit not used: %+v", got)
	}
	if next, _ = img.SaveOutfit(f.ctx, c.ID, " "); next.OutfitTags != "" || next.OutfitFrom != "" {
		t.Errorf("cleared = %+v", next)
	}
}

func TestBackdropPromptIsLitForTheClock(t *testing.T) {
	f := newChatFixture(t)
	img := NewImageService(f.st)
	l, err := f.st.CreateLocation(f.ctx, f.world.ID, "Docks", "Wet planks and gulls.", 100, 100)
	if err != nil {
		t.Fatal(err)
	}
	p, err := img.BackdropPrompt(f.ctx, l.ID)
	if err != nil {
		t.Fatal(err)
	}
	// New worlds start at 08:00.
	if !strings.Contains(p.Positive, "outdoors, day") || !strings.Contains(p.Positive, "Docks. Wet planks and gulls.") {
		t.Errorf("backdrop = %s", p.Positive)
	}
}

func mustCreate(t *testing.T, f *chatFixture, name string) store.Character {
	t.Helper()
	c, err := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// invokePNG is a real PNG with InvokeAI's metadata chunk, as a data URL.
func invokePNG(t *testing.T, positive string) string {
	t.Helper()
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(pngDataURL(t, 40, 80), "data:image/png;base64,"))
	payload := append([]byte("invokeai_metadata\x00"), fmt.Sprintf(`{"positive_prompt": %q}`, positive)...)
	var chunk bytes.Buffer
	_ = binary.Write(&chunk, binary.BigEndian, uint32(len(payload)))
	chunk.WriteString("tEXt")
	chunk.Write(payload)
	_ = binary.Write(&chunk, binary.BigEndian, crc32.ChecksumIEEE(append([]byte("tEXt"), payload...)))
	at := 8 + 25 // the signature and IHDR
	out := append(append(append([]byte{}, raw[:at]...), chunk.Bytes()...), raw[at:]...)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out)
}

func TestAddExpressionImageReadsTheLabelFromInvokesPrompt(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	ps := NewPortraitService(f.st)
	lines := imgprompt.Build(imgprompt.Input{Kind: imgprompt.Expressions, Appearance: "1girl, red hair", Labels: []string{"anger", "embarrassment"}}).Lines
	got, err := ps.AddExpressionImage(f.ctx, mira.ID, "4f1c2a9e-77b0.png", invokePNG(t, lines[1]))
	if err != nil || got.Label != "embarrassment" || got.Version != 1 {
		t.Fatalf("from the prompt: %+v %v", got, err)
	}
	// A file named after an expression needs no prompt.
	if got, _ := ps.AddExpressionImage(f.ctx, mira.ID, "Joy.png", pngDataURL(t, 40, 80)); got.Label != "joy" {
		t.Errorf("from the name: %+v", got)
	}
	// Neither: nothing stored, the panel asks.
	got, err = ps.AddExpressionImage(f.ctx, mira.ID, "4f1c2a9e-77b1.png", pngDataURL(t, 40, 80))
	if err != nil || got.Label != "" {
		t.Errorf("unknown: %+v %v", got, err)
	}
	if c, _ := f.chars.Get(f.ctx, mira.ID); len(c.Expressions) != 2 {
		t.Errorf("expressions = %+v", c.Expressions)
	}
}

func TestReadPortraitRewritesTheLookOnlyWithVision(t *testing.T) {
	f := newChatFixture(t)
	c, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Mira",
		Description: "Who: a sailor.\n\nLook: short, brown hair.\n\nTells: hums."})
	ps := NewPortraitService(f.st)

	// No picture, no vision: refused before any call.
	if _, err := f.chat.ReadPortrait(f.ctx, c.ID); apperr.CodeOf(err) != apperr.CodeNoVision {
		t.Errorf("without vision: %v", err)
	}
	f.model.setVision(true)
	if _, err := f.chat.ReadPortrait(f.ctx, c.ID); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("without a picture: %v", err)
	}
	if n := len(f.model.requests); n != 0 {
		t.Fatalf("%d calls before there was anything to read", n)
	}

	if _, err := ps.Set(f.ctx, c.ID, pngDataURL(t, 40, 80)); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{`{"look": "She has long red hair in a braid and grey eyes. She wears a coat.", "count": "1girl", "tags": ["long hair", "red hair", "braid", "grey eyes", "coat"]}`}
	got, err := f.chat.ReadPortrait(f.ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Who: a sailor.\n\nLook: She has long red hair in a braid and grey eyes.\n\nTells: hums."; got.Description != want {
		t.Errorf("description:\n%q\nwant\n%q", got.Description, want)
	}
	if got.Appearance != "1girl, long hair, red hair, braid, grey eyes" {
		t.Errorf("appearance = %q", got.Appearance)
	}
	// The picture went with the call, and the old card can be put back.
	msgs := f.model.lastRequest()["messages"].([]any)
	parts, _ := msgs[1].(map[string]any)["content"].([]any)
	if len(parts) != 2 || parts[1].(map[string]any)["type"] != "image_url" {
		t.Errorf("no picture sent: %v", msgs[1])
	}
	back, err := f.chars.RestoreCard(f.ctx, c.ID)
	if err != nil || back.Description != c.Description {
		t.Errorf("restored %q, %v", back.Description, err)
	}

	// KoboldCpp restarted without its projector while the probe cache still says it sees:
	// the server is asked again, and nothing is sent.
	if _, err := f.chat.settings.CheckConnection(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.model.setVision(false)
	if !f.chat.settings.info.Vision {
		t.Fatal("the cache should still say vision for this check to mean anything")
	}
	calls := len(f.model.requests)
	if _, err := f.chat.ReadPortrait(f.ctx, c.ID); apperr.CodeOf(err) != apperr.CodeNoVision {
		t.Errorf("after the projector went: %v", err)
	}
	if f.chat.settings.CanSee(f.ctx) {
		t.Error("CanSee answered from the cache")
	}
	if n := len(f.model.requests); n != calls {
		t.Errorf("%d calls sent to a server that cannot see", n-calls)
	}
}
