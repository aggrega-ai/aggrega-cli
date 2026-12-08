// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// headProbeCondition is a failure reporting a condition's identifiers, and the
// plugin that raised it where plugin is set. The chain reads a code off it
// exactly as it does off a registration, so it stands in for a condition the
// compiler or a plugin's guest raised.
type headProbeCondition struct{ plugin string }

func (headProbeCondition) Error() string                { return "the condition's sentence" }
func (headProbeCondition) ErrorCode() string            { return "head-probe-condition" }
func (headProbeCondition) ErrorShortCode() string       { return "E9001" }
func (c headProbeCondition) ErrorRaisingPlugin() string { return c.plugin }

// TestEveryDiagnosticSurfaceRendersItsHeadThroughOneFunction runs one failure
// through every surface that prints a halting failure's head — the terminal's
// diagnostic, the one-line form, and an envelope's own one-line text — and
// asserts each opens with what cerrors.Head returns for that failure's tokens.
// Each row also states the head by hand, so the function cannot pass by
// returning nothing.
//
// The comparison catches a surface that builds a head of its own which reads
// differently. A surface that builds one byte for byte the same reads the same
// here, and that is what the source scan below refuses: no non-test file spells
// a bracketed head outside cerrors.Head.
func TestEveryDiagnosticSurfaceRendersItsHeadThroughOneFunction(t *testing.T) {
	t.Parallel()

	located := cerrors.SourceLocation{File: "recipes/api.yaml", Line: 12, Column: 3}
	for _, row := range []struct {
		name     string
		err      error
		category cerrors.Category
		code     string
		want     string
	}{
		{
			name:     "a category and a condition",
			err:      cerrors.Wrap(fmt.Errorf("resolve: %w", headProbeCondition{}), cerrors.CatalogError, located, "the recipe is refused"),
			category: cerrors.CatalogError,
			code:     "E9001",
			want:     "[CATALOG_ERROR E9001]",
		},
		{
			name:     "a condition a plugin raised",
			err:      cerrors.Wrap(headProbeCondition{plugin: "provider/compose"}, cerrors.TranslationError, cerrors.SourceLocation{}, "rendering"),
			category: cerrors.TranslationError,
			code:     "provider/compose/E9001",
			want:     "[TRANSLATION_ERROR provider/compose/E9001]",
		},
		{
			name:     "a category and no condition",
			err:      cerrors.Wrap(fmt.Errorf("plain"), cerrors.OpsError, located, "the release is refused"),
			category: cerrors.OpsError,
			want:     "[OPS_ERROR]",
		},
		{
			name: "a condition and no category",
			err:  fmt.Errorf("stopped: %w", headProbeCondition{}),
			code: "E9001",
			want: "[E9001]",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			head := cerrors.Head(row.category, row.code)
			if head != row.want {
				t.Fatalf("cerrors.Head(%q, %q) = %q, want %q", row.category, row.code, head, row.want)
			}
			if got := formatCompilerError(row.err); !strings.HasPrefix(got, head) {
				t.Errorf("the terminal's diagnostic does not open with the head\n want prefix: %s\n got:         %s", head, got)
			}
			if got := cerrors.HeadedCauseChain(row.err); !strings.HasPrefix(got, head) {
				t.Errorf("the one-line form does not open with the head\n want prefix: %s\n got:         %s", head, got)
			}
			// An envelope's own text names its concern and not the condition,
			// so its head is the category alone.
			if frame, ok := row.err.(*cerrors.CompilerError); ok {
				want := cerrors.Head(row.category, "") + " "
				if got := frame.Error(); !strings.HasPrefix(got, want) {
					t.Errorf("the envelope's own text does not open with the head\n want prefix: %s\n got:         %s", want, got)
				}
			}
		})
	}

	t.Run("no source outside the head function spells a head", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join("..", "..")
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
			t.Fatalf("the module root is not two levels up: %v", err)
		}
		files, home, elsewhere := scanModuleForBracketHeads(t, root)
		if files == 0 {
			t.Fatal("no file was scanned, so a clean result certifies nothing")
		}
		// The control: the scan finds the head the home function spells, so a
		// zero elsewhere is a reading of the tree rather than of a scan that
		// matches nothing.
		if len(home) == 0 {
			t.Errorf("the scan of %d files found no head spelled inside %s.%s, so its zero elsewhere certifies nothing",
				files, headHomeDir, headHomeFunc)
		}
		for _, s := range elsewhere {
			t.Errorf("%s: %s spells a bracketed head outside %s.%s; build it by calling cerrors.Head",
				s.pos, s.form, headHomeDir, headHomeFunc)
		}
	})

	t.Run("the scan flags a planted head and passes what is not one", func(t *testing.T) {
		t.Parallel()
		for _, row := range []struct {
			name          string
			dir           string
			body          string
			wantHome      int
			wantElsewhere int
		}{
			{"a formatted head", "internal/x", `func f(cat string) string { return fmt.Sprintf("[%s] ", cat) }`, 0, 1},
			{"a formatted head with %v", "internal/x", `func f(cat string) string { return fmt.Sprintf("[%v %v]", cat, 1) }`, 0, 1},
			{"a head concatenated over a category", "internal/x", `func f(category, text string) string { return "[" + category + "] " + text }`, 0, 1},
			{"a head concatenated over a short code mid-line", "internal/x", `func f(text, shortCode string) string { return text + " [" + shortCode + "]" }`, 0, 1},
			{"a head concatenated over a selector", "internal/x", `func f(e struct{ category string }) string { return "[" + string(e.category) + "]" }`, 0, 1},
			{"the home function", headHomeDir, `func Head(c string) string { return fmt.Sprintf("[%s]", c) }`, 1, 0},
			{"a function of that name elsewhere", "internal/x", `func Head(c string) string { return fmt.Sprintf("[%s]", c) }`, 0, 1},
			{"a method of that name in the home package", headHomeDir, `type T struct{}; func (T) Head(c string) string { return fmt.Sprintf("[%s]", c) }`, 0, 1},
			{"a bracketed list", "internal/x", `func f(parts []string) string { return "[" + strings.Join(parts, ", ") + "]" }`, 0, 0},
			{"an index", "internal/x", `func f(i int, name string) string { return name + "[" + strconv.Itoa(i) + "]" + fmt.Sprintf("[%d]", i) }`, 0, 0},
			{"a bracketed label inside a line", "internal/x", `func f(name string) string { return fmt.Sprintf("workload[%s]", name) + fmt.Sprintf("  [%s] x", name) }`, 0, 0},
			{"a word only containing code", "internal/x", `func f(encoded string) string { return "[" + encoded + "]" }`, 0, 0},
		} {
			t.Run(row.name, func(t *testing.T) {
				t.Parallel()
				src := "package x\n\nimport (\n\t\"fmt\"\n\t\"strconv\"\n\t\"strings\"\n)\n\nvar _, _, _ = fmt.Sprint, strconv.Itoa, strings.Join\n\n" + row.body + "\n"
				fset := token.NewFileSet()
				file, err := parser.ParseFile(fset, "planted.go", src, 0)
				if err != nil {
					t.Fatalf("parse the planted source: %v", err)
				}
				home, elsewhere := bracketHeadSpellings(fset, file, row.dir == headHomeDir)
				if len(home) != row.wantHome || len(elsewhere) != row.wantElsewhere {
					t.Errorf("found %d inside the home function and %d elsewhere, want %d and %d\n%s",
						len(home), len(elsewhere), row.wantHome, row.wantElsewhere, row.body)
				}
			})
		}
	})
}

// headHomeDir and headHomeFunc name the one function a bracketed head is
// spelled in: a function, not a method, of that name in that package.
const (
	headHomeDir  = "pkg/errors"
	headHomeFunc = "Head"
)

// headSpelling is one place a source spells a bracketed head, and the form it
// was written in.
type headSpelling struct {
	pos  token.Position
	form string
}

// scanModuleForBracketHeads parses every non-test Go file of the module under
// root and returns how many it read, beside the heads spelled inside the home
// function and those spelled anywhere else. A directory holding a module of
// its own and a testdata directory are not part of this module's source.
func scanModuleForBracketHeads(t *testing.T, root string) (files int, home, elsewhere []headSpelling) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			name := d.Name()
			if name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			if _, statErr := os.Stat(filepath.Join(path, "go.mod")); statErr == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return fmt.Errorf("parse %s: %w", path, perr)
		}
		rel, rerr := filepath.Rel(root, filepath.Dir(path))
		if rerr != nil {
			return rerr
		}
		files++
		h, e := bracketHeadSpellings(fset, file, filepath.ToSlash(rel) == headHomeDir)
		home = append(home, h...)
		elsewhere = append(elsewhere, e...)
		return nil
	})
	if err != nil {
		t.Fatalf("scan the module's source: %v", err)
	}
	return files, home, elsewhere
}

// bracketHeadSpellings returns the bracketed heads file spells, split between
// the home function, which only a file of the home package can declare, and
// everywhere else.
//
// Two spellings are read, because they are the two a head is written in: a
// string literal opening with a bracket around a string verb (`"[%s"`,
// `"[%v"`), and a string ending in an opening bracket concatenated with an
// operand that names a category or a code. A bracket around anything else —
// a list, an index, a label inside a line — is not a head and is not read. A
// head assembled some other way, a bracket written as a byte or a joined list
// of tokens concatenated between brackets, is outside what this reads.
func bracketHeadSpellings(fset *token.FileSet, file *ast.File, inHomePackage bool) (home, elsewhere []headSpelling) {
	for _, decl := range file.Decls {
		fn, isFunc := decl.(*ast.FuncDecl)
		isHome := inHomePackage && isFunc && fn.Recv == nil && fn.Name.Name == headHomeFunc
		ast.Inspect(decl, func(n ast.Node) bool {
			var form string
			switch v := n.(type) {
			case *ast.BasicLit:
				if s, ok := stringLiteral(v); ok && (strings.HasPrefix(s, "[%s") || strings.HasPrefix(s, "[%v")) {
					form = "the format " + v.Value
				}
			case *ast.BinaryExpr:
				if v.Op == token.ADD && endsInOpeningBracket(v.X) && namesCategoryOrCode(v.Y) {
					form = "a bracket concatenated with a category or a code"
				}
			}
			if form == "" {
				return true
			}
			s := headSpelling{pos: fset.Position(n.Pos()), form: form}
			if isHome {
				home = append(home, s)
			} else {
				elsewhere = append(elsewhere, s)
			}
			return true
		})
	}
	return home, elsewhere
}

// stringLiteral returns the value a string literal spells.
func stringLiteral(lit *ast.BasicLit) (string, bool) {
	if lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// endsInOpeningBracket reports whether the string expression e ends in a
// literal whose last character is an opening bracket.
func endsInOpeningBracket(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.ParenExpr:
		return endsInOpeningBracket(v.X)
	case *ast.BinaryExpr:
		return v.Op == token.ADD && endsInOpeningBracket(v.Y)
	case *ast.BasicLit:
		s, ok := stringLiteral(v)
		return ok && strings.HasSuffix(s, "[")
	}
	return false
}

// namesCategoryOrCode reports whether any identifier in e has "category" or
// "code" as one of its words, as in category, shortCode or ShortCodeOf; a word
// that only contains one, as in encoded, does not count.
func namesCategoryOrCode(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			for _, word := range identifierWords(id.Name) {
				if w := strings.ToLower(word); w == "category" || w == "code" {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// identifierWords splits a Go identifier into its words at underscores and at
// each upper-case letter that starts a word: shortCode gives short and Code,
// HTTPCode gives HTTP and Code.
func identifierWords(name string) []string {
	var words []string
	runes := []rune(name)
	start := 0
	for i := 1; i < len(runes); i++ {
		switch {
		case runes[i] == '_':
			words = append(words, string(runes[start:i]))
			start = i + 1
		case unicode.IsUpper(runes[i]) && (unicode.IsLower(runes[i-1]) ||
			(i+1 < len(runes) && unicode.IsUpper(runes[i-1]) && unicode.IsLower(runes[i+1]))):
			words = append(words, string(runes[start:i]))
			start = i
		}
	}
	if start < len(runes) {
		words = append(words, string(runes[start:]))
	}
	return words
}
