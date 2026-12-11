// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build integration

package main

// End-to-end proof, through the real command tree, that an import naming a
// credential slot its drafted Component requires and nothing in the drafts
// attaches says so: the template writes no administrator password, so the
// import warns of the slot, exits 1 owing the feature type to attach there, and
// writes an answers file listing that key, beside the database name the
// template does not give, both unanswered.

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/embeddedentities"
	"github.com/aggrega-ai/aggrega-cli/internal/importops"
	"github.com/aggrega-ai/aggrega-cli/internal/importops/importopstest"
)

// requiredSlotFixture is the committed template the case imports.
const requiredSlotFixture = "../../internal/importops/testdata/arm/required-slot"

// TestImportNamesTheRequiredSlotItLeavesUnattached imports a MySQL flexible
// server written with no administrator password: the standard error stream
// holds the warning naming the instance and its root_password slot, and the
// answers file lists the Release's features.root_password.type, empty, among
// exactly what the drafts owe.
func TestImportNamesTheRequiredSlotItLeavesUnattached(t *testing.T) {
	embeddedentities.Require(t)
	withCLIRegistrations(t, nil)
	importopstest.CarryImporters(t, armImporterURI)
	isolateFromThisMachine(t)
	hub := siblingCatalogRootForExamples(t)
	fixture, err := filepath.Abs(requiredSlotFixture)
	if err != nil {
		t.Fatal(err)
	}
	root := armBuildWorkspace(t, hub)
	source := armTemplateSource(t, fixture)
	code, stdout, commentary, process := runImportAtTheRoot(t, root, source)
	if code != 1 {
		t.Fatalf("the import exited %d, want 1:\n%s\n%s\n%s", code, stdout, commentary, process)
	}
	const want = "warn: the instance mysql-main of core/datastore/mysql requires an attachment at the slot " +
		"root_password, and the drafts attach none there, so the build halts on the unfilled slot: the Release " +
		"leaves features.root_password.type for its answers file, to be answered with the feature type attached " +
		"there and mapped in the Manifest"
	if !strings.Contains(commentary, want) {
		t.Errorf("the import's commentary does not hold the warning\n%s\n%s", want, commentary)
	}
	body, err := os.ReadFile(filepath.Join(source, importops.AnswersFileName))
	if err != nil {
		t.Fatalf("read the answers file the import wrote: %v", err)
	}
	var listed map[string]map[string]string
	if err := yaml.Unmarshal(body, &listed); err != nil {
		t.Fatalf("the answers file does not read as drafted files of key paths: %v\n%s", err, body)
	}
	wantListed := map[string]map[string]string{
		"aggregate.yaml": {"spec.components.mysql-main.values.database": ""},
		"release.yaml":   {"spec.components.mysql-main.features.root_password.type": ""}}
	if !reflect.DeepEqual(listed, wantListed) {
		t.Errorf("the answers file lists %v, want exactly %v", listed, wantListed)
	}
}
