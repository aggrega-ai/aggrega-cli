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

	// Composition is the Aggregate documents flattening read and the
	// composition it built from them.
	Composition   *Composition `json:"composition,omitempty"`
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
// [DuplicateKeyError]; one carrying a null outside the value of a [Tree]'s leaf,
// or a member the layout does not define; and one whose format is not [Format],
// in a [FormatError].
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
	// Identities is, for each of the graph's nodes in graph order, the fields
	// that say what the node is and where it was declared.
	Identities *Pairs[string, Identity] `json:"identities,omitempty"`
}

// AuthoredNode is one component instance and whether `active` kept it.
type AuthoredNode struct {
	ID     string `json:"id"`
	Active bool   `json:"active"`
}

// Identity is what a graph node is and where it was declared: the Component
// type it instantiates, the subsystem it sits in, whether that subsystem is the
// default one the compiler synthesized, and the Aggregate file that declared it.
type Identity struct {
	Type                 string `json:"type"`
	SubsystemPath        string `json:"subsystemPath"`
	SynthesizedSubsystem bool   `json:"synthesizedSubsystem"`
	SourceFile           string `json:"sourceFile"`
}

// IdentityOf copies a graph node's identity.
func IdentityOf(node types.IRNode) Identity {
	return Identity{
		Type:                 node.Component,
		SubsystemPath:        node.SubsystemPath,
		SynthesizedSubsystem: node.SynthesizedSubsystem,
		SourceFile:           node.SourceFile,
	}
}

// Composition is the Aggregate documents flattening read and what it built from
// them.
type Composition struct {
	// Documents is every Aggregate document flattening read, in the order it
	// read them: the root Aggregate first, then each module once it has loaded
	// and before its own tree is walked, so a module comes before the modules
	// nested inside it. A build that halts inside flattening holds the documents
	// read before the halt.
	Documents List[AggregateDocument] `json:"documents"`
	// Flattened is the composition flattening returned. It is absent where
	// flattening halted.
	Flattened *FlattenResult `json:"flattened,omitempty"`
}

// AggregateDocument is one Aggregate document as flattening read it, normalized
// as flattening walks it: an Aggregate that writes its components at the top
// level holds them in the one default subsystem the compiler synthesizes.
type AggregateDocument struct {
	// Prefix is the module prefix the document's components take in the
	// composition, empty for the root Aggregate.
	Prefix string `json:"prefix"`
	// Type is the reference the importing document loaded the module by, empty
	// for the root Aggregate.
	Type string `json:"type"`
	// ImportedBy is the file of the document whose `aggregates` entry imported
	// the module, empty for the root Aggregate and where no file was named.
	ImportedBy string `json:"importedBy"`
	// SourceFile is the file the document was read from, empty where no file
	// was named.
	SourceFile string `json:"sourceFile"`
	// Exports is the document's `exportedComponents`: each alias and the
	// reference it publishes, as written.
	Exports Pairs[string, string] `json:"exports"`
	// Subsystems is the document's subsystem tree.
	Subsystems Pairs[string, Subsystem] `json:"subsystems"`
	// Imports is the document's `aggregates` entries, each with the reference
	// it loads and its toggle.
	Imports Pairs[string, ModuleImport] `json:"imports"`
}

// ModuleImport is one `aggregates` entry: the reference the module is loaded
// by and the module's `active` toggle.
type ModuleImport struct {
	Type   string `json:"type"`
	Active Active `json:"active"`
}

// Subsystem is one subsystem of a document: whether the compiler synthesized
// it, the attachments it declares for every component inside it, its
// components, and the subsystems nested in it.
type Subsystem struct {
	Synthesized bool                      `json:"synthesized"`
	Features    Pairs[string, Attachment] `json:"features"`
	Components  Pairs[string, Component]  `json:"components"`
	Subsystems  Pairs[string, Subsystem]  `json:"subsystems"`
}

// Component is one component instance a document declares: its Component
// type, its `active` toggle, its own dependency block, its attachments, and the
// attachments its connections carry.
type Component struct {
	Type     string                    `json:"type"`
	Active   Active                    `json:"active"`
	Uses     UsesBlock                 `json:"uses"`
	Features Pairs[string, Attachment] `json:"features"`
	// ConnectionAttachments is every attachment the component's connections
	// carry, by socket, then alias, then slot, each in the order written.
	ConnectionAttachments List[ConnectionAttachment] `json:"connectionAttachments"`
}

// Attachment is one attachment a document declares on a component or a
// subsystem: its Feature type, its values, its inject block as written, and the
// connections it draws.
type Attachment struct {
	Type   string      `json:"type"`
	Values Tree        `json:"values"`
	Inject InjectBlock `json:"inject"`
	Uses   UsesBlock   `json:"uses"`
}

// InjectBlock is an inject block as written: by mechanism, in the order the
// build reads a block's mechanisms, the mechanism's entries in the order
// written, each as the build decodes an entry. A mechanism with no entry is
// kept, and so is a delivery key written twice, as two entries; what the
// attachment delivers is read from these as the cascade reads them.
//
// An entry the build cannot read, one with no delivery key among them, is left
// out, and a mechanism whose payload is not a list is written with no entry:
// the cascade reads nothing from either.
type InjectBlock = Pairs[string, List[InjectEntry]]

// InjectEntry is one entry of an inject block: its delivery key, and the value
// and the provides key it names, each where the entry writes it as text.
type InjectEntry struct {
	In    string  `json:"in"`
	Value *string `json:"value,omitempty"`
	From  *string `json:"from,omitempty"`
}

// InjectBlockOf copies an authored inject block as written, empty for no block.
// payloads reads a block's mechanisms as [InjectOf] reads them.
func InjectBlockOf(block *types.InjectBlock, payloads func(*types.InjectBlock) types.OrderedMap[any]) InjectBlock {
	out := InjectBlock{}
	if block == nil {
		return out
	}
	dictated := payloads(block)
	for mech, payload := range dictated.All() {
		entries := List[InjectEntry]{}
		if written, isList := payload.([]any); isList {
			for _, raw := range written {
				in, value, from, hasValue, hasFrom, ok := types.DecodeVerboseInjectEntry(raw)
				if !ok {
					continue
				}
				entry := InjectEntry{In: in}
				if hasValue {
					entry.Value = &value
				}
				if hasFrom {
					entry.From = &from
				}
				entries = append(entries, entry)
			}
		}
		out = append(out, Pair[string, List[InjectEntry]]{Key: mech, Value: entries})
	}
	return out
}

// ConnectionAttachment is one attachment a component's connection carries: the
// socket and the alias the connection is written under, the slot the
// attachment fills, its Feature type and its values.
type ConnectionAttachment struct {
	Socket string `json:"socket"`
	Alias  string `json:"alias"`
	Slot   string `json:"slot"`
	Type   string `json:"type"`
	Values Tree   `json:"values"`
}

// Active is an `active` toggle as flattening reads it: one the author never
// wrote, which keeps the entity; one that reads as a boolean; or one whose
// literal reads as none, which halts flattening.
//
// It is written as "absent", as the boolean, or as {"invalid": literal}.
type Active struct {
	// Written is false for a toggle the author never wrote.
	Written bool
	// Invalid is the literal of a written toggle that reads as no boolean, nil
	// for one that reads as one.
	Invalid *string
	// Value is the boolean a written toggle reads as; false where Invalid is
	// set.
	Value bool
}

// ActiveOf copies a toggle as the build reads it. read is the build's reading
// of a written literal: present is the boolean it reads as, and literal reports
// whether it reads as a boolean at all.
func ActiveOf(flag *types.ActiveFlag, read func(*types.ActiveFlag) (present, literal bool)) Active {
	if flag == nil {
		return Active{}
	}
	present, literal := read(flag)
	if !literal {
		invalid := string(*flag)
		return Active{Written: true, Invalid: &invalid}
	}
	return Active{Written: true, Value: present}
}

// activeAbsent is how a toggle the author never wrote is written.
const activeAbsent = "absent"

// MarshalJSON writes the toggle in its one form, refusing a value that holds a
// reading its form does not carry.
func (a Active) MarshalJSON() ([]byte, error) {
	switch {
	case !a.Written:
		if a.Invalid != nil || a.Value {
			return nil, errors.New("a toggle the author never wrote carries no reading")
		}
		return json.Marshal(activeAbsent)
	case a.Invalid != nil:
		if a.Value {
			return nil, errors.New("a toggle that reads as no boolean carries no boolean")
		}
		return json.Marshal(struct {
			Invalid string `json:"invalid"`
		}{*a.Invalid})
	}
	return json.Marshal(a.Value)
}

// UnmarshalJSON reads a toggle written by MarshalJSON, refusing any other
// string and an object without its literal.
func (a *Active) UnmarshalJSON(data []byte) error {
	switch trimmed := bytes.TrimSpace(data); {
	case len(trimmed) > 0 && trimmed[0] == '"':
		var s string
		if err := strictUnmarshal(trimmed, &s); err != nil {
			return err
		}
		if s != activeAbsent {
			return fmt.Errorf("a toggle written as a string is %q; it is written so only when absent", activeAbsent)
		}
		*a = Active{}
	case len(trimmed) > 0 && trimmed[0] == '{':
		var v struct {
			Invalid *string `json:"invalid"`
		}
		if err := strictUnmarshal(trimmed, &v); err != nil {
			return err
		}
		if v.Invalid == nil {
			return errors.New("a toggle written as an object holds its literal under invalid")
		}
		*a = Active{Written: true, Invalid: v.Invalid}
	default:
		var b bool
		if err := strictUnmarshal(trimmed, &b); err != nil {
			return err
		}
		*a = Active{Written: true, Value: b}
	}
	return nil
}

// FlattenResult is the composition flattening returned. Every list is in the
// order flattening built it, which is author order at every level, with a
// module's entries after those of the document importing it.
//
// It holds no attachment. Flattening gathers a module's attachments into the
// composition by component through a map with no order of its own, and what
// that map holds for each component — the component's attachments in the order
// its document writes them — is in the documents. The type references a branch
// of imports has followed are a set flattening copies per branch, and what they
// decide is a halt on a reference met twice on one branch, which leaves this
// section absent.
type FlattenResult struct {
	// Nodes is every component flattening kept.
	Nodes List[FlattenedNode] `json:"nodes"`
	// Pruned is every component a false `active` removed, in the order
	// flattening met them; a component of a module whose toggle is false is in
	// neither list.
	Pruned List[string] `json:"pruned"`
	// Declaring is, for every kept component's identity, each subsystem path a
	// declaration of it was met under.
	Declaring Pairs[string, List[string]] `json:"declaring"`
	// Exports is every alias the composition publishes, with the component it
	// resolves to, before any alias whose component was removed is dropped.
	Exports Pairs[string, string] `json:"exports"`
	// Modules is every module the composition brought in, by prefix, with the
	// file of the document importing it.
	Modules Pairs[string, string] `json:"modules"`
}

// FlattenedNode is one component flattening kept: its identity in the
// composition, its Component type, the subsystem it sits in and whether the
// compiler synthesized it, the prefix of the module that contributed it (empty
// for the root Aggregate) and that document's file, and the attachments every
// subsystem on its path declares, outer to inner.
type FlattenedNode struct {
	ID                   string            `json:"id"`
	Type                 string            `json:"type"`
	SubsystemPath        string            `json:"subsystemPath"`
	SynthesizedSubsystem bool              `json:"synthesizedSubsystem"`
	Source               string            `json:"source"`
	SourceFile           string            `json:"sourceFile"`
	Scope                List[FeatureUses] `json:"scope"`
}

// Tree is a value tree as a document holds it: each key and its value, in the
// document's order, a nested mapping kept nested rather than spelled as dotted
// paths. It is written as its pairs, so an empty mapping is [].
type Tree = Pairs[string, TreeValue]

// TreeValue is one value of a [Tree]: a nested mapping, or a leaf holding any
// other value. A leaf is written as {"leaf": value}, its value as JSON writes
// it, a null included.
type TreeValue struct {
	// Mapping is the nested mapping, for a value that is one.
	Mapping Tree
	// Leaf is the leaf's value as JSON, nil for a value that is a mapping.
	Leaf json.RawMessage
	// fault is why a leaf's value has no JSON form; the record's encoding
	// reports it rather than writing the record without the value.
	fault error
}

// leafMember is the one member of a leaf's object, and the one place a record
// may hold a null.
const leafMember = "leaf"

// TreeOf copies a document's value tree. A mapping is an [types.OrderedMap] of
// values, held by value or by pointer, which is the form a decoded document
// holds one in; a nil pointer and every other value, a list or a map of another
// type included, is a leaf, as the build's walk over a tree's leaves reads it.
func TreeOf(m types.OrderedMap[any]) Tree {
	out := make(Tree, 0, m.Len())
	for k, v := range m.All() {
		out = append(out, Pair[string, TreeValue]{Key: k, Value: treeValueOf(v)})
	}
	return out
}

func treeValueOf(v any) TreeValue {
	switch n := v.(type) {
	case types.OrderedMap[any]:
		return TreeValue{Mapping: TreeOf(n)}
	case *types.OrderedMap[any]:
		if n != nil {
			return TreeValue{Mapping: TreeOf(*n)}
		}
	}
	leaf, err := json.Marshal(v)
	if err != nil {
		return TreeValue{fault: fmt.Errorf("a leaf's value has no JSON form: %w", err)}
	}
	return TreeValue{Leaf: leaf}
}

// MarshalJSON writes the value as its mapping's pairs or as a leaf, refusing
// one that holds both.
func (v TreeValue) MarshalJSON() ([]byte, error) {
	if v.fault != nil {
		return nil, v.fault
	}
	if v.Leaf == nil {
		return json.Marshal(v.Mapping)
	}
	if len(v.Mapping) > 0 {
		return nil, errors.New("a tree value holds both a mapping and a leaf")
	}
	return json.Marshal(struct {
		Leaf json.RawMessage `json:"leaf"`
	}{v.Leaf})
}

// UnmarshalJSON reads a value written by MarshalJSON: an array is a mapping and
// an object is a leaf, which holds its value under leaf.
func (v *TreeValue) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	switch {
	case len(trimmed) > 0 && trimmed[0] == '[':
		var m Tree
		if err := strictUnmarshal(trimmed, &m); err != nil {
			return err
		}
		*v = TreeValue{Mapping: m}
	case len(trimmed) > 0 && trimmed[0] == '{':
		var leaf struct {
			Leaf json.RawMessage `json:"leaf"`
		}
		if err := strictUnmarshal(trimmed, &leaf); err != nil {
			return err
		}
		if leaf.Leaf == nil {
			return fmt.Errorf("a tree's leaf holds its value under %s", leafMember)
		}
		*v = TreeValue{Leaf: leaf.Leaf}
	default:
		return fmt.Errorf("a tree value is a mapping, written as an array, or a leaf, written as an object; it is %s", trimmed)
	}
	return nil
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

// scanMembers walks the document's tokens, refusing an object that names one
// member twice, which the struct decoding after it would settle by keeping the
// last member silently, and a null anywhere but inside a leaf's value, which is
// the document's own value there.
func scanMembers(data []byte) error {
	type frame struct {
		object    bool
		expectKey bool
		seen      map[string]struct{}
		// leaf marks a container inside a leaf's value.
		leaf bool
		// leafNext marks an object whose member being read holds a leaf's value.
		leafNext bool
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var stack []*frame
	inLeaf := func() bool {
		if n := len(stack); n > 0 {
			return stack[n-1].leaf || stack[n-1].leafNext
		}
		return false
	}
	valueDone := func() {
		if len(stack) > 0 && stack[len(stack)-1].object {
			stack[len(stack)-1].expectKey = true
			stack[len(stack)-1].leafNext = false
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
			stack[n-1].leafNext = key == leafMember
			continue
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{':
				stack = append(stack, &frame{object: true, expectKey: true, seen: map[string]struct{}{}, leaf: inLeaf()})
			case '[':
				stack = append(stack, &frame{leaf: inLeaf()})
			default:
				stack = stack[:len(stack)-1]
				valueDone()
			}
		case nil:
			if !inLeaf() {
				return errors.New("record holds a null outside a leaf's value; the layout writes none there")
			}
			valueDone()
		default:
			valueDone()
		}
	}
}
