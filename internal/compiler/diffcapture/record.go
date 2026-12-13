// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package diffcapture

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// Format is the version of the record layout this package writes and reads.
const Format = 1

// Record is what one build computed, in the layout a model of the compiler
// reads. Every section is a pointer: nil is a section the build did not reach,
// and is left out of the encoding.
type Record struct {
	Format int    `json:"format"`
	ID     string `json:"id"`

	Nodes         *Nodes       `json:"nodes,omitempty"`
	Connections   *Connections `json:"connections,omitempty"`
	TopologyEdges *List[Edge]  `json:"topologyEdges,omitempty"`
	IREdges       *List[Edge]  `json:"irEdges,omitempty"`

	// Provides is every node's evaluated provides, in graph order.
	Provides *Pairs[string, Bag] `json:"provides,omitempty"`
	// Declared holds the provides keys each node's Component declares, for the
	// nodes whose declaration was read; a node absent here is not narrowed. The
	// keys are a set, so they are written sorted.
	Declared *Pairs[string, List[string]] `json:"declared,omitempty"`
	// Augment is the bag a boundary-scope FeatureRecipe's one evaluation adds
	// over an edge's target bag, keyed by the edge's position in the graph.
	Augment *Pairs[int, Bag] `json:"augment,omitempty"`

	SelfInject       *Pairs[string, SelfEntries]                 `json:"selfInject,omitempty"`
	AttachmentInject *Pairs[string, List[AttachmentInjectBlock]] `json:"attachmentInject,omitempty"`
	Pipes            *Pairs[string, NodePipes]                   `json:"pipes,omitempty"`
	Uses             *Pairs[string, Pairs[string, UsesEntry]]    `json:"uses,omitempty"`
	Stamp            *Pairs[string, StampSnapshot]               `json:"stamp,omitempty"`
	Outputs          *OutputRecord                               `json:"outputs,omitempty"`
}

// Encode writes the record as one line of JSON.
func (r Record) Encode() ([]byte, error) {
	return json.Marshal(r)
}

// DecodeRecord reads one record. It refuses a record that names one key twice —
// in an ordered list or among an object's members — naming the key in a
// [DuplicateKeyError]; one carrying a null or a member the layout does not
// define; and one whose format is not [Format], in a [FormatError].
func DecodeRecord(data []byte) (Record, error) {
	if err := scanMembers(data); err != nil {
		return Record{}, err
	}
	var r Record
	if err := strictUnmarshal(data, &r); err != nil {
		return Record{}, err
	}
	if r.Format != Format {
		return Record{}, &FormatError{Format: r.Format}
	}
	return r, nil
}

// DuplicateKeyError reports a key a record names twice where each is written
// once. Key is the key as decoded: a string, an edge position, or a [LinkKey].
type DuplicateKeyError struct {
	Key any
}

// Error names the key.
func (e *DuplicateKeyError) Error() string {
	shown, err := json.Marshal(e.Key)
	if err != nil {
		shown = []byte(fmt.Sprint(e.Key))
	}
	return fmt.Sprintf("record names the key %s twice; each key is written once", shown)
}

// FormatError reports a record written in a layout other than [Format].
type FormatError struct {
	Format int
}

// Error names the format the record carries.
func (e *FormatError) Error() string {
	return fmt.Sprintf("record is in format %d; this reader reads format %d", e.Format, Format)
}

// Nodes is the node set twice: as the composition flattened it, and as the
// graph carries it.
type Nodes struct {
	// Authored is every component instance flattening met: those it kept, in
	// its order, then those a false `active` removed, in the order it met them.
	Authored *List[AuthoredNode] `json:"authored,omitempty"`
	// IR is the graph's node identities, in graph order.
	IR *List[string] `json:"ir,omitempty"`
}

// AuthoredNode is one component instance and whether `active` kept it.
type AuthoredNode struct {
	ID     string `json:"id"`
	Active bool   `json:"active"`
}

// Connections is every connection entry the composition's edge pass reads,
// after the templates of an imported module are resolved.
type Connections struct {
	Nodes List[ConnectionNode] `json:"nodes"`
	// Exports is every alias the Aggregate tree publishes, with the component it
	// resolves to, including an alias whose component was removed.
	Exports Pairs[string, string] `json:"exports"`
	// Pruned is every component a false `active` removed.
	Pruned List[string] `json:"pruned"`
}

// ConnectionNode is the connection entries one component carries on each
// surface that draws an edge from it, in the order the edge pass reads them.
type ConnectionNode struct {
	ID string `json:"id"`
	// Prefix is the module prefix the component's own, its attachments' and its
	// subsystems' targets are qualified with; empty for the root Aggregate.
	Prefix      string            `json:"prefix"`
	Component   UsesBlock         `json:"component"`
	Attachments List[FeatureUses] `json:"attachments"`
	Scope       List[FeatureUses] `json:"scope"`
	Boundary    List[FeatureUses] `json:"boundary"`
	// Release is the Release's own entries for the component, by socket and
	// then alias.
	Release Pairs[string, Pairs[string, ReleaseEntry]] `json:"release"`
}

// FeatureUses is one attachment's connection entries and the block it is
// written in.
type FeatureUses struct {
	Type     string    `json:"type"`
	Instance string    `json:"instance"`
	Surface  string    `json:"surface"`
	Uses     UsesBlock `json:"uses"`
}

// ReleaseEntry is one Release entry for a connection: the target it names, and
// whether it creates an edge where no authored one matches it.
type ReleaseEntry struct {
	Target  string `json:"target"`
	Creates bool   `json:"creates"`
}

// UsesBlock is a dependency block, by socket.
type UsesBlock = Pairs[string, Socket]

// Socket is one socket's entries in one of the two authoring forms: a list of
// targets, or entries keyed by alias. Exactly one of the two is set.
type Socket struct {
	Compact *List[string]                `json:"compact,omitempty"`
	Verbose *Pairs[string, VerboseEntry] `json:"verbose,omitempty"`
}

// UnmarshalJSON reads a socket, refusing one that holds both forms or neither.
func (s *Socket) UnmarshalJSON(data []byte) error {
	type plain Socket
	var p plain
	if err := strictUnmarshal(data, &p); err != nil {
		return err
	}
	if (p.Compact == nil) == (p.Verbose == nil) {
		return errors.New("a socket holds exactly one of compact and verbose")
	}
	*s = Socket(p)
	return nil
}

// VerboseEntry is one alias's entry: the target as written, empty where the
// entry names none, and the inject mapping where the entry writes one.
type VerboseEntry struct {
	Target string   `json:"target"`
	Inject *Mapping `json:"inject,omitempty"`
}

// Edge is one connection edge. A graph edge carries no authored or addressed
// target and no origin surface, and holds them empty.
type Edge struct {
	Source                string `json:"source"`
	Target                string `json:"target"`
	AuthoredTarget        string `json:"authoredTarget"`
	AddressedTarget       string `json:"addressedTarget"`
	Socket                string `json:"socket"`
	Alias                 string `json:"alias"`
	OriginFeature         string `json:"originFeature"`
	OriginFeatureInstance string `json:"originFeatureInstance"`
	OriginSurface         string `json:"originSurface"`
	OriginRelease         bool   `json:"originRelease"`
	// Inject is the edge's mapping. It is always present on a graph edge, and
	// on a composition edge only where the authored entry writes one.
	Inject *Mapping `json:"inject,omitempty"`
}

// Mapping is an inject mapping: by mechanism, each local key and the provides
// key it reads.
type Mapping = Pairs[string, Pairs[string, string]]

// Bag is a provides bag: each key and its evaluated text.
type Bag = Pairs[string, string]

// SelfEntries is a component's own injection block as its delivery reads it: by
// mechanism, each delivery key and its entry.
type SelfEntries = Pairs[string, Pairs[string, SelfEntry]]

// SelfEntry is one entry of a component's own injection block: the own provides
// key it reads, or the text its value template evaluated to. Exactly one is set.
type SelfEntry struct {
	From  *string `json:"from,omitempty"`
	Value *string `json:"value,omitempty"`
}

// SelfFrom is an entry reading the own provides key from.
func SelfFrom(from string) SelfEntry { return SelfEntry{From: &from} }

// SelfValue is an entry whose value template evaluated to value.
func SelfValue(value string) SelfEntry { return SelfEntry{Value: &value} }

// UnmarshalJSON reads an entry, refusing one that holds both halves or neither.
func (e *SelfEntry) UnmarshalJSON(data []byte) error {
	type plain SelfEntry
	var p plain
	if err := strictUnmarshal(data, &p); err != nil {
		return err
	}
	if (p.From == nil) == (p.Value == nil) {
		return errors.New("a self-inject entry holds exactly one of from and value")
	}
	*e = SelfEntry(p)
	return nil
}

// AttachmentInjectBlock is one attachment's inject block as the attachment delivery
// reads it, with the provides it is read against. Provides is absent where no
// evaluation was made for the component, which delivers nothing, and is apart
// from an evaluation that produced no key.
type AttachmentInjectBlock struct {
	Attachment string  `json:"attachment"`
	Mapping    Mapping `json:"mapping"`
	Provides   *Bag    `json:"provides,omitempty"`
}

// Stage names a point of a node's inject pipe.
type Stage int

// The pipe's stages, in the order the render reaches them.
const (
	// StageSelf is the pipe once the component's own injection block delivered.
	StageSelf Stage = iota
	// StageEdges is the pipe once the component's connections delivered.
	StageEdges
	// StageAttachments is the pipe once the component's attachments delivered.
	StageAttachments
)

// NodePipes is one node's pipe at each stage it reached.
type NodePipes struct {
	Self        *PipeSnapshot `json:"self,omitempty"`
	Edges       *PipeSnapshot `json:"edges,omitempty"`
	Attachments *PipeSnapshot `json:"attachments,omitempty"`
}

// PipeSnapshot is an inject pipe as one point of the render left it. Additional holds the custom mechanisms in the pipe's
// own order; All is the merged view.
type PipeSnapshot struct {
	Env        Bag                `json:"env"`
	File       Bag                `json:"file"`
	Arg        Bag                `json:"arg"`
	Additional Pairs[string, Bag] `json:"additional"`
	All        Bag                `json:"all"`
}

// UsesEntry is one connection as a node's templates read it.
type UsesEntry struct {
	Target   string `json:"target"`
	Socket   string `json:"socket"`
	Provides Bag    `json:"provides"`
}

// StampSnapshot is a node's pipe around the cross-boundary placeholder stamp: before
// and after it, the positions of the node's edges it fired for, and the
// placeholder each fired edge's provides key is written as.
type StampSnapshot struct {
	Before       PipeSnapshot           `json:"before"`
	After        PipeSnapshot           `json:"after"`
	Firing       List[int]              `json:"firing"`
	Placeholders Pairs[LinkKey, string] `json:"placeholders"`
}

// LinkKey is the edge coordinates and provides key a placeholder stands for.
type LinkKey struct {
	Source, Target, Socket, ProvidesKey string
}

// MarshalJSON writes the key as [source, target, socket, providesKey].
func (k LinkKey) MarshalJSON() ([]byte, error) {
	return json.Marshal([]string{k.Source, k.Target, k.Socket, k.ProvidesKey})
}

// UnmarshalJSON reads a key written by MarshalJSON.
func (k *LinkKey) UnmarshalJSON(data []byte) error {
	parts, err := fixedStrings(data, 4)
	if err != nil {
		return err
	}
	*k = LinkKey{Source: parts[0], Target: parts[1], Socket: parts[2], ProvidesKey: parts[3]}
	return nil
}

// Couple is two coordinates written as a two-element array.
type Couple [2]string

// UnmarshalJSON reads a couple, refusing an array of any other length.
func (c *Couple) UnmarshalJSON(data []byte) error {
	parts, err := fixedStrings(data, 2)
	if err != nil {
		return err
	}
	*c = Couple{parts[0], parts[1]}
	return nil
}

// OutputRecord is where the build's output files came from.
type OutputRecord struct {
	// Paths is every output path, sorted as the build lists its output, with the
	// producers that placed a file there; a path no producer placed has none.
	Paths *Pairs[string, List[Producer]] `json:"paths,omitempty"`
	// BeforeLink is every output path before the cross-boundary link pass.
	BeforeLink *List[string]     `json:"beforeLink,omitempty"`
	Universe   *ProducerUniverse `json:"universe,omitempty"`
}

// ProducerUniverse is every producer the build's declarations admit.
type ProducerUniverse struct {
	// Recipes is every node a Recipe is bound to.
	Recipes List[string] `json:"recipes"`
	// FeatureRecipes is every node and attachment a FeatureRecipe rendering per
	// component is bound to.
	FeatureRecipes List[Couple] `json:"featureRecipes"`
	// BoundaryFeatures is every boundary and boundary attachment a FeatureRecipe
	// rendering once for its boundary is bound to.
	BoundaryFeatures List[Couple] `json:"boundaryFeatures"`
	// Assemblies is, by provider, every boundary holding a contributor that
	// renders through it.
	Assemblies Pairs[string, List[string]] `json:"assemblies"`
}

// The kinds of producer a record names.
const (
	// ProducerComponent is a component's own render, or an attachment rendered
	// with its component; its scope is the attachment's name, empty for the
	// component's own.
	ProducerComponent = "component"
	// ProducerFeature is an attachment rendered once for its boundary; its scope
	// is the boundary's path.
	ProducerFeature = "feature"
	// ProducerAssembly is a provider's assembly of a group's contributors.
	ProducerAssembly = "assembly"
	// ProducerBoundaryFile is a file contributors declared for their boundary's
	// shared output.
	ProducerBoundaryFile = "boundary-file"
)

// Producer is whatever placed an output file, by the coordinates its kind
// carries: a name and a scope for a component or a feature, a provider and its
// contributing boundaries for an assembly, and the contributors for a boundary
// file.
type Producer struct {
	Kind         string
	Name         string
	Scope        string
	Provider     string
	Boundaries   List[string]
	Contributors List[Producer]
}

type producerNamed struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Scope string `json:"scope"`
}

type producerAssembly struct {
	Kind       string       `json:"kind"`
	Provider   string       `json:"provider"`
	Boundaries List[string] `json:"boundaries"`
}

type producerBoundaryFile struct {
	Kind         string         `json:"kind"`
	Contributors List[Producer] `json:"contributors"`
}

// MarshalJSON writes the producer with the coordinates of its kind.
func (p Producer) MarshalJSON() ([]byte, error) {
	switch p.Kind {
	case ProducerComponent, ProducerFeature:
		return json.Marshal(producerNamed{Kind: p.Kind, Name: p.Name, Scope: p.Scope})
	case ProducerAssembly:
		return json.Marshal(producerAssembly{Kind: p.Kind, Provider: p.Provider, Boundaries: p.Boundaries})
	case ProducerBoundaryFile:
		return json.Marshal(producerBoundaryFile{Kind: p.Kind, Contributors: p.Contributors})
	}
	return nil, fmt.Errorf("a producer of kind %q has no coordinates in the record", p.Kind)
}

// UnmarshalJSON reads a producer, refusing a kind the record does not name and
// a member its kind does not carry.
func (p *Producer) UnmarshalJSON(data []byte) error {
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}
	switch head.Kind {
	case ProducerComponent, ProducerFeature:
		var v producerNamed
		if err := strictUnmarshal(data, &v); err != nil {
			return err
		}
		*p = Producer{Kind: v.Kind, Name: v.Name, Scope: v.Scope}
	case ProducerAssembly:
		var v producerAssembly
		if err := strictUnmarshal(data, &v); err != nil {
			return err
		}
		*p = Producer{Kind: v.Kind, Provider: v.Provider, Boundaries: v.Boundaries}
	case ProducerBoundaryFile:
		var v producerBoundaryFile
		if err := strictUnmarshal(data, &v); err != nil {
			return err
		}
		*p = Producer{Kind: v.Kind, Contributors: v.Contributors}
	default:
		return fmt.Errorf("a producer of kind %q has no coordinates in the record", head.Kind)
	}
	return nil
}

// Pair is one entry of an ordered map.
type Pair[K comparable, V any] struct {
	Key   K
	Value V
}

// Pairs is an ordered map, written as an array of [key, value] pairs in its
// order. Each key appears once.
type Pairs[K comparable, V any] []Pair[K, V]

// Get returns the value under k.
func (p Pairs[K, V]) Get(k K) (V, bool) {
	for _, e := range p {
		if e.Key == k {
			return e.Value, true
		}
	}
	var zero V
	return zero, false
}

// Set writes v under k: in place where k is present, appended where it is not.
func (p *Pairs[K, V]) Set(k K, v V) {
	for i := range *p {
		if (*p)[i].Key == k {
			(*p)[i].Value = v
			return
		}
	}
	*p = append(*p, Pair[K, V]{Key: k, Value: v})
}

// MarshalJSON writes the pairs as an array of two-element arrays.
func (p Pairs[K, V]) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, e := range p {
		if i > 0 {
			buf.WriteByte(',')
		}
		k, err := json.Marshal(e.Key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(e.Value)
		if err != nil {
			return nil, err
		}
		buf.WriteByte('[')
		buf.Write(k)
		buf.WriteByte(',')
		buf.Write(v)
		buf.WriteByte(']')
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

// UnmarshalJSON reads pairs written by MarshalJSON, refusing a key written
// twice with a [DuplicateKeyError].
func (p *Pairs[K, V]) UnmarshalJSON(data []byte) error {
	var raw []json.RawMessage
	if err := strictUnmarshal(data, &raw); err != nil {
		return err
	}
	out := make(Pairs[K, V], 0, len(raw))
	seen := make(map[K]struct{}, len(raw))
	for _, item := range raw {
		var kv []json.RawMessage
		if err := strictUnmarshal(item, &kv); err != nil {
			return err
		}
		if len(kv) != 2 {
			return fmt.Errorf("an ordered entry holds %d elements; it is written as [key, value]", len(kv))
		}
		var k K
		if err := strictUnmarshal(kv[0], &k); err != nil {
			return err
		}
		if _, dup := seen[k]; dup {
			return &DuplicateKeyError{Key: k}
		}
		seen[k] = struct{}{}
		var v V
		if err := strictUnmarshal(kv[1], &v); err != nil {
			return err
		}
		out = append(out, Pair[K, V]{Key: k, Value: v})
	}
	*p = out
	return nil
}

// List is a sequence, written as an array; an empty one is written as [].
type List[T any] []T

// MarshalJSON writes the list, an empty one as [].
func (l List[T]) MarshalJSON() ([]byte, error) {
	if l == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]T(l))
}

// UnmarshalJSON reads a list, each element under the record's strict reading.
func (l *List[T]) UnmarshalJSON(data []byte) error {
	var raw []json.RawMessage
	if err := strictUnmarshal(data, &raw); err != nil {
		return err
	}
	out := make(List[T], 0, len(raw))
	for _, item := range raw {
		var v T
		if err := strictUnmarshal(item, &v); err != nil {
			return err
		}
		out = append(out, v)
	}
	*l = out
	return nil
}

// BagOf copies a provides bag, or any map of text, in its order.
func BagOf(m types.OrderedMap[string]) Bag {
	out := make(Bag, 0, m.Len())
	for k, v := range m.All() {
		out = append(out, Pair[string, string]{Key: k, Value: v})
	}
	return out
}

// MappingOf copies a resolved inject mapping, in its order.
func MappingOf(m types.OrderedMap[types.OrderedMap[string]]) Mapping {
	out := make(Mapping, 0, m.Len())
	for mech, keys := range m.All() {
		out = append(out, Pair[string, Pairs[string, string]]{Key: mech, Value: BagOf(keys)})
	}
	return out
}

// PipeOf copies an inject pipe, every mechanism in the pipe's own order.
func PipeOf(p types.InjectPipe) PipeSnapshot {
	additional := make(Pairs[string, Bag], 0, p.Additional.Len())
	for mech, keys := range p.Additional.All() {
		additional = append(additional, Pair[string, Bag]{Key: mech, Value: BagOf(keys)})
	}
	return PipeSnapshot{
		Env:        BagOf(p.Env),
		File:       BagOf(p.File),
		Arg:        BagOf(p.Arg),
		Additional: additional,
		All:        BagOf(p.All),
	}
}

// InjectOf copies an authored inject block as a mapping, nil for no block. The
// mechanisms come in the order payloads gives, which is the caller's reading of
// a block's mechanisms; each entry naming a provides key through `from:`
// contributes its delivery key and that provides key.
func InjectOf(block *types.InjectBlock, payloads func(*types.InjectBlock) types.OrderedMap[any]) *Mapping {
	if block == nil {
		return nil
	}
	out := Mapping{}
	dictated := payloads(block)
	for mech, payload := range dictated.All() {
		keys := Pairs[string, string]{}
		if entries, isList := payload.([]any); isList {
			for _, entry := range entries {
				in, _, from, _, hasFrom, ok := types.DecodeVerboseInjectEntry(entry)
				if ok && hasFrom {
					keys.Set(in, from)
				}
			}
		}
		out.Set(mech, keys)
	}
	return &out
}

// UsesOf copies a dependency block in the form the edge pass reads each socket
// in: the target list where it holds an entry, else the alias-keyed entries. A
// socket holding neither is written as an empty target list, which draws no
// edge either way. payloads reads each entry's inject block as [InjectOf] does.
func UsesOf(uses types.OrderedMap[types.UsesSocketValue], payloads func(*types.InjectBlock) types.OrderedMap[any]) UsesBlock {
	out := make(UsesBlock, 0, uses.Len())
	for socket, value := range uses.All() {
		var s Socket
		switch {
		case len(value.Compact) > 0:
			compact := List[string](slices.Clone(value.Compact))
			s.Compact = &compact
		case value.Verbose.Len() > 0:
			verbose := make(Pairs[string, VerboseEntry], 0, value.Verbose.Len())
			for alias, entry := range value.Verbose.All() {
				verbose = append(verbose, Pair[string, VerboseEntry]{
					Key:   alias,
					Value: VerboseEntry{Target: entry.Target, Inject: InjectOf(entry.Inject, payloads)},
				})
			}
			s.Verbose = &verbose
		default:
			compact := List[string]{}
			s.Compact = &compact
		}
		out = append(out, Pair[string, Socket]{Key: socket, Value: s})
	}
	return out
}

// GraphEdgeOf copies a graph edge.
func GraphEdgeOf(e types.IREdge) Edge {
	inject := MappingOf(e.Inject)
	return Edge{
		Source:                e.Source,
		Target:                e.Target,
		Socket:                e.Socket,
		Alias:                 e.Alias,
		OriginFeature:         e.OriginFeature,
		OriginFeatureInstance: e.OriginFeatureInstance,
		OriginRelease:         e.OriginRelease,
		Inject:                &inject,
	}
}

// strictUnmarshal decodes exactly one JSON value into v, refusing a member the
// target type does not define and anything after the value.
func strictUnmarshal(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("record holds more than one JSON value")
	}
	return nil
}

// fixedStrings decodes an array of exactly n strings.
func fixedStrings(data []byte, n int) ([]string, error) {
	var parts []string
	if err := strictUnmarshal(data, &parts); err != nil {
		return nil, err
	}
	if len(parts) != n {
		return nil, fmt.Errorf("a coordinate array holds %d elements; it holds %d", len(parts), n)
	}
	return parts, nil
}

// scanMembers walks the document's tokens, refusing a null and an object that
// names one member twice: the struct decoding after it would keep the last
// member silently.
func scanMembers(data []byte) error {
	type frame struct {
		object    bool
		expectKey bool
		seen      map[string]struct{}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var stack []*frame
	valueDone := func() {
		if len(stack) > 0 && stack[len(stack)-1].object {
			stack[len(stack)-1].expectKey = true
		}
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if n := len(stack); n > 0 && stack[n-1].object && stack[n-1].expectKey {
			if d, isDelim := tok.(json.Delim); isDelim && d == '}' {
				stack = stack[:n-1]
				valueDone()
				continue
			}
			key, _ := tok.(string)
			if _, dup := stack[n-1].seen[key]; dup {
				return &DuplicateKeyError{Key: key}
			}
			stack[n-1].seen[key] = struct{}{}
			stack[n-1].expectKey = false
			continue
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{':
				stack = append(stack, &frame{object: true, expectKey: true, seen: map[string]struct{}{}})
			case '[':
				stack = append(stack, &frame{})
			default:
				stack = stack[:len(stack)-1]
				valueDone()
			}
		case nil:
			return errors.New("record holds a null; the layout writes none")
		default:
			valueDone()
		}
	}
}
