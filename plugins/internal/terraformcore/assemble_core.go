// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package terraformcore

import (
	"fmt"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// RootConfigFileName is the output filename of the root configuration the
// terraform assembler emits at a boundary: one `module` block per component
// rendered there, each pointing at the sub-directory that component's own files
// sit in.
//
// Terraform loads every .tf file in a directory, so the name is free; it follows
// the `aggrega.<what-it-is>.tf` shape [ProvenanceFileName] uses, which marks the
// file as one the compiler writes rather than one an author edits by hand. The one
// emitted name Terraform's own contract fixes — [OverrideFileName], which is
// treated as an override only because of how it is spelled — is spelled the way
// that contract requires and is not a precedent for a name Terraform leaves open.
const RootConfigFileName = "aggrega.modules.tf"

// ModulesDirName is the directory each component's own files sit under, one
// sub-directory per component, beneath the root configuration that declares
// them. It is Terraform's own name for the place a configuration keeps the
// modules it composes: the standard module structure places nested modules in a
// `modules/` sub-directory.
//
// The assembler reports this to the host as the segment to nest per-node output
// under, and composes the same value into each `module` block's source path, so
// the block and the directory it points at cannot drift.
const ModulesDirName = "modules"

// RootComponent is one component contributing to a boundary's root
// configuration: the component's identifier, the deployment wave the component's
// containing boundary declared, and the component's rendered values.
//
// The wave travels per component rather than once for the whole boundary because
// contributors from several boundaries can be composed into one root, each
// carrying its own wave — which is precisely the case in which the ordering has
// anything to express.
//
// The values travel here because the root configuration is the position the
// engine evaluates. A module's own directory is loaded as a child, and a value
// placed beside the module's files reaches it as a datum rather than as an
// expression — so a value written as an interpolation would arrive as its own
// literal text. Carried into the `module` block instead, the same value arrives
// where the engine resolves it.
type RootComponent struct {
	// ID is the component's identifier. It attributes a refusal to something the
	// author can find; it does not name the component's `module` block, because a
	// contributor that is not one of the graph's own components carries a dispatch
	// identity here that no module name accepts.
	ID string
	// OutputDirectory is the directory this contributor's own files sit in,
	// relative to this configuration, as reported by whatever placed them. Both
	// the `module` block's source and its name derive from it, so the block and
	// the directory it points at cannot drift.
	//
	// It is read rather than composed from [ModulesDirName] and the identifier
	// above. A contributor placed inside another contributor's position sits
	// deeper than one directory below this configuration, and a source composed
	// from an identifier alone would name a directory holding none of its files —
	// which Terraform accepts in silence, because a module whose directory holds
	// no top-level configuration file is an empty module rather than an error.
	OutputDirectory string
	// SyncWave is the deployment wave the component inherited from its boundary
	// (default 0; negative permitted).
	SyncWave int
	// Values holds the component's rendered values, each becoming one argument
	// of the component's `module` block. The keys arrive in the order the caller
	// fixed and are emitted in that order, so nothing here re-sorts them.
	Values types.OrderedMap[any]
}

// AssembleRoot returns the root configuration for one boundary: a single file
// declaring each contributing component as a `module` block whose source is that
// component's own sub-directory under [ModulesDirName], carrying the ordering the
// components' declared deployment waves express.
//
// The layout is what makes cross-component ordering expressible at all. A
// Terraform dependency graph is per-configuration, so components emitted into
// separate directories are separate graphs with no relationship to each other,
// and no reference or `depends_on` can span them. One root composing each
// component as a child module puts every component in one graph.
//
// Ordering. A component in a later wave declares a `depends_on` naming every
// component of the immediately-preceding populated wave, so the engine completes
// its actions on the earlier wave before it begins the later one;
// [waveDependencies] holds the rule in full, including what the ordering does and
// does not promise. A boundary with fewer than two populated waves declares no
// `depends_on` at all, so a boundary where no wave was declared emits the bytes it
// would emit if the wave expressed no ordering.
//
// Inputs. Each component's values become the arguments of that component's
// `module` block, one argument per value, encoded by [ModuleArgumentExpression].
// A value is therefore an expression the engine evaluates rather than a datum it
// reads, which is what lets a value written as an interpolation — a pointer the
// Recipe supplies and nothing resolves ahead of time — reach a position where the
// engine can resolve it. Within a block the order is `source`, then the arguments
// in the order the values arrive, then `depends_on`: an argument binds an input
// the module declares, while `depends_on` is one of the engine's own meta
// arguments, so the block reads as the module's own inputs followed by the
// ordering imposed on it from outside.
//
// components arrive in the order the host lists the boundary's contributors and
// are emitted in that order, so identical input produces byte-identical output.
// The returned files are in emission order for the same reason — a map keyed by
// path would put the guest's output order at the mercy of Go's map iteration. A
// component whose identifier does not fit Terraform's grammar for a module name
// is mapped into it by [ModuleName]; when two components map onto one name the
// result is ambiguous, so this returns an error naming both rather than emitting a
// configuration Terraform would reject. A value whose key falls outside the
// grammar for an argument name is refused instead of mapped, because an
// argument's name must match the input variable it binds — see
// [ValidModuleArgumentName].
//
// AssembleRoot applies the refusal of a reference to a module the root does not
// declare that [AssembleRootIn] states, with no root path or edge to name.
func AssembleRoot(components []RootComponent) ([]rendercore.RenderedFile, error) {
	return AssembleRootIn(components, RootScope{})
}

// RootScope is what names the root configuration being assembled to a reader: the
// path it lands at and the graph's uses edges, which let a refusal of a reference
// to a module this root does not declare say which edge it follows.
type RootScope struct {
	// Path is the evaluated output path of this root configuration.
	Path string
	// Edges is every uses edge of the graph; either end may render in another root.
	Edges []rendercore.RenderEdge
}

// AssembleRootIn is [AssembleRoot] for a root whose scope is known. Beyond what
// [AssembleRoot] states, it refuses a module input that reads
// `module.<name>.<output>` where this root declares no module of that name, once,
// naming every such reference. Terraform resolves a reference only against the
// modules its own configuration declares, and a producer's Recipe writes the
// outputs it provides as a reference valid inside the root declaring it, so a
// consumer rendered into another root configuration would otherwise build into a
// root the engine refuses. A reference the engine resolves elsewhere (a variable,
// a data source, a resource) and an expression that does not parse are not
// judged here.
func AssembleRootIn(components []RootComponent, scope RootScope) ([]rendercore.RenderedFile, error) {
	moduleNames := make([]string, len(components))
	claimedBy := make(map[string]string, len(components))
	for i, c := range components {
		// A contributor with no reported position cannot be declared: every
		// candidate source would be wrong rather than merely imprecise. This
		// configuration's own directory would make the block reference the
		// configuration that declares it, and a position composed from the
		// identifier would name a directory holding none of this contributor's
		// files — which Terraform reads as an empty module and accepts in silence,
		// so the configuration would be reported valid while nothing this
		// contributor rendered was ever read. Refusing names the one thing that
		// would have to change.
		//
		// Both refusals here name a contributor by the DIRECTORY its files sit in
		// rather than by the identifier it arrives under, and that is a correctness
		// point rather than a stylistic one. A contributor that is not one of the
		// graph's own components arrives under a dispatch identity the compiler
		// built for its own routing, which no author ever wrote and which opens and
		// joins with characters a path refuses — so quoting it would put a marker in
		// front of a reader who has no way to look it up. The directory is composed
		// entirely of names the author did write, and it locates the files as well
		// as identifying them.
		if c.OutputDirectory == "" {
			return nil, fmt.Errorf("a contributor to this boundary's root configuration reports no directory its own files sit in, so no module block can be written for it: a module's source has to name the directory holding that module's configuration files")
		}
		name := ModuleName(moduleNameBasis(c.OutputDirectory))
		if first, taken := claimedBy[name]; taken {
			return nil, fmt.Errorf("the contributors whose files sit in %q and %q both name the Terraform module %q in this boundary; a module name is unique within a configuration, so rename one of them", first, c.OutputDirectory, name)
		}
		claimedBy[name] = c.OutputDirectory
		moduleNames[i] = name
	}
	// Encode every argument before writing any of them, so a value that cannot
	// be written refuses the whole boundary rather than leaving a half-built
	// configuration behind.
	arguments := make([][]moduleArgument, len(components))
	for i, c := range components {
		args, err := moduleArguments(c)
		if err != nil {
			return nil, err
		}
		arguments[i] = args
	}
	if err := refuseUndeclaredModuleReferences(components, arguments, claimedBy, scope); err != nil {
		return nil, err
	}
	deps := waveDependencies(components, moduleNames)

	var buf strings.Builder
	buf.WriteString("# Root configuration for this boundary. Each component rendered here is one\n")
	buf.WriteString("# module block below, and the directory that block points at holds that\n")
	buf.WriteString("# component's own files. One configuration means one dependency graph, which is\n")
	buf.WriteString("# what lets a reference or a depends_on reach from one component to another.\n")

	for i, c := range components {
		fmt.Fprintf(&buf, "\nmodule %q {\n  source = %q\n", moduleNames[i], moduleSource(c.OutputDirectory))
		// The component's own inputs, one argument per value, before any meta
		// argument. Names are padded to a common width, which is how the engine's
		// own formatter lays out a run of single-line arguments, so a reader
		// diffing the output sees only the values that changed. The blank line
		// above keeps the source path out of that run, which is where the
		// formatter puts it too.
		if len(arguments[i]) > 0 {
			buf.WriteString("\n")
			width := 0
			for _, a := range arguments[i] {
				if len(a.name) > width {
					width = len(a.name)
				}
			}
			for _, a := range arguments[i] {
				fmt.Fprintf(&buf, "  %-*s = %s\n", width, a.name, a.expression)
			}
		}
		// An empty deps means the boundary expresses no ordering at all; an empty
		// entry means this component's wave is the lowest populated one.
		if len(deps) > 0 && len(deps[i]) > 0 {
			fmt.Fprintf(&buf, "\n  %s = [", dependsOnMetaArgument)
			for j, name := range deps[i] {
				if j > 0 {
					buf.WriteString(", ")
				}
				fmt.Fprintf(&buf, "module.%s", name)
			}
			buf.WriteString("]\n")
		}
		buf.WriteString("}\n")
	}

	// Format is left unset: the provider's suffix-to-format classification has one
	// home, in the guest, and every emission path routes its files through it.
	return []rendercore.RenderedFile{{
		Path:    RootConfigFileName,
		Content: []byte(buf.String()),
	}}, nil
}

// moduleSource is the `source` a `module` block carries for a contributor whose
// own files sit in outputDirectory, relative to the configuration this block is
// written in.
//
// Terraform reads a source beginning with `./` or `../` as a local path and
// anything else as a module address to fetch, so the prefix is what makes the
// value name a directory beside this configuration at all.
func moduleSource(outputDirectory string) string {
	return "./" + outputDirectory
}

// moduleNameBasis is the identity a contributor's `module` block is named from,
// derived from the directory that contributor's own files sit in.
//
// The directory is what identifies a contributor here rather than the identifier
// it arrives under, and the reason is that two of the three things a name has to
// be cannot be met by the identifier. A name must be unique within the
// configuration, and a contributor that is not one of the graph's own components
// arrives under a dispatch identity that is unique but that no name alphabet
// accepts. A name must also be stable against the position, since the block and
// the directory it points at are read together. The directory is unique per
// contributor by construction — two contributors sharing one would be writing
// their files over each other — so naming from it satisfies both at once.
//
// The enclosing segment is dropped because it is this target's own word for the
// place a configuration keeps the modules it composes, so it is the same for
// every contributor and contributes nothing to telling them apart. What remains
// is the contributor's position within that place, which is exactly what does.
//
// The result is a basis rather than a name: it may still hold separators and
// other bytes a module name refuses, and [ModuleName] is what maps it into the
// grammar. That mapping is not injective, which is why [AssembleRoot] refuses a
// boundary whose contributors collide rather than emitting a configuration with
// two modules of one name.
func moduleNameBasis(outputDirectory string) string {
	return strings.TrimPrefix(outputDirectory, ModulesDirName+"/")
}

// moduleArgument is one encoded argument of a `module` block: the name it is
// written under and the Terraform expression it carries.
type moduleArgument struct {
	name       string
	expression string
}

// moduleArguments encodes one component's values as the arguments of its
// `module` block, in the order the values arrive.
//
// A key that cannot be written as an argument name is refused, naming the
// component and the key, rather than mapped into the grammar the way a module
// name is: an argument's name must match the input variable it binds, so a
// mapped name would bind a variable the module never declared and the engine
// would reject the configuration for an input that does not exist. Refusing
// here points the author at the value they wrote; mapping would point them at a
// file nobody wrote. [ValidModuleArgumentName] holds the grammar.
func moduleArguments(c RootComponent) ([]moduleArgument, error) {
	if c.Values.Len() == 0 {
		return nil, nil
	}
	out := make([]moduleArgument, 0, c.Values.Len())
	for k, v := range c.Values.All() {
		if !ValidModuleArgumentName(k) {
			return nil, fmt.Errorf("component %q supplies a value named %q, which cannot be written as a Terraform module input: an input name begins with a letter or an underscore and may then carry letters, digits, underscores and dashes. An argument's name is the name of the input variable it binds, so rename the value in the Recipe that produces it", c.ID, k)
		}
		expr, err := ModuleArgumentExpression(v)
		if err != nil {
			return nil, fmt.Errorf("component %q value %q cannot be encoded as a Terraform expression: %w", c.ID, k, err)
		}
		out = append(out, moduleArgument{name: k, expression: expr})
	}
	return out, nil
}

// ModuleName maps a component identifier onto Terraform's grammar for a module
// name: it must begin with a letter or an underscore and may then carry letters,
// digits, underscores and dashes. A component identifier is a dot-joined path of
// names, each of which may hold letters, digits, underscores and dashes — so the
// two things that can fall outside the grammar are the dot that joins a nested
// component's path and a leading digit or dash.
//
// Each byte outside the grammar becomes an underscore, and a result that does not
// begin with a letter or an underscore gains one. The mapping is therefore not
// injective — a component named `a.b` and one named `a_b` arrive at the same name
// — which is why [AssembleRoot] refuses a boundary whose components collide
// rather than emitting a configuration with two modules of one name.
func ModuleName(componentID string) string {
	out := make([]byte, 0, len(componentID)+1)
	for i := 0; i < len(componentID); i++ {
		if c := componentID[i]; nameByte(c) {
			out = append(out, c)
		} else {
			out = append(out, '_')
		}
	}
	if len(out) == 0 {
		return "_"
	}
	if !nameLeadByte(out[0]) {
		out = append([]byte{'_'}, out...)
	}
	return string(out)
}

// refuseUndeclaredModuleReferences halts once, naming every module input whose
// expression reads a module this root configuration does not declare, in
// component, argument and traversal order. A reference an input reads more than
// once is named once.
//
// A contributor is named as the sibling refusals name it: by its identifier when
// that is the plain component the directory is named from, and otherwise by the
// directory its files sit in, because any other identifier is a dispatch identity
// no author wrote. Only the first form locates the finding at an instance.
func refuseUndeclaredModuleReferences(components []RootComponent, arguments [][]moduleArgument, declared map[string]string, scope RootScope) error {
	var findings []string
	var firstInstance string
	seen := map[string]bool{}
	for i, c := range components {
		plain := moduleNameBasis(c.OutputDirectory) == c.ID
		who := fmt.Sprintf("the contributor whose files sit in %q", c.OutputDirectory)
		if plain {
			who = fmt.Sprintf("component %q", c.ID)
		}
		for _, a := range arguments[i] {
			expr, diags := hclsyntax.ParseExpression([]byte(a.expression), "", hcl.InitialPos)
			if diags.HasErrors() {
				continue
			}
			for _, traversal := range expr.Variables() {
				if traversal.RootName() != "module" || len(traversal) < 2 {
					continue
				}
				step, ok := traversal[1].(hcl.TraverseAttr)
				if !ok {
					continue
				}
				if _, here := declared[step.Name]; here {
					continue
				}
				reference := "module." + step.Name
				if len(traversal) > 2 {
					if out, ok := traversal[2].(hcl.TraverseAttr); ok {
						reference += "." + out.Name
					}
				}
				key := fmt.Sprintf("%d\x00%s\x00%s", i, a.name, reference)
				if seen[key] {
					continue
				}
				seen[key] = true
				if len(findings) == 0 && plain {
					firstInstance = c.ID
				}
				findings = append(findings, fmt.Sprintf("%s reads %s through %s; %s",
					who, reference, moduleInputList([]string{a.name}), undeclaredModuleCause(c.ID, step.Name, scope)))
			}
		}
	}
	if len(findings) == 0 {
		return nil
	}
	root := ""
	if scope.Path != "" {
		root = fmt.Sprintf(" at %q", scope.Path)
	}
	return cerrors.Wrap(plugincondition.ErrPluginRequiredInputUnresolved(),
		cerrors.TranslationError, cerrors.SourceLocation{Instance: firstInstance},
		fmt.Sprintf("terraform-provider: the root configuration%s reads a module it does not declare: %s; Terraform refuses a reference to a module its configuration does not declare, and one root configuration reads none of another's outputs: render both components in one directory, or deliver nothing that reads the other root's module",
			root, strings.Join(findings, "; ")))
}

// undeclaredModuleCause states why name is not declared in this root: the edge
// that points at a component rendered elsewhere when the graph has one, else the
// bare fact.
func undeclaredModuleCause(source, name string, scope RootScope) string {
	// An id outside the plain alphabet is mapped into a module name that may not
	// equal the reference the Recipe wrote, so such an edge can fail to match and
	// the wording without an edge stands in its place.
	for _, e := range scope.Edges {
		if e.Source == source && ModuleName(e.Target) == name {
			return fmt.Sprintf("the edge %s -> %s points at a component rendered in another root configuration", e.Source, e.Target)
		}
	}
	return "no module of that name is declared in this root"
}
