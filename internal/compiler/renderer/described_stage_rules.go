// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"cmp"
	"context"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// selfReportRefusalReporter is a presentation that records the plugin
// self-reports it was asked for and could not obtain.
//
// It is an interface the presentation satisfies rather than a value the caller is
// handed, so the record cannot be mispaired: the presentation that swallowed the
// read is the one asked about it, and no caller can supply a record belonging to
// a different presentation or forget to supply one at all. Every production
// presentation is held to it at compile time beside its own declaration, so an
// accessor that stops recording, or a later presentation that stops passing the
// record on, fails to build rather than leaving the read below answering nothing.
type selfReportRefusalReporter interface {
	selfReportRefusal() error
}

// selfReportRefusalOf returns the first plugin self-report a presentation was
// asked for and could not obtain, nil when the presentation keeps no such record
// or every read it received was answered.
//
// It is the one reading of the record. Every invocation of rules over a
// presentation, at every stage, calls it where it reports what the rules raised,
// as cmp.Or(selfReportRefusalOf(view), halt): a read the presentation could not
// answer outranks whatever a rule raised from the zero value it was handed
// instead. A failure of the traversal itself is returned before either, as it is
// everywhere else.
//
// # One record, read from every stage
//
// The record is kept by the presentation of what every plugin reports about
// itself, because that is the presentation that asks. Every later stage's
// presentation answers a plugin fact by delegating to the one it extends, so a
// fact read at any stage is recorded in that one place. Each later presentation
// reports the record by forwarding to the presentation it extends through this
// function, so the record reaches whichever stage's invocation is asking without
// a second copy of it anywhere.
//
// A presentation keeping no record is answered with nil rather than refused: one
// assembled for a proof of the walk itself keeps none and refuses nothing.
func selfReportRefusalOf(view any) error {
	reporter, keepsRecord := view.(selfReportRefusalReporter)
	if !keepsRecord {
		return nil
	}
	return reporter.selfReportRefusal()
}

// describedStageAxes is every axis the rules declared over what a build's plugins
// report about themselves are invoked once per.
//
// It is named as one set because the invocation needs all of them together: a
// value satisfying six of the seven cannot be asked the rules over the seventh at
// all, and the failure would be a rule invoked zero times — which reports exactly
// what a rule that ran and approved reports.
type describedStageAxes interface {
	constraint.NodeEnumerator
	constraint.AttachmentEnumerator
	constraint.PipelineStepEnumerator
	constraint.AttachmentPipelineStepEnumerator
	constraint.BoundaryEnumerator
	constraint.BoundaryAttachmentEnumerator
	constraint.BoundaryAttachmentPipelineStepEnumerator
}

// runDescribedStageRules invokes the rules declared over what every plugin a
// render reaches reports about itself, and returns what they raised as the
// render's own halt.
//
// It runs before the node walk, which is where the question belongs: every rule
// here is about whether a pipeline step may run at all, and the answer is
// complete once each plugin has described itself. Asking afterwards would let a
// step whose plugin declares no compatibility with the provider rendering the
// documents it addresses execute first and be reported second.
//
// A rule needs a presentation for the facts it reads and an enumeration for the
// subjects it is invoked once per. Both come from the render's own products, so
// a rule is asked about the coordinates the build really carries and answers
// from the same build.
//
// Every rule here declares a violation, and the render's halt is the one stream
// this runner carries: each rule's findings are recorded by the severity it
// declares, so a rule declaring another one is refused rather than halted on.
// Where the readings beside this one report a finding and carry on, these report
// a finding and stop, because a step that may not run leaves nothing to render.
//
// # A plugin the host could not ask outranks every verdict reached without it
//
// Every rule here reads what a plugin declared about itself, and the presentation
// answers a plugin it could not resolve, load or describe with the zero value of
// the fact asked for — an empty compatibility list, an empty scope. A rule
// reading that zero value refuses the step, because an empty compatibility list
// matches no provider; and the refusal would be reported as a plugin that
// declares no compatible provider, which is a claim the author never made and
// names the wrong fault.
//
// So the presentation records the reads it could not answer, and that record is
// returned here in preference to anything the rules raised. The two conditions
// stay distinguishable, which is the whole point: a plugin that genuinely
// declares an empty compatible set is still refused as incompatible, and a plugin
// the host could not ask halts with the host's own failure — the resolution, load
// or `describe()` error, which is the thing to repair.
//
// The precedence is the earliest failing class, which is what the pipeline
// reports everywhere else. It also matches what the reading this replaced did: it
// read each step's self-report before judging it and propagated a failed read as
// the halt.
//
// The rules are invoked in a fixed order — a node's own pipeline, then the
// pipelines its attachments carry, then the pipelines declared at a boundary —
// so the order a caller sees findings in does not depend on which rule produced
// them.
//
// # A render with no plugin resolution
//
// A caller that wires no plugin resolution validates each pipeline by its
// presence and runs none of it, and no plugin in such a build is resolved,
// loaded or described. The presentation answers every plugin fact from nothing
// there, and it cannot distinguish that from a plugin that genuinely declares
// nothing — so invoking these rules over such a build would refuse every step of
// a configuration that today renders. The rules are therefore not invoked when
// the render was given no resolution, which is the same short-circuit the
// executor takes for the same reason.
//
// # A presentation without its enumeration
//
// The two absences are different questions, and every invocation over this
// stage keeps them apart alike. An absent presentation is a render whose caller
// supplied no presentation of the finalised graph, and no rule over this stage
// is asked anything there. An absent enumeration beneath a present presentation
// is not an outcome but a broken arrangement: both are built from the same
// finalised graph at one site, and a rule invoked over no subject reports
// exactly what a rule that ran and approved reports. So it halts through
// [incompleteInputsHalt] rather than returning nothing, before any fact is read,
// and ahead of the plugin-resolution short-circuit above, which is about what a
// complete input asks rather than whether the input is complete.
func runDescribedStageRules(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates describedStageAxes,
	pluginResolutionWired bool,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the pipeline steps could not be checked against what their plugins declare")
	}
	if !pluginResolutionWired {
		return nil
	}

	// Each step of a node's own Recipe pipeline, against the provider rendering
	// the node's own documents. The cancellation signal is the caller's own, so a
	// long walk over a large graph stops within one node of the caller asking it
	// to.
	var found stageFindings
	objections, err := constraint.RunOnNodePipelineSteps(
		ctx.Err, coordinates, coordinates, view,
		PipelineStepProviderCompatible,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(PipelineStepProviderCompatible.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	// The second rule over the same axis: whether the documents a step's scope
	// names exist at this site at all. It is asked separately from the one above
	// because the rule above declines a host-addressed step — such a step has no
	// provider to be matched against — and a step declining both readings would
	// be reported by neither.
	objections, err = constraint.RunOnNodePipelineSteps(
		ctx.Err, coordinates, coordinates, view,
		PipelineStepScopeHasADocumentSet,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(PipelineStepScopeHasADocumentSet.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	// Each step of the pipeline an attachment's FeatureRecipe carries on a node.
	// Two rules walk this axis and both are asked, because they are separate
	// findings with separate remedies: one asks whether the step's plugin
	// declares the provider its scope names, the other whether the documents that
	// scope names will exist as discrete documents at all.
	objections, err = constraint.RunOnNodeAttachmentPipelineSteps(
		ctx.Err, coordinates, coordinates, coordinates, view,
		AttachmentPipelineStepProviderCompatible,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentPipelineStepProviderCompatible.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnNodeAttachmentPipelineSteps(
		ctx.Err, coordinates, coordinates, coordinates, view,
		AttachmentPipelineStepOwnScopeHasAMergedTarget,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentPipelineStepOwnScopeHasAMergedTarget.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	// Each step of the pipeline an attachment declared at a boundary carries.
	// The boundary set is walked rather than the node set, because an attachment
	// whose FeatureRecipe generates once for the boundary is reachable no other
	// way: it stands against no component, so no node-rooted key names it.
	//
	// The axis carries every attachment a boundary declares, whatever scope the
	// FeatureRecipe behind it generates at, so each rule below reads that scope
	// and ends on an attachment that generates per component — the node-rooted
	// rules already ask the same question of those, once for each component the
	// boundary holds.
	objections, err = constraint.RunOnBoundaryAttachmentPipelineSteps(
		ctx.Err, coordinates, coordinates, coordinates, view,
		BoundaryAttachmentPipelineStepProviderCompatible,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryAttachmentPipelineStepProviderCompatible.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	// And the same second reading over that axis, for the same reason it is asked
	// over a node's own pipeline: a boundary-scope attachment stands against no
	// single component, so a step of its pipeline declaring it addresses host
	// documents is declined by the rule above and reported by this one.
	objections, err = constraint.RunOnBoundaryAttachmentPipelineSteps(
		ctx.Err, coordinates, coordinates, coordinates, view,
		BoundaryAttachmentPipelineStepScopeHasADocumentSet,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryAttachmentPipelineStepScopeHasADocumentSet.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	// A read the presentation could not answer outranks whatever a rule raised
	// from the zero value it was handed instead.
	return cmp.Or(selfReportRefusalOf(view), describedStageHalt(found.halting))
}

// describedStageHalt renders what the described stage's rules raised as the
// render's halt, nil when they raised nothing.
//
// Each objection becomes a diagnostic of its own carrying its own position: the
// entity that declares the step, and the authored key inside it. That is the
// whole reason the findings are not folded into one message — a step is
// something the author can navigate to, and a single message naming several
// steps can be navigated to none of them.
//
// One objection is returned as itself rather than as a set of one, so the
// ordinary case reads as the single diagnostic it is. Several are joined under
// an envelope naming what they are about, which is the shape a display surface
// already renders every member of.
//
// The rendering itself is the shared one, so this reading and the one over a
// node's artifact entries cannot report the same class of fault in two shapes.
// What is this stage's own is the envelope: these findings are about steps that
// may not run, which is what the wording says.
func describedStageHalt(objections []constraint.Objection) error {
	return objectionsAsHalt(objections, "pipeline steps that cannot run as declared")
}

// boundaryScopeAttachmentAxes is the axis pair the rule over an attachment's
// execution scope is invoked once per: the node set, and the attachments each
// node carries.
//
// It is its own set beside the plugin-report one above rather than two more
// members of it, and for the reason the authored-text sets below are their own:
// both facts this rule reads are authored — the scope a FeatureRecipe declares
// and the attachments a Release writes at a boundary — and neither depends on
// a plugin describing itself. Folding the axes together would put the rule
// behind that set's resolution guard, and a rule skipped by a guard reports
// exactly what a rule that ran and approved reports.
//
// Naming both axes together is what makes the inner one un-skippable: a value
// supplying nodes but no attachment enumeration does not compile here.
type boundaryScopeAttachmentAxes interface {
	constraint.NodeEnumerator
	constraint.AttachmentEnumerator
}

// runBoundaryScopeAttachmentRule invokes the rule declared over whether an
// attachment binding a FeatureRecipe that generates once for a boundary has a
// boundary to generate for, and returns what it raised as the render's halt.
//
// # Why it is asked first among the authored readings
//
// It is the coarsest of them. The readings beneath it ask what a template may
// say; this asks whether the document carrying those templates has a site to be
// evaluated at at all. An attachment with no boundary to generate for produces
// no output anywhere, so a finding about a reference inside its templates would
// describe text that is never evaluated where the author believes it is. The
// order the build reports the two in follows the order they are decided.
//
// It carries no plugin-resolution guard, for the reason the authored-text
// readings beneath it carry none: nothing it reads comes from a plugin
// describing itself, so a render that resolved no plugin still owes this
// refusal — which is also what keeps the refusal reaching a render wired with no
// plugin resolution at all, where the rules above it are skipped entirely.
//
// # Every offending attachment is reported, not the first
//
// The rule is invoked once per attachment, so a Release carrying three such
// attachments raises three objections and an author corrects all three from one
// build. Each objection carries its own position — the document the attachment
// was written in, and the authored key inside it — which is why they are not
// folded into one message: a position is something an author navigates to, and a
// single message naming three of them can be navigated to none.
//
// The cancellation signal is the caller's own, so a long walk over a large graph
// stops within one node of the caller asking it to.
func runBoundaryScopeAttachmentRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates boundaryScopeAttachmentAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the attachments that generate once for a boundary could not be checked for a boundary declaring them")
	}
	var found stageFindings
	objections, err := constraint.RunOnNodeAttachments(
		ctx.Err, coordinates, coordinates, view,
		AttachmentBoundaryScopeHasADeclaringBoundary,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentBoundaryScopeHasADeclaringBoundary.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "attachments that generate once for a boundary with no boundary declaring them"))
}

// authoredProvidesAxes is the axis pair the rule over an authored provides
// template is invoked once per: the node set, and the keys each node's Recipe
// publishes.
//
// It is a second set beside the one above rather than two more members of it,
// because the two readings answer different questions and are guarded
// differently. The set above is about what a build's plugins report, so a render
// that resolves no plugin has nothing to read and every rule over it is skipped;
// this one is about text an author wrote, which is there whether a plugin was
// ever loaded or not. Folding the axes together would put this rule behind the
// plugin guard, and a rule skipped by a guard reports exactly what a rule that
// ran and approved reports.
type authoredProvidesAxes interface {
	constraint.NodeEnumerator
	constraint.ProvidesKeyEnumerator
}

// runAuthoredProvidesRule invokes the rule declared over the text a Recipe wrote
// for each of its provides keys, and returns what it raised as the render's halt.
//
// It runs before anything is evaluated, which is what the rule reads for: the
// value a refused template would produce is never produced, so the authored text
// is the only input that can carry the question. Asking afterwards would mean
// asking about a value the refusal exists to prevent.
//
// # Why it is not part of the plugin-report reading beside it
//
// That reading is skipped for a render given no plugin resolution, because every
// fact it reads comes from a plugin describing itself and a render that loaded
// none would have every rule refuse a build that renders today. Nothing about a
// provides template depends on a plugin, so this reading carries no such guard:
// it is asked of every render holding the presentation and the enumeration a rule
// over this stage needs, whether or not that render resolved a plugin.
//
// It is asked after that reading rather than before it, which keeps the order the
// build reported these two classes of fault in before either was a declared rule:
// a step that cannot run at all is reported ahead of an entry that reaches outside
// its data.
//
// # Every offending entry is reported, not the first one
//
// The rule is invoked once per key, so a Recipe that reaches outside the
// self-contained data in three entries raises three objections and an author
// corrects all three from one build. Each objection carries its own position —
// the Recipe, and the authored key inside it — which is why they are not folded
// into one message: a position is something an author navigates to, and a single
// message naming three of them can be navigated to none.
//
// The cancellation signal is the caller's own, so a long walk over a large graph
// stops within one node of the caller asking it to.
func runAuthoredProvidesRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates authoredProvidesAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the provides entries could not be checked for reaching outside the data they are evaluated against")
	}
	var found stageFindings
	objections, err := constraint.RunOnNodeProvidesKeys(
		ctx.Err, coordinates, coordinates, view, ProvidesTemplateSelfContained,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(ProvidesTemplateSelfContained.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "provides entries that reach outside the data they are evaluated against"))
}

// renderedNameAxes is the axis set the rules over a reference to the name a
// target gives the resources it renders for a node are invoked once per: the node
// set, the provides keys each node's Recipe declares, and the inline template
// fields that Recipe writes.
//
// It names all three together rather than one per surface, and that grouping is
// what makes a surface structurally un-skippable: a value satisfying the node and
// provides axes and not the template-field one does not compile here, so a caller
// cannot supply coordinates for one surface and leave another's rule invoked zero
// times — which reports exactly what a rule that ran and approved reports.
type renderedNameAxes interface {
	constraint.NodeEnumerator
	constraint.ProvidesKeyEnumerator
	constraint.NodeTemplateFieldEnumerator
	constraint.AttachmentEnumerator
	constraint.AttachmentTemplateFieldEnumerator
}

// runRenderedNameRule invokes the rules declared over an authored template that
// reads the name its target gives the resources it renders for a node, and returns
// what they raised as the render's halt.
//
// # One moment, one actor, every surface the value lands on
//
// The value reaches a Recipe's provides entries and its inline template fields
// alike — the values mapping, the workload body, each artifacts entry, and each
// pipeline step's input and its gate — because all of them render against the
// node's own context. It reaches the same fields on a per-component ATTACHMENT's
// FeatureRecipe too, because an attachment's render context is derived from its
// host node's and carries that node's answer. So every one of those axes is walked
// here, in one call, rather than a surface being covered at whatever later point
// happens to hold its text: a surface left to a later reading is a surface whose
// reference resolves away into emitted output before anything asks about it.
//
// Each axis is its own invocation because a check is invoked once per instance of
// its declared subject and the subjects are different kinds. How many there are is
// not written here, and the omission is deliberate: a count beside the calls it
// counts is a second statement of what the calls already say, and a surface added
// later would leave it wrong with nothing able to notice.
//
// Every axis reads the same fact — the name the NODE's provider reported, the host
// node's for an attachment — and refuses only where it is absent. The node-rooted
// axes share one predicate, so an author reading either finding is told the same
// thing. The attachment axis raises the condition the rest of that attachment's
// surfaces raise for the same key on the same hosts instead, so one attachment is
// refused one way wherever its templates read the key.
//
// # Why here, and in this order
//
// It is a separate call from the self-containment reading above rather than a
// second rule inside it, because the two refuse different things and an author
// fixes them differently: that one is about a reference reaching outside the data
// the surface carries at all, this one about a reference the surface does carry
// and this node's provider has nothing to fill. Folding them into one invocation
// would report one identity for two faults and give a reader one remedy for both.
//
// It is asked immediately after that reading, and the order is the coarse-first
// order the block already keeps: a template reaching outside its data is refused
// before one that reads a value inside it. It runs before anything is evaluated,
// for the reason every rule in this block does — the value a refusal exists to
// prevent is exactly the one evaluation would produce.
//
// It carries no plugin-resolution guard, and that is deliberate rather than an
// oversight. A render that resolved no plugin reports no name for any node, so
// every authored template reading the key is refused there — which is the honest
// answer rather than an over-refusal: such a render has no provider to supply
// the value and would resolve the reference away.
//
// # What the template-field axis does not reach, stated because an unstated bound reads as coverage
//
// The field axis enumerates the fields written INLINE. A values mapping, a
// workload body or an artifacts entry supplied by an imported file or by a library
// entry carries no text before the render resolves it, so no rule over authored
// text is invoked over one — and a reference to this value inside such a file
// still resolves away. Closing that needs the text at a point that has resolved
// it, which is a later reading than this one and a second computation site for one
// rule.
func runRenderedNameRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates renderedNameAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the templates could not be checked for reading a name the provider does not report")
	}
	var found stageFindings
	objections, err := constraint.RunOnNodeProvidesKeys(
		ctx.Err, coordinates, coordinates, view, ProvidesTemplateRenderedNameAvailable,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(ProvidesTemplateRenderedNameAvailable.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsHalt(
		found.halting, "provides entries reading a name the node's provider does not report",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnNodeTemplateFields(
		ctx.Err, coordinates, coordinates, view, TemplateFieldRenderedNameAvailable,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(TemplateFieldRenderedNameAvailable.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsHalt(
		found.halting, "templates reading a name the node's provider does not report",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnNodeAttachmentTemplateFields(
		ctx.Err, coordinates, coordinates, coordinates, view,
		AttachmentTemplateReadsNoHostRenderedName,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentTemplateReadsNoHostRenderedName.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(
		found.halting, "attachment templates reading a name the host's provider does not report",
	))
}

// connectionRenderFactsAxes is the axis set the rules over an attachment template
// reading a connection's render facts — its callers' or its targets' — are invoked
// once per: the node set, the attachments each node carries, and the inline
// template fields each of those attachments' FeatureRecipes writes.
//
// Naming all three together is what makes the innermost one un-skippable: a value
// supplying nodes and attachments but no field enumeration does not compile here,
// so the rules cannot be invoked over an empty subject set by a caller that merely
// forgot one axis.
type connectionRenderFactsAxes interface {
	constraint.NodeEnumerator
	constraint.AttachmentEnumerator
	constraint.AttachmentTemplateFieldEnumerator
}

// runCallerRenderFactsRule invokes the two rules declared over an attachment
// template that reads its callers' render facts — the one over a template
// producing the attachment's own resources whose FeatureRecipe does not declare
// it, and the one over a pipeline step's input or gate, which never sees the
// callers — and returns what they raised as the render's halt.
//
// The two own disjoint fields, so one authoring fault is reported by exactly one
// of them, and they read one matcher, so they cannot disagree about what a
// reading is. They are asked in that order and the first that raises halts, the
// way the rules beside it are asked.
//
// # Why here, ahead of the node walk
//
// The declaration decides where the attachment renders, and the walk is where
// that happens: an attachment that does not declare it renders in its host's
// turn. Asked here, the refusal reaches the author before anything has rendered,
// against the field the template was written in, rather than after a walk whose
// output would be discarded. A step's read is refused here for the same reason:
// left to evaluation it would render as an empty value rather than halt.
//
// It carries no plugin-resolution guard, for the reason the authored-text readings
// beside it carry none: nothing it reads comes from a plugin describing itself, so
// a render that resolved no plugin still owes the refusal.
//
// # What the field axis does not reach, stated because an unstated bound reads as coverage
//
// The axis enumerates the fields written INLINE. A values mapping, a workload body
// or an artifacts entry supplied by an imported file or by a library entry carries
// no text before the render resolves it, so the rule is not invoked over one. Such
// a template reading the facts undeclared renders in its host's turn, which is what
// the declaration it lacks decides.
func runCallerRenderFactsRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates connectionRenderFactsAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the attachment templates and pipeline steps could not be checked for reading their callers' render facts")
	}
	var found stageFindings
	objections, err := constraint.RunOnNodeAttachmentTemplateFields(
		ctx.Err, coordinates, coordinates, coordinates, view,
		AttachmentTemplateReadsCallerRenderFactsDeclared,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentTemplateReadsCallerRenderFactsDeclared.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsHalt(
		found.halting, "attachment templates reading their callers' render facts without declaring it",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnNodeAttachmentTemplateFields(
		ctx.Err, coordinates, coordinates, coordinates, view,
		AttachmentPipelineStepReadsNoCallerRenderFacts,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentPipelineStepReadsNoCallerRenderFacts.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(
		found.halting, "pipeline steps reading their callers' render facts",
	))
}

// runTargetRenderFactsRule invokes the two rules declared over an attachment
// template that reads the render facts of the components its host is wired to —
// the one over a template producing the attachment's own resources whose
// FeatureRecipe does not declare it, and the one over a pipeline step's input or
// gate, which is never handed those facts — and returns what they raised as the
// render's halt.
//
// It is the twin of [runCallerRenderFactsRule] and is shaped as that one is, for
// the reasons stated there: the two rules own disjoint fields and read one matcher,
// they are asked in that order and the first that raises halts, they are asked
// ahead of the node walk because the declaration decides where the attachment
// renders, and the field axis reaches the fields written inline and no others.
//
// It is a function of its own rather than two more calls inside the callers' one so
// each pair is attributable to its own call site, and a halt names which side of a
// connection the template read.
func runTargetRenderFactsRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates connectionRenderFactsAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the attachment templates and pipeline steps could not be checked for reading the render facts "+
				"of the components their host is wired to")
	}
	var found stageFindings
	objections, err := constraint.RunOnNodeAttachmentTemplateFields(
		ctx.Err, coordinates, coordinates, coordinates, view,
		AttachmentTemplateReadsTargetRenderFactsDeclared,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentTemplateReadsTargetRenderFactsDeclared.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsHalt(
		found.halting, "attachment templates reading the render facts of the components their host is wired to, without declaring it",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnNodeAttachmentTemplateFields(
		ctx.Err, coordinates, coordinates, coordinates, view,
		AttachmentPipelineStepReadsNoTargetRenderFacts,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentPipelineStepReadsNoTargetRenderFacts.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(
		found.halting, "pipeline steps reading the render facts of the components their host is wired to",
	))
}

// authoredLocalsAxes is the axis pair the rules over an authored locals entry are
// invoked once per: the node set, and the locals each node's Recipe declares.
//
// It is a third set beside the two above rather than more members of either,
// for the reason the provides pair is its own: these rules read text an author
// wrote, which is there whether a plugin was ever loaded or not, so folding them
// into the plugin-report set would put them behind that set's resolution guard —
// and a rule skipped by a guard reports exactly what a rule that ran and approved
// reports. It is separate from the provides pair because the axes are separate:
// one enumerates what a Recipe publishes, the other what it declares locally, and
// a value satisfying one does not satisfy the other.
// It names all five axes together rather than one per owner, and that grouping
// is what makes an owner structurally un-skippable: a value satisfying the node
// axes and not the attachment ones does not compile here, so a caller cannot
// supply coordinates for one owner and leave another's rules invoked zero times
// — which reports exactly what a rule that ran and approved reports.
// artifactsEntryImportAxes is the axis pair the rules over a node's own authored
// artifacts entries are invoked once per: the node set, and the entries each
// node's Recipe writes in its artifacts block.
//
// Naming both together is what makes the inner one un-skippable: a value
// supplying nodes but no entry enumeration does not compile here, so these rules
// cannot be invoked over an empty subject set by a caller that merely forgot one
// axis — and a rule invoked zero times reports exactly what a rule that ran and
// approved reports.
type artifactsEntryImportAxes interface {
	constraint.NodeEnumerator
	constraint.ArtifactsEntryEnumerator
}

// runArtifactsEntryImportRule invokes the rules declared over the library imports
// a node's own artifacts block writes, and returns what they raised as the
// render's halt.
//
// It runs before anything renders, which is where the question belongs: the
// reference, the resolved library set and the bundle's own files are all complete
// once the Recipe is bound, and everything after this point is work whose output
// a failed import was always going to discard. Asking inside the artifacts walk
// instead would refuse the same inputs after every earlier node had rendered, and
// would refuse them one entry at a time.
//
// It carries no plugin-resolution guard, for the reason the authored-text
// readings beside it carry none: nothing about a library reference depends on a
// plugin, so a render that resolved none still owes these refusals.
//
// # The order the four are asked in is the order the resolution decides them
//
// The shape of the reference, then the library, then the bundle, then the
// bundle's own file names. Each rule declines an entry whose earlier step already
// failed, so the order is not what keeps one mistake reported once — but it is
// what keeps a build reporting several independent faults in the order an author
// works through them, and it is the order the resolver beneath reached them in.
//
// # What this does NOT reach, stated because an unstated bound reads as coverage
//
// The axis is a node's OWN Recipe. An artifacts block a FeatureRecipe carries
// flows through the same artifacts walk under the host component's node identity,
// and no key here enumerates it — so these rules are not invoked over it, and that
// owner keeps the refusal the resolver makes, which is retained for exactly this
// reason. The shape arm refusing a reference that names no library at all is not
// declared here either: no production path reaches it, and it is retained where it
// is with its own reason recorded.
//
// So what the declaration adds on this owner is a position, a breadth and a
// classification — never a refusal the build did not already make.
//
// # Why each rule is named at its own call rather than walked in a loop
//
// A loop over the four would read as the tidier arrangement and is the wrong one,
// because of what the framework's own coverage read can see: that read resolves a
// call to a declaration and follows nothing through a value, so a check reached
// through a slice element is attributable to no call site. The placement table
// would then report four declared rules as invoked by nothing, with nothing
// saying which four — an instrument whose subject is where a rule is enforced,
// made blind to the rules this declares.
//
// The cancellation signal is the caller's own, so a long walk over a large graph
// stops within one node of the caller asking it to.
func runArtifactsEntryImportRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates artifactsEntryImportAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the artifacts entries could not be checked for a library import the compiler cannot resolve")
	}

	var found stageFindings
	objections, err := constraint.RunOnNodeArtifactsEntries(
		ctx.Err, coordinates, coordinates, view, ArtifactsEntryImportIsWellShaped,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(ArtifactsEntryImportIsWellShaped.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnNodeArtifactsEntries(
		ctx.Err, coordinates, coordinates, view, ArtifactsEntryNamesADeclaredLibrary,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(ArtifactsEntryNamesADeclaredLibrary.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnNodeArtifactsEntries(
		ctx.Err, coordinates, coordinates, view, ArtifactsEntryNamesADeclaredBundle,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(ArtifactsEntryNamesADeclaredBundle.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnNodeArtifactsEntries(
		ctx.Err, coordinates, coordinates, view, ArtifactsEntryBundleFilesStayUnderTheirKey,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(ArtifactsEntryBundleFilesStayUnderTheirKey.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "artifacts entries whose library import the compiler cannot resolve"))
}

// recipeImportFieldAxes is the axis pair every rule over a node's own authored
// spec-root import is invoked once per: the node set, and the spec-root fields each
// node's Recipe supplies by `$import:`.
//
// Naming both together is what makes the inner one un-skippable: a value supplying
// nodes but no field enumeration does not compile here, so these rules cannot be
// invoked over an empty subject set by a caller that merely forgot one axis — and
// a rule invoked zero times reports exactly what a rule that ran and approved
// reports.
//
// It is one interface for both import fields rather than one per field, because the
// pair it names is the coordinate rather than the rule: the enumeration presents what
// the document writes, and which field a rule is about is settled by the facts that
// rule reads. A second declaration with the same method set would be a copy agreeing
// on the day it was written, and would let the two runners come to be invoked over
// different axes with nothing comparing them.
type recipeImportFieldAxes interface {
	constraint.NodeEnumerator
	constraint.RecipeImportFieldEnumerator
}

// runValuesMappingImportRule invokes the rules declared over the values-mapping
// library import a node's own Recipe writes, and returns what they raised as the
// render's halt.
//
// It runs before anything renders, which is where the question belongs: the
// reference and the resolved library set are both complete once the Recipe is
// bound, and everything after this point is work whose output a failed import was
// always going to discard. Asking where the import is resolved instead would refuse
// the same input after every earlier node had rendered.
//
// It carries no plugin-resolution guard, for the reason the authored-text readings
// beside it carry none: nothing about a library reference depends on a plugin, so a
// render that resolved none still owes these refusals.
//
// # The order the two are asked in is the order the resolution decides them
//
// The shape of the reference, then the entry inside the library it names. The
// second declines a field whose library was not found, so the order is not what
// keeps one mistake reported once — but it is what keeps a build reporting several
// independent faults in the order an author works through them, and it is the order
// the resolution beneath reaches them in.
//
// # What this does NOT reach, stated because an unstated bound reads as coverage
//
// The axis is a node's OWN Recipe. A values mapping a FeatureRecipe carries reaches
// the same resolution through its own consumption site, and no key here enumerates
// it — so these rules are not invoked over it, and that owner keeps the refusal
// the resolution makes, which is retained for exactly this reason.
//
// Nor does the axis reach a reference lifted out of a library entry's own body. An
// entry whose body is itself a field-root `$import:` re-enters the resolution with
// a target the consuming Recipe never wrote, and a rule over authored text cannot
// see such a target at all — so every fault a nested target can raise is left to
// the refusal beneath, whatever this declares about the authored reference.
//
// The condition raised for a library the set does not hold is not declared here
// either, and the reason is reachability rather than scope: an authored reference
// naming a library nothing declares is refused as the Release's dependencies are
// resolved, before any render begins, so a rule over it at this stage could not be
// invoked from a build at all.
//
// So what the declaration adds on this owner is a position and a classification —
// never a refusal the build did not already make.
//
// # Why each rule is named at its own call rather than walked in a loop
//
// A loop over the two would read as the tidier arrangement and is the wrong one,
// because of what the framework's own coverage read can see: that read resolves a
// call to a declaration and follows nothing through a value, so a check reached
// through a slice element is attributable to no call site. The placement table
// would then report two declared rules as invoked by nothing, with nothing saying
// which two — an instrument whose subject is where a rule is enforced, made blind
// to the rules this declares.
//
// The cancellation signal is the caller's own, so a long walk over a large graph
// stops within one node of the caller asking it to.
func runValuesMappingImportRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates recipeImportFieldAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the values-mapping imports could not be checked for an import the compiler cannot resolve")
	}

	var found stageFindings
	objections, err := constraint.RunOnNodeRecipeImportFields(
		ctx.Err, coordinates, coordinates, view, ValuesMappingImportIsWellShaped,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(ValuesMappingImportIsWellShaped.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnNodeRecipeImportFields(
		ctx.Err, coordinates, coordinates, view, ValuesMappingImportNamesADeclaredEntry,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(ValuesMappingImportNamesADeclaredEntry.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "values-mapping imports the compiler cannot resolve"))
}

// runWorkloadImportRule invokes the rules declared over the workload library import
// a node's own Recipe writes, and returns what they raised as the render's halt.
//
// It runs before anything renders, which is where the question belongs: the reference
// and the resolved library set are both complete once the Recipe is bound, and
// everything after this point is work whose output a failed import was always going
// to discard. Asking where the import is resolved instead would refuse the same input
// after every earlier node had rendered — and on this axis later still than for the
// values mapping beside it, because a workload is resolved after it.
//
// It carries no plugin-resolution guard, for the reason the authored-text readings
// beside it carry none: nothing about a library reference depends on a plugin, so a
// render that resolved none still owes these refusals.
//
// # The order the two are asked in is the order the resolution decides them
//
// The shape of the reference, then the entry inside the library it names. The second
// declines a field whose library was not found, so the order is not what keeps one
// mistake reported once — but it is what keeps a build reporting several independent
// faults in the order an author works through them, and it is the order the
// resolution beneath reaches them in.
//
// # What this does NOT reach, stated because an unstated bound reads as coverage
//
// The axis is a node's OWN Recipe. A workload a FeatureRecipe carries reaches the
// same resolution through a synthesized Recipe on the node's own consumption site,
// and no key here enumerates it — so these rules are not invoked over it, and that
// owner keeps the refusal the resolution makes, which is retained for exactly this
// reason.
//
// Nor does the axis reach a reference lifted out of a library entry's own body. An
// entry whose body is itself a field-root `$import:` re-enters the resolution with a
// target the consuming Recipe never wrote, and a rule over authored text cannot see
// such a target at all — so every fault a nested target can raise is left to the
// refusal beneath, whatever this declares about the authored reference.
//
// The condition raised for a library the set does not hold is not declared here
// either, and the reason is reachability rather than scope: an authored reference
// naming a library nothing declares is refused as the Release's dependencies are
// resolved, before any render begins, so a rule over it at this stage could not be
// invoked from a build at all.
//
// So what the declaration adds on this owner is a position and a classification —
// never a refusal the build did not already make.
//
// # Why each rule is named at its own call rather than walked in a loop
//
// A loop over the two would read as the tidier arrangement and is the wrong one,
// because of what the framework's own coverage read can see: that read resolves a
// call to a declaration and follows nothing through a value, so a check reached
// through a slice element is attributable to no call site. The placement table would
// then report two declared rules as invoked by nothing, with nothing saying which two
// — an instrument whose subject is where a rule is enforced, made blind to the rules
// this declares.
//
// The cancellation signal is the caller's own, so a long walk over a large graph
// stops within one node of the caller asking it to.
func runWorkloadImportRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates recipeImportFieldAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the workload imports could not be checked for an import the compiler cannot resolve")
	}

	var found stageFindings
	objections, err := constraint.RunOnNodeRecipeImportFields(
		ctx.Err, coordinates, coordinates, view, WorkloadImportIsWellShaped,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(WorkloadImportIsWellShaped.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnNodeRecipeImportFields(
		ctx.Err, coordinates, coordinates, view, WorkloadImportNamesADeclaredEntry,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(WorkloadImportNamesADeclaredEntry.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "workload imports the compiler cannot resolve"))
}

type authoredLocalsAxes interface {
	constraint.NodeEnumerator
	constraint.LocalsKeyEnumerator
	constraint.AttachmentEnumerator
	constraint.AttachmentLocalsKeyEnumerator
	constraint.BoundaryEnumerator
	constraint.BoundaryAttachmentEnumerator
	constraint.BoundaryAttachmentLocalsKeyEnumerator
}

// runAuthoredLocalsRule invokes the rules declared over the text a Recipe wrote
// for each of its locals, and returns what they raised as the render's halt.
//
// It runs before anything is evaluated, which is where the question belongs: a
// reference these rules refuse resolves through the missing-key policy to an empty
// string, so the value a refusal exists to prevent is exactly the one that would be
// produced. Asking afterwards would mean asking about output already written from
// a segment the author never supplied.
//
// # Two identities, one body, and both are asked
//
// The two faults a locals reference can carry have separate fixes and therefore
// separate identities — a sibling declared below its reader is an ordering fault, a
// key the block never declares is a naming one — so they are two declared rules.
// Both are asked over the same axis, and an entry raises at most one of them,
// because the shared classification names the first offending reference together
// with the fault it has.
//
// # Every offending entry is reported, not the first
//
// The rules are invoked once per local, so a block that reaches outside what it may
// read in three entries raises three objections and an author corrects all three
// from one build. That is wider than the evaluation-time refusal beneath this,
// which aborts the block at its first offender — and each objection carries its own
// position, the Recipe and the authored key inside it, which is why they are not
// folded into one message.
//
// # Three owners, because the rule has three and not one
//
// A locals block is authored on three documents — a node's own Recipe, the
// FeatureRecipe an attachment binds on a node, and the FeatureRecipe a
// boundary-scope attachment binds — and each is reached by its own coordinate. The
// contract is identical at all three and the decision is one shared classification,
// so what differs is only the axis a rule is invoked over and the document a
// finding is positioned at. Both are exactly what a declared rule needs, which is
// why there are three pairs here rather than one pair over a widened axis: no
// node-rooted key can name a local authored against a boundary, and a node-rooted
// key alone cannot tell one attachment's block from another's.
//
// # What this does NOT reach, stated because an unstated bound reads as coverage
//
// The rules read a locals ENTRY against its own block's author order. A template on
// another surface that reads .locals — a provides entry, a Recipe's source
// coordinate — is decided from the block's fully resolved key set, which is a later
// product than this stage holds, so those refusals stay with the evaluation-time
// path and are not declared here. The block a Recipe resolves for a source
// coordinate at lock time is refused by its own walk, outside this pipeline
// entirely.
//
// The evaluation-time refusals beneath these rules are retained rather than
// replaced. They share this rule's decision rather than re-implementing it, and
// they abort a block at its first offender where these report every offending entry
// — so what the declaration adds is a position and a breadth, never a refusal the
// build did not already make.
//
// The cancellation signal is the caller's own, so a long walk over a large graph
// stops within one node of the caller asking it to.
func runAuthoredLocalsRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates authoredLocalsAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the locals entries could not be checked for reading a sibling they cannot")
	}
	// Each rule is named at its own call site rather than iterated over as a list.
	// That is not style: the derivation that reports which declared rules a build
	// invokes reads the check named at a traversal call, so a loop variable makes
	// both of these invisible to it — and a rule the derived surface cannot see
	// reads there exactly as a rule nothing invokes.
	var found stageFindings
	objections, err := constraint.RunOnNodeLocalsKeys(
		ctx.Err, coordinates, coordinates, view, LocalsEntryReadsNoLaterSibling,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(LocalsEntryReadsNoLaterSibling.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnNodeLocalsKeys(
		ctx.Err, coordinates, coordinates, view, LocalsEntryReadsOnlyDeclaredSiblings,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(LocalsEntryReadsOnlyDeclaredSiblings.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	// The block the FeatureRecipe an attachment binds on a node declares. It is a
	// separate axis rather than the same one reached differently: the block is
	// authored on the FeatureRecipe, and two attachments on one node write theirs
	// with no knowledge of each other.
	objections, err = constraint.RunOnNodeAttachmentLocalsKeys(
		ctx.Err, coordinates, coordinates, coordinates, view,
		AttachmentLocalsEntryReadsNoLaterSibling,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentLocalsEntryReadsNoLaterSibling.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnNodeAttachmentLocalsKeys(
		ctx.Err, coordinates, coordinates, coordinates, view,
		AttachmentLocalsEntryReadsOnlyDeclaredSiblings,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentLocalsEntryReadsOnlyDeclaredSiblings.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	// The block a boundary-scope attachment's FeatureRecipe declares. The boundary
	// set is walked rather than the node set, because such an attachment is written
	// once and reaches every component the boundary holds — so a node-rooted walk
	// would ask about one authored block once per component, and not at all for a
	// boundary holding none.
	objections, err = constraint.RunOnBoundaryAttachmentLocalsKeys(
		ctx.Err, coordinates, coordinates, coordinates, view,
		BoundaryAttachmentLocalsEntryReadsNoLaterSibling,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryAttachmentLocalsEntryReadsNoLaterSibling.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnBoundaryAttachmentLocalsKeys(
		ctx.Err, coordinates, coordinates, coordinates, view,
		BoundaryAttachmentLocalsEntryReadsOnlyDeclaredSiblings,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryAttachmentLocalsEntryReadsOnlyDeclaredSiblings.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "locals entries that read a sibling they cannot"))
}

// authoredTemplateFieldAxes is the axis set the rules over an authored template
// field on a boundary-declared attachment are invoked once per: the boundary set,
// the attachments each boundary declares, and the template fields each of those
// attachments' FeatureRecipes writes.
//
// It is a fourth set beside the three above rather than more members of any of
// them, for the reason the locals and provides sets are their own: these rules
// read text an author wrote, which is there whether a plugin was ever loaded or
// not, so folding them into the plugin-report set would put them behind that
// set's resolution guard — and a rule skipped by a guard reports exactly what a
// rule that ran and approved reports. It is separate from the locals set because
// the axes are separate: that one enumerates the keys of one block, this one the
// template-bearing fields of a whole document.
//
// Naming all three axes together is what makes the innermost one
// un-skippable: a value supplying boundaries and attachments but no field
// enumeration does not compile here, so these rules cannot be invoked over an
// empty subject set by a caller that merely forgot one axis.
type authoredTemplateFieldAxes interface {
	constraint.BoundaryEnumerator
	constraint.BoundaryAttachmentEnumerator
	constraint.BoundaryAttachmentTemplateFieldEnumerator
}

// runAuthoredTemplateFieldRule invokes the rules declared over the inline
// template fields a boundary-declared attachment's FeatureRecipe writes, and
// returns what they raised as the render's halt.
//
// It runs before anything is evaluated, which is what the rules read for: the
// value a refused template would produce is never produced, so the authored text
// is the only input that can carry the question. It carries no plugin-resolution
// guard, for the reason the two authored-text readings above carry none.
//
// # One declaration per field, one rule per fault
//
// The rules are invoked once per template field, so a FeatureRecipe reaching
// outside its scope in three of its fields raises three objections and an author
// corrects all three from one build. Each carries its own position — the
// FeatureRecipe, and the authored field inside it — which is why they are not
// folded into one message: a position is something an author navigates to, and a
// single message naming three of them can be navigated to none.
//
// Both rules over the axis are asked, because they are separate findings with
// separate remedies: one names a pillar that exists for the per-component path
// and carries nothing here, which the author rewrites against the boundary
// pillars; the other names a reference that exists nowhere, which no rewriting
// against a scope will fix. A field declining the first is reported by the second
// and never by neither.
//
// # What this does NOT reach, stated because an unstated bound reads as coverage
//
// The axis is the attachments a BOUNDARY declares. A FeatureRecipe declaring the
// boundary scope is dispatched to the same surface when its attachment was
// declared on a COMPONENT instead, and no boundary key enumerates that
// attachment — so the rules are not invoked over it. That owner keeps the
// refusal the render makes at dispatch, which is retained for exactly this reason
// and shares this rule's decision rather than re-implementing it. The set of
// fields is the inline ones: content imported from a file or a library is read
// when the render reaches it and is not authored in this document.
//
// So what the declaration adds is a position and a breadth on one owner, never
// a refusal the build did not already make.
//
// The cancellation signal is the caller's own, so a long walk over a large
// Release stops within one boundary of the caller asking it to.
func runAuthoredTemplateFieldRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates authoredTemplateFieldAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the template fields could not be checked for reaching outside the context they are evaluated against")
	}
	var found stageFindings
	objections, err := constraint.RunOnBoundaryAttachmentTemplateFields(
		ctx.Err, coordinates, coordinates, coordinates, view,
		BoundaryAttachmentTemplateReadsNoPerComponentPillar,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryAttachmentTemplateReadsNoPerComponentPillar.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnBoundaryAttachmentTemplateFields(
		ctx.Err, coordinates, coordinates, coordinates, view,
		BoundaryAttachmentTemplateReadsOnlyDefinedReferences,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryAttachmentTemplateReadsOnlyDefinedReferences.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "template fields that reach outside the context they are evaluated against"))
}

// authoredPathTemplateAxes is the axis set the rules over an authored path
// template are invoked once per: the boundary set a Release declares, the path
// fields each of those boundaries writes, and the path fields the Release's
// component entries write on the entries themselves.
//
// It is a fifth set beside the four above rather than more members of any of
// them, for the reason the locals, provides and template-field sets are their
// own: these rules read text an author wrote, which is there whether a plugin was
// ever loaded or not, so folding them into the plugin-report set would put them
// behind that set's resolution guard — and a rule skipped by a guard reports
// exactly what a rule that ran and approved reports. It is separate from the
// template-field set because the axes are separate: that one enumerates the
// template fields of a FeatureRecipe an attachment binds, this one the path
// fields a Release writes, and a value satisfying one does not satisfy the other.
//
// Naming the axes together is what makes each un-skippable: a value supplying
// boundaries but no field enumeration, or the scope's fields but not the
// component entries', does not compile here, so these rules cannot be invoked
// over an empty subject set by a caller that merely forgot one axis.
type authoredPathTemplateAxes interface {
	constraint.BoundaryEnumerator
	constraint.BoundaryPathTemplateFieldEnumerator
	constraint.BoundaryComponentPathTemplateFieldEnumerator
}

// runAuthoredPathTemplateRule invokes the rules declared over the path templates
// a Release writes — on each boundary, and on each component entry inside one —
// and returns what they raised as the render's halt.
//
// It runs before anything is evaluated, which is what the rules read for: a
// reference these rules refuse is one whose value is never produced, so the
// authored text is the only input that can carry the question. It carries no
// plugin-resolution guard, for the reason the three authored-text readings above
// carry none.
//
// # One declaration per field, one rule per fault
//
// The rules are invoked once per path template, so a Release reaching outside
// what a scope may name in both of its fields, or in the fields of several of its
// component entries, raises one objection for each and an operator corrects them
// all from one build. That is wider than the evaluation-time refusal beneath
// this, which stops at the first template it reaches — and each objection
// carries its own position, the key inside the Release document the template was
// written under, which is why they are not folded into one message: a position
// is something an operator navigates to, and a single message naming several can
// be navigated to none. The scope's findings and the component entries' are
// joined into one halt for the same reason.
//
// Both rules over the axis are asked, because they are separate findings with
// separate remedies: one names a variable this surface does not offer, which the
// operator rewrites against the ones it does; the other names a key beneath a
// variable that is offered, which is a typo. A field declining the first is
// reported by the second and never by neither.
//
// # Filed under the operator's category
//
// Every template these rules read is written in the Release, on a boundary or on
// a component entry, so each finding is the operator's to correct and the halt is
// filed as [cerrors.OpsError] through [objectionsAsOpsHalt]. The evaluation
// beneath files its refusals of the same text under the same category, so the
// category an author is told does not depend on which of the two caught the
// reference.
//
// # What this does NOT reach, stated because an unstated bound reads as coverage
//
// The default this package supplies where neither a scope nor a component entry
// writes a template is not authored text at all, so it is not enumerated. It
// keeps the refusal the render makes when it evaluates the template, which is
// retained for that reason, and for a render holding no Release document for the
// axes to walk, and shares these rules' decision rather than re-implementing it.
//
// So what the declaration adds is a position and a breadth, never a refusal the
// build did not already make.
//
// The cancellation signal is the caller's own, so a long walk over a large
// Release stops within one boundary of the caller asking it to.
func runAuthoredPathTemplateRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates authoredPathTemplateAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the path templates could not be checked for reaching outside the context they are evaluated against")
	}
	var found stageFindings
	objections, err := constraint.RunOnBoundaryPathTemplateFields(
		ctx.Err, coordinates, coordinates, view,
		BoundaryPathTemplateReadsOnlyAdmittedFields,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryPathTemplateReadsOnlyAdmittedFields.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnBoundaryPathTemplateFields(
		ctx.Err, coordinates, coordinates, view,
		BoundaryPathTemplateReadsOnlyDefinedKeys,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryPathTemplateReadsOnlyDefinedKeys.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnBoundaryComponentPathTemplateFields(
		ctx.Err, coordinates, view,
		BoundaryComponentPathTemplateReadsOnlyAdmittedFields,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryComponentPathTemplateReadsOnlyAdmittedFields.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnBoundaryComponentPathTemplateFields(
		ctx.Err, coordinates, view,
		BoundaryComponentPathTemplateReadsOnlyDefinedKeys,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryComponentPathTemplateReadsOnlyDefinedKeys.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	return cmp.Or(selfReportRefusalOf(view), objectionsAsOpsHalt(found.halting, "path templates that reach outside the context they are evaluated against"))
}

// omitsProviderAxes is the axis set the rules over a document declaring omit
// entries are invoked once per: the node set, the attachments each node carries,
// the boundary set, and the attachments each boundary declares.
//
// It names all four together, and that grouping is what makes each owner
// structurally un-skippable: a value supplying the node axes and not the boundary
// ones does not compile here, so a caller cannot leave one owner's rule invoked
// zero times — which reports exactly what a rule that ran and approved reports.
type omitsProviderAxes interface {
	constraint.NodeEnumerator
	constraint.AttachmentEnumerator
	constraint.BoundaryEnumerator
	constraint.BoundaryAttachmentEnumerator
}

// runOmitsProviderRule invokes the rules declared over a document that declares
// omit entries rendered by a provider that does not declare it honours them, and
// returns what they raised as the render's halt.
//
// # Before anything renders
//
// It runs here because every fact the rules read is complete here: the documents
// are bound, and each provider's claim is part of its self-description. Asked
// later, the refusal would arrive after earlier nodes had rendered, and an
// attachment's would arrive after its host had; asked here, no source is rendered
// and no guest is handed an entry it would ignore. It is asked after every other
// refusal this stage makes, so a build carrying one of those faults as well reports
// that one first.
//
// # Three owners, because the list has three
//
// An omits list is authored on a node's Recipe, on the FeatureRecipe an attachment
// binds on a node, and on the FeatureRecipe an attachment declared on a boundary
// binds, and each renders through its own provider. Each is reached by its own
// coordinate, so there is one declared rule per owner, each named at its own call:
// the derivation that reports which declared rules a build invokes reads the check
// named at a traversal call, and a loop variable would hide all three from it.
//
// It carries no plugin-resolution guard. The claim is read through the render's
// own engine resolution, as the cross-boundary reading below reads its claim, and a
// binding that resolves to nothing leaves the rules silent rather than refusing,
// so a render with nothing to resolve owes nothing here.
//
// Every offending document is reported rather than the first, because each rule is
// invoked once per instance of its owner. The cancellation signal is the caller's
// own.
func runOmitsProviderRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates omitsProviderAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the documents declaring omits could not be checked against the provider that renders them")
	}
	var found stageFindings
	objections, err := constraint.RunOnNodes(
		ctx.Err, coordinates, view, OmitsProviderHonoursTheEntries,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(OmitsProviderHonoursTheEntries.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnNodeAttachments(
		ctx.Err, coordinates, coordinates, view, AttachmentOmitsProviderHonoursTheEntries,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AttachmentOmitsProviderHonoursTheEntries.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	objections, err = constraint.RunOnBoundaryAttachments(
		ctx.Err, coordinates, coordinates, view, BoundaryAttachmentOmitsProviderHonoursTheEntries,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryAttachmentOmitsProviderHonoursTheEntries.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}

	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "documents declaring omits whose provider does not honour them"))
}

// runComponentsProviderRule invokes the rule declared over a Recipe that declares
// components rendered by a provider that does not declare it sorts its render into
// them, and returns what it raised as the render's halt.
//
// It runs before anything renders and carries no plugin-resolution guard, for the
// reasons the omits rules beside it do. A FeatureRecipe declares no components, so
// there is one owner and one rule. Every offending node is reported.
func runComponentsProviderRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates constraint.NodeEnumerator,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the Recipes declaring components could not be checked against the provider that renders them")
	}
	var found stageFindings
	objections, err := constraint.RunOnNodes(ctx.Err, coordinates, view, ComponentsProviderSortsItsRender)
	if err != nil {
		return err
	}
	if unrouted := found.record(ComponentsProviderSortsItsRender.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "Recipes declaring components whose provider does not sort its render into them"))
}

// boundaryArtifactsProviderAxes is the axis pair the rule over a Recipe declaring
// files for its boundary's shared output is invoked once per: the node set, and the
// position each node's Recipe writes its boundary block at.
//
// Naming both together is what makes the inner one un-skippable: a value supplying
// nodes but no position enumeration does not compile here, so the rule cannot be
// invoked over an empty subject set by a caller that merely forgot one axis — and a
// rule invoked zero times reports exactly what a rule that ran and approved reports.
type boundaryArtifactsProviderAxes interface {
	constraint.NodeEnumerator
	constraint.RecipeBoundaryBlockEnumerator
}

// runBoundaryArtifactsProviderRule invokes the rule declared over a Recipe that
// declares files for its boundary's shared output rendered by a provider that does
// not declare it accepts them, and returns what it raised as the render's halt.
//
// It runs before anything renders, for the reason the omits rules beside it do:
// every fact it reads is complete once the documents are bound and each provider
// has described itself, and asked later the refusal would arrive after earlier
// nodes had rendered. A FeatureRecipe carries no such block, so there is one owner
// and one rule.
//
// It carries no plugin-resolution guard: a binding that resolves to nothing leaves
// the rule silent rather than refusing, so a render with nothing to resolve owes
// nothing here. Every offending node is reported rather than the first.
func runBoundaryArtifactsProviderRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates boundaryArtifactsProviderAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the Recipes declaring boundary artifacts could not be checked against the provider that renders them")
	}
	var found stageFindings
	objections, err := constraint.RunOnNodeRecipeBoundaryBlocks(
		ctx.Err, coordinates, coordinates, view, BoundaryArtifactsProviderAcceptsTheFiles,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryArtifactsProviderAcceptsTheFiles.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(found.halting, "Recipes declaring boundary artifacts whose provider does not accept them"))
}

// crossBoundaryLinkAxis is the axis the rule over a connection's two rendering
// providers is invoked once per: the connection set the finalised graph carries.
//
// It is named as its own interface rather than folded into the plugin-report set
// because the two are guarded differently. That set is skipped for a render given
// no plugin resolution, since every fact in it comes from a plugin describing
// itself; this rule reads a provider's capability claim through the render's own
// engine resolution, which a render either has or does not, and it reports an
// advisory rather than refusing a build — so a guard that silenced it would
// silence a finding no build depends on being absent.
type crossBoundaryLinkAxis interface {
	constraint.EdgeEnumerator
}

// runCrossBoundaryLinkProviderRule invokes the rule declared over the two
// providers a connection's ends render through, and returns what it raised as
// warnings on the render's own stream.
//
// It is asked at this stage because that is where its facts are complete: both
// ends' rendering providers and both ends' capability claims are settled once
// every plugin the render reaches has described itself, and nothing later changes
// either. Asking after the assembly instead would report the same finding about
// output that had already been produced under it.
//
// # It returns warnings rather than an error, and that is the declaration
//
// The rule declares itself advisory: a connection spanning two providers carries
// the scalar value the injection contract pipes, so the emitted output works and
// the build has no reason to stop. This runner carries both the warning stream
// and the halt, and what the rule raised reaches the one its declared severity
// names, so the build stops on this rule only if its declaration says it should.
//
// What comes back is the advisory itself rather than a line of text, so the
// finding reaches a consumer that renders nothing — an editor asking which
// authored key a connection's provider seam sits on reads a field rather than
// parsing a position back out of a sentence.
//
// Every offending connection is reported rather than the first, because the rule
// is invoked once per connection: a composition wiring three connections across a
// provider seam tells the author about all three from one build, each positioned
// at the site the connection was authored in.
//
// The cancellation signal is the caller's own, so a walk over a large connection
// set stops within one connection of the caller asking it to.
func runCrossBoundaryLinkProviderRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates crossBoundaryLinkAxis,
) ([]Diagnostic, error) {
	if view == nil {
		return nil, nil
	}
	if coordinates == nil {
		return nil, incompleteInputsHalt(cerrors.SourceLocation{},
			"the connections could not be checked for ends that render through two providers")
	}
	var found stageFindings
	objections, err := constraint.RunOnEdges(
		ctx.Err, coordinates, view, CrossBoundaryLinkEndsShareOneProvider,
	)
	if err != nil {
		return nil, err
	}
	if unrouted := found.recordAdvising(CrossBoundaryLinkEndsShareOneProvider.Severity, objections); unrouted != nil {
		return nil, cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	return objectionsAsAdvisories(found.advisories), cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(
		found.halting, "connections whose ends render through two providers",
	))
}
