package world

// Tree says which place holds which: child id -> parent id. A place that is missing, or whose
// parent is "", is on the world's own map. Every walk stops at a repeated id, so a loop in bad
// data cannot hang it.
type Tree map[string]string

// Chain is a place and everything it lies inside, from the place outwards.
func (t Tree) Chain(id string) []string {
	var out []string
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		seen[id] = true
		out = append(out, id)
		id = t[id]
	}
	return out
}

// Root is the outermost place holding id: id itself when it is on the world's own map.
func (t Tree) Root(id string) string {
	c := t.Chain(id)
	if len(c) == 0 {
		return ""
	}
	return c[len(c)-1]
}

// Together reports whether two places lie in one outermost place.
func (t Tree) Together(a, b string) bool { return t.Root(a) == t.Root(b) }

// Holds reports whether id is outer, or lies somewhere inside it.
func (t Tree) Holds(outer, id string) bool {
	for _, a := range t.Chain(id) {
		if a == outer {
			return true
		}
	}
	return false
}

// Lift finds the innermost map that shows both places, and what each is drawn as there: the
// place itself, or the one on that map holding it. ok is false when one holds the other (or
// they are the same), since no map draws the two apart.
func (t Tree) Lift(a, b string) (string, string, bool) {
	ca, cb := t.Chain(a), t.Chain(b)
	i, j := len(ca)-1, len(cb)-1
	for i >= 0 && j >= 0 && ca[i] == cb[j] {
		i, j = i-1, j-1
	}
	if i < 0 || j < 0 {
		return "", "", false
	}
	return ca[i], cb[j], true
}
