package renderer

import (
	"errors"
	"testing"
)

// TestHostFromSourceErrEachTransportScheme pins the host read out of a source
// error for every transport scheme a source reference may carry.
func TestHostFromSourceErrEachTransportScheme(t *testing.T) {
	for _, scheme := range []string{"oci://", "https://", "http://", "git+ssh://", "git+https://", "git://", "ssh://"} {
		err := errors.New("pull failed url=" + scheme + "example.com/org/repo extra")
		if got := hostFromSourceErr(err); got != "example.com" {
			t.Errorf("hostFromSourceErr(%s...) = %q; want example.com", scheme, got)
		}
	}
	if got := hostFromSourceErr(errors.New("url=file:///x/y")); got != "" {
		t.Errorf("file:// host = %q; want empty", got)
	}
}
