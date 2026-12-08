// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package raisescan answers, from source alone, which of a module's declared
// halting conditions production code raises.
//
// It is the one reader of that question. The generator that publishes the
// condition reference and the census that holds the framework's dispatch to
// its sentinels both ask it, so the two cannot reach different answers about
// the same tree. What counts as a raise, and every occurrence that does not, is
// recorded on [Reach.Read].
package raisescan

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// skipDirs are directory names whose contents declare nothing the matching
// surface contains: version-control and dependency trees, and the deliberately
// malformed fixtures under testdata.
//
// The plugin tree is deliberately not among them. What shares no identity with
// the host binary is a guest's entry point, which is constrained to the
// WebAssembly guest target and compiled into nothing else; the translation core
// beside it carries no constraint at all and builds for the host and the guest
// alike, so the conditions it declares are the very ones a caller matches. That
// line runs between files rather than around a directory, so it is read per file
// by [GuestEntryPoint] and not written down here as a path.
var skipDirs = map[string]bool{
	".git":         true,
	"vendor":       true,
	"node_modules": true,
	"testdata":     true,
}

// Target is what an accessor's body yields. Exactly one field is set:
// the package-local name of the registration that declares the identity, or the
// qualified handle of an identity in another package that the accessor
// re-exports.
type Target struct {
	// Local is the package-local name of the registration the accessor returns.
	Local string
	// Alias is the qualified handle of the identity the accessor re-exports.
	Alias string
}

// ImportMap maps each in-module import's local name to its module-relative
// directory. Out-of-module imports are dropped: a re-export can only forward to
// an identity this scan can resolve.
func ImportMap(file *ast.File, modulePath string) map[string]string {
	out := map[string]string{}
	for _, spec := range file.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if p != modulePath && !strings.HasPrefix(p, modulePath+"/") {
			continue
		}
		dir := strings.TrimPrefix(strings.TrimPrefix(p, modulePath), "/")
		local := lastSegment(dir)
		if spec.Name != nil {
			local = spec.Name.Name
		}
		out[local] = dir
	}
	return out
}

// lastSegment returns the default local name of an import: its final path
// segment, which an explicit alias in the import spec overrides.
func lastSegment(dir string) string {
	if i := strings.LastIndex(dir, "/"); i >= 0 {
		return dir[i+1:]
	}
	return dir
}

// Accessor reports the exported name an accessor declares and what its body
// yields, for the two shapes that publish an identity:
//
//	func ErrX() error { return errX }              // declares, over a registration
//	func ErrX() error { return otherpkg.ErrY() }   // re-exports another package's
//
// Either shape may return the registered identity type in place of error — see
// [YieldsConditionAlone] — and is the same accessor whichever it returns.
//
// The signature is checked rather than the name alone. A name beginning "Err"
// is not on its own evidence of an accessor — a package-level formatting or
// predicate helper can share the prefix — and it is the empty parameter list
// with a single unnamed result naming a condition that tells them apart.
//
// A body forwarding to another accessor in the SAME package is deliberately not
// recognised. Such a handle names an identity that is already reachable under
// its own name from the same import, so admitting it would put one condition on
// the page twice, under a second name a reader gains nothing by matching. The
// omission is a cost of reading declarations, not of reading raises: the raise
// reading counts a call to either name.
func Accessor(fd *ast.FuncDecl, imports map[string]string) (string, Target, bool) {
	none := Target{}
	if fd.Recv != nil || fd.Body == nil || fd.Name == nil {
		return "", none, false
	}
	name := fd.Name.Name
	if !strings.HasPrefix(name, "Err") || !YieldsConditionAlone(fd.Type, imports) {
		return "", none, false
	}
	if len(fd.Body.List) != 1 {
		return "", none, false
	}
	ret, ok := fd.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return "", none, false
	}
	switch v := ret.Results[0].(type) {
	case *ast.Ident:
		return name, Target{Local: v.Name}, true
	case *ast.CallExpr:
		sel, ok := v.Fun.(*ast.SelectorExpr)
		if !ok || len(v.Args) != 0 || !strings.HasPrefix(sel.Sel.Name, "Err") {
			return "", none, false
		}
		pkgIdent, ok := sel.X.(*ast.Ident)
		if !ok {
			return "", none, false
		}
		dir, ok := imports[pkgIdent.Name]
		if !ok {
			return "", none, false
		}
		return name, Target{Alias: dir + "." + sel.Sel.Name}, true
	}
	return "", none, false
}

// ErrorsPackageDir is the module-relative directory of the package that declares
// the registered identity type and the registration producing it.
const ErrorsPackageDir = "pkg/errors"

// identityTypeName is the name the package at [ErrorsPackageDir] declares the
// registered identity type under.
const identityTypeName = "Identity"

// YieldsConditionAlone reports whether the signature takes nothing and returns a
// single unnamed result naming a condition, which is the shape that distinguishes
// an accessor from any other function sharing the name prefix.
//
// The result is error, or the registered identity type spelled through the file's
// own import of [ErrorsPackageDir]; imports is that file's [ImportMap]. The two
// publish the same identity for different callers: error publishes it for
// matching, and the identity type publishes it for construction as well, which is
// what a declared check's sentinel takes. A type of the same name from any other
// package is not the identity type and is not read as one.
func YieldsConditionAlone(ft *ast.FuncType, imports map[string]string) bool {
	if ft.TypeParams != nil || (ft.Params != nil && len(ft.Params.List) != 0) {
		return false
	}
	if ft.Results == nil || len(ft.Results.List) != 1 {
		return false
	}
	result := ft.Results.List[0]
	if len(result.Names) != 0 {
		return false
	}
	switch t := result.Type.(type) {
	case *ast.Ident:
		return t.Name == "error"
	case *ast.SelectorExpr:
		pkg, ok := t.X.(*ast.Ident)
		return ok && t.Sel.Name == identityTypeName && imports[pkg.Name] == ErrorsPackageDir
	}
	return false
}

// Source is one production Go file, parsed and classified for the raise
// question.
type Source struct {
	// Path is the file's path as the walk reached it.
	Path string
	// File is the parsed file, comments retained.
	File *ast.File
	// Pkg is the module-relative directory of the file's package, empty for the
	// module root.
	Pkg string
	// Imports maps each in-module import's local name to its module-relative
	// directory, per [ImportMap].
	Imports map[string]string
	// Guest reports whether the file is a WebAssembly guest's entry point, per
	// [GuestEntryPoint].
	Guest bool
}

// Walk parses every non-test Go file under root, skipping version-control,
// dependency and testdata trees, and hands each to visit in walk order. Pkg is
// the file's directory relative to root, so a caller passing the module root
// gets module-relative handles. modulePath is the path the module's own imports
// are spelled against.
//
// A file that does not parse, or whose build constraint cannot be decided, stops
// the walk with an error naming it: a file the walk skipped would be a file the
// answer silently left out.
func Walk(root, modulePath string, visit func(Source) error) error {
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if path != root && skipDirs[info.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, rerr := filepath.Rel(root, filepath.Dir(path))
		if rerr != nil {
			return rerr
		}
		pkgDir := filepath.ToSlash(rel)
		if pkgDir == "." {
			pkgDir = ""
		}

		fset := token.NewFileSet()
		// Comments are retained because a build constraint is one, and the
		// constraint is what separates a guest's entry point from the core
		// beside it.
		file, perr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if perr != nil {
			return fmt.Errorf("parse %s: %w", path, perr)
		}
		guest, gerr := GuestEntryPoint(path, file)
		if gerr != nil {
			return fmt.Errorf("%s: %w", path, gerr)
		}
		return visit(Source{
			Path:    path,
			File:    file,
			Pkg:     pkgDir,
			Imports: ImportMap(file, modulePath),
			Guest:   guest,
		})
	})
}

// Declared is one accessor a module declares: the handle a caller matches.
type Declared struct {
	Pkg    string // module-relative directory
	Name   string // exported accessor name
	Target Target // what its body yields
}

// Handle is the accessor's package-qualified key, never the bare name, so two
// same-named conditions in different packages stay apart.
func (d Declared) Handle() string { return d.Pkg + "." + d.Name }

// Reach accumulates what production code reaches, file by file, and resolves it
// against the declared accessors once the whole tree has been read.
type Reach struct {
	raised map[string]bool // handles production code invokes
	named  map[string]bool // pkgDir + "." + every package-local name production code mentions
}

// NewReach returns an empty accumulator.
func NewReach() *Reach {
	return &Reach{raised: map[string]bool{}, named: map[string]bool{}}
}

// Read records what the file's production code reaches. Every production file is
// read, a guest's entry point included, because a condition declared in a shared
// core and raised only from the guest beside it is raised.
func (r *Reach) Read(s Source) {
	collectRaiseSites(r.raised, r.named, s.File, s.Pkg, s.Imports)
}

// Resolve answers, for every declared accessor, whether the condition it
// publishes is raised. The result holds one entry per accessor handle, false
// where nothing raises it.
//
// The mention half of the question is joined here, after the whole tree has been
// read, because a package-local binding is package-scoped while the accessor
// publishing it may be declared in any file of that package; joining per file
// would make the answer depend on the order the walk reached the two. A raise
// through a re-export credits the identity it forwards to as well, since the two
// names reach one value.
func (r *Reach) Resolve(declared []Declared) map[string]bool {
	out := make(map[string]bool, len(declared))
	for _, d := range declared {
		out[d.Handle()] = r.raised[d.Handle()]
	}
	for _, d := range declared {
		if d.Target.Local != "" && r.named[d.Pkg+"."+d.Target.Local] {
			out[d.Handle()] = true
		}
	}
	for _, d := range declared {
		if d.Target.Alias == "" || !out[d.Handle()] {
			continue
		}
		if _, ok := out[d.Target.Alias]; ok {
			out[d.Target.Alias] = true
		}
	}
	for _, d := range declared {
		if origin, ok := out[d.Target.Alias]; d.Target.Alias != "" && ok {
			out[d.Handle()] = origin
		}
	}
	return out
}

// Raised walks root and returns, for every accessor declared in a file a host
// build can reach, whether production code raises the condition it publishes,
// keyed by the accessor's package-qualified handle.
func Raised(root, modulePath string) (map[string]bool, error) {
	reach := NewReach()
	var declared []Declared
	err := Walk(root, modulePath, func(s Source) error {
		reach.Read(s)
		if s.Guest {
			return nil
		}
		for _, decl := range s.File.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if name, target, isAccessor := Accessor(fd, s.Imports); isAccessor {
				declared = append(declared, Declared{Pkg: s.Pkg, Name: name, Target: target})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return reach.Resolve(declared), nil
}
