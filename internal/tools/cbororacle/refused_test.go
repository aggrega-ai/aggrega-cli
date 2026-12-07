// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cbororacle

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	abi "github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	cbor "github.com/fxamacker/cbor/v2"

	frp "github.com/aggrega-ai/aggrega-cli/internal/compiler/featurerecipe_pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// The refused vectors are canonical CBOR every decoder of their shape must
// REFUSE: documents no encoder of the order-preserving map's array form can write,
// each malformed in exactly one way. The plugin bindings' harnesses hold every
// language's decoder to refusing them; this suite holds the two Go decoders of the
// shape — the plugin binding's and the compiler's — to the same, and does the one
// thing no generated decoder can do for it: it confirms, through a decoder this
// schema did not generate, that each vector really is well-formed CBOR whose only
// fault is the one its name states. Without that calibration a refusal could pass
// on a vector that was simply truncated, which every decoder refuses for the wrong
// reason.

// refusedSuffix is the file a refused vector is. It does not end in the vector
// pair's CBOR suffix, so the pair registration guard never counts it.
const refusedSuffix = ".refused-cbor.hex"

// refusedVector is one refused vector: the fault the reference decoder must find
// in its labels array form, and a fragment every refusal of it must carry.
type refusedVector struct {
	name string
	// fault reads the labels array the reference decoder produced and reports
	// whether it carries the vector's fault, so the vector is shown to be what
	// its name says before any refusal of it is trusted.
	fault func(entries []any) bool
	want  string
}

var refusedVectors = []refusedVector{
	{
		name: "MapOrderMutatorNodeRepeatedKey",
		fault: func(entries []any) bool {
			seen := map[string]bool{}
			for _, e := range entries {
				pair, ok := e.([]any)
				if !ok || len(pair) != 2 {
					return false
				}
				k, ok := pair[0].(string)
				if !ok {
					return false
				}
				if seen[k] {
					return true
				}
				seen[k] = true
			}
			return false
		},
		want: `duplicate key "a"`,
	},
	{
		name: "MapOrderMutatorNodeEntryArity",
		fault: func(entries []any) bool {
			for _, e := range entries {
				if pair, ok := e.([]any); ok && len(pair) != 2 {
					return true
				}
			}
			return false
		},
		want: "holds 3 items, want 2",
	},
	{
		name: "MapOrderMutatorNodeEntryKeyNotText",
		fault: func(entries []any) bool {
			for _, e := range entries {
				if pair, ok := e.([]any); ok && len(pair) == 2 {
					if _, isText := pair[0].(string); !isText {
						return true
					}
				}
			}
			return false
		},
		want: "expected text string",
	},
}

// A payload that leaves out a key its shape requires is the second fault the
// refused vectors carry. Each such vector is a committed pair's binary form with
// one required key removed and nothing else changed, and the reference decoder
// confirms exactly that before any refusal of it is trusted: a vector cut wrong —
// truncated, or missing a second key — would be refused for a reason other than
// the one its name states.

// strictDecoder is a generated type's two binary decode entry points.
type strictDecoder interface {
	DecodeCBOR([]byte) error
	DecodeCBORStrict([]byte) error
}

// missingKeyVector is one refused vector cut from a committed pair by removing the
// key at path, with the fragment every refusal of it must carry.
type missingKeyVector struct {
	name   string
	pair   string
	path   []string
	want   string
	plugin func() strictDecoder
	// compiler is the compiler's own type of the shape, where it declares one. Its
	// strict entry point is held to refusing a key missing at the top level; its
	// lenient decode, which reads a nested value, defaults an absent key, so a
	// vector missing a key below the top level names no compiler type.
	compiler func() strictDecoder
}

var missingKeyVectors = []missingKeyVector{
	{"MissingKeyPolicyOutput", "ErrorEnvelopePolicyOutput", []string{"results"}, `missing required field "results"`,
		func() strictDecoder { return &abi.PolicyOutput{} }, nil},
	{"MissingKeyParseOutput", "ErrorEnvelopeParseOutput", []string{"tree"}, `missing required field "tree"`,
		func() strictDecoder { return &abi.ParseOutput{} }, nil},
	{"MissingKeyMutatorOutput", "ErrorEnvelopeMutatorOutput", []string{"patches"}, `missing required field "patches"`,
		func() strictDecoder { return &abi.MutatorOutput{} }, func() strictDecoder { return &topology.MutatorOutput{} }},
	{"MissingKeyLinterOutput", "ErrorEnvelopeLinterOutput", []string{"findings"}, `missing required field "findings"`,
		func() strictDecoder { return &abi.LinterOutput{} }, func() strictDecoder { return &validator.LinterOutput{} }},
	{"MissingKeyAnnotationTransformOutput", "ErrorEnvelopeAnnotationTransformOutput", []string{"injections"},
		`missing required field "injections"`,
		func() strictDecoder { return &abi.AnnotationTransformOutput{} },
		func() strictDecoder { return &pipeline.AnnotationTransformOutput{} }},
	{"MissingKeyRenderNodeOutput", "ErrorEnvelopeRenderNodeOutput", []string{"files"}, `missing required field "files"`,
		func() strictDecoder { return &abi.RenderNodeOutput{} }, func() strictDecoder { return &rendercore.RenderNodeOutput{} }},
	{"MissingKeyImportInput", "ImportInput", []string{"format"}, `missing required field "format"`,
		func() strictDecoder { return &abi.ImportInput{} }, nil},
	{"MissingKeyFRPStepInput", "FRPStepInput", []string{"documents"}, `missing required field "documents"`,
		func() strictDecoder { return &abi.FRPStepInput{} }, func() strictDecoder { return &frp.FRPStepInput{} }},
	{"MissingKeyPluginDescriptor", "PluginDescriptorMinimal", []string{"abi_version"}, `missing required field "abi_version"`,
		func() strictDecoder { return &abi.PluginDescriptor{} }, func() strictDecoder { return &wasm.PluginDescriptor{} }},
	{"MissingKeyCLIRunInput", "CLIRunInput", []string{"command"}, `missing required field "command"`,
		func() strictDecoder { return &abi.CLIRunInput{} }, nil},
	{"MissingKeyIRGraph", "IRGraph", []string{"apiVersion"}, `missing required field "apiVersion"`,
		func() strictDecoder { return &abi.IRGraph{} }, func() strictDecoder { return &types.IRGraph{} }},
	{"MissingKeyRenderNodeInputNode", "RenderNodeInput", []string{"node", "id"}, `missing required field "id"`,
		func() strictDecoder { return &abi.RenderNodeInput{} }, nil},
}

// referenceTree decodes CBOR through the reference decoder into plain values, each
// map keyed by its text keys, so two documents compare by what they carry.
func referenceTree(t *testing.T, what string, data []byte) any {
	t.Helper()
	dm, err := cbor.DecOptions{DefaultMapType: reflect.TypeOf(map[string]any{})}.DecMode()
	if err != nil {
		t.Fatalf("build the reference decoder: %v", err)
	}
	var tree any
	if err := dm.Unmarshal(data, &tree); err != nil {
		t.Fatalf("the reference decoder rejected %s, so it is not well-formed CBOR and a refusal of it proves "+
			"nothing about the fault it is named for: %v", what, err)
	}
	return tree
}

// TestSuite_MissingKeyVectors calibrates each missing-key vector against the pair
// it was cut from, then holds the plugin binding's decoder, through both its entry
// points, and the compiler's strict entry point where the compiler declares the
// shape, to refusing it, naming the key.
func TestSuite_MissingKeyVectors(t *testing.T) {
	for _, mk := range missingKeyVectors {
		t.Run(mk.name, func(t *testing.T) {
			data := readRefusedVector(t, mk.name)
			whole, err := hex.DecodeString(string(sharedHex(t, mk.pair)))
			if err != nil {
				t.Fatalf("decode the pair %s: %v", mk.pair, err)
			}
			want := referenceTree(t, mk.pair, whole)
			holder, ok := want.(map[string]any)
			for _, k := range mk.path[:len(mk.path)-1] {
				if holder, ok = holder[k].(map[string]any); !ok {
					break
				}
			}
			last := mk.path[len(mk.path)-1]
			if _, carried := holder[last]; !ok || !carried {
				t.Fatalf("the pair %s carries no %s, so the vector cannot be it with that key removed",
					mk.pair, strings.Join(mk.path, "."))
			}
			delete(holder, last)
			if got := referenceTree(t, mk.name, data); !reflect.DeepEqual(got, want) {
				t.Fatalf("the vector is not the pair %s with %s removed and nothing else changed:\n got: %v\nwant: %v",
					mk.pair, strings.Join(mk.path, "."), got, want)
			}

			refuses(t, "the plugin binding's DecodeCBOR", mk.want, func() error { return mk.plugin().DecodeCBOR(data) })
			refuses(t, "the plugin binding's DecodeCBORStrict", mk.want, func() error { return mk.plugin().DecodeCBORStrict(data) })
			if mk.compiler != nil {
				refuses(t, "the compiler's DecodeCBORStrict", mk.want, func() error { return mk.compiler().DecodeCBORStrict(data) })
			}
		})
	}
}

// sharedHex reads the hex body of a committed pair's binary form.
func sharedHex(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdataDir(t), name+".cbor.hex"))
	if err != nil {
		t.Fatalf("read the pair %s: %v", name, err)
	}
	return []byte(strings.TrimSuffix(string(raw), "\n"))
}

// readRefusedVector reads a refused vector, holding it to the hex golden shape.
func readRefusedVector(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdataDir(t), name+refusedSuffix))
	if err != nil {
		t.Fatalf("read refused vector %s: %v", name, err)
	}
	body, ok := strings.CutSuffix(string(raw), "\n")
	if !ok || strings.ContainsFunc(body, func(r rune) bool { return (r < '0' || r > '9') && (r < 'a' || r > 'f') }) {
		t.Fatalf("refused vector %s is not lowercase hex followed by one newline: %q", name, raw)
	}
	b, err := hex.DecodeString(body)
	if err != nil {
		t.Fatalf("decode refused vector %s: %v", name, err)
	}
	return b
}

// refuses runs one decode and asserts it refuses with an error carrying want and
// does not panic.
func refuses(t *testing.T, decoder string, want string, decode func() error) {
	t.Helper()
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("decode panicked rather than refusing: %v", r)
			}
		}()
		return decode()
	}()
	switch {
	case err == nil:
		t.Errorf("%s accepted a vector every decoder must refuse", decoder)
	case !strings.Contains(err.Error(), want):
		t.Errorf("%s refused it, but the error does not name the fault: got %q, want it to contain %q", decoder, err, want)
	}
}

// TestSuite_RefusedVectors calibrates each refused vector through the reference
// decoder, then holds both Go decoders of the shape, through both their decode
// entry points, to refusing it.
func TestSuite_RefusedVectors(t *testing.T) {
	registered := map[string]bool{}
	for _, rv := range refusedVectors {
		registered[rv.name] = true
		t.Run(rv.name, func(t *testing.T) {
			data := readRefusedVector(t, rv.name)

			var doc map[string]any
			if err := cbor.Unmarshal(data, &doc); err != nil {
				t.Fatalf("the reference decoder rejected the vector, so it is not well-formed CBOR and a refusal of it "+
					"proves nothing about the fault it is named for: %v", err)
			}
			entries, ok := doc["labels"].([]any)
			if !ok {
				t.Fatalf("the vector's labels are %T, not the array form, so it does not exercise the array form", doc["labels"])
			}
			if !rv.fault(entries) {
				t.Fatalf("the reference decoder does not find the fault %s is named for in its labels %v", rv.name, entries)
			}

			refuses(t, "the plugin binding's DecodeCBOR", rv.want, func() error {
				var v abi.MutatorNode
				return v.DecodeCBOR(data)
			})
			refuses(t, "the plugin binding's DecodeCBORStrict", rv.want, func() error {
				var v abi.MutatorNode
				return v.DecodeCBORStrict(data)
			})
			refuses(t, "the compiler's DecodeCBOR", rv.want, func() error {
				var v topology.MutatorNode
				return v.DecodeCBOR(data)
			})
			refuses(t, "the compiler's DecodeCBORStrict", rv.want, func() error {
				var v topology.MutatorNode
				return v.DecodeCBORStrict(data)
			})
		})
	}

	for _, mk := range missingKeyVectors {
		registered[mk.name] = true
	}

	// The refused vectors on disk are exactly the ones registered here and in the
	// missing-key table, read from the directory rather than listed, for the reason
	// the pair guard gives.
	entries, err := os.ReadDir(testdataDir(t))
	if err != nil {
		t.Fatalf("read the vector directory %s: %v", testdataDir(t), err)
	}
	onDisk := 0
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), refusedSuffix)
		if !ok || e.IsDir() {
			continue
		}
		onDisk++
		if !registered[name] {
			t.Errorf("refused vector %s is in the shared suite but registered by no assertion here", name)
		}
	}
	if onDisk == 0 {
		t.Fatalf("found no %s vectors under %s, so this check certifies nothing", refusedSuffix, testdataDir(t))
	}
}
