// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cbororacle

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	abi "github.com/aggrega-ai/aggrega-abi/go/pkg/abi"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
)

// hostTypePrefix is the import path under which the host's own types are declared.
const hostTypePrefix = "github.com/aggrega-ai/aggrega-cli/"

// hostTypeIn reports whether t is, or holds at any depth through struct fields,
// slices, arrays, maps and pointers, a type declared under the host module. The
// description names the host type and the field that reaches it.
func hostTypeIn(t reflect.Type) (string, bool) {
	return hostTypeWalk(t, t.String(), map[reflect.Type]bool{})
}

func hostTypeWalk(t reflect.Type, path string, seen map[reflect.Type]bool) (string, bool) {
	if seen[t] {
		return "", false
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return hostTypeWalk(t.Elem(), path, seen)
	case reflect.Map:
		if w, ok := hostTypeWalk(t.Key(), path, seen); ok {
			return w, true
		}
		return hostTypeWalk(t.Elem(), path, seen)
	case reflect.Struct:
		if strings.HasPrefix(t.PkgPath(), hostTypePrefix) {
			field := "(no fields)"
			if t.NumField() > 0 {
				field = t.Field(0).Name
			}
			return fmt.Sprintf("type %s (declared in %s), reached through %s, first field %s", t, t.PkgPath(), path, field), true
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			if w, ok := hostTypeWalk(f.Type, path+"."+f.Name, seen); ok {
				return w, true
			}
		}
	}
	return "", false
}

// TestReferenceEncoderRefusesAHostType proves the reference encoder is never
// handed a host type, and that a guest type from the ABI binding passes.
func TestReferenceEncoderRefusesAHostType(t *testing.T) {
	enc := refEncoder(t)

	_, err := enc.Marshal(rendercore.IRNodeProjection{})
	if err == nil {
		t.Fatal("reference encoder marshalled a host type")
	}
	for _, want := range []string{"refuses a host type", "rendercore.IRNodeProjection", "first field"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not name %q", err, want)
		}
	}

	// A host type nested under a guest-shaped container is found too.
	nested := struct {
		Inner []map[string]*rendercore.IRNodeProjection
	}{}
	if _, err := enc.Marshal(nested); err == nil || !strings.Contains(err.Error(), "Inner") {
		t.Errorf("nested host type: want a refusal naming field Inner, got %v", err)
	}

	if _, err := enc.Marshal(abi.CandidateSignals{}); err != nil {
		t.Errorf("a guest type was refused: %v", err)
	}
}
