package prompt

// The replay bench: real model answers, kept by the app while capture is on
// (internal/capture), replayed through the parsers as they are now.
//
//   go test ./internal/prompt -run Replay                        curated cases only
//   IPG_REPLAY=<dir> go test ./internal/prompt -run Replay -v    plus a whole corpus
//   ... -args -replay.strict                                     fail on any change
//   ... -args -replay.update                                     accept the changes
//
// A case with "want" (a JSON subset the parsed output must contain) or "absent" (paths that
// must be empty or missing) is a curated case and fails the test when it does not hold. Every
// other case is compared with what was parsed when it was kept, and the differences are
// reported per purpose: a parser change shows how many real answers it changes.

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"ipg/internal/capture"
)

var (
	replayUpdate = flag.Bool("replay.update", false, "rewrite each replayed case's parsed output to the current one")
	replayStrict = flag.Bool("replay.strict", false, "fail when a replayed case parses differently than it did")
)

// replayParse runs a record's parser on its answer. It returns the output and the error the
// parser gave, or a non-nil bad when the record cannot be replayed at all.
func replayParse(rec capture.Record) (out any, perr error, bad error) {
	in := func(v any) error { return json.Unmarshal(rec.Input, v) }
	switch rec.Purpose {
	case capture.Tracker:
		var x TrackerInput
		if bad = in(&x); bad == nil {
			out, perr = ParseTracker(rec.Raw, x)
		}
	case capture.Extract:
		var x ExtractInput
		if bad = in(&x); bad == nil {
			out, perr = ParseExtract(rec.Raw, x)
		}
	case capture.Meanwhile:
		var x MeanwhileInput
		if bad = in(&x); bad == nil {
			out, perr = ParseMeanwhile(rec.Raw, x)
		}
	case capture.Places:
		var x PlacesInput
		if bad = in(&x); bad == nil {
			out, perr = ParsePlaces(rec.Raw, x.Candidates)
		}
	case capture.People:
		var x PeopleInput
		if bad = in(&x); bad == nil {
			out, perr = ParsePeople(rec.Raw, x.Candidates)
		}
	case capture.Setup:
		var x SetupInput
		if bad = in(&x); bad == nil {
			out = ParseSetup(rec.Raw, x)
		}
	case capture.Scenes:
		var x SceneCardsInput
		if bad = in(&x); bad == nil {
			out = ParseSceneCards(rec.Raw, x)
		}
	case capture.SceneWish:
		var x SceneCardsInput
		if bad = in(&x); bad == nil {
			out, _ = ParseSceneWish(rec.Raw, x)
		}
	case capture.Split:
		var x SplitInput
		if bad = in(&x); bad == nil {
			out = ParseSplit(rec.Raw, x.Name)
		}
	case capture.Tidy:
		out, perr = ParseTidy(rec.Raw)
	case capture.Draft:
		out, perr = ParseDraft(rec.Raw)
	case capture.DescribePlace:
		var x DescribePlaceInput
		if bad = in(&x); bad == nil {
			out, perr = ParseDescribePlace(rec.Raw, x)
		}
	case capture.MakePlaces:
		var x MakePlacesInput
		if bad = in(&x); bad == nil {
			out, perr = ParseMakePlaces(rec.Raw, x)
		}
	case capture.Conceive:
		var x ConceiveInput
		if bad = in(&x); bad == nil {
			out, perr = ParseConceive(rec.Raw, x)
		}
	case capture.Sparks:
		var x SparksInput
		if bad = in(&x); bad == nil {
			out = ParseSparks(rec.Raw, x)
		}
	case capture.Rework:
		var x ReworkInput
		if bad = in(&x); bad == nil {
			out, perr = ParseRework(rec.Raw, x)
		}
	case capture.Pick:
		var x PickInput
		if bad = in(&x); bad == nil {
			out = ParsePick(rec.Raw, BuildPick(x).Names)
		}
	case capture.Next:
		var x NextInput
		if bad = in(&x); bad == nil {
			out = ParsePick(rec.Raw, BuildNext(x).Names)
		}
	case capture.Summary:
		var x SummaryInput
		if bad = in(&x); bad == nil {
			out = ParseSummary(rec.Raw, x)
		}
	case capture.Arc:
		var x ArcInput
		if bad = in(&x); bad == nil {
			out = ParseArc(rec.Raw, x)
		}
	case capture.Appearance:
		var x AppearanceInput
		if bad = in(&x); bad == nil {
			out, perr = ParseAppearance(rec.Raw, x)
		}
	case capture.Outfit:
		var x OutfitInput
		if bad = in(&x); bad == nil {
			out, perr = ParseOutfit(rec.Raw, x)
		}
	case capture.PortraitLook:
		var x PortraitLookInput
		if bad = in(&x); bad == nil {
			out, perr = ParsePortraitLook(rec.Raw, x)
		}
	case capture.MapRead:
		var x MapTileInput
		if bad = in(&x); bad == nil {
			out, perr = ParseMapTile(rec.Raw, x)
		}
	case capture.LoreMatch:
		var x LoreMatchInput
		if bad = in(&x); bad == nil {
			out, perr = ParseLoreMatch(rec.Raw, x)
		}
	case capture.MapSea:
		var x MapSeaInput
		if bad = in(&x); bad == nil {
			out, perr = ParseMapSea(rec.Raw, x)
		}
	case capture.Expression:
		var x ExpressionPickInput
		if bad = in(&x); bad == nil {
			out, perr = ParseExpressionPick(rec.Raw, x)
		}
	case capture.Backdrop:
		var x BackdropReadInput
		if bad = in(&x); bad == nil {
			out, perr = ParseBackdropRead(rec.Raw, x)
		}
	case capture.PortraitOutfit:
		var x PortraitOutfitInput
		if bad = in(&x); bad == nil {
			out, perr = ParsePortraitOutfit(rec.Raw, x)
		}
	case capture.ImageCheck:
		var x ImageCheckInput
		if bad = in(&x); bad == nil {
			out, perr = ParseImageCheck(rec.Raw, x)
		}
	case capture.Reply:
		var x ReplyInput
		if bad = in(&x); bad == nil {
			out = FinishReply(rec.Raw, x)
		}
	default:
		bad = fmt.Errorf("unknown purpose %q", rec.Purpose)
	}
	return out, perr, bad
}

// replayBuild rebuilds a record's request from its input, for the grammar it would send now
// ("" when the purpose has none to compare).
func replayBuild(rec capture.Record) string {
	var g string
	in := func(v any) bool { return json.Unmarshal(rec.Input, v) == nil }
	switch rec.Purpose {
	case capture.Tracker:
		var x TrackerInput
		if in(&x) {
			_, g = BuildTracker(x)
		}
	case capture.Extract:
		var x ExtractInput
		if in(&x) {
			_, g = BuildExtract(x)
		}
	case capture.Meanwhile:
		var x MeanwhileInput
		if in(&x) {
			_, g = BuildMeanwhile(x)
		}
	case capture.Places:
		var x PlacesInput
		if in(&x) {
			_, g = BuildPlaces(x.WorldName, x.Candidates)
		}
	case capture.People:
		var x PeopleInput
		if in(&x) {
			_, g = BuildPeople(x.WorldName, x.Candidates)
		}
	case capture.Setup:
		var x SetupInput
		if in(&x) {
			_, g = BuildSetup(x)
		}
	case capture.Scenes:
		var x SceneCardsInput
		if in(&x) {
			_, g = BuildSceneCards(x)
		}
	case capture.Summary:
		var x SummaryInput
		if in(&x) {
			_, g = BuildSummary(x)
		}
	case capture.Arc:
		var x ArcInput
		if in(&x) {
			_, g = BuildArc(x)
		}
	case capture.Appearance:
		var x AppearanceInput
		if in(&x) {
			_, g = BuildAppearance(x)
		}
	case capture.Outfit:
		var x OutfitInput
		if in(&x) {
			_, g = BuildOutfit(x)
		}
	case capture.PortraitLook:
		var x PortraitLookInput
		if in(&x) {
			_, g = BuildPortraitLook(x, "")
		}
	case capture.MapRead:
		var x MapTileInput
		if in(&x) {
			_, g = BuildMapTile(x, "")
		}
	case capture.LoreMatch:
		var x LoreMatchInput
		if in(&x) {
			_, g = BuildLoreMatch(x)
		}
	case capture.MapSea:
		var x MapSeaInput
		if in(&x) {
			_, g = BuildMapSea(x, "")
		}
	case capture.Expression:
		var x ExpressionPickInput
		if in(&x) {
			_, g = BuildExpressionPick(x, "")
		}
	case capture.Backdrop:
		var x BackdropReadInput
		if in(&x) {
			_, g = BuildBackdropRead(x, "")
		}
	case capture.PortraitOutfit:
		var x PortraitOutfitInput
		if in(&x) {
			_, g = BuildPortraitOutfit(x, "")
		}
	case capture.ImageCheck:
		var x ImageCheckInput
		if in(&x) {
			_, g = BuildImageCheck(x, "")
		}
	case capture.DescribePlace:
		var x DescribePlaceInput
		if in(&x) {
			_, g = BuildDescribePlace(x)
		}
	case capture.MakePlaces:
		var x MakePlacesInput
		if in(&x) {
			_, g = BuildMakePlaces(x)
		}
	case capture.Conceive:
		var x ConceiveInput
		if in(&x) {
			_, g = BuildConceive(x)
		}
	case capture.Sparks:
		var x SparksInput
		if in(&x) {
			_, g = BuildSparks(x)
		}
	case capture.Rework:
		var x ReworkInput
		if in(&x) {
			_, g = BuildRework(x)
		}
	case capture.Pick:
		var x PickInput
		if in(&x) {
			g = BuildPick(x).Grammar
		}
	case capture.Next:
		var x NextInput
		if in(&x) {
			g = BuildNext(x).Grammar
		}
	}
	return g
}

// normal is a value as JSON sees it, so outputs compare whatever their Go types.
func normal(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

// emptyJSON reports whether a JSON value is missing, null, "", 0, false, [] or {}.
func emptyJSON(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case float64:
		return x == 0
	case bool:
		return !x
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// subset reports where want is not contained in got ("" when it is). Objects need every key
// of want; arrays need the same length, element by element; an empty want matches an empty
// or missing got.
func subset(want, got any, path string) string {
	if emptyJSON(want) && want != nil && emptyJSON(got) {
		return ""
	}
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return fmt.Sprintf("%s: want an object, got %s", orRoot(path), short(got))
		}
		keys := make([]string, 0, len(w))
		for k := range w {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if d := subset(w[k], g[k], join(path, k)); d != "" {
				return d
			}
		}
		return ""
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return fmt.Sprintf("%s: want %s, got %s", orRoot(path), short(want), short(got))
		}
		for i := range w {
			if d := subset(w[i], g[i], join(path, strconv.Itoa(i))); d != "" {
				return d
			}
		}
		return ""
	}
	if !reflect.DeepEqual(want, got) {
		return fmt.Sprintf("%s: want %s, got %s", orRoot(path), short(want), short(got))
	}
	return ""
}

// at follows a dotted path ("characters.0.position") into a JSON value.
func at(v any, path string) any {
	for _, k := range strings.Split(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			v = x[k]
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func orRoot(path string) string {
	if path == "" {
		return "(output)"
	}
	return path
}

func short(v any) string {
	b, _ := json.Marshal(v)
	s := string(b)
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// replayDirs are where cases come from: the curated ones always, a corpus when named.
func replayDirs() []string {
	dirs := []string{filepath.Join("testdata", "replay")}
	if d := os.Getenv("IPG_REPLAY"); d != "" {
		dirs = append(dirs, d)
	}
	return dirs
}

func TestReplay(t *testing.T) {
	type tally struct{ cases, changed, errored, rebuilt int }
	tallies := map[string]*tally{}
	var changes []string
	for _, dir := range replayDirs() {
		recs, err := capture.Load(dir)
		if err != nil {
			t.Fatalf("loading %s: %v", dir, err)
		}
		paths := make([]string, 0, len(recs))
		for p := range recs {
			// A corpus holds its flagged answers twice: where they were kept and in flagged/.
			if filepath.Base(filepath.Dir(p)) == capture.FlaggedDir && filepath.Base(dir) != capture.FlaggedDir {
				continue
			}
			paths = append(paths, p)
		}
		slices.Sort(paths)
		for _, path := range paths {
			rec := recs[path]
			tl := tallies[rec.Purpose]
			if tl == nil {
				tl = &tally{}
				tallies[rec.Purpose] = tl
			}
			tl.cases++
			out, perr, bad := replayParse(rec)
			if bad != nil {
				t.Errorf("%s: cannot replay: %v", path, bad)
				continue
			}
			got := normal(out)
			if perr != nil {
				tl.errored++
			}
			if g := replayBuild(rec); g != "" && rec.Grammar != "" && g != rec.Grammar {
				tl.rebuilt++
			}

			curated := len(rec.Want) > 0 || len(rec.Absent) > 0
			if curated {
				if len(rec.Want) > 0 {
					var want any
					if err := json.Unmarshal(rec.Want, &want); err != nil {
						t.Errorf("%s: bad want: %v", path, err)
						continue
					}
					if d := subset(want, got, ""); d != "" {
						t.Errorf("%s (%s): %s", path, noteOf(rec), d)
					}
				}
				for _, p := range rec.Absent {
					if v := at(got, p); !emptyJSON(v) {
						t.Errorf("%s (%s): %s should be empty, got %s", path, noteOf(rec), p, short(v))
					}
				}
				continue
			}

			var was any
			if len(rec.Parsed) > 0 {
				_ = json.Unmarshal(rec.Parsed, &was)
			}
			errNow := ""
			if perr != nil {
				errNow = perr.Error()
			}
			if reflect.DeepEqual(was, got) && errNow == rec.Error {
				continue
			}
			tl.changed++
			changes = append(changes, fmt.Sprintf("%s:\n    was %s%s\n    now %s%s", path, short(was), errSuffix(rec.Error), short(got), errSuffix(errNow)))
			if *replayUpdate {
				if err := rewriteParsed(path, got, errNow); err != nil {
					t.Errorf("%s: %v", path, err)
				}
			}
		}
	}

	purposes := make([]string, 0, len(tallies))
	for p := range tallies {
		purposes = append(purposes, p)
	}
	slices.Sort(purposes)
	for _, p := range purposes {
		tl := tallies[p]
		t.Logf("%-9s %4d cases, %d changed, %d parse errors, %d with a different grammar now", p, tl.cases, tl.changed, tl.errored, tl.rebuilt)
	}
	for _, c := range changes {
		t.Log(c)
	}
	if len(changes) > 0 && *replayStrict && !*replayUpdate {
		t.Errorf("%d replayed answers parse differently now", len(changes))
	}
}

func noteOf(rec capture.Record) string {
	if rec.Flag != nil && rec.Flag.Note != "" {
		return rec.Flag.Note
	}
	return rec.Purpose
}

func errSuffix(e string) string {
	if e == "" {
		return ""
	}
	return " (error: " + e + ")"
}

// rewriteParsed sets a kept case's parsed output (and error) to the current ones.
func rewriteParsed(path string, parsed any, perr string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var rec capture.Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		return err
	}
	if rec.Parsed, err = json.Marshal(parsed); err != nil {
		return err
	}
	rec.Error = perr
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func TestSubsetAndPaths(t *testing.T) {
	got := normal(map[string]any{"left": []string{}, "characters": []map[string]any{{"name": "Mira", "position": "at the bar"}}, "minutes": 5})
	for want, ok := range map[string]bool{
		`{"left": []}`:                       true,
		`{"characters": [{"name": "Mira"}]}`: true,
		`{"characters": [{"name": "Odo"}]}`:  false,
		`{"characters": []}`:                 false,
		`{"minutes": 5}`:                     true,
		`{"minutes": 0}`:                     false,
		`{"arrived": []}`:                    true,
		`{"characters": [{"position": "at the bar"}], "left": []}`: true,
	} {
		var w any
		if err := json.Unmarshal([]byte(want), &w); err != nil {
			t.Fatal(err)
		}
		if d := subset(w, got, ""); (d == "") != ok {
			t.Errorf("subset(%s) = %q", want, d)
		}
	}
	if v := at(got, "characters.0.position"); v != "at the bar" {
		t.Errorf("at = %v", v)
	}
	if !emptyJSON(at(got, "left")) || !emptyJSON(at(got, "arrived")) || emptyJSON(at(got, "minutes")) {
		t.Error("emptyJSON")
	}
}
