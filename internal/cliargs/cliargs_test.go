// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cliargs

import (
	"errors"
	"reflect"
	"testing"

	"github.com/spf13/cobra"
)

var draftForms = Positional{Forms: []Form{
	{Args: []Arg{{Name: "kind"}, {Name: "name", Optional: true}}},
	{When: []string{"example"}, Args: []Arg{{Name: "name"}, {Name: "dir", Optional: true}}},
	{When: []string{"example", "list"}},
}}

func TestUsageRendersEveryForm(t *testing.T) {
	cases := []struct {
		name string
		p    Positional
		want string
	}{
		{"draft forms", Positional{Forms: []Form{
			{Args: []Arg{{Name: "kind"}, {Name: "name", Optional: true}}},
			{When: []string{"example"}, Args: []Arg{{Name: "name"}, {Name: "dir", Optional: true}}},
			{When: []string{"example", "list"}},
		}}, "<kind> [name] | --example <name> [dir] | --example --list"},
		{"optional repeated", Positional{Forms: []Form{{Args: []Arg{{Name: "uri", Optional: true, Repeated: true}}}}}, "[<uri>...]"},
		{"required repeated", Positional{Forms: []Form{{Args: []Arg{{Name: "reference", Repeated: true}}}}}, "<reference>..."},
		{"no arguments", Positional{Forms: []Form{{}}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.p.Usage(); got != c.want {
				t.Fatalf("Usage() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestBoundsOfEachShape(t *testing.T) {
	cases := []struct {
		name     string
		f        Form
		min, max int
	}{
		{"none", Form{}, 0, 0},
		{"required and optional", Form{Args: []Arg{{Name: "a"}, {Name: "b", Optional: true}}}, 1, 2},
		{"required repeated", Form{Args: []Arg{{Name: "a", Repeated: true}}}, 1, -1},
		{"optional repeated", Form{Args: []Arg{{Name: "a", Optional: true, Repeated: true}}}, 0, -1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			min, max := c.f.Bounds()
			if min != c.min || max != c.max {
				t.Fatalf("Bounds() = %d, %d; want %d, %d", min, max, c.min, c.max)
			}
		})
	}
}

func draftCommand(t *testing.T, check cobra.PositionalArgs) *cobra.Command {
	t.Helper()
	root := &cobra.Command{Use: "aggrega"}
	cmd := &cobra.Command{Use: "draft", Run: func(*cobra.Command, []string) {}}
	cmd.Flags().Bool("example", false, "")
	cmd.Flags().Bool("list", false, "")
	Declare(cmd, draftForms, check)
	root.AddCommand(cmd)
	return cmd
}

func TestValidatorChoosesTheMostSpecificForm(t *testing.T) {
	cmd := draftCommand(t, nil)
	changed := func(set ...string) func(string) bool {
		return func(f string) bool {
			for _, s := range set {
				if s == f {
					return true
				}
			}
			return false
		}
	}
	if got := draftForms.Select(changed()); !reflect.DeepEqual(got, draftForms.Forms[0]) {
		t.Fatalf("no flags selected %+v", got)
	}
	if got := draftForms.Select(changed("example")); !reflect.DeepEqual(got, draftForms.Forms[1]) {
		t.Fatalf("--example selected %+v", got)
	}
	if got := draftForms.Select(changed("example", "list")); !reflect.DeepEqual(got, draftForms.Forms[2]) {
		t.Fatalf("--example --list selected %+v", got)
	}
	if got := draftForms.Select(changed("list")); !reflect.DeepEqual(got, draftForms.Forms[0]) {
		t.Fatalf("--list alone selected %+v", got)
	}

	// The same choice through the command's validator.
	if err := cmd.Args(cmd, nil); err == nil {
		t.Fatal("default form accepted zero arguments")
	}
	if err := cmd.Args(cmd, []string{"component"}); err != nil {
		t.Fatalf("default form refused one argument: %v", err)
	}
	_ = cmd.Flags().Set("example", "true")
	if err := cmd.Args(cmd, []string{"a", "b"}); err != nil {
		t.Fatalf("--example refused two arguments: %v", err)
	}
	_ = cmd.Flags().Set("list", "true")
	if err := cmd.Args(cmd, nil); err != nil {
		t.Fatalf("--example --list refused zero arguments: %v", err)
	}
	if err := cmd.Args(cmd, []string{"x"}); err == nil {
		t.Fatal("--example --list accepted an argument")
	}
}

func TestValidatorRefusesWithTheComposedSentence(t *testing.T) {
	build := func(use string, p Positional, flags ...string) *cobra.Command {
		root := &cobra.Command{Use: "aggrega"}
		cmd := &cobra.Command{Use: use, Run: func(*cobra.Command, []string) {}}
		for _, f := range flags {
			cmd.Flags().Bool(f, false, "")
		}
		Declare(cmd, p, nil)
		root.AddCommand(cmd)
		return cmd
	}
	one := func(n string, opt bool) Arg { return Arg{Name: n, Optional: opt} }
	cases := []struct {
		name string
		cmd  *cobra.Command
		set  []string
		args []string
		want string
	}{
		{"none", build("evict", Positional{Forms: []Form{{}}}), nil, []string{"x"},
			"aggrega evict takes no positional argument, and received 1"},
		{"none with a flag", build("inspect", Positional{Forms: []Form{
			{Args: []Arg{one("identifier", false)}}, {When: []string{"plugin"}}}}, "plugin"), []string{"plugin"}, []string{"x"},
			"aggrega inspect takes no positional argument with --plugin, and received 1"},
		{"exactly one", build("pin", Positional{Forms: []Form{{Args: []Arg{one("entity-path", false)}}}}), nil, nil,
			"aggrega pin takes one positional argument (<entity-path>), and received 0"},
		{"exactly two", build("add", Positional{Forms: []Form{{Args: []Arg{one("type", false), one("query", false)}}}}), nil, []string{"a"},
			"aggrega add takes 2 positional arguments (<type> <query>), and received 1"},
		{"at most one", build("lint", Positional{Forms: []Form{{Args: []Arg{one("entity-path", true)}}}}), nil, []string{"a", "b"},
			"aggrega lint takes at most one positional argument ([entity-path]), and received 2"},
		{"at most three", build("many", Positional{Forms: []Form{{Args: []Arg{one("a", true), one("b", true), one("c", true)}}}}), nil, []string{"1", "2", "3", "4"},
			"aggrega many takes at most 3 positional arguments ([a] [b] [c]), and received 4"},
		{"at least one", build("sign", Positional{Forms: []Form{{Args: []Arg{{Name: "reference", Repeated: true}}}}}), nil, nil,
			"aggrega sign takes at least one positional argument (<reference>...), and received 0"},
		{"at least two", build("join", Positional{Forms: []Form{{Args: []Arg{one("a", false), {Name: "b", Repeated: true}}}}}), nil, []string{"1"},
			"aggrega join takes at least 2 positional arguments (<a> <b>...), and received 1"},
		{"a range", build("draft", draftForms, "example", "list"), nil, nil,
			"aggrega draft takes 1 to 2 positional arguments (<kind> [name]), and received 0"},
		{"a range under a flag", build("draft", draftForms, "example", "list"), []string{"example"}, []string{"a", "b", "c"},
			"aggrega draft takes 1 to 2 positional arguments (<name> [dir]) with --example, and received 3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, f := range c.set {
				_ = c.cmd.Flags().Set(f, "true")
			}
			err := c.cmd.Args(c.cmd, c.args)
			if err == nil {
				t.Fatal("no refusal")
			}
			if err.Error() != c.want {
				t.Fatalf("refusal = %q\nwant      %q", err.Error(), c.want)
			}
		})
	}
}

func TestValidatorRunsTheCommandsOwnCheckFirst(t *testing.T) {
	var order []string
	sentinel := &struct{ error }{}
	check := func(*cobra.Command, []string) error {
		order = append(order, "check")
		return sentinel
	}
	cmd := &cobra.Command{Use: "x"}
	Declare(cmd, Positional{Forms: []Form{{}}}, check)
	// Four arguments breach the count too; the check's error is the one returned.
	if err := cmd.Args(cmd, []string{"a", "b", "c", "d"}); err != error(sentinel) {
		t.Fatalf("got %v, want the check's own error", err)
	}
	if len(order) != 1 {
		t.Fatalf("check ran %d times", len(order))
	}
	// A passing check leaves the count to the declaration.
	pass := func(*cobra.Command, []string) error { return nil }
	cmd2 := &cobra.Command{Use: "y"}
	Declare(cmd2, Positional{Forms: []Form{{}}}, pass)
	if err := cmd2.Args(cmd2, []string{"a"}); err == nil {
		t.Fatal("count not enforced after a passing check")
	}
}

func TestDeclareRefusesAMalformedDeclaration(t *testing.T) {
	cases := []struct {
		name  string
		flags []string
		p     Positional
	}{
		{"no forms", nil, Positional{}},
		{"default form with When", []string{"x"}, Positional{Forms: []Form{{When: []string{"x"}}}}},
		{"repeated argument not last", nil, Positional{Forms: []Form{{Args: []Arg{{Name: "a", Repeated: true}, {Name: "b"}}}}}},
		{"required after optional", nil, Positional{Forms: []Form{{Args: []Arg{{Name: "a", Optional: true}, {Name: "b"}}}}}},
		{"undefined When flag", nil, Positional{Forms: []Form{{}, {When: []string{"missing"}}}}},
		{"empty argument name", nil, Positional{Forms: []Form{{Args: []Arg{{}}}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "x"}
			for _, f := range c.flags {
				cmd.Flags().Bool(f, false, "")
			}
			panicked := func() (p bool) {
				defer func() { p = recover() != nil }()
				Declare(cmd, c.p, nil)
				return false
			}()
			if !panicked {
				t.Fatal("Declare accepted a malformed declaration")
			}
		})
	}
}

func TestDeclarationTravelsWithTheCommand(t *testing.T) {
	cmd := draftCommand(t, nil)
	if cmd.Use != "draft <kind> [name] | --example <name> [dir] | --example --list" {
		t.Fatalf("Use = %q", cmd.Use)
	}
	got, ok := Of(cmd)
	want := draftForms
	want.Selectors = []Flag{{Name: "example"}, {Name: "list"}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("Of = %+v, %v; want the declared value with its recorded selectors", got, ok)
	}
	first := cmd.Annotations[Annotation]
	again := draftCommand(t, nil)
	if first == "" || first != again.Annotations[Annotation] {
		t.Fatalf("annotation is empty or not deterministic: %q", first)
	}

	none := &cobra.Command{Use: "evict"}
	Declare(none, Positional{Forms: []Form{{}}}, nil)
	if none.Use != "evict" {
		t.Fatalf("an argument-free command's Use = %q", none.Use)
	}
	if _, ok := Of(&cobra.Command{Use: "plain"}); ok {
		t.Fatal("an undeclared command reports a declaration")
	}
}

func TestOfRefusesAnAnnotationDeclareDidNotWrite(t *testing.T) {
	cases := []struct{ name, raw string }{
		{"bad JSON", "{not json"},
		{"no forms", `{"Forms":[]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "x", Annotations: map[string]string{Annotation: c.raw}}
			panicked := func() (p bool) {
				defer func() { p = recover() != nil }()
				Of(cmd)
				return false
			}()
			if !panicked {
				t.Fatal("Of read an annotation Declare did not write")
			}
		})
	}
}

// TestCountRefusalIsTyped recognizes a refusal through errors.As and reads the
// selected form and the count from it, without matching text.
func TestCountRefusalIsTyped(t *testing.T) {
	cmd := draftCommand(t, nil)
	_ = cmd.Flags().Set("example", "true")
	args := []string{"a", "b", "c"}
	err := cmd.Args(cmd, args)
	var ce *CountError
	if !errors.As(err, &ce) {
		t.Fatalf("refusal %T is not a *CountError", err)
	}
	// The expected form is the declared literal the --example flag selects,
	// not the result of the selector under test.
	wantForm := draftForms.Forms[1]
	if ce.Got != len(args) || ce.Path != cmd.CommandPath() || !reflect.DeepEqual(ce.Form, wantForm) {
		t.Fatalf("CountError Path=%q Got=%d Form=%+v; want the selected form %+v", ce.Path, ce.Got, ce.Form, wantForm)
	}
}

// TestBooleanFlagSelectsItsFormOnlyWhenTrue holds that a boolean flag given as
// false leaves the default form in force, and given as true selects its own.
func TestBooleanFlagSelectsItsFormOnlyWhenTrue(t *testing.T) {
	// Each row's form is the declared literal the flags select, not the
	// result of the selector under test.
	rows := []struct {
		name  string
		set   map[string]string
		args  int
		allow bool
		form  Form // the declared form a refusal must report
	}{
		{"example=false keeps the default form: one argument accepted", map[string]string{"example": "false"}, 1, true, draftForms.Forms[0]},
		{"example=false keeps the default form: three arguments refused", map[string]string{"example": "false"}, 3, false, draftForms.Forms[0]},
		{"example=true selects the example form: three arguments refused", map[string]string{"example": "true"}, 3, false, draftForms.Forms[1]},
		{"example=true selects the example form: one argument accepted", map[string]string{"example": "true"}, 1, true, draftForms.Forms[1]},
		{"example=true list=false keeps the example form: one argument accepted", map[string]string{"example": "true", "list": "false"}, 1, true, draftForms.Forms[1]},
		{"example=true list=true selects the list form: one argument refused", map[string]string{"example": "true", "list": "true"}, 1, false, draftForms.Forms[2]},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			cmd := draftCommand(t, nil)
			for _, f := range []string{"example", "list"} {
				if v, ok := r.set[f]; ok {
					if err := cmd.Flags().Set(f, v); err != nil {
						t.Fatal(err)
					}
				}
			}
			err := cmd.Args(cmd, make([]string, r.args))
			if r.allow {
				if err != nil {
					t.Fatalf("%d arguments refused: %v", r.args, err)
				}
				return
			}
			var ce *CountError
			if !errors.As(err, &ce) {
				t.Fatalf("%d arguments: refusal %v is not a *CountError", r.args, err)
			}
			if ce.Got != r.args || !reflect.DeepEqual(ce.Form, r.form) {
				t.Fatalf("CountError Got=%d Form=%+v; want Got=%d Form=%+v", ce.Got, ce.Form, r.args, r.form)
			}
		})
	}
}

// usageFixture is a command with a required string flag, a string selector, a
// boolean selector and two forms, each flag helped by a value word where it
// takes a value.
func usageFixture() (*cobra.Command, Positional) {
	cmd := &cobra.Command{Use: "run"}
	cmd.Flags().String("release", "", "the Release `file`")
	cmd.Flags().String("from", "", "a batch `<file>`")
	cmd.Flags().Bool("list", false, "list")
	cmd.Flags().String("other", "", "an optional flag with no value word")
	_ = cmd.MarkFlagRequired("release")
	return cmd, Positional{Forms: []Form{
		{Args: []Arg{{Name: "reference"}}},
		{When: []string{"from"}},
		{When: []string{"list"}},
	}}
}

func TestUsageNamesRequiredFlagsAndSelectorValues(t *testing.T) {
	cmd, p := usageFixture()
	Declare(cmd, p, nil)
	const want = "run --release <file> <reference> | --release <file> --from <file> | --release <file> --list"
	if cmd.Use != want {
		t.Fatalf("Use = %q, want %q", cmd.Use, want)
	}
	got, ok := Of(cmd)
	if !ok {
		t.Fatal("no declaration recorded")
	}
	if wantReq := []Flag{{Name: "release", Value: "file"}}; !reflect.DeepEqual(got.Required, wantReq) {
		t.Fatalf("Required = %+v, want %+v", got.Required, wantReq)
	}
	if wantSel := []Flag{{Name: "from", Value: "file"}, {Name: "list"}}; !reflect.DeepEqual(got.Selectors, wantSel) {
		t.Fatalf("Selectors = %+v, want %+v", got.Selectors, wantSel)
	}
	if got.Usage() != want[len("run "):] {
		t.Fatalf("Usage() after Of = %q", got.Usage())
	}
}

func TestDeclareRefusesAUsageFlagWithNoValueWord(t *testing.T) {
	cases := []struct {
		name string
		make func() (*cobra.Command, Positional)
	}{
		{"required string flag", func() (*cobra.Command, Positional) {
			cmd := &cobra.Command{Use: "x"}
			cmd.Flags().String("release", "", "the Release file")
			_ = cmd.MarkFlagRequired("release")
			return cmd, Positional{Forms: []Form{{}}}
		}},
		{"selecting string flag", func() (*cobra.Command, Positional) {
			cmd := &cobra.Command{Use: "x"}
			cmd.Flags().String("from", "", "a batch file")
			return cmd, Positional{Forms: []Form{{}, {When: []string{"from"}}}}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd, p := c.make()
			panicked := func() (r bool) {
				defer func() { r = recover() != nil }()
				Declare(cmd, p, nil)
				return false
			}()
			if !panicked {
				t.Fatal("Declare accepted a flag the usage line cannot give a value word")
			}
		})
	}
	// A string flag no form selects and the command does not require needs no word.
	cmd := &cobra.Command{Use: "x"}
	cmd.Flags().String("other", "", "free text")
	Declare(cmd, Positional{Forms: []Form{{}}}, nil)
}
