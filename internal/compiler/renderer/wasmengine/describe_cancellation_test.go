// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasmengine_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer/wasmengine"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
)

// An engine remembers what loading its guest produced — the descriptor, or the
// failure — so a broken guest is reported the same way at every later query
// instead of being probed again. A query whose caller has already stopped fails
// too, but that failure belongs to the caller, not to the guest: remembering it
// would answer every later query of the same engine, under a live context, with
// the earlier caller's stop.

// TestAStoppedDescribeIsNotRememberedAsTheGuests is the descriptor half: a
// describe the caller stopped leaves no answer behind, so the next query under a
// live context describes the guest, and every query after that reads the one
// descriptor it produced.
//
// A planted defect makes this fail: remember the failure whatever caused it, and
// the live query below is handed the stopped caller's failure and no codec.
func TestAStoppedDescribeIsNotRememberedAsTheGuests(t *testing.T) {
	var describes int64
	loader := wasm.NewCachingLoader(nil)
	loader.OnDescribe = func(string) { atomic.AddInt64(&describes, 1) }
	engine := wasmengine.New(embeddedGuestLookup, embeddedGuestURI(t, "helm-chart"), loader)

	stopped, stop := context.WithCancel(context.Background())
	stop()
	if codec, ok := engine.PipelineCodec(stopped, 2); ok || codec != nil {
		t.Fatalf("a caller that had already stopped was handed a codec (ok=%v), so its stop never "+
			"reached the describe and the live arm below would measure nothing", ok)
	}

	if codec, ok := engine.PipelineCodec(context.Background(), 2); !ok || codec == nil {
		t.Fatalf("a live query after a stopped one was handed no codec (ok=%v): the engine "+
			"remembered the stopped caller's failure as the guest's own", ok)
	}
	if got := atomic.LoadInt64(&describes); got != 1 {
		t.Fatalf("the guest was described %d times by the stopped and the live query; want 1", got)
	}

	_ = engine.Contract()
	_, _ = engine.PipelineCodec(context.Background(), 2)
	if got := atomic.LoadInt64(&describes); got != 1 {
		t.Errorf("queries after the live describe described the guest again (%d describes in all); "+
			"want the one descriptor remembered", got)
	}
}

// TestAStoppedCrossingLeavesTheNextOneAWorkingInstance is the reused-instance
// half, for a guest that declares one instance serves every crossing of a build.
// The runtime closes an instance whose call context ends, so a crossing whose
// caller stopped must not leave that closed instance behind for the build's next
// crossing.
//
// A planted defect makes this fail: keep the reused instance after a crossing
// whose context ended, and the live crossing calls into the closed module.
func TestAStoppedCrossingLeavesTheNextOneAWorkingInstance(t *testing.T) {
	engine := wasmengine.New(embeddedGuestLookup, embeddedGuestURI(t, "helm"), wasm.NewCachingLoader(nil))
	t.Cleanup(func() { _ = engine.Close(context.Background()) })

	// The live describe first, so the stopped crossing below reaches the instance
	// rather than stopping at the describe.
	if caps := engine.Contract(); !caps.Synthesized {
		t.Fatalf("the helm guest does not report the synthesized input kind (%+v); the crossings "+
			"below would not reach its instance", caps)
	}

	stopped, stop := context.WithCancel(context.Background())
	stop()
	if _, err := engine.SynthesizeWorkload(stopped, nil, minimalSynthWorkload(), synthNodeCtx("node")); err == nil {
		t.Fatal("a crossing whose caller had already stopped completed, so its stop never reached " +
			"the instance and the live arm below would measure nothing")
	}

	if _, err := engine.SynthesizeWorkload(context.Background(), nil, minimalSynthWorkload(), synthNodeCtx("node")); err != nil {
		t.Errorf("a live crossing after a stopped one failed (%v): the engine kept the instance the "+
			"stopped crossing's runtime had closed", err)
	}
}

// TestAStoppedAssemblyDescribesNothing holds a boundary assembly to its caller's
// context when it is the first to ask for the guest's self-report: an assembly
// whose caller has already stopped describes nothing, where a live one describes
// the guest once.
//
// The live control comes first and is fatal: it shows the count moves at all, so
// the stopped arm's zero is the stop's doing rather than a counter that never
// fires.
//
// A planted defect makes this fail: read the boundary assembly the assembly
// branches on through the capability query, which describes without the caller's
// context, and the stopped assembly describes the guest to completion anyway.
func TestAStoppedAssemblyDescribesNothing(t *testing.T) {
	var describes int64
	loader := wasm.NewCachingLoader(nil)
	loader.OnDescribe = func(string) { atomic.AddInt64(&describes, 1) }
	uri := embeddedGuestURI(t, "helm-chart")
	boundary := renderer.BoundaryInfo{BoundaryPath: "platform"}

	live := wasmengine.NewAssembler(embeddedGuestLookup, uri, loader)
	_, _ = live.AssembleBoundary(context.Background(), boundary)
	if got := atomic.LoadInt64(&describes); got != 1 {
		t.Fatalf("a live assembly described the guest %d times; want 1, or the stopped arm "+
			"below measures nothing", got)
	}

	stopped, stop := context.WithCancel(context.Background())
	stop()
	// A fresh engine, because the descriptor is memoized per engine.
	if _, err := wasmengine.NewAssembler(embeddedGuestLookup, uri, loader).AssembleBoundary(stopped, boundary); err == nil {
		t.Fatal("an assembly whose caller had already stopped completed")
	}
	if got := atomic.LoadInt64(&describes) - 1; got != 0 {
		t.Errorf("an assembly whose caller had already stopped described the guest %d times; want "+
			"0: the self-report it branches on was read under a context its caller could not end", got)
	}
}
