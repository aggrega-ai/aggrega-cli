// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasmengine

import (
	"strings"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// ErrGuestReportedRenderError is the halt a provider guest's own report raises:
// rendering a node, or assembling a dispatch group's output into one artifact,
// the guest returned one or more diagnostics at halt severity. The guest decides
// what it objects to and how it says so; the halt names where the guest was
// rendering — the node and the provider, or the boundary being assembled — and
// carries every halt-severity message the guest returned, in the guest's order.
// Warning- and info-severity diagnostics from the same reply do not raise it:
// they reach the build's warnings. Match with
// errors.Is(err, ErrGuestReportedRenderError()).
func ErrGuestReportedRenderError() error { return errGuestReportedRenderError }

var errGuestReportedRenderError = cerrors.Register("guest-reported-render-error", cerrors.Meta{
	ShortCode: "E0388",
	Message:   "provider guest reported a render error",
	RulePlace: cerrors.RuleEvaluatedElsewhere("The provider guest evaluates its own rules over what it is handed, " +
		"inside its own module, and returns its diagnostics with the files it rendered or assembled; this package " +
		"raises the condition on a halt-severity one. The rule runs where no view of a compilation reaches, so " +
		"there is no view for the rule dispatch to invoke a rule over."),
})

// guestReportedRenderError raises [ErrGuestReportedRenderError] for the
// halt-severity messages a guest returned. where carries the coordinates of the
// crossing in reading order, and location the position the diagnostic is
// attributed to, which is empty where the crossing is not about one node.
//
// The guest's messages follow the composed head rather than joining its
// parenthesised values, because they are the guest's findings rather than
// coordinates of the occurrence: each is free text that may carry commas of its
// own, and a reader takes them in as the list they are.
func guestReportedRenderError(location cerrors.SourceLocation, where, messages []string) error {
	head := cerrors.ComposeMessage(ErrGuestReportedRenderError(), where, "")
	return cerrors.Raise(errGuestReportedRenderError, cerrors.CatalogError, location,
		head+": "+strings.Join(messages, "; "), nil)
}
