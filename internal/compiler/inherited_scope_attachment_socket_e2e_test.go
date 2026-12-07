// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compiler_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	aerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// A subsystem attachment written with an empty type reaches every component the
// subsystem holds, and on each it carries the type of the attachment of the same
// name the component declares. The sockets its dependency block wires are
// measured against that Feature, component by component, exactly as when the
// subsystem attachment names it, and a finding is positioned at the socket in
// the subsystem's block, where the author wrote it.

// otherBackendFeature is core/other-backend declaring the backend socket, so a
// component attaching it may be wired through backend while a component
// attaching the store-only core/shared-backend may not.
const otherBackendFeature = `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: core/other-backend
  version: "1.0.0"
spec:
  interoperability:
    conflictsWith: []
  usesSchema:
    backend:
      selector: "component.aggrega.ai/type=stateful-server"
      inject: [env]
`

// otherBackendRecipe realizes core/other-backend and renders nothing.
const otherBackendRecipe = `apiVersion: aggrega.ai/v1beta1
kind: FeatureRecipe
metadata:
  name: other-backend-compose
  version: 1.0.0
spec:
  capability: compose
  implements: core/other-backend
`

// scopeSocketManifest maps both Features by type.
const scopeSocketManifest = noTypeTypeMappedManifest + `        core/other-backend: other-backend-compose:1.0.0
`

// scopeAttachment is the subsystem attachment shared_backend with the given
// type, carrying the dependency block, indented under a subsystem's key.
func scopeAttachment(scopeType string) string {
	return "      features:\n        shared_backend:\n" + typeLine(scopeType, 10) + indent(sharedBackendUses, 10)
}

// componentAttachment is a component's own shared_backend attachment of the
// given type, with no dependency block, indented under the component's key.
func componentAttachment(featureType string) string {
	return "          features:\n            shared_backend:\n" + typeLine(featureType, 14)
}

// scopeAggregate is an Aggregate whose subsystem grp carries the scope
// attachment of scopeType over api, which attaches core/shared-backend itself,
// and over api2 when api2Type is not empty, which attaches api2Type. db sits in
// a subsystem of its own.
func scopeAggregate(scopeType, api2Type string) string {
	api2 := ""
	if api2Type != "" {
		api2 = "        api2:\n          type: core/api\n" + componentAttachment(api2Type)
	}
	return `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: no-type-app
  version: "1.0.0"
spec:
  subsystems:
    grp:
` + scopeAttachment(scopeType) + `      components:
        api:
          type: core/api
` + componentAttachment("core/shared-backend") + api2 + `    data:
      components:
        db:
          type: core/db
`
}

// scopeRelease places api, api2 when the Aggregate declares it, and db in one
// boundary.
func scopeRelease(withAPI2 bool) string {
	if !withAPI2 {
		return noTypeRelease("")
	}
	return strings.Replace(noTypeRelease(""), "        api: {}\n", "        api: {}\n        api2: {}\n", 1)
}

// moduleAggregate is an Aggregate importing backend-submodule as data.
const moduleAggregate = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: no-type-app
  version: "1.0.0"
spec:
  aggregates:
    data:
      type: backend-submodule
`

// moduleScopeDocument is backend-submodule with its subsystem app carrying the
// scope attachment of scopeType over svc, which attaches core/shared-backend
// itself; the dependency block's target is store, the module's own name for it.
func moduleScopeDocument(scopeType string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: backend-submodule
  version: "1.0.0"
spec:
  subsystems:
    app:
` + strings.Replace(scopeAttachment(scopeType), "target: db", "target: store", 1) + `      components:
        svc:
          type: core/api
` + componentAttachment("core/shared-backend") + `    data:
      components:
        store:
          type: core/db
`
}

// moduleComponentDocument is backend-submodule with svc attaching
// core/shared-backend, with no dependency block of its own.
const moduleComponentDocument = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: backend-submodule
  version: "1.0.0"
spec:
  components:
    svc:
      type: core/api
      features:
        shared_backend:
          type: core/shared-backend
    store:
      type: core/db
`

// moduleRelease routes the module into one boundary, with entry spliced in as
// the routing entry's components block, or none when entry is empty.
func moduleRelease(entry string) string {
	route := "        data: {}\n"
	if entry != "" {
		route = "        data:\n          components:\n" + entry
	}
	return `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: no-type-release
  environment: local
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    cluster:
      directory: ./dist/cluster
      aggregates:
` + route
}

// moduleReleaseEntry is the Release's routed entry for the module's svc,
// configuring shared_backend with the dependency block, its type written when
// typed is true.
func moduleReleaseEntry(typed bool) string {
	body := ""
	if typed {
		body = typeLine("core/shared-backend", 18)
	}
	uses := strings.Replace(sharedBackendUses, "target: db", "target: data.store", 1)
	return "            svc:\n              features:\n                shared_backend:\n" + body + indent(uses, 18)
}

// scopeSocketWorkspace writes one fixture over the shared-backend catalog with
// the overrides written over it.
func scopeSocketWorkspace(t *testing.T, aggregate, release string, overrides map[string]string) pipelinetest.Input {
	t.Helper()
	in := writeNoTypeWorkspace(t, noTypeWorkspace{aggregate, release, scopeSocketManifest, noTypeCatalog})
	in.CatalogPaths = []string{inheritedCatalog(t, overrides)}
	return in
}

// unknownSocketFindings returns the unknown-socket findings a halt carries.
func unknownSocketFindings(t *testing.T, err error) []*resolver.ResolverError {
	t.Helper()
	if !errors.Is(err, resolver.ErrUnknownUsesSocket()) {
		t.Fatalf("want the unknown-socket condition for the backend socket core/shared-backend does not declare; got: %s",
			aerrors.CauseChain(err))
	}
	var findings []*resolver.ResolverError
	for _, violation := range collectResolverErrors(err) {
		if errors.Is(violation, resolver.ErrUnknownUsesSocket()) {
			findings = append(findings, violation)
		}
	}
	return findings
}

// TestAnEmptyTypedScopeAttachmentWiresOnlyItsFeaturesSockets proves the sockets
// a subsystem attachment written with an empty type wires are measured against
// the Feature it carries on each component it reaches, at the subsystem's block:
// in the Aggregate and in a module's own document. Wiring a socket that Feature
// does not declare halts with the unknown-socket condition its typed twin
// raises, once per component whose Feature does not declare it, and wiring one
// it declares builds.
//
// 🔴 PLANTED DEFECT: judge a subsystem attachment by the type it writes alone —
// every empty-type row expecting a halt builds, because an attachment writing
// an empty type names no Feature to read a socket set from.
func TestAnEmptyTypedScopeAttachmentWiresOnlyItsFeaturesSockets(t *testing.T) {
	t.Parallel()

	storeOnly := map[string]string{"features/shared-backend.yaml": storeOnlyFeature}
	rows := []struct {
		name      string
		aggregate string
		release   string
		overrides map[string]string
		// field and file locate the one finding; component is the component its
		// detail names. All three are empty for a row that builds.
		field, file, component string
	}{
		{
			name:      "an Aggregate subsystem/a socket the Feature does not declare",
			aggregate: scopeAggregate("", ""), release: scopeRelease(false), overrides: storeOnly,
			field: ".spec.subsystems.grp.features.shared_backend.uses.backend", file: "aggregate.yaml", component: "api",
		},
		{
			name:      "an Aggregate subsystem/the components carry different Features",
			aggregate: scopeAggregate("", "core/other-backend"), release: scopeRelease(true),
			overrides: map[string]string{
				"features/shared-backend.yaml":       storeOnlyFeature,
				"features/other-backend.yaml":        otherBackendFeature,
				"feature-recipes/other-backend.yaml": otherBackendRecipe,
			},
			field: ".spec.subsystems.grp.features.shared_backend.uses.backend", file: "aggregate.yaml", component: "api",
		},
		{
			name:      "an Aggregate subsystem/a socket the Feature declares",
			aggregate: scopeAggregate("", ""), release: scopeRelease(false),
		},
		{
			name:      "a module's subsystem/a socket the Feature does not declare",
			aggregate: moduleAggregate, release: moduleRelease(""),
			overrides: map[string]string{
				"features/shared-backend.yaml":      storeOnlyFeature,
				"aggregates/backend-submodule.yaml": moduleScopeDocument(""),
			},
			field: ".spec.subsystems.app.features.shared_backend.uses.backend", file: "backend-submodule.yaml", component: "data.svc",
		},
		{
			name:      "a module's subsystem/a socket the Feature declares",
			aggregate: moduleAggregate, release: moduleRelease(""),
			overrides: map[string]string{"aggregates/backend-submodule.yaml": moduleScopeDocument("")},
		},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			in := scopeSocketWorkspace(t, row.aggregate, row.release, row.overrides)
			if row.field == "" {
				pipelinetest.Build(t, in)
				return
			}
			_, err := pipelinetest.BuildE(t, in)
			findings := unknownSocketFindings(t, err)
			if len(findings) != 1 {
				t.Fatalf("the refusal carries %d unknown-socket finding(s); want exactly one: %s",
					len(findings), aerrors.CauseChain(err))
			}
			f := findings[0]
			if f.Field != row.field {
				t.Errorf("the finding is positioned at %q; want the subsystem block's socket %q", f.Field, row.field)
			}
			if got := filepath.Base(f.File); got != row.file {
				t.Errorf("the finding names file %q; want %q, the document the subsystem block is written in", f.File, row.file)
			}
			if want := `component "` + row.component + `", attachment "shared_backend"`; !strings.Contains(f.Message, want) {
				t.Errorf("the finding's detail must name the component whose Feature was read (%q); got %q", want, f.Message)
			}
		})
	}

	// The typed twins: the subsystem attachment naming the Feature is refused by
	// the rule over the subsystem's own block, as before.
	typedTwins := []struct {
		name      string
		aggregate string
		release   string
		overrides map[string]string
		field     string
	}{
		{
			name:      "an Aggregate subsystem naming the type",
			aggregate: scopeAggregate("core/shared-backend", ""), release: scopeRelease(false), overrides: storeOnly,
			field: ".spec.subsystems.grp.features.shared_backend",
		},
		{
			name:      "a module's subsystem naming the type",
			aggregate: moduleAggregate, release: moduleRelease(""),
			overrides: map[string]string{
				"features/shared-backend.yaml":      storeOnlyFeature,
				"aggregates/backend-submodule.yaml": moduleScopeDocument("core/shared-backend"),
			},
			field: ".spec.subsystems.app.features.shared_backend",
		},
	}
	for _, twin := range typedTwins {
		t.Run(twin.name+"/a socket the Feature does not declare", func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, scopeSocketWorkspace(t, twin.aggregate, twin.release, twin.overrides))
			findings := unknownSocketFindings(t, err)
			if len(findings) != 1 {
				t.Fatalf("the refusal carries %d unknown-socket finding(s); want exactly one: %s",
					len(findings), aerrors.CauseChain(err))
			}
			if !strings.HasPrefix(findings[0].Field, twin.field) {
				t.Errorf("the finding is positioned at %q; want the subsystem block %q", findings[0].Field, twin.field)
			}
		})
	}
}

// TestAModuleComponentsReleaseEntryInheritingItsTypeWiresOnlyItsFeaturesSockets
// proves a Release entry configuring an attachment a module's component declares
// and leaving its type out has its dependency block measured against the
// Feature the attachment carries, exactly as for a component the Aggregate
// declares, and exactly as when the entry names the type.
//
// 🔴 PLANTED DEFECT: record no inheriting Release entry for a component a module
// contributed — the inheriting row builds, because no other surface measures
// the entry against the Feature it inherits.
func TestAModuleComponentsReleaseEntryInheritingItsTypeWiresOnlyItsFeaturesSockets(t *testing.T) {
	t.Parallel()

	overrides := map[string]string{
		"features/shared-backend.yaml":      storeOnlyFeature,
		"aggregates/backend-submodule.yaml": moduleComponentDocument,
	}
	for _, entry := range inheritedEntries {
		t.Run(entry.name+"/a socket the Feature does not declare", func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, scopeSocketWorkspace(t,
				moduleAggregate, moduleRelease(moduleReleaseEntry(entry.typed)), overrides))
			findings := unknownSocketFindings(t, err)
			if len(findings) != 1 {
				t.Fatalf("the refusal carries %d unknown-socket finding(s); want exactly one: %s",
					len(findings), aerrors.CauseChain(err))
			}
			if got := filepath.Base(findings[0].File); got != "release.yaml" {
				t.Errorf("the finding names file %q; want the Release, where the entry is written", findings[0].File)
			}
			if !strings.HasPrefix(findings[0].Field, ".spec.boundaries.cluster") {
				t.Errorf("the finding is positioned at %q; want a key inside the Release's boundary cluster", findings[0].Field)
			}
		})
	}
	t.Run("the Release entry inherits the type/a socket the Feature declares", func(t *testing.T) {
		t.Parallel()
		pipelinetest.Build(t, scopeSocketWorkspace(t, moduleAggregate, moduleRelease(moduleReleaseEntry(false)),
			map[string]string{"aggregates/backend-submodule.yaml": moduleComponentDocument}))
	})
}
