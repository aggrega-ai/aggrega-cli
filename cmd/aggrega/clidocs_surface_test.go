package main

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/clidocs"
	"github.com/aggrega-ai/aggrega-cli/internal/clisurface"
)

// TestTheRealCommandTreeHoldsWhatTheRenderersAssume proves the command tree
// is no deeper than the CLI reference renders and declares persistent flags
// only at the root, which the generated pages state as fact.
func TestTheRealCommandTreeHoldsWhatTheRenderersAssume(t *testing.T) {
	cat := clisurface.Catalog(newRootCmd())
	if got := clidocs.CommandsBeyondRenderedDepth(cat); len(got) != 0 {
		t.Errorf("commands deeper than the reference renders: %v", got)
	}
	if got := clidocs.PersistentFlagsOutsideRoot(cat); len(got) != 0 {
		t.Errorf("persistent flags declared outside the root: %v", got)
	}
}
