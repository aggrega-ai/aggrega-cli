// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"reflect"
	"testing"
)

// TestPluginAndConfigWriteScopesAreOneType holds every answer that reports a
// configuration write to the one scope type.
//
// A registry registration, a configuration seed and a plugin change all answer
// the same question — which configuration file the write landed in and how far
// that file reaches — so they carry one Go type. A second type with the same
// fields would be a second place a field could be added on one side only, and
// the two answers would stop agreeing about what a write's scope says.
//
// The projections are compared by their declared return types, and the
// responses are found rather than listed: every wire subject with a `scope`
// key whose shape names a configuration file must carry the one type. The
// subject set is held complete against this package's source by
// TestWireSubjectSetAccountsForEveryTaggedStruct, so a new write answer with a
// type of its own fails here.
func TestPluginAndConfigWriteScopesAreOneType(t *testing.T) {
	t.Parallel()

	home := reflect.TypeOf((*Server).scopeOfWriteTarget).Out(0)
	if got := reflect.TypeOf((*Server).pluginScope).Out(0); got != home {
		t.Errorf("the plugin write projection returns %v; want %v, the one configuration-write scope", got, home)
	}

	found := 0
	for _, s := range wireSubjects() {
		if s.typ.Kind() != reflect.Struct {
			continue
		}
		for i := 0; i < s.typ.NumField(); i++ {
			f := s.typ.Field(i)
			if name, _ := wireFieldName(f); name != "scope" || !namesAConfigFile(f.Type) {
				continue
			}
			found++
			if f.Type != home {
				t.Errorf("%s.%s is %v; a configuration write's scope is %v, the one type every write answer carries",
					s.typ.Name(), f.Name, f.Type, home)
			}
		}
	}
	if found == 0 {
		t.Fatal("no wire subject carries a configuration-write scope; the census found nothing to hold, so it " +
			"is reading the wrong key or the wrong shape")
	}
}

// namesAConfigFile reports whether t is a struct with a `configFile` key, the
// field that makes a scope the answer about a configuration write.
func namesAConfigFile(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := 0; i < t.NumField(); i++ {
		if name, _ := wireFieldName(t.Field(i)); name == "configFile" {
			return true
		}
	}
	return false
}
