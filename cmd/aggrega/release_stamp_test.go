package main

import "testing"

// releaseStampedVersion is the version the documentation-bundle cases run
// their binary as. A build carrying no version stamp refuses its documentation
// bundle without asking any registry, so a case that publishes a bundle and
// reads it back runs as a release-stamped build, and the bundle is published at
// the version the binary then reports.
const releaseStampedVersion = "1.0.0"

// stampReleaseVersion makes this process report releaseStampedVersion as its
// build version until the case ends, then restores what it was. It writes the
// package-level ldflags seam, so only a case that never calls t.Parallel (itself
// or through a parent) may use it; a parallel case would race the write. It is
// not applied in TestMain, because the version tests assert the unstamped form.
func stampReleaseVersion(t *testing.T) {
	t.Helper()
	prev := version
	version = releaseStampedVersion
	t.Cleanup(func() { version = prev })
}
