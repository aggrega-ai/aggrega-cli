// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compilerops

import (
	"strings"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// FailureText is the text a surface other than the terminal answers a failed
// run with: the failure with every cause beneath it, and, where the failure leads
// with a join of several failures, the group's own text followed by each of those
// failures as the terminal prints it, one to a line.
//
// A failure's own Error text names the outermost frame, or for a group of
// findings its header and a count, so a surface that answered with it alone
// would say that something failed and drop what to change. A single chain is read
// through [cerrors.CauseChain] and the findings through the reading the terminal
// and [PreviewResult.RenderRefusal] share ([LeadingFrame]), so every surface
// that composes a failure's text composes it from one place. A finding that adds
// nothing the lines above it do not already say, and a bare condition identity
// standing among the findings, is left out.
//
// It returns the empty string for a nil error.
func FailureText(err error) string {
	if err == nil {
		return ""
	}
	if _, kind := LeadingFrame(err); kind != FrameMulti {
		return cerrors.CauseChain(err)
	}
	// A failure leading with a join states the group's own text, which holds
	// its header and count, and each finding beneath it on a line of its own;
	// the one-line chain would run every finding into the header.
	lines := []string{err.Error()}
	for _, failure := range leadingFailures(err) {
		if _, bare := failure.(cerrors.Identity); bare {
			continue
		}
		line := cerrors.CauseChain(failure)
		if line == "" {
			continue
		}
		stated := false
		for _, prior := range lines {
			if strings.Contains(prior, line) {
				stated = true
				break
			}
		}
		if !stated {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// failureAnswer is a failure whose text is its [FailureText] while the chain
// beneath it stays reachable, so a surface that reads a condition off the chain
// (errors.Is, errors.As) reads the same condition it would from the original.
type failureAnswer struct {
	err  error
	text string
}

func (f *failureAnswer) Error() string { return f.text }
func (f *failureAnswer) Unwrap() error { return f.err }

// FailureAnswer returns err as a failure whose Error text is [FailureText] of
// it, for a surface that composes its answer from an error's Error text. Its
// chain is err's, so identification of the condition is unchanged. A nil error
// returns nil.
func FailureAnswer(err error) error {
	if err == nil {
		return nil
	}
	return &failureAnswer{err: err, text: FailureText(err)}
}
