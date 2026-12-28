// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build wasip1

// Fixture components-provider plugin for the Aggrega Wasm runtime, built with the
// standard Go toolchain for GOOS=wasip1.
//
// It is a provider guest whose self-report claims to sort its render into
// components, so the load gate's comparison of that claim against a Plugin
// entity, the entity generated from the guest's describe(), and a build handing
// it components can be driven with a real guest.
//
// The claim is honest. render_node renders a fixed set of two workloads, one file
// each:
//
//	api     app=example, tier=api
//	worker  app=example, tier=worker
//
// A selector is a comma-separated list of key=value requirements, all of which a
// workload's labels must meet; any other form fails the render. The selectors
// handed over therefore choose what the guest reports: "tier=api" matches one
// workload, "tier=none" none, and two components both selecting "app=example"
// share both. A workload no selector matches is reported as unassigned.
//
// Four selectors are reserved: each makes the report malformed in one way, so the
// host's handling of such a report can be driven. They have the key=value form,
// and no workload carries a "report" label, so they match nothing.
//
//	report=absent        no component_report at all
//	report=short         one count too few: the last one is left out
//	report=negative      -1 as the count of the component selecting it
//	report=missing-list  a component_report without its shared list
//
// The rest of the reply is as for any other selector. Selectors of several kinds
// apply together, except that report=absent leaves nothing for the others to
// change.
//
// A render handed components also writes one more file, received-components.txt,
// saying for each, in the order it arrived, its name and whether the input marked
// it sensitive. That lets a build read the mark as this guest received it.
//
// It reports one fact, "workloads", listing workload names: once for the whole
// node, and then, for each component in the order it arrived, once more carrying
// that component's name. Handed components, it returns a component_report with
// one count per component. Handed none, it returns neither the report nor any
// labelled fact. No text it returns quotes a selector or a label.
//
// The render socket carries canonical CBOR in both directions. The guest
// hand-writes its wire bytes rather than using the generated codec, so it builds
// inside this module with nothing but the Go toolchain and the plugin runtime
// binding: it reads the one key it needs, components, out of the input map, and
// writes the output map itself.
//
// Build: GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o components-provider.wasm ./
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	pdk "github.com/extism/go-pdk"
)

// providerDescriptor is the fixed describe() self-report: a stateless provider
// that renders a sourced node and sorts its render into components. The
// build-provenance version is stamped so a Plugin entity can be generated from it.
const providerDescriptor = `{` +
	`"abi_version":"v1beta1",` +
	`"plugin_type":"provider",` +
	`"capabilities":["components-example"],` +
	`"description":"Renders two fixed workloads and sorts them into the components it is handed.",` +
	`"exports":[{"name":"render_node","input_pattern":"b","description":"renders two fixed workloads and reports the components they fall in"}],` +
	`"contract":{"input_kinds":{"sourced":true,"synthesized":false,"artifacts_standalone":false},"boundary_assembly":"none",` +
	`"reusable_instance":true,"components":true},` +
	`"metadata":{"version":"1.0.0"}` +
	`}`

// workload is one thing this guest renders: its name, the labels a selector is
// matched against, and the file it is written to.
type workload struct {
	name, path, body string
	labels           map[string]string
}

// workloads is the fixed set every render produces.
var workloads = []workload{
	{name: "api", path: "api.yaml", body: "kind: Deployment\nname: api\n", labels: map[string]string{"app": "example", "tier": "api"}},
	{name: "worker", path: "worker.yaml", body: "kind: Deployment\nname: worker\n", labels: map[string]string{"app": "example", "tier": "worker"}},
}

// component is one selection the host hands over, and whether the input marked it
// sensitive.
type component struct {
	Name      string
	Selector  string
	Sensitive bool
}

// receivedComponentsPath is the file a render handed components writes its
// account of their marks to.
const receivedComponentsPath = "received-components.txt"

// The reserved selectors, each asking for one malformation of the report.
const (
	reportAbsent      = "report=absent"
	reportShort       = "report=short"
	reportNegative    = "report=negative"
	reportMissingList = "report=missing-list"
)

// outputFile is one returned output file.
type outputFile struct {
	path, body string
}

// matches reports whether a workload's labels meet every requirement of a
// selector. ok is false where the selector is not a list of key=value
// requirements.
func matches(selector string, labels map[string]string) (matched, ok bool) {
	matched = true
	for _, requirement := range strings.Split(selector, ",") {
		key, value, found := strings.Cut(strings.TrimSpace(requirement), "=")
		if !found || key == "" || strings.HasSuffix(key, "!") || strings.HasPrefix(value, "=") {
			return false, false
		}
		if got, has := labels[key]; !has || got != value {
			matched = false
		}
	}
	return matched, true
}

//go:wasmexport describe
func describe() int32 {
	pdk.OutputString(providerDescriptor)
	return 0
}

//go:wasmexport render_node
func render_node() int32 {
	components, err := componentsOf(pdk.Input())
	if err != nil {
		pdk.SetError(err)
		return 1
	}
	out, err := render(components)
	if err != nil {
		pdk.SetError(err)
		return 1
	}
	pdk.Output(out)
	return 0
}

// renderFact is one "workloads" fact: the component it is about, empty for the
// whole node, and the workload names.
type renderFact struct {
	component string
	names     []string
}

// render sorts the fixed workloads into the components and writes the reply as a
// CBOR map in canonical key order, the shorter key first.
func render(components []component) ([]byte, error) {
	all := []string{}
	for _, w := range workloads {
		all = append(all, w.name)
	}
	facts := []renderFact{{names: all}}
	counts := make([]int, len(components))
	holders := make([][]string, len(workloads))
	var absent, short, missingList bool
	negative := make([]bool, len(components))
	var received strings.Builder
	for i, c := range components {
		switch c.Selector {
		case reportAbsent:
			absent = true
		case reportShort:
			short = true
		case reportNegative:
			negative[i] = true
		case reportMissingList:
			missingList = true
		}
		fmt.Fprintf(&received, "components[%d] %s sensitive=%t\n", i, c.Name, c.Sensitive)

		names := []string{}
		for j, w := range workloads {
			matched, ok := matches(c.Selector, w.labels)
			if !ok {
				return nil, fmt.Errorf("components-provider: the selector of components[%d] is not a list of key=value requirements", i)
			}
			if matched {
				counts[i]++
				holders[j] = append(holders[j], c.Name)
				names = append(names, w.name)
			}
		}
		facts = append(facts, renderFact{component: c.Name, names: names})
	}

	files := []outputFile{}
	for _, w := range workloads {
		files = append(files, outputFile{path: w.path, body: w.body})
	}
	if len(components) > 0 {
		files = append(files, outputFile{path: receivedComponentsPath, body: received.String()})
	}
	reported := len(components) > 0 && !absent

	pairs := uint64(2)
	if reported {
		pairs++
	}
	out := appendHead(nil, majorMap, pairs)
	out = appendText(out, "files")
	out = appendHead(out, majorArray, uint64(len(files)))
	for _, f := range files {
		out = appendHead(out, majorMap, 2)
		out = appendText(out, "path")
		out = appendText(out, f.path)
		out = appendText(out, "content")
		out = append(appendHead(out, majorBytes, uint64(len(f.body))), f.body...)
	}
	out = appendText(out, "render_facts")
	out = appendHead(out, majorArray, uint64(len(facts)))
	for _, f := range facts {
		value, err := json.Marshal(f.names)
		if err != nil {
			return nil, err
		}
		fields := uint64(2)
		if f.component != "" {
			fields++
		}
		out = appendHead(out, majorMap, fields)
		out = appendText(out, "name")
		out = appendText(out, "workloads")
		out = appendText(out, "value")
		out = append(appendHead(out, majorBytes, uint64(len(value))), value...)
		if f.component != "" {
			out = appendText(out, "component")
			out = appendText(out, f.component)
		}
	}
	if !reported {
		return out, nil
	}

	var unassigned, shared []string
	for j, w := range workloads {
		switch {
		case len(holders[j]) == 0:
			unassigned = append(unassigned, "workload "+w.name)
		case len(holders[j]) > 1:
			shared = append(shared, "workload "+w.name+" (in "+strings.Join(holders[j], ", ")+")")
		}
	}
	out = appendText(out, "component_report")
	if missingList {
		out = appendHead(out, majorMap, 2)
	} else {
		out = appendHead(out, majorMap, 3)
		out = appendText(out, "shared")
		out = appendTexts(out, shared)
	}
	out = appendText(out, "matched")
	sent := len(counts)
	if short {
		sent--
	}
	out = appendHead(out, majorArray, uint64(sent))
	for i, n := range counts[:sent] {
		if negative[i] {
			// A negative integer's argument is its distance below -1.
			out = appendHead(out, majorNeg, 0)
			continue
		}
		out = appendHead(out, majorUint, uint64(n))
	}
	out = appendText(out, "unassigned")
	out = appendTexts(out, unassigned)
	return out, nil
}

// appendTexts appends a CBOR array of text strings.
func appendTexts(dst []byte, texts []string) []byte {
	dst = appendHead(dst, majorArray, uint64(len(texts)))
	for _, s := range texts {
		dst = appendText(dst, s)
	}
	return dst
}

// The CBOR major types this guest reads or writes.
const (
	majorUint   = 0
	majorNeg    = 1
	majorBytes  = 2
	majorText   = 3
	majorArray  = 4
	majorMap    = 5
	majorSimple = 7
)

var errNotARenderInput = errors.New("components-provider: the input is not a render_node payload")

// componentsOf reads the components list out of a render_node input map, skipping
// every other entry. An input carrying no components key carries none.
func componentsOf(data []byte) ([]component, error) {
	major, n, rest, err := readHead(data)
	if err != nil || major != majorMap {
		return nil, errNotARenderInput
	}
	for i := uint64(0); i < n; i++ {
		var key string
		if key, rest, err = readText(rest); err != nil {
			return nil, err
		}
		if key != "components" {
			if rest, err = skip(rest); err != nil {
				return nil, err
			}
			continue
		}
		var count uint64
		if major, count, rest, err = readHead(rest); err != nil || major != majorArray {
			return nil, errNotARenderInput
		}
		components := make([]component, 0, count)
		for j := uint64(0); j < count; j++ {
			var c component
			if c, rest, err = readComponent(rest); err != nil {
				return nil, err
			}
			components = append(components, c)
		}
		return components, nil
	}
	return nil, nil
}

// readComponent reads one component selection map: its name, its selector and its
// sensitivity mark, skipping any key it does not use.
func readComponent(data []byte) (component, []byte, error) {
	var c component
	major, n, rest, err := readHead(data)
	if err != nil || major != majorMap {
		return c, nil, errNotARenderInput
	}
	for i := uint64(0); i < n; i++ {
		var key string
		if key, rest, err = readText(rest); err != nil {
			return c, nil, err
		}
		switch key {
		case "name":
			c.Name, rest, err = readText(rest)
		case "selector":
			c.Selector, rest, err = readText(rest)
		case "sensitive":
			if len(rest) == 0 || (rest[0] != 0xf4 && rest[0] != 0xf5) {
				return c, nil, errNotARenderInput
			}
			c.Sensitive, rest = rest[0] == 0xf5, rest[1:]
		default:
			rest, err = skip(rest)
		}
		if err != nil {
			return c, nil, err
		}
	}
	return c, rest, nil
}

// appendHead appends a CBOR item head of the given major type and argument in
// its shortest form.
func appendHead(dst []byte, major byte, n uint64) []byte {
	m := major << 5
	switch {
	case n < 24:
		return append(dst, m|byte(n))
	case n <= 0xff:
		return append(dst, m|24, byte(n))
	case n <= 0xffff:
		return append(dst, m|25, byte(n>>8), byte(n))
	case n <= 0xffffffff:
		return append(dst, m|26, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	default:
		return append(dst, m|27, byte(n>>56), byte(n>>48), byte(n>>40), byte(n>>32),
			byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
}

// appendText appends s as a CBOR text string.
func appendText(dst []byte, s string) []byte {
	return append(appendHead(dst, majorText, uint64(len(s))), s...)
}

// readHead reads one definite-length item head and returns its major type, its
// argument and the bytes after the head. For a simple value or a float the
// argument is the additional information itself.
func readHead(data []byte) (byte, uint64, []byte, error) {
	if len(data) == 0 {
		return 0, 0, nil, errNotARenderInput
	}
	major, info := data[0]>>5, data[0]&0x1f
	data = data[1:]
	var size int
	switch {
	case info < 24:
		return major, uint64(info), data, nil
	case info == 24:
		size = 1
	case info == 25:
		size = 2
	case info == 26:
		size = 4
	case info == 27:
		size = 8
	default:
		return 0, 0, nil, errNotARenderInput
	}
	if len(data) < size {
		return 0, 0, nil, errNotARenderInput
	}
	var n uint64
	for _, b := range data[:size] {
		n = n<<8 | uint64(b)
	}
	return major, n, data[size:], nil
}

// readText reads one CBOR text string.
func readText(data []byte) (string, []byte, error) {
	major, n, rest, err := readHead(data)
	if err != nil || major != majorText || uint64(len(rest)) < n {
		return "", nil, errNotARenderInput
	}
	return string(rest[:n]), rest[n:], nil
}

// skip steps over one complete item of any kind a render_node input carries.
func skip(data []byte) ([]byte, error) {
	major, n, rest, err := readHead(data)
	if err != nil {
		return nil, err
	}
	switch major {
	case majorUint, majorNeg, majorSimple:
		return rest, nil
	case majorBytes, majorText:
		if uint64(len(rest)) < n {
			return nil, errNotARenderInput
		}
		return rest[n:], nil
	case majorArray, majorMap:
		items := n
		if major == majorMap {
			items = 2 * n
		}
		for i := uint64(0); i < items; i++ {
			if rest, err = skip(rest); err != nil {
				return nil, err
			}
		}
		return rest, nil
	default:
		return nil, errNotARenderInput
	}
}

func main() {}
