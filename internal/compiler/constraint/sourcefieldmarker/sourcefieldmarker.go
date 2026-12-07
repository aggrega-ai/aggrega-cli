// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package sourcefieldmarker holds the one marker by which a generated
// accessor's godoc announces the source field its fact reads.
//
// The generator that writes the announcement and the guard that scans for it
// both name the marker here, so neither holds a copy of it. The marker is a
// hyphenated token followed by a colon, a shape ordinary prose does not
// produce, so a godoc that happens to say where a value is read from is never
// counted as an announcement.
package sourcefieldmarker

// Announcement is the word that introduces an accessor's source field in its
// godoc. The source field is the next whitespace-free word after it.
const Announcement = "source-field:"
