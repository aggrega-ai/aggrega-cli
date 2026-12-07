// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

import (
	"fmt"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/authoredshape"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"go.yaml.in/yaml/v3"
)

// ErrWorkloadEntryNotScalar fires when a WorkloadLibrary workload entry's
// YAML value is not a scalar (e.g., the author wrote a mapping or
// sequence instead of a string body). The envelope JSON Schema
// refuses the same shape when a document is validated; this refusal is the
// typed decoder's own guard for a decode reached without the envelope (a
// test, an embedded caller), so callers can errors.Is against the failure
// without parsing the formatted error text. A test holds the two layers to
// the same fixture.
func ErrWorkloadEntryNotScalar() error { return errWorkloadEntryNotScalar }

var errWorkloadEntryNotScalar = cerrors.Register("workload-entry-not-scalar", cerrors.Meta{
	ShortCode: "E0199",
	Message:   "workloadlibrary: entry body must be a string scalar",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

//go:generate go run ../../internal/tools/typegen workloadlibrary_gen.go

// WorkloadLibrary's struct declarations (WorkloadLibrary, WorkloadLibraryMetadata,
// WorkloadLibrarySpec) are generated into workloadlibrary_gen.go from the
// published workloadlibrary-v1beta1 schema; their godoc is the schema's
// descriptions. This hand-written companion holds the WorkloadEntry type the
// generated spec references — its custom UnmarshalYAML/MarshalYAML captures the
// Workload-template fragment body verbatim — plus the ErrWorkloadEntryNotScalar
// sentinel above.

// WorkloadEntry is one named workload in the library's workloads map. Body
// is the Go template fragment captured verbatim at WorkloadLibrary load.
// The compiler does not parse the fragment at entity load; the template
// parser runs at Recipe consumption time when the entry is imported via
// `workload: { $import: ... }`. Storing the fragment verbatim preserves
// authoring fidelity for re-emission and lets the consumption-side parser
// handle template-content semantics including any cross-library `$import:`
// references inside the body.
type WorkloadEntry struct {
	Body string `json:"-" yaml:"-"`
}

// UnmarshalYAML captures the entry's YAML scalar value into Body. The
// envelope schema constrains the value to a string at JSON Schema
// validation time; the Go-side unmarshal accepts any scalar shape and
// stores the rendered Value (yaml.v3 produces the raw scalar text).
// Non-scalar nodes (mapping / sequence) produce an error.
func (e *WorkloadEntry) UnmarshalYAML(value *yaml.Node) error {
	if value == nil {
		return nil
	}
	if value.Kind != yaml.ScalarNode {
		return fmt.Errorf("%w: line %d: %s", ErrWorkloadEntryNotScalar(), value.Line,
			authoredshape.WrittenWhereExpected(authoredshape.OfYAMLNode(value), authoredshape.Text.Phrase()))
	}
	e.Body = value.Value
	return nil
}

// MarshalYAML emits Body as a YAML literal-style scalar (`|`) so multi-
// line template fragments preserve newlines and indentation through
// round-trip. Single-line bodies fall back to yaml.v3's default scalar
// emission (plain or double-quoted depending on content); literal style
// is reserved for multi-line bodies because literal style on a single-
// line scalar produces a leading `|` that visually misleads.
func (e WorkloadEntry) MarshalYAML() (any, error) {
	if e.Body == "" {
		return nil, nil
	}
	node := &yaml.Node{
		Kind:  yaml.ScalarNode,
		Value: e.Body,
	}
	if strings.ContainsRune(e.Body, '\n') {
		node.Style = yaml.LiteralStyle
	}
	return node, nil
}
