// Package memory ranks and renders remembered events, VectFox style: dense and keyword
// candidates fused with reciprocal rank fusion, then re-ranked by importance, persistence and
// recency. It is pure: the store finds candidates, this decides what is worth the prompt.
package memory

import (
	"math"
	"sort"
)

// Weights shape the re-rank. They sum to 1 so a score reads as a fraction.
type Weights struct {
	RRF        float64 `json:"rrf"`
	Importance float64 `json:"importance"`
	Persist    float64 `json:"persist"`
	Recency    float64 `json:"recency"`
	// HalfLife is how many messages it takes recency to halve.
	HalfLife float64 `json:"halfLife"`
	// K is the RRF constant.
	K float64 `json:"k"`
}

// DefaultWeights are VectFox's.
func DefaultWeights() Weights {
	return Weights{RRF: 0.55, Importance: 0.20, Persist: 0.15, Recency: 0.10, HalfLife: 200, K: 60}
}

// Candidate is what ranking needs to know about an event.
type Candidate struct {
	ID         string
	Importance int
	Persist    bool
	// Here is a keyword naming the current place. An older event explicitly
	// tied to this place is timely again when the story reaches it.
	Here  bool
	ToIdx int
}

// Scored is a ranked event with the parts of its score, for the debug view.
type Scored struct {
	ID string `json:"id"`
	// DenseRank and SparseRank are 1-based positions in each list, 0 when absent.
	DenseRank  int     `json:"denseRank"`
	SparseRank int     `json:"sparseRank"`
	RRF        float64 `json:"rrf"`
	Recency    float64 `json:"recency"`
	Score      float64 `json:"score"`
}

// Rank fuses two ranked id lists over the allowed candidates and re-ranks them. Only events
// found by at least one search are scored; the order is best first.
func Rank(cands map[string]Candidate, dense, sparse []string, now int, w Weights) []Scored {
	byID := map[string]*Scored{}
	add := func(list []string, dense bool) {
		pos := 0
		for _, id := range list {
			if _, ok := cands[id]; !ok {
				continue
			}
			pos++
			s := byID[id]
			if s == nil {
				s = &Scored{ID: id}
				byID[id] = s
			}
			if dense {
				s.DenseRank = pos
			} else {
				s.SparseRank = pos
			}
			s.RRF += 1 / (w.K + float64(pos))
		}
	}
	add(dense, true)
	add(sparse, false)

	best := 0.0
	for _, s := range byID {
		best = math.Max(best, s.RRF)
	}
	out := make([]Scored, 0, len(byID))
	for id, s := range byID {
		c := cands[id]
		norm := 0.0
		if best > 0 {
			norm = s.RRF / best
		}
		s.Recency = Recency(now-c.ToIdx, w.HalfLife)
		if c.Here && c.Persist {
			s.Recency = 1
		}
		persist := 0.0
		if c.Persist {
			persist = 1
		}
		imp := math.Min(math.Max(float64(c.Importance), 0), 10) / 10
		s.Score = w.RRF*norm + w.Importance*imp + w.Persist*persist + w.Recency*s.Recency
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Recency is 1 for now and halves every halfLife messages.
func Recency(age int, halfLife float64) float64 {
	if age <= 0 {
		return 1
	}
	if halfLife <= 0 {
		return 0
	}
	return math.Pow(0.5, float64(age)/halfLife)
}

// Cosine is the cosine similarity of two vectors, 0 when either is empty or they differ in size.
func Cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// Nearest ranks the allowed vectors by similarity to the query and returns the best n ids.
func Nearest(query []float32, vecs map[string][]float32, allowed map[string]Candidate, n int) []string {
	type hit struct {
		id  string
		sim float64
	}
	var hits []hit
	for id, v := range vecs {
		if _, ok := allowed[id]; !ok {
			continue
		}
		hits = append(hits, hit{id, Cosine(query, v)})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].sim != hits[j].sim {
			return hits[i].sim > hits[j].sim
		}
		return hits[i].id < hits[j].id
	})
	if len(hits) > n {
		hits = hits[:n]
	}
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.id
	}
	return out
}
