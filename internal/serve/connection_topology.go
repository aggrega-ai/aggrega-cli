// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// connectionTopology is the document declaring the component instances a
// connection's target names, with the address a location in it is given by.
type connectionTopology struct {
	uri     string
	doc     *yaml.Node
	content []byte
}

// topologyOf returns the topology the targets written in the document at uri
// name: the Aggregate a Release deploys, and otherwise the document itself. A
// Release whose Aggregate cannot be read answers with itself.
func (s *Server) topologyOf(uri string, doc *yaml.Node, content []byte, terms releaseTerms) connectionTopology {
	own := connectionTopology{uri: uri, doc: doc, content: content}
	if scalarValueAtPath(doc, []string{"kind"}) != "Release" {
		return own
	}
	path := s.canonicalFile(uri)
	ref := s.releaseAggregateRef(path, doc)
	if ref == "" {
		return own
	}
	var catalogAggregates resolver.AggregateLookup
	if terms.lookup != nil {
		catalogAggregates = terms.lookup.ForRequest(nil).AggregateLookup()
	}
	found, err := resolver.ResolveAggregate(s.workspaceRoot, filepath.Dir(path), path, ref, catalogAggregates, nil)
	if err != nil {
		return own
	}
	at := s.canonicalFile(found.Path)
	aggregate, text, ok := s.documentAt(at)
	if !ok {
		return own
	}
	return connectionTopology{uri: at, doc: aggregate, content: text}
}

// releaseAggregateRef returns the spec.aggregate the Release written in doc, at
// path, deploys: its own, or the nearest one along its extends chain, which is
// what a build folds the chain to. The Release is read as doc has it and every
// base from disk. Its own answers whatever its extends says; otherwise it
// returns "" where no base names one or the chain cannot be followed.
func (s *Server) releaseAggregateRef(path string, doc *yaml.Node) string {
	if own := scalarValueAtPath(doc, []string{"spec", "aggregate"}); own != "" {
		return own
	}
	release := &types.Release{}
	release.Spec.Extends = scalarValueAtPath(doc, []string{"spec", "extends"})
	chain, err := resolver.ReleaseExtendsChain(s.workspaceRoot, filepath.Dir(path),
		resolver.ResolvedRelease{Release: release, Path: path})
	if err != nil {
		return ""
	}
	for _, link := range chain {
		if ref := link.Release.Spec.Aggregate; ref != "" {
			return ref
		}
	}
	return ""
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
