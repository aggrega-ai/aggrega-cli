// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig

import "fmt"

// RequireResolved returns the workspace a caller threaded in from its own
// resolution chokepoint. A nil workspace is a wiring error: the call was reached
// without any caller having resolved one, so it is reported rather than repaired.
// Resolving from the current directory instead would make the result depend on a
// directory no caller named, which is the dependency that routing every surface
// through one resolution point exists to remove.
func RequireResolved(ws *ResolvedWorkspace) (*ResolvedWorkspace, error) {
	if ws == nil {
		return nil, fmt.Errorf("internal: no resolved workspace supplied — the caller must resolve one and pass it in")
	}
	return ws, nil
}
