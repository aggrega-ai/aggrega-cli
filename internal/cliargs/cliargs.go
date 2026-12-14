// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package cliargs holds a command's positional arguments as one declaration.
//
// A command declares the forms it accepts: the positional arguments of each
// form and the flags that select it. Declare builds the command's argument
// validator and its usage line from that declaration and records the
// declaration on the command, so the validator, the usage line and any
// projection of the command tree read the same value.
package cliargs

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Annotation is the cobra annotation key under which Declare records a
// command's declaration as canonical JSON.
const Annotation = "aggrega.ai/positional"

// Arg is one positional argument a form takes, named as the usage line shows it.
type Arg struct {
	Name     string
	Optional bool
	Repeated bool // only the last Arg of a form may repeat
}

// Form is one way of calling a command: the flags whose presence selects it
// (none for the default form) and the positional arguments it takes.
type Form struct {
	When []string
	Args []Arg
}

// Flag is a flag a usage line names: its long name and the value word its
// help gives it, empty for a boolean.
type Flag struct {
	Name  string
	Value string
}

// Positional is a command's declared positional contract; Forms[0] is the
// default form.
//
// Required and Selectors are written by Declare from the command's own flags
// and are ignored in what a caller passes in: Required holds each local flag
// carrying cobra's required mark, in flag order, and Selectors each flag some
// form's When names, in the order the forms first name them.
type Positional struct {
	Forms     []Form
	Required  []Flag `json:",omitempty"`
	Selectors []Flag `json:",omitempty"`
}

// Bounds returns the fewest and the most positional arguments the form
// accepts. max is -1 when the last Arg repeats.
func (f Form) Bounds() (min, max int) {
	for _, a := range f.Args {
		if !a.Optional {
			min++
		}
		if a.Repeated {
			return min, -1
		}
		max++
	}
	return min, max
}

// usage renders the form's arguments, without its When flags.
func (f Form) usage() string {
	parts := make([]string, 0, len(f.Args))
	for _, a := range f.Args {
		parts = append(parts, a.render())
	}
	return strings.Join(parts, " ")
}

func (a Arg) render() string {
	switch {
	case a.Repeated && a.Optional:
		return "[<" + a.Name + ">...]"
	case a.Repeated:
		return "<" + a.Name + ">..."
	case a.Optional:
		return "[" + a.Name + "]"
	}
	return "<" + a.Name + ">"
}

// render writes the flag as the usage line shows it: --name, then <value> when
// the flag takes one.
func (f Flag) render() string {
	if f.Value == "" {
		return "--" + f.Name
	}
	return "--" + f.Name + " <" + f.Value + ">"
}

// render writes the form: the flags its command requires, the flags that select
// it with their values, then its arguments. selectors supplies each flag's
// value word; a flag it does not list renders by name alone.
func (f Form) render(required, selectors []Flag) string {
	parts := make([]string, 0, len(required)+len(f.When)+1)
	for _, r := range required {
		parts = append(parts, r.render())
	}
	for _, w := range f.When {
		sel := Flag{Name: w}
		for _, s := range selectors {
			if s.Name == w {
				sel = s
				break
			}
		}
		parts = append(parts, sel.render())
	}
	if u := f.usage(); u != "" {
		parts = append(parts, u)
	}
	return strings.Join(parts, " ")
}

// Usage returns the usage line's text after the command name: each form
// rendered in declaration order, joined by " | ". A form reads the flags the
// command requires, then the flags that select it with their values, then its
// arguments.
func (p Positional) Usage() string {
	var forms []string
	for _, f := range p.Forms {
		if r := f.render(p.Required, p.Selectors); r != "" {
			forms = append(forms, r)
		}
	}
	return strings.Join(forms, " | ")
}

// Select returns the form with the most When flags all set, the earliest
// declared among equals, and the default form when no other form's flags are
// all set.
func (p Positional) Select(changed func(flag string) bool) Form {
	best := p.Forms[0]
	bestN := 0
	for _, f := range p.Forms[1:] {
		all := len(f.When) > 0
		for _, w := range f.When {
			if !changed(w) {
				all = false
				break
			}
		}
		if all && len(f.When) > bestN {
			best, bestN = f, len(f.When)
		}
	}
	return best
}

// Declare gives cmd its positional contract. It sets cmd.Args to a validator
// that runs check first, when non-nil, and then refuses an argument count
// outside the selected form's bounds; it sets cmd.Use to the command's name
// followed by p's usage text; and it records p on the command under Annotation,
// together with the flags the command requires and the flags its forms select by.
// The usage text reads the required mark cobra enforces, so a command marks its
// required flags before it calls Declare.
//
// A When flag selects a form when the invocation sets it; a boolean When flag
// selects only when it is set to true.
//
// Declare panics when p is malformed, since that is a defect in the command
// tree: no forms, a default form with When flags, a repeated Arg that is not
// last, a required Arg after an optional one, an unnamed Arg, or a When flag
// the command does not define; and when a required or selecting flag that takes
// a value has no backquoted word in its help, which is the value word the usage
// line shows. Call it after the command's flags are declared.
func Declare(cmd *cobra.Command, p Positional, check cobra.PositionalArgs) {
	validate(cmd, p)
	p = withUsageFlags(cmd, p)
	name := cmd.Name()
	if u := p.Usage(); u != "" {
		cmd.Use = name + " " + u
	} else {
		cmd.Use = name
	}
	cmd.Args = func(c *cobra.Command, args []string) error {
		if check != nil {
			if err := check(c, args); err != nil {
				return err
			}
		}
		f := p.Select(func(flag string) bool { return flagSelects(c, flag) })
		min, max := f.Bounds()
		if len(args) >= min && (max < 0 || len(args) <= max) {
			return nil
		}
		return &CountError{Path: c.CommandPath(), Form: f, Got: len(args)}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		panic(fmt.Sprintf("positional declaration of %q cannot be recorded: %v", cmd.Name(), err))
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[Annotation] = string(raw)
}

// Of returns the declaration Declare recorded on cmd, and false when cmd has
// none. It panics on an annotation that Declare did not write, since only
// Declare records one.
func Of(cmd *cobra.Command) (Positional, bool) {
	raw, ok := cmd.Annotations[Annotation]
	if !ok {
		return Positional{}, false
	}
	var p Positional
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		panic(fmt.Sprintf("positional annotation of %q cannot be read: %v", cmd.Name(), err))
	}
	if len(p.Forms) == 0 {
		panic(fmt.Sprintf("positional annotation of %q declares no forms", cmd.Name()))
	}
	return p, true
}

// flagSelects reports whether flag selects a form on cmd: a boolean flag
// selects only when it is set to true, so an explicit false leaves the default
// form in force; any other flag selects when it is set.
func flagSelects(cmd *cobra.Command, flag string) bool {
	f := cmd.Flags().Lookup(flag)
	if f == nil || !f.Changed {
		return false
	}
	if f.Value.Type() == "bool" {
		return f.Value.String() == "true"
	}
	return true
}

// withUsageFlags returns p with Required and Selectors rewritten from cmd's
// flags: Required from the local flags carrying cobra's required mark, in flag
// order, Selectors from the When flags of the forms, each named once.
func withUsageFlags(cmd *cobra.Command, p Positional) Positional {
	p.Required, p.Selectors = nil, nil
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if marks := f.Annotations[cobra.BashCompOneRequiredFlag]; len(marks) == 1 && marks[0] == "true" {
			p.Required = append(p.Required, usageFlag(cmd, f))
		}
	})
	seen := map[string]bool{}
	for _, f := range p.Forms {
		for _, w := range f.When {
			if !seen[w] {
				seen[w] = true
				p.Selectors = append(p.Selectors, usageFlag(cmd, cmd.Flags().Lookup(w)))
			}
		}
	}
	return p
}

// usageFlag reads the flag as a usage line shows it. The value word is the one
// pflag takes from a backquoted word in the help, with one pair of angle
// brackets stripped; a boolean has none. It panics on a flag that takes a value
// and whose help has no backquoted word, since the line would otherwise show
// the flag's Go type.
func usageFlag(cmd *cobra.Command, f *pflag.Flag) Flag {
	if f.Value.Type() == "bool" {
		return Flag{Name: f.Name}
	}
	if strings.Count(f.Usage, "`") < 2 {
		panic(fmt.Sprintf("flag --%s of %q is required or selects a form and takes a value, "+
			"so its help names the value in backquotes", f.Name, cmd.Name()))
	}
	word, _ := pflag.UnquoteUsage(f)
	word = strings.TrimSuffix(strings.TrimPrefix(word, "<"), ">")
	return Flag{Name: f.Name, Value: word}
}

func validate(cmd *cobra.Command, p Positional) {
	bad := func(format string, a ...any) {
		panic(fmt.Sprintf("positional declaration of %q: "+format, append([]any{cmd.Name()}, a...)...))
	}
	if len(p.Forms) == 0 {
		bad("no forms")
	}
	if len(p.Forms[0].When) > 0 {
		bad("the default form carries When flags")
	}
	for _, f := range p.Forms {
		for _, w := range f.When {
			if cmd.Flags().Lookup(w) == nil {
				bad("When flag %q is not defined", w)
			}
		}
		sawOptional := false
		for i, a := range f.Args {
			if a.Name == "" {
				bad("an argument has no name")
			}
			if a.Repeated && i != len(f.Args)-1 {
				bad("repeated argument %q is not last", a.Name)
			}
			if a.Optional {
				sawOptional = true
			} else if sawOptional {
				bad("required argument %q follows an optional one", a.Name)
			}
		}
	}
}

// CountError is the refusal a command's validator returns when the number of
// positional arguments is outside the selected form's bounds.
type CountError struct {
	// Path is the command's full invocation path.
	Path string
	// Form is the form the command's flags selected.
	Form Form
	// Got is the number of positional arguments received.
	Got int
}

// Error composes the refusal: the command path, what the selected form takes,
// the form's usage and selecting flags, and the count received.
func (e *CountError) Error() string {
	min, max := e.Form.Bounds()
	var phrase string
	switch {
	case max == min:
		phrase = count(min)
	case max < 0:
		phrase = "at least " + count(min)
	case min == 0:
		phrase = "at most " + count(max)
	default:
		phrase = fmt.Sprintf("%d to %d positional arguments", min, max)
	}
	s := e.Path + " takes " + phrase
	if u := e.Form.usage(); u != "" {
		s += " (" + u + ")"
	}
	if len(e.Form.When) > 0 {
		flags := make([]string, len(e.Form.When))
		for i, w := range e.Form.When {
			flags[i] = "--" + w
		}
		s += " with " + strings.Join(flags, " ")
	}
	return fmt.Sprintf("%s, and received %d", s, e.Got)
}

// count phrases n positional arguments, reading "one" and "no" in words.
func count(n int) string {
	switch n {
	case 0:
		return "no positional argument"
	case 1:
		return "one positional argument"
	}
	return fmt.Sprintf("%d positional arguments", n)
}
