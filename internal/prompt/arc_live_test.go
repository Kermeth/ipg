package prompt

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"ipg/internal/capture"
	"ipg/internal/llm"
)

// TestLiveArcPrompt reruns the arc pass's prompt on kept inputs against a real model, so the
// prompt can be tuned without replaying whole scenes: every arc capture under IPG_ARC_CASES
// (a folder, searched recursively), IPG_ARC_RUNS times each (default 3). It logs what the
// guards kept; it fails only on errors.
//
//	IPG_LLM_URL=http://localhost:5001 IPG_ARC_CASES=<captures>/... go test ./internal/prompt -run LiveArcPrompt -v
func TestLiveArcPrompt(t *testing.T) {
	url, dir := os.Getenv("IPG_LLM_URL"), os.Getenv("IPG_ARC_CASES")
	if url == "" || dir == "" {
		t.Skip("IPG_LLM_URL or IPG_ARC_CASES not set")
	}
	runs := 3
	if n, err := strconv.Atoi(os.Getenv("IPG_ARC_RUNS")); err == nil && n > 0 {
		runs = n
	}
	client, err := llm.New(llm.Config{BaseURL: url})
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(p) == ".json" {
			files = append(files, p)
		}
		return nil
	})
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var rec capture.Record
		if json.Unmarshal(raw, &rec) != nil || rec.Purpose != capture.Arc {
			continue
		}
		var in ArcInput
		if err := json.Unmarshal(rec.Input, &in); err != nil {
			t.Fatal(err)
		}
		t.Logf("== %s", filepath.Base(f))
		for i := range runs {
			msgs, grammar := BuildArc(in)
			temp := 0.4
			res, err := client.Chat(context.Background(), llm.ChatRequest{
				Messages: msgs, MaxTokens: ArcMaxTokens(in), Samplers: llm.Samplers{Temperature: &temp}, Grammar: grammar,
			})
			if err != nil {
				t.Fatal(err)
			}
			out := ParseArc(res.Text, in)
			t.Logf("run %d raw: %s", i+1, compactJSON(res.Text))
			for _, o := range out.People {
				name := in.People[o.Person].Name
				t.Logf("  %s impact: %s", name, o.Impact)
				if o.Reflection != nil {
					t.Logf("  %s reflects: %s", name, o.Reflection.Text)
				}
				if o.Change != nil {
					t.Logf("  %s changes: %s (replaces %d)", name, o.Change.Text, o.Change.Replaces)
				}
				for _, op := range o.Opinions {
					t.Logf("  %s of %s (%+d): %s", name, in.People[op.Of].Name, op.Closeness, op.Text)
				}
				if o.Tag != nil {
					t.Logf("  %s tag %s: %s", name, o.Tag.Kind, o.Tag.Text)
				}
				if o.Want != nil {
					t.Logf("  %s wants: %s", name, o.Want.Text)
				}
			}
		}
	}
}

func compactJSON(s string) string {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
