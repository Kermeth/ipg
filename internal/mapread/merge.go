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
	sameRadius    = 0.15
	similarRadius = 0.08
	// edgeMargin is how near a cut side a reading may be cut short.
	edgeMargin = 0.06
)

// Merge turns every section's readings into places. Readings off the axes or with no name
// are dropped. Two readings are one place when their names are alike (the same, one cut
// short of the other, or a near spelling) and they lie close, nearer for names that are only
// alike. A place takes the name read furthest from a cut side, or a longer name another
// section read whole where that one was cut, and the average position of its readings.
// Places come in reading order (top to bottom, then left to right).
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
	var find func(int) int
	find = func(i int) int {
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
			if (rs[i].key == rs[j].key && d <= sameRadius*s) || (d <= similarRadius*s && alike(rs[i].key, rs[j].key)) {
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

	var out []Candidate
	for _, root := range roots {
		g := groups[root]
		best := g[0]
		var sum Point
		var tileSet []int
		for _, i := range g {
			if rs[i].edge > rs[best].edge {
				best = i
			}
			sum.X += rs[i].p.X
			sum.Y += rs[i].p.Y
			if !slices.Contains(tileSet, rs[i].tile) {
				tileSet = append(tileSet, rs[i].tile)
			}
		}
		// A longer name another section read whole wins over one cut short.
		name, key := rs[best].name, rs[best].key
		for _, i := range g {
			if len(rs[i].key) > len(key) && cutShort(key, rs[i].key) {
				name, key = rs[i].name, rs[i].key
			}
		}
		var alts []string
		var seen []string
		for _, i := range g {
			k := rs[i].key
			if k == key || cutShort(k, key) || slices.Contains(seen, k) {
				continue
			}
			seen = append(seen, k)
			alts = append(alts, rs[i].name)
		}
		slices.Sort(tileSet)
		c := Candidate{
			Name:  name,
			Point: Point{X: sum.X / float64(len(g)), Y: sum.Y / float64(len(g))},
			Reads: len(g), Tiles: tileSet, Alternatives: alts, Spelling: len(alts) > 0,
			Edge: rs[best].edge < edgeMargin*s,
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
	return b.String()
}

// alike says two name keys may be one label: one cut short of the other, or a near
// spelling (at most two letters apart, for names of eight letters or more).
func alike(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if cutShort(a, b) {
		return true
	}
	return len([]rune(a)) >= 8 && editDistance(a, b) <= 2
}

// cutShort says short is long with its start or its end cut off by a section's edge: a whole
// word or more ("nest" in "spider nest"), or most of the name kept ("ilmere lake" from
// "fellmere lake": at least three quarters of short, and five letters, on one end).
func cutShort(short, long string) bool {
	if short == long || len(short) >= len(long) {
		return false
	}
	if strings.HasSuffix(long, " "+short) || strings.HasPrefix(long, short+" ") {
		return true
	}
	need := max(5, int(math.Ceil(0.75*float64(len([]rune(short))))))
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
