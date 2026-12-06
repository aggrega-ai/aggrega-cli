// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compiler_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	aerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// An attachment's type is what the Feature it attaches is read from, so an
// attachment whose type is still empty once the Release's entry has merged onto
// the Aggregate's is refused by name on every route an attachment is written
// by, whatever the Manifest maps. A Manifest mapping the attachment's name to a
// FeatureRecipe chooses a realization; it does not supply the Feature, so it
// must not let the attachment through.
//
// The routes are the ones an attachment is written by: a component's own block,
// a subsystem, a Release entry on one boundary component, a Release boundary,
// and a component's connection. Each fixture is written twice, typed and with
// the type left empty, and the typed twin must build: it is what shows that the
// empty type is the fixture's one fault.

// noTypeCatalog holds core/api, core/db, the pure-wiring Feature
// core/shared-backend and its FeatureRecipe shared-backend-compose.
const noTypeCatalog = "testdata/boundary-component-feature-uses/catalog/base"

// noTypeConnectionCatalog holds conn/gateway, conn/model, the Feature
// feature.conn/token and its FeatureRecipe conn-token-compose.
const noTypeConnectionCatalog = "testdata/connection-attachment/catalog/base"

// noTypeNameMappedManifest maps the attachment's name as well as its type, so
// a recipe resolves for the attachment whether or not it names its Feature.
const noTypeNameMappedManifest = `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: no-type-manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        core/api: api-recipe:1.0.0
        core/db: db-recipe:1.0.0
    features:
      type:
        core/shared-backend: shared-backend-compose:1.0.0
      name:
        shared_backend: shared-backend-compose:1.0.0
`

// noTypeTypeMappedManifest maps the Feature by its type alone, so an
// attachment resolves only through the type it carries once merged.
const noTypeTypeMappedManifest = `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: no-type-manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        core/api: api-recipe:1.0.0
        core/db: db-recipe:1.0.0
    features:
      type:
        core/shared-backend: shared-backend-compose:1.0.0
`

// sharedBackendUses is the attachment's uses block, indented by the caller.
const sharedBackendUses = `uses:
  backend:
    primary:
      target: db
      inject:
        env:
          - in: DB_HOST
            from: host
`

// indent prefixes every line of block with n spaces.
func indent(block string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
	for i, line := range lines {
		lines[i] = pad + line
	}
	return strings.Join(lines, "\n") + "\n"
}

// typeLine writes an attachment's type line at the given indent.
func typeLine(featureType string, n int) string {
	return indent(`type: "`+featureType+`"`, n)
}

// noTypeAggregate is an Aggregate declaring api and db, with body spliced in
// under api.
func noTypeAggregate(apiBody string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: no-type-app
  version: "1.0.0"
spec:
  components:
    api:
      type: core/api
` + apiBody + `    db:
      type: core/db
`
}

// noTypeRelease is a Release placing api and db in one boundary, with body
// spliced in under api's entry, or "{}" when body is empty.
func noTypeRelease(apiBody string) string {
	api := "        api: {}\n"
	if apiBody != "" {
		api = "        api:\n" + apiBody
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
      components:
` + api + `        db: {}
`
}

// noTypeWorkspace is the three documents of one fixture.
type noTypeWorkspace struct {
	aggregate, release, manifest string
	catalog                      string
}

// noTypeRoute writes one route's fixture with the attachment's type set to
// featureType.
type noTypeRoute func(featureType string) noTypeWorkspace

func componentOwnRoute(featureType string) noTypeWorkspace {
	attachment := "      features:\n        shared_backend:\n" + typeLine(featureType, 10) + indent(sharedBackendUses, 10)
	return noTypeWorkspace{noTypeAggregate(attachment), noTypeRelease(""), noTypeNameMappedManifest, noTypeCatalog}
}

func subsystemRoute(featureType string) noTypeWorkspace {
	agg := `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: no-type-app
  version: "1.0.0"
spec:
  subsystems:
    grp:
      features:
        shared_backend:
` + typeLine(featureType, 10) + indent(sharedBackendUses, 10) + `      components:
        api:
          type: core/api
    data:
      components:
        db:
          type: core/db
`
	return noTypeWorkspace{agg, noTypeRelease(""), noTypeNameMappedManifest, noTypeCatalog}
}

func releaseComponentRoute(featureType string) noTypeWorkspace {
	attachment := "          features:\n            shared_backend:\n" + typeLine(featureType, 14) + indent(sharedBackendUses, 14)
	return noTypeWorkspace{noTypeAggregate(""), noTypeRelease(attachment), noTypeNameMappedManifest, noTypeCatalog}
}

func releaseBoundaryRoute(featureType string) noTypeWorkspace {
	rel := `apiVersion: aggrega.ai/v1beta1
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
      boundaries:
        tier:
          directory: "{{ .parent_boundary.directory }}"
          features:
            shared_backend:
` + typeLine(featureType, 14) + indent(sharedBackendUses, 14) + `          components:
            api: {}
        data:
          directory: "{{ .parent_boundary.directory }}"
          components:
            db: {}
`
	return noTypeWorkspace{noTypeAggregate(""), rel, noTypeNameMappedManifest, noTypeCatalog}
}

func connectionRoute(featureType string) noTypeWorkspace {
	agg := `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: no-type-app
  version: "1.0.0"
spec:
  components:
    gateway:
      type: conn/gateway
      values:
        region: eu
      uses:
        models:
          gpt:
            target: model
            features:
              credential:
` + typeLine(featureType, 16) + `                values:
                  key: gpt-key
    model:
      type: conn/model
`
	rel := `apiVersion: aggrega.ai/v1beta1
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
      components:
        gateway: {}
        model: {}
`
	man := `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: no-type-manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        conn/gateway: conn-gateway-recipe:1.0.0
        conn/model: conn-model-recipe:1.0.0
    features:
      type:
        feature.conn/token: conn-token-compose:1.0.0
      name:
        gpt.credential: conn-token-compose:1.0.0
`
	return noTypeWorkspace{agg, rel, man, noTypeConnectionCatalog}
}

// writeNoTypeWorkspace lays the fixture's documents out beside each other and
// returns the build input naming them.
func writeNoTypeWorkspace(t *testing.T, ws noTypeWorkspace) pipelinetest.Input {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"aggregate.yaml": ws.aggregate,
		"release.yaml":   ws.release,
		"manifest.yaml":  ws.manifest,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	catalogDir, err := filepath.Abs(ws.catalog)
	if err != nil {
		t.Fatalf("resolve the fixture catalog: %v", err)
	}
	return pipelinetest.Input{ReleasePath: filepath.Join(dir, "release.yaml"), CatalogPaths: []string{catalogDir}}
}

// TestAnAttachmentWithNoTypeHaltsWhateverTheManifestMaps proves, on every
// route an attachment is written by, that an attachment left with no type halts
// the build with the no-recipe-resolved condition naming the attachment, even
// though the Manifest maps the attachment's name to a FeatureRecipe that is in
// the catalog. The typed twin of every fixture builds.
//
// 🔴 PLANTED DEFECT: in resolveFeatureRecipeForVerify
// (pkg/catalog/manifest_lookup.go), consult the Manifest's mapping before
// asking whether the attachment names a type: every "empty type" row builds,
// because the name mapping resolves a recipe for an attachment that names no
// Feature.
func TestAnAttachmentWithNoTypeHaltsWhateverTheManifestMaps(t *testing.T) {
	t.Parallel()

	routes := []struct {
		name       string
		fixture    noTypeRoute
		attachment string
		typed      string
	}{
		{"a component's own attachment", componentOwnRoute, "shared_backend", "core/shared-backend"},
		{"a subsystem attachment", subsystemRoute, "shared_backend", "core/shared-backend"},
		{"a Release attachment on a boundary component", releaseComponentRoute, "shared_backend", "core/shared-backend"},
		{"a Release attachment on a whole boundary", releaseBoundaryRoute, "shared_backend", "core/shared-backend"},
		{"an attachment on a connection", connectionRoute, "gpt.credential", "feature.conn/token"},
	}
	for _, route := range routes {
		route := route
		t.Run(route.name+"/empty type", func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, writeNoTypeWorkspace(t, route.fixture("")))
			if err == nil {
				t.Fatal("an attachment with no type built; it must halt naming the attachment")
			}
			if !errors.Is(err, catalog.ErrNoRecipeResolved()) {
				t.Fatalf("want the no-recipe-resolved condition; got: %s", aerrors.CauseChain(err))
			}
			want := `feature "` + route.attachment + `" is attached with no type`
			text := aerrors.CauseChain(err)
			for _, ve := range collectResolverErrors(err) {
				text += "\n" + ve.Message + " " + ve.Advice
			}
			if !strings.Contains(text, want) {
				t.Fatalf("the halt must name the attachment that has no type (%q); got: %s", want, text)
			}
		})
		t.Run(route.name+"/typed", func(t *testing.T) {
			t.Parallel()
			pipelinetest.Build(t, writeNoTypeWorkspace(t, route.fixture(route.typed)))
		})
	}
}

// TestAReleaseEntryConfiguringAnAttachmentInheritsItsType proves the other
// side of the refusal: a Release entry that writes no type, or an empty one,
// for an attachment the Aggregate declares with a type configures that
// attachment and builds with the type it inherits. The Manifest maps the
// Feature by its type alone, so the build resolves the attachment's recipe only
// if the merged attachment carries the Aggregate's type.
func TestAReleaseEntryConfiguringAnAttachmentInheritsItsType(t *testing.T) {
	t.Parallel()

	declared := "      features:\n        shared_backend:\n" + typeLine("core/shared-backend", 10) + indent(sharedBackendUses, 10)
	for _, entry := range []struct {
		name string
		body string
	}{
		{"the entry leaves type out", indent("description: configured by the Release", 14)},
		{"the entry writes an empty type", typeLine("", 14)},
	} {
		entry := entry
		t.Run(entry.name, func(t *testing.T) {
			t.Parallel()
			release := noTypeRelease("          features:\n            shared_backend:\n" + entry.body)
			pipelinetest.Build(t, writeNoTypeWorkspace(t, noTypeWorkspace{
				noTypeAggregate(declared), release, noTypeTypeMappedManifest, noTypeCatalog,
			}))
		})
	}
}

// TestAReleaseBoundaryAttachmentWithNoTypeNamesItsFileAndKey proves that the
// finding for an attachment a Release boundary writes with no type, or with an
// empty one, names the Release document and the attachment's own key, so the
// author is sent to the block to edit and not left to search for the instance
// name. The key is the attachment's, with the enclosing boundary repeated for
// each level of a nested one, because the absent type has no key of its own to
// name.
func TestAReleaseBoundaryAttachmentWithNoTypeNamesItsFileAndKey(t *testing.T) {
	t.Parallel()

	const wantKey = ".spec.boundaries.cluster.boundaries.tier.features.shared_backend"
	for _, tc := range []struct {
		name string
		fix  func(string) string
	}{
		{"type empty", func(w string) string { return w }},
		{"type omitted", func(w string) string { return strings.Replace(w, "              type: \"\"\n", "", 1) }},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := releaseBoundaryRoute("")
			ws.release = tc.fix(ws.release)
			if tc.name == "type omitted" && strings.Contains(ws.release, "type: \"\"") {
				t.Fatal("the fixture still writes a type; the row would not test an omitted one")
			}
			_, err := pipelinetest.BuildE(t, writeNoTypeWorkspace(t, ws))
			if err == nil {
				t.Fatal("an attachment with no type built; it must halt naming its file and key")
			}
			var found []*resolver.ResolverError
			for _, ve := range collectResolverErrors(err) {
				if errors.Is(ve, catalog.ErrNoRecipeResolved()) {
					found = append(found, ve)
				}
			}
			if len(found) != 1 {
				t.Fatalf("want exactly one no-recipe-resolved finding as a per-violation error; got %d in: %s",
					len(found), aerrors.CauseChain(err))
			}
			if got := filepath.Base(found[0].File); got != "release.yaml" {
				t.Errorf("the finding names file %q, want release.yaml", found[0].File)
			}
			if found[0].Field != wantKey {
				t.Errorf("the finding names key %q, want %q", found[0].Field, wantKey)
			}
			if text := found[0].Message + " " + found[0].Advice; !strings.Contains(text, `"shared_backend"`) {
				t.Errorf("the finding must still name the attachment; got: %s", text)
			}

			// The validation entry point reads the same finding, once.
			res, verr := pipelinetest.Tier4E(t, writeNoTypeWorkspace(t, ws))
			if verr == nil {
				t.Fatal("validation accepted an attachment with no type")
			}
			count := 0
			if res != nil {
				for _, ve := range res.ResolveDiagnostics {
					if errors.Is(ve, catalog.ErrNoRecipeResolved()) {
						count++
					}
				}
			}
			if count != 1 {
				t.Errorf("validation carries %d no-recipe-resolved findings, want exactly one; error: %s",
					count, aerrors.CauseChain(verr))
			}
		})
	}
}
