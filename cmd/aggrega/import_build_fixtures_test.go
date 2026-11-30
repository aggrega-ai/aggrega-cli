// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

// The fixture locations and importer names the cloud import cases share with
// their surface cases, which run in every mode.

import (
	"path/filepath"
	"runtime"
	"testing"
)

// terraformFixtures is where the committed configurations the cases import sit.
const terraformFixtures = "../../internal/importops/testdata/terraform"

// terraformFixtureDir is the absolute directory of the committed
// configurations, taken from where this file sits so that it holds after a
// case changes its working directory.
func terraformFixtureDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the committed configurations")
	}
	return filepath.Join(filepath.Dir(file), filepath.FromSlash(terraformFixtures))
}

// terraformImporterURI is the core importer the cases carry.
const terraformImporterURI = "importer/terraform"

// armBuildBackFixture is the committed template the case imports: a storage
// account and an Event Hubs namespace the catalog maps, a virtual network the
// operator owns, and a static web app no row maps.
const armBuildBackFixture = "../../internal/importops/testdata/arm/build-back"

// armImporterURI is the core importer the case carries.
const armImporterURI = "importer/arm"

// cfnBuildBackFixture is the committed template the cases import: a PostgreSQL
// instance the catalog maps, reading two exported values, a log group the
// operator owns, and an MSK cluster no row maps.
const cfnBuildBackFixture = "../../internal/importops/testdata/cloudformation/build-back"

// cfnImporterURI is the core importer the cases carry.
const cfnImporterURI = "importer/cloudformation"
