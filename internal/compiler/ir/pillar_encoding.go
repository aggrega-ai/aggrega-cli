// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// marshalPillar encodes one node's merged pillar payload (authored values or
// infra plus the defaults its Component's schema declares) for the graph, and
// returns the bytes.
//
// A payload the encoder refuses halts under [ErrPillarValueHasNoEncoding]: the
// node would otherwise be built with that whole pillar empty, and every template
// reading it would see nothing without a word.
func marshalPillar(nodeID, pillar string, payload types.OrderedMap[any]) (json.RawMessage, error) {
	where := cerrors.SourceLocation{Instance: nodeID}
	raw, err := json.Marshal(payload)
	if err != nil {
		category := cerrors.DeveloperError
		if pillar == types.PillarInfra {
			category = cerrors.OpsError
		}
		path := locatePillarFailure(nil, payload, 0, func(_ []pillarStep, v any) bool {
			_, e := json.Marshal(v)
			return e != nil
		})
		return nil, cerrors.Raise(errPillarValueHasNoEncoding, category, where, cerrors.ComposeMessage(
			errPillarValueHasNoEncoding, pillarDetail(nodeID, pillar, path), "write a finite number, a quoted string, or a map with text keys"))
	}
	return raw, nil
}

func pillarDetail(nodeID, pillar string, path []pillarStep) []string {
	detail := []string{fmt.Sprintf("node %q", nodeID), "pillar " + pillar}
	if len(path) > 0 {
		detail = append(detail, "key "+formatPillarPath(path))
	}
	return detail
}

// pillarStep is one step into a pillar payload: a map key, or a position in a list.
type pillarStep struct {
	key   string
	index bool
}

type pillarChild struct {
	step  pillarStep
	value any
}

// formatPillarPath spells a path as the author reads it: keys joined with dots,
// a list position in brackets.
func formatPillarPath(path []pillarStep) string {
	var b strings.Builder
	for i, s := range path {
		switch {
		case s.index:
			b.WriteString("[" + s.key + "]")
		case i > 0:
			b.WriteString("." + s.key)
		default:
			b.WriteString(s.key)
		}
	}
	return b.String()
}

// pillarChildren lists the members of a payload value in author order (a map
// with no author order, such as one read through an alias, in key-text order).
func pillarChildren(v any) []pillarChild {
	switch t := v.(type) {
	case types.OrderedMap[any]:
		var out []pillarChild
		for k, c := range t.All() {
			out = append(out, pillarChild{pillarStep{key: k}, c})
		}
		return out
	case *types.OrderedMap[any]:
		if t == nil {
			return nil
		}
		return pillarChildren(*t)
	case []any:
		out := make([]pillarChild, len(t))
		for i, c := range t {
			out[i] = pillarChild{pillarStep{key: strconv.Itoa(i), index: true}, c}
		}
		return out
	}
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || rv.Kind() != reflect.Map {
		return nil
	}
	var out []pillarChild
	for _, k := range rv.MapKeys() {
		out = append(out, pillarChild{pillarStep{key: fmt.Sprint(k.Interface())}, rv.MapIndex(k).Interface()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].step.key < out[j].step.key })
	return out
}

// locatePillarFailure descends from v along the first member that still fails,
// and returns the path of the last value that does. limit bounds the number of
// steps (0 is unbounded).
func locatePillarFailure(prefix []pillarStep, v any, limit int, fails func([]pillarStep, any) bool) []pillarStep {
	if limit > 0 && len(prefix) >= limit {
		return prefix
	}
	for _, c := range pillarChildren(v) {
		p := append(slices.Clone(prefix), c.step)
		if fails(p, c.value) {
			return locatePillarFailure(p, c.value, limit, fails)
		}
	}
	return prefix
}
