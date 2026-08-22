package agents

import (
	"encoding/json"
	"testing"
)

// The failure this exists for: the proposal arrays are last, so a truncated chronicle has
// already produced the title, the summary and every fact, and then loses all of them over a
// missing bracket.
func TestATruncatedChronicleKeepsWhatItAlreadySaid(t *testing.T) {
	cut := `{"title":"The hatch","summary":"They went down.","facts":[{"text":"a","witnesses":["Aria"],"salience":3}],"episodes":[],"updates":[],"places":["The Cel`

	ch, err := parseChronicle(cut, ChronicleInput{PlayerName: "Aria"})
	if err != nil {
		t.Fatalf("a truncated chronicle was discarded entirely: %v", err)
	}
	if ch.Title != "The hatch" || ch.Summary != "They went down." {
		t.Errorf("the parts that arrived were lost: %+v", ch)
	}
	if len(ch.Facts) != 1 {
		t.Errorf("facts = %+v", ch.Facts)
	}
	// The half-written place is not kept: it was cut mid-word and "The Cel" is not a place.
	if len(ch.Places) != 0 {
		t.Errorf("a half-written name was proposed: %+v", ch.Places)
	}
}

// Every shape a cut can land on has to close into something json.Unmarshal accepts, or the
// repair is just a second way to fail.
func TestCloseJSONHandlesWhereverTheCutLands(t *testing.T) {
	cases := []string{
		`{"a":1,"b":[`,
		`{"a":1,"b":["x"`,
		`{"a":1,"b":["x",`,
		`{"a":1,"b":[{"c":`,
		`{"a":1,"b":[{"c":"d"`,
		`{"a":1,"b"`,
		`{"a":1,`,
		`{"a":"unterminated`,
		`{"a":[1,2,3`,
		`{"a":true,"b":fal`,
		`{"a":{"b":{"c":[1`,
	}
	for _, in := range cases {
		out := closeJSON(in)
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Errorf("closeJSON(%q) = %q, which still will not parse: %v", in, out, err)
		}
	}
}

// It repairs truncation and nothing else. A model that produced nonsense produces nonsense
// with brackets on the end, and the unmarshal after this has to reject it exactly as it would
// have before — a repair that invented valid JSON out of garbage would be far worse than a
// clean failure.
func TestCloseJSONDoesNotRescueGarbage(t *testing.T) {
	for _, in := range []string{
		`{"a":1}`,         // already complete
		`{"a":1}}`,        // more closers than openers
		`not json at all`, // nothing structural
		``,                //
		`}{`,              //
	} {
		if got := closeJSON(in); got != in {
			t.Errorf("closeJSON(%q) = %q, want it unchanged", in, got)
		}
	}

	// And prose with no JSON in it still fails the parse, as it always did.
	if _, err := parseChronicle("I cannot help with that.", ChronicleInput{}); err == nil {
		t.Error("prose was repaired into a chronicle")
	}
}

// A string containing brackets must not be counted as structure, or the repair closes things
// that were never open.
func TestBracketsInsideStringsAreNotStructure(t *testing.T) {
	in := `{"summary":"They opened the [hatch] and {left}","facts":[`
	out := closeJSON(in)
	var got struct {
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("closeJSON(%q) = %q: %v", in, out, err)
	}
	if got.Summary != "They opened the [hatch] and {left}" {
		t.Errorf("summary = %q", got.Summary)
	}

	// An escaped quote inside a string is not the end of it.
	if out := closeJSON(`{"summary":"she said \"no\" and left","facts":[`); out == `{"summary":"she said \"no\" and left","facts":[` {
		t.Error("an escaped quote confused the scanner into giving up")
	}
}
