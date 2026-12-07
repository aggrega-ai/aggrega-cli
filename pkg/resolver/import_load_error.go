// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// FileImportLoadError reports that the file named by the file arm of an
// `$import:` could not be read, or its bytes did not parse. It is the one place
// that composes that failure, so every raise path attaches
// [types.ImportFragmentAdvice] and none can say less than another about the same
// mistake.
//
// It is for a file-mode `$import:` only. The advice tells an author that a
// reference arrived without its fragment and how to spell it, which is true only
// where the reference was taken as a file path. A schema `$import:` and a Release
// `parameters:` import raise [ErrYAMLLoad] without it, because there the
// sentence would be false; they never call this.
//
// path is the file that could not be read and becomes the diagnostic's source.
// clause names what the author wrote, the entity, the key and the imported path,
// and cause is the reason the read or the parse gave.
func FileImportLoadError(path, clause string, cause error) error {
	condition := ErrYAMLLoad()
	return cerrors.Wrap(
		condition,
		cerrors.CatalogError,
		cerrors.SourceLocation{File: path},
		cerrors.ComposeMessage(condition, []string{clause, cause.Error()}, types.ImportFragmentAdvice),
	)
}
