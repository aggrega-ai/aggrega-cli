// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package documentview

import (
	"fmt"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// authoredKeys returns the keys an authored map writes, in author order, and
// nil for a map the document does not write. It is the one reader of a map's
// keys for every fact presenting them, so two facts over two blocks read their
// keys the same way.
//
// The keys are those the map's decode read: a key the document writes itself,
// and nothing a YAML merge key names, since an ordered map reads a mapping's own
// keys.
func authoredKeys[V any](m *types.OrderedMap[V]) []string {
	if m.Len() == 0 {
		return nil
	}
	return m.Keys()
}

// refuseOtherPath refuses an accessor call naming a document a presentation was
// not built for, naming the presentation and the accessor, because answering
// would hand back one document's fact under another document's name.
func refuseOtherPath(presentation, accessor, document, path string) {
	if document == path {
		return
	}
	panic(fmt.Sprintf(
		"%s.%s asked about document %q while presenting %q: "+
			"a view presents one document, so present the document being asked about",
		presentation, accessor, document, path))
}

// refuseUnpresented refuses an accessor call for a fact a presentation does not
// carry, naming the presentation, the accessor and what the presentation does
// carry, so a rule invoked on the wrong presentation fails at the read rather
// than reading an empty answer it cannot tell from a document that declares
// nothing.
func refuseUnpresented(presentation, accessor, carries string) {
	panic(fmt.Sprintf(
		"%s.%s is not presented: this presentation carries %s alone",
		presentation, accessor, carries))
}
