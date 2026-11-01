package preset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestImportRealFile imports a real SillyTavern preset when IPG_ST_PRESET points at one, and
// reports what came across. Skipped otherwise, so the default run stays hermetic.
func TestImportRealFile(t *testing.T) {
	path := os.Getenv("IPG_ST_PRESET")
	if path == "" {
		t.Skip("IPG_ST_PRESET not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, warns, err := Import(data, strings.TrimSuffix(filepath.Base(path), ".json"))
	if err != nil {
		t.Fatal(err)
	}
	on, chars := 0, 0
	sections := map[string]int{}
	groups := map[string]int{}
	for _, b := range p.Prompts {
		sections[b.Section]++
		if b.Group != "" {
			groups[b.Group]++
		}
		if b.Enabled {
			on++
			if !b.Marker {
				chars += len(b.Content)
			}
		}
	}
	t.Logf("%d blocks, %d enabled, ~%d chars of enabled instructions", len(p.Prompts), on, chars)
	t.Logf("sections: %v", sections)
	t.Logf("groups: %v", groups)
	for _, w := range warns {
		d := w.Detail
		if len(d) > 200 {
			d = d[:200] + "…"
		}
		t.Logf("warning %s: %s", w.Code, d)
	}
}
