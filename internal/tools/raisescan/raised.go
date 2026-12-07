// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package raisescan

import (
	"go/ast"
	"go/token"
	"strings"
)

// collectRaiseSites records what this file's production code reaches: into
// raised, the handle of every identity it invokes an accessor for; into named,
// every package-local name it mentions, qualified by the package that mentions
// it.
//
// # A raise has two spellings, and only one of them is the accessor
//
// An identity is published by an accessor, and a caller in ANOTHER package can
// reach it no other way — so from outside, invoking the accessor is what every
// raise has in common. Inside the declaring package it is the opposite: the
// constructor a raise goes through takes the registered identity, the accessor
// yields a plain error, and passing the accessor there does not type-check. What
// the raise names is the package-local binding the registration produced, and
// the accessor is not written at the site at all.
//
// So a detector reading invocations alone misses every condition raised
// where it is declared, which is most of them. Both spellings are read: the
// invocation directly, and the mention resolved afterwards by [Reach.Resolve], which
// joins named against the binding each accessor's own declaration returns. The
// binding is never guessed from a lowercase-twin spelling — that rule agrees
// with this tree today, and the day it stops agreeing every raise through the
// renamed binding would go uncounted while the report still read as clean.
//
// The mention side is recorded here and resolved there because a binding is
// package-scoped while the accessor publishing it may be declared in a different
// file of that package. Resolving per file would make the answer depend on the
// order the walk happened to reach the two, which is a result about the
// filesystem rather than about the tree.
//
// 🔴 The syntactic position is deliberately not read, and this is the whole
// design. A raise detector that recognises shapes — a return statement, a
// wrapping call, a value inside a function body — misses the sentinel bound
// into a package-level table that a shared dispatcher later returns, and a
// condition raised that way is as live as any other. Reading the position at
// all is what creates that coverage hole, so nothing here reads it: every
// occurrence counts, wherever the expression stands.
//
// # What is excluded, and why each exclusion is load-bearing
//
// Each is excluded because it is a different act rather than because of where it
// sits, and the first two are what keep this tool able to report anything:
//
//   - An accessor's own declaration. `func ErrX() error { return errX }`
//     publishes the identity and raises nothing. Under the invocation reading
//     it is the re-export shape `func ErrX() error { return other.ErrY() }`
//     that would otherwise make every re-export a raise of its origin; under
//     the mention reading it is worse, because EVERY accessor names its own
//     binding, so crediting it would report every accessor-published condition
//     as raised and the unraised report could never again have a member.
//   - A value specification's own names. `var errX = Register(…)` binds the very
//     name the accessor publishes, so reading the name side of a declaration
//     would credit every registration with raising itself — the same erasure
//     arriving from the other half of the declaration. Only the values are
//     read. Every other binding position is excluded with it, for the narrower
//     reason that a name being declared is not a name being used: a parameter,
//     a short variable declaration, a type, a label, an import alias.
//   - A name after a dot. A binding is unexported and package-scoped, so a
//     selected name is a field or a method and never the binding; reading one
//     as a binding would credit a rule to a struct field that happens to share
//     the name.
//   - An argument to a matching call — `errors.Is(err, ErrX())`, its bare
//     `errors.Is(err, errX)` counterpart, and their As siblings. Matching a
//     condition is the opposite of raising one: it asks whether something else
//     already did. A condition only ever matched is a check that can never
//     succeed, which is precisely what this tool exists to surface rather than
//     to hide. Both argument spellings are disqualified, because the mention
//     reading is what makes the bare one reachable at all.
//
// The cost of the mention reading, stated rather than left to be discovered: a
// local variable shadowing a binding's name, in the binding's own package, would
// be read as naming it. The binding positions above remove the declarations that
// introduce such a local, so what is left is a use of the shadow, and the name
// has to match a registration's local name exactly for the join to reach it.
//
// # Guest entry points are read here, and are not read for declarations
//
// A reader of declarations skips a WebAssembly guest's entry point ([Source.Guest]),
// because what such a file declares is unreachable by an ordinary import and so
// publishes nothing a caller can match. That reasoning does not carry over to
// raising. A guest's entry point is production code that runs, and a condition
// declared in the shared core beside it and raised only from the guest is
// raised — so excluding those files here would drop a live condition off the
// reference for no better reason than where its one raise site happens to sit.
// The two questions get the two file sets they each need.
func collectRaiseSites(raised, named map[string]bool, file *ast.File, pkgDir string, imports map[string]string) {
	// Marked on the way down, read on the way back into the subtree: ast.Inspect
	// visits a node before its children, so a matching call can disqualify the
	// occurrences it encloses, and a declaration can disqualify the name it
	// binds, before either is reached.
	matched := map[ast.Node]bool{}
	bound := map[*ast.Ident]bool{}

	for _, decl := range file.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok {
			if _, _, isAccessor := Accessor(fd, imports); isAccessor {
				continue
			}
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if matchesRatherThanRaises(x) {
					for _, arg := range x.Args {
						matched[arg] = true
					}
					return true
				}
				if matched[x] {
					return true
				}
				if h, isAccessorCall := InvokedHandle(x, pkgDir, imports); isAccessorCall {
					raised[h] = true
				}
			case *ast.Ident:
				if matched[x] || bound[x] {
					return true
				}
				named[pkgDir+"."+x.Name] = true
			case *ast.SelectorExpr:
				bound[x.Sel] = true
			case *ast.ValueSpec:
				for _, name := range x.Names {
					bound[name] = true
				}
			case *ast.Field:
				for _, name := range x.Names {
					bound[name] = true
				}
			case *ast.AssignStmt:
				if x.Tok != token.DEFINE {
					return true
				}
				for _, lhs := range x.Lhs {
					if id, isIdent := lhs.(*ast.Ident); isIdent {
						bound[id] = true
					}
				}
			case *ast.FuncDecl:
				bound[x.Name] = true
			case *ast.TypeSpec:
				bound[x.Name] = true
			case *ast.ImportSpec:
				if x.Name != nil {
					bound[x.Name] = true
				}
			case *ast.LabeledStmt:
				bound[x.Label] = true
			case *ast.BranchStmt:
				if x.Label != nil {
					bound[x.Label] = true
				}
			}
			return true
		})
	}
}

// matchesRatherThanRaises reports whether call asks whether an error already
// carries a condition, rather than producing one.
//
// It recognises the two standard-library matchers by their selector alone —
// `<something>.Is(…)` and `<something>.As(…)` — and does not check which package
// the selector names. Reading the package would mean resolving an import alias
// for a rule that gains nothing from it: no shape in this module raises a
// condition through a call named Is or As, so the selector is already decisive,
// and a check that also matched the package would silently stop excluding
// anything the day the standard library is imported under a name this tool did
// not anticipate.
//
// Only the DIRECT arguments of such a call are disqualified, and every spelling
// of one is: an invocation, and a bare mention of a package-local binding. The
// bare spelling is the one a caller inside the declaring package writes, so
// disqualifying only the invocation would let a condition that is exclusively
// matched there read as raised. A deeper expression is left alone, so an
// occurrence nested inside something that happens to be passed to a matcher
// still counts as the raise it is.
func matchesRatherThanRaises(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if sel.Sel.Name != "Is" && sel.Sel.Name != "As" {
		return false
	}
	_, ok = sel.X.(*ast.Ident)
	return ok
}

// InvokedHandle returns the (package, name) handle the call invokes, for the two
// forms an accessor is reached by:
//
//	ErrX()          // declared in this package
//	otherpkg.ErrX() // declared in another package of this module
//
// The handle is package-qualified in both, which is what keeps two same-named
// conditions in different packages apart. A bare-name key would merge them, and
// the merge is invisible: one condition's raise site would silently vouch for
// the other, and a condition nothing raises would read as raised.
//
// The empty argument list is checked because that is an accessor's signature. It
// is what separates `ErrX()` from a same-prefixed helper that takes arguments,
// and it costs nothing: a call this rejects names no identity anyway, because
// the join against the declared accessors would drop it.
//
// A selector whose qualifier resolves to no in-module import yields nothing, so
// a standard-library or third-party error value spelled the same way — there are
// several — cannot enter the raised set.
func InvokedHandle(call *ast.CallExpr, pkgDir string, imports map[string]string) (string, bool) {
	if len(call.Args) != 0 {
		return "", false
	}
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if !strings.HasPrefix(fun.Name, "Err") {
			return "", false
		}
		return pkgDir + "." + fun.Name, true
	case *ast.SelectorExpr:
		if !strings.HasPrefix(fun.Sel.Name, "Err") {
			return "", false
		}
		qualifier, ok := fun.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		dir, ok := imports[qualifier.Name]
		if !ok {
			return "", false
		}
		return dir + "." + fun.Sel.Name, true
	}
	return "", false
}
