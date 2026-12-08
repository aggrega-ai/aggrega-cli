// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package errors_test

import (
	"reflect"
	"sort"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// occurrenceFieldWriters names, for each field of a diagnostic occurrence, the
// production constructor that writes it. A field is private and sealed, so a
// constructor is the only writer there can be; a field with no row here is one
// no raise path fills, and the terminal formatter reading it would be reading a
// value that is always empty.
var occurrenceFieldWriters = map[string]string{
	"category": "Raise, Unidentified and Wrap take it as an argument",
	"source":   "Raise, Unidentified and Wrap take it as an argument",
	"message":  "Raise, Unidentified and Wrap take it as an argument",
	"wrap":     "Raise names the registered condition; Unidentified and Wrap take the cause",
}

// fieldsWithoutWriter returns, in name order, the fields of typ that writers
// does not list.
func fieldsWithoutWriter(typ reflect.Type, writers map[string]string) []string {
	var missing []string
	for i := 0; i < typ.NumField(); i++ {
		if _, ok := writers[typ.Field(i).Name]; !ok {
			missing = append(missing, typ.Field(i).Name)
		}
	}
	sort.Strings(missing)
	return missing
}

// TestDiagnosticOccurrenceCarriesNoUnwrittenField holds the occurrence type to
// the fields a constructor fills: a field added without a writer, so that every
// diagnostic carries it empty, fails here until it has a row naming its writer
// or is removed.
func TestDiagnosticOccurrenceCarriesNoUnwrittenField(t *testing.T) {
	t.Parallel()
	if got := fieldsWithoutWriter(reflect.TypeOf(cerrors.CompilerError{}), occurrenceFieldWriters); len(got) != 0 {
		t.Fatalf("CompilerError holds fields no constructor writes: %v", got)
	}
}

// TestFieldsWithoutWriterNamesAnUnlistedField proves the check above can fail:
// a planted struct with a field the table does not list is reported by name.
func TestFieldsWithoutWriterNamesAnUnlistedField(t *testing.T) {
	t.Parallel()
	planted := struct {
		category  string
		unwritten map[string]any
	}{}
	got := fieldsWithoutWriter(reflect.TypeOf(planted), occurrenceFieldWriters)
	if len(got) != 1 || got[0] != "unwritten" {
		t.Fatalf("fieldsWithoutWriter over the planted struct = %v; want [unwritten]", got)
	}
}
