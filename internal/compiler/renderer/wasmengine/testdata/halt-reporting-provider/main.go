// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build wasip1

// Fixture halt-reporting-provider plugin for the Aggrega Wasm runtime, built with
// the standard Go toolchain for GOOS=wasip1.
//
// It is a conforming provider guest that reports findings at halt severity, so
// the host's halt for a render a guest reported as failed can be driven through a
// real guest. Both crossings that return files report the same findings: a
// render_node call and an assemble_boundary call each return no files, two
// findings at halt severity and one at warning severity, whatever input they are
// handed. A guest may report halt-severity findings on either crossing, so every
// part of the reply is one the contract admits.
//
// The render socket carries canonical CBOR in both directions. The guest
// hand-writes its reply rather than using the generated codec, so it builds inside
// this module with nothing but the Go toolchain and the plugin runtime binding. It
// reads nothing of its input.
//
// Build: GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o halt-reporting-provider.wasm ./
package main

import pdk "github.com/extism/go-pdk"

// The findings every reply carries. The tests driving this guest look for the
// same strings in the halt they read, so a change here is a change there.
const (
	firstHalt  = "the chart this node renders declares no name"
	secondHalt = "replicas must be at least 1"
	warning    = "the image tag is not pinned"
)

// providerDescriptor is the fixed describe() self-report: a provider that renders
// a sourced node and merges a dispatch group's output into one artifact.
const providerDescriptor = `{` +
	`"abi_version":"v1beta1",` +
	`"plugin_type":"provider",` +
	`"capabilities":["halt-reporting"],` +
	`"description":"Reports findings at halt severity from every render and assembly.",` +
	`"exports":[` +
	`{"name":"render_node","input_pattern":"b","description":"returns no files and two halt-severity findings"},` +
	`{"name":"assemble_boundary","input_pattern":"b","description":"returns no files and two halt-severity findings"}` +
	`],` +
	`"contract":{"input_kinds":{"sourced":true,"synthesized":false,"artifacts_standalone":false},` +
	`"boundary_assembly":"merge","reusable_instance":true}` +
	`}`

// diagnostic is one finding: its severity and its message.
type diagnostic struct {
	severity, message string
}

// findings is what every reply reports, in this order.
var findings = []diagnostic{
	{severity: "halt", message: firstHalt},
	{severity: "warn", message: warning},
	{severity: "halt", message: secondHalt},
}

// reply writes the reply both crossings return: an empty file list and the
// findings, as a CBOR map in canonical key order — the shorter key first, so
// files before diagnostics and message before severity.
func reply() []byte {
	out := appendHead(nil, majorMap, 2)
	out = appendText(out, "files")
	out = appendHead(out, majorArray, 0)
	out = appendText(out, "diagnostics")
	out = appendHead(out, majorArray, uint64(len(findings)))
	for _, d := range findings {
		out = appendHead(out, majorMap, 2)
		out = appendText(out, "message")
		out = appendText(out, d.message)
		out = appendText(out, "severity")
		out = appendText(out, d.severity)
	}
	return out
}

// The CBOR major types this guest writes.
const (
	majorText  = 3
	majorArray = 4
	majorMap   = 5
)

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

//go:wasmexport describe
func describe() int32 {
	pdk.OutputString(providerDescriptor)
	return 0
}

//go:wasmexport render_node
func render_node() int32 {
	pdk.Output(reply())
	return 0
}

//go:wasmexport assemble_boundary
func assemble_boundary() int32 {
	pdk.Output(reply())
	return 0
}

func main() {}
