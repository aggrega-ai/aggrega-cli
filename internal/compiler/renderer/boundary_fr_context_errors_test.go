package renderer

import (
	"errors"
	"strings"
	"testing"
)

// TestBoundaryFRContextRefusalsAreInternalErrors holds the halts that assemble a
// boundary-scope attachment's context to the compiler-fault form: they read as
// an internal error, never quote an empty boundary, never print the dispatch
// marker, and keep the inner cause reachable.
func TestBoundaryFRContextRefusalsAreInternalErrors(t *testing.T) {
	t.Parallel()
	rel, graph, _, _, _, perBoundary := assemblyFixture(t)
	const prefix = "internal error while building a boundary render context"
	for _, path := range []string{"", "nowhere"} {
		key := boundaryFRKey{BoundaryPath: path, FRInstance: "gateway-instance"}
		_, err := buildBoundaryFRTemplateContext(nil, nil, "gateway-instance", key, graph, rel, perBoundary, nil, "")
		if err == nil {
			t.Fatalf("path %q: no error for a boundary the Release does not declare", path)
		}
		msg := err.Error()
		if !strings.Contains(msg, prefix) {
			t.Errorf("path %q: message %q does not read as %q", path, msg, prefix)
		}
		if strings.Contains(msg, `""`) {
			t.Errorf("path %q: message %q quotes an empty name", path, msg)
		}
		if strings.Contains(msg, "<boundary-fr>") || strings.Contains(msg, `"gateway-instance"`) {
			t.Errorf("path %q: message %q names the dispatch marker or the instance id", path, msg)
		}
		if errors.Unwrap(err) == nil {
			t.Errorf("path %q: the inner cause is not reachable through Unwrap", path)
		}
	}
}
