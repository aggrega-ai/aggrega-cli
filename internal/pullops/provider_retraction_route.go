// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pullops

import (
	"errors"
	"fmt"

	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
)

// withProviderRetractionRoute adds the way forward to the halt a plugins.providers
// entry meets when every published version of its plugin is withdrawn. An entry
// that names no version selects the highest published one, so the halt leaves the
// author nothing to retry; an entry written by hand with an explicit version
// resolves that version outright, announced as an explicit pin. Any other failure,
// and nil, pass through unchanged. The wrapped halt still matches
// catalog.ErrAllVersionsRetracted.
func withProviderRetractionRoute(err error) error {
	if err == nil || !errors.Is(err, catalog.ErrAllVersionsRetracted()) {
		return err
	}
	return fmt.Errorf("%w: a plugins.providers entry that names no version selects the highest published one; to bind a published version anyway, write the entry by hand in .aggrega-config.yaml with an explicit version (uri: provider/<name>:<version>)", err)
}
