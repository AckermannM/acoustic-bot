package main

import (
	"runtime/debug"
	"testing"
)

func TestReportedVersion(t *testing.T) {
	built := func(v string) *debug.BuildInfo { return &debug.BuildInfo{Main: debug.Module{Version: v}} }
	for _, tc := range []struct {
		name    string
		ldflags string
		info    *debug.BuildInfo
		want    string
	}{
		{"release build", "0.1.0-beta.1", built("(devel)"), "0.1.0-beta.1"},
		{"go install at a tag", "dev", built("v0.1.0-beta.1"), "0.1.0-beta.1"},
		{"go install at a commit", "dev", built("v0.1.1-0.20261209120000-6f0576f1a2b3"), "0.1.1-0.20261209120000-6f0576f1a2b3"},
		{"go build in a checkout", "dev", built("(devel)"), "dev"},
		{"no build info", "dev", nil, "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := reportedVersion(tc.ldflags, tc.info); got != tc.want {
				t.Errorf("reportedVersion(%q, …) = %q, want %q", tc.ldflags, got, tc.want)
			}
		})
	}
}
