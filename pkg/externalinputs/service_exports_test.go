// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package externalinputs

import (
	"reflect"
	"slices"
	"testing"
)

// TestServiceExportedMethodSet pins the methods *Service exports. A method that
// nothing in the module reads is not part of the surface; adding one means
// naming it here, so an export restored from an out-of-date copy of the file
// fails this test instead of passing unnoticed.
func TestServiceExportedMethodSet(t *testing.T) {
	want := []string{"Fetch", "Records"}

	typ := reflect.TypeOf(&Service{})
	var got []string
	for i := 0; i < typ.NumMethod(); i++ {
		got = append(got, typ.Method(i).Name)
	}
	slices.Sort(got)

	for _, name := range got {
		if !slices.Contains(want, name) {
			t.Errorf("*Service exports the unexpected method %s; the package exports only %v, so delete it or name it in this test", name, want)
		}
	}
	for _, name := range want {
		if !slices.Contains(got, name) {
			t.Errorf("*Service no longer exports %s", name)
		}
	}
}
