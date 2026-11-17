package prompt

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Lenient JSON values for answers no grammar bound. KoboldCpp's grammar fixes every type; a
// hosted model mostly follows the prompt, and one "importance": "7" in a strict decode throws
// away the whole answer. These never fail: a value they cannot read is the zero value, so
// one odd field costs that field alone.

// looseInt reads a number, a number in a string ("7", "7/10"), or a float (rounded).
type looseInt int

func (n *looseInt) UnmarshalJSON(b []byte) error {
	*n = 0
	var f float64
	if json.Unmarshal(b, &f) == nil {
		*n = looseInt(math.Round(f))
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		s = strings.TrimSpace(s)
		if i := strings.IndexAny(s, "/ "); i > 0 {
			s = s[:i]
		}
		if f, err := strconv.ParseFloat(strings.TrimPrefix(s, "+"), 64); err == nil {
			*n = looseInt(math.Round(f))
		}
	}
	return nil
}

// looseBool reads true/false, or a string saying yes or true.
type looseBool bool

func (v *looseBool) UnmarshalJSON(b []byte) error {
	*v = false
	var x bool
	if json.Unmarshal(b, &x) == nil {
		*v = looseBool(x)
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "true", "yes", "y":
			*v = true
		}
	}
	return nil
}

// looseStrings reads a list of strings (anything else in it is skipped), or one string,
// which a comma list is split from.
type looseStrings []string

func (l *looseStrings) UnmarshalJSON(b []byte) error {
	*l = nil
	var items []json.RawMessage
	if json.Unmarshal(b, &items) == nil {
		for _, it := range items {
			var s string
			if json.Unmarshal(it, &s) == nil {
				*l = append(*l, s)
			}
		}
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				*l = append(*l, p)
			}
		}
	}
	return nil
}

// looseMentions reads a list of {kind, name, role, note} objects (a person's role may stand
// without a name), taking a bare string as a name.
type looseMentions []Mention

func (l *looseMentions) UnmarshalJSON(b []byte) error {
	*l = nil
	var items []json.RawMessage
	if json.Unmarshal(b, &items) != nil {
		return nil
	}
	for _, it := range items {
		var m struct {
			Kind looseText `json:"kind"`
			Name looseText `json:"name"`
			Role looseText `json:"role"`
			Note looseText `json:"note"`
		}
		if json.Unmarshal(it, &m) == nil && (m.Name != "" || m.Role != "") {
			*l = append(*l, Mention{Kind: string(m.Kind), Name: string(m.Name), Role: string(m.Role), Note: string(m.Note)})
			continue
		}
		var s string
		if json.Unmarshal(it, &s) == nil && s != "" {
			*l = append(*l, Mention{Name: s})
		}
	}
	return nil
}

// looseMoves reads moves as a list of {name, to} objects, or as an object mapping each name
// to a place (Gemma 4 wrote {"Odo": "Harbour"} when the prompt did not spell the shape out).
type looseMoves []Move

func (l *looseMoves) UnmarshalJSON(b []byte) error {
	*l = nil
	var items []json.RawMessage
	if json.Unmarshal(b, &items) == nil {
		for _, it := range items {
			var m struct {
				Name looseText `json:"name"`
				To   looseText `json:"to"`
			}
			if json.Unmarshal(it, &m) == nil {
				*l = append(*l, Move{Name: string(m.Name), To: string(m.To)})
			}
		}
		return nil
	}
	// An object keeps no order through a map, so walk its keys with a decoder.
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil
		}
		var to looseText
		if dec.Decode(&to) != nil {
			return nil
		}
		if name, ok := key.(string); ok {
			*l = append(*l, Move{Name: name, To: string(to)})
		}
	}
	return nil
}

// looseThread reads a {text, place} object, or a bare string as its text.
type looseThread struct {
	Text  string
	Place string
	Set   bool
}

func (t *looseThread) UnmarshalJSON(b []byte) error {
	*t = looseThread{}
	var o struct {
		Text  looseText `json:"text"`
		Place looseText `json:"place"`
	}
	if json.Unmarshal(b, &o) == nil {
		*t = looseThread{Text: string(o.Text), Place: string(o.Place), Set: o.Text != ""}
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil && s != "" {
		*t = looseThread{Text: s, Set: true}
	}
	return nil
}

// looseText reads a string, or a number or bool as its text; anything else is "".
type looseText string

func (t *looseText) UnmarshalJSON(b []byte) error {
	*t = ""
	var s string
	if json.Unmarshal(b, &s) == nil {
		*t = looseText(s)
		return nil
	}
	if v := strings.TrimSpace(string(b)); v != "null" && !strings.HasPrefix(v, "{") && !strings.HasPrefix(v, "[") {
		*t = looseText(v)
	}
	return nil
}
