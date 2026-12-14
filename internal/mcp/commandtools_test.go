// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/aggrega-ai/aggrega-cli/internal/cliargs"

	"github.com/aggrega-ai/aggrega-cli/internal/clisurface"
)

// fixtureCommandTree builds a command tree standing in for the real one: a
// runnable leaf carrying flags of every derived shape, a leaf declaring
// positional arguments, a grouping command holding a runnable child, and two
// commands the exemption list names.
//
// The root is named for the binary because an exemption is recorded against a
// full invocation path, so a fixture rooted at any other name would not exercise
// the exemption match at all.
func fixtureCommandTree() *cobra.Command {
	root := &cobra.Command{Use: "aggrega", Short: "the compiler"}
	root.PersistentFlags().String("workspace-root", "", "Workspace root override")

	work := &cobra.Command{
		Use:   "work",
		Short: "Do the work",
		RunE:  func(*cobra.Command, []string) error { return nil },
	}
	work.Flags().String("output-dir", "", "Destination directory")
	work.Flags().Bool("dry-run", false, "Report without writing")
	work.Flags().Int("depth", 3, "How deep to go")
	work.Flags().StringArray("catalog", nil, "Catalog directory; repeatable")
	work.Flags().String("secret", "", "Hidden knob")
	_ = work.Flags().MarkHidden("secret")

	positional := &cobra.Command{
		Use:   "inspect",
		Short: "Inspect an entity",
		RunE:  func(*cobra.Command, []string) error { return nil },
	}
	cliargs.Declare(positional, cliargs.Positional{Forms: []cliargs.Form{{Args: []cliargs.Arg{{Name: "entity-path"}}}}}, nil)

	group := &cobra.Command{Use: "group", Short: "A grouping command"}
	group.AddCommand(&cobra.Command{
		Use:   "nested",
		Short: "A nested operation",
		RunE:  func(*cobra.Command, []string) error { return nil },
	})

	root.AddCommand(work, positional, group)
	// Two commands the exemption list names, so the derivation's exclusion of
	// them is exercised rather than assumed.
	root.AddCommand(&cobra.Command{
		Use: "serve", Short: "Run the daemon",
		RunE: func(*cobra.Command, []string) error { return nil },
	})
	root.AddCommand(&cobra.Command{
		Use: "mcp", Short: "Run this server",
		RunE: func(*cobra.Command, []string) error { return nil },
	})
	return root
}

// fixtureCommandSurface projects the fixture tree exactly as the command layer
// projects the real one.
func fixtureCommandSurface() []CommandSurface {
	return projectCommandSurface(fixtureCommandTree())
}

// projectCommandSurface projects a command tree the way the command layer
// projects the real one: the shared catalog, plus each command's own answer to
// whether it runs.
//
// It takes the tree rather than building one so that a proof needing a command
// the fixture tree does not carry projects its own through this same walk. A
// second walk written beside it would agree today and diverge the first time
// the projection learned something this one did not.
func projectCommandSurface(root *cobra.Command) []CommandSurface {
	runnable := map[string]bool{}
	forwards := map[string]bool{}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		runnable[c.CommandPath()] = c.Runnable()
		forwards[c.CommandPath()] = c.DisableFlagParsing
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)

	cat := clisurface.Catalog(root)
	out := make([]CommandSurface, 0, len(cat))
	for _, d := range cat {
		out = append(out, CommandSurface{Descriptor: d, Runnable: runnable[d.Path], ForwardsFlags: forwards[d.Path]})
	}
	return out
}

// newCommandToolServer builds a server serving the fixture command surface,
// with the command runner injected so no subprocess is spawned.
func newCommandToolServer(t *testing.T, run commandRunner) *server {
	t.Helper()
	return &server{
		out:          io.Discard,
		logw:         io.Discard,
		launchRoot:   t.TempDir(),
		runCommand:   run,
		commandTools: deriveCommandTools(fixtureCommandSurface()),
	}
}

func toolSpecNames(specs []toolSpec) []string {
	out := make([]string, 0, len(specs))
	for i := range specs {
		out = append(out, specs[i].name)
	}
	return out
}

// missingFrom names the members of want that are absent from got. It names
// them rather than counting them, because two sets both short by one still
// agree on length.
func missingFrom(want, got []string) []string {
	have := map[string]bool{}
	for _, g := range got {
		have[g] = true
	}
	var missing []string
	for _, w := range want {
		if !have[w] {
			missing = append(missing, w)
		}
	}
	sort.Strings(missing)
	return missing
}

// TestCommandToolsCoverEveryNonExemptCommand is the completeness guard: every
// command that runs an operation and is not exempt has a generated tool, and
// nothing else does.
//
// The expected set is computed from the surface independently of the derivation
// under test, and the two are compared by name in both directions, so a command
// dropped by the derivation is named here rather than showing up as a count that
// happens to match.
func TestCommandToolsCoverEveryNonExemptCommand(t *testing.T) {
	surface := fixtureCommandSurface()

	var want []string
	for _, cs := range surface {
		if !cs.Runnable || cs.Descriptor.Hidden {
			continue
		}
		if _, exempt := CommandExempted(cs.Descriptor.Path); exempt {
			continue
		}
		want = append(want, commandToolName(cs.Descriptor.Path))
	}
	got := toolSpecNames(deriveCommandTools(surface))

	if missing := missingFrom(want, got); len(missing) > 0 {
		t.Errorf("commands with no generated tool: %v (derived %v)", missing, got)
	}
	if extra := missingFrom(got, want); len(extra) > 0 {
		t.Errorf("generated tools for commands that should have none: %v", extra)
	}

	// The fixture's grouping command runs nothing, so it yields no tool while
	// its runnable child does.
	if containsStr(got, "cli-group") {
		t.Errorf("a grouping command that runs nothing produced a tool: %v", got)
	}
	if !containsStr(got, "cli-group-nested") {
		t.Errorf("a nested operation produced no tool: %v", got)
	}
	// An exempt command produces no tool however runnable it is.
	for _, exempt := range []string{"cli-serve", "cli-mcp"} {
		if containsStr(got, exempt) {
			t.Errorf("exempt command produced a tool %q: %v", exempt, got)
		}
	}
}

// TestCommandToolNamesNeverCollideWithCuratedTools guards the one boundary that
// silently destroys a curated tool: a generated name equal to a curated or
// statically deferred one would shadow it in the lookup, replacing a
// hand-shaped goal tool with a thin command wrapper.
//
// Commands named validate, build, lint and get-schema all exist, and curated
// tools of exactly those names exist too, so this holds only because generated
// names carry a prefix. Removing that prefix fails this test.
func TestCommandToolNamesNeverCollideWithCuratedTools(t *testing.T) {
	reserved := map[string]bool{}
	for _, name := range append(toolSpecNames(toolRegistry), toolSpecNames(deferredToolRegistry)...) {
		reserved[name] = true
	}
	for _, name := range toolSpecNames(deriveCommandTools(fixtureCommandSurface())) {
		if reserved[name] {
			t.Errorf("generated command tool %q collides with an existing tool of the same name", name)
		}
	}

	// The collision is real rather than hypothetical: these command names and
	// these curated tool names are the same words, so the prefix is what keeps
	// them apart.
	for _, shared := range []string{"validate", "build", "lint", "get-schema"} {
		if !reserved[shared] {
			t.Errorf("expected %q to be an existing tool name; the collision this guards is no longer real", shared)
		}
		if commandToolName("aggrega "+shared) == shared {
			t.Errorf("derived name for the %q command is unprefixed and would shadow the curated tool", shared)
		}
	}
}

// TestCommandExemptionsAreReasonedAndRead asserts the exemption list is usable
// as data: every entry names a command path and carries a reason, no path is
// listed twice, and the derivation actually reads the list rather than
// hard-coding the same set.
func TestCommandExemptionsAreReasonedAndRead(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range commandExemptions {
		if strings.TrimSpace(e.Path) == "" {
			t.Errorf("exemption with no command path: %+v", e)
		}
		if strings.TrimSpace(e.Reason) == "" {
			t.Errorf("exemption for %q carries no reason", e.Path)
		}
		if seen[e.Path] {
			t.Errorf("exemption for %q listed twice", e.Path)
		}
		seen[e.Path] = true
		if !strings.HasPrefix(e.Path, "aggrega ") {
			t.Errorf("exemption path %q is not a full invocation path, so it can never match a descriptor", e.Path)
		}
	}

	// auth token is exempt on its own ground, and the reason records which
	// ground: it has no non-interactive form, as distinct from being unusable
	// over a tool protocol. That distinction is what keeps the signing verbs,
	// which do have one, off this list.
	authToken, ok := CommandExempted("aggrega auth token")
	if !ok {
		t.Fatal("aggrega auth token is not exempt; it acquires a token interactively unconditionally")
	}
	if !strings.Contains(authToken.Reason, "non-interactive") {
		t.Errorf("auth token's exemption reason does not record that it has no non-interactive form: %q", authToken.Reason)
	}
	for _, verb := range []string{"aggrega push", "aggrega sign", "aggrega deprecate"} {
		if _, exempt := CommandExempted(verb); exempt {
			t.Errorf("%q is exempt, but it resolves an identity from supplied or ambient inputs and refuses "+
				"loudly without one, so it is usable here", verb)
		}
	}

	// The derivation reads the list rather than carrying its own copy of the
	// same set. The fixture's serve and mcp commands are runnable and otherwise
	// indistinguishable from its work command, which is derived; they are
	// excluded, and the only thing that distinguishes them is their presence
	// here.
	surface := fixtureCommandSurface()
	derived := toolSpecNames(deriveCommandTools(surface))
	if !containsStr(derived, "cli-work") {
		t.Fatalf("fixture precondition: an unexempt runnable command should be derived, got %v", derived)
	}
	var exemptInFixture int
	for _, cs := range surface {
		if !cs.Runnable {
			continue
		}
		if _, exempt := CommandExempted(cs.Descriptor.Path); !exempt {
			continue
		}
		exemptInFixture++
		if name := commandToolName(cs.Descriptor.Path); containsStr(derived, name) {
			t.Errorf("%q is on the exemption list but was derived as %q, so the derivation is not reading the list",
				cs.Descriptor.Path, name)
		}
	}
	if exemptInFixture == 0 {
		t.Error("the fixture contains no exempt command, so the exclusion is untested")
	}

	// The exported reader is the one other packages consume, and it must not
	// hand out the slice the derivation reads.
	published := CommandExemptions()
	if len(published) != len(commandExemptions) {
		t.Errorf("CommandExemptions() published %d entries for %d declared", len(published), len(commandExemptions))
	}
	if len(published) > 0 {
		published[0] = CommandExemption{Path: "mutated", Reason: "mutated"}
		if commandExemptions[0].Path == "mutated" {
			t.Error("CommandExemptions() returned the live slice; a caller can alter what the derivation reads")
		}
	}
}

// TestCommandToolArgumentsFollowTheFlagWords asserts a derived property carries
// the flag's own words in snake_case, and that the derived shapes match the
// flags they came from.
//
// The load-bearing case is a multi-word flag: --output-dir is sent as
// output_dir, which is the spelling the hand-shaped gen-catalog tool already
// carries, so derivation and the shipped surface agree rather than diverging.
func TestCommandToolArgumentsFollowTheFlagWords(t *testing.T) {
	var work commandTool
	for _, cs := range fixtureCommandSurface() {
		if cs.Descriptor.Path == "aggrega work" {
			work = commandTool{
				name:       commandToolName(cs.Descriptor.Path),
				path:       commandArgvPath(cs.Descriptor.Path),
				arguments:  commandArguments(cs.Descriptor),
				positional: cs.Descriptor.Positional,
			}
		}
	}
	if len(work.arguments) == 0 {
		t.Fatal("no arguments derived for the fixture work command")
	}

	byProperty := map[string]commandArgument{}
	for _, a := range work.arguments {
		byProperty[a.property] = a
	}
	for _, want := range []struct {
		property string
		flag     string
		jsonType string
		repeated bool
	}{
		{"output_dir", "output-dir", "string", false},
		{"dry_run", "dry-run", "boolean", false},
		{"depth", "depth", "integer", false},
		{"catalog", "catalog", "array", true},
		{"workspace_root", "workspace-root", "string", false},
	} {
		got, ok := byProperty[want.property]
		if !ok {
			t.Errorf("no property %q derived; got %v", want.property, work.acceptedProperties())
			continue
		}
		if got.flag != want.flag || got.jsonType != want.jsonType || got.repeated != want.repeated {
			t.Errorf("property %q = flag %q/%s/repeated=%v, want flag %q/%s/repeated=%v",
				want.property, got.flag, got.jsonType, got.repeated, want.flag, want.jsonType, want.repeated)
		}
	}

	// A hidden flag is not part of the documented surface and is not derived.
	if _, ok := byProperty["secret"]; ok {
		t.Errorf("a hidden flag was derived into the tool surface: %v", work.acceptedProperties())
	}

	// The shipped hand-shaped tool spells the same flag the same way, which is
	// the agreement this tier exists to make permanent.
	genCatalog, ok := lookupTool("gen-catalog")
	if !ok {
		t.Fatal("the curated gen-catalog tool is absent")
	}
	if !strings.Contains(genCatalog.inputSchema, `"output_dir"`) {
		t.Errorf("gen-catalog's schema no longer carries output_dir; derivation and the shipped surface have diverged")
	}
	if commandArgumentName("output-dir") != "output_dir" {
		t.Errorf("commandArgumentName(--output-dir) = %q, want output_dir", commandArgumentName("output-dir"))
	}
}

// TestGeneratedCommandToolIsInvocableByName drives a generated tool through the
// same tools/call path a curated tool uses and asserts the command actually ran:
// the argument vector it received, and its real output coming back as tool data.
func TestGeneratedCommandToolIsInvocableByName(t *testing.T) {
	var gotArgs []string
	s := newCommandToolServer(t, func(_ context.Context, _ string, args []string, stdout, stderr io.Writer) error {
		gotArgs = args
		_, _ = io.WriteString(stdout, "wrote 3 files\n")
		_, _ = io.WriteString(stderr, "notice: overlay applied\n")
		return nil
	})

	res := callTool(t, s, "cli-work", map[string]any{
		"output_dir": "/tmp/out",
		"dry_run":    true,
		"depth":      7,
		"catalog":    []string{"a", "b"},
	})
	if res.IsError {
		t.Fatalf("cli-work reported error: %s", res.Content[0].Text)
	}

	// The flags are emitted in the derived order, so one set of arguments always
	// produces one argument vector. The fixture server serves a workspace of its
	// own, so every command it runs leads with that root.
	served := "--workspace-root=" + s.launchRoot
	want := []string{served, "work", "--catalog=a", "--catalog=b", "--depth=7", "--dry-run=true", "--output-dir=/tmp/out"}
	if strings.Join(gotArgs, " ") != strings.Join(want, " ") {
		t.Errorf("argv = %v, want %v", gotArgs, want)
	}
	// The command's real output is what comes back.
	if !strings.Contains(res.Content[0].Text, "wrote 3 files") {
		t.Errorf("tool result dropped the command's output: %q", res.Content[0].Text)
	}
	if !strings.Contains(res.Content[0].Text, "overlay applied") {
		t.Errorf("tool result dropped the command's diagnostics: %q", res.Content[0].Text)
	}
	var payload commandToolResultPayload
	if err := json.Unmarshal(res.StructuredContent, &payload); err != nil {
		t.Fatalf("unmarshal structured payload: %v", err)
	}
	if payload.Command != "aggrega "+strings.Join(want, " ") {
		t.Errorf("structured payload command = %q", payload.Command)
	}

	// A nested command's path becomes the argument vector that selects it.
	res2 := callTool(t, s, "cli-group-nested", map[string]any{})
	if res2.IsError {
		t.Fatalf("cli-group-nested reported error: %s", res2.Content[0].Text)
	}
	if strings.Join(gotArgs, " ") != served+" group nested" {
		t.Errorf("nested argv = %v, want [%s group nested]", gotArgs, served)
	}

	// Positional arguments go behind a bare double dash, so a value beginning
	// with a dash is read as a value rather than as a flag.
	res3 := callTool(t, s, "cli-inspect", map[string]any{"args": []string{"-weird-name"}})
	if res3.IsError {
		t.Fatalf("cli-inspect reported error: %s", res3.Content[0].Text)
	}
	if strings.Join(gotArgs, " ") != served+" inspect -- -weird-name" {
		t.Errorf("positional argv = %v, want [%s inspect -- -weird-name]", gotArgs, served)
	}
}

// TestGeneratedCommandToolReturnsTheCommandsBytesVerbatim pins the channel a
// caller reads a DOCUMENT from, as opposed to the one it reads a report from.
//
// A capability whose product is a document — the serialized graph a run hands
// back — reaches this surface by running the command that writes it, so the tool
// returns whatever that command wrote. That makes the two surfaces' documents one
// document by construction rather than by agreement, and this is what holds the
// transport to it: the structured payload's output field carries the command's
// stream byte for byte, trailing newline included.
//
// The text content is deliberately NOT that channel and is asserted here as
// differing: it is trimmed and, when the command wrote diagnostics, has a block
// appended. A caller parsing a document from the text form would be parsing a
// presentation of it.
func TestGeneratedCommandToolReturnsTheCommandsBytesVerbatim(t *testing.T) {
	// Shapes a reshaping transport disturbs: two-space indentation, interior
	// newlines, and a trailing newline the structured writer always emits.
	const document = "{\n  \"apiVersion\": \"aggrega.ai/v1beta1\",\n  \"kind\": \"IR\",\n  \"spec\": {\n    \"nodes\": {}\n  }\n}\n"

	s := newCommandToolServer(t, func(_ context.Context, _ string, _ []string, stdout, stderr io.Writer) error {
		_, _ = io.WriteString(stdout, document)
		_, _ = io.WriteString(stderr, "notice: something advisory\n")
		return nil
	})

	res := callTool(t, s, "cli-work", map[string]any{})
	if res.IsError {
		t.Fatalf("cli-work reported error: %s", res.Content[0].Text)
	}
	var payload commandToolResultPayload
	if err := json.Unmarshal(res.StructuredContent, &payload); err != nil {
		t.Fatalf("unmarshal structured payload: %v", err)
	}
	if payload.Output != document {
		t.Errorf("the tool reshaped the command's stream\n--- returned ---\n%q\n--- written ---\n%q",
			payload.Output, document)
	}
	if res.Content[0].Text == document {
		t.Error("the text content equals the document, so the distinction this pins does not exist and a caller " +
			"cannot be told which channel to read")
	}
}

// TestGeneratedCommandToolSurfacesAFailure asserts a command that exits non-zero
// comes back as a tool-level failure carrying the command's own diagnostics,
// rather than as an opaque protocol error.
func TestGeneratedCommandToolSurfacesAFailure(t *testing.T) {
	s := newCommandToolServer(t, func(_ context.Context, _ string, _ []string, _, stderr io.Writer) error {
		_, _ = io.WriteString(stderr, "E0001: release.yaml: no such file")
		return errDummyExit
	})
	res := callTool(t, s, "cli-work", map[string]any{})
	if !res.IsError {
		t.Fatal("a non-zero exit was not reported as a tool-level failure")
	}
	if !strings.Contains(res.Content[0].Text, "E0001") {
		t.Errorf("failure result dropped the command's diagnostics: %q", res.Content[0].Text)
	}
}

// TestGeneratedCommandToolRefusesAnUnknownProperty asserts an argument the
// command does not declare is refused, naming what the tool accepts. A silently
// dropped argument reads to a caller as an argument that was honored.
//
// The refusal travels as a tool result rather than as an error envelope: the
// tool exists and the caller corrects the call by re-spelling the property, so
// it is the channel a model reads.
func TestGeneratedCommandToolRefusesAnUnknownProperty(t *testing.T) {
	var ran bool
	s := newCommandToolServer(t, func(_ context.Context, _ string, _ []string, _, _ io.Writer) error {
		ran = true
		return nil
	})
	params, _ := json.Marshal(callToolParams{
		Name:      "cli-work",
		Arguments: mustJSON(t, map[string]any{"output-dir": "/tmp/out"}),
	})
	res, rpcErr := s.handleToolsCall(context.Background(), params)
	if rpcErr != nil {
		t.Fatalf("argument refusal travelled as an error envelope: %+v", rpcErr)
	}
	cr, ok := res.(*callToolResult)
	if !ok || !cr.IsError {
		t.Fatalf("kebab-spelled property = %+v, want a tool result marked as a failure", res)
	}
	if !strings.Contains(cr.Content[0].Text, "output_dir") {
		t.Errorf("refusal does not name the accepted spelling: %q", cr.Content[0].Text)
	}
	if ran {
		t.Error("the command ran despite an unaccepted argument")
	}
}

// TestCommandToolsAreDiscoverableThroughTheCapabilityTool asserts the generated
// tools reach a client both ways they can: announced in tools/list, indexed in
// full by the capability tool, and invocable by the name either surface gives.
//
// The listing half is the one that decides whether a client can call them at
// all. A client registers the definitions tools/list handed it, so a generated
// tool reachable only through the capability tool would be a name on the wire
// that no model is holding a definition for — discoverable by a reader of this
// package and by nobody else.
func TestCommandToolsAreDiscoverableThroughTheCapabilityTool(t *testing.T) {
	s := newCommandToolServer(t, func(_ context.Context, _ string, _ []string, stdout, _ io.Writer) error {
		_, _ = io.WriteString(stdout, "ok")
		return nil
	})

	res, rpcErr := s.handleToolsList(context.Background())
	if rpcErr != nil {
		t.Fatalf("tools/list: %+v", rpcErr)
	}
	list := res.(listToolsResult)
	listed := make(map[string]bool, len(list.Tools))
	generated := 0
	for _, tl := range list.Tools {
		listed[tl.Name] = true
		if strings.HasPrefix(tl.Name, commandToolPrefix) {
			generated++
		}
	}
	for _, name := range toolSpecNames(deriveCommandTools(fixtureCommandSurface())) {
		if !listed[name] {
			t.Errorf("tools/list omits the generated tool %q, so a client holds no definition for it", name)
		}
	}
	if generated == 0 {
		t.Fatal("tools/list named no generated tool at all, so the assertion above ran over nothing")
	}

	// The capability tool indexes every one of them, and hands back the full
	// definition of any that is named.
	payload := indexOf(t, s)
	surfaced := capabilityNames(payload)
	want := toolSpecNames(deriveCommandTools(fixtureCommandSurface()))
	if missing := missingFrom(want, surfaced); len(missing) > 0 {
		t.Errorf("capability listing omits generated tools: %v", missing)
	}
	for _, e := range payload.Index {
		if !strings.HasPrefix(e.Name, commandToolPrefix) {
			continue
		}
		if strings.TrimSpace(e.Summary) == "" {
			t.Errorf("generated tool %q is indexed with no purpose", e.Name)
		}
	}
	defined := definitionsOf(t, s, want...)
	if len(defined.Capabilities) != len(want) {
		t.Fatalf("naming %d generated tool(s) returned %d definition(s)", len(want), len(defined.Capabilities))
	}
	for _, c := range defined.Capabilities {
		if c.Description == "" || len(c.InputSchema) == 0 {
			t.Errorf("generated tool %q came back without a full definition", c.Name)
		}
		var schema map[string]any
		if err := json.Unmarshal(c.InputSchema, &schema); err != nil {
			t.Errorf("generated tool %q has an unparseable input schema: %v", c.Name, err)
		}
	}

	// Every surfaced name is invocable by that name — discovery and dispatch
	// agree, which is what makes the listing actionable rather than decorative.
	for _, name := range want {
		if _, ok := s.lookupTool(name); !ok {
			t.Errorf("surfaced tool %q is not invocable by name", name)
		}
	}
}

// TestCommandToolDiscoveryIsByteStable asserts the discovery surface is
// byte-identical across independently constructed sessions, which is the
// property a diff-based reviewer and a caching client rely on.
//
// It compares the marshalled bytes rather than the order of a name list: a
// listing can hold its order while a description or a schema fragment moves.
func TestCommandToolDiscoveryIsByteStable(t *testing.T) {
	render := func() []byte {
		s := newCommandToolServer(t, nil)
		res := callTool(t, s, describeCapabilitiesName, describeCapabilitiesArgs{})
		return res.StructuredContent
	}
	first := render()
	for i := 0; i < 3; i++ {
		if got := render(); string(got) != string(first) {
			t.Fatalf("capability discovery is not byte-stable across sessions (run %d):\n first %s\n got   %s",
				i+2, first, got)
		}
	}

	// tools/list is stable for the same reason and must stay the curated set.
	renderList := func() []byte {
		s := newCommandToolServer(t, nil)
		res, _ := s.handleToolsList(context.Background())
		b, err := json.Marshal(res)
		if err != nil {
			t.Fatalf("marshal tools/list: %v", err)
		}
		return b
	}
	firstList := renderList()
	if got := renderList(); string(got) != string(firstList) {
		t.Errorf("tools/list is not byte-stable across sessions")
	}

	// The derived order is the catalog's, which is the command tree's own
	// depth-first pre-order, so it does not depend on map iteration.
	a := toolSpecNames(deriveCommandTools(fixtureCommandSurface()))
	for i := 0; i < 3; i++ {
		b := toolSpecNames(deriveCommandTools(fixtureCommandSurface()))
		if strings.Join(a, ",") != strings.Join(b, ",") {
			t.Fatalf("derived tool order is unstable: %v then %v", a, b)
		}
	}
}

// TestCommandToolDefinitionsStayModest records the generated tools' definition
// budget and fails if it balloons. Every one of them is announced in the tool
// list a client receives on connecting, so carrying each command's full
// long-form help here rather than serving it from cli:// would make that
// listing the largest thing the server emits.
func TestCommandToolDefinitionsStayModest(t *testing.T) {
	specs := deriveCommandTools(fixtureCommandSurface())
	perTool := 0
	for i := range specs {
		perTool += len(specs[i].name) + len(specs[i].description) + len(specs[i].inputSchema)
	}
	if len(specs) == 0 {
		t.Fatal("no generated tools to measure")
	}
	average := perTool / len(specs)
	t.Logf("generated command tools: %d tools, %d bytes, ~%d bytes each", len(specs), perTool, average)

	// A definition carrying a command's one-line help and its flag schema runs
	// a few hundred bytes; one carrying the full long-form help runs into the
	// thousands. This trips on the latter.
	const ceiling = 1800
	if average > ceiling {
		t.Errorf("generated tool definitions average %d bytes, over %d; the long-form help belongs in the cli:// resource, not in every definition", average, ceiling)
	}
}

// declaredArityTree is a command tree whose leaves declare each arity a tool
// has to advertise: none, exactly one, one or none with a flag form that takes
// none, and a repeated last argument.
func declaredArityTree() *cobra.Command {
	root := &cobra.Command{Use: "aggrega", Short: "the compiler"}
	leaf := func(name string, flags func(*cobra.Command), p cliargs.Positional) {
		c := &cobra.Command{Use: name, Short: "Runs " + name, RunE: func(*cobra.Command, []string) error { return nil }}
		if flags != nil {
			flags(c)
		}
		cliargs.Declare(c, p, nil)
		root.AddCommand(c)
	}
	leaf("none", nil, cliargs.Positional{Forms: []cliargs.Form{{}}})
	leaf("one", nil, cliargs.Positional{Forms: []cliargs.Form{{Args: []cliargs.Arg{{Name: "identifier"}}}}})
	leaf("flagform", func(c *cobra.Command) { c.Flags().Bool("list-kinds", false, "List") },
		cliargs.Positional{Forms: []cliargs.Form{
			{Args: []cliargs.Arg{{Name: "entity-path", Optional: true}}},
			{When: []string{"list-kinds"}},
		}})
	leaf("many", nil, cliargs.Positional{Forms: []cliargs.Form{{Args: []cliargs.Arg{{Name: "reference", Repeated: true}}}}})
	return root
}

// TestCommandToolAdvertisesTheDeclaredArity asserts a generated tool's schema
// and description state the arity its command's declaration states, and a tool
// whose command takes no positional argument refuses the property.
func TestCommandToolAdvertisesTheDeclaredArity(t *testing.T) {
	specs := map[string]toolSpec{}
	for _, sp := range deriveCommandTools(projectCommandSurface(declaredArityTree())) {
		specs[sp.name] = sp
	}
	type schema struct {
		Properties map[string]struct {
			Type     string `json:"type"`
			MinItems *int   `json:"minItems"`
			MaxItems *int   `json:"maxItems"`
		} `json:"properties"`
	}
	read := func(name string) (toolSpec, schema) {
		sp, ok := specs[name]
		if !ok {
			t.Fatalf("no tool %s derived", name)
		}
		var sc schema
		if err := json.Unmarshal([]byte(sp.inputSchema), &sc); err != nil {
			t.Fatalf("%s: schema does not parse: %v", name, err)
		}
		return sp, sc
	}
	intp := func(p *int) any {
		if p == nil {
			return nil
		}
		return *p
	}

	sp, sc := read("cli-none")
	if _, has := sc.Properties["args"]; has {
		t.Errorf("cli-none advertises an args property: %s", sp.inputSchema)
	}
	if strings.Contains(sp.description, "Positional arguments") {
		t.Errorf("cli-none describes positional arguments: %s", sp.description)
	}
	res, refused := commandToolFor(t, sp).argv(nil, map[string]json.RawMessage{"args": json.RawMessage(`["x"]`)})
	if res != nil || !strings.Contains(refused, `"args"`) {
		t.Errorf("cli-none accepted args: argv=%v refusal=%q", res, refused)
	}

	for _, c := range []struct {
		tool     string
		min, max any
		usage    string
	}{
		{"cli-one", 1, 1, "<identifier>"},
		{"cli-flagform", nil, 1, "[entity-path] | --list-kinds"},
		{"cli-many", 1, nil, "<reference>..."},
	} {
		sp, sc := read(c.tool)
		a, has := sc.Properties["args"]
		if !has {
			t.Errorf("%s has no args property: %s", c.tool, sp.inputSchema)
			continue
		}
		if intp(a.MinItems) != c.min || intp(a.MaxItems) != c.max {
			t.Errorf("%s args minItems=%v maxItems=%v, want %v and %v", c.tool, intp(a.MinItems), intp(a.MaxItems), c.min, c.max)
		}
		want := "Positional arguments go in `args`, in the order the command reads them: " + c.usage + "."
		if !strings.Contains(sp.description, want) {
			t.Errorf("%s description = %q, want it to contain %q", c.tool, sp.description, want)
		}
	}
}

// commandToolFor rebuilds the commandTool a spec was derived from, through the
// derivation's own descriptor.
func commandToolFor(t *testing.T, sp toolSpec) commandTool {
	t.Helper()
	for _, cs := range projectCommandSurface(declaredArityTree()) {
		if cs.Descriptor.Path == sp.commandPath {
			return commandTool{
				name:       sp.name,
				path:       commandArgvPath(cs.Descriptor.Path),
				arguments:  commandArguments(cs.Descriptor),
				positional: cs.Descriptor.Positional,
			}
		}
	}
	t.Fatalf("no command %s", sp.commandPath)
	return commandTool{}
}

// TestAForwardingCommandToolForwardsItsArgumentsVerbatim asserts a command that
// passes its arguments on is offered an unbounded `args` property, and that the
// tool hands them on as a terminal user would type them: after the flag words
// and with no double dash, which the plugin reading them would otherwise
// receive. A command that parses its own flags keeps the double dash.
func TestAForwardingCommandToolForwardsItsArgumentsVerbatim(t *testing.T) {
	root := &cobra.Command{Use: "aggrega", Short: "the compiler"}
	declare := func(c *cobra.Command) {
		c.Flags().Bool("alien", false, "moo like an alien")
		cliargs.Declare(c, cliargs.Positional{Forms: []cliargs.Form{
			{Args: []cliargs.Arg{{Name: "argument", Optional: true, Repeated: true}}},
		}}, nil)
		root.AddCommand(c)
	}
	declare(&cobra.Command{Use: "moo", Short: "Moo", DisableFlagParsing: true, RunE: func(*cobra.Command, []string) error { return nil }})
	declare(&cobra.Command{Use: "parsed", Short: "Parsed", RunE: func(*cobra.Command, []string) error { return nil }})

	specs := map[string]toolSpec{}
	for _, cs := range projectCommandSurface(root) {
		if cs.Descriptor.Path == "aggrega" {
			continue
		}
		sp := deriveCommandTool(cs.Descriptor, cs.ForwardsFlags)
		specs[sp.name] = sp
	}
	surfaces := map[string]CommandSurface{}
	for _, cs := range projectCommandSurface(root) {
		surfaces[cs.Descriptor.Path] = cs
	}
	toolOf := func(path string) commandTool {
		cs := surfaces[path]
		return commandTool{
			name:          commandToolName(cs.Descriptor.Path),
			path:          commandArgvPath(cs.Descriptor.Path),
			arguments:     commandArguments(cs.Descriptor),
			positional:    cs.Descriptor.Positional,
			forwardsFlags: cs.ForwardsFlags,
		}
	}

	sp, ok := specs["cli-moo"]
	if !ok {
		t.Fatalf("no cli-moo tool derived: %v", specs)
	}
	var sc struct {
		Properties map[string]struct {
			MinItems *int `json:"minItems"`
			MaxItems *int `json:"maxItems"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(sp.inputSchema), &sc); err != nil {
		t.Fatalf("schema does not parse: %v", err)
	}
	args, has := sc.Properties["args"]
	if !has || args.MinItems != nil || args.MaxItems != nil {
		t.Errorf("args must be offered with no bound: %s", sp.inputSchema)
	}
	if !strings.Contains(sp.description, "as written") {
		t.Errorf("the description does not say the arguments reach the command as written: %s", sp.description)
	}

	supplied := map[string]json.RawMessage{
		"alien": json.RawMessage(`true`),
		"args":  json.RawMessage(`["--x","y"]`),
	}
	got, refused := toolOf("aggrega moo").argv(nil, supplied)
	if refused != "" || !reflect.DeepEqual(got, []string{"moo", "--alien=true", "--x", "y"}) {
		t.Errorf("forwarding argv = %q (refused %q); want [moo --alien=true --x y]", got, refused)
	}
	got, refused = toolOf("aggrega parsed").argv(nil, supplied)
	if refused != "" || !reflect.DeepEqual(got, []string{"parsed", "--alien=true", "--", "--x", "y"}) {
		t.Errorf("parsing argv = %q (refused %q); want [parsed --alien=true -- --x y]", got, refused)
	}
}

// TestACommandToolMarksTheFlagsItsCommandRequires asserts a generated tool's
// schema lists, under "required", the properties of the flags its command
// requires, in flag order, and omits the key for a command requiring none.
func TestACommandToolMarksTheFlagsItsCommandRequires(t *testing.T) {
	root := &cobra.Command{Use: "aggrega", Short: "the compiler"}
	leaf := func(parent *cobra.Command, name string, flags func(*cobra.Command)) {
		c := &cobra.Command{Use: name, Short: "Runs " + name, RunE: func(*cobra.Command, []string) error { return nil }}
		flags(c)
		cliargs.Declare(c, cliargs.Positional{Forms: []cliargs.Form{{}}}, nil)
		parent.AddCommand(c)
	}
	leaf(root, "build", func(c *cobra.Command) {
		c.Flags().String("release", "", "the Release `file`")
		c.Flags().String("output-dir", "", "the output `directory`")
		_ = c.MarkFlagRequired("release")
	})
	cache := &cobra.Command{Use: "cache", Short: "cache"}
	root.AddCommand(cache)
	leaf(cache, "evict", func(c *cobra.Command) {
		c.Flags().String("max-size", "", "the `size` cap")
		_ = c.MarkFlagRequired("max-size")
	})
	leaf(root, "plain", func(c *cobra.Command) { c.Flags().String("name", "", "a name") })

	specs := map[string]toolSpec{}
	for _, sp := range deriveCommandTools(projectCommandSurface(root)) {
		specs[sp.name] = sp
	}
	required := func(name string) []string {
		sp, ok := specs[name]
		if !ok {
			t.Fatalf("no tool %s derived", name)
		}
		var sc struct {
			Required []string `json:"required"`
		}
		if err := json.Unmarshal([]byte(sp.inputSchema), &sc); err != nil {
			t.Fatalf("%s: schema does not parse: %v", name, err)
		}
		return sc.Required
	}
	if got := required("cli-build"); !reflect.DeepEqual(got, []string{"release"}) {
		t.Errorf("cli-build requires %v, want [release]", got)
	}
	if got := required("cli-cache-evict"); !reflect.DeepEqual(got, []string{"max_size"}) {
		t.Errorf("cli-cache-evict requires %v, want [max_size]", got)
	}
	if got := required("cli-plain"); got != nil {
		t.Errorf("cli-plain requires %v, want nothing", got)
	}
}
