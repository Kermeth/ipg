// Package i18n exists only to guard the frontend string catalogs.
//
// The check lives in Go so it runs under `go test` with no JS test runner, which the
// 7-day minimum-release-age gate in frontend/.npmrc would otherwise make awkward to add.
package i18n

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/rules"
)

const catalogDir = "../../frontend/src/lib/i18n"

func load(t *testing.T, name string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(catalogDir, name))
	if err != nil {
		t.Fatalf("reading %s: %v", name, err)
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("parsing %s: %v", name, err)
	}
	return m
}

func catalogNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(catalogDir)
	if err != nil {
		t.Fatalf("listing %s: %v", catalogDir, err)
	}
	var names []string
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// A new language must not ship half-translated, and a stale one must not keep keys that
// English has dropped.
func TestCatalogsHaveIdenticalKeys(t *testing.T) {
	base := load(t, "en.json")

	for _, name := range catalogNames(t) {
		if name == "en.json" {
			continue
		}
		other := load(t, name)

		var missing, extra []string
		for k := range base {
			if _, ok := other[k]; !ok {
				missing = append(missing, k)
			}
		}
		for k := range other {
			if _, ok := base[k]; !ok {
				extra = append(extra, k)
			}
		}
		sort.Strings(missing)
		sort.Strings(extra)

		if len(missing) > 0 {
			t.Errorf("%s is missing %d key(s): %v", name, len(missing), missing)
		}
		if len(extra) > 0 {
			t.Errorf("%s has %d key(s) absent from en.json: %v", name, len(extra), extra)
		}
	}
}

// Go returns codes, never prose, so every code needs a rendering in every catalog.
// Without this, an unhandled backend failure surfaces to the player as a raw
// ERR_ identifier.
func TestCatalogsCoverEveryErrorCode(t *testing.T) {
	for _, name := range catalogNames(t) {
		cat := load(t, name)
		for _, code := range apperr.AllCodes() {
			if _, ok := cat["err."+code]; !ok {
				t.Errorf("%s has no translation for err.%s", name, code)
			}
		}
	}
}

// Every action kind needs a label too, for the same reason every error code does: the roll box
// renders `t("actionKind." + detail.kind)` and the rule editor offers the vocabulary as a
// picker, so a kind added in Go without a translation shows the raw key on screen.
//
// The vocabulary is closed and lives in internal/rules, which is why this can be checked at all
// — and `mend` was added to it long after these catalogs were written, which is what this
// guards against happening again silently.
func TestCatalogsCoverEveryActionKind(t *testing.T) {
	for _, name := range catalogNames(t) {
		cat := load(t, name)
		for _, kind := range rules.ActionKinds() {
			if _, ok := cat["actionKind."+kind]; !ok {
				t.Errorf("%s has no translation for actionKind.%s", name, kind)
			}
		}
	}
}

// Every register needs a label, for the same reason every action kind does. CampaignFields
// renders `t("register." + code)` over rules.ValidRegisters(), so a register added in Go
// without a translation puts the raw key in the picker — which is `mend`'s story again, one
// closed vocabulary over.
func TestCatalogsCoverEveryRegister(t *testing.T) {
	for _, name := range catalogNames(t) {
		cat := load(t, name)
		for _, register := range rules.ValidRegisters() {
			if _, ok := cat["register."+register]; !ok {
				t.Errorf("%s has no translation for register.%s", name, register)
			}
		}
	}
}

// An empty string renders as a blank label, which reads as a UI bug rather than a
// missing translation.
func TestNoEmptyTranslations(t *testing.T) {
	for _, name := range catalogNames(t) {
		for k, v := range load(t, name) {
			if v == "" {
				t.Errorf("%s: key %q is empty", name, k)
			}
		}
	}
}
