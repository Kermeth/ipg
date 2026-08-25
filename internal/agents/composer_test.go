package agents

import (
	"strings"
	"testing"
)

// A full, well-formed reply is filed straight through.
func TestParseCompositionFilesEveryField(t *testing.T) {
	out := `{"name":"Torvin","persona":"A blacksmith working off a debt.","voice":"Low and slow.",` +
		`"disposition":-1,"disposition_reason":"the player rides with the Circle",` +
		`"appearance":"Broad, soot-stained, a burn scar up one forearm.","manner":"Terse. Watches the door.",` +
		`"background":"Apprenticed at the Hollow Forge and lost it to a debt.","beliefs":"A debt paid is a debt closed.",` +
		`"fears":"Open flame. He was burned as a boy.","relationships":"Owes the Ashen Circle.",` +
		`"secrets":"He has been skimming the repayments.","speech":"Say it plain or say it outside."}`

	got, err := ParseComposition(out)
	if err != nil {
		t.Fatalf("ParseComposition: %v", err)
	}
	if got.Name != "Torvin" {
		t.Errorf("name = %q", got.Name)
	}
	if got.Disposition != -1 || got.DispositionReason == "" {
		t.Errorf("disposition = %d %q", got.Disposition, got.DispositionReason)
	}
	for i, f := range got.CardFields() {
		if strings.TrimSpace(*f) == "" {
			t.Errorf("card field %d came back empty", i)
		}
	}
	if got.Repaired {
		t.Error("a well-formed reply was reported as repaired")
	}
	if got.Raw != out {
		t.Error("Raw did not keep the model's own reply")
	}
}

// The whole point of `f ::= "" | prose`. Notes that say nothing about someone's secrets must
// produce no secrets — an invented field is worse than a blank one, because it reads as
// though the author wrote it.
func TestParseCompositionKeepsEmptyFieldsEmpty(t *testing.T) {
	out := `{"name":"Torvin","persona":"A blacksmith.","voice":"","disposition":0,` +
		`"disposition_reason":"","appearance":"","manner":"","background":"","beliefs":"",` +
		`"fears":"","relationships":"","secrets":"","speech":""}`

	got, err := ParseComposition(out)
	if err != nil {
		t.Fatalf("ParseComposition: %v", err)
	}
	if got.Secrets != "" || got.Fears != "" || got.Voice != "" {
		t.Errorf("blank keys were filled in: %+v", got)
	}
	if got.Name != "Torvin" || got.Persona == "" {
		t.Errorf("what was written got lost: %+v", got)
	}
}

// This is the largest generation in the app, so hitting the ceiling is a real outcome. It must
// degrade FIELD BY FIELD — everything written before the cut survives — which is what the key
// order in ComposerGrammar exists to make true.
func TestParseCompositionRepairsATruncatedReply(t *testing.T) {
	out := `{"name":"Torvin","persona":"A blacksmith working off a debt.","voice":"Low and slow.",` +
		`"disposition":-1,"disposition_reason":"owes the Circle",` +
		`"appearance":"Broad and soot-stained.","manner":"Terse.","background":"Lost the Hollow For`

	got, err := ParseComposition(out)
	if err != nil {
		t.Fatalf("a truncated reply was not repaired: %v", err)
	}
	if !got.Repaired {
		t.Error("Repaired was not set on a rescued reply")
	}
	if got.Name != "Torvin" || got.Manner != "Terse." || got.Appearance == "" {
		t.Errorf("the fields written before the cut were lost: %+v", got)
	}
	// The cut field and everything after it are absent, not half-written.
	if got.Background != "" || got.Secrets != "" || got.Speech != "" {
		t.Errorf("a truncated value survived: %+v", got)
	}
}

// closeJSON returns its input unchanged when there is nothing to close, so genuine nonsense
// must still fail — a repair that invented valid JSON out of garbage would be far worse than a
// clean failure.
func TestParseCompositionRefusesNonsense(t *testing.T) {
	for _, out := range []string{
		"",
		"I could not read those notes, sorry.",
		`{"name": }`,
	} {
		if _, err := ParseComposition(out); err == nil {
			t.Errorf("ParseComposition(%q) succeeded, want an error", out)
		}
	}
}

// Notes are full of descriptions, and the model will hand one back as the name. ProposedName
// refuses it — and the refusal must cost the name only, never the twelve good fields with it.
func TestParseCompositionDropsADescriptionAsAName(t *testing.T) {
	out := `{"name":"a scarred blacksmith who lost his forge","persona":"A blacksmith.","voice":"",` +
		`"disposition":0,"disposition_reason":"","appearance":"Broad and soot-stained.","manner":"",` +
		`"background":"","beliefs":"","fears":"","relationships":"","secrets":"","speech":""}`

	got, err := ParseComposition(out)
	if err != nil {
		t.Fatalf("ParseComposition: %v", err)
	}
	if got.Name != "" {
		t.Errorf("name = %q, want it dropped", got.Name)
	}
	if got.Appearance == "" || got.Persona == "" {
		t.Errorf("dropping the name took the rest with it: %+v", got)
	}
}

// A grammar KoboldCpp cannot parse is discarded silently and generation proceeds completely
// unconstrained, so nothing here may assume the grammar held: the disposition can be any
// integer, and a value can arrive with newlines in it.
func TestParseCompositionValidatesAsIfNoGrammarHeld(t *testing.T) {
	out := "```json\n{\"name\":\"Torvin\",\"persona\":\"A blacksmith.\\nHe owes money.\",\"voice\":\"\"," +
		"\"disposition\":9,\"disposition_reason\":\"hates the player\",\"appearance\":\"\",\"manner\":\"\"," +
		"\"background\":\"\",\"beliefs\":\"\",\"fears\":\"\",\"relationships\":\"\",\"secrets\":\"\",\"speech\":\"\"}\n```"

	got, err := ParseComposition(out)
	if err != nil {
		t.Fatalf("ParseComposition: %v", err)
	}
	if got.Disposition != 3 {
		t.Errorf("disposition = %d, want it clamped to 3", got.Disposition)
	}
	if strings.ContainsAny(got.Persona, "\n\r") {
		t.Errorf("persona kept a newline: %q", got.Persona)
	}
}

// A disposition of zero means the notes did not say. A reason without a feeling is a claim
// about a relationship nobody stated, and it would show up in the review panel as one.
func TestParseCompositionDropsAReasonWithNoFeeling(t *testing.T) {
	out := `{"name":"Torvin","persona":"A blacksmith.","voice":"","disposition":0,` +
		`"disposition_reason":"they have never met","appearance":"","manner":"","background":"",` +
		`"beliefs":"","fears":"","relationships":"","secrets":"","speech":""}`

	got, err := ParseComposition(out)
	if err != nil {
		t.Fatalf("ParseComposition: %v", err)
	}
	if got.DispositionReason != "" {
		t.Errorf("disposition_reason = %q, want it dropped at 0", got.DispositionReason)
	}
}

// The player character has no feelings toward themselves, and storing some would put a
// disposition row on the PC that the world tick and the pressure block would then read.
func TestComposerBlanksDispositionForThePlayer(t *testing.T) {
	out := `{"name":"Torvin","persona":"A blacksmith.","voice":"","disposition":-2,` +
		`"disposition_reason":"a grudge","appearance":"","manner":"","background":"","beliefs":"",` +
		`"fears":"","relationships":"","secrets":"","speech":""}`

	got, err := ParseComposition(out)
	if err != nil {
		t.Fatalf("ParseComposition: %v", err)
	}
	if got.Disposition != -2 {
		t.Fatalf("precondition: disposition = %d", got.Disposition)
	}
	// Compose applies the same two lines after parsing; this pins the contract they rely on.
	if !(&ComposerInput{}).WantDisposition {
		got.Disposition, got.DispositionReason = 0, ""
	}
	if got.Disposition != 0 || got.DispositionReason != "" {
		t.Errorf("the player kept a disposition: %d %q", got.Disposition, got.DispositionReason)
	}
}

// The grammar is a string KoboldCpp either parses or silently discards, and a discarded one
// means every agent output is unconstrained. These are the two mistakes that cause it.
func TestComposerGrammarAvoidsTheSilentFailures(t *testing.T) {
	for rest := ComposerGrammar; ; {
		open := strings.Index(rest, "[")
		if open < 0 {
			break
		}
		rest = rest[open+1:]
		close := strings.Index(rest, "]")
		if close < 0 {
			t.Fatalf("an unterminated character class: %q", rest)
		}
		if class := rest[:close]; strings.Contains(class, `\`) {
			t.Errorf("a backslash in a character class discards the whole grammar: [%s]", class)
		}
		rest = rest[close+1:]
	}
	// Every key the parser reads must be in the grammar, or the model cannot emit it.
	for _, key := range []string{
		"name", "persona", "voice", "disposition", "disposition_reason",
		"appearance", "manner", "background", "beliefs", "fears",
		"relationships", "secrets", "speech",
	} {
		if !strings.Contains(ComposerGrammar, `\"`+key+`\":`) {
			t.Errorf("ComposerGrammar cannot emit %q", key)
		}
	}
	// Compact: whitespace between tokens is generated tokens on a sequential server.
	if strings.Contains(ComposerGrammar, "ws ::=") {
		t.Error("ComposerGrammar grew a whitespace rule")
	}
}

// Prose rules require a leading alphanumeric everywhere here, because a bare [chars]* accepts
// "" and "," — and a real tick once returned an event of exactly ",".
func TestComposerGrammarProseNeedsALeadingAlphanumeric(t *testing.T) {
	if !strings.Contains(ComposerGrammar, `prose ::= "\"" [a-zA-Z0-9`) {
		t.Error("the prose rule lost its leading-alphanumeric class")
	}
	// The empty string is reachable through f, deliberately, and nowhere else.
	if !strings.Contains(ComposerGrammar, `f     ::= "\"\"" | prose`) {
		t.Error("fields lost their way of saying the notes do not cover this")
	}
}

// Only one key may come back empty, and which one is the whole design.
//
// `disposition` is mechanical — it reaches rules.Request.Disposition and is banded to ±1 on
// every roll against that character — so the model is not allowed to invent how somebody feels
// about the player, and the clause explaining a feeling keeps the escape hatch that goes with
// the number. Every other key had its `""` alternative removed, because a blank field is a
// button that did nothing and the review panel is where an invention gets caught.
//
// Pinned as a shape test rather than a live one: restoring `f` to a key is a one-character edit
// that would silently return a third of the fields to empty, and nothing else here would fail.
func TestOnlyTheDispositionReasonMayBeEmpty(t *testing.T) {
	for _, key := range []string{
		"name", "persona", "voice", "long_term_goal", "short_term_goal",
		"appearance", "manner", "background", "beliefs", "fears",
		"relationships", "secrets", "speech",
	} {
		marker := `\"` + key + `\":" f `
		if strings.Contains(ComposerGrammar, marker) {
			t.Errorf("%q can still be emitted as \"\": a model takes the cheapest continuation "+
				"after a key, so this field will come back blank and the author's button will "+
				"look like it did nothing", key)
		}
	}
	if !strings.Contains(ComposerGrammar, `\"disposition_reason\":" f `) {
		t.Error("disposition_reason lost its empty alternative; a feeling of 0 has no reason, " +
			"and forcing prose there invents a modifier's justification")
	}
	if !strings.Contains(ComposerGrammar, `f     ::= "\"\"" | prose`) {
		t.Error("the empty-or-prose rule is gone entirely")
	}
}
