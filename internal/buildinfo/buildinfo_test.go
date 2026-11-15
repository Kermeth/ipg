package buildinfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuildAssetsMatch keeps the version the app reports in step with the one the installer
// and the exe's properties carry.
func TestBuildAssetsMatch(t *testing.T) {
	root := filepath.Join("..", "..", "build")
	for _, f := range []struct{ path, want string }{
		{"config.yml", `version: "` + Version + `"`},
		{"windows/info.json", `"ProductVersion": "` + Version + `"`},
		{"windows/info.json", `"file_version": "` + Version + `"`},
		{"windows/nsis/wails_tools.nsh", `INFO_PRODUCTVERSION "` + Version + `"`},
		{"windows/wails.exe.manifest", `version="` + Version + `"`},
	} {
		raw, err := os.ReadFile(filepath.Join(root, f.path))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), f.want) {
			t.Errorf("build/%s lacks %s", f.path, f.want)
		}
	}
}

func TestString(t *testing.T) {
	defer func(c string) { Commit = c }(Commit)
	Commit = ""
	if got := String(); got != Version {
		t.Errorf("no commit: %q", got)
	}
	Commit = "abc1234"
	if got := String(); got != Version+" (abc1234)" {
		t.Errorf("with commit: %q", got)
	}
}
