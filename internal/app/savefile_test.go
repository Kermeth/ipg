package app

import (
	"os"
	"path/filepath"
	"testing"

	"ipg/internal/apperr"
)

func TestWriteSavedNeverReplacesUnasked(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "story")
	got, err := writeSaved(bare, []byte("one"), ".md", ".txt")
	if err != nil || got != bare+".md" {
		t.Fatalf("a bare name: %q, %v", got, err)
	}
	if _, err := writeSaved(bare, []byte("two"), ".md", ".txt"); apperr.CodeOf(err) != apperr.CodeFileExists {
		t.Errorf("a name the dialog did not ask about: %v", err)
	}
	if b, _ := os.ReadFile(bare + ".md"); string(b) != "one" {
		t.Errorf("the file was replaced: %q", b)
	}
	// The full name: the dialog asked, and the user said yes.
	if _, err := writeSaved(bare+".md", []byte("3"), ".md", ".txt"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(bare + ".md"); string(b) != "3" {
		t.Errorf("not replaced: %q", b)
	}
	if got, err := writeSaved(bare+".TXT", nil, ".md", ".txt"); err != nil || got != bare+".TXT" {
		t.Errorf("another extension: %q, %v", got, err)
	}
}
