package memory

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestRankFusesAndReranks(t *testing.T) {
	cands := map[string]Candidate{
		"a": {ID: "a", Importance: 2, ToIdx: 990},
		"b": {ID: "b", Importance: 9, Persist: true, ToIdx: 100},
		"c": {ID: "c", Importance: 5, ToIdx: 500},
		"d": {ID: "d", Importance: 10, Persist: true, ToIdx: 999}, // found by neither search
	}
	// "x" is not an allowed candidate (not witnessed): it must not even take a rank slot.
	got := Rank(cands, []string{"x", "a", "b", "c"}, []string{"b", "c"}, 1000, DefaultWeights())
	if len(got) != 3 {
		t.Fatalf("ranked = %+v", got)
	}
	if got[0].ID != "b" || got[0].DenseRank != 2 || got[0].SparseRank != 1 {
		t.Errorf("best = %+v", got[0])
	}
	a := find(got, "a")
	if a.DenseRank != 1 || a.SparseRank != 0 {
		t.Errorf("a ranks = %+v", a)
	}
	// b: rrf is the best so its norm is 1; importance .9, persist 1, recency .5^(900/200).
	want := 0.55 + 0.20*0.9 + 0.15 + 0.10*math.Pow(0.5, 4.5)
	if math.Abs(got[0].Score-want) > 1e-9 {
		t.Errorf("b score = %v, want %v", got[0].Score, want)
	}
}

func find(s []Scored, id string) Scored {
	for _, x := range s {
		if x.ID == id {
			return x
		}
	}
	return Scored{}
}

func TestNearestAndCosine(t *testing.T) {
	if c := Cosine([]float32{1, 0}, []float32{2, 0}); math.Abs(c-1) > 1e-9 {
		t.Errorf("parallel = %v", c)
	}
	if c := Cosine([]float32{1, 0}, []float32{1}); c != 0 {
		t.Errorf("mismatched = %v", c)
	}
	vecs := map[string][]float32{"near": {1, 0.1}, "far": {-1, 0}, "mid": {0.5, 0.5}, "hidden": {1, 0}}
	allowed := map[string]Candidate{"near": {}, "far": {}, "mid": {}}
	if got := Nearest([]float32{1, 0}, vecs, allowed, 2); strings.Join(got, ",") != "near,mid" {
		t.Errorf("nearest = %v", got)
	}
}

func TestFTSQuery(t *testing.T) {
	got := FTSQuery(`Where's the TUNNEL, Mira? The tunnel under "the chapel"! OR NEAR it`, 10)
	if got != `"where's" OR "tunnel" OR "mira" OR "under" OR "chapel" OR "near"` {
		t.Errorf("query = %s", got)
	}
	if FTSQuery("the and of", 10) != "" {
		t.Error("stopwords only should give no query")
	}
}

func TestRender(t *testing.T) {
	count := func(s string) int { return len(s) / 4 }
	items := []Item{{Text: "First thing happened here.", When: "Day 1"}, {Text: "Second thing.", Ago: 12}, {Text: "Third.", Ago: 1}}
	block, n := RenderRecall("Memories:", items, 1000, count)
	if n != 3 || !strings.Contains(block, "- [Day 1] First thing happened here.") {
		t.Errorf("recall = %q", block)
	}
	// A tight budget keeps the newest recent events, not the oldest.
	block, n = RenderRecent("Recent:", items, 20, count)
	if n != 2 || strings.Contains(block, "First") || !strings.Contains(block, "(12 messages ago) Second") || !strings.Contains(block, "(just now) Third") {
		t.Errorf("recent = %q (%d)", block, n)
	}
	if block, _ := RenderRecall("Memories:", nil, 1000, count); block != "" {
		t.Errorf("empty recall = %q", block)
	}
}

// BenchmarkNearest measures the brute-force dense search at the embedding size of
// Qwen3-Embedding-0.6B (1024), over worlds of 1k, 10k and 50k events.
func BenchmarkNearest(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 50_000} {
		vecs := make(map[string][]float32, n)
		allowed := make(map[string]Candidate, n)
		seed := uint32(1)
		next := func() float32 { seed = seed*1664525 + 1013904223; return float32(seed>>8)/(1<<24) - 0.5 }
		for i := 0; i < n; i++ {
			v := make([]float32, 1024)
			for j := range v {
				v[j] = next()
			}
			id := fmt.Sprintf("evt_%d", i)
			vecs[id] = v
			allowed[id] = Candidate{ID: id}
		}
		q := vecs["evt_0"]
		b.Run(fmt.Sprintf("%dk", n/1000), func(b *testing.B) {
			for range b.N {
				Nearest(q, vecs, allowed, 32)
			}
		})
	}
}
