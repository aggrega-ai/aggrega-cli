// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package propgen

import "pgregory.net/rapid"

// Placement is one producer's placement of one file at one path of a dispatch
// group's assembled output.
type Placement struct {
	// Path is the group-relative path the file lands at.
	Path string
	// Producer is the authoring-level name of whatever placed the file.
	Producer string
	// Format is the file's format label, which may be empty.
	Format string
	// Content is the file's bytes.
	Content []byte
}

// placementPaths is the small set of paths Placements draws from, so several
// placements share one. It holds the empty path, a path separator, a pointer
// escape, a dot, a nested path and non-ASCII names.
var placementPaths = []string{"", "/", "~", ".", "a.yaml", "b.json", "dir/a.yaml", "é/日.tf"}

// placementProducers is the small set of producer names Placements draws from.
var placementProducers = []string{"", "component api", "component db", "component api boundary block", "feature é", "日"}

// placementFormats is the small set of format labels Placements draws from.
var placementFormats = []string{"", "yaml", "json"}

// Placements draws one to twelve placements over a small set of paths,
// producers and formats, so paths are shared and two placements often agree in
// producer and format as well. Two placements equal in path, producer and
// format carry the same content: the first one drawn for that triple fixes it,
// and the later ones repeat it. Contents come from Key, so they may be empty.
func Placements() *rapid.Generator[[]Placement] {
	return rapid.Custom(func(t *rapid.T) []Placement {
		n := rapid.IntRange(1, 12).Draw(t, "count")
		type triple struct{ path, producer, format string }
		fixed := map[triple][]byte{}
		out := make([]Placement, 0, n)
		for i := 0; i < n; i++ {
			p := Placement{
				Path:     rapid.SampledFrom(placementPaths).Draw(t, "path"),
				Producer: rapid.SampledFrom(placementProducers).Draw(t, "producer"),
				Format:   rapid.SampledFrom(placementFormats).Draw(t, "format"),
				Content:  []byte(Key().Draw(t, "content")),
			}
			k := triple{p.Path, p.Producer, p.Format}
			if prior, ok := fixed[k]; ok {
				p.Content = prior
			} else {
				fixed[k] = p.Content
			}
			out = append(out, p)
		}
		return out
	})
}
