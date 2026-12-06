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

// hostTypeIn reports whether v is, or holds at any depth, a value of a type
// declared under the host module. It walks the value itself, not only its type:
// a host value behind an interface (an entry of the reference view's
// two-element arrays is one) is found through its dynamic type, and unexported
// fields are walked too, so the entries of an order-keeping container are
// reached. The description names the host type and the path that reaches it.
func hostTypeIn(v reflect.Value) (string, bool) {
	return hostValueWalk(v, v.Type().String(), map[visit]bool{})
}

// visit identifies a reference already walked, so a cycle through a pointer,
// map or slice ends.
type visit struct {
	ptr uintptr
	typ reflect.Type
	n   int
}

func hostValueWalk(v reflect.Value, path string, seen map[visit]bool) (string, bool) {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return "", false
		}
		return hostValueWalk(v.Elem(), path+".(dynamic)", seen)
	case reflect.Pointer:
		if v.IsNil() {
			return "", false
		}
		k := visit{v.Pointer(), v.Type(), 0}
		if seen[k] {
			return "", false
		}
		seen[k] = true
		return hostValueWalk(v.Elem(), path, seen)
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice {
			if v.IsNil() {
				return "", false
			}
			k := visit{v.Pointer(), v.Type(), v.Len()}
			if seen[k] {
				return "", false
			}
			seen[k] = true
		}
		for i := 0; i < v.Len(); i++ {
			if w, ok := hostValueWalk(v.Index(i), path, seen); ok {
				return w, true
			}
		}
	case reflect.Map:
		if v.IsNil() {
			return "", false
		}
		k := visit{v.Pointer(), v.Type(), v.Len()}
		if seen[k] {
			return "", false
		}
		seen[k] = true
		iter := v.MapRange()
		for iter.Next() {
			if w, ok := hostValueWalk(iter.Key(), path, seen); ok {
				return w, true
			}
			if w, ok := hostValueWalk(iter.Value(), path, seen); ok {
				return w, true
			}
		}
	case reflect.Struct:
		t := v.Type()
		if strings.HasPrefix(t.PkgPath(), hostTypePrefix) {
			return fmt.Sprintf("type %s (declared in %s), reached through %s, %s", t, t.PkgPath(), path, firstOmitEmptyField(t)), true
		}
		for i := 0; i < t.NumField(); i++ {
			if w, ok := hostValueWalk(v.Field(i), path+"."+t.Field(i).Name, seen); ok {
				return w, true
			}
		}
	}
	return "", false
}

// firstOmitEmptyField names the first field of struct type t that is itself a
// struct and whose cbor tag carries omitempty, or says that none is. An
// order-keeping container is such a field: the two encoders omit an empty
// scalar alike, and the container is where a host type's bytes can differ from
// the generated codec's.
func firstOmitEmptyField(t reflect.Type) string {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Type.Kind() != reflect.Struct {
			continue
		}
		_, opts, _ := strings.Cut(f.Tag.Get("cbor"), ",")
		for _, o := range strings.Split(opts, ",") {
			if o == "omitempty" {
				return "first omitempty struct field " + f.Name
			}
		}
	}
	return "no omitempty struct field"
}

// TestReferenceEncoderRefusesAHostType proves the reference encoder is never
// handed a host type, and that a guest type from the ABI binding passes.
func TestReferenceEncoderRefusesAHostType(t *testing.T) {
	enc := refEncoder(t)

	_, err := enc.Marshal(rendercore.IRNodeProjection{})
	if err == nil {
		t.Fatal("reference encoder marshalled a host type")
	}
	// The clause that names a field names the first one whose cbor tag carries
	// omitempty, which IRNodeProjection's first field does not.
	for _, want := range []string{"refuses a host type", "rendercore.IRNodeProjection", "first omitempty struct field Values"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not name %q", err, want)
		}
	}

	// RenderedNode's first omitempty scalar is DerivedNameBasis; the clause names
	// the order-keeping field Annotations instead.
	_, err = enc.Marshal(rendercore.RenderedNode{})
	if err == nil || !strings.Contains(err.Error(), "rendercore.RenderedNode") || !strings.Contains(err.Error(), "first omitempty struct field Annotations") {
		t.Errorf("RenderedNode: want a refusal naming Annotations, got %v", err)
	}

	// A host type nested under a guest-shaped container is found too, and the
	// path names the field that reaches it, not only the root type.
	nested := struct {
		Inner []map[string]*rendercore.IRNodeProjection
	}{Inner: []map[string]*rendercore.IRNodeProjection{{"k": {}}}}
	if _, err := enc.Marshal(nested); err == nil || !strings.Contains(err.Error(), ".Inner") {
		t.Errorf("nested host type: want a refusal whose path names .Inner, got %v", err)
	}

	// A host type behind an interface is found through its dynamic type: the
	// shape of the reference view's two-element entries.
	for name, v := range map[string]any{
		"field of type any": struct{ V any }{V: rendercore.IRNodeProjection{}},
		"entry pair":        [2]any{"k", rendercore.IRNodeProjection{}},
		"list of any":       []any{1, &rendercore.IRNodeProjection{}},
	} {
		if _, err := enc.Marshal(v); err == nil || !strings.Contains(err.Error(), "refuses a host type") {
			t.Errorf("%s: want a host type refusal, got %v", name, err)
		}
	}

	// A host type that is an element of an order-keeping container, handed as it
	// is and handed through the reference view that turns it into entries.
	var om abi.OrderedMap[rendercore.IRNodeProjection]
	om.Set("k", rendercore.IRNodeProjection{})
	holder := struct {
		M abi.OrderedMap[rendercore.IRNodeProjection]
	}{M: om}
	if _, err := enc.Marshal(holder); err == nil || !strings.Contains(err.Error(), "refuses a host type") {
		t.Errorf("order-keeping element, raw: want a host type refusal, got %v", err)
	}
	if _, err := enc.Marshal(referenceView(holder)); err == nil || !strings.Contains(err.Error(), "refuses a host type") {
		t.Errorf("order-keeping element, through the view: want a host type refusal, got %v", err)
	}

	if _, err := enc.Marshal(abi.CandidateSignals{}); err != nil {
		t.Errorf("a guest type was refused: %v", err)
	}
}
