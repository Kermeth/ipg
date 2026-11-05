package world

import (
	"container/heap"
	"math"
	"sort"
)

// Edge is an undirected way between two locations and how long it takes.
type Edge struct {
	A, B    string
	Minutes int
}

// Unreachable is the distance to a location no way leads to.
const Unreachable = -1

// Distances returns the shortest journey in minutes from one location to every location it
// can reach (itself at 0). Locations missing from the result cannot be reached.
func Distances(from string, edges []Edge) map[string]int {
	adj := map[string][]Edge{}
	for _, e := range edges {
		if e.A == e.B {
			continue
		}
		m := max(e.Minutes, 0)
		adj[e.A] = append(adj[e.A], Edge{A: e.A, B: e.B, Minutes: m})
		adj[e.B] = append(adj[e.B], Edge{A: e.B, B: e.A, Minutes: m})
	}
	dist := map[string]int{from: 0}
	pq := &queue{{id: from}}
	for pq.Len() > 0 {
		cur := heap.Pop(pq).(item)
		if cur.d > dist[cur.id] {
			continue
		}
		for _, e := range adj[cur.id] {
			nd := cur.d + e.Minutes
			if old, ok := dist[e.B]; !ok || nd < old {
				dist[e.B] = nd
				heap.Push(pq, item{id: e.B, d: nd})
			}
		}
	}
	return dist
}

// Distance is the shortest journey between two locations, or Unreachable.
func Distance(from, to string, edges []Edge) int {
	if d, ok := Distances(from, edges)[to]; ok {
		return d
	}
	return Unreachable
}

// Neighbour is a location one way away.
type Neighbour struct {
	ID      string
	Minutes int
}

// Neighbours lists the locations directly connected to one, quickest first.
func Neighbours(of string, edges []Edge) []Neighbour {
	var out []Neighbour
	for _, e := range edges {
		switch {
		case e.A == of && e.B != of:
			out = append(out, Neighbour{e.B, e.Minutes})
		case e.B == of && e.A != of:
			out = append(out, Neighbour{e.A, e.Minutes})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Minutes < out[j].Minutes })
	return out
}

type item struct {
	id string
	d  int
}

type queue []item

func (q queue) Len() int           { return len(q) }
func (q queue) Less(i, j int) bool { return q[i].d < q[j].d }
func (q queue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)        { *q = append(*q, x.(item)) }
func (q *queue) Pop() any {
	old := *q
	it := old[len(old)-1]
	*q = old[:len(old)-1]
	return it
}

// Compass names the direction from one map point to another in words ("north", "south-east"),
// or "" when they are too close to tell. Map y grows downward, so north is up the screen.
func Compass(fromX, fromY, toX, toY float64) string {
	dx, dy := toX-fromX, fromY-toY
	if math.Hypot(dx, dy) < 20 {
		return ""
	}
	names := []string{"east", "north-east", "north", "north-west", "west", "south-west", "south", "south-east"}
	a := math.Atan2(dy, dx) * 180 / math.Pi
	return names[int(math.Mod(a+360+22.5, 360)/45)%8]
}
