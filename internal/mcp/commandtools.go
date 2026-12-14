// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/cliargs"
	"github.com/aggrega-ai/aggrega-cli/internal/clisurface"
	"github.com/aggrega-ai/aggrega-cli/internal/opsurface"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// CommandSurface is one command the server may expose as a generated tool: the
// descriptor the command-surface projection records, plus the one fact that
// projection deliberately does not carry — whether the command executes an
// operation or only groups subcommands.
//
// Runnable is supplied rather than inferred here. Whether a command runs is the
// command tree's own answer, and the caller holding the tree is the only place
// that can read it. Inferring it from a child count would be a second
// derivation of the same fact: it agrees with the tree today, and it stops
// agreeing the first time a grouping command gains an operation of its own — at
// which point that operation would drop out of the tool surface with nothing
// reporting the loss.
type CommandSurface struct {
	// Descriptor is the projected command: its invocation path, its help text,
	// and the flags it declares and inherits.
	Descriptor clisurface.Descriptor

	// Runnable reports whether the command executes an operation. A grouping
	// command that only holds subcommands yields no tool.
	Runnable bool

	// ForwardsFlags reports whether the command hands every argument after its
	// name on verbatim rather than parsing flags itself, which is what a command
	// an installed extension contributes does. Such a command reads no global
	// flag — not at a terminal either — so its tool does not lead the argument
	// vector with this server's own: they would reach the extension as arguments
	// it never declared. It is supplied for the reason Runnable is: the command
	// tree is the only place that knows.
	ForwardsFlags bool
}

// CommandExemption records one command deliberately absent from the generated
// command-tool surface, together with the reason it is absent.
//
// The exemptions are data rather than branches in the derivation so that a
// reader, and a completeness check, can enumerate what is missing and why
// instead of reconstructing it from control flow. An omission is therefore
// declared rather than silent — which is only true while the list is readable
// from outside this package, so it is exported alongside the derivation that
// consumes it.
type CommandExemption struct {
	// Path is the command's full invocation path, matching Descriptor.Path. It
	// covers that command and every subcommand beneath it, so a command group
	// whose whole subtree is unusable here is named once rather than enumerated
	// — and a subcommand added to that group later is covered without an edit.
	Path string

	// Reason states, in one line, why the command is not exposed.
	Reason string
}

// CommandExemptions returns the commands deliberately absent from the generated
// command-tool surface, each with its reason, in a fixed order.
//
// It returns a copy, so a caller enumerating the exemptions cannot alter the
// set the derivation reads.
func CommandExemptions() []CommandExemption {
	return append([]CommandExemption(nil), commandExemptions...)
}

// commandExemptions are the commands that stay off the tool surface.
//
// Two distinct grounds appear here and they are deliberately not merged. A
// command may be unusable through a tool protocol because of what it does to
// the stream or to the machine it runs on; or it may have no non-interactive
// form at all, meaning there is no supplied-or-ambient path it could take even
// in principle. Only `auth token` is on the second ground, and recording it as
// such is what keeps the signing verbs off this list: push, sign and deprecate
// all resolve an identity from supplied or ambient inputs and refuse loudly
// when none is available, so they are usable here and are exposed.
//
// `plugin run-local` is on the first ground, and which half of that ground it
// sits on is worth stating, because the other half is where a reader looks
// first. It is not what the module might do once it runs: a guest holds no
// preopened directories and no sockets and its environment is empty, so every
// capability it could reach for is denied at the call boundary. It is that the
// command opens and reads a file at a path the caller chose, which happens
// before there is a guest at all and which none of those limits bears on. The
// subject IS the path — the module is addressed by --plugin rather than
// resolved through the workspace — and that is what puts it beside `logout`
// rather than beside the signing verbs, where a key path is one of the inputs
// identifying who signs a published artifact rather than the subject being
// addressed. So naming a path is not the test; being constituted by one is.
//
// Which is why `plugin gen-catalog` and `plugin sync` are absent from this list
// while also taking a module path, and why adding them to match would not be
// the tidy-up it looks like. For those two the subject is a document — the
// entities to generate, the entity file to bring into step — and the module is
// an input read to derive it, the same shape a signing key has. Of the three,
// only the command above has the module itself as its subject.
//
// `scaffold` is here because its capability already has a generated tool: it is
// the hidden, deprecated spelling of `draft`, and the derivation skips it for
// being hidden. It is listed as well because the availability record derives a
// tool name from every path the command line declares and has no command tree
// to read hiddenness from; without the entry that record would claim a tool no
// listing serves.
var commandExemptions = []CommandExemption{
	{
		Path:   "aggrega serve",
		Reason: "a long-running daemon: it holds its stream until stopped, so a tool call would never return a result",
	},
	{
		Path:   "aggrega mcp",
		Reason: "this server: running it from inside itself would nest one protocol stream inside another",
	},
	{
		Path:   "aggrega login",
		Reason: "reads a registry password from the terminal, which a tool protocol has no way to answer",
	},
	{
		Path:   "aggrega logout",
		Reason: "removes a credential from the shared machine-wide store, outside any workspace the caller named",
	},
	{
		Path:   "aggrega plugin run-local",
		Reason: "reads a guest module at a filesystem path the caller chose, outside any workspace the caller named",
	},
	{
		Path:   "aggrega auth token",
		Reason: "no non-interactive form: acquiring a token interactively is the whole verb, so no supplied or ambient input can satisfy it",
	},
	{
		Path:   "aggrega completion",
		Reason: "writes a shell completion script, and a caller reaching this surface over a protocol has no shell to install one into",
	},
	{
		Path:   "aggrega scaffold",
		Reason: "the deprecated spelling of `aggrega draft`, hidden from help: the tool generated from `aggrega draft` runs the same command",
	},
	{
		Path:   "aggrega help",
		Reason: "returns help text rather than doing work; the cli:// resource family already serves every command's help",
	},
}

// CommandExempted reports the exemption covering a command path: an exact
// match, or an ancestor whose whole subtree is exempt.
//
// It is exported alongside the list because enumerating the exemptions and
// deciding whether a given command is exempt are different questions, and a
// caller that can only do the first has to reimplement the second — at which
// point the subtree rule exists in two places and the copy is what goes stale.
func CommandExempted(path string) (CommandExemption, bool) {
	for _, e := range commandExemptions {
		if e.Path == path || strings.HasPrefix(path, e.Path+" ") {
			return e, true
		}
	}
	return CommandExemption{}, false
}

// commandToolPrefix distinguishes a generated command tool from a curated one.
//
// The curated tools are named for the goal they serve — validate, build, lint,
// get-schema — and commands of those same names exist, so an unprefixed
// derivation would collide with the curated tool it must not replace. The
// prefix names the surface the tool reaches: the same command-line surface the
// cli:// resource family serves help for.
const commandToolPrefix = "cli-"

// commandToolTransportRefusal reports what a call naming a generated command
// tool is told on a session reached over HTTP, and the empty string for a name
// that is not one of theirs.
//
// It reads the name rather than asking the session what it holds, because over
// HTTP the session never held one: the question a caller has is why the tool it
// read about elsewhere is missing here, and the unknown-name answer — which
// names the tools that do exist and stops — sends it hunting for a spelling
// mistake it did not make.
//
// It names where such a command is run and deliberately not which command this
// one was. A tool's name is its command's path with the separators flattened,
// and flattening is lossy, since a path segment may carry a separator of its
// own; recovering a command line from the name would produce a plausible wrong
// one at exactly the moment a caller would act on it.
func commandToolTransportRefusal(name string) string {
	if !strings.HasPrefix(name, commandToolPrefix) {
		return ""
	}
	return name + " is not offered when this server is reached over HTTP. The tools that run an aggrega " +
		"command in a separate process are offered only to a client that launched this server over its " +
		"standard input and output, on that client's own machine; a caller reaching this server over HTTP " +
		"does not own the host it runs on, so such a command is run at a terminal on that host instead. " +
		"Available tools: " + toolNames() + "; call " + describeCapabilitiesName +
		" to discover additional capabilities."
}

// commandPositionalProperty carries a command's positional arguments, in the
// order the command reads them.
const commandPositionalProperty = "args"

// commandArgument binds one generated tool property to the command flag it
// fills. The binding is recorded when the tool is derived, so building an
// argument vector never has to invert a property-name spelling back into a flag
// name — the two spellings differ, and inverting a lossy transform is how they
// would drift apart.
type commandArgument struct {
	// property is the wire key an MCP client sends.
	property string

	// flag is the command's own long flag name, without leading dashes.
	flag string

	// jsonType is the JSON Schema type the property accepts.
	jsonType string

	// repeated reports whether the flag takes a list, in which case the flag is
	// emitted once per element.
	repeated bool

	// usage is the flag's help text, carried into the property description.
	usage string

	// def is the flag's default value as the command records it.
	def string
}

// commandTool is one generated tool's derived shape: the argument vector prefix
// that selects the command, the flag-backed arguments it accepts, and the
// declared positional contract.
type commandTool struct {
	// name is the tool's advertised name.
	name string

	// path is the argument vector that selects the command, without the binary
	// name.
	path []string

	// arguments are the flag-backed properties, in a fixed order.
	arguments []commandArgument

	// positional is the command's declared positional contract, carried by its
	// descriptor; it holds no form for a command that declares none, such as
	// one that forwards its arguments.
	positional cliargs.Positional

	// forwardsFlags reports that the command passes its arguments on verbatim
	// rather than parsing them, so the server's own global flags are not put in
	// front of them. See CommandSurface.ForwardsFlags.
	forwardsFlags bool
}

// deriveCommandTools projects the command surface into the generated tool set,
// in catalog order, skipping grouping commands and exempt commands.
//
// The order is the catalog's own, which is a property of the command tree
// alone, so the derived set and every listing built from it are byte-stable
// across runs.
func deriveCommandTools(surface []CommandSurface) []toolSpec {
	out := make([]toolSpec, 0, len(surface))
	for _, cs := range surface {
		if !cs.Runnable {
			continue
		}
		if _, exempt := CommandExempted(cs.Descriptor.Path); exempt {
			continue
		}
		if cs.Descriptor.Hidden {
			continue
		}
		out = append(out, deriveCommandTool(cs.Descriptor, cs.ForwardsFlags))
	}
	return out
}

// deriveCommandTool builds one generated tool from a command descriptor: its
// name from the invocation path, its description from the command's own one-line
// help, its arguments from the flags the command declares and inherits, and its
// reach class from what the command line declares the command reaches.
// forwardsFlags is the command tree's answer to whether the command passes its
// arguments on verbatim; see CommandSurface.ForwardsFlags.
//
// Nothing about the command is restated here. Every field is read from the
// descriptor or from the command line's own records, so a renamed flag, a
// reworded help line or a command that comes to write reaches the tool surface
// without a second place to edit.
func deriveCommandTool(d clisurface.Descriptor, forwardsFlags bool) toolSpec {
	ct := commandTool{
		name:          commandToolName(d.Path),
		path:          commandArgvPath(d.Path),
		arguments:     commandArguments(d),
		positional:    d.Positional,
		forwardsFlags: forwardsFlags,
	}
	operation := clisurface.CommandOperation(d.Path)
	// The class the tool reaches is its COMMAND's: the class the command line
	// declares for the command where it saves what its operation only renders,
	// and otherwise the class the operation declares. A tool that runs the
	// command does whatever the command does, so a build tool whose command
	// writes the rendered artifacts to disk writes, although the build operation
	// itself answers in memory and reaches nothing. The command line states that
	// difference once (clisurface.CommandReach), so nothing here is keyed on a
	// command or a tool by name, and the in-process tool answering the same
	// operation keeps the operation's own class.
	//
	// It is read here for the same reason a curated tool reads its class where it
	// is registered: a spec carries the class rather than sending every listing
	// back to the operation set for it. A command the availability records
	// account for no operation at leaves it unset, which is not a class — and the
	// one reader of it says what an unset class is taken to reach, rather than
	// letting the empty value mean whatever happens to sort first.
	//
	// projection-omits internal/opsurface.Operation.Summary: the command the tool
	// is generated from carries its own one-line help, which is what the tool's
	// description is composed from, and that help is the command's own words for
	// what it does. Restating the operation's summary beside it would put two
	// descriptions of one capability in a single advertised definition.
	op, _ := opsurface.Lookup(operation)
	reach := op.Reach
	if class, declared := clisurface.CommandReach(operation); declared {
		reach = class
	}
	return toolSpec{
		name:        ct.name,
		operation:   operation,
		reach:       reach,
		commandPath: d.Path,
		summary:     commandToolSummary(d),
		description: commandToolDescription(d, ct, operation),
		inputSchema: commandInputSchema(ct),
		invoke:      ct.invoke,
	}
}

// commandToolSummary returns the one-line purpose a generated tool carries in
// the tool index: the command's own one-line help.
//
// It reads that help whole rather than cutting the description this package
// composes at its first full stop. The command already declares a one-liner —
// the line its own help lists it under — so the short form exists upstream and
// taking it is reading the declaration rather than inferring one. Cutting the
// composed description would produce a different line for exactly the commands
// whose help mentions a file suffix or a version, where the full stop inside the
// token ends the sentence early and the result reads complete while stopping
// mid-clause.
//
// A command that declares no one-line help falls back to what the tool does
// rather than to nothing, so the index has no blank row whatever the command
// tree carries.
func commandToolSummary(d clisurface.Descriptor) string {
	short := strings.TrimSpace(d.Short)
	if short == "" {
		return fmt.Sprintf("Runs the `%s` command and returns its output.", d.Path)
	}
	if !strings.HasSuffix(short, ".") {
		short += "."
	}
	return short
}

// commandToolName renders a command's invocation path as its tool name: the
// path below the binary, joined by dashes, behind the command-tool prefix.
func commandToolName(path string) string {
	return commandToolPrefix + strings.Join(commandArgvPath(path), "-")
}

// commandArgvPath splits a command's invocation path into the argument vector
// that selects it, dropping the binary name the path starts with.
func commandArgvPath(path string) []string {
	fields := strings.Fields(path)
	if len(fields) == 0 {
		return nil
	}
	return fields[1:]
}

// arity returns the fewest positional arguments any form accepts and the most
// any form accepts, with max -1 when some form repeats its last argument.
func (ct commandTool) arity() (min, max int) {
	for i, f := range ct.positional.Forms {
		lo, hi := f.Bounds()
		if i == 0 || lo < min {
			min = lo
		}
		switch {
		case max == -1:
		case hi == -1:
			max = -1
		case hi > max:
			max = hi
		}
	}
	return min, max
}

// takesPositionals reports whether some form of the command's declaration
// takes a positional argument.
func (ct commandTool) takesPositionals() bool {
	_, max := ct.arity()
	return max != 0
}

// commandArguments derives the flag-backed properties a generated tool accepts:
// the command's own flags followed by the flags it inherits from its ancestors.
//
// A hidden flag is omitted — it is not part of the documented surface — and a
// name declared locally shadows the inherited flag of the same name, which is
// the same precedence the command line itself applies. The help flag is skipped
// because a tool result carrying help text instead of doing the work is not an
// outcome any caller asked for; the cli:// resource family serves help.
func commandArguments(d clisurface.Descriptor) []commandArgument {
	var out []commandArgument
	seen := map[string]bool{}
	add := func(flags []clisurface.Flag) {
		for _, f := range flags {
			if f.Hidden || f.Name == "help" || seen[f.Name] {
				continue
			}
			seen[f.Name] = true
			out = append(out, commandArgument{
				property: commandArgumentName(f.Name),
				flag:     f.Name,
				jsonType: jsonSchemaTypeFor(f.Type),
				repeated: isRepeatedFlagType(f.Type),
				usage:    f.Usage,
				def:      f.Default,
			})
		}
	}
	add(d.LocalFlags)
	add(d.InheritedFlags)
	return out
}

// commandArgumentName renders a flag's long name as the wire property an MCP
// client sends. A JSON-RPC input-schema property is a wire payload key, so it
// carries the flag's own words in snake_case: --output-dir is sent as
// output_dir. The words are the flag's; only the separator changes.
func commandArgumentName(flag string) string {
	return strings.ReplaceAll(flag, "-", "_")
}

// isRepeatedFlagType reports whether a flag type accepts a list of values, in
// which case the flag is emitted once per element rather than once with a
// joined value.
func isRepeatedFlagType(flagType string) bool {
	return strings.HasSuffix(flagType, "Slice") || strings.HasSuffix(flagType, "Array")
}

// jsonSchemaTypeFor maps a command flag's value type to the JSON Schema type
// the generated property accepts. An unrecognized type is described as a
// string, which is how the command line itself receives every value, so an
// unmapped type stays usable rather than becoming unreachable.
func jsonSchemaTypeFor(flagType string) string {
	if isRepeatedFlagType(flagType) {
		return "array"
	}
	switch flagType {
	case "bool":
		return "boolean"
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "count":
		return "integer"
	case "float32", "float64":
		return "number"
	default:
		return "string"
	}
}

// commandToolDescription renders the description a client shows an assistant:
// what the command does, in the command's own words, plus how to reach its full
// help and what the tool returns.
//
// Only the one-line help is carried. The long-form help stays in the command
// layer and is served by the cli:// resource family, so a client that wants it
// reads it there rather than receiving every command's full help in one
// capability listing.
//
// Where a curated tool answers the same operation inside this server, its name
// and how the two forms differ are appended, so a caller meeting two
// similarly-named tools is told which one to reach for rather than left to
// guess. That disclosure is derived from the operation, never from the tool's
// name: a name-keyed skip is the enumeration that goes stale.
func commandToolDescription(d clisurface.Descriptor, ct commandTool, operation string) string {
	var b strings.Builder
	short := strings.TrimSpace(d.Short)
	if short != "" {
		b.WriteString(short)
		if !strings.HasSuffix(short, ".") {
			b.WriteString(".")
		}
		b.WriteString(" ")
	}
	fmt.Fprintf(&b, "Runs the `%s` command and returns its output. ", d.Path)
	if ct.takesPositionals() {
		fmt.Fprintf(&b, "Positional arguments go in `%s`, in the order the command reads them: %s. ",
			commandPositionalProperty, ct.positional.Usage())
		if ct.forwardsFlags {
			b.WriteString("They reach the command as written, flags included. ")
		}
	}
	fmt.Fprintf(&b, "Every other property is one of the command's flags, sent under the flag's own words in snake_case. "+
		"Read `cli://%s` for the command's full help.", strings.Join(ct.path, "/"))
	if sibling, paired := curatedSibling(operation); paired {
		b.WriteString(curatedSiblingNote(sibling))
	}
	return b.String()
}

// commandInputSchema renders the generated tool's JSON Schema. The properties
// are written in the derived argument order rather than collected into a map,
// so the schema bytes are stable across runs.
func commandInputSchema(ct commandTool) string {
	var b strings.Builder
	b.WriteString("{\n  \"type\": \"object\",\n  \"properties\": {")
	first := true
	writeProperty := func(name, body string) {
		if !first {
			b.WriteString(",")
		}
		first = false
		fmt.Fprintf(&b, "\n    %s: %s", jsonQuote(name), body)
	}
	if ct.takesPositionals() {
		min, max := ct.arity()
		var bounds string
		if min > 0 {
			bounds += fmt.Sprintf(",\n      \"minItems\": %d", min)
		}
		if max >= 0 {
			bounds += fmt.Sprintf(",\n      \"maxItems\": %d", max)
		}
		writeProperty(commandPositionalProperty, fmt.Sprintf(
			"{\n      \"type\": \"array\",\n      \"items\": {\"type\": \"string\"}%s,\n      \"description\": %s\n    }",
			bounds,
			jsonQuote("The command's positional arguments, in the order it reads them: "+ct.positional.Usage()+".")))
	}
	for _, a := range ct.arguments {
		writeProperty(a.property, commandArgumentSchema(a))
	}
	b.WriteString("\n  }")
	if required := ct.requiredProperties(); len(required) > 0 {
		quoted := make([]string, len(required))
		for i, name := range required {
			quoted[i] = jsonQuote(name)
		}
		fmt.Fprintf(&b, ",\n  \"required\": [%s]", strings.Join(quoted, ", "))
	}
	b.WriteString("\n}")
	return b.String()
}

// requiredProperties returns the properties of the flags the command requires,
// in the order the properties are written. The command's declaration names the
// flags, read from cobra's required mark.
func (ct commandTool) requiredProperties() []string {
	var out []string
	for _, a := range ct.arguments {
		for _, r := range ct.positional.Required {
			if r.Name == a.flag {
				out = append(out, a.property)
				break
			}
		}
	}
	return out
}

// commandArgumentSchema renders one flag as its JSON Schema fragment, carrying
// the flag's own help text as the description and naming its default where the
// command records a meaningful one.
//
// The property a call names its workspace with also carries the rule every tool
// here states for it (workspaceRootArgumentRule), because this server reads that
// argument before the command does (commandFolder) and the command is handed
// what it read: a relative value is read from the root the server serves, which
// the flag's own help, written for a terminal, does not say.
func commandArgumentSchema(a commandArgument) string {
	desc := strings.TrimSpace(a.usage)
	if desc == "" {
		desc = "The --" + a.flag + " flag."
	}
	if a.property == argumentWorkspaceRoot {
		desc = strings.TrimSuffix(desc, ".") + ". " + workspaceRootArgumentRule
	}
	if d := strings.TrimSpace(a.def); d != "" && d != "false" && d != "[]" && d != "0" {
		desc += " Defaults to " + d
	}
	var b strings.Builder
	fmt.Fprintf(&b, "{\n      \"type\": %s", jsonQuote(a.jsonType))
	if a.repeated {
		b.WriteString(",\n      \"items\": {\"type\": \"string\"}")
	}
	fmt.Fprintf(&b, ",\n      \"description\": %s\n    }", jsonQuote(desc))
	return b.String()
}

// jsonQuote renders s as a JSON string literal.
func jsonQuote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		// A Go string always marshals; the branch exists so the helper has no
		// error return to thread through every schema-building call site.
		return `""`
	}
	return string(b)
}

// invoke runs the generated tool's command and returns its output as the tool
// result.
//
// The command runs through the command runner seam, whose production value
// re-invokes the binary as a subprocess. Its streams are captured buffers, so
// the command's output becomes tool data and cannot reach this server's own
// stdout, where it would corrupt the protocol stream.
//
// The command is handed the global flags this server was started with that bear
// on configuration — the global file --config names and settings such as
// --offline — so it reads the configuration every other tool here reads: a
// server started offline runs its commands offline, while a flag the call sends
// for itself still wins. They are the server's own command line rendered back
// as flags, from the one value the command layer handed over, rather than a
// list of flag names kept here. A command that passes its arguments on
// verbatim is handed none, because it parses no global flag.
//
// It is handed the workspace root this server was launched with the same way,
// ahead of those, for a call that names no workspace of its own; see
// servedRootFlag. And it starts in the workspace root the call or the launch
// names, so a relative path it reads — a Release, a catalog directory — is read
// there rather than in the folder this server was started in; see
// commandFolder.
//
// Every failure this tool can produce is one the caller corrects by changing the
// arguments — a property the command does not accept, a value of the wrong
// shape, or a non-zero exit reporting something about the workspace — so each is
// returned as a tool-level failure carrying the corrective text rather than as
// an error envelope.
func (ct commandTool) invoke(s *server, ctx context.Context, args json.RawMessage) (*callToolResult, *rpcError) {
	supplied := map[string]json.RawMessage{}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &supplied); err != nil {
			return invalidToolArguments(ct.name, err)
		}
	}
	// A call naming no workspace of its own would start its command in the root
	// this server was launched with, and be handed that root, and a call naming a
	// relative one has it read from that same root. Where there is no such root to
	// be had the call is answered with the refusal every tool running inside the
	// server answers it with, and no command is started: there is no folder to
	// start it in.
	dir, supplied, unresolved := s.commandFolder(supplied)
	if unresolved != nil {
		return errorResult(explainToolError(
			fmt.Sprintf("Could not resolve the workspace to run `aggrega %s` in.", strings.Join(ct.path, " ")),
			unresolved, ""))
	}
	var serverFlags []string
	if !ct.forwardsFlags {
		serverFlags = append(ct.servedRootFlag(s.launchRoot, supplied), s.flags.Args()...)
	}
	argv, refusal := ct.argv(serverFlags, supplied)
	if refusal != "" {
		return errorResult(refusal)
	}

	run := s.runCommand
	if run == nil {
		run = selfExecCommand
	}
	var stdout, stderr bytes.Buffer
	runErr := run(ctx, dir, argv, &stdout, &stderr)

	out := strings.TrimRight(stdout.String(), "\n")
	diag := strings.TrimSpace(stderr.String())
	if runErr != nil {
		detail := diag
		if detail == "" {
			detail = runErr.Error()
		}
		guidance := fmt.Sprintf("`%s` did not succeed.\n\n%s", strings.Join(append([]string{"aggrega"}, argv...), " "), detail)
		if out != "" {
			guidance += "\n\nOutput before the failure:\n" + out
		}
		return errorResult(guidance)
	}
	text := out
	if diag != "" {
		if text != "" {
			text += "\n\n"
		}
		text += "Diagnostics:\n" + diag
	}
	return textResult(text, commandToolResultPayload{
		Command: strings.Join(append([]string{"aggrega"}, argv...), " "),
		Output:  stdout.String(),
		Diags:   stderr.String(),
	})
}

// servedRootFlag renders the workspace root this server was launched with as the
// command's own workspace-root flag, for a call that names no workspace of its
// own, so the command takes that root as its workspace — as it would typed with
// the same flag — rather than finding one from the directory this server was
// started in.
//
// root is the root this server was launched with, read as it is held rather
// than resolved again here. Empty means it was launched with none and resolves
// from its working directory, as the command does by itself, so nothing is
// handed and the command line is the one the call alone builds. The command
// takes the root as given, which is what the flag does at a terminal, and so do
// the tools here (resolutionInputs): a call naming no workspace is answered in
// that one root by both, even where it is a folder inside some other workspace.
//
// A call that sends the property names its workspace, whatever value it sends,
// and that value is the one the command reads: the call's own flag is the only
// one on its command line. The root handed here, and a root the call names that
// is an existing folder, is also the folder the command starts in
// (commandFolder), so the workspace the command takes and the folder it reads a
// relative path in are one. The flag is the one the command declares under the
// property a call names its workspace with, read from the command's own
// arguments rather than spelled here; a command declaring none is handed
// nothing.
func (ct commandTool) servedRootFlag(root string, supplied map[string]json.RawMessage) []string {
	if root == "" {
		return nil
	}
	if _, named := supplied[argumentWorkspaceRoot]; named {
		return nil
	}
	for _, a := range ct.arguments {
		if a.property == argumentWorkspaceRoot {
			return []string{"--" + a.flag + "=" + root}
		}
	}
	return nil
}

// commandFolder returns the folder a call's command starts in, and the arguments
// the call is answered with — or the refusal a call meets where the root it
// would be answered in cannot be had, in which case no command is started.
//
// The folder is the workspace root the call or this server's launch names, so a
// relative path the command reads — a Release, a catalog directory, the lockfile
// beside a Release — is read inside that workspace, as it would be at a terminal
// opened there:
//
//   - A call sending a non-empty workspace_root is read as this server's own
//     tools read it (callRoot): an absolute one as sent, and a relative one from
//     the root a call naming none is answered in. Where what it names is an
//     existing folder the command starts there, and is handed that folder in its
//     absolute form (workspaceconfig.NamedRootDir) in place of the value sent, so
//     it never resolves a relative value a second time from the folder it now
//     starts in. A relative root with nothing to read it from is refused, as
//     callRoot refuses it.
//   - A call sending none starts its command in the root this server was launched
//     with — the root servedRootFlag hands it — which was made absolute when the
//     server started. A command that passes its arguments on verbatim starts
//     there too, though it is handed no flag. Where that root is not an existing
//     folder the call is refused (launchRootRefusal), so the folder handed back is
//     never one that does not exist.
//
// Where nothing names a root — no launch root, and no workspace_root or an empty
// one — the folder is empty and the command starts in this server's own working
// folder, finding its workspace from there as it would at a terminal in that
// folder; the second pass from an absolute Release's own folder needs that start.
// A workspace_root that is not an existing folder leaves the folder empty, and
// the command is handed it as callRoot read it — an absolute one as sent, a
// relative one in the absolute form it was read as — so the command answers it
// with its own refusal, naming the folder that was looked for: the folder is
// never set to one that does not exist.
func (s *server) commandFolder(supplied map[string]json.RawMessage) (string, map[string]json.RawMessage, error) {
	raw, named := supplied[argumentWorkspaceRoot]
	if !named {
		return s.launchRoot, supplied, s.launchRootRefusal()
	}
	var given string
	if err := json.Unmarshal(raw, &given); err != nil || given == "" {
		return "", supplied, nil
	}
	root, err := s.callRoot(given)
	if err != nil {
		return "", supplied, err
	}
	folder := ""
	if abs, err := workspaceconfig.NamedRootDir(root); err == nil {
		folder, root = abs, abs
	}
	if root == given {
		return folder, supplied, nil
	}
	encoded, err := json.Marshal(root)
	if err != nil {
		return "", supplied, nil
	}
	rewritten := maps.Clone(supplied)
	rewritten[argumentWorkspaceRoot] = encoded
	return folder, rewritten, nil
}

// commandToolResultPayload is a generated tool's structured payload: the
// command line that ran and the two streams it produced, kept apart so a caller
// reading the structured form can tell an operation's output from its
// diagnostics.
type commandToolResultPayload struct {
	Command string `json:"command"`
	Output  string `json:"output"`
	Diags   string `json:"diagnostics,omitempty"`
}

// argv builds the argument vector for a call: the server's own global flags,
// then the command path, then one entry per supplied flag in the derived
// argument order, then the positional arguments behind a bare double dash.
//
// The server's flags lead, where a reader types global flags, and that position
// is what lets a call override one: a flag given twice takes the later value,
// so a call sending offline or config for itself is answered with its own value
// — and the reported command line shows both, in the order they were read.
//
// Flags are emitted in the derived order rather than in the order the caller's
// object happened to serialize them, so one set of arguments always produces one
// argument vector. A property the command does not declare is refused, naming
// what the tool accepts, rather than being dropped — a silently ignored argument
// reads to a caller as an argument that was honored.
//
// A refusal is returned as the corrective text an assistant reads, empty when
// the vector is good. It is text rather than an error envelope because the
// caller fixes it by changing the arguments, and the channel that decision picks
// belongs to the invoke path above rather than to vector building.
func (ct commandTool) argv(serverFlags []string, supplied map[string]json.RawMessage) ([]string, string) {
	known := map[string]bool{commandPositionalProperty: ct.takesPositionals()}
	for _, a := range ct.arguments {
		known[a.property] = true
	}
	var unknown []string
	for name := range supplied {
		if !known[name] {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Sprintf(
			"%s does not accept %s; it accepts: %s",
			ct.name, strings.Join(quoteAll(unknown), ", "), strings.Join(ct.acceptedProperties(), ", "))
	}

	argv := append(append([]string(nil), serverFlags...), ct.path...)
	for _, a := range ct.arguments {
		raw, ok := supplied[a.property]
		if !ok {
			continue
		}
		values, err := flagValues(a, raw)
		if err != nil {
			return nil, fmt.Sprintf("%s: the %q property %s", ct.name, a.property, err.Error())
		}
		for _, v := range values {
			argv = append(argv, "--"+a.flag+"="+v)
		}
	}
	if raw, ok := supplied[commandPositionalProperty]; ok {
		positionals, err := jsonStringList(raw)
		if err != nil {
			return nil, fmt.Sprintf("%s: the %q property %s", ct.name, commandPositionalProperty, err.Error())
		}
		if len(positionals) > 0 {
			// A command that parses its flags reads a bare double dash as the end
			// of them, so a positional value that begins with a dash is read as a
			// value rather than as a flag. A command that forwards its arguments
			// hands the dash on to whatever reads them, which a terminal user
			// typing the same arguments never sends, so it gets none.
			if !ct.forwardsFlags {
				argv = append(argv, "--")
			}
			argv = append(argv, positionals...)
		}
	}
	return argv, ""
}

// acceptedProperties names every property the tool accepts, for the refusal a
// caller reads when it sends one the tool does not.
func (ct commandTool) acceptedProperties() []string {
	out := make([]string, 0, len(ct.arguments)+1)
	if ct.takesPositionals() {
		out = append(out, commandPositionalProperty)
	}
	for _, a := range ct.arguments {
		out = append(out, a.property)
	}
	if len(out) == 0 {
		return []string{"(no arguments)"}
	}
	return out
}

// quoteAll renders each name as a quoted string for a diagnostic listing.
func quoteAll(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, fmt.Sprintf("%q", n))
	}
	return out
}

// flagValues renders one supplied property as the flag values it contributes: a
// single value for a scalar flag, one per element for a repeated flag.
func flagValues(a commandArgument, raw json.RawMessage) ([]string, error) {
	if a.repeated {
		return jsonStringList(raw)
	}
	switch a.jsonType {
	case "boolean":
		var v bool
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("must be a boolean")
		}
		return []string{fmt.Sprintf("%t", v)}, nil
	case "integer", "number":
		var v json.Number
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("must be a number")
		}
		return []string{v.String()}, nil
	default:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("must be a string")
		}
		return []string{v}, nil
	}
}

// jsonStringList reads a JSON array of scalars as a list of strings. A single
// scalar is accepted as a one-element list, because a caller passing one value
// where a list is accepted is unambiguous and refusing it would buy nothing.
func jsonStringList(raw json.RawMessage) ([]string, error) {
	var list []any
	if err := json.Unmarshal(raw, &list); err == nil {
		out := make([]string, 0, len(list))
		for _, v := range list {
			s, ok := scalarString(v)
			if !ok {
				return nil, fmt.Errorf("must be an array of strings")
			}
			out = append(out, s)
		}
		return out, nil
	}
	var single any
	if err := json.Unmarshal(raw, &single); err != nil {
		return nil, fmt.Errorf("must be an array of strings")
	}
	s, ok := scalarString(single)
	if !ok {
		return nil, fmt.Errorf("must be an array of strings")
	}
	return []string{s}, nil
}

// scalarString renders a decoded JSON scalar as the string the command line
// receives. It reports false for a composite value, which has no command-line
// spelling.
func scalarString(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case bool:
		return fmt.Sprintf("%t", t), true
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", t), "0"), "."), true
	case json.Number:
		return t.String(), true
	default:
		return "", false
	}
}
