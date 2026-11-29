// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/armimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/imageref"
)

// productRecipe writes an arm Recipe named name implementing the compute
// Component, holding locals as written and a fragment of no resource.
func productRecipe(name, locals string) string {
	return "apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n  name: " + name + "\n  version: 1.0.0\n" +
		"spec:\n  capability: arm\n  implements: core/compute/acme-app:1.0.0\n  locals:\n" + locals +
		"  artifacts:\n    product.yaml: |\n      resources: {}\n"
}

// TestImageRowsOfTheMiniatureHub generates the image rows of the miniature
// hub, two of whose Recipes name a literal default image in their locals, one
// reading the Release's whole image from infra.image and one not, and requires
// a row for each, ordered by repository, with the repository as the Compose
// image table reads it.
func TestImageRowsOfTheMiniatureHub(t *testing.T) {
	t.Parallel()
	images, err := generateImagesFromHub(miniatureHub, armFormatOrFail(t), nil, cloudimport.Table{})
	if err != nil {
		t.Fatalf("generate the image rows: %v", err)
	}
	want := []cloudimport.ImageRow{
		{Repository: "ghcr.io/acme/product", Component: "core/compute/acme-app", Recipe: "acme-product",
			ImageKey: "image"},
		{Repository: "ghcr.io/acme/tagless", Component: "core/compute/acme-app", Recipe: "acme-product-tagless"},
	}
	if !reflect.DeepEqual(images, want) {
		t.Errorf("the miniature hub generated the image rows\n%#v\nwant\n%#v", images, want)
	}
}

// TestAnImageRowRecordsTheKeyTheRecipeReadsTheWholeImageFrom generates the
// image row of a Recipe whose locals hold default_image, reading the
// Release's whole image from infra.image — in its own text, as a field or
// through optional, or through the mapping library it imports — or reading
// none, and requires a row recording the key image where it reads it and no
// key where it does not.
func TestAnImageRowRecordsTheKeyTheRecipeReadsTheWholeImageFrom(t *testing.T) {
	t.Parallel()
	locals := "    default_image: ghcr.io/acme/extra:1.0.0\n"
	output := func(value string) string {
		return strings.Replace(productRecipe("extra", locals), "      resources: {}\n",
			"      resources: {}\n      outputs: {image: {type: string, value: '"+value+"'}}\n", 1)
	}
	for _, row := range []struct {
		scenario, recipe, want string
	}{
		{"a field", output("{{ .infra.image }}"), "image"},
		{"optional", output(`{{ toString (optional .infra "image" .locals.default_image) }}`), "image"},
		{"an imported library", "apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n  name: extra\n" +
			"  version: 1.0.0\nspec:\n  capability: arm\n  implements: core/compute/acme-app:1.0.0\n  locals:\n" +
			locals + "  source:\n    kind: bicep-module-oci\n    url: oci://mcr.microsoft.com/bicep/avm/res/acme/extra\n" +
			"    version: 0.1.0\n  valuesMapping:\n    $import: AcmeAppParameters#/mappings/App\n", "image"},
		{"no read", output("{{ .locals.default_image }}"), ""},
		{"another key", output("{{ .infra.image_tag }}"), ""},
	} {
		root := hubWith(t, map[string]string{"aggrega-catalog/recipe/arm/extra/1.0.0/recipe.yaml": row.recipe})
		images, err := generateImagesFromHub(root, armFormatOrFail(t), nil, cloudimport.Table{})
		if err != nil {
			t.Fatalf("%s: generate the image rows: %v", row.scenario, err)
		}
		i := slices.IndexFunc(images, func(r cloudimport.ImageRow) bool { return r.Recipe == "extra" })
		if i < 0 {
			t.Errorf("%s: no row is generated for the Recipe", row.scenario)
			continue
		}
		if images[i].Repository != "ghcr.io/acme/extra" || images[i].ImageKey != row.want {
			t.Errorf("%s: the row is %#v, want the repository ghcr.io/acme/extra and the key %q", row.scenario,
				images[i], row.want)
		}
	}
}

// TestAnImageThatIsNotLiteralGivesNoImageRow requires a default_image holding
// a template action, one that is no image reference, and an image named in an
// entry other than default_image — image among them — to give no row.
func TestAnImageThatIsNotLiteralGivesNoImageRow(t *testing.T) {
	t.Parallel()
	for name, locals := range map[string]string{
		"templated":       "    default_image: '{{ .infra.registry }}/acme/templated:1'\n",
		"no image":        "    port: \"8080\"\n",
		"named image":     "    image: ghcr.io/acme/other:1\n",
		"not a reference": "    default_image: two words\n",
	} {
		root := hubWith(t, map[string]string{"aggrega-catalog/recipe/arm/extra/1.0.0/recipe.yaml": productRecipe("extra", locals)})
		images, err := generateImagesFromHub(root, armFormatOrFail(t), nil, cloudimport.Table{})
		if err != nil {
			t.Fatalf("%s: generate the image rows: %v", name, err)
		}
		for _, r := range images {
			if r.Recipe == "extra" {
				t.Errorf("%s: a row %#v is generated for it", name, r)
			}
		}
	}
}

// TestTwoProductsClaimingOneRepositoryAreRefused adds a Recipe naming, with
// another tag, the repository another names, neither rendering a body a host
// renders, and requires a refusal naming the repository and both Recipes, each
// on any host, with no rows.
func TestTwoProductsClaimingOneRepositoryAreRefused(t *testing.T) {
	t.Parallel()
	root := hubWith(t, map[string]string{"aggrega-catalog/recipe/arm/rival/1.0.0/recipe.yaml": productRecipe("rival",
		"    default_image: ghcr.io/acme/product:2.0.0\n")})
	images, err := generateImagesFromHub(root, armFormatOrFail(t), nil, cloudimport.Table{})
	if repo, ok := imageref.Repository("ghcr.io/acme/product:2.0.0"); !ok || repo != "ghcr.io/acme/product" {
		t.Fatalf("the fixture's repository reads as %q, %v", repo, ok)
	}
	var conflict *imageConflict
	if !errors.As(err, &conflict) || images != nil {
		t.Fatalf("two products of one repository generated %v, %v; want a refusal", images, err)
	}
	for _, want := range []string{"ghcr.io/acme/product",
		"arm/acme-product implementing core/compute/acme-app on any host",
		"arm/rival implementing core/compute/acme-app on any host"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}
}

// cfnProduct writes a cloudformation Recipe named name implementing the
// Component component, its locals naming image as its default, with the
// artifacts given.
func cfnProduct(name, component, image, artifacts string) string {
	return "apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n  name: " + name + "\n  version: 1.0.0\n" +
		"spec:\n  capability: cloudformation\n  implements: " + component + ":1.0.0\n  locals:\n" +
		"    default_image: \"" + image + "\"\n  artifacts:\n" + artifacts
}

// The artifacts of a cloudformation product rendering the miniature
// EcsFargateFragment's service, the body server-ecs and worker-ecs render,
// imported at a version where they import it at none; and of one writing its
// own fragment, which renders no body a host renders.
const (
	ecsServiceBody = "    service:\n      $import: EcsFargateFragment:1.0.0#/artifacts/Service\n"
	ownFragment    = "    product.yaml: |\n      Resources: {}\n"
)

// productComponent writes a Component named name whose type label is typ.
func productComponent(name, typ string) string {
	return "apiVersion: aggrega.ai/v1beta1\nkind: Component\nmetadata:\n  name: " + name + "\n  version: 1.0.0\n" +
		"  labels:\n    component.aggrega.ai/category: devtool\n    component.aggrega.ai/type: " + typ + "\nspec: {}\n"
}

// cfnHubWithProducts returns a copy of the miniature cloudformation hub
// holding, beside its own, each Recipe of recipes by name, and the
// worker-typed product Components core/devtool/acme-board-worker and
// core/devtool/acme-board-beat.
func cfnHubWithProducts(t *testing.T, recipes map[string]string) string {
	t.Helper()
	extra := map[string]string{
		"aggrega-catalog/component/core/devtool/acme-board-worker/1.0.0/component.yaml": productComponent(
			"core/devtool/acme-board-worker", "worker"),
		"aggrega-catalog/component/core/devtool/acme-board-beat/1.0.0/component.yaml": productComponent(
			"core/devtool/acme-board-beat", "worker"),
	}
	for name, body := range recipes {
		extra["aggrega-catalog/recipe/cloudformation/"+name+"/1.0.0/recipe.yaml"] = body
	}
	return copyOfHubWith(t, cfnMiniatureHub, extra)
}

// boardRow is the image row of ghcr.io/acme/board the product Recipe recipe,
// implementing component, gives on host, reading the whole image at
// infra.image.
func boardRow(component, recipe, host string) cloudimport.ImageRow {
	return cloudimport.ImageRow{Repository: "ghcr.io/acme/board", Component: component, Recipe: recipe,
		ImageKey: "image", Host: host}
}

// TestOneRepositoryOnTwoHostsGivesARowOnEach adds to the miniature
// cloudformation hub a worker-typed product naming, with another tag, the
// repository acme-board-ecs names, and rendering the service body server-ecs
// and worker-ecs both render, imported at a version, and requires a row of
// each product on the host of its own type whose row the table holds:
// acme-board-ecs on server-ecs and the worker on worker-ecs. A Recipe the
// table's rows do not name is no host.
func TestOneRepositoryOnTwoHostsGivesARowOnEach(t *testing.T) {
	t.Parallel()
	root := cfnHubWithProducts(t, map[string]string{"acme-board-worker-ecs": cfnProduct("acme-board-worker-ecs",
		"core/devtool/acme-board-worker", "ghcr.io/acme/board:3.0", ecsServiceBody)})
	rows, _ := cfnRowsOrFail(t)
	images, err := generateImagesFromHub(root, cfnFormatOrFail(t), rows, cloudimport.Table{})
	if err != nil {
		t.Fatalf("generate the image rows: %v", err)
	}
	equal(t, "the image rows", images, []cloudimport.ImageRow{
		boardRow("core/devtool/acme-board", "acme-board-ecs", "server-ecs"),
		boardRow("core/devtool/acme-board-worker", "acme-board-worker-ecs", "worker-ecs"),
	})

	withoutWorker := slices.DeleteFunc(slices.Clone(rows), func(r cloudimport.Row) bool {
		return r.Recipe == "worker-ecs"
	})
	images, err = generateImagesFromHub(root, cfnFormatOrFail(t), withoutWorker, cloudimport.Table{})
	var conflict *imageConflict
	if !errors.As(err, &conflict) || images != nil {
		t.Fatalf("with no row of worker-ecs, the worker product generated %v, %v; want it hostless, refused "+
			"beside acme-board-ecs", images, err)
	}
	for _, want := range []string{"the image repository ghcr.io/acme/board is named by the Recipes",
		"cloudformation/acme-board-worker-ecs implementing core/devtool/acme-board-worker on any host",
		"cloudformation/acme-board-ecs implementing core/devtool/acme-board on server-ecs"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q: %v", want, err)
		}
	}
}

// TestAProductWhoseBodyTwoHostsOfItsTypeRenderIsRefused gives the table a row
// of a second server rendering the service body server-ecs renders, and
// requires the product rendering it to be refused, naming the product, the
// body and both hosts, and what listing a host in notImported costs, with no
// rows.
func TestAProductWhoseBodyTwoHostsOfItsTypeRenderIsRefused(t *testing.T) {
	t.Parallel()
	spot := "apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n  name: server-ecs-spot\n  version: 1.0.0\n" +
		"spec:\n  capability: cloudformation\n  implements: core/compute/server:1.0.0\n  artifacts:\n" +
		"    service:\n      $import: EcsFargateFragment#/artifacts/Service\n"
	root := cfnHubWithProducts(t, map[string]string{"server-ecs-spot": spot})
	rows, _ := cfnRowsOrFail(t)
	rows = append(slices.Clone(rows), cloudimport.Row{Key: "AWS::ECS::Service", Component: "core/compute/server",
		Recipe: "server-ecs-spot"})
	images, err := generateImagesFromHub(root, cfnFormatOrFail(t), rows, cloudimport.Table{})
	var refused *refusedRecipes
	if !errors.As(err, &refused) || images != nil {
		t.Fatalf("a product whose body two servers render generated %v, %v; want a refusal", images, err)
	}
	for _, want := range []string{"cloudformation/acme-board-ecs", "EcsFargateFragment#/artifacts/Service",
		"server-ecs and server-ecs-spot", "drops every row of those hosts from the table"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}
}

// TestProductsNamingOneRepositoryOnOneHostAreRefusedUntilTheHandTableChooses
// adds two worker-typed products naming the repository acme-board-ecs names
// and rendering the service body worker-ecs renders, and requires a refusal
// naming the repository, the host and both Recipes, but not acme-board-ecs,
// alone on server-ecs; then the hand table's choice of one of them on that
// host, or of none, to write that one row, or none, there; and a choice no
// conflict needs to be refused, saying why: one matching no row, one choosing
// a Recipe the rows there do not name, one choosing the one Recipe there, and
// one choosing none for a row that conflicts with no other, which would drop
// acme-board-ecs's mapping.
func TestProductsNamingOneRepositoryOnOneHostAreRefusedUntilTheHandTableChooses(t *testing.T) {
	t.Parallel()
	root := cfnHubWithProducts(t, map[string]string{
		"acme-board-worker-ecs": cfnProduct("acme-board-worker-ecs", "core/devtool/acme-board-worker",
			"ghcr.io/acme/board:3.0", ecsServiceBody),
		"acme-board-beat-ecs": cfnProduct("acme-board-beat-ecs", "core/devtool/acme-board-beat",
			"ghcr.io/acme/board:3.0", ecsServiceBody),
	})
	rows, _ := cfnRowsOrFail(t)
	generateWith := func(choices ...cloudimport.ImageChoice) ([]cloudimport.ImageRow, error) {
		return generateImagesFromHub(root, cfnFormatOrFail(t), rows, cloudimport.Table{ImageChoices: choices})
	}

	images, err := generateWith()
	var conflict *imageConflict
	if !errors.As(err, &conflict) || images != nil {
		t.Fatalf("two products of one repository on one host generated %v, %v; want a refusal", images, err)
	}
	for _, want := range []string{"ghcr.io/acme/board", "worker-ecs", "cloudformation/acme-board-worker-ecs",
		"cloudformation/acme-board-beat-ecs"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "cloudformation/acme-board-ecs") {
		t.Errorf("the refusal names acme-board-ecs, alone on server-ecs: %v", err)
	}

	server := boardRow("core/devtool/acme-board", "acme-board-ecs", "server-ecs")
	worker := cloudimport.ImageChoice{Repository: "ghcr.io/acme/board", Host: "worker-ecs",
		Recipe: "acme-board-worker-ecs"}
	images, err = generateWith(worker)
	if err != nil {
		t.Fatalf("with the worker chosen, generate the image rows: %v", err)
	}
	equal(t, "the image rows with the worker chosen", images, []cloudimport.ImageRow{server,
		boardRow("core/devtool/acme-board-worker", "acme-board-worker-ecs", "worker-ecs")})
	images, err = generateWith(cloudimport.ImageChoice{Repository: "ghcr.io/acme/board", Host: "worker-ecs"})
	if err != nil {
		t.Fatalf("with none chosen, generate the image rows: %v", err)
	}
	equal(t, "the image rows with none chosen", images, []cloudimport.ImageRow{server})

	for _, c := range []struct {
		case_  string
		choice cloudimport.ImageChoice
		names  []string
	}{
		{"a host no product names it on", cloudimport.ImageChoice{Repository: "ghcr.io/acme/board",
			Host: "task-ecs"}, []string{"chooses no Recipe for the image repository ghcr.io/acme/board on task-ecs, " +
			"which no product Recipe names there"}},
		{"a Recipe not naming it there", cloudimport.ImageChoice{Repository: "ghcr.io/acme/board",
			Host: "worker-ecs", Recipe: "acme-board-ecs"}, []string{"chooses the Recipe acme-board-ecs for the image " +
			"repository ghcr.io/acme/board on worker-ecs, which is not one of the Recipes naming it there, " +
			"acme-board-worker-ecs"}},
		{"a Recipe naming it there alone", cloudimport.ImageChoice{Repository: "ghcr.io/acme/board",
			Host: "server-ecs", Recipe: "acme-board-ecs"}, []string{"chooses the Recipe acme-board-ecs for the image " +
			"repository ghcr.io/acme/board on server-ecs, which no other Recipe names there"}},
		{"none for a row conflicting with no other", cloudimport.ImageChoice{Repository: "ghcr.io/acme/board",
			Host: "server-ecs"}, []string{"chooses no Recipe for the image repository ghcr.io/acme/board on " +
			"server-ecs, whose one Recipe there, acme-board-ecs, conflicts with no other"}},
	} {
		images, err := generateWith(worker, c.choice)
		var refused *refusedRecipes
		if !errors.As(err, &refused) || images != nil {
			t.Errorf("%s: the choice generated %v, %v; want a refusal", c.case_, images, err)
			continue
		}
		for _, want := range c.names {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the refusal does not name %q: %v", c.case_, want, err)
			}
		}
	}
}

// TestAHostlessProductAndAHostedOneOfOneRepositoryAreRefused adds a product
// writing its own fragment, so of no host, naming the repository
// acme-board-ecs names on server-ecs, and requires a refusal naming both,
// since an image row of no host refines the row of any host; the hand table's
// choice of none for the repository with no host writes acme-board-ecs's row
// alone, and its choice of none on server-ecs, whose row conflicts with the
// hostless one, writes the hostless row alone.
func TestAHostlessProductAndAHostedOneOfOneRepositoryAreRefused(t *testing.T) {
	t.Parallel()
	root := cfnHubWithProducts(t, map[string]string{"acme-board-own": cfnProduct("acme-board-own",
		"core/devtool/acme-board", "ghcr.io/acme/board:3.0", ownFragment)})
	rows, _ := cfnRowsOrFail(t)
	images, err := generateImagesFromHub(root, cfnFormatOrFail(t), rows, cloudimport.Table{})
	var conflict *imageConflict
	if !errors.As(err, &conflict) || images != nil {
		t.Fatalf("a hostless and a hosted product of one repository generated %v, %v; want a refusal", images, err)
	}
	for _, want := range []string{"ghcr.io/acme/board", "cloudformation/acme-board-own", "any host",
		"cloudformation/acme-board-ecs", "server-ecs"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}
	images, err = generateImagesFromHub(root, cfnFormatOrFail(t), rows, cloudimport.Table{
		ImageChoices: []cloudimport.ImageChoice{{Repository: "ghcr.io/acme/board"}}})
	if err != nil {
		t.Fatalf("with none chosen for no host, generate the image rows: %v", err)
	}
	equal(t, "the image rows", images, []cloudimport.ImageRow{
		boardRow("core/devtool/acme-board", "acme-board-ecs", "server-ecs")})
	images, err = generateImagesFromHub(root, cfnFormatOrFail(t), rows, cloudimport.Table{
		ImageChoices: []cloudimport.ImageChoice{{Repository: "ghcr.io/acme/board", Host: "server-ecs"}}})
	if err != nil {
		t.Fatalf("with none chosen on server-ecs, generate the image rows: %v", err)
	}
	equal(t, "the image rows with none chosen on server-ecs", images, []cloudimport.ImageRow{{
		Repository: "ghcr.io/acme/board", Component: "core/devtool/acme-board", Recipe: "acme-board-own"}})
}

// TestAProductImplementingAnAbsentComponentIsRefused requires an image row's
// Recipe to implement a Component the hub holds.
func TestAProductImplementingAnAbsentComponentIsRefused(t *testing.T) {
	t.Parallel()
	body := strings.Replace(productRecipe("ghost", "    default_image: ghcr.io/acme/ghost\n"), "core/compute/acme-app",
		"core/compute/acme-absent", 1)
	root := hubWith(t, map[string]string{"aggrega-catalog/recipe/arm/ghost/1.0.0/recipe.yaml": body})
	_, err := generateImagesFromHub(root, armFormatOrFail(t), nil, cloudimport.Table{})
	var missing *missingComponent
	if !errors.As(err, &missing) || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("a product implementing an absent Component gave %v; want a refusal naming it", err)
	}
}

// TestTheArmImageRowsAreWhatTheHubGenerates requires the arm importer's image
// rows to be what the hub's arm Recipes generate.
func TestTheArmImageRowsAreWhatTheHubGenerates(t *testing.T) {
	t.Parallel()
	f := armFormatOrFail(t)
	rows, _, err := generateFromHub(hub(t), f, f.table())
	if err != nil {
		t.Fatalf("generate the arm rows from %s: %v", hub(t), err)
	}
	images, err := generateImagesFromHub(hub(t), f, rows, f.table())
	if err != nil {
		t.Fatalf("generate the arm image rows from %s: %v", hub(t), err)
	}
	if got := armimport.Table().Images; !slices.Equal(got, images) {
		t.Errorf("the committed arm image rows are\n%#v\nand the hub generates\n%#v", got, images)
	}
}
