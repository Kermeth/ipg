package mapread

import (
	"math"
	"slices"
	"strings"
	"unicode"
)

// TileReading is a reading and the section it was read in.
type TileReading struct {
	Tile int `json:"tile"`
	Reading
}

// Candidate is one place found on the picture, merged from every reading of its label.
type Candidate struct {
	Name  string `json:"name"`
	Point Point  `json:"point"`
	// Reads is how many readings it was merged from; Tiles, the sections that read it.
	Reads int   `json:"reads"`
	Tiles []int `json:"tiles"`
	// Alternatives are other spellings its readings gave (not cut-short ones).
	Alternatives []string `json:"alternatives,omitempty"`
	// Edge: every reading lay near a cut side, so the name may be cut short.
	Edge bool `json:"edge,omitempty"`
	// Single: read by one section although it lies well inside another, which missed it, so
	// it may be invented.
	Single bool `json:"single,omitempty"`
	// Spelling: its readings disagree on the name (see Alternatives).
	Spelling bool `json:"spelling,omitempty"`
}

// Distances, as fractions of a section's side.
const (
	// sameRadius joins readings of one name; similarRadius, of names alike but not equal.
	// Measured on the user's map: two sections put one label up to ~145 px apart (a fifth of
	// a 650 px section). Different places with alike names lie closer only in a series
	// (Stronghold I and II), which their numbers already tell apart.
	sameRadius    = 0.25
	similarRadius = 0.12
	// edgeMargin is how near a cut side a reading may be cut short. Positions are a label's
	// marker and the label runs past it on both sides: measured, a marker 46 px inside a
	// 650 px section had its label cut ("Fortress of Resis"), so the margin is half a label.
	edgeMargin = 0.1
	// cutNear is how near a cut side a reading must be to count as cut short when merging:
	// twice the margin, since positions wander (see sameRadius).
	cutNear = 2 * edgeMargin
)

// Merge turns every section's readings into places. Readings off the axes or with no name
// are dropped. Two readings are one place when their names are alike (the same, one cut
// short of the other, or a near spelling) and they lie close, nearer for names that are only
// alike. A place's name is a whole one (never one cut short of another reading): the spelling
// most readings gave, then the one whose words other places on the map share, then the one
// read furthest from a cut side. It lies at the average position of its readings. Places
// come in reading order (top to bottom, then left to right).
func Merge(tiles []Tile, readings []TileReading) []Candidate {
	side := 0
	for _, t := range tiles {
		side = max(side, t.W(), t.H())
	}
	type read struct {
		name, key string
		tile      int
		p         Point
		edge      float64
	}
	var rs []read
	for _, r := range readings {
		if r.Tile < 0 || r.Tile >= len(tiles) || !inRange(r.Reading) {
			continue
		}
		name := tidyName(r.Name)
		key := nameKey(name)
		if len([]rune(key)) < 2 {
			continue
		}
		t := tiles[r.Tile]
		p := Global(t, r.Reading)
		rs = append(rs, read{name: name, key: key, tile: r.Tile, p: p, edge: t.edgeDistance(p)})
	}

	parent := make([]int, len(rs))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	s := float64(side)
	for i := range rs {
		for j := i + 1; j < len(rs); j++ {
			d := dist(rs[i].p, rs[j].p)
			a, b := rs[i], rs[j]
			if len(a.key) > len(b.key) {
				a, b = b, a
			}
			// A cut name comes only from a reading near a cut side; such a reading may lie as
			// far from its whole one as two readings of one name do.
			cut := a.edge < cutNear*s && truncationOf(a.key, b.key)
			if (a.key == b.key && d <= sameRadius*s) || (cut && d <= sameRadius*s) ||
				(d <= similarRadius*s && spelledAlike(a.key, b.key)) {
				parent[find(i)] = find(j)
			}
		}
	}
	groups := map[int][]int{}
	var roots []int
	for i := range rs {
		r := find(i)
		if _, ok := groups[r]; !ok {
			roots = append(roots, r)
		}
		groups[r] = append(groups[r], i)
	}

	// How many places use each word, for choosing between spellings: a word other places
	// share ("orc" in "orc barracks") is likelier read right than one nobody else has.
	words := map[string]int{}
	for _, root := range roots {
		mine := map[string]bool{}
		for _, i := range groups[root] {
			for _, w := range strings.Fields(rs[i].key) {
				mine[w] = true
			}
		}
		for w := range mine {
			words[w]++
		}
	}
	shared := func(key string) int {
		n := 0
		for _, w := range strings.Fields(key) {
			if len(w) >= 3 {
				n += words[w] - 1
			}
		}
		return n
	}

	var out []Candidate
	for _, root := range roots {
		g := groups[root]
		var sum Point
		var tileSet []int
		deepest := 0.0
		reads := map[string]int{}
		edgeOf := map[string]float64{}
		nameOf := map[string]string{}
		var keys []string
		for _, i := range g {
			r := rs[i]
			sum.X += r.p.X
			sum.Y += r.p.Y
			if !slices.Contains(tileSet, r.tile) {
				tileSet = append(tileSet, r.tile)
			}
			deepest = max(deepest, r.edge)
			if _, ok := reads[r.key]; !ok {
				keys = append(keys, r.key)
				edgeOf[r.key], nameOf[r.key] = r.edge, r.name
			}
			reads[r.key]++
			if r.edge > edgeOf[r.key] {
				edgeOf[r.key], nameOf[r.key] = r.edge, r.name
			}
		}
		// Whole names only: one cut short of another reading never names the place.
		var whole []string
		for _, k := range keys {
			cut := false
			for _, o := range keys {
				cut = cut || truncationOf(k, o)
			}
			if !cut {
				whole = append(whole, k)
			}
		}
		if len(whole) == 0 {
			whole = keys
		}
		key := whole[0]
		for _, k := range whole[1:] {
			switch {
			case reads[k] != reads[key]:
				if reads[k] > reads[key] {
					key = k
				}
			case shared(k) != shared(key):
				if shared(k) > shared(key) {
					key = k
				}
			case edgeOf[k] > edgeOf[key]:
				key = k
			}
		}
		var alts []string
		for _, k := range whole {
			if k != key {
				alts = append(alts, nameOf[k])
			}
		}
		slices.Sort(tileSet)
		c := Candidate{
			Name:  nameOf[key],
			Point: Point{X: sum.X / float64(len(g)), Y: sum.Y / float64(len(g))},
			Reads: len(g), Tiles: tileSet, Alternatives: alts, Spelling: len(alts) > 0,
			Edge: deepest < edgeMargin*s,
		}
		if len(tileSet) == 1 {
			inside := 0
			for _, t := range tiles {
				if t.Contains(c.Point, edgeMargin*s) {
					inside++
				}
			}
			c.Single = inside >= 2
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b Candidate) int {
		if a.Point.Y != b.Point.Y {
			return cmpF(a.Point.Y, b.Point.Y)
		}
		return cmpF(a.Point.X, b.Point.X)
	})
	return out
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func dist(a, b Point) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

// tidyName trims a label as read: spaces collapsed, curly apostrophes made straight, and
// stray punctuation at the ends dropped.
func tidyName(s string) string {
	s = strings.NewReplacer("’", "'", "‘", "'", "`", "'").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ')' })
}

// nameKey is a label for comparing: lower case, letters, digits and single spaces only.
func nameKey(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		case unicode.IsSpace(r) || r == '-':
			space = true
		}
	}
	return strings.TrimPrefix(b.String(), "the ")
}

// alike says two name keys may be one label: one cut short of the other, or a near
// spelling (at most two letters apart, for names of eight letters or more). Names that differ
// only in a number ("stronghold i" and "stronghold ii") are different places. It does not
// know where the readings lay: Merge allows a cut only near a cut side.
func alike(a, b string) bool {
	if a == b {
		return true
	}
	if numbered(a, b) {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if truncationOf(a, b) {
		return true
	}
	return spelledAlike(a, b)
}

// spelledAlike says two name keys are one name misread: at most two letters apart, for names
// of eight letters or more, and not two numbers of a series.
func spelledAlike(a, b string) bool {
	if a == b {
		return true
	}
	return !numbered(a, b) && min(len([]rune(a)), len([]rune(b))) >= 8 && editDistance(a, b) <= 2
}

// truncationOf says short is long cut by a section's edge: cleanly (cutShort), cut and
// misread at once ("windawood" for "windadwood manor": within two letters of long's start or
// end), or cut inside its words ("necrop sacrif" for "necropolis of sacrifice").
func truncationOf(short, long string) bool {
	if short == long || len(short) >= len(long) || numbered(short, long) {
		return false
	}
	if cutShort(short, long) {
		return true
	}
	rs, rl := []rune(short), []rune(long)
	if len(rs) >= 6 && len(rl) > len(rs) &&
		(editDistance(short, string(rl[:len(rs)])) <= 2 || editDistance(short, string(rl[len(rl)-len(rs):])) <= 2) {
		return true
	}
	sw, lw := strings.Fields(short), strings.Fields(long)
	if len(sw) < 2 {
		return false
	}
	j := 0
	for _, w := range sw {
		if len(w) < 3 {
			return false
		}
		for j < len(lw) && !strings.HasPrefix(lw[j], w) {
			j++
		}
		if j == len(lw) {
			return false
		}
		j++
	}
	return true
}

// numbered says two names are one name with different numbers at the end ("stronghold i",
// "stronghold ii", "stronghold"): a series of places, never one place read twice.
func numbered(a, b string) bool {
	ba, na := splitNumber(a)
	bb, nb := splitNumber(b)
	return ba == bb && na != nb
}

// splitNumber splits a trailing number word (arabic or roman) off a name key.
func splitNumber(k string) (string, string) {
	i := strings.LastIndexByte(k, ' ')
	if i < 0 {
		return k, ""
	}
	last := k[i+1:]
	if strings.Trim(last, "0123456789") == "" || strings.Trim(last, "ivxlc") == "" {
		return k[:i], last
	}
	return k, ""
}

// cutShort says short is long with its start or its end cut off by a section's edge: a whole
// word or more ("nest" in "spider nest"), or all of short but the two letters at the cut
// matching one end of long ("ilmere lake" from "fellmere lake"), five letters at least.
func cutShort(short, long string) bool {
	if short == long || len(short) >= len(long) {
		return false
	}
	if strings.HasSuffix(long, " "+short) || strings.HasPrefix(long, short+" ") {
		return true
	}
	need := max(5, len([]rune(short))-2)
	return commonPrefix(short, long) >= need || commonSuffix(short, long) >= need
}

func commonPrefix(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	n := 0
	for n < len(ra) && n < len(rb) && ra[n] == rb[n] {
		n++
	}
	return n
}

func commonSuffix(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	n := 0
	for n < len(ra) && n < len(rb) && ra[len(ra)-1-n] == rb[len(rb)-1-n] {
		n++
	}
	return n
}

// editDistance is the Levenshtein distance between two strings, by letters.
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// Key is a name as Merge compares it: lower case, letters, digits and single spaces.
func Key(name string) string { return nameKey(tidyName(name)) }

// SameLabel says two names may be one label as Merge judges it: the same, one cut short of
// the other, or a near spelling.
func SameLabel(a, b string) bool {
	ka, kb := Key(a), Key(b)
	return ka != "" && kb != "" && alike(ka, kb)
}
