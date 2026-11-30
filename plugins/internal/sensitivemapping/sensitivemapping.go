// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package sensitivemapping

import (
	"fmt"
	"slices"

	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// Literals collects the inputs a marked mapping binds to a literal.
type Literals struct {
	marked bool
	names  []string
}

// NewLiterals returns the collector for one mapping's bindings. marked is the
// payload's mark on the mapping's output; an unmarked mapping refuses nothing.
func NewLiterals(marked bool) *Literals {
	return &Literals{marked: marked}
}

// Add records the input name when the mapping is marked and literal reports that
// the value bound to it is written into the output as it stands.
func (l *Literals) Add(name string, literal bool) {
	if l.marked && literal {
		l.names = append(l.names, name)
	}
}

// Wording is what a provider writes around the rule's own words in a refusal.
type Wording struct {
	// Provider opens the message, naming the provider that refuses.
	Provider string
	// Location is where the refusal points.
	Location cerrors.SourceLocation
	// Mapping names the mapping, such as `the values mapping of the template
	// sourced for instance "net"`.
	Mapping string
	// Inputs writes the recorded names, sorted and each once, as the provider
	// calls the inputs a mapping binds, such as `parameters "a", "b"`.
	Inputs func(names []string) string
	// Output names what a literal is written into, such as "the template".
	Output string
	// Remedy says what to bind instead.
	Remedy string
}

// Refusal returns nil when no literal was recorded. Otherwise it returns the
// refusal naming every recorded input, raised under the condition that a plugin
// has no representation for a value it was given. The names are sorted, so the
// message does not depend on the order the provider bound them in.
func (l *Literals) Refusal(w Wording) error {
	if len(l.names) == 0 {
		return nil
	}
	names := slices.Clone(l.names)
	slices.Sort(names)
	names = slices.Compact(names)
	return cerrors.Wrap(plugincondition.ErrPluginValueNotRepresentable(), cerrors.TranslationError, w.Location,
		fmt.Sprintf("%s: %s reads a value declared sensitive, so a literal it produces is refused, and %s would write a literal into %s as it stands; %s",
			w.Provider, w.Mapping, w.Inputs(names), w.Output, w.Remedy))
}
