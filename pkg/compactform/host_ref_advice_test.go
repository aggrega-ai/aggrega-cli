// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compactform

import (
	"strings"
	"testing"
)

// TestHostInLibraryRef_RemedyIsAtTheRaiseSite proves the cross-document
// reference carrying a registry host tells the author to reference the library
// by identity where it is raised, and that the registered sentence states only
// the condition.
func TestHostInLibraryRef_RemedyIsAtTheRaiseSite(t *testing.T) {
	t.Parallel()
	const remedy = "reference the library by identity"
	if sentence := ErrHostInLibraryRef().Error(); strings.Contains(sentence, remedy) {
		t.Errorf("the registered sentence %q still carries the remedy", sentence)
	}
	consumer := parseConsumer(t, "$ref: \"oci://hub.aggrega.ai/DbSizing:1.0.0#/schemas/Storage\"\nproperties: {}\n")
	_, err := Compile(consumer, WithSchemaLibraries(ociLibFixture(t)), WithConsumerFile("test/consumer.yaml"))
	if err == nil || !strings.Contains(err.Error(), remedy) {
		t.Errorf("raise = %v; want it to carry %q", err, remedy)
	}
}
