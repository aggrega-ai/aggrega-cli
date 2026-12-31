// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasm

import "github.com/tetratelabs/wazero/experimental"

// instanceMemories backs the linear memories of one plugin instance and keeps
// the size each has reached. The host needs the guest's own after a failed call,
// and Extism gives no access to it: its Memory method returns the memory of the
// Extism runtime, a separate module. It is the runtime's memory allocator hook,
// so the runtime still enforces the page cap and only asks for a buffer it has
// already allowed.
type instanceMemories struct {
	made []*linearMemory
}

// Allocate implements [experimental.MemoryAllocator].
func (m *instanceMemories) Allocate(capBytes, _ uint64) experimental.LinearMemory {
	mem := &linearMemory{buf: make([]byte, 0, capBytes)}
	m.made = append(m.made, mem)
	return mem
}

// guestBytes is the size the guest's linear memory has reached, zero for a guest
// that defines none. Extism instantiates its own runtime, whose memory is the
// first made, before the plugin's main module, and the main module after every
// other, so the guest's memory is the last one made after the first.
func (m *instanceMemories) guestBytes() uint64 {
	if len(m.made) < 2 {
		return 0
	}
	return m.made[len(m.made)-1].size
}

// linearMemory is one linear memory, grown as the runtime grows a memory it
// backs itself: within the buffer's capacity by reslicing, past it by append.
// The buffer moves as it grows, which only a memory shared between threads
// cannot do, and the runtime runs without the threads feature that declares one.
type linearMemory struct {
	buf []byte
	// size outlives Free: a guest that exits closes its module, which frees the
	// memory before the failed call returns.
	size uint64
}

// Reallocate implements [experimental.LinearMemory].
func (l *linearMemory) Reallocate(size uint64) []byte {
	if size <= uint64(cap(l.buf)) {
		l.buf = l.buf[:size]
	} else {
		l.buf = append(l.buf, make([]byte, size-uint64(len(l.buf)))...)
	}
	l.size = size
	return l.buf
}

// Free implements [experimental.LinearMemory].
func (l *linearMemory) Free() {
	l.buf = nil
}
