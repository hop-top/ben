// Package version is the single source of truth for the ben binary
// version. Release builds inject Version via
// -ldflags "-X hop.top/ben/internal/version.Version=<semver>"; module
// installs (`go install ...@vX`) fall back to the main module version
// recorded in the build info; local builds report "dev".
//
// The value never carries a leading "v": consumers (kit's --version
// template, result metadata.ben_version) get the bare form, matching
// goreleaser's {{ .Version }}.
package version

import (
	"runtime/debug"
	"strings"
)

// Version is set by the linker. Empty means "not injected".
var Version string

// Dev is reported when no version information is available.
const Dev = "dev"

// String returns the resolved ben version.
func String() string {
	return resolve(Version, buildInfoVersion())
}

func buildInfoVersion() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	return bi.Main.Version
}

// resolve picks ldflags value, then build-info module version, then Dev.
// "(devel)" is what the toolchain records for non-module builds.
func resolve(ldflags, buildInfo string) string {
	for _, v := range []string{ldflags, buildInfo} {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if v != "" && v != "(devel)" {
			return v
		}
	}
	return Dev
}
