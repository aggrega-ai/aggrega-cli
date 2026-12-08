package cacheslot

import "testing"

// TestSplitURLEachTransportScheme pins the host and path split for every
// transport scheme a source reference may carry, plus the two shapes that carry
// none (file:// and a bare path), so the cache-slot path stays put.
func TestSplitURLEachTransportScheme(t *testing.T) {
	cases := []struct {
		url, host, path string
	}{
		{"oci://registry.example/org/img", "registry.example", "org/img"},
		{"https://example.com/org/repo.git", "example.com", "org/repo.git"},
		{"http://example.com/org/repo", "example.com", "org/repo"},
		{"git+ssh://example.com/org/repo", "example.com", "org/repo"},
		{"git+https://example.com/org/repo", "example.com", "org/repo"},
		{"git://example.com/org/repo", "example.com", "org/repo"},
		{"ssh://example.com/org/repo", "example.com", "org/repo"},
	}
	for _, c := range cases {
		host, path := splitURL(c.url)
		if host != c.host || path != c.path {
			t.Errorf("splitURL(%q) = (%q, %q); want (%q, %q)", c.url, host, path, c.host, c.path)
		}
	}
}

// TestSplitURLWithoutTransportSchemeKeepsItsSlot pins the slot path of the
// shapes that carry no transport scheme.
func TestSplitURLWithoutTransportSchemeKeepsItsSlot(t *testing.T) {
	cases := []struct {
		url, host, path string
	}{
		{"file:///srv/repos/a", "", "srv/repos/a"},
		{"./local/dir", ".", "local/dir"},
		{"plain", "plain", ""},
	}
	for _, c := range cases {
		host, path := splitURL(c.url)
		if host != c.host || path != c.path {
			t.Errorf("splitURL(%q) = (%q, %q); want (%q, %q)", c.url, host, path, c.host, c.path)
		}
	}
}
