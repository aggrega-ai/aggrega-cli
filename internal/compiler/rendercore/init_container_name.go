// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import "fmt"

// InitContainerName returns the name an entry of a Workload's positional
// initContainers list is emitted under. An authored name is kept as written; an
// empty one falls back to init-<index>, where the index is the entry's position
// in the list. The fallback is the name the authoring contract documents for a
// positional entry. Every target that emits init containers takes it from here,
// so one authored workload yields the same container names on every target.
func InitContainerName(name string, index int) string {
	if name != "" {
		return name
	}
	return fmt.Sprintf("init-%d", index)
}
