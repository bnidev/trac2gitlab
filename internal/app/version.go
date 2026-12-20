package app

import "runtime/debug"

// AppVersion is set at build time, for releases by GoReleaser:
// -ldflags "-X github.com/bnidev/trac2gitlab/internal/app.AppVersion=1.2.3"
var AppVersion = "dev"

// Version returns the version this binary was built as. Without the build
// flag it falls back to the module version, which `go install ...@v1.2.3` sets.
func Version() string {
	if AppVersion != "dev" {
		return AppVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return AppVersion
}
