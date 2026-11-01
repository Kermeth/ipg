package llm

import (
	"encoding/json"
	"testing"
)

// The failure this exists for: an extraction cut off mid-array has already produced
// complete events, and must keep them rather than lose all of them over a missing bracket.
func TestATruncatedAnswerKeepsWhatItAlreadySaid(t *testing.T) {
	cut := `{"events":[{"text":"They went down.","importance":3},{"text":"The Cel`

	var got struct {
		Events []struct {
			Text string `json:"text"`
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(CloseJSON(cut)), &got); err != nil {
		t.Fatalf("a truncated answer was discarded entirely: %v", err)
	}
	// The half-written event closes into an empty object, which the caller's validation drops;
	// what matters is that the complete one survived intact.
	if len(got.Events) == 0 || got.Events[0].Text != "They went down." {
		t.Errorf("events = %+v", got.Events)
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
		out := CloseJSON(in)
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Errorf("CloseJSON(%q) = %q, which still will not parse: %v", in, out, err)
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
		if got := CloseJSON(in); got != in {
			t.Errorf("CloseJSON(%q) = %q, want it unchanged", in, got)
		}
	}
}

// A string containing brackets must not be counted as structure, or the repair closes things
// that were never open.
func TestBracketsInsideStringsAreNotStructure(t *testing.T) {
	in := `{"summary":"They opened the [hatch] and {left}","facts":[`
	out := CloseJSON(in)
	var got struct {
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("CloseJSON(%q) = %q: %v", in, out, err)
	}
	if got.Summary != "They opened the [hatch] and {left}" {
		t.Errorf("summary = %q", got.Summary)
	}

	// An escaped quote inside a string is not the end of it.
	if out := CloseJSON(`{"summary":"she said \"no\" and left","facts":[`); out == `{"summary":"she said \"no\" and left","facts":[` {
		t.Error("an escaped quote confused the scanner into giving up")
	}
}
