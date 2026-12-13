// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package parsersocket_test

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"maps"
	"slices"
	"testing"

	"github.com/BurntSushi/toml"
	abi "github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
	"go.yaml.in/yaml/v3"
	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/parsersocket"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/plugins/parsercore"
)

// guestSourcesPerFormat is how many drawn sources each format sends through its
// embedded guest. A guest invocation instantiates a Wasm module, so the count
// is held far below the rapid default.
const guestSourcesPerFormat = 20

// guestFormat is one embedded parser with its native core and a printer of
// valid sources. The printers are a deliberate near-duplicate of the ones in
// plugins/parsercore's own property test, which a test in another package
// cannot import: they print only a small drawn table, because here the
// property is the guest's agreement with its core, not the core's own value
// space.
type guestFormat struct {
	name  string
	core  func([]byte) abi.ParseOutput
	print func(t *rapid.T, table map[string]any) []byte
}

func printTableHCL(t *rapid.T, table map[string]any) []byte {
	file := hclwrite.NewEmptyFile()
	for _, name := range slices.Sorted(maps.Keys(table)) {
		switch v := table[name].(type) {
		case string:
			file.Body().SetAttributeValue(name, cty.StringVal(v))
		case int64:
			file.Body().SetAttributeValue(name, cty.NumberIntVal(v))
		case bool:
			file.Body().SetAttributeValue(name, cty.BoolVal(v))
		default:
			t.Fatalf("no HCL literal for %#v", v)
		}
	}
	return file.Bytes()
}

var guestFormats = []guestFormat{
	{"json", parsercore.ParseJSON, func(t *rapid.T, v map[string]any) []byte {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json encode: %v", err)
		}
		return raw
	}},
	{"jsonc", parsercore.ParseJSONC, func(t *rapid.T, v map[string]any) []byte {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json encode: %v", err)
		}
		return append([]byte("// drawn\n/* block */ "), raw...)
	}},
	{"yaml", parsercore.ParseYAML, func(t *rapid.T, v map[string]any) []byte {
		raw, err := yaml.Marshal(v)
		if err != nil {
			t.Fatalf("yaml encode: %v", err)
		}
		return raw
	}},
	{"toml", parsercore.ParseTOML, func(t *rapid.T, v map[string]any) []byte {
		var buf bytes.Buffer
		if err := toml.NewEncoder(&buf).Encode(v); err != nil {
			t.Fatalf("toml encode: %v", err)
		}
		return buf.Bytes()
	}},
	{"hcl", parsercore.ParseHCL, printTableHCL},
}

// guestCatalog is the embedded parser catalog with the JSON-with-comments
// parser added.
func guestCatalog() parsersocketResolver {
	cat := embeddedParserCatalog()
	cat.Plugins["parser/jsonc:0.0.0-test"] = types.Plugin{
		APIVersion: "aggrega.ai/v1beta1",
		Kind:       "Plugin",
		Metadata:   types.PluginMetadata{Name: "jsonc", Version: "0.0.0-test", PluginType: "parser"},
		Spec: types.PluginSpec{
			AbiVersion: "v1beta1",
			Parser:     &types.PluginParser{Capabilities: []string{"parse:jsonc"}},
			Exports:    []types.PluginExport{{Name: "parse"}},
			Runtime:    &types.PluginRuntime{MaxMemoryPages: 4096},
		},
	}
	return cat
}

// parsersocketResolver is what ParseArtifact resolves a format through.
type parsersocketResolver = parsersocket.ParserResolver

// requireGuestAgreesWithCore sends src through the embedded guest for the
// format and requires the guest's answer to equal the core's: the same tree
// bytes and the same diagnostics. A source the core refuses must reach the
// guest's halt diagnostic, never a failed call (a trap).
func requireGuestAgreesWithCore(t interface {
	Helper()
	Fatalf(string, ...any)
}, f guestFormat, src []byte) {
	t.Helper()
	want := f.core(src)
	got, err := parsersocket.ParseArtifact(context.Background(), guestCatalog(), embeddedParserLoader(), f.name, src, nil)
	if err != nil {
		t.Fatalf("%s: source %q: the guest call failed instead of answering: %v", f.name, src, err)
	}
	if !bytes.Equal(got.Tree, want.Tree) {
		t.Fatalf("%s: source %q\n guest tree: %s\n  core tree: %s", f.name, src, got.Tree, want.Tree)
	}
	gotDiags, _ := json.Marshal(got.Diagnostics)
	wantDiags, _ := json.Marshal(want.Diagnostics)
	if len(got.Diagnostics) == 0 && len(want.Diagnostics) == 0 {
		return
	}
	if !bytes.Equal(gotDiags, wantDiags) {
		t.Fatalf("%s: source %q\n guest diagnostics: %s\n  core diagnostics: %s", f.name, src, gotDiags, wantDiags)
	}
}

// TestEmbeddedParsersAgreeWithTheirCore draws guestSourcesPerFormat sources per
// format (the rapid check count is set to it for the test): a valid table
// printed by the format's own encoder, that source cut short or altered by a
// drawn byte, or a run of grammar punctuation. Each goes through
// parsersocket.ParseArtifact, and the guest's tree and diagnostics must equal
// the core's. The malformed HCL number literals that once crashed the core are
// sent to the HCL guest on their own: it answers with the halt diagnostic.
func TestEmbeddedParsersAgreeWithTheirCore(t *testing.T) {
	if f := flag.Lookup("rapid.checks"); f != nil {
		before := f.Value.String()
		if err := f.Value.Set("20"); err != nil {
			t.Fatalf("set the rapid check count: %v", err)
		}
		t.Cleanup(func() { _ = f.Value.Set(before) })
	}

	for _, f := range guestFormats {
		t.Run(f.name, func(t *testing.T) {
			rapid.Check(t, func(t *rapid.T) {
				var src []byte
				switch rapid.IntRange(0, 3).Draw(t, "source kind") {
				case 0, 1:
					n := rapid.IntRange(0, 3).Draw(t, "members")
					table := map[string]any{}
					for range n {
						name := rapid.StringMatching(`[a-zA-Z_][a-zA-Z0-9_]{0,5}`).Draw(t, "name")
						switch rapid.IntRange(0, 2).Draw(t, "kind") {
						case 0:
							table[name] = propgen.Key().Draw(t, "string")
						case 1:
							table[name] = rapid.Int64().Draw(t, "int")
						default:
							table[name] = rapid.Bool().Draw(t, "bool")
						}
					}
					src = f.print(t, table)
					if rapid.Bool().Draw(t, "cut") && len(src) > 0 {
						src = src[:rapid.IntRange(0, len(src)-1).Draw(t, "cut at")]
					} else if rapid.Bool().Draw(t, "altered") && len(src) > 0 {
						src = slices.Clone(src)
						src[rapid.IntRange(0, len(src)-1).Draw(t, "alter at")] = rapid.Byte().Draw(t, "byte")
					}
				case 2:
					src = []byte(rapid.StringOf(rapid.SampledFrom([]rune("{}[]:=,.\"/*#-\n 019aet"))).Draw(t, "punctuation"))
				default:
					src = rapid.SliceOf(rapid.Byte()).Draw(t, "bytes")
				}
				requireGuestAgreesWithCore(t, f, src)
			})
		})
	}

	t.Run("hcl malformed numbers", func(t *testing.T) {
		for _, src := range []string{"a = 1.5.5\n", "a = 1..5\n", "a = 1.5.5.5\n", "a = 1e5.5\n"} {
			requireGuestAgreesWithCore(t, guestFormats[4], []byte(src))
			got, err := parsersocket.ParseArtifact(context.Background(), guestCatalog(), embeddedParserLoader(), "hcl", []byte(src), nil)
			if err != nil {
				t.Fatalf("source %q: %v", src, err)
			}
			halted := false
			for _, d := range got.Diagnostics {
				halted = halted || d.Severity == abi.SeverityHalt
			}
			if !halted {
				t.Fatalf("source %q: the guest answered with no halt diagnostic: %+v", src, got.Diagnostics)
			}
		}
	})
}
