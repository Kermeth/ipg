package prompt

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"ipg/internal/capture"
	"ipg/internal/llm"
)

// TestLiveArcPrompt reruns the arc pass's prompt on kept inputs against a real model, so the
// prompt can be tuned without replaying whole scenes: every arc capture under IPG_ARC_CASES
// (a folder, searched recursively), IPG_ARC_RUNS times each (default 3). It logs what the
// guards kept and, per case, how many runs kept something for each person; it fails only on
// errors. IPG_LLM_KEY and IPG_LLM_MODEL are for hosted endpoints (a capture made off KoboldCpp
// carries Shape, so the prompt states the answer's shape as the app's did).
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
	client, err := llm.New(llm.Config{BaseURL: url, APIKey: os.Getenv("IPG_LLM_KEY"), ChatModel: os.Getenv("IPG_LLM_MODEL")})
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
		kept := make([]int, len(in.People))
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
				kept[o.Person]++
				t.Logf("  %s impact: %s", name, o.Impact)
				if o.Toward != nil {
					t.Logf("  %s toward %s: %s", name, in.PlayerName, o.Toward.Text)
				}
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
		var tally []string
		for p, per := range in.People {
			tally = append(tally, per.Name+" "+strconv.Itoa(kept[p])+"/"+strconv.Itoa(runs))
		}
		t.Logf("kept: %s", strings.Join(tally, ", "))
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
