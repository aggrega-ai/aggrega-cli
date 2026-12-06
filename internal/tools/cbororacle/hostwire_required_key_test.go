// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cbororacle_test

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	abi "github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	schemas "github.com/aggrega-ai/aggrega-schemas"
	cbor "github.com/fxamacker/cbor/v2"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/analyzer"
	frp "github.com/aggrega-ai/aggrega-cli/internal/compiler/featurerecipe_pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// A socket output that leaves out a key its shape requires is not that shape.
// Read leniently, the absent key decodes to its zero value — an empty verdict
// list, an empty file list — which is itself a legitimate answer, so an output
// missing its one mandatory key would read as a plugin that legitimately
// reported nothing. The strict entry points therefore refuse it, naming the key,
// exactly as they refuse a key the shape does not declare.

// strictBinary is a generated type's binary encoder and strict binary decoder.
type strictBinary interface {
	EncodeCBOR() ([]byte, error)
	DecodeCBORStrict([]byte) error
}

// strictText is a generated type's text encoder and strict text decoder. A type
// whose codec is generated beside a hand-written declaration carries the binary
// pair only.
type strictText interface {
	MarshalJSON() ([]byte, error)
	UnmarshalJSONStrict([]byte) error
}

// requiredKeyCase is one generated type, named by the generated file that holds
// its codec. value returns a fresh value whose every required key holds a
// well-formed value and whose optional keys are empty; schema is the published
// schema declaring the type, whose required list is the expectation.
type requiredKeyCase struct {
	file   string
	schema string
	value  func() strictBinary
}

// requiredKeyCases holds one row per generated codec file, each a socket output
// where the file declares one, so every strict entry point the generator emits is
// read against its own schema; the provider render family lists every output the
// host decodes, because each is decoded at its own call site.
var requiredKeyCases = []requiredKeyCase{
	{"policy_gen.go", schemas.WasmPolicyV1beta1, func() strictBinary { return &abi.PolicyOutput{} }},
	{"parse_gen.go", schemas.WasmParseV1beta1, func() strictBinary { return &abi.ParseOutput{Tree: json.RawMessage(`null`)} }},
	{"mutator_gen.go", schemas.WasmMutatorV1beta1, func() strictBinary { return &abi.MutatorOutput{} }},
	{"linter_gen.go", schemas.WasmLinterV1beta1, func() strictBinary { return &abi.LinterOutput{} }},
	{"annotationtransform_gen.go", schemas.WasmAnnotationTransformV1beta1, func() strictBinary { return &abi.AnnotationTransformOutput{} }},
	{"providerrender_gen.go", schemas.WasmProviderV1beta1, func() strictBinary { return &abi.RenderNodeOutput{} }},
	{"import_gen.go", schemas.WasmImportV1beta1, func() strictBinary { return &abi.ImportOutput{} }},
	{"import_gen.go", schemas.WasmImportV1beta1, func() strictBinary { return &abi.ImportInput{} }},
	{"frp_gen.go", schemas.WasmFrpStepV1beta1, func() strictBinary { return &abi.FRPStepOutput{} }},
	{"frp_gen.go", schemas.WasmFrpStepV1beta1, func() strictBinary { return &abi.PrecedingStep{} }},
	{"describe_gen.go", schemas.WasmDescribeV1beta1, func() strictBinary { return &abi.PluginDescriptor{} }},
	{"diagnostic_gen.go", schemas.WasmDiagnosticV1beta1, func() strictBinary { return &abi.Span{} }},
	{"cli_gen.go", schemas.WasmCliV1beta1, func() strictBinary { return &abi.CLIRunInput{} }},
	{"ir_gen.go", schemas.IRSchemaV1beta1, func() strictBinary { return &abi.Maintainer{} }},
	{"wasm_types_gen.go", schemas.WasmMutatorV1beta1, func() strictBinary { return &topology.MutatorOutput{} }},
	{"annotationtransform_host_gen.go", schemas.WasmAnnotationTransformV1beta1, func() strictBinary { return &pipeline.AnnotationTransformOutput{} }},
	{"linter_host_gen.go", schemas.WasmLinterV1beta1, func() strictBinary { return &validator.LinterOutput{} }},
	{"providerrender_host_gen.go", schemas.WasmProviderV1beta1, func() strictBinary { return &rendercore.RenderNodeOutput{} }},
	{"providerrender_host_gen.go", schemas.WasmProviderV1beta1, func() strictBinary { return &rendercore.ValidateNodeOutput{} }},
	{"providerrender_host_gen.go", schemas.WasmProviderV1beta1, func() strictBinary { return &rendercore.AssembleBoundaryOutput{} }},
	{"providerrender_host_gen.go", schemas.WasmProviderV1beta1, func() strictBinary { return &rendercore.CarveOutput{} }},
	{"providerrender_host_gen.go", schemas.WasmProviderV1beta1, func() strictBinary { return &rendercore.ReassembleOutput{} }},
	{"providerrender_host_gen.go", schemas.WasmProviderV1beta1, func() strictBinary { return &rendercore.LinkPublishOutput{} }},
	{"providerrender_host_gen.go", schemas.WasmProviderV1beta1, func() strictBinary { return &rendercore.LinkResolveOutput{} }},
	{"frp_host_gen.go", schemas.WasmFrpStepV1beta1, func() strictBinary { return &frp.FRPStepOutput{} }},
	{"frp_host_gen.go", schemas.WasmFrpStepV1beta1, func() strictBinary { return &frp.PrecedingStep{} }},
	{"describe_host_gen.go", schemas.WasmDescribeV1beta1, func() strictBinary { return &wasm.PluginDescriptor{} }},
	{"policy_host_gen.go", schemas.WasmPolicyV1beta1, func() strictBinary { return &analyzer.RenderedArtifact{} }},
	{"ir_host_gen.go", schemas.IRSchemaV1beta1, func() strictBinary { return &types.Maintainer{} }},
}

// TestDecodeGuestOutputCBOR_RefusesAMissingRequiredKey drives every row's
// encoding with each of its keys removed in turn. Removing a key the schema
// requires is refused at the socket-output decode boundary under the output-shape
// condition, and the codec's own refusal names the key; removing any other key
// decodes, as does the encoding with every key in place, so the check refuses
// exactly the absent required key and nothing an output may legitimately leave
// out. Where the type also carries the text codec, the same removal is refused
// there with the identical reason, because both encodings check one key set.
func TestDecodeGuestOutputCBOR_RefusesAMissingRequiredKey(t *testing.T) {
	t.Parallel()

	const export = "export_under_test"
	em, err := cbor.CoreDetEncOptions().EncMode()
	if err != nil {
		t.Fatalf("build the reference encoder: %v", err)
	}

	sawRequired, sawText := false, false
	for _, tc := range requiredKeyCases {
		typeName := reflect.TypeOf(tc.value()).Elem().Name()
		required := schemaRequired(t, tc.schema, typeName)
		if len(required) > 0 {
			sawRequired = true
		}
		_, hasText := tc.value().(strictText)
		if hasText {
			sawText = true
		}

		t.Run(tc.file+"/"+typeName, func(t *testing.T) {
			t.Parallel()

			whole, err := tc.value().EncodeCBOR()
			if err != nil {
				t.Fatalf("encode the fixture value: %v", err)
			}
			if err := wasm.DecodeGuestOutputCBOR(export, whole, tc.value()); err != nil {
				t.Fatalf("every required key is present and no optional one is, so the output is the "+
					"socket's shape and must decode: %v", err)
			}
			var keys map[string]cbor.RawMessage
			if err := cbor.Unmarshal(whole, &keys); err != nil {
				t.Fatalf("the reference decoder cannot read the generated encoding as a map: %v", err)
			}
			for _, key := range required {
				if _, ok := keys[key]; !ok {
					t.Fatalf("the generated encoding omits the required key %q, so this row cannot remove it", key)
				}
			}

			var textKeys map[string]json.RawMessage
			if hasText {
				wholeText, err := tc.value().(strictText).MarshalJSON()
				if err != nil {
					t.Fatalf("encode the fixture value as text: %v", err)
				}
				if err := json.Unmarshal(wholeText, &textKeys); err != nil {
					t.Fatalf("the text encoding is not an object: %v\n%s", err, wholeText)
				}
				if err := tc.value().(strictText).UnmarshalJSONStrict(wholeText); err != nil {
					t.Fatalf("every required key is present, so the text encoding must decode strictly: %v", err)
				}
			}

			for _, key := range slices.Sorted(maps.Keys(keys)) {
				payload, err := em.Marshal(without(keys, key))
				if err != nil {
					t.Fatalf("re-encode without %q: %v", key, err)
				}
				outErr := wasm.DecodeGuestOutputCBOR(export, payload, tc.value())
				if !slices.Contains(required, key) {
					if outErr != nil {
						t.Errorf("removing %q, which the shape does not require, must still decode: %v", key, outErr)
					}
					continue
				}
				if outErr == nil {
					t.Errorf("removing the required key %q decoded with no error; the output is not the "+
						"socket's shape and must be refused", key)
					continue
				}
				if !errors.Is(outErr, wasm.ErrWasmOutputShape()) {
					t.Errorf("removing %q is refused, but not under the output-shape condition: %v", key, outErr)
				}
				codecErr := tc.value().DecodeCBORStrict(payload)
				if codecErr == nil || !strings.Contains(codecErr.Error(), strconv.Quote(key)) {
					t.Errorf("the codec's refusal does not name the missing key %q: %v", key, codecErr)
					continue
				}
				if !hasText {
					continue
				}
				text, err := json.Marshal(without(textKeys, key))
				if err != nil {
					t.Fatalf("re-encode the text without %q: %v", key, err)
				}
				textErr := tc.value().(strictText).UnmarshalJSONStrict(text)
				if textErr == nil || textErr.Error() != codecErr.Error() {
					t.Errorf("the text encoding without %q is refused with %v, where the binary one is refused "+
						"with %v; both encodings check one key set and must refuse alike", key, textErr, codecErr)
				}
			}
		})
	}
	if !sawRequired || !sawText {
		t.Fatalf("no row declares a required key (%v) or no row carries the text codec (%v), so the table "+
			"proves nothing about the refusal it is for", !sawRequired, !sawText)
	}
}

// schemaRequired returns the required list the schema declares for def, failing
// the test when the schema does not declare def, so a row naming a type the
// schema does not hold is not read as one requiring nothing.
func schemaRequired(t *testing.T, schema, def string) []string {
	t.Helper()
	var doc struct {
		Defs map[string]struct {
			Required []string `json:"required"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal([]byte(schema), &doc); err != nil {
		t.Fatalf("decode the schema declaring %s: %v", def, err)
	}
	d, ok := doc.Defs[def]
	if !ok {
		t.Fatalf("the schema declares no %s", def)
	}
	return d.Required
}

// without returns a copy of m with key removed.
func without[V any](m map[string]V, key string) map[string]V {
	out := make(map[string]V, len(m))
	for k, v := range m {
		if k != key {
			out[k] = v
		}
	}
	return out
}
