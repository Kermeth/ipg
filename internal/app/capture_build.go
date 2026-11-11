//go:build !production

package app

// captureBuild says this build may keep model answers for the replay bench. Debug builds and
// `wails3 dev` may; release builds (-tags production) never do (capture_release.go).
const captureBuild = true
