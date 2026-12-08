package app

import (
	"strings"
	"testing"
)

// A build that baked in a version prints it; the module pseudo-version of a
// local build must not win over the tag the release was cut from.
func TestVersionDetailPrefersTheBuildVersion(t *testing.T) {
	old := buildVersion
	t.Cleanup(func() { buildVersion = old })

	buildVersion = "v0.1.0"
	got := versionDetail()
	if !strings.HasPrefix(got, "v0.1.0 ") {
		t.Fatalf("versionDetail() = %q, want it to start with the build version", got)
	}
	if strings.Contains(got, "v0.0.0-") {
		t.Fatalf("versionDetail() = %q, want no module pseudo-version", got)
	}

	buildVersion = "dev"
	if got := versionDetail(); strings.Contains(got, "dev (") == false && strings.Contains(got, "v0.0.0-") == false {
		t.Fatalf("versionDetail() = %q, want the module version or dev", got)
	}
}
