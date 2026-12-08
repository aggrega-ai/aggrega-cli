// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"errors"
	"path"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/wasm/embedded"
)

// embeddedGuestsMissing reports the guests the binary embeds by its core-plugin
// list and was compiled without. A test replaces it to reach the refusal from a
// tree whose guests are all generated.
var embeddedGuestsMissing = embedded.MissingGuests

// incompleteBinaryError returns the refusal a binary compiled without some of
// the guests it embeds answers every invocation with, or nil when it carries
// them all.
//
// Such a binary is refused whole rather than command by command. Resolving one
// of its own plugins would fall through to a catalog or a registry instead of
// the bytes the binary was built to carry, and `aggrega version` would describe
// an embedded set the binary does not hold. The refusal names each absent file
// and the commands that generate the guests and build a binary that carries
// them. It reads the same from the terminal, the language server and the
// assistant server, which all start through the same root.
func incompleteBinaryError() error {
	missing := embeddedGuestsMissing()
	if len(missing) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("this aggrega binary was compiled without the Wasm guests of plugins it embeds, so it runs no command. ")
	b.WriteString("These files were absent when it was compiled:\n")
	for _, p := range missing {
		b.WriteString("  " + path.Join(embedded.PackageDir, p) + "\n")
	}
	b.WriteString("The guests are generated from source, not kept in the repository, so neither a go build of a fresh clone ")
	b.WriteString("nor a go install of the module carries them. At the root of a clone of the aggrega-cli repository, ")
	b.WriteString("generate them, then build:\n")
	b.WriteString("  go generate ./" + embedded.PackageDir + "/... && go build ./cmd/aggrega")
	return errors.New(b.String())
}
