//go:build production

package app

// captureBuild is false in release builds: the replay bench is a developer tool, so a release
// has no capture folder, no Debugging section in Settings and no flag buttons.
const captureBuild = false
