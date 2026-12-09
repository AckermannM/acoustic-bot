package main

import (
	"runtime/debug"
	"strings"
)

// reportedVersion is the version the Egress reports: the one set through
// -ldflags by the image and the release builds, else the module version Go
// records for `go install ...@vX.Y.Z` (without its v, as releases spell
// it), else "dev".
func reportedVersion(ldflags string, info *debug.BuildInfo) string {
	if ldflags != "dev" || info == nil {
		return ldflags
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return strings.TrimPrefix(v, "v")
	}
	return ldflags
}
