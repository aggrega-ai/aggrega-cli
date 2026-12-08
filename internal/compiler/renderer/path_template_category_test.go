// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// The proofs in this file hold every refusal of a path template to the category
// of the document the template is written in.
//
// A `directory:` or `subDirectory:` template is written in the Release, on a
// boundary or on a component entry inside one, and nowhere else. The category is
// what sends an author to the document holding the fix, so a refusal of such a
// template is the operator's to correct and reads [OPS_ERROR], whichever rule or
// evaluation caught it. A refusal filed as a catalog fault would send the reader
// looking through a Recipe that is not at fault.
//
// Each row also asserts the identity it plants, so a row known to reach the rule
// it names is what the category is read off: a row reaching some other halt
// would be asserting that halt's category instead.

// requireFiledUnderTheRelease asserts the halt and every finding it carries are
// filed under the operator's category, read through the diagnostic's own
// accessor. The head is asserted as well as each finding because the head is
// the line a reader meets first, and a halt joining several findings opens with
// an envelope of its own.
func requireFiledUnderTheRelease(t *testing.T, halt error) {
	t.Helper()
	var head *cerrors.CompilerError
	if !errors.As(halt, &head) {
		t.Fatalf("the halt is not a categorised diagnostic: %v", halt)
	}
	if head.Category() != cerrors.OpsError {
		t.Errorf("the halt opens as %s; want %s, the category of the Release the template is written in: %v",
			head.Category(), cerrors.OpsError, halt)
	}
	for _, finding := range haltLeaves(halt) {
		var diag *cerrors.CompilerError
		if !errors.As(finding, &diag) {
			t.Fatalf("a finding is not a categorised diagnostic: %v", finding)
		}
		if diag.Category() != cerrors.OpsError {
			t.Errorf("a finding is filed as %s; want %s, the category of the Release the template is "+
				"written in: %v", diag.Category(), cerrors.OpsError, finding)
		}
	}
}

// TestAPathTemplateRuleHaltIsFiledUnderTheRelease drives each rule declared over
// the path templates a Release writes through the production invocation site,
// one planted fault per row, and asserts the category the halt is printed under.
func TestAPathTemplateRuleHaltIsFiledUnderTheRelease(t *testing.T) {
	t.Parallel()

	none := types.OrderedMap[types.BoundaryComponent]{}
	onEntry := func(text string) func(t *testing.T) error {
		return func(t *testing.T) error {
			return componentPathTemplateHalt(t, scopedComponentRelease(
				"regions/{{ .boundary_name }}", "{{ .capability }}", componentEntries("api", text), none))
		}
	}
	onScope := func(directory, subDirectory string) func(t *testing.T) error {
		return func(t *testing.T) error { return declaredPathTemplateHalt(t, directory, subDirectory) }
	}

	for _, tc := range []struct {
		name string
		halt func(t *testing.T) error
		// want is every identity the row plants, so the row is known to reach the
		// rules it names before the category is read.
		want []error
	}{
		{
			name: "BoundaryPathTemplateReadsOnlyAdmittedFields: a variable the context does not define",
			halt: onScope("{{ .region }}", "{{ .capability }}"),
			want: []error{ErrPathTemplateInvalidField()},
		},
		{
			name: "BoundaryPathTemplateReadsOnlyAdmittedFields: the component's own id in directory",
			halt: onScope("{{ .component_id }}", "{{ .capability }}"),
			want: []error{ErrPathTemplateInvalidField()},
		},
		{
			name: "BoundaryComponentPathTemplateReadsOnlyAdmittedFields: a variable the context does not define",
			halt: onEntry("{{ .region }}"),
			want: []error{ErrPathTemplateInvalidField()},
		},
		{
			name: "BoundaryPathTemplateReadsOnlyDefinedKeys: a mistyped key beneath an offered variable",
			halt: onScope("{{ .manifest.recipe_nmae }}", "{{ .capability }}"),
			want: []error{ErrTemplateUnknownRoot()},
		},
		{
			name: "BoundaryComponentPathTemplateReadsOnlyDefinedKeys: a mistyped key beneath an offered variable",
			halt: onEntry("{{ .manifest.recipe_nmae }}"),
			want: []error{ErrTemplateUnknownRoot()},
		},
		{
			// Several findings are joined under an envelope, which is a frame of its
			// own: its category is asserted beside each finding's.
			name: "findings of every rule joined into one halt",
			halt: func(t *testing.T) error {
				return componentPathTemplateHalt(t, scopedComponentRelease(
					"{{ .region }}", "{{ .manifest.recipe_nmae }}",
					componentEntries("api", "{{ .region }}", "worker", "{{ .manifest.recipe_nmae }}"), none))
			},
			want: []error{ErrPathTemplateInvalidField(), ErrTemplateUnknownRoot()},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			halt := tc.halt(t)
			if halt == nil {
				t.Fatalf("the rules admitted a path template carrying a planted %v", tc.want)
			}
			for _, want := range tc.want {
				if !errors.Is(halt, want) {
					t.Fatalf("the halt does not carry %v, so it is not the halt this row reads the category "+
						"of: %v", want, halt)
				}
			}
			requireFiledUnderTheRelease(t, halt)
		})
	}
}

// TestAPathTemplateRefusedAtEvaluationIsFiledUnderTheRelease holds the refusal
// the evaluation makes to the category the declared rules report, for each of
// the two identities it raises. The evaluation reaches what the rules do not —
// a render holding no Release document for their axes to walk — so the two are
// one decision only if they agree on the category as well as on the identity.
func TestAPathTemplateRefusedAtEvaluationIsFiledUnderTheRelease(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		field string
		text  string
		want  error
	}{
		{
			name:  "a variable the context does not define",
			field: pathTemplateDirectoryField,
			text:  "{{ .region }}",
			want:  ErrPathTemplateInvalidField(),
		},
		{
			name:  "a mistyped key beneath an offered variable, in directory",
			field: pathTemplateDirectoryField,
			text:  "{{ .manifest.recipe_nmae }}",
			want:  ErrTemplateUnknownRoot(),
		},
		{
			name:  "a mistyped key beneath an offered variable, in subDirectory",
			field: pathTemplateSubDirectoryField,
			text:  "{{ .manifest.recipe_nmae }}",
			want:  ErrTemplateUnknownRoot(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := EvalPathTemplate("t", tc.field, pathTemplateScopePath, tc.text,
				PathTemplateContext{Manifest: PathTemplateManifest{RecipeName: "web"}})
			if err == nil {
				t.Fatalf("the evaluation admitted a path template carrying a planted %v", tc.want)
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("the evaluation does not report %v, so it is not the refusal this row reads the "+
					"category of: %v", tc.want, err)
			}
			requireFiledUnderTheRelease(t, err)
		})
	}
}
