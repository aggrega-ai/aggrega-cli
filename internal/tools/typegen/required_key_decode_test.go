// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestBindingDecodersRefuseEveryRequiredKey reads the decoders every plugin
// binding target emits and holds each to refusing a payload that leaves out a key
// its shape requires, naming exactly the keys the schema requires — in Go, the
// binary decode worker; in TypeScript, the binary reader and the text decoder's
// key check. A compiler codec is held to the opposite: its worker keeps the
// lenient read, because the host reads a guest's output through the strict entry
// point, whose key check covers the top level.
//
// Reading the emitted source is what reaches every def. The shared refused
// vectors sample one shape per socket; a def they do not sample could drop a
// required key from its refusal, or name an optional one, and only this read
// would see it.
func TestBindingDecodersRefuseEveryRequiredKey(t *testing.T) {
	checked, refusing := 0, 0
	for outFile, tgt := range codecTargets {
		if tgt.schema == "" || !(tgt.lang == "" || tgt.lang == "go" || tgt.lang == "ts") {
			continue
		}
		t.Run(outFile, func(t *testing.T) {
			src, err := generateFor(outFile)
			if err != nil {
				t.Fatalf("generate %s: %v", outFile, err)
			}
			body := string(src)
			root, err := decodeNode(json.RawMessage(tgt.schema))
			if err != nil {
				t.Fatalf("decode schema %s: %v", tgt.schemaFile, err)
			}
			defs := root.defs
			if tgt.lang == "ts" {
				defs = expandInlineObjects(defs)
			}
			for _, d := range defs {
				if !tgt.emitsDef(d.name) || tsDefValueOf(d.node).isValue() {
					continue
				}
				var required []string
				for _, f := range resolveCodecFields(d.name, d.node, tgt.vocabulary) {
					if f.required {
						required = append(required, f.key)
					}
				}
				checked++
				if len(required) > 0 {
					refusing++
				}
				if tgt.lang == "ts" {
					checkTSRefusals(t, outFile, body, d.name, required, tgt.emitsCBOR())
					continue
				}
				if !tgt.emitsCBOR() {
					continue
				}
				worker, ok := funcBody(body, "func (t *"+d.name+") decodeCBOR(dec *cborDec) error {")
				if !ok {
					t.Errorf("%s emits no decodeCBOR worker for %s", outFile, d.name)
					continue
				}
				refused, _ := refusedKeyList(worker, "for i, k := range [...]string{")
				if !tgt.isPluginBinding() {
					if refused != nil || strings.Contains(worker, "carried") {
						t.Errorf("%s is a compiler codec, but its decode worker for %s refuses an absent key "+
							"%v; the host's refusal is its strict entry point's, at the top level", outFile, d.name, refused)
					}
					continue
				}
				if !slices.Equal(refused, required) {
					t.Errorf("%s: the binding's decode worker for %s refuses an absence of %v, where the schema "+
						"requires %v", outFile, d.name, refused, required)
				}
				for i, k := range required {
					if arm := "case " + strconv.Quote(k) + ":\n\t\t\tcarried[" + strconv.Itoa(i) + "] = true\n"; !strings.Contains(worker, arm) {
						t.Errorf("%s: the binding's decode worker for %s does not mark %q carried in its own case "+
							"arm, so the refusal cannot see it arrive", outFile, d.name, k)
					}
				}
			}
		})
	}
	if checked == 0 || refusing == 0 {
		t.Fatalf("checked %d defs, %d of them requiring a key, so this gate measured nothing", checked, refusing)
	}
}

// checkTSRefusals holds one TypeScript def's decoders to refusing an absent
// required key: the binary reader names the schema's required keys once the map
// is read, and the text decoder runs a key check that names them too. A def
// requiring nothing carries neither refusal.
func checkTSRefusals(t *testing.T, outFile, body, name string, required []string, binary bool) {
	t.Helper()
	if binary {
		reader, ok := funcBody(body, "export function decodeCBOR"+name+"From(dec: CborDec): "+name+" {")
		if !ok {
			t.Errorf("%s emits no binary reader for %s", outFile, name)
		} else if refused, _ := refusedKeyList(reader, "requireKeys(o, ["); !slices.Equal(refused, required) {
			t.Errorf("%s: the binary reader for %s refuses an absence of %v, where the schema requires %v",
				outFile, name, refused, required)
		}
	}
	decode, ok := funcBody(body, "export function decode"+name+"(data: string): "+name+" {")
	if !ok {
		t.Errorf("%s emits no text decoder for %s", outFile, name)
		return
	}
	check, hasCheck := funcBody(body, "function "+tsKeyCheckName(name)+"(o: any): void {")
	if len(required) == 0 {
		if hasCheck && strings.Contains(check, "requireKeys(") {
			t.Errorf("%s: the text key check for %s requires a key the schema does not", outFile, name)
		}
		return
	}
	if !hasCheck || !strings.Contains(decode, tsKeyCheckName(name)+"(o);") {
		t.Errorf("%s: the text decoder for %s runs no key check, so it hands its reader a value missing %v",
			outFile, name, required)
		return
	}
	if refused, _ := refusedKeyList(check, "requireKeys(o, ["); !slices.Equal(refused, required) {
		t.Errorf("%s: the text key check for %s refuses an absence of %v, where the schema requires %v",
			outFile, name, refused, required)
	}
}

// refusedKeyList reads the quoted keys of the list that opens at the first
// occurrence of open in body and runs to the next closing bracket or brace, or
// reports false where body carries no such list.
func refusedKeyList(body, open string) ([]string, bool) {
	i := strings.Index(body, open)
	if i < 0 {
		return nil, false
	}
	rest := body[i+len(open):]
	end := strings.IndexAny(rest, "]}")
	if end < 0 {
		return nil, false
	}
	return quotedLiterals(rest[:end]), true
}
