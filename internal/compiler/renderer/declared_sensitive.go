// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"fmt"

	"github.com/aggrega-ai/aggrega-cli/internal/gotmpl"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
)

// declaredSensitiveFor binds the template function [gotmpl.DeclaredSensitiveName]
// over the set of data an author declared sensitive, which is the set the
// evaluation already withholds failures by, so the function and the withholding
// read one declaration set.
//
// Call shapes from a template, each path spelled as the template reads the datum:
//
//	declaredSensitive "uses" $alias "provides" $key
//	declaredSensitive "values" "<leaf>"
//	declaredSensitive "infra" "<leaf>"
//
// It reports true only where the producing entity's schema declares the datum
// sensitive. A connection, key or leaf the set does not name answers false: the
// declaration is absent, the socket unwired, or the edge one the declarations do
// not cover. A path that is not one of the shapes above halts, naming the call,
// so a misspelled root never answers false in silence. It reads no value.
func declaredSensitiveFor(k redact.Keys) func(...any) (bool, error) {
	return func(path ...any) (bool, error) {
		segs := make([]string, len(path))
		for i, p := range path {
			s, ok := p.(string)
			if !ok {
				return false, declaredSensitiveMalformed(fmt.Sprintf("argument %d is %T, not text", i+1, p))
			}
			segs[i] = s
		}
		if len(segs) == 0 {
			return false, declaredSensitiveMalformed("no path given")
		}
		switch segs[0] {
		case "values", "infra":
			if len(segs) != 2 {
				return false, declaredSensitiveMalformed(fmt.Sprintf("%q takes one leaf path, the flat dotted spelling of the leaf", segs[0]))
			}
			if segs[0] == "values" {
				return k.Values[segs[1]], nil
			}
			return k.Infra[segs[1]], nil
		case "uses":
			if len(segs) != 4 || segs[2] != "provides" {
				return false, declaredSensitiveMalformed(`"uses" takes a connection alias, "provides" and a key`)
			}
			return k.UsesProvides[segs[1]][segs[3]], nil
		}
		return false, declaredSensitiveMalformed(fmt.Sprintf("the first argument is %q, and it must be \"values\", \"infra\" or \"uses\"", segs[0]))
	}
}

func declaredSensitiveMalformed(reason string) error {
	return fmt.Errorf("%s: %s", gotmpl.DeclaredSensitiveName, reason)
}

// evalArtifactTemplate evaluates artifact text as a value template does, and
// binds [gotmpl.DeclaredSensitiveName] over withheld, the declarations the
// node's artifacts are rendered under. Artifact text is the one surface that
// answers the call; every other surface reaches the halting binding the shared
// function set carries, so none of them answers false for what it cannot know.
func evalArtifactTemplate(name, tmplText string, data any, leftDelim, rightDelim string, withheld redact.Keys) (string, error) {
	e := valueTemplate(name, tmplText, templateScope{}.with(data, withheld), leftDelim, rightDelim)
	e.extraFuncs[gotmpl.DeclaredSensitiveName] = declaredSensitiveFor(withheld)
	return e.run()
}
