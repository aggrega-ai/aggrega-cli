// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package clidocs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/aggrega-ai/aggrega-cli/internal/clisurface"
)

func TestRenderFlagSetSortsAndSkipsHidden(t *testing.T) {
	cmd := &cobra.Command{Use: "demo"}
	cmd.Flags().String("zulu", "", "last flag")
	cmd.Flags().String("alpha", "def", "first flag")
	cmd.Flags().String("secret", "", "hidden flag")
	_ = cmd.Flags().MarkHidden("secret")

	// Routed through the catalog rather than the flag set, so the projection's
	// capture of a hidden flag is exercised alongside the rendering policy.
	out := renderFlagSet(clisurface.Catalog(cmd)[0].LocalFlags)
	ai := strings.Index(out, "`--alpha`")
	zi := strings.Index(out, "`--zulu`")
	if ai == -1 || zi == -1 {
		t.Fatalf("expected both flags rendered:\n%s", out)
	}
	if ai > zi {
		t.Errorf("flags not sorted by name:\n%s", out)
	}
	if strings.Contains(out, "secret") {
		t.Errorf("hidden flag leaked into output:\n%s", out)
	}
	if !strings.Contains(out, "| `--alpha` | `def` | first flag |") {
		t.Errorf("default not rendered as expected:\n%s", out)
	}
}

// newTestTree builds a small cobra tree that exercises leaf commands,
// subcommands, flags, and long-form descriptions without any machine-specific
// defaults. It carries one family whose subcommands mix flag-bearing with
// flagless and one family that is wholly flagless and wholly undescribed, so
// every way a subcommand block can be suppressed is reachable: no flags, no
// description, and neither.
//
// The long-form descriptions are hard-wrapped over several lines with a
// blank-line paragraph break, because that is the shape real command help has
// and it is the shape the verbatim rendering has to carry through unchanged.
func newTestTree() *cobra.Command {
	root := &cobra.Command{Use: "aggrega", Short: "root"}
	root.PersistentFlags().String("workspace-root", "", "workspace root path")

	build := &cobra.Command{
		Use:   "build",
		Short: "compile",
		Long: "Compile the thing, hard-wrapped\nthe way a terminal wants it.\n\n" +
			"A second paragraph, so the blank-line break is carried through.",
		Run: func(*cobra.Command, []string) {},
	}
	build.Flags().String("release", "", "release file")

	auth := &cobra.Command{Use: "auth", Short: "identity"}
	auth.AddCommand(&cobra.Command{Use: "token", Short: "get token", Run: func(*cobra.Command, []string) {}})

	capture := &cobra.Command{Use: "capture", Short: "freeze config", Run: func(*cobra.Command, []string) {}}
	capture.Flags().Bool("all-plugins", false, "capture every plugin socket")
	initCmd := &cobra.Command{Use: "init", Short: "seed config", Run: func(*cobra.Command, []string) {}}
	initCmd.Flags().String("registry", "", "registry host to seed")
	// Flagless but described, so a subcommand carrying only a description is
	// exercised: it contributes a description block and no flags table.
	show := &cobra.Command{
		Use:   "show",
		Short: "print config",
		Long:  "Print the configuration that applies\nright now.",
		Run:   func(*cobra.Command, []string) {},
	}

	config := &cobra.Command{Use: "config", Short: "configuration"}
	config.AddCommand(capture, initCmd, show)

	root.AddCommand(build, auth, config)
	return root
}

// descriptorFor returns the catalog entry for path, failing the test when the
// tree does not carry it, so a renamed fixture command fails loudly rather than
// leaving an assertion to pass over a zero value.
func descriptorFor(t *testing.T, cat []clisurface.Descriptor, path string) clisurface.Descriptor {
	t.Helper()
	for _, d := range cat {
		if d.Path == path {
			return d
		}
	}
	t.Fatalf("no catalog entry for %q", path)
	return clisurface.Descriptor{}
}

func TestRenderSubcommandDetailTablePerFlagBearingSubcommand(t *testing.T) {
	cat := clisurface.Catalog(newTestTree())
	out := renderSubcommandDetail(descriptorFor(t, cat, "aggrega config"), cat)

	captureAt := strings.Index(out, "**`aggrega config capture` flags**")
	initAt := strings.Index(out, "**`aggrega config init` flags**")
	if captureAt == -1 || initAt == -1 {
		t.Fatalf("expected a labelled table for each flag-bearing subcommand:\n%s", out)
	}
	if captureAt > initAt {
		t.Errorf("subcommand tables not in the order the subcommand table lists them:\n%s", out)
	}
	if !strings.Contains(out, "| `--all-plugins` | `false` | capture every plugin socket |") {
		t.Errorf("subcommand flag row not rendered as expected:\n%s", out)
	}
	// A subcommand declaring no flags of its own carries no flags table, even
	// when it is present on the page for its description.
	if strings.Contains(out, "**`aggrega config show` flags**") {
		t.Errorf("flagless subcommand rendered a table:\n%s", out)
	}
}

// TestRenderSubcommandDetailPublishesSubcommandLongHelp is the subcommand half
// of the property the whole generated region exists for: a subcommand has no
// page of its own, so its long-form help reaches a reader only if the parent's
// page carries it. It also pins the flagless-but-described case, where the
// description is the sole reason the subcommand appears at all.
func TestRenderSubcommandDetailPublishesSubcommandLongHelp(t *testing.T) {
	cat := clisurface.Catalog(newTestTree())
	out := renderSubcommandDetail(descriptorFor(t, cat, "aggrega config"), cat)

	descAt := strings.Index(out, "**`aggrega config show` description**")
	if descAt == -1 {
		t.Fatalf("flagless subcommand's description missing from the parent page:\n%s", out)
	}
	if !strings.Contains(out, "Print the configuration that applies\nright now.") {
		t.Errorf("subcommand long help not carried through verbatim:\n%s", out)
	}
	// A described subcommand's description sits above its own flags table, so
	// one subcommand's material stays together.
	initDesc := strings.Index(out, "**`aggrega config init` description**")
	initFlags := strings.Index(out, "**`aggrega config init` flags**")
	if initDesc != -1 && initDesc > initFlags {
		t.Errorf("subcommand description rendered below its own flags table:\n%s", out)
	}
}

// TestRenderSubcommandDetailPublishesSubcommandSynopsis pins that every visible
// subcommand carries its synopsis inside the generated region, so the drift
// check sees it and no hand-written copy is left on the page. The synopsis
// block sits above the subcommand's description.
func TestRenderSubcommandDetailPublishesSubcommandSynopsis(t *testing.T) {
	cat := clisurface.Catalog(newTestTree())

	out := renderSubcommandDetail(descriptorFor(t, cat, "aggrega auth"), cat)
	want := "**`aggrega auth token` synopsis**\n\n```\naggrega auth token\n```"
	if !strings.Contains(out, want) {
		t.Errorf("subcommand synopsis block missing or malformed:\n%s", out)
	}

	out = renderSubcommandDetail(descriptorFor(t, cat, "aggrega config"), cat)
	synAt := strings.Index(out, "**`aggrega config show` synopsis**")
	descAt := strings.Index(out, "**`aggrega config show` description**")
	if synAt == -1 || descAt == -1 || synAt > descAt {
		t.Errorf("synopsis must precede the subcommand's description:\n%s", out)
	}
}

func TestRenderSubcommandDetailSuppressedWhenNoVisibleSubcommand(t *testing.T) {
	root := newTestTree()
	hiddenOnly := &cobra.Command{Use: "internal", Short: "family of hidden commands"}
	hiddenOnly.AddCommand(&cobra.Command{Use: "probe", Short: "hidden", Hidden: true, Run: func(*cobra.Command, []string) {}})
	root.AddCommand(hiddenOnly)
	cat := clisurface.Catalog(root)
	cases := []struct {
		name string
		path string
		why  string
	}{
		{"family whose subcommands are all hidden", "aggrega internal", "its only subcommand is hidden"},
		{"leaf command", "aggrega build", "it has no subcommands at all"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := renderSubcommandDetail(descriptorFor(t, cat, tc.path), cat); got != "" {
				t.Errorf("expected no output because %s, got:\n%s", tc.why, got)
			}
		})
	}
}

// TestRenderCommandPublishesLongHelpVerbatim pins the property the drift check
// depends on: the long-form help is an input to the generated region, and it
// arrives byte-for-byte rather than rewrapped. Were it not read at all, the
// generated output and the page on disk would agree however far the help and
// the page diverged, and the check could never report a stale page.
func TestRenderCommandPublishesLongHelpVerbatim(t *testing.T) {
	cat := clisurface.Catalog(newTestTree())
	out := renderCommand(descriptorFor(t, cat, "aggrega build"), cat)

	if !strings.Contains(out, "**Description**") {
		t.Fatalf("no description section rendered for a command declaring long help:\n%s", out)
	}
	want := "```\nCompile the thing, hard-wrapped\nthe way a terminal wants it.\n\n" +
		"A second paragraph, so the blank-line break is carried through.\n```"
	if !strings.Contains(out, want) {
		t.Errorf("long help not fenced and carried through verbatim:\n%s", out)
	}
	// The description belongs between the synopsis and the flags, so a reader
	// meets the prose before the table it explains.
	descAt := strings.Index(out, "**Description**")
	synopsisAt := strings.Index(out, "**Synopsis**")
	flagsAt := strings.Index(out, "**Flags**")
	if !(synopsisAt < descAt && descAt < flagsAt) {
		t.Errorf("description not placed between the synopsis and the flags:\n%s", out)
	}
}

// TestRenderDescriptionSuppressedWhenUndeclared keeps the empty-string contract
// explicit, so a command with no long help renders no empty fenced block.
func TestRenderDescriptionSuppressedWhenUndeclared(t *testing.T) {
	for _, in := range []string{"", "   ", "\n\n", " \t\n "} {
		if got := renderDescription(in); got != "" {
			t.Errorf("renderDescription(%q) = %q, want empty", in, got)
		}
	}
}

func TestRenderCommandPlacesSubcommandFlagsAfterTheSubcommandTable(t *testing.T) {
	cat := clisurface.Catalog(newTestTree())
	out := renderCommand(descriptorFor(t, cat, "aggrega config"), cat)

	subsAt := strings.Index(out, "**Subcommands**")
	flagsAt := strings.Index(out, "**`aggrega config capture` flags**")
	if subsAt == -1 || flagsAt == -1 {
		t.Fatalf("expected both the subcommand table and a subcommand flags table:\n%s", out)
	}
	if subsAt > flagsAt {
		t.Errorf("subcommand flags rendered before the subcommand table:\n%s", out)
	}
}

// TestRenderCommandEmitsNoHeadings pins the property that makes regeneration
// safe for a page's inbound links: a markdown heading inside the generated
// region would publish a link target that moves whenever the command tree
// changes, so every label in the fragment is bold text instead.
func TestRenderCommandEmitsNoHeadings(t *testing.T) {
	cat := clisurface.Catalog(newTestTree())
	for _, cmd := range visibleCommands(cat, cat[0].Path) {
		for i, line := range strings.Split(renderCommand(cmd, cat), "\n") {
			if strings.HasPrefix(line, "#") {
				t.Errorf("%s: generated line %d is a heading and would create an anchor: %q", cmd.Path, i+1, line)
			}
		}
	}
}

func TestGenerateIsDeterministicAndPreservesCuratedProse(t *testing.T) {
	dir := t.TempDir()
	cliDir := filepath.Join(dir, "language-reference", "cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Curated build page with prose above and below the future block.
	curated := "# aggrega build\n\nCurated explanation that must survive.\n\n## Examples\n\nExample prose.\n"
	buildPage := filepath.Join(cliDir, "aggrega-build.md")
	if err := os.WriteFile(buildPage, []byte(curated), 0o644); err != nil {
		t.Fatal(err)
	}
	// Overview and global-flags pages present so those regions render.
	if err := os.WriteFile(filepath.Join(dir, "language-reference", "07-cli.md"), []byte("# CLI\n\noverview\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "global-flags.md"), []byte("# Global flags\n\nprose\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Generate(newTestTree(), dir); err != nil {
		t.Fatalf("first Generate: %v", err)
	}

	after1, err := os.ReadFile(buildPage)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after1), "Curated explanation that must survive.") {
		t.Errorf("curated leading prose lost:\n%s", after1)
	}
	if !strings.Contains(string(after1), "Example prose.") {
		t.Errorf("curated trailing prose lost:\n%s", after1)
	}
	if !strings.Contains(string(after1), "<!-- BEGIN GENERATED: cli-build -->") {
		t.Errorf("generated block missing:\n%s", after1)
	}
	// The command's long help reaches the published page, which is what makes a
	// change to that help show up as a difference against the committed page.
	if !strings.Contains(string(after1), "A second paragraph, so the blank-line break is carried through.") {
		t.Errorf("long help missing from the generated page:\n%s", after1)
	}
	// A page for a parent command with no page of its own is created.
	if _, err := os.Stat(filepath.Join(cliDir, "aggrega-auth.md")); err != nil {
		t.Errorf("expected auth page created: %v", err)
	}
	// A subcommand's flags reach the page of its parent command, which is the
	// only page the family has.
	configPage, err := os.ReadFile(filepath.Join(cliDir, "aggrega-config.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(configPage), "**`aggrega config init` flags**") {
		t.Errorf("subcommand flags table missing from the parent page:\n%s", configPage)
	}
	if !strings.Contains(string(configPage), "| `--registry` | — | registry host to seed |") {
		t.Errorf("subcommand flag row missing from the parent page:\n%s", configPage)
	}
	// A subcommand has no page of its own, so its long help reaches a reader
	// only through the page its family shares.
	if !strings.Contains(string(configPage), "**`aggrega config show` description**") {
		t.Errorf("subcommand description missing from the parent page:\n%s", configPage)
	}

	// Second run must be a byte-identical no-op across every page.
	res, err := Generate(newTestTree(), dir)
	if err != nil {
		t.Fatalf("second Generate: %v", err)
	}
	if len(res.Written) != 0 {
		t.Errorf("second run not idempotent, wrote: %v", res.Written)
	}
	after2, err := os.ReadFile(buildPage)
	if err != nil {
		t.Fatal(err)
	}
	if string(after1) != string(after2) {
		t.Errorf("build page not byte-identical across runs")
	}
}

// TestTheWaitingCommandsAreTheOnesTheirRowsDeclare pins the overview's list of
// commands that show the steps they wait on to the operation rows the command
// line applies that surface from: a command whose operation's row says so is
// listed, and one whose row says otherwise is not.
func TestTheWaitingCommandsAreTheOnesTheirRowsDeclare(t *testing.T) {
	got := renderWaitingCommands(clisurface.Catalog(newTestTree()))
	if !strings.Contains(got, "`aggrega config init`") {
		t.Errorf("the list leaves out `aggrega config init`, whose operation's row says it shows its waits; got %q", got)
	}
	for _, absent := range []string{"`aggrega build`", "`aggrega config show`", "`aggrega auth token`"} {
		if strings.Contains(got, absent) {
			t.Errorf("the list names %s, whose operation's row says it does not show its waits on the shared surface; got %q", absent, got)
		}
	}
}

// plantedTree builds root > group > leaf > deep, with the names given for the
// deepest command so a test can hide or rename it.
func plantedTree(deepName string, deepHidden bool) *cobra.Command {
	root := &cobra.Command{Use: "aggrega"}
	group := &cobra.Command{Use: "group", Run: func(*cobra.Command, []string) {}}
	leaf := &cobra.Command{Use: "leaf", Run: func(*cobra.Command, []string) {}}
	deep := &cobra.Command{Use: deepName, Hidden: deepHidden, Run: func(*cobra.Command, []string) {}}
	root.AddCommand(group)
	group.AddCommand(leaf)
	leaf.AddCommand(deep)
	return root
}

func TestCommandsBeyondRenderedDepthReportsAThirdLevel(t *testing.T) {
	got := CommandsBeyondRenderedDepth(clisurface.Catalog(plantedTree("deep", false)))
	if len(got) != 1 || got[0] != "aggrega group leaf deep" {
		t.Fatalf("want exactly the third-level command reported by path, got %v", got)
	}
	if got := CommandsBeyondRenderedDepth(clisurface.Catalog(plantedTree("deep", true))); len(got) != 0 {
		t.Errorf("a hidden deep command must not be reported, got %v", got)
	}
	for _, name := range []string{"help", "completion"} {
		if got := CommandsBeyondRenderedDepth(clisurface.Catalog(plantedTree(name, false))); len(got) != 0 {
			t.Errorf("a deep %q command must not be reported, got %v", name, got)
		}
	}
	shallow := &cobra.Command{Use: "aggrega"}
	g := &cobra.Command{Use: "group", Run: func(*cobra.Command, []string) {}}
	g.AddCommand(&cobra.Command{Use: "leaf", Run: func(*cobra.Command, []string) {}})
	shallow.AddCommand(g)
	if got := CommandsBeyondRenderedDepth(clisurface.Catalog(shallow)); len(got) != 0 {
		t.Errorf("a catalog two levels deep reports nothing, got %v", got)
	}
}

func TestPersistentFlagsOutsideRootReportsAMidTreeDeclaration(t *testing.T) {
	root := plantedTree("deep", false)
	root.PersistentFlags().String("rootflag", "", "declared at the root")
	if got := PersistentFlagsOutsideRoot(clisurface.Catalog(root)); len(got) != 0 {
		t.Fatalf("the root's own persistent flags are not reported, got %v", got)
	}
	group, _, err := root.Find([]string{"group"})
	if err != nil {
		t.Fatal(err)
	}
	group.PersistentFlags().String("midflag", "", "declared mid-tree")
	got := PersistentFlagsOutsideRoot(clisurface.Catalog(root))
	if len(got) != 1 || got[0] != "aggrega group --midflag" {
		t.Fatalf("want the mid-tree flag reported with its command and name, got %v", got)
	}
}
