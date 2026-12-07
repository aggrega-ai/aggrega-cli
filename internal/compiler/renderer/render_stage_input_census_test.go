// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer_test

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	abi "github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
)

// The rules declared over what a render produces are asked only of a render
// whose caller supplied the presentation of the finalised graph, and the
// enumeration of that graph beside it. A build supplies both. A caller that
// assembles a render's input itself may supply neither, and such a render is
// asked none of those rules: it reports that once on its advisory stream, and
// this file holds both halves of that bound — the notice itself, and the set of
// fixtures in this package that render without the two products.

// renderAxis names one of the two products a render's caller supplies for the
// rules declared over what the render produces, by the input field carrying it.
type renderAxis string

const (
	// presentationAxis is the presentation of the finalised graph.
	presentationAxis renderAxis = "GraphView"
	// coordinatesAxis is the enumeration of the finalised graph.
	coordinatesAxis renderAxis = "GraphCoordinates"
)

// renderAxes is every axis the census reads, in the order it reports them.
var renderAxes = []renderAxis{presentationAxis, coordinatesAxis}

// omittingRenderCaller is one test function of this package that reaches the
// render entry point without supplying one axis.
type omittingRenderCaller struct {
	test string
	axis renderAxis
}

// knownRenderCallersWithoutTheProducts is every test function of this package
// that renders without supplying the presentation and the enumeration.
//
// Each of them proves something the render produces whichever of those rules it
// is asked — bytes, placement, assembly, or a refusal raised outside them — so
// it needs neither product: had it asserted what one of those rules decides, it
// would fail, because the render asked it nothing. A fixture added here states
// the reason it needs no presentation; a fixture that does need one supplies it,
// and the line for it goes.
var knownRenderCallersWithoutTheProducts = []string{
	"TestABoundaryImportIsNotComparedAgainstAnArtifactsPinOfTheSameKey",
	"TestABoundaryImportMatchingItsPinRenders",
	"TestABoundaryImportThatNoLongerMatchesItsPinIsRefused",
	"TestArtifactRetentionLeavesEmittedBytesUntouched",
	"TestArtifactRetentionMemoryCost",
	"TestArtifactRetentionRecordsEveryProjectedArtifact",
	"TestAssembledFileContentAnswersForTheGroupAndRefusesOtherwise",
	"TestAssemblyContributionIsDeterministic",
	"TestAssemblyContributionNamesEveryContributingBoundary",
	"TestAssemblyContributionPartitionsEmittedFiles",
	"TestAttachmentDeclaredSensitivity_ControlDeclaresNothingAnywhere",
	"TestAttachmentDeclaredSensitivity_HostDeclarationDoesNotReachTheAttachment",
	"TestAttachmentDeclaredSensitivity_TheAttachmentsOwnFeatureDeclarationReaches",
	"TestAttachmentValuesAreAddressedByTheDeclaredNameNotTheDirectory",
	"TestAttachmentValuesProofToolRefusesAPlantedDefect",
	"TestAttachmentValuesReachTheChartTheAttachmentBrought",
	"TestBoundaryAttachmentDiagnosticsNeverPrintTheDispatchMarker",
	"TestBoundaryScopeContributionsAreRoutedInTheReleasesOrder",
	"TestBoundaryScopeFROutputPathNamesTheAttachmentInstance",
	"TestBoundaryScopeFR_HelmProvenanceUsesTheComposedComponentID",
	"TestBoundaryScopeFR_SubDirectoryComponentIDIsTheComposedIdentity",
	"TestBoundaryScopeFeatureRecipeRender_CategoryFollowsTheCondition",
	"TestComposeBridge_MergedPath_Proof",
	"TestComposeBridge_SingleBoundary_Proof",
	"TestContributionCorpusExercisesManyToOne",
	"TestContributionCorpusOutputUnchanged",
	"TestCustomInjectMechanism_ReachableByNameFromTemplate",
	"TestCustomInjectMechanism_TemplateViewDeterministic",
	"TestDispatchBoundaryScopeFR_EvaluatesValuesMapping",
	"TestDispatchBoundaryScopeFR_SynthesizesWorkload",
	"TestEmittedPathsAttributesPerGroup",
	"TestEmittedPathsSeparateTwoGroupsOneBoundaryReached",
	"TestFRWorkloadLibraryImport_ByteIdenticalToInline",
	"TestFRWorkloadLibraryImport_UnknownLibraryHalts",
	"TestFeatureRecipeRender_CategoryFollowsTheCondition",
	"TestHeldAttachment_IsPlacedExactlyAsInItsHostsTurn",
	"TestHeldAttachment_ReadsItsCallersFactsOnceEveryNodeHasRendered",
	"TestHeldAttachment_ReadsItsTargetsFactsOnceEveryNodeHasRendered",
	"TestHelmAttachmentOnChartHostInstallsItsRenderedManifestsVerbatim",
	"TestHelmChartAttachmentDefectAtTheEmittedPositionIsCaught",
	"TestHelmChartAttachmentIsEmittedWhereTheToolDiscoversIt",
	"TestHelmChartAttachmentRendersItsOwnResources",
	"TestInjectRaw_CarriesAuthoredCustomMechanisms",
	"TestIntegration_ASlashNamedAggregateRendersKubernetesValidLabels",
	"TestIntegration_AggregaLabelsPresent",
	"TestIntegration_InjectMappingDeepMerge",
	"TestIntegration_ProvidesSelfContainmentViolation",
	"TestIntegration_ReferencedSecret_ConsumerReadsGeneratedName",
	"TestIntegration_ReferencedSecret_WorkloadConsumerSymmetry",
	"TestIntegration_ReferencedSecret_WorkloadFileModeReadsProvides",
	"TestIntegration_ReferencedSecret_WorkloadNotReferenceableHalt",
	"TestIntegration_ValuesAndInfraFlow",
	"TestIntegration_WorkloadSecretSlots_BaseRecipe_AdmitDeclaredTransparent",
	"TestIntegration_WorkloadSecretSlots_BaseRecipe_HaltBlackbox",
	"TestIntegration_WorkloadSecretSlots_BaseRecipe_HaltNonReferenceable",
	"TestIntegration_WorkloadSecretSlots_BaseRecipe_HaltUndeclared",
	"TestIntegration_WorkloadSecretSlots_FeatureRecipe_AdmitDeclaredTransparent",
	"TestIntegration_WorkloadSecretSlots_FeatureRecipe_HaltNonReferenceable",
	"TestIntegration_WorkloadSecretSlots_FeatureRecipe_HaltUndeclared",
	"TestNesting_BoundaryAttachmentFilesSitUnderTheDirectoryReported",
	"TestNesting_ComponentAttachmentFilesSitUnderTheDirectoryReported",
	"TestNoPillarReadingRunsInABuildThatPublishesNoPresentation",
	"TestOutputComponentLabels_AbsentKey_ElidesAndWarns",
	"TestOutputComponentLabels_AbsentOnOneNodeOnly_DoesNotInherit",
	"TestOutputComponentLabels_PerNodeValue_NoCrossNodeLeak",
	"TestOutputComponentLabels_PromotedOnly_NoLiteralBlock",
	"TestPhaseB3_ArtifactsIntermediate_RoutesViaBoundaryAssembler",
	"TestPlacedAttachmentChartCorpusCanFail",
	"TestPlacedAttachmentChartManifestNamesItsInstanceIdentity",
	"TestRenderAll_AnAttachmentOnAHostReportingNoNameIsRefusedItsName",
	"TestRenderAll_AnAttachmentReadsTheValidNameOfItsHost",
	"TestRenderAll_ArtifactsOnlyDeclinedByIncapableProvider",
	"TestRenderAll_ArtifactsOnlyRecipeRendersViaHelm",
	"TestRenderAll_ArtifactsOnlyRendersViaCompose",
	"TestRenderAll_AttachedFeatureSeesTheComponentsThatUseItsHost",
	"TestRenderAll_AttachmentFeatureRecipeGuardsACustomMechanismWithOrWithoutAnInjectBlock",
	"TestRenderAll_AttachmentFeatureRecipeReadsACustomMechanismFromItsInject",
	"TestRenderAll_AttachmentInjectReachesConsumerRenderedOutput",
	"TestRenderAll_AttachmentSensitivityNotConveyed",
	"TestRenderAll_BuildsStructuredComposeSource",
	"TestRenderAll_BuildsStructuredHelmChartSource",
	"TestRenderAll_BuildsStructuredHelmSource",
	"TestRenderAll_CloudFormationReferenceToAParameterAnAttachmentsBindingFilledHalts",
	"TestRenderAll_ComponentScopeAttachmentLiteralSourceIsNotAnchored",
	"TestRenderAll_ComponentScopeAttachmentTemplatedSourceIsEvaluatedAndAnchored",
	"TestRenderAll_ComposeOmitsEntryThatLeftNothingOutHalts",
	"TestRenderAll_ComposeOmitsLeaveAServiceOutOfAFetchedSource",
	"TestRenderAll_ComposeOmitsRemainingDependsOnHalts",
	"TestRenderAll_CredentialFeatureRecipePipelineExecutes",
	"TestRenderAll_CredentialFeatureRecipeRendering",
	"TestRenderAll_Deterministic",
	"TestRenderAll_FeatureRecipeComposedWorkloadAndArtifacts",
	"TestRenderAll_FeatureRecipeLocalsCarryHostIDAndAttachmentName",
	"TestRenderAll_FeatureRecipeResourceGeneration",
	"TestRenderAll_FeatureRecipeUnsupportedInputKindGated",
	"TestRenderAll_FetchErrorCategoryOnMissingLockfileEntry",
	"TestRenderAll_FetchErrorIncludesRemediationOnTamperedArchive",
	"TestRenderAll_GhostInfrastructureWarning",
	"TestRenderAll_InjectOnlyFRProducesNoExtraFiles",
	"TestRenderAll_KeyConsumedBySourceIsNotReportedUnread",
	"TestRenderAll_MergedFormats_Deterministic",
	"TestRenderAll_MergedMixedFormats_CarryPerFile",
	"TestRenderAll_MergedProducerFormat_PopulatesFormats",
	"TestRenderAll_MergedUntaggedFormat_AbsentFromFormats",
	"TestRenderAll_MixedProviderVersionGroup_AssemblesAtHighest",
	"TestRenderAll_NestedPerNodeFiles_KeepProducerFormat",
	"TestRenderAll_NoPerEdgeValuesNoPerEdgeWarning",
	"TestRenderAll_NonCredentialFeatureRecipeReadsAttachmentName",
	"TestRenderAll_OneAttachmentNameOnTwoComponentsSynthesizesTwoWorkloads",
	"TestRenderAll_PerEdgeGhostInfrastructureWarning",
	"TestRenderAll_PerEdgeWarningIsNonFatalAndDeterministic",
	"TestRenderAll_PhaseCWarning",
	"TestRenderAll_ProvidesResolved",
	"TestRenderAll_SimpleNode",
	"TestRenderAll_Step5bAssertionFailureHaltsPipeline",
	"TestRenderAll_TerraformAttachmentsSourcedModuleCarriesItsMappedArguments",
	"TestRenderAll_TerraformAuthoredBodyCarriesNoModuleArguments",
	"TestRenderAll_TerraformGitRepositorySourceAlteredArchiveHalts",
	"TestRenderAll_TerraformGitRepositorySourceVendorsTheModuleAndWiresItsOutput",
	"TestRenderAll_TerraformMalformedModuleHalts",
	"TestRenderAll_TerraformSourcedModuleNoValues",
	"TestRenderAll_TerraformSourcedModuleWithValues",
	"TestRenderNondeterministic_OneCategoryAcrossEveryCrossing",
	"TestRetainedArtifactBytesAreTheEvaluatedOnes",
	"TestRetainedArtifactKeySetIsTheRendersNotTheRecipes",
	"TestRetainedProjectionMemoryCost",
	"TestRetainedProjectionRecordsEveryNodeUnconditionally",
	"TestRetainedProjectionRecordsResolvedArtifactText",
	"TestRetainedProjectionRecordsTheResolvedSource",
	"TestRetentionLeavesEmittedBytesUntouched",
	"TestSelfInjectCustomMechanism_TheCaptureWithholdsItAsItWithholdsEnv",
	"TestSelfInjectCustomMechanism_TheValueAppearsNowhereInTheWithholdingCapture",
	"TestSensitiveRenderedKeys_ReachesAConnectionSlotOnTheWire",
	"TestSensitiveRenderedKeys_SharedWireVector",
	"TestSensitiveRenderedKeys_WorkloadPathOverWorkedExample",
	"TestTerraformRootConfigModuleBlocksArePinned",
	"TestTerraformRootConfigNamesEveryContributorsOwnDirectory",
	"TestTheArtifactAxisEnumeratesOutputNamesAndNotAuthoredKeys",
	"TestTheProjectedArtifactAxisEnumeratesEveryExpandedOutput",
	"TestTrace_NonBlockingContract_50Nodes",
}

// knownRenderCallersWithoutTheEnumeration is every test function of this package
// that supplies the presentation but not the enumeration.
//
// A render handed the one without the other is refused before anything runs, so
// each of these proves that refusal or a surface reached before it.
var knownRenderCallersWithoutTheEnumeration = []string{}

// TestRenderEntryCallersThatOmitAnAxisAreExactlyTheKnownSet holds the set of
// test functions in this package that reach the render entry point without the
// products the rules declared over a render's output are asked against.
//
// Such a render is asked none of those rules, so a fixture that omits them proves
// nothing about any of them, and a rule moved behind them stops binding that
// fixture without anything failing. The set is named here so that it cannot grow
// unseen: a new fixture omitting an axis fails with its name, and a fixture that
// starts supplying one fails until its line is deleted.
//
// The census reads the source rather than running the fixtures. A test function
// supplies an axis when it, or a function or package variable of this package's
// test files it reaches by name, sets the field to something other than nil in a
// composite literal or an assignment. Two bounds follow from reading names rather
// than values. A helper reached by name supplies the axis to every test reaching
// it, even one that then sets the field back to nil, so an omitting fixture can
// go unlisted. A fixture supplying an axis only through a function declared
// outside these test files is listed, and joins the set with that as its reason.
func TestRenderEntryCallersThatOmitAnAxisAreExactlyTheKnownSet(t *testing.T) {
	t.Parallel()

	got := renderCallersOmittingAnAxis(t, ".")

	known := map[omittingRenderCaller]bool{}
	for _, test := range knownRenderCallersWithoutTheProducts {
		known[omittingRenderCaller{test, presentationAxis}] = true
		known[omittingRenderCaller{test, coordinatesAxis}] = true
	}
	for _, test := range knownRenderCallersWithoutTheEnumeration {
		known[omittingRenderCaller{test, coordinatesAxis}] = true
	}

	omitting := map[omittingRenderCaller]bool{}
	for _, caller := range got {
		omitting[caller] = true
		if !known[caller] {
			t.Errorf("%s renders without %s: supply the axis or add the fixture to the known set with the reason it needs none",
				caller.test, caller.axis)
		}
	}
	for _, test := range knownRenderCallersWithoutTheProducts {
		for _, axis := range renderAxes {
			if !omitting[omittingRenderCaller{test, axis}] {
				t.Errorf("%s is listed as rendering without %s but supplies it or no longer renders: delete its line",
					test, axis)
			}
		}
	}
	for _, test := range knownRenderCallersWithoutTheEnumeration {
		if !omitting[omittingRenderCaller{test, coordinatesAxis}] {
			t.Errorf("%s is listed as rendering without %s but supplies it or no longer renders: delete its line",
				test, coordinatesAxis)
		}
		if omitting[omittingRenderCaller{test, presentationAxis}] {
			t.Errorf("%s is listed as supplying %s but renders without it: move it to the list of fixtures supplying neither",
				test, presentationAxis)
		}
	}
}

// TestRenderEntryCallerCensusSeesAnOmittingFixture is the planted control for the
// census above, over a directory of fixtures whose answers are known: one renders
// with neither axis, one through the package's own entry point, one renders a
// local that shadows a supplying helper's name, one supplies both through that
// helper, one supplies only the presentation, and one renders nothing. The
// census lists the first three under both axes, the fifth under the enumeration,
// and the others nowhere. A census that saw nothing would report an empty set
// over this package, which reads exactly as a package with no hole.
func TestRenderEntryCallerCensusSeesAnOmittingFixture(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	const planted = `package renderer_test

import "github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"

func plantedInput() renderer.RendererInput {
	return renderer.RendererInput{GraphView: plantedFacts{}, GraphCoordinates: plantedAxes{}}
}

func TestPlantedOmitsBoth(t *testing.T) {
	input := renderer.RendererInput{}
	input.GraphView, input.GraphCoordinates = nil, nil
	_, _ = renderer.RenderAll(context.Background(), input, lookup, factory)
}

func TestPlantedSuppliesBoth(t *testing.T) {
	_, _ = renderer.RenderAll(context.Background(), plantedInput(), lookup, factory)
}

func TestPlantedSuppliesOnlyThePresentation(t *testing.T) {
	input := renderer.RendererInput{}
	input.GraphView = plantedFacts{}
	_, _ = renderer.RenderAll(context.Background(), input, lookup, factory)
}

func TestPlantedRendersNothing(t *testing.T) {
	_ = renderer.RendererInput{}
}

func TestPlantedShadowsTheHelper(t *testing.T) {
	plantedInput := renderer.RendererInput{}
	_, _ = renderer.RenderAll(context.Background(), plantedInput, lookup, factory)
}
`
	const plantedInternal = `package renderer

func TestPlantedOmitsBothInternally(t *testing.T) {
	_, _ = RenderAll(context.Background(), RendererInput{}, lookup, factory)
}
`
	for name, body := range map[string]string{
		"planted_test.go":          planted,
		"planted_internal_test.go": plantedInternal,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got := renderCallersOmittingAnAxis(t, dir)
	want := []omittingRenderCaller{
		{"TestPlantedOmitsBothInternally", presentationAxis},
		{"TestPlantedOmitsBothInternally", coordinatesAxis},
		{"TestPlantedOmitsBoth", presentationAxis},
		{"TestPlantedOmitsBoth", coordinatesAxis},
		{"TestPlantedSuppliesOnlyThePresentation", coordinatesAxis},
		{"TestPlantedShadowsTheHelper", presentationAxis},
		{"TestPlantedShadowsTheHelper", coordinatesAxis},
	}
	if !slices.Equal(got, want) {
		t.Errorf("the census over the planted fixtures = %v, want %v", got, want)
	}
}

// renderCallersOmittingAnAxis lists, for every test function declared in the
// test files of dir, each axis it reaches the render entry point without, in the
// order the test functions are declared across the files sorted by name and then
// in axis order.
func renderCallersOmittingAnAxis(t *testing.T, dir string) []omittingRenderCaller {
	t.Helper()

	paths, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(paths)
	if len(paths) == 0 {
		t.Fatalf("no test files under %s, so the census has nothing to read", dir)
	}

	fset := token.NewFileSet()
	decls := map[string][]*renderCallFacts{}
	var tests []string
	for _, path := range paths {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		pkg := file.Name.Name
		reader := renderCallReader{pkg: pkg, packageLevel: map[*ast.ValueSpec]bool{}}
		for _, decl := range file.Decls {
			if gen, ok := decl.(*ast.GenDecl); ok {
				for _, spec := range gen.Specs {
					if value, ok := spec.(*ast.ValueSpec); ok {
						reader.packageLevel[value] = true
					}
				}
			}
		}
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Body == nil {
					continue
				}
				key := pkg + "." + decl.Name.Name
				decls[key] = append(decls[key], reader.factsOf(decl.Body))
				if decl.Recv == nil && strings.HasPrefix(decl.Name.Name, "Test") {
					tests = append(tests, key)
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					value, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for _, name := range value.Names {
						key := pkg + "." + name.Name
						for _, expr := range value.Values {
							decls[key] = append(decls[key], reader.factsOf(expr))
						}
					}
				}
			}
		}
	}

	var out []omittingRenderCaller
	for _, test := range tests {
		reached := map[string]bool{}
		pending := []string{test}
		rendersAtAll := false
		supplied := map[renderAxis]bool{}
		for len(pending) > 0 {
			key := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			if reached[key] {
				continue
			}
			reached[key] = true
			for _, facts := range decls[key] {
				rendersAtAll = rendersAtAll || facts.callsEntry
				for axis := range facts.supplies {
					supplied[axis] = true
				}
				for _, ref := range facts.refs {
					if _, declared := decls[ref]; declared && !reached[ref] {
						pending = append(pending, ref)
					}
				}
			}
		}
		if !rendersAtAll {
			continue
		}
		name := test[strings.LastIndex(test, ".")+1:]
		for _, axis := range renderAxes {
			if !supplied[axis] {
				out = append(out, omittingRenderCaller{name, axis})
			}
		}
	}
	return out
}

// renderCallFacts is what one declaration's own source says about a render: whether
// it reaches the entry point, which axes it supplies, and which declarations of
// its package it names.
type renderCallFacts struct {
	callsEntry bool
	supplies   map[renderAxis]bool
	refs       []string
}

// renderCallReader reads the declarations of one parsed file.
type renderCallReader struct {
	// pkg is the package the file declares.
	pkg string
	// packageLevel holds the file's package-level value declarations, which a
	// name resolving to a value declaration is checked against: a name declared
	// inside a function is a local, and is no reference to a declaration another
	// function could reach.
	packageLevel map[*ast.ValueSpec]bool
}

// factsOf reads one declaration's body or initialiser. A name is read as a
// reference into the file's own package unless the parser resolved it to a
// local or a parameter, and a selector on the renderer package as a reference
// into that package, which is how a test file of the external package reaches a
// helper the package exports for its tests.
func (r renderCallReader) factsOf(root ast.Node) *renderCallFacts {
	pkg := r.pkg
	facts := &renderCallFacts{supplies: map[renderAxis]bool{}}
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			switch fun := n.Fun.(type) {
			case *ast.Ident:
				if fun.Name == "RenderAll" && pkg == "renderer" {
					facts.callsEntry = true
				}
			case *ast.SelectorExpr:
				if x, ok := fun.X.(*ast.Ident); ok && x.Name == "renderer" && fun.Sel.Name == "RenderAll" {
					facts.callsEntry = true
				}
			}
		case *ast.KeyValueExpr:
			if key, ok := n.Key.(*ast.Ident); ok {
				if axis, isAxis := renderAxisNamed(key.Name); isAxis && !isNilIdent(n.Value) {
					facts.supplies[axis] = true
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				field, ok := lhs.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				axis, isAxis := renderAxisNamed(field.Sel.Name)
				if !isAxis {
					continue
				}
				rhs := n.Rhs[0]
				if len(n.Rhs) == len(n.Lhs) {
					rhs = n.Rhs[i]
				}
				if !isNilIdent(rhs) {
					facts.supplies[axis] = true
				}
			}
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && x.Name == "renderer" {
				facts.refs = append(facts.refs, "renderer."+n.Sel.Name)
				return false
			}
			facts.refs = append(facts.refs, pkg+"."+n.Sel.Name)
			ast.Inspect(n.X, visit)
			return false
		case *ast.Ident:
			if n.Obj != nil {
				switch local := n.Obj.Decl.(type) {
				case *ast.AssignStmt, *ast.Field:
					return true
				case *ast.ValueSpec:
					if !r.packageLevel[local] {
						return true
					}
				}
			}
			facts.refs = append(facts.refs, pkg+"."+n.Name)
		}
		return true
	}
	ast.Inspect(root, visit)
	return facts
}

// renderAxisNamed reports the axis an input field name carries, if it carries one.
func renderAxisNamed(field string) (renderAxis, bool) {
	for _, axis := range renderAxes {
		if string(axis) == field {
			return axis, true
		}
	}
	return "", false
}

// isNilIdent reports whether an expression is the untyped nil.
func isNilIdent(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == "nil"
}

// renderNotAskedLine is the line a reader is shown for a render that was given
// no presentation of the finalised graph, byte for byte.
const renderNotAskedLine = "this render was given no presentation of the finalised graph, " +
	"so it asked none of the rules declared over what it renders"

// TestARenderGivenNoPresentationReportsThatItSkippedTheDeclaredRules drives one
// fixture three ways. Given the presentation and the enumeration, its Recipe,
// short of its Component's output contract, is refused by the rule declared over
// what the render resolved for each provides key — the control, without which
// the silence below could be a fixture no rule objects to. Given neither, the
// same input renders, and the render says once, on its advisory stream, that it
// asked none of the rules declared over its output, rather than reporting what
// a render whose rules ran and approved reports. A render given both that
// renders carries no such notice.
func TestARenderGivenNoPresentationReportsThatItSkippedTheDeclaredRules(t *testing.T) {
	t.Parallel()

	notices := func(result *renderer.RenderResult) int {
		n := 0
		for _, d := range result.Warnings {
			if renderer.RenderDiagnosticText(d) != renderNotAskedLine {
				continue
			}
			if d.Severity != abi.SeverityWarn {
				t.Errorf("the notice carries severity %q, want %q", d.Severity, abi.SeverityWarn)
			}
			n++
		}
		return n
	}

	presented, lookup := providesContractInput("host")
	if _, err := renderer.RenderAll(context.Background(), presented, lookup, testHelmFactory(t)); !errors.Is(err, renderer.ErrProvidesContractUnfulfilled()) {
		t.Fatalf("the control render was not refused by the rule over the output contract, so the render below proves nothing: %v", err)
	}

	bare := presented
	bare.GraphView, bare.GraphCoordinates = nil, nil
	result, err := renderer.RenderAll(context.Background(), bare, lookup, testHelmFactory(t))
	if err != nil {
		t.Fatalf("a render given neither product was refused; it renders and reports what it skipped: %v", err)
	}
	if got := notices(result); got != 1 {
		t.Errorf("a render given neither product carries %d notice(s) that it asked no rule, want exactly 1; warnings: %v",
			got, result.Warnings)
	}

	fulfilled, fulfilledLookup := providesContractInput("host", "service_port")
	result, err = renderer.RenderAll(context.Background(), fulfilled, fulfilledLookup, testHelmFactory(t))
	if err != nil {
		t.Fatalf("the counter-control render, given both products and a Recipe meeting its contract, failed: %v", err)
	}
	if got := notices(result); got != 0 {
		t.Errorf("a render given both products carries %d notice(s) that it asked no rule, want none", got)
	}
}
