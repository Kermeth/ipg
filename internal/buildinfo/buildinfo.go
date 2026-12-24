// Package buildinfo names the build: the release version, and the commit it was made from.
package buildinfo

// Version is the release version. Bump it here and in build/config.yml together, then run
// `wails3 task common:update:build-assets` or edit the files TestBuildAssetsMatch names:
// the installer, the exe's properties and the Settings screen must all say the same.
const Version = "0.3.0"

// Commit is set at link time by build/windows/Taskfile.yml (`git describe --always --dirty`),
// in release and debug builds alike; Go's own VCS stamp is off there (-buildvcs=false).
var Commit string

// String is the version as people quote it in a bug report: "0.3.0 (abc1234)", or the bare
// version when the build carries no commit.
func String() string {
	if Commit == "" || Commit == "dev" {
		return Version
	}
	return Version + " (" + Commit + ")"
}
