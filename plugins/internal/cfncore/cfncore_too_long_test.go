// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cfncore

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
)

// TestOutputLogicalIDOverTheVendorLimitIsRefusedNamingTheEntry pins that a stack
// Output name the derivation builds over CloudFormation's length limit halts
// naming the component and the entry, and that a name exactly at the limit
// assembles. Both Output sources an author writes are driven: the provides
// projection every database, queue and topic Recipe reaches, and an explicit
// Outputs block.
func TestOutputLogicalIDOverTheVendorLimitIsRefusedNamingTheEntry(t *testing.T) {
	t.Parallel()
	const entry = "host"
	// The derived name is the component, a two-character join and the entry, all
	// alphanumeric here so each is carried as written.
	atLimit := strings.Repeat("a", MaxOutputLogicalIDLength-len(entry)-2)
	if got := len(OutputLogicalID(atLimit, entry)); got != MaxOutputLogicalIDLength {
		t.Fatalf("fixture drift: the at-limit name is %d characters, want %d", got, MaxOutputLogicalIDLength)
	}
	overLimit := atLimit + "a"

	for _, tc := range []struct {
		name    string
		section string
		body    string
	}{
		{"provides", sectionProvides, "provides:\n  " + entry + ": value\n"},
		{"explicit outputs", sectionExplicitOutputs, "Outputs:\n  " + entry + ":\n    Value: value\n"},
	} {
		fragment := func(component string) ([]byte, error) {
			return AssembleStack([]NodeFragment{{NodeID: component, Files: [][]byte{
				[]byte("Resources:\n  Topic:\n    Type: AWS::SNS::Topic\n" + tc.body),
			}}})
		}
		t.Run(tc.name+" at the limit", func(t *testing.T) {
			t.Parallel()
			if _, err := fragment(atLimit); err != nil {
				t.Fatalf("a name exactly at the limit was refused: %v", err)
			}
		})
		t.Run(tc.name+" over the limit", func(t *testing.T) {
			t.Parallel()
			_, err := fragment(overLimit)
			if err == nil {
				t.Fatal("a name one character over the limit assembled; CloudFormation rejects it at deploy")
			}
			if !errors.Is(err, plugincondition.ErrPluginOutputNameTooLong()) {
				t.Fatalf("the halt does not carry the output-name-too-long condition: %v", err)
			}
			for _, want := range []string{`component "` + overLimit + `"`, `entry "` + entry + `"`, tc.section} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the halt does not name %q: %v", want, err)
				}
			}
		})
	}
}
