package prompt

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	_ "image/png"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"ipg/internal/llm"
	"ipg/internal/mapread"
)

// TestLiveMapRead reads a whole map picture section by section against a real vision model,
// merges the readings and proposes ways, to tune the section size on the user's own map.
// Nothing of the map is committed: the picture and the optional list of true names are files
// the environment points at.
//
//	IPG_LLM_URL=http://localhost:5001 IPG_MAP=map.jpg go test ./internal/prompt -run LiveMapRead -v -timeout 2h
//
// IPG_MAP_SIDE and IPG_MAP_OVERLAP change the cut (defaults mapread.DefaultSide and
// DefaultOverlap); IPG_MAP_TILES ("3,7") reads only those sections; IPG_MAP_TRUTH is a text
// file of the true names, one a line, to score found, misspelled and unlisted names;
// IPG_MAP_OUT writes the readings, places and ways as JSON.
func TestLiveMapRead(t *testing.T) {
	url, path := os.Getenv("IPG_LLM_URL"), os.Getenv("IPG_MAP")
	if url == "" || path == "" {
		t.Skip("IPG_LLM_URL or IPG_MAP not set")
	}
	client, err := llm.New(llm.Config{BaseURL: url})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if !client.Vision(ctx) {
		t.Fatal("the server reads no images")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	side, overlap := mapread.DefaultSide, mapread.DefaultOverlap
	if n, err := strconv.Atoi(os.Getenv("IPG_MAP_SIDE")); err == nil && n > 0 {
		side = n
	}
	if v, err := strconv.ParseFloat(os.Getenv("IPG_MAP_OVERLAP"), 64); err == nil {
		overlap = v
	}
	tiles := mapread.Tiles(b.Dx(), b.Dy(), side, overlap)
	only := map[int]bool{}
	for _, s := range strings.Split(os.Getenv("IPG_MAP_TILES"), ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			only[n] = true
		}
	}
	t.Logf("picture %dx%d, %d sections of %d px, overlap %.2f", b.Dx(), b.Dy(), len(tiles), side, overlap)

	readTile := func(tl mapread.Tile) ([]mapread.Reading, time.Duration, error) {
		in := MapTileInput{Tile: tl.Index, X0: tl.X0, Y0: tl.Y0, X1: tl.X1, Y1: tl.Y1}
		var buf bytes.Buffer
		sub := img.(interface {
			SubImage(image.Rectangle) image.Image
		}).SubImage(
			image.Rect(b.Min.X+tl.X0, b.Min.Y+tl.Y0, b.Min.X+tl.X1, b.Min.Y+tl.Y1))
		if err := jpeg.Encode(&buf, sub, &jpeg.Options{Quality: 92}); err != nil {
			return nil, 0, err
		}
		msgs, grammar := BuildMapTile(in, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes()))
		temp := 0.1
		start := time.Now()
		res, err := client.Chat(ctx, llm.ChatRequest{Messages: msgs, MaxTokens: MapTileMaxTokens,
			Samplers: llm.Samplers{Temperature: &temp}, Grammar: grammar})
		if err != nil {
			return nil, time.Since(start), err
		}
		rs, err := ParseMapTile(res.Text, in)
		return rs, time.Since(start), err
	}

	var all []mapread.TileReading
	var total time.Duration
	grid := tiles
	for _, tl := range grid {
		if len(only) > 0 && !only[tl.Index] {
			continue
		}
		rs, took, err := readTile(tl)
		total += took
		if err != nil {
			t.Errorf("section %d: %v", tl.Index, err)
			continue
		}
		if bad, why := mapread.Suspicious(rs); bad {
			t.Logf("section %d looked invented (%s): reading it again in quarters", tl.Index, why)
			for _, q := range mapread.Quarter(tl, b.Dx(), b.Dy()) {
				q.Index = len(tiles)
				tiles = append(tiles, q)
				qs, qt, err := readTile(q)
				total += qt
				if bad, why := mapread.Suspicious(qs); err != nil || bad {
					t.Logf("  quarter %d left empty (%v %s)", q.Index, err, why)
					continue
				}
				for _, r := range qs {
					all = append(all, mapread.TileReading{Tile: q.Index, Reading: r})
				}
			}
			continue
		}
		t.Logf("section %2d: %2d names in %4.0fs", tl.Index, len(rs), took.Seconds())
		for _, r := range rs {
			all = append(all, mapread.TileReading{Tile: tl.Index, Reading: r})
		}
	}
	places := mapread.Merge(tiles, all)
	pts := make([]mapread.Point, len(places))
	for i, c := range places {
		pts[i] = c.Point
	}
	ways := mapread.Ways(pts)
	edge, single, spelling := 0, 0, 0
	for _, c := range places {
		flags := ""
		if c.Edge {
			edge++
			flags += " edge"
		}
		if c.Single {
			single++
			flags += " single"
		}
		if c.Spelling {
			spelling++
			flags += " spelling(" + strings.Join(c.Alternatives, " / ") + ")"
		}
		t.Logf("  %-32s (%4.0f,%4.0f) x%d%s", c.Name, c.Point.X, c.Point.Y, c.Reads, flags)
	}
	t.Logf("%d readings -> %d places (%d edge, %d single, %d spelling); %d ways; %s of model time",
		len(all), len(places), edge, single, spelling, len(ways), total.Round(time.Second))

	if p := os.Getenv("IPG_MAP_TRUTH"); p != "" {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var truth []string
		for _, l := range strings.Split(string(raw), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				truth = append(truth, l)
			}
		}
		found, misspelt := 0, 0
		var missing []string
		for _, want := range truth {
			exact, near := false, false
			for _, c := range places {
				exact = exact || mapread.Key(c.Name) == mapread.Key(want)
				near = near || mapread.SameLabel(c.Name, want)
			}
			switch {
			case exact:
				found++
			case near:
				misspelt++
			default:
				missing = append(missing, want)
			}
		}
		var unlisted []string
		for _, c := range places {
			listed := false
			for _, want := range truth {
				listed = listed || mapread.SameLabel(c.Name, want)
			}
			if !listed {
				unlisted = append(unlisted, c.Name)
			}
		}
		t.Logf("truth %d: found %d exactly, %d misspelled, %d missing; %d read names not on the list (invented, or the list lacks them)",
			len(truth), found, misspelt, len(missing), len(unlisted))
		t.Logf("missing: %s", strings.Join(missing, "; "))
		t.Logf("not on the list: %s", strings.Join(unlisted, "; "))
	}
	if p := os.Getenv("IPG_MAP_OUT"); p != "" {
		out, _ := json.MarshalIndent(map[string]any{"tiles": tiles, "readings": all, "places": places, "ways": ways}, "", " ")
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Error(err)
		}
	}
}
