// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cfncore

import (
	"reflect"
	"strings"
	"testing"
)

const sourcedDirTemplate = "Resources:\n  Topic:\n    Type: AWS::SNS::Topic\n"

const sourcedDirReadme = "# Topic\n\nThis directory holds the topic template.\n"

// TestAssembleHaltsOnAVendoredNonTemplateFile pins what the assemble step does with
// the files of a node: it reads every one as a fragment and has no way to tell a
// directory source's vendored README from a template, so a prose file reaches the
// merge and halts it, naming the node. The sourced declaration path skips the same
// file, because it is told whether the source is a directory.
func TestAssembleHaltsOnAVendoredNonTemplateFile(t *testing.T) {
	files := [][]byte{[]byte(sourcedDirTemplate), []byte(sourcedDirReadme)}
	paths := []string{"template.yaml", "README.md"}

	_, err := AssembleStack([]NodeFragment{{NodeID: "queue", Files: files, Paths: paths}})
	if err == nil {
		t.Fatal("AssembleStack accepted a README beside the template; the halt this test pins is gone")
	}
	if want := `fragment from node "queue" is not a mapping`; !strings.Contains(err.Error(), want) {
		t.Fatalf("AssembleStack error = %v, want it to contain %q", err, want)
	}

	if _, _, err := DeclaredNames("queue", files); err == nil {
		t.Fatal("DeclaredNames accepted a README among the fragments")
	}

	rs, _, err := DeclaredNamesSourced("queue", []SourcedFile{
		{Path: paths[0], Content: files[0]},
		{Path: paths[1], Content: files[1]},
	}, true)
	if err != nil {
		t.Fatalf("DeclaredNamesSourced over a directory source: %v", err)
	}
	if !reflect.DeepEqual(rs, []string{"Topic"}) {
		t.Fatalf("DeclaredNamesSourced resources = %v, want [Topic]", rs)
	}
}

// TestAssembleStillRefusesAScalarTemplate asserts a template-named file that
// decodes to a scalar halts the assemble, the same as any non-mapping fragment.
func TestAssembleStillRefusesAScalarTemplate(t *testing.T) {
	_, err := AssembleStack([]NodeFragment{{NodeID: "queue", Files: [][]byte{[]byte("just a sentence\n")}, Paths: []string{"template.yaml"}}})
	if err == nil {
		t.Fatal("AssembleStack accepted a scalar template")
	}
	if want := `fragment from node "queue" is not a mapping`; !strings.Contains(err.Error(), want) {
		t.Fatalf("AssembleStack error = %v, want it to contain %q", err, want)
	}
}
