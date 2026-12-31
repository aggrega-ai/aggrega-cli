// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasm

import (
	"context"
	"strings"
	"testing"
	"time"
)

// growLoopWasm is a real wasm32 module built by wat2wasm from a WAT source that
// imports nothing (so it passes the WASI/import firewall) and exports a "grow"
// function which grows linear memory one page at a time and stores into each
// freshly-added page. Under a memory cap, memory.grow returns -1 once the cap is
// reached; the subsequent store into the (non-existent) page is out-of-bounds and
// traps. It is a toolchain-produced binary used to prove the loader's memory cap
// is actually enforced by the runtime at Call time. The WAT source:
//
//	(module
//	  (memory (export "memory") 1)
//	  (func (export "grow") (result i32)
//	    (local $base i32)
//	    (loop $l
//	      (local.set $base (i32.mul (memory.grow (i32.const 1)) (i32.const 65536)))
//	      (i32.store (local.get $base) (i32.const 1))
//	      (br $l))
//	    (i32.const 0)))
var growLoopWasm = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x01, 0x05, 0x01, 0x60, 0x00, 0x01, 0x7f, 0x03,
	0x02, 0x01, 0x00, 0x05, 0x03, 0x01, 0x00, 0x01, 0x07, 0x11, 0x02, 0x06, 0x6d, 0x65, 0x6d, 0x6f,
	0x72, 0x79, 0x02, 0x00, 0x04, 0x67, 0x72, 0x6f, 0x77, 0x00, 0x00, 0x0a, 0x1f, 0x01, 0x1d, 0x01,
	0x01, 0x7f, 0x03, 0x40, 0x41, 0x01, 0x40, 0x00, 0x41, 0x80, 0x80, 0x04, 0x6c, 0x21, 0x00, 0x20,
	0x00, 0x41, 0x01, 0x36, 0x02, 0x00, 0x0c, 0x00, 0x0b, 0x41, 0x00, 0x0b,
}

// chunkGrowLoopWasm is growLoopWasm growing ten pages at a time, built by
// wat2wasm from a WAT source that imports nothing. From its one initial page a
// cap that is not one more than a multiple of ten refuses the last growth whole,
// so the guest traps with its memory standing under the cap. The WAT source:
//
//	(module
//	  (memory (export "memory") 1)
//	  (func (export "grow") (result i32)
//	    (local $base i32)
//	    (loop $l
//	      (local.set $base (i32.mul (memory.grow (i32.const 10)) (i32.const 65536)))
//	      (i32.store (local.get $base) (i32.const 1))
//	      (br $l))
//	    (i32.const 0)))
var chunkGrowLoopWasm = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x01, 0x05, 0x01, 0x60, 0x00, 0x01, 0x7f, 0x03,
	0x02, 0x01, 0x00, 0x05, 0x03, 0x01, 0x00, 0x01, 0x07, 0x11, 0x02, 0x06, 0x6d, 0x65, 0x6d, 0x6f,
	0x72, 0x79, 0x02, 0x00, 0x04, 0x67, 0x72, 0x6f, 0x77, 0x00, 0x00, 0x0a, 0x1f, 0x01, 0x1d, 0x01,
	0x01, 0x7f, 0x03, 0x40, 0x41, 0x0a, 0x40, 0x00, 0x41, 0x80, 0x80, 0x04, 0x6c, 0x21, 0x00, 0x20,
	0x00, 0x41, 0x01, 0x36, 0x02, 0x00, 0x0c, 0x00, 0x0b, 0x41, 0x00, 0x0b,
}

// growThenTrapWasm is built by wat2wasm from a WAT source that imports nothing: it
// grows its memory to 32 pages and traps. The WAT source:
//
//	(module
//	  (memory (export "memory") 1)
//	  (func (export "run") (result i32)
//	    (drop (memory.grow (i32.const 31)))
//	    unreachable))
var growThenTrapWasm = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x01, 0x05, 0x01, 0x60, 0x00, 0x01, 0x7f, 0x03,
	0x02, 0x01, 0x00, 0x05, 0x03, 0x01, 0x00, 0x01, 0x07, 0x10, 0x02, 0x06, 0x6d, 0x65, 0x6d, 0x6f,
	0x72, 0x79, 0x02, 0x00, 0x03, 0x72, 0x75, 0x6e, 0x00, 0x00, 0x0a, 0x0a, 0x01, 0x08, 0x00, 0x41,
	0x1f, 0x40, 0x00, 0x1a, 0x00, 0x0b,
}

// growThenExitWasm is built by wat2wasm: it grows its memory to 32 pages and ends
// through proc_exit, which closes the module. The WAT source:
//
//	(module
//	  (import "wasi_snapshot_preview1" "proc_exit" (func $exit (param i32)))
//	  (memory (export "memory") 1)
//	  (func (export "run") (result i32)
//	    (drop (memory.grow (i32.const 31)))
//	    (call $exit (i32.const 1))
//	    (i32.const 0)))
var growThenExitWasm = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x01, 0x09, 0x02, 0x60, 0x01, 0x7f, 0x00, 0x60,
	0x00, 0x01, 0x7f, 0x02, 0x24, 0x01, 0x16, 0x77, 0x61, 0x73, 0x69, 0x5f, 0x73, 0x6e, 0x61, 0x70,
	0x73, 0x68, 0x6f, 0x74, 0x5f, 0x70, 0x72, 0x65, 0x76, 0x69, 0x65, 0x77, 0x31, 0x09, 0x70, 0x72,
	0x6f, 0x63, 0x5f, 0x65, 0x78, 0x69, 0x74, 0x00, 0x00, 0x03, 0x02, 0x01, 0x01, 0x05, 0x03, 0x01,
	0x00, 0x01, 0x07, 0x10, 0x02, 0x06, 0x6d, 0x65, 0x6d, 0x6f, 0x72, 0x79, 0x02, 0x00, 0x03, 0x72,
	0x75, 0x6e, 0x00, 0x01, 0x0a, 0x0f, 0x01, 0x0d, 0x00, 0x41, 0x1f, 0x40, 0x00, 0x1a, 0x41, 0x01,
	0x10, 0x00, 0x41, 0x00, 0x0b,
}

// growThenReportWasm is built by wat2wasm: it grows its memory to 40 pages, sets
// the error "boom" through the Extism ABI and returns. The WAT source:
//
//	(module
//	  (import "extism:host/env" "alloc" (func $alloc (param i64) (result i64)))
//	  (import "extism:host/env" "store_u8" (func $store (param i64 i32)))
//	  (import "extism:host/env" "error_set" (func $error (param i64)))
//	  (memory (export "memory") 1)
//	  (func (export "run") (result i32)
//	    (local $msg i64)
//	    (drop (memory.grow (i32.const 39)))
//	    (local.set $msg (call $alloc (i64.const 4)))
//	    (call $store (local.get $msg) (i32.const 98))
//	    (call $store (i64.add (local.get $msg) (i64.const 1)) (i32.const 111))
//	    (call $store (i64.add (local.get $msg) (i64.const 2)) (i32.const 111))
//	    (call $store (i64.add (local.get $msg) (i64.const 3)) (i32.const 109))
//	    (call $error (local.get $msg))
//	    (i32.const 1)))
var growThenReportWasm = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x01, 0x13, 0x04, 0x60, 0x01, 0x7e, 0x01, 0x7e,
	0x60, 0x02, 0x7e, 0x7f, 0x00, 0x60, 0x01, 0x7e, 0x00, 0x60, 0x00, 0x01, 0x7f, 0x02, 0x50, 0x03,
	0x0f, 0x65, 0x78, 0x74, 0x69, 0x73, 0x6d, 0x3a, 0x68, 0x6f, 0x73, 0x74, 0x2f, 0x65, 0x6e, 0x76,
	0x05, 0x61, 0x6c, 0x6c, 0x6f, 0x63, 0x00, 0x00, 0x0f, 0x65, 0x78, 0x74, 0x69, 0x73, 0x6d, 0x3a,
	0x68, 0x6f, 0x73, 0x74, 0x2f, 0x65, 0x6e, 0x76, 0x08, 0x73, 0x74, 0x6f, 0x72, 0x65, 0x5f, 0x75,
	0x38, 0x00, 0x01, 0x0f, 0x65, 0x78, 0x74, 0x69, 0x73, 0x6d, 0x3a, 0x68, 0x6f, 0x73, 0x74, 0x2f,
	0x65, 0x6e, 0x76, 0x09, 0x65, 0x72, 0x72, 0x6f, 0x72, 0x5f, 0x73, 0x65, 0x74, 0x00, 0x02, 0x03,
	0x02, 0x01, 0x03, 0x05, 0x03, 0x01, 0x00, 0x01, 0x07, 0x10, 0x02, 0x06, 0x6d, 0x65, 0x6d, 0x6f,
	0x72, 0x79, 0x02, 0x00, 0x03, 0x72, 0x75, 0x6e, 0x00, 0x03, 0x0a, 0x3c, 0x01, 0x3a, 0x01, 0x01,
	0x7e, 0x41, 0x27, 0x40, 0x00, 0x1a, 0x42, 0x04, 0x10, 0x00, 0x21, 0x00, 0x20, 0x00, 0x41, 0xe2,
	0x00, 0x10, 0x01, 0x20, 0x00, 0x42, 0x01, 0x7c, 0x41, 0xef, 0x00, 0x10, 0x01, 0x20, 0x00, 0x42,
	0x02, 0x7c, 0x41, 0xef, 0x00, 0x10, 0x01, 0x20, 0x00, 0x42, 0x03, 0x7c, 0x41, 0xed, 0x00, 0x10,
	0x01, 0x20, 0x00, 0x10, 0x02, 0x41, 0x01, 0x0b,
}

// reportThenTrapWasm is growThenReportWasm trapping after it sets its error. The WAT source:
//
//	(module
//	  (import "extism:host/env" "alloc" (func $alloc (param i64) (result i64)))
//	  (import "extism:host/env" "store_u8" (func $store (param i64 i32)))
//	  (import "extism:host/env" "error_set" (func $error (param i64)))
//	  (memory (export "memory") 1)
//	  (func (export "run") (result i32)
//	    (local $msg i64)
//	    (drop (memory.grow (i32.const 39)))
//	    (local.set $msg (call $alloc (i64.const 4)))
//	    (call $store (local.get $msg) (i32.const 98))
//	    (call $store (i64.add (local.get $msg) (i64.const 1)) (i32.const 111))
//	    (call $store (i64.add (local.get $msg) (i64.const 2)) (i32.const 111))
//	    (call $store (i64.add (local.get $msg) (i64.const 3)) (i32.const 109))
//	    (call $error (local.get $msg))
//	    unreachable))
var reportThenTrapWasm = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x01, 0x13, 0x04, 0x60, 0x01, 0x7e, 0x01, 0x7e,
	0x60, 0x02, 0x7e, 0x7f, 0x00, 0x60, 0x01, 0x7e, 0x00, 0x60, 0x00, 0x01, 0x7f, 0x02, 0x50, 0x03,
	0x0f, 0x65, 0x78, 0x74, 0x69, 0x73, 0x6d, 0x3a, 0x68, 0x6f, 0x73, 0x74, 0x2f, 0x65, 0x6e, 0x76,
	0x05, 0x61, 0x6c, 0x6c, 0x6f, 0x63, 0x00, 0x00, 0x0f, 0x65, 0x78, 0x74, 0x69, 0x73, 0x6d, 0x3a,
	0x68, 0x6f, 0x73, 0x74, 0x2f, 0x65, 0x6e, 0x76, 0x08, 0x73, 0x74, 0x6f, 0x72, 0x65, 0x5f, 0x75,
	0x38, 0x00, 0x01, 0x0f, 0x65, 0x78, 0x74, 0x69, 0x73, 0x6d, 0x3a, 0x68, 0x6f, 0x73, 0x74, 0x2f,
	0x65, 0x6e, 0x76, 0x09, 0x65, 0x72, 0x72, 0x6f, 0x72, 0x5f, 0x73, 0x65, 0x74, 0x00, 0x02, 0x03,
	0x02, 0x01, 0x03, 0x05, 0x03, 0x01, 0x00, 0x01, 0x07, 0x10, 0x02, 0x06, 0x6d, 0x65, 0x6d, 0x6f,
	0x72, 0x79, 0x02, 0x00, 0x03, 0x72, 0x75, 0x6e, 0x00, 0x03, 0x0a, 0x3b, 0x01, 0x39, 0x01, 0x01,
	0x7e, 0x41, 0x27, 0x40, 0x00, 0x1a, 0x42, 0x04, 0x10, 0x00, 0x21, 0x00, 0x20, 0x00, 0x41, 0xe2,
	0x00, 0x10, 0x01, 0x20, 0x00, 0x42, 0x01, 0x7c, 0x41, 0xef, 0x00, 0x10, 0x01, 0x20, 0x00, 0x42,
	0x02, 0x7c, 0x41, 0xef, 0x00, 0x10, 0x01, 0x20, 0x00, 0x42, 0x03, 0x7c, 0x41, 0xed, 0x00, 0x10,
	0x01, 0x20, 0x00, 0x10, 0x02, 0x00, 0x0b,
}

// noMemoryWasm is built by wat2wasm from a WAT source that imports nothing and
// defines no memory: it traps. The WAT source:
//
//	(module
//	  (func (export "run") (result i32)
//	    unreachable))
var noMemoryWasm = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x01, 0x05, 0x01, 0x60, 0x00, 0x01, 0x7f, 0x03,
	0x02, 0x01, 0x00, 0x07, 0x07, 0x01, 0x03, 0x72, 0x75, 0x6e, 0x00, 0x00, 0x0a, 0x05, 0x01, 0x03,
	0x00, 0x00, 0x0b,
}

// spinLoopWasm is a real wasm32 module built by wat2wasm from a WAT source that
// imports nothing and exports a "spin" function whose body is an unconditional
// infinite loop. It is used to prove the loader's per-call execution ceiling is
// actually enforced by the runtime: a capped Call cancels the spinning guest. The
// WAT source:
//
//	(module
//	  (memory (export "memory") 1)
//	  (func (export "spin") (result i32)
//	    (loop $l (br $l))
//	    (i32.const 0)))
var spinLoopWasm = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x01, 0x05, 0x01, 0x60, 0x00, 0x01, 0x7f, 0x03,
	0x02, 0x01, 0x00, 0x05, 0x03, 0x01, 0x00, 0x01, 0x07, 0x11, 0x02, 0x06, 0x6d, 0x65, 0x6d, 0x6f,
	0x72, 0x79, 0x02, 0x00, 0x04, 0x73, 0x70, 0x69, 0x6e, 0x00, 0x00, 0x0a, 0x0b, 0x01, 0x09, 0x00,
	0x03, 0x40, 0x0c, 0x00, 0x0b, 0x41, 0x00, 0x0b,
}

// trapWasm is a real wasm32 module, written by hand from a WAT source that
// imports nothing, exporting a "trap" function whose body is unreachable: it
// traps with its memory far below any cap. The WAT source:
//
//	(module
//	  (memory (export "memory") 1)
//	  (func (export "trap") (result i32)
//	    unreachable))
var trapWasm = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x01, 0x05, 0x01, 0x60, 0x00, 0x01, 0x7f, 0x03,
	0x02, 0x01, 0x00, 0x05, 0x03, 0x01, 0x00, 0x01, 0x07, 0x11, 0x02, 0x06, 0x6d, 0x65, 0x6d, 0x6f,
	0x72, 0x79, 0x02, 0x00, 0x04, 0x74, 0x72, 0x61, 0x70, 0x00, 0x00, 0x0a, 0x05, 0x01, 0x03, 0x00,
	0x00, 0x0b,
}

// memoryTrapCapPages is the memory cap used by the memory-trap proof. The Extism
// runtime injects its own linear memory with a 16-page minimum, so a cap below 16
// is rejected at instantiation; 16 is the smallest cap that loads, which means
// the grow-loop guest runs and traps at Call time on its first out-of-bounds
// store rather than failing earlier at load. That makes 16 the cap that proves a
// genuine runtime memory trap on a successfully-loaded plugin.
const memoryTrapCapPages uint32 = 16

// TestLoaderEnforcesMemoryCapTrapsAtCall proves the loader's memory cap is
// enforced by the runtime: a plugin loaded with an explicit small cap that grows
// memory past the cap traps at Call time. The trap surfaces as a non-nil error
// from Plugin.Call wrapping the runtime's out-of-bounds memory access; the host
// does not silently let the guest exceed its memory ceiling.
func TestLoaderEnforcesMemoryCapTrapsAtCall(t *testing.T) {
	loader := &Loader{}
	plugin, err := loader.Load(context.Background(), PluginSpec{
		Name:           "grow-loop",
		Bytes:          growLoopWasm,
		MaxMemoryPages: memoryTrapCapPages,
	})
	if err != nil {
		t.Fatalf("Load with an explicit memory cap should succeed at the runtime's 16-page floor; got %v", err)
	}
	defer plugin.Close(context.Background())

	_, callErr := plugin.Call(context.Background(), "grow", nil)
	if callErr == nil {
		t.Fatalf("a guest growing memory past its cap must trap; Call returned nil error")
	}
	// The halt states the one fact the host sees, the memory at its limit, and
	// how to raise the limit if that is the cause; it never claims the cause.
	const wantHead = `plugin "grow-loop" call to grow failed with its memory at its 16-page limit (1 MiB); ` +
		"a plugin that needs more memory raises spec.runtime.maxMemoryPages in its Plugin entity, " +
		"and a workspace raises it for a plugin it does not author with a plugins.runtime entry in .aggrega-config.yaml: "
	if !strings.HasPrefix(callErr.Error(), wantHead) {
		t.Fatalf("Call error =\n  %v\nwant it to begin\n  %s", callErr, wantHead)
	}
}

// TestLoaderReadsTheGuestsOwnMemoryAfterAFailedCall proves the memory clause
// states where the guest's own linear memory stood. Both caps here are above the
// 16 pages the Extism runtime's separate memory stands at, so that memory can
// stand in for neither figure. A guest whose memory reached the cap is told it
// stands at the limit. A guest refused a growth that would have passed the cap
// still stands under it, and is told the size it stood at and the limit.
func TestLoaderReadsTheGuestsOwnMemoryAfterAFailedCall(t *testing.T) {
	for _, tc := range []struct {
		name  string
		guest []byte
		stood string
	}{
		{name: "reaches-cap", guest: growLoopWasm, stood: "its 64-page limit"},
		{name: "refused-below-cap", guest: chunkGrowLoopWasm, stood: "61 pages of its 64-page limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loader := &Loader{}
			plugin, err := loader.Load(context.Background(), PluginSpec{Name: tc.name, Bytes: tc.guest,
				MaxMemoryPages: 64})
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			defer plugin.Close(context.Background())
			_, callErr := plugin.Call(context.Background(), "grow", nil)
			if callErr == nil {
				t.Fatalf("a guest growing memory past its cap must trap; Call returned nil error")
			}
			wantHead := `plugin "` + tc.name + `" call to grow failed with its memory at ` + tc.stood + ` (4 MiB); ` +
				"a plugin that needs more memory raises spec.runtime.maxMemoryPages in its Plugin entity, "
			if !strings.HasPrefix(callErr.Error(), wantHead) {
				t.Fatalf("Call error =\n  %v\nwant it to begin\n  %s", callErr, wantHead)
			}
		})
	}
}

// TestLoaderMemoryClauseFollowsHowTheCallFailed pins where the memory clause
// appears. A guest that traps or exits is told at half of its cap or more. A
// guest that ran to its end and reported an error of its own is told only with
// its memory at the cap. A guest that defines no memory is told nothing: the
// Extism runtime's 16 pages are not its own.
func TestLoaderMemoryClauseFollowsHowTheCallFailed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		guest []byte
		cap   uint32
		// stood is what the clause says of the memory, empty where the error
		// must carry no clause.
		stood string
		// reported marks a call whose error must be the guest's own and no more.
		reported bool
	}{
		{name: "trap-at-half", guest: growThenTrapWasm, cap: 64, stood: "32 pages of its 64-page limit (4 MiB)"},
		{name: "trap-below-half", guest: growThenTrapWasm, cap: 65},
		{name: "exit", guest: growThenExitWasm, cap: 64, stood: "32 pages of its 64-page limit (4 MiB)"},
		{name: "reports-below-cap", guest: growThenReportWasm, cap: 64, reported: true},
		{name: "reports-at-cap", guest: growThenReportWasm, cap: 40, stood: "its 40-page limit (2 MiB)"},
		{name: "reports-then-traps", guest: reportThenTrapWasm, cap: 64, stood: "40 pages of its 64-page limit (4 MiB)"},
		{name: "no-memory", guest: noMemoryWasm, cap: 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loader := &Loader{}
			plugin, err := loader.Load(context.Background(), PluginSpec{Name: tc.name, Bytes: tc.guest,
				MaxMemoryPages: tc.cap})
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			defer plugin.Close(context.Background())
			_, callErr := plugin.Call(context.Background(), "run", nil)
			if callErr == nil {
				t.Fatalf("Call returned nil error")
			}
			bare := `wasm: plugin "` + tc.name + `" call to run: `
			switch {
			case tc.reported:
				if callErr.Error() != bare+"boom" {
					t.Fatalf("Call error = %v, want the guest's own message alone", callErr)
				}
			case tc.stood == "":
				if !strings.HasPrefix(callErr.Error(), bare) {
					t.Fatalf("Call error = %v, want the runtime's error without a memory clause", callErr)
				}
			default:
				wantHead := `plugin "` + tc.name + `" call to run failed with its memory at ` + tc.stood +
					"; a plugin that needs more memory "
				if !strings.HasPrefix(callErr.Error(), wantHead) {
					t.Fatalf("Call error =\n  %v\nwant it to begin\n  %s", callErr, wantHead)
				}
			}
		})
	}
}

// TestLoaderAddsNoMemoryClauseToATrapBelowItsCap proves the memory clause
// appears only where its fact holds: a guest that traps with its memory under
// half of the cap keeps the runtime's own error.
func TestLoaderAddsNoMemoryClauseToATrapBelowItsCap(t *testing.T) {
	loader := &Loader{}
	plugin, err := loader.Load(context.Background(), PluginSpec{Name: "trap", Bytes: trapWasm,
		MaxMemoryPages: 1024})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer plugin.Close(context.Background())
	_, callErr := plugin.Call(context.Background(), "trap", nil)
	if callErr == nil {
		t.Fatalf("an unreachable guest must trap; Call returned nil error")
	}
	if strings.Contains(callErr.Error(), "page limit") || !strings.HasPrefix(callErr.Error(),
		`wasm: plugin "trap" call to trap: `) {
		t.Fatalf("Call error = %v, want the runtime's error without a memory clause", callErr)
	}
}

// TestLoaderEnforcesTimeoutCancelsSpinningCall proves the loader's per-call
// ceiling still bites where it must: a plugin loaded with a small ceiling whose
// export spins forever — calling no host function, so every millisecond it burns
// is its own — is cancelled. The proof asserts the Call returns an error WITHIN a
// generous outer deadline; it does not assert exact timing, only that the
// cancellation fires before the test's own deadline. A Call that never returned
// would block the test until the outer deadline turned the hang into a loud
// failure. The deadline is wall time, while on Linux the ceiling is spent in the
// thread's processor time, so a thread the host starves reaches its ceiling that
// much later in wall time; the deadline allows for that, and only a hang meets it.
//
// It is one half of a pair. This half would still pass if the ceiling charged
// every kind of time indiscriminately, and
// TestParseSourceProbe_HostTimeDoesNotSpendTheGuestCeiling is the other half,
// where a guest waiting on a slow HOST call is NOT cancelled. Neither alone pins
// the distinction the ceiling draws; together they do.
func TestLoaderEnforcesTimeoutCancelsSpinningCall(t *testing.T) {
	const callTimeoutMs = 50
	const outerDeadline = 2 * time.Minute

	loader := &Loader{}
	plugin, err := loader.Load(context.Background(), PluginSpec{
		Name:      "spin-loop",
		Bytes:     spinLoopWasm,
		TimeoutMs: callTimeoutMs,
	})
	if err != nil {
		t.Fatalf("Load with an explicit timeout should succeed; got %v", err)
	}
	defer plugin.Close(context.Background())

	done := make(chan error, 1)
	go func() {
		_, callErr := plugin.Call(context.Background(), "spin", nil)
		done <- callErr
	}()

	select {
	case callErr := <-done:
		if callErr == nil {
			t.Fatalf("a spinning guest past its timeout must be cancelled; Call returned nil error")
		}
		// The halt names the ceiling spent and both settings that raise it: the
		// plugin's own entity field, and the workspace setting that raises it for
		// a plugin the workspace does not author.
		const wantHead = `plugin "spin-loop" call to spin ran past its 50ms execution ceiling and was cancelled; ` +
			"a plugin that legitimately runs longer raises spec.runtime.timeoutMs in its Plugin entity, " +
			"and a workspace raises it for a plugin it does not author with a plugins.runtime entry in .aggrega-config.yaml: "
		if !strings.HasPrefix(callErr.Error(), wantHead) {
			t.Fatalf("Call error =\n  %v\nwant it to begin\n  %s", callErr, wantHead)
		}
	case <-time.After(outerDeadline):
		t.Fatalf("Call did not return within %s — the per-call timeout did not cancel the spinning guest", outerDeadline)
	}
}
