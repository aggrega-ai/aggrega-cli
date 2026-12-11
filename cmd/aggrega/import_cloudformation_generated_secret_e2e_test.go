// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build integration

package main

// End-to-end proof, through the real command tree, that a CloudFormation
// template whose RDS instance the service generates the master password for
// imports into drafts that build: whether the template asks RDS to manage the
// password or writes one as a parameter, the instance's credential slot takes
// core/generated-secret in the Aggregate, the Manifest maps that type to the
// FeatureRecipe realizing it, and `aggrega pull`, `aggrega validate` and
// `aggrega build` pass over the drafts, none of which is edited.

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/embeddedentities"
	"github.com/aggrega-ai/aggrega-cli/internal/importops/importopstest"
)

// cfnGeneratedSecretFixtures is where the committed templates the cases import
// sit.
const cfnGeneratedSecretFixtures = "../../internal/importops/testdata/cloudformation/generated-secret"

// TestCloudFormationImportAttachesTheGeneratedSecretAndBuilds imports each
// template naming no target: the Aggregate attaches core/generated-secret at
// the instance's root_password slot, the Manifest maps it to
// cloudformation/generated-secret, and the drafts build, the stack template
// holding the instance with ManageMasterUserPassword set by its Recipe.
func TestCloudFormationImportAttachesTheGeneratedSecretAndBuilds(t *testing.T) {
	embeddedentities.Require(t)
	withCLIRegistrations(t, nil)
	importopstest.CarryImporters(t, cfnImporterURI)
	isolateFromThisMachine(t)
	hub := siblingCatalogRootForExamples(t)
	for _, name := range []string{"managed", "parameter"} {
		t.Run(name, func(t *testing.T) {
			fixture, err := filepath.Abs(filepath.Join(cfnGeneratedSecretFixtures, name))
			if err != nil {
				t.Fatal(err)
			}
			root := cfnBuildBack(t, hub, armTemplateSource(t, fixture))
			aggregate := string(mustReadFile(t, filepath.Join(root, "aggregate.yaml")))
			if !strings.Contains(aggregate, "features:\n        root_password:\n          type: core/generated-secret\n") {
				t.Errorf("the Aggregate does not attach core/generated-secret at root_password:\n%s", aggregate)
			}
			manifest := string(mustReadFile(t, filepath.Join(root, "manifest.yaml")))
			if !strings.Contains(manifest, "    core/generated-secret: cloudformation/generated-secret\n") {
				t.Errorf("the Manifest does not map core/generated-secret:\n%s", manifest)
			}
			stack := string(mustReadFile(t, filepath.Join(root, "dist/cloudformation/cloudformation-stack.json")))
			if !strings.Contains(stack, `"ManageMasterUserPassword": true`) {
				t.Errorf("the stack template does not have RDS manage the master password:\n%s", stack)
			}
		})
	}
}
