// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

// verbatimGuardedFiles are the files of the lifted operations whose error
// envelopes present the compiler's own error text, plus the dispatcher that
// holds the shared helpers. The guard reads exactly these, and so its coverage
// is bounded by this set and by what a syntax tree shows: other files of the
// package compose or prefix their messages (build.go and closure_resolve.go
// among them) and are not read, and a message built in a string variable before
// it reaches an envelope is not seen, because only the expression at the
// envelope is read. The sibling guard in refusal_identity_guard_test.go walks
// every production file for the identity of an answer; this one does not walk
// for wording.
var verbatimGuardedFiles = []string{
	"publish.go",
	"dependencies.go",
	"cache_maintenance.go",
	"registry_inventory.go",
	"registry_configure.go",
	"plugin_configure.go",
	"config_configure.go",
	"logout.go",
	"dispatch.go",
}

// verbatimLeadIns are the deliberate prefixes a message may place before an
// error's own text, each with the reason it is allowed. A prefix names the
// context of the refusal and leaves the error text itself untouched.
var verbatimLeadIns = map[string]string{
	"invalid params: ":               "names a request whose parameters did not decode; the decoder's text follows whole",
	"cache evict: invalid maxSize: ": "names the operation and the parameter whose value did not parse; the parser's text follows whole",
	"marshal result: ":               "names the step that failed; the encoder's text follows whole",
}

// verbatimComposers are the named functions a message may be built by at its
// call site, each with the reason its output is the error's own text. A call to
// one passes where the same expression written inline would not.
var verbatimComposers = map[string]string{
	"FailureText": "the failure with every cause beneath it and each finding of a group in the terminal's own text, composed once in compilerops",
}

// verbatimHelpers are the functions that build a message from a caller-supplied
// lead-in followed by an error's own text, keyed by file. Each takes the lead
// from its caller, so the sites that call it are held to the named lead-ins
// by the lead each passes (checked against verbatimLeadIns, an empty lead
// included), and the helper itself leaves the error text untouched.
var verbatimHelpers = map[string]string{
	"dispatch.go": "writeRefusal",
}

// isBareErrorText reports whether e is exactly `<ident>.Error()`.
func isBareErrorText(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Error" {
		return false
	}
	_, ok = sel.X.(*ast.Ident)
	return ok
}

// carriesErrorTextVerbatim reports whether a message expression is acceptable:
// it reads no error value, or it is the error's own text, or a lead-in from
// verbatimLeadIns followed by the error's own text.
func carriesErrorTextVerbatim(e ast.Expr) bool {
	if !rendersFailure(e) || isBareErrorText(e) {
		return true
	}
	if call, ok := e.(*ast.CallExpr); ok {
		if _, listed := verbatimComposers[calledName(call)]; listed {
			return true
		}
	}
	bin, ok := e.(*ast.BinaryExpr)
	if !ok || bin.Op != token.ADD {
		return false
	}
	lit, ok := bin.X.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	lead, err := strconv.Unquote(lit.Value)
	if err != nil {
		return false
	}
	_, allowed := verbatimLeadIns[lead]
	return allowed && isBareErrorText(bin.Y)
}

// leadIsAllowed reports whether the lead a writeRefusal call passes is empty or
// a string literal named in verbatimLeadIns.
func leadIsAllowed(e ast.Expr) bool {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	lead, err := strconv.Unquote(lit.Value)
	if err != nil {
		return false
	}
	_, allowed := verbatimLeadIns[lead]
	return lead == "" || allowed
}

// envelopeMessageViolations parses src and reports, by position, each message
// that reaches an error envelope by one of the two routes and rewords an error
// value instead of passing its text through: the Message field of a
// jsonRPCError literal, and the message argument of a writeError call.
func envelopeMessageViolations(t *testing.T, name, src string) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatalf("parsing %s: %v", name, err)
	}
	var out []string
	inHelper := false
	check := func(e ast.Expr, route string) {
		if !inHelper && !carriesErrorTextVerbatim(e) {
			out = append(out, fmt.Sprintf("%s: the %s message rewords an error value instead of passing its Error() text through",
				fset.Position(e.Pos()), route))
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncDecl:
			inHelper = verbatimHelpers[name] == v.Name.Name
		case *ast.CompositeLit:
			if id, ok := v.Type.(*ast.Ident); ok && id.Name == "jsonRPCError" {
				if message := keyedValue(v, "Message"); message != nil {
					check(message, "jsonRPCError Message")
				}
			}
		case *ast.CallExpr:
			switch {
			case calledName(v) == "writeError" && len(v.Args) == 4:
				check(v.Args[3], "writeError")
			case calledName(v) == "writeRefusal" && len(v.Args) == 5 && !inHelper && !leadIsAllowed(v.Args[3]):
				out = append(out, fmt.Sprintf("%s: the writeRefusal lead is not empty and not one of the named lead-ins",
					fset.Position(v.Args[3].Pos())))
			}
		}
		return true
	})
	return out
}

// TestEnvelopeMessagesCarryTheErrorTextVerbatim holds the daemon's rule that an
// error envelope presents the compiler's error text as it is: a message that
// reads an error value is that value's Error() text, optionally after one of
// the named lead-ins or built by a named composer, and the lead of a writeRefusal
// call is one of the named lead-ins. The checker is proven on a violating and a conforming
// source before it reads the tree.
func TestEnvelopeMessagesCarryTheErrorTextVerbatim(t *testing.T) {
	const fixtureHead = "package p\nfunc f(s *session, err error) {\n"
	const fixtureTail = "\n}\n"
	violating := []string{
		`_ = &jsonRPCError{Message: "failed: " + err.Error()}`,
		`_ = &jsonRPCError{Message: fmt.Sprintf("failed: %v", err)}`,
		`s.writeError(ctx, id, code, "failed: "+err.Error())`,
		`s.writeError(ctx, id, code, strings.ToUpper(err.Error()))`,
		`_ = &jsonRPCError{Message: unlistedComposer(err)}`,
		`_ = s.writeRefusal(ctx, id, code, "x: ", err)`,
	}
	for _, body := range violating {
		if got := envelopeMessageViolations(t, "fixture.go", fixtureHead+body+fixtureTail); len(got) != 1 {
			t.Errorf("the checker reports %d findings for %q, want exactly one", len(got), body)
		}
	}
	conforming := []string{
		`_ = &jsonRPCError{Message: err.Error()}`,
		`_ = &jsonRPCError{Message: "invalid params: " + err.Error()}`,
		`_ = &jsonRPCError{Message: "the daemon holds no resolved workspace"}`,
		`s.writeError(ctx, id, code, err.Error())`,
		`s.writeError(ctx, id, code, "params.node is required")`,
		`_ = &jsonRPCError{Message: compilerops.FailureText(err)}`,
		`_ = s.writeRefusal(ctx, id, code, "invalid params: ", err)`,
		`_ = s.writeRefusal(ctx, id, code, "", err)`,
	}
	for _, body := range conforming {
		if got := envelopeMessageViolations(t, "fixture.go", fixtureHead+body+fixtureTail); len(got) != 0 {
			t.Errorf("the checker reports %v for %q, want none", got, body)
		}
	}

	for _, name := range verbatimGuardedFiles {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		if got := envelopeMessageViolations(t, name, string(src)); len(got) != 0 {
			t.Errorf("%s:\n  %s", name, strings.Join(got, "\n  "))
		}
	}
}
