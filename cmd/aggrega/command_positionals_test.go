// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/aggrega-ai/aggrega-cli/internal/cliargs"
)

// walkCommands visits every command below root, root included.
func walkCommands(root *cobra.Command, visit func(*cobra.Command)) {
	visit(root)
	for _, c := range root.Commands() {
		walkCommands(c, visit)
	}
}

// builtinCobraCommands are the commands cobra adds to a tree itself; they
// carry no declaration because the command tree does not write them.
var builtinCobraCommands = map[string]bool{"help": true, "completion": true}

// declarableCommands returns the command paths (without the root name) of
// every runnable command that reads its own positional arguments: the commands
// that forward their arguments (flag parsing disabled) and cobra's own help
// and completion commands are left out.
func declarableCommands(t *testing.T) []string {
	t.Helper()
	root := newRootCmd()
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	var paths []string
	walkCommands(root, func(c *cobra.Command) {
		if c == root || !c.Runnable() || c.DisableFlagParsing {
			return
		}
		for p := c; p != root; p = p.Parent() {
			if builtinCobraCommands[p.Name()] && p.Parent() == root {
				return
			}
		}
		paths = append(paths, strings.TrimPrefix(c.CommandPath(), root.Name()+" "))
	})
	return paths
}

func TestEveryRunnableCommandDeclaresItsPositionalArguments(t *testing.T) {
	paths := declarableCommands(t)
	if len(paths) == 0 {
		t.Fatal("the command tree has no runnable command to check")
	}
	for _, path := range paths {
		cmd, _, err := newRootCmd().Find(strings.Fields(path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if _, ok := cliargs.Of(cmd); !ok {
			t.Errorf("%s is runnable and declares no positional arguments", path)
		}
	}
}

// setForm sets the flags that select a form on a fresh command.
func setForm(t *testing.T, cmd *cobra.Command, f cliargs.Form) {
	t.Helper()
	for _, w := range f.When {
		fl := cmd.Flags().Lookup(w)
		if fl == nil {
			t.Fatalf("%s has no flag --%s", cmd.CommandPath(), w)
		}
		v := "x"
		if fl.Value.Type() == "bool" {
			v = "true"
		}
		if err := cmd.Flags().Set(w, v); err != nil {
			t.Fatalf("%s --%s: %v", cmd.CommandPath(), w, err)
		}
	}
}

// TestEachDeclarationRecordsTheFlagsItsCommandRequires holds that the flags a
// declaration records as required are exactly the local flags carrying cobra's
// required mark on the finished command, so a mark set after Declare is caught.
func TestEachDeclarationRecordsTheFlagsItsCommandRequires(t *testing.T) {
	marked := 0
	for _, path := range declarableCommands(t) {
		cmd, _, err := newRootCmd().Find(strings.Fields(path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		declared, ok := cliargs.Of(cmd)
		if !ok {
			continue // reported by the census test
		}
		var want []string
		cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if m := f.Annotations[cobra.BashCompOneRequiredFlag]; len(m) == 1 && m[0] == "true" {
				want = append(want, f.Name)
			}
		})
		var got []string
		for _, f := range declared.Required {
			got = append(got, f.Name)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the declaration records required flags %v, the command marks %v", path, got, want)
		}
		marked += len(want)
	}
	if marked == 0 {
		t.Fatal("no command marks a required flag, so the census checked nothing")
	}
}

func TestEachCommandsValidatorIsItsDeclaration(t *testing.T) {
	for _, path := range declarableCommands(t) {
		probe, _, err := newRootCmd().Find(strings.Fields(path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		declared, ok := cliargs.Of(probe)
		if !ok {
			continue // reported by the census test
		}
		if want := probe.Name() + " " + declared.Usage(); declared.Usage() != "" && probe.Use != want {
			t.Errorf("%s: Use = %q, want the name followed by the declaration's usage %q", path, probe.Use, want)
		}
		for i, form := range declared.Forms {
			min, max := form.Bounds()
			top := max + 1
			if max < 0 {
				top = 3
			}
			for n := 0; n <= top; n++ {
				cmd, _, _ := newRootCmd().Find(strings.Fields(path))
				setForm(t, cmd, form)
				err := cmd.Args(cmd, make([]string, n))
				accepted := n >= min && (max < 0 || n <= max)
				if accepted {
					if err != nil {
						t.Errorf("%s form %d with %d arguments: refused (%v), want accepted", path, i, n, err)
					}
					continue
				}
				var ce *cliargs.CountError
				if !errors.As(err, &ce) {
					t.Errorf("%s form %d with %d arguments: err = %v, want a count refusal", path, i, n, err)
					continue
				}
				if ce.Got != n || ce.Path != cmd.CommandPath() || !reflect.DeepEqual(ce.Form, form) {
					t.Errorf("%s form %d with %d arguments: refusal Got=%d Path=%q Form=%+v, want the declared form %+v",
						path, i, n, ce.Got, ce.Path, ce.Form, form)
				}
			}
		}
	}
}

// TestABooleanWhenFlagGivenFalseLeavesTheDefaultForm sets each boolean flag
// that selects a form to false and holds that the counts then follow the
// default form's declared bounds.
func TestABooleanWhenFlagGivenFalseLeavesTheDefaultForm(t *testing.T) {
	checked := 0
	for _, path := range declarableCommands(t) {
		probe, _, err := newRootCmd().Find(strings.Fields(path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		declared, ok := cliargs.Of(probe)
		if !ok {
			continue
		}
		def := declared.Forms[0]
		min, max := def.Bounds()
		top := max + 1
		if max < 0 {
			top = 3
		}
		for i, form := range declared.Forms[1:] {
			allBool := len(form.When) > 0
			for _, w := range form.When {
				if fl := probe.Flags().Lookup(w); fl == nil || fl.Value.Type() != "bool" {
					allBool = false
				}
			}
			if !allBool {
				continue
			}
			checked++
			for n := 0; n <= top; n++ {
				cmd, _, _ := newRootCmd().Find(strings.Fields(path))
				for _, w := range form.When {
					if err := cmd.Flags().Set(w, "false"); err != nil {
						t.Fatalf("%s --%s=false: %v", path, w, err)
					}
				}
				err := cmd.Args(cmd, make([]string, n))
				accepted := n >= min && (max < 0 || n <= max)
				if accepted {
					if err != nil {
						t.Errorf("%s form %d flags set false, %d arguments: refused (%v), want the default form's bounds %d..%d",
							path, i+1, n, err, min, max)
					}
					continue
				}
				var ce *cliargs.CountError
				if !errors.As(err, &ce) {
					t.Errorf("%s form %d flags set false, %d arguments: err = %v, want a count refusal", path, i+1, n, err)
					continue
				}
				if ce.Got != n || ce.Path != cmd.CommandPath() || !reflect.DeepEqual(ce.Form, def) {
					t.Errorf("%s form %d flags set false, %d arguments: refusal Got=%d Path=%q Form=%+v, want the default form %+v",
						path, i+1, n, ce.Got, ce.Path, ce.Form, def)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no form selected by boolean flags was checked")
	}
}
