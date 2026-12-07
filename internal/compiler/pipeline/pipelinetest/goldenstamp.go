// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipelinetest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm/embedded"
)

// The rendered provider-version label carries the version the embedded guest
// reports for itself, which every build stamps from its own revision. A golden
// therefore holds a placeholder naming the guest's coordinate instead of one
// build's version string, and a comparison swaps the placeholder for the version
// the embedded descriptor reports before comparing bytes.
var (
	guestVersionPlaceholder = regexp.MustCompile(`^\{\{guest-version:([^{}]+)\}\}$`)
	providerLabelLine       = regexp.MustCompile(`^\s*"?aggrega\.ai/provider"?:\s*"?([^",\s]+)"?,?\s*$`)
	providerVersionLine     = regexp.MustCompile(`^(\s*"?aggrega\.ai/provider-version"?:\s*)("?)([^",]*)("?)(,?\s*)$`)
)

// guestReportedVersion returns the version the embedded descriptor for coord
// reports, or an error when the binary embeds no such descriptor.
func guestReportedVersion(coord string) (string, error) {
	raw, ok := embedded.LookupDescriptor(coord)
	if !ok {
		return "", fmt.Errorf("the binary embeds no descriptor for %q", coord)
	}
	var desc wasm.PluginDescriptor
	if err := json.Unmarshal(raw, &desc); err != nil {
		return "", fmt.Errorf("the embedded descriptor for %q does not parse: %w", coord, err)
	}
	if desc.Metadata == nil || desc.Metadata.Version == "" {
		return "", fmt.Errorf("the embedded descriptor for %q carries no version", coord)
	}
	return desc.Metadata.Version, nil
}

// ExpandGuestVersion returns golden with the value of each
// aggrega.ai/provider-version label replaced by the version the embedded guest
// named in its placeholder ({{guest-version:<provider coordinate>}}) reports.
// It touches only that label's value. A label still holding a literal version,
// or naming a coordinate the binary embeds no descriptor for, fails the test
// naming name (the golden) and the line. name identifies the golden in messages.
func ExpandGuestVersion(t testing.TB, name string, golden []byte) []byte {
	t.Helper()
	return rewriteStampLines(t, name, golden, func(line int, _ string, value string) (string, bool) {
		m := guestVersionPlaceholder.FindStringSubmatch(value)
		if m == nil {
			t.Errorf("golden %s line %d: provider-version is the literal %q, want the placeholder {{guest-version:<provider coordinate>}}; regenerate it with AGGREGA_UPDATE_GOLDENS=1", name, line, value)
			return "", false
		}
		version, err := guestReportedVersion(m[1])
		if err != nil {
			t.Errorf("golden %s line %d: %v", name, line, err)
			return "", false
		}
		return version, true
	})
}

// PlaceholderGuestVersion returns rendered with the value of each
// aggrega.ai/provider-version label replaced by the placeholder naming the
// coordinate of the provider label above it, the form a golden stores. It fails
// the test when a stamp is not the version that provider's embedded guest
// reports, so regenerating a golden cannot record a stamp the guest does not
// carry.
func PlaceholderGuestVersion(t testing.TB, name string, rendered []byte) []byte {
	t.Helper()
	return rewriteStampLines(t, name, rendered, func(line int, provider string, value string) (string, bool) {
		if provider == "" {
			t.Errorf("%s line %d: provider-version has no aggrega.ai/provider label above it to name the guest", name, line)
			return "", false
		}
		coord := "provider/" + provider
		version, err := guestReportedVersion(coord)
		if err != nil {
			t.Errorf("%s line %d: %v", name, line, err)
			return "", false
		}
		if value != version {
			t.Errorf("%s line %d: provider-version is %q, but the embedded %s guest reports %q", name, line, value, coord, version)
			return "", false
		}
		return "{{guest-version:" + coord + "}}", true
	})
}

// rewriteStampLines applies replace to the value of each provider-version label
// line in body, passing the line number, the provider named by the nearest
// aggrega.ai/provider label above it and the current value. When replace
// reports false the line is kept as it is.
func rewriteStampLines(t testing.TB, name string, body []byte, replace func(line int, provider, value string) (string, bool)) []byte {
	t.Helper()
	if !bytes.Contains(body, []byte("aggrega.ai/provider-version")) {
		return body
	}
	lines := bytes.Split(body, []byte("\n"))
	provider := ""
	for i, l := range lines {
		if m := providerLabelLine.FindSubmatch(l); m != nil {
			provider = string(m[1])
			continue
		}
		m := providerVersionLine.FindSubmatch(l)
		if m == nil {
			continue
		}
		next, ok := replace(i+1, provider, string(m[3]))
		if !ok {
			continue
		}
		lines[i] = bytes.Join([][]byte{m[1], m[2], []byte(next), m[4], m[5]}, nil)
	}
	return bytes.Join(lines, []byte("\n"))
}
