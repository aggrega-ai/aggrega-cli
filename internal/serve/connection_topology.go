// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/readscope"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// connectionTopology is the document declaring the component instances a
// connection's target names, with the address a location in it is given by.
type connectionTopology struct {
	uri     string
	doc     *yaml.Node
	content []byte
}

// topologyOf returns the topology the targets written in the document at uri
// name: the Aggregate a Release deploys, the one a base it extends names where it
// names none itself, and otherwise the document itself. A Release whose
// Aggregate cannot be read answers with itself.
func (s *Server) topologyOf(uri string, doc *yaml.Node, content []byte, terms releaseTerms) connectionTopology {
	own := connectionTopology{uri: uri, doc: doc, content: content}
	if scalarValueAtPath(doc, []string{"kind"}) != "Release" {
		return own
	}
	var catalogAggregates resolver.AggregateLookup
	if terms.lookup != nil {
		catalogAggregates = terms.lookup.ForRequest(nil).AggregateLookup()
	}
	release, path, seen := doc, s.canonicalFile(uri), map[string]bool{}
	for !seen[path] {
		seen[path] = true
		dir := filepath.Dir(path)
		if ref := scalarValueAtPath(release, []string{"spec", "aggregate"}); ref != "" {
			found, err := resolver.ResolveAggregate(s.workspaceRoot, dir, path, ref, catalogAggregates, nil)
			if err != nil {
				return own
			}
			aggregate, content, ok := s.documentAt(s.canonicalFile(found.Path))
			if !ok {
				return own
			}
			return connectionTopology{uri: s.canonicalFile(found.Path), doc: aggregate, content: content}
		}
		base := scalarValueAtPath(release, []string{"spec", "extends"})
		if base == "" {
			return own
		}
		target := filepath.Join(dir, base)
		if err := readscope.CheckReference(s.workspaceRoot, readscope.Reference{
			Anchor: dir, From: dir, Key: ".spec.extends", Value: base, Target: target,
		}); err != nil {
			return own
		}
		next, _, ok := s.documentAt(s.canonicalFile(target))
		if !ok {
			return own
		}
		release, path = next, s.canonicalFile(target)
	}
	return own
}

// documentAt returns the document at path as the editor holds it, or else as it
// is on disk.
func (s *Server) documentAt(path string) (*yaml.Node, []byte, bool) {
	if entry, held := s.parseCache.Get(path); held {
		return entry.node, entry.content, true
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, false
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, nil, false
	}
	return &doc, content, true
}
