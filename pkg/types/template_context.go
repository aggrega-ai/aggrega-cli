// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

// TemplateContext is the runtime view assembled by the Go compiler and injected into
// Recipe and FeatureRecipe Go templates during rendering. This is NOT persisted to disk;
// it exists only in compiler memory during rendering.
// Schema: template-context-v1beta1.schema.json
//
// Field availability within base rendering:
//   - .source — populated at source resolution from Recipe.Spec.Source after
//     Go-template evaluation. nil before source resolution; nil for Recipes that
//     don't declare source.
//   - .workload — populated at workload synthesis after Workload yaml.Unmarshal +
//     validator.ValidateWorkload + validator.ValidateWorkloadAttachments
//     succeed. nil before workload synthesis; nil for Recipes that don't declare
//     workload:.
type TemplateContext struct {
	Context  ContextBlock       `json:"context" yaml:"context"`
	Values   OrderedMap[any]    `json:"values" yaml:"values"`
	Infra    OrderedMap[any]    `json:"infra" yaml:"infra"`
	Locals   OrderedMap[string] `json:"locals" yaml:"locals"`
	Provides OrderedMap[string] `json:"provides,omitzero" yaml:"provides,omitempty"`
	// Features is every attachment on the node, keyed by the instance name
	// the author gave it. One pillar for every attachment family — what
	// differs between attachments is what they produce, not how a template
	// reads them. An attachment written on one of the node's connections is
	// not among them; a template reads it under that connection, at
	// [EnrichedEdge.Features].
	Features       OrderedMap[TemplateAttachment] `json:"features,omitzero" yaml:"features,omitempty"`
	Metadata       *TemplateMetadata              `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	AttachmentName string                         `json:"attachment_name,omitempty" yaml:"attachment_name,omitempty"`
	Inject         *InjectPipe                    `json:"inject,omitempty" yaml:"inject,omitempty"`         // the attachment's own authored delivery pipe
	InjectRaw      any                            `json:"inject_raw,omitempty" yaml:"inject_raw,omitempty"` // immutable Developer intent; null if omitted
	Steps          OrderedMap[StepOutput]         `json:"steps,omitzero" yaml:"steps,omitempty"`
	// Source is the evaluated source of the entity whose templates read it. On a
	// Recipe's templates it is Recipe.Spec.Source, from source resolution onward,
	// and nil for a Recipe declaring none. On a FeatureRecipe's templates it is
	// FeatureRecipe.Spec.Source, evaluated before the values mapping and read
	// there and on every template evaluated after it, never the host component's,
	// and nil for a FeatureRecipe declaring none. A FeatureRecipe's injectMapping
	// is evaluated before its source is, and reads the host component's.
	Source   any              `json:"source,omitempty" yaml:"source,omitempty"`
	Workload *Workload        `json:"workload,omitempty" yaml:"workload,omitempty"` // parsed Workload (from workload synthesis onward); nil for non-synthesized Recipes
	Boundary *BoundaryContext `json:"boundary,omitempty" yaml:"boundary,omitempty"` // populated only for boundary-scope FRs (spec.executionScope: boundary); nil otherwise

	// ConnectionAttachments holds the attachments the node's connections carry,
	// keyed by the name each takes on the node, in the same shape Features holds
	// the node's own. They are attachments of the node for their own
	// FeatureRecipes, which render with each one's values and infra, and are
	// deliberately NOT part of Features: a template ranging the node's
	// attachments to find its own by type would otherwise be handed a
	// connection's credential as if the node had attached it.
	//
	// It is not visible to a template under this name — the field carries no
	// template name — and is read only through [TemplateContext.AttachmentPillars].
	// A template reads the same attachments under the connection each was written
	// on, at [EnrichedEdge.Features], keyed by slot rather than by this name.
	ConnectionAttachments OrderedMap[TemplateAttachment] `json:"-" yaml:"-"`

	// LinkReads is the render's record of the provides values this context carries
	// as placeholders, because the connection they arrive on joins two ends the
	// compiler renders into different outputs. It is set only on a context that
	// carries such a placeholder, and a copy of the context carries the same
	// record, so every template evaluated against either reads it.
	//
	// It is not visible to a template — the field carries no template name — and
	// it is the compiler's own: nothing outside the compiler sets or reads it.
	LinkReads CrossBoundaryLinkReads `json:"-" yaml:"-"`
}

// CrossBoundaryLinkReads is the compiler's record of the provides values a
// render's contexts carry as placeholders on a connection whose two ends render
// into different outputs. Only the compiler implements it.
type CrossBoundaryLinkReads interface {
	// HoldsLinkReadPlaceholders reports whether the record holds any placeholder.
	HoldsLinkReadPlaceholders() bool
}

// AttachmentPillars returns the projected attachment a FeatureRecipe bound to
// the named attachment renders against — its values and infra — whichever block
// it was written on: the node's own attachments first, then the attachments its
// connections carry. The two sets never hold one name, because each of the
// node's attachments is projected into exactly one of them.
func (c *TemplateContext) AttachmentPillars(name string) (TemplateAttachment, bool) {
	if a, ok := c.Features.Get(name); ok {
		return a, true
	}
	return c.ConnectionAttachments.Get(name)
}

// ContextBlock is the compiler-assembled execution context providing identity, topology, and delivery data.
// Schema: template-context-v1beta1.schema.json#/properties/context
type ContextBlock struct {
	InstanceID string `json:"instance_id" yaml:"instance_id"`
	// RenderedName is the name the node's own provider gives the resources it
	// renders for the node — from source the author supplied, the name those
	// supplied templates render against, such as a chart's release name; and from
	// a workload it synthesizes, the name it gives the resources it builds where it
	// derives one, such as the same release name.
	//
	// It is empty where the bound provider derives no such name, and empty is an
	// answer rather than a gap: what the compiler builds for a node on such a
	// target — a synthesized workload, a placed artifact set — is named after
	// InstanceID instead. The two are separate concepts and neither stands in for
	// the other, which is why there is one name for each rather than one value
	// answering both.
	//
	// The value is composed inside the provider's own guest and carried here
	// unread: no alphabet, grammar or length from any target reaches the compiler
	// through it.
	RenderedName string                   `json:"rendered_name,omitempty" yaml:"rendered_name,omitempty"`
	Labels       OrderedMap[string]       `json:"labels,omitzero" yaml:"labels,omitempty"`
	Annotations  *AnnotationBuckets       `json:"annotations,omitempty" yaml:"annotations,omitempty"`
	Inject       InjectPipe               `json:"inject" yaml:"inject"`
	Uses         OrderedMap[EnrichedEdge] `json:"uses" yaml:"uses"`

	// SelfInject maps the delivery names the author wrote in the node's own
	// component-level inject block to the own key each entry delivers, per
	// mechanism, in the shape [EnrichedEdge.Inject] maps a connection's names to
	// the provides keys they read: "provides.<key>" for an entry delivering one of
	// the node's own provides, "values.<key>" for an entry whose template reads
	// exactly one of the node's own values and nothing else — <key> being that
	// value's top-level key, however deeply the template reads into it — and the
	// empty string for every other entry. A template therefore tells which of the
	// node's own values the author has already given a name, and which still need
	// one.
	//
	// Every mechanism the block names is present, custom ones included; entries
	// keep the order the author wrote them. The map is empty, never absent, where
	// the author wrote no block. It is read from the authored text alone: the
	// delivered values themselves are at Inject.
	SelfInject OrderedMap[OrderedMap[string]] `json:"self_inject" yaml:"self_inject"`

	// UsedBy is the connections other nodes make TO this node — one entry per
	// `uses` edge whose target this node is, in the order the graph records them:
	// the order the connecting components are written, then the order of each
	// one's own uses entries. It is the inverse of Uses and carries much less:
	// who connects, through which socket, what that caller publishes, the
	// namespace and boundary path the caller is placed in, and — for a
	// FeatureRecipe that declares it reads them — what the caller's renders
	// reported about what they emitted.
	//
	// It is populated only on the context a Feature attached to this node renders
	// its own resources against, and is empty on the node's own context. That
	// asymmetry is the point rather than a gap: the node's own render, and every
	// surface whose output lands in it, stays a function of the node alone, so
	// wiring a new caller to a component never changes that component's own
	// rendered bytes. Only an attached Feature, which renders resources of its
	// own, sees who connects.
	//
	// A slice rather than a keyed map, because a template ranges a map in key order
	// and the order of the callers is the author's.
	UsedBy []InboundEdge `json:"used_by,omitempty" yaml:"used_by,omitempty"`

	// RenderFacts is what this node's own provider reported about what the node's
	// own render emitted, keyed by fact name. Every value is a list — the provider
	// reports each fact as one — and where the node's render took more than one
	// call and one name was reported by several of them, its lists are joined
	// into one in the order the calls ran. Each entry is the provider's JSON
	// decoded with its keys in the order the provider wrote them; nothing about a
	// name or an entry is interpreted.
	//
	// It is set only on the context a Feature attached to this node renders
	// against, once the node itself has rendered — present there, and empty where
	// the provider reports nothing, so a template reading a name the provider did
	// not report reads nothing rather than failing. It is nil on the node's own
	// context and wherever a template runs before the node has rendered.
	RenderFacts *OrderedMap[[]any] `json:"render_facts,omitempty" yaml:"render_facts,omitempty"`

	// Components describes each component this node's Recipe declares, keyed by
	// name. It is set only where RenderFacts is, and is absent where the Recipe
	// declares none. A component whose when is false is still listed, with
	// empty RenderFacts.
	Components OrderedMap[TemplateComponent] `json:"components,omitzero" yaml:"components,omitempty"`
}

// TemplateComponent is one component of a Recipe's components as an attached
// Feature's templates read it.
//
// Schema: template-context-v1beta1.schema.json#/$defs/recipe_component
type TemplateComponent struct {
	// Exported reports whether the Component lists the name in
	// exportedComponents, so that a connection may target it.
	Exported bool `json:"exported" yaml:"exported"`
	// Uses is what the component connects to, as its Recipe lists it. It is
	// never nil, and empty where the Recipe lists nothing: whoever builds a
	// TemplateComponent sets an empty slice, so that it is a list and not a null.
	Uses []string `json:"uses" yaml:"uses"`
	// RenderFacts is what the provider reported about this component's part of
	// the output, keyed by fact name.
	RenderFacts OrderedMap[[]any] `json:"render_facts" yaml:"render_facts"`
}

// InboundEdge is one connection made TO a node, as an attached Feature's context
// shows it: the node that connects, the socket it connects through, what that
// node publishes for others to read, where that node is placed, and — where the
// Feature's FeatureRecipe declares it reads them — what that node's renders
// reported.
//
// ComponentID is the connecting node's flattened identity as the graph names it
// ('frontend', 'data-layer.etl') — the value a path template reads as
// .component_id and the spelling EnrichedEdge.Target uses for the other direction.
// It is deliberately not named after the edge's source end: a template reads an
// entry inside a range, where the dot is the entry, and a field sharing its name
// with a root pillar of the render context reads, to every analysis that attributes
// a dotted read to the pillar of that name, as a read of the pillar.
//
// Socket is the socket the connection fills on the connecting side.
// ExportedComponent is the name, among what this node's Component exports, that
// the connection names; empty when it reaches the whole component. Provides is
// the connecting node's resolved provides, narrowed to the keys its Component
// declares, so it is exactly the bag a consumer of that node reads at
// .context.uses.<alias>.provides: one projection of what one node may read of
// another, whichever direction the edge is read from.
//
// SourceNamespace and SourceBoundaryPath are the connecting node's placement,
// under the names EnrichedEdge gives the source end of a connection on a
// boundary's view and filled by the same reading: the connecting node's own
// aggrega.ai/namespace annotation — its boundaries' annotations with its own
// Release entry's layered on, the set its own render is handed — and the path of
// the boundary that holds it. SourceNamespace is empty, and omitted, when that
// set carries no namespace. Every field is carried as a string and never
// interpreted.
//
// RenderFacts is what the connecting node's renders reported about what they
// emitted, keyed by fact name: the facts its own render calls reported, then
// those of each Feature attached to it that rendered in its own turn, in the
// order those rendered, with the lists one name gets joined into one in that
// order. It is set only on the context of a FeatureRecipe that declares it reads
// its callers' render facts — such an attachment renders once every node has, so
// every caller's render is complete — and there it is present on every entry,
// empty for a caller whose providers report nothing. Everywhere else it is nil
// and absent. Where the connecting node's Recipe declares components, the facts
// of its own render are those of the components whose uses names Socket; all of
// them stand where no uses names it, and where a Feature attached to the node
// drew the connection.
//
// Schema: template-context-v1beta1.schema.json#/$defs/inbound_edge
type InboundEdge struct {
	ComponentID        string             `json:"component_id" yaml:"component_id"`
	Socket             string             `json:"socket" yaml:"socket"`
	ExportedComponent  string             `json:"exported_component,omitempty" yaml:"exported_component,omitempty"`
	Provides           OrderedMap[string] `json:"provides" yaml:"provides"`
	SourceNamespace    string             `json:"source_namespace,omitempty" yaml:"source_namespace,omitempty"`
	SourceBoundaryPath string             `json:"source_boundary_path,omitempty" yaml:"source_boundary_path,omitempty"`
	RenderFacts        *OrderedMap[[]any] `json:"render_facts,omitempty" yaml:"render_facts,omitempty"`
}

// AnnotationBuckets holds the three cascading annotation origins for a node.
// Schema: template-context-v1beta1.schema.json context.annotations
type AnnotationBuckets struct {
	Release   OrderedMap[string] `json:"release,omitzero" yaml:"release,omitempty"`
	Catalog   OrderedMap[string] `json:"catalog,omitzero" yaml:"catalog,omitempty"`
	Aggregate OrderedMap[string] `json:"aggregate,omitzero" yaml:"aggregate,omitempty"`
}

// InjectPipe is the pre-hydrated delivery pipe available in templates.
// Known mechanisms: env, file, arg, all. Custom mechanisms beyond the core
// three are routed into Additional preserving author order; the runtime-side
// shape carries fully-resolved string-to-string maps per mechanism.
//
// Duplicate top-level mechanism keys (any combination of env/file/arg/all/custom)
// are rejected at the unmarshal layer with a wrapped error; the check fires
// uniformly across all key kinds.
//
// The `json:"-" yaml:"-"` tag on Additional keeps standard tag-driven dispatch
// from observing the field; the UnmarshalYAML / UnmarshalJSON / MarshalYAML /
// MarshalJSON methods take responsibility for routing keys into and out of it,
// and TemplateUntaggedKeys carries them to a template.
//
// Schema: template-context-v1beta1.schema.json context.inject
type InjectPipe struct {
	Env        OrderedMap[string]             `json:"env,omitzero" yaml:"env,omitempty"`
	File       OrderedMap[string]             `json:"file,omitzero" yaml:"file,omitempty"`
	Arg        OrderedMap[string]             `json:"arg,omitzero" yaml:"arg,omitempty"`
	All        OrderedMap[string]             `json:"all,omitzero" yaml:"all,omitempty"`
	Additional OrderedMap[OrderedMap[string]] `json:"-" yaml:"-"`
}

// UnmarshalYAML decodes a mapping node into the InjectPipe, dispatching env /
// file / arg / all into the typed fields and routing every other top-level key
// into Additional preserving author order. Duplicate keys at any kind return
// a wrapped error.
func (p *InjectPipe) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("InjectPipe: expected mapping node, got kind %d at line %d", node.Kind, node.Line)
	}
	seen := make(map[string]struct{}, len(node.Content)/2)
	for i := 0; i < len(node.Content); i += 2 {
		keyNode, valNode := node.Content[i], node.Content[i+1]
		var key string
		if err := keyNode.Decode(&key); err != nil {
			return fmt.Errorf("InjectPipe: decoding key at line %d: %w", keyNode.Line, err)
		}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("InjectPipe: duplicate mechanism key %q at line %d", key, keyNode.Line)
		}
		seen[key] = struct{}{}
		switch key {
		case "env":
			if err := valNode.Decode(&p.Env); err != nil {
				return fmt.Errorf("InjectPipe.env at line %d: %w", valNode.Line, err)
			}
		case "file":
			if err := valNode.Decode(&p.File); err != nil {
				return fmt.Errorf("InjectPipe.file at line %d: %w", valNode.Line, err)
			}
		case "arg":
			if err := valNode.Decode(&p.Arg); err != nil {
				return fmt.Errorf("InjectPipe.arg at line %d: %w", valNode.Line, err)
			}
		case "all":
			if err := valNode.Decode(&p.All); err != nil {
				return fmt.Errorf("InjectPipe.all at line %d: %w", valNode.Line, err)
			}
		default:
			var v OrderedMap[string]
			if err := valNode.Decode(&v); err != nil {
				return fmt.Errorf("InjectPipe.%s at line %d: %w", key, valNode.Line, err)
			}
			p.Additional.Set(key, v)
		}
	}
	return nil
}

// UnmarshalJSON decodes a JSON object into the InjectPipe with the same
// dispatch as UnmarshalYAML. Streaming json.Decoder preserves source key order.
func (p *InjectPipe) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("InjectPipe: reading JSON opening token: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return fmt.Errorf("InjectPipe: expected JSON object, got token %v", tok)
	}
	seen := make(map[string]struct{})
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("InjectPipe: reading JSON key: %w", err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return fmt.Errorf("InjectPipe: expected string key, got token %v", keyTok)
		}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("InjectPipe: duplicate mechanism key %q", key)
		}
		seen[key] = struct{}{}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return fmt.Errorf("InjectPipe: reading JSON value for key %q: %w", key, err)
		}
		switch key {
		case "env":
			if err := json.Unmarshal(raw, &p.Env); err != nil {
				return fmt.Errorf("InjectPipe.env: %w", err)
			}
		case "file":
			if err := json.Unmarshal(raw, &p.File); err != nil {
				return fmt.Errorf("InjectPipe.file: %w", err)
			}
		case "arg":
			if err := json.Unmarshal(raw, &p.Arg); err != nil {
				return fmt.Errorf("InjectPipe.arg: %w", err)
			}
		case "all":
			if err := json.Unmarshal(raw, &p.All); err != nil {
				return fmt.Errorf("InjectPipe.all: %w", err)
			}
		default:
			var v OrderedMap[string]
			if err := json.Unmarshal(raw, &v); err != nil {
				return fmt.Errorf("InjectPipe.%s: %w", key, err)
			}
			p.Additional.Set(key, v)
		}
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return fmt.Errorf("InjectPipe: reading JSON closing token: %w", err)
	}
	return nil
}

// MarshalYAML emits a mapping node with env / file / arg / all first if non-zero
// (in struct-field order), followed by Additional entries in author order.
func (p InjectPipe) MarshalYAML() (any, error) {
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	addPair := func(k string, v any) error {
		keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}
		valNode := &yaml.Node{}
		if err := valNode.Encode(v); err != nil {
			return fmt.Errorf("InjectPipe: encoding value for key %q: %w", k, err)
		}
		out.Content = append(out.Content, keyNode, valNode)
		return nil
	}
	if !p.Env.IsZero() {
		if err := addPair("env", p.Env); err != nil {
			return nil, err
		}
	}
	if !p.File.IsZero() {
		if err := addPair("file", p.File); err != nil {
			return nil, err
		}
	}
	if !p.Arg.IsZero() {
		if err := addPair("arg", p.Arg); err != nil {
			return nil, err
		}
	}
	if !p.All.IsZero() {
		if err := addPair("all", p.All); err != nil {
			return nil, err
		}
	}
	for k, v := range p.Additional.All() {
		if err := addPair(k, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// MarshalJSON emits a JSON object preserving the same emission order as
// MarshalYAML — env / file / arg / all first if non-zero, then Additional in
// author order.
func (p InjectPipe) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	first := true
	addPair := func(k string, v any) error {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		keyBytes, err := json.Marshal(k)
		if err != nil {
			return fmt.Errorf("InjectPipe: encoding JSON key %q: %w", k, err)
		}
		buf.Write(keyBytes)
		buf.WriteByte(':')
		valBytes, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("InjectPipe: encoding JSON value for key %q: %w", k, err)
		}
		buf.Write(valBytes)
		return nil
	}
	if !p.Env.IsZero() {
		if err := addPair("env", p.Env); err != nil {
			return nil, err
		}
	}
	if !p.File.IsZero() {
		if err := addPair("file", p.File); err != nil {
			return nil, err
		}
	}
	if !p.Arg.IsZero() {
		if err := addPair("arg", p.Arg); err != nil {
			return nil, err
		}
	}
	if !p.All.IsZero() {
		if err := addPair("all", p.All); err != nil {
			return nil, err
		}
	}
	for k, v := range p.Additional.All() {
		if err := addPair(k, v); err != nil {
			return nil, err
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// TemplateUntaggedKeys returns each custom mechanism's resolved delivery map
// keyed by the mechanism name the author wrote, so a template addresses a custom
// mechanism exactly the way it addresses env / file / arg.
//
// The core three and the merged union reach a template through their struct tags.
// Additional cannot: it carries `json:"-" yaml:"-"` so that the (un)marshal
// methods above own the routing of custom keys, and the template boundary is
// neither JSON nor YAML — it is a reflective walk that reads the tag directly and
// therefore skips the field. This method is how the same data reaches that third
// boundary, without giving the field a tag that would change what either marshal
// path emits. The authored block a template reads at .inject_raw carries its
// custom mechanisms the same way, through [InjectBlock.TemplateUntaggedKeys], and
// both go through one projection.
//
// Iteration is over the ordered map, so the projection is assembled in author
// order. The returned container is a plain map because every pillar reaches a
// template as one, and a template ranges over it alphabetically like any other.
//
// A pipe carrying no custom mechanism returns nil, which keeps the template view
// of a core-three-only pipe exactly what it was.
func (p InjectPipe) TemplateUntaggedKeys() map[string]any {
	return customMechanismTemplateKeys(p.Additional)
}

// customMechanismTemplateKeys is the one projection of an inject block's custom
// mechanisms onto the template boundary, shared by the authored block
// ([InjectBlock.TemplateUntaggedKeys]) and the resolved pipe
// ([InjectPipe.TemplateUntaggedKeys]), so the two surfaces a template reads
// custom mechanisms through cannot come to project them differently. Each
// mechanism is keyed by the name the author wrote and carries its value
// unchanged. The conversion itself is [OrderedMap.TemplateAlphabeticalMap], the
// one bridge from an ordered map to the template boundary; what this adds is
// the empty case: a set with no custom mechanism returns nil rather than an
// empty map, so a block or pipe carrying only core mechanisms contributes no
// keys at all.
func customMechanismTemplateKeys[V any](additional OrderedMap[V]) map[string]any {
	if additional.Len() == 0 {
		return nil
	}
	return additional.TemplateAlphabeticalMap()
}

// EnrichedEdge is an enriched topological edge assembled by the compiler for template consumption.
// Schema: template-context-v1beta1.schema.json#/$defs/enriched_edge
type EnrichedEdge struct {
	Source string `json:"source,omitempty" yaml:"source,omitempty"`
	Target string `json:"target" yaml:"target"`
	Socket string `json:"socket" yaml:"socket"`
	// ExportedComponent is the name, among what the target's Component exports,
	// that the connection names; Target is then the whole component. Empty when
	// the connection reaches the whole component.
	ExportedComponent string                         `json:"exported_component,omitempty" yaml:"exported_component,omitempty"`
	Provides          OrderedMap[string]             `json:"provides" yaml:"provides"`
	Inject            OrderedMap[OrderedMap[string]] `json:"inject" yaml:"inject"`
	Labels            OrderedMap[string]             `json:"labels,omitzero" yaml:"labels,omitempty"`
	Annotations       *AnnotationBuckets             `json:"annotations,omitempty" yaml:"annotations,omitempty"`
	Component         string                         `json:"component,omitempty" yaml:"component,omitempty"`
	ResolvedVersion   string                         `json:"resolved_version,omitempty" yaml:"resolved_version,omitempty"`
	BoundaryPath      string                         `json:"boundary_path,omitempty" yaml:"boundary_path,omitempty"`
	OriginFeature     string                         `json:"origin_feature,omitempty" yaml:"origin_feature,omitempty"`
	// OriginRelease is true for a Release-created edge (authorship marker,
	// mirroring IREdge). Values / Infra carry the resolved per-connection
	// config, opaque to the core, projected at
	// .context.uses.<alias>.{values,infra} (the uses map is alias-keyed).
	OriginRelease bool            `json:"origin_release,omitempty" yaml:"origin_release,omitempty"`
	Values        OrderedMap[any] `json:"values,omitzero" yaml:"values,omitempty"`
	Infra         OrderedMap[any] `json:"infra,omitzero" yaml:"infra,omitempty"`

	// Features holds the attachments written on this connection, keyed by the
	// slot name the connection's socket declares for each, in the shape the
	// node's own Features pillar holds an attachment — the bound FeatureRecipe's
	// resolved provides included — so a template reads a connection's credential
	// at .context.uses.<alias>.features.<slot>.
	//
	// These attachments belong to the consuming node for everything the build
	// does with one, and are deliberately absent from that node's own Features: a
	// template ranging the node's attachments to find its own by type would
	// otherwise be handed a connection's credential as if the node had attached
	// it. Empty for a connection that carries none.
	Features OrderedMap[TemplateAttachment] `json:"features,omitzero" yaml:"features,omitempty"`

	// Per-endpoint placement, carried as pure opaque data for a provider engine to
	// resolve into a network identity (the compose engine compares resolved names
	// to decide whether an edge crosses a network seam). The core does not
	// interpret these. SourceNamespace/TargetNamespace are the raw
	// `aggrega.ai/namespace` annotation values each endpoint's own render is
	// handed — its own Release entry's setting included (empty when absent); the
	// *BoundaryPath fields are the endpoints' Release boundary paths; the
	// *AssemblyPath fields are the directories each endpoint's provider assembles
	// its output into — the dispatch path the render groups and assembles that
	// endpoint by — which a provider reads as an endpoint's network when no
	// namespace applies.
	SourceNamespace    string `json:"source_namespace,omitempty" yaml:"source_namespace,omitempty"`
	SourceBoundaryPath string `json:"source_boundary_path,omitempty" yaml:"source_boundary_path,omitempty"`
	SourceAssemblyPath string `json:"source_assembly_path,omitempty" yaml:"source_assembly_path,omitempty"`
	TargetNamespace    string `json:"target_namespace,omitempty" yaml:"target_namespace,omitempty"`
	TargetBoundaryPath string `json:"target_boundary_path,omitempty" yaml:"target_boundary_path,omitempty"`
	TargetAssemblyPath string `json:"target_assembly_path,omitempty" yaml:"target_assembly_path,omitempty"`

	// RenderFacts is what the target's renders reported about what they emitted,
	// keyed by fact name, in the shape [InboundEdge.RenderFacts] gives a caller's:
	// the facts its own render calls reported, then those of each Feature attached
	// to it that rendered in its own turn, in the order those rendered, with the
	// lists one name gets joined into one in that order.
	//
	// It is set only on the .context.uses of a FeatureRecipe that declares it reads
	// its targets' render facts — such an attachment renders once every node has,
	// so every target's render is complete — and there it is present on every
	// entry, empty for a target whose providers report nothing. Everywhere else it
	// is nil and absent: on the node's own context, on a pipeline step's, and on
	// the edge lists of a boundary's view. On a connection naming an
	// ExportedComponent it holds the facts of that component alone.
	RenderFacts *OrderedMap[[]any] `json:"render_facts,omitempty" yaml:"render_facts,omitempty"`
}

// TemplateMetadata provides Release and compilation identity for deterministic naming.
// Schema: template-context-v1beta1.schema.json#/properties/metadata
type TemplateMetadata struct {
	ReleaseName    string `json:"release_name" yaml:"release_name"`
	ReleaseVersion string `json:"release_version" yaml:"release_version"`
	Environment    string `json:"environment" yaml:"environment"`
	AggregateName  string `json:"aggregate_name" yaml:"aggregate_name"`
}

// TemplateAttachment is one attachment available in the template context —
// the per-instance view of an attached Feature, keyed by the instance name the
// author gave it. Every attachment exposes the same shape; what differs
// between attachments is what they produce, not the shape they are read through.
// An attachment written on one of the node's connections is read in this same
// shape under that connection, at .context.uses.<alias>.features.<slot>, and
// never under the node's own .features.
//
// Type is the attached Feature's catalog URI. Values and Infra are the
// attachment's own per-instance pillars — developer intent and operational
// sizing — carried verbatim from the attachment declaration and opaque to the
// compiler.
//
// ResolvedVersion is the attached Feature's version after Manifest resolution,
// so a template reads the version actually bound rather than restating a pin.
// Labels are the attached Feature's catalog labels, carried verbatim in the
// order its catalog entity declares them — neither filtered, normalised nor
// prefix-stripped, so a template reads exactly what the catalog author wrote.
// Both mirror the fields of the same name on EnrichedEdge, so an attachment and
// an edge are read the same way. Both are empty when the attachment's type
// resolves to no catalog entity, and Labels is additionally empty when that
// entity declares none.
//
// Both are carried, never interpreted: a template author branches on them, and
// no behaviour is selected from them on the way here. Whether an attachment is
// admitted into a declared slot is decided earlier, against the Feature's own
// catalog metadata, and does not read this projection.
//
// Provides is the bound FeatureRecipe's resolved provides: the attachment's
// published output (an emitted resource's name, a data key, an identity) exposed
// to the consumer as .features.<name>.provides.<key>, mirroring
// .uses.<alias>.provides. The consumer reads the producer's published contract
// instead of re-deriving it. An attachment whose FeatureRecipe publishes nothing
// carries no provides key at all rather than an empty map, on the same terms as
// Labels above, so a template guards before addressing an individual key.
//
// The shape is the same for every attachment family, which is what keeps a
// credential attachment's infra and provides readable rather than silently
// dropped on the way to a template.
//
// Schema: template-context-v1beta1.schema.json#/$defs/template_attachment
type TemplateAttachment struct {
	Type            string             `json:"type" yaml:"type"`
	ResolvedVersion string             `json:"resolved_version,omitempty" yaml:"resolved_version,omitempty"`
	Labels          OrderedMap[string] `json:"labels,omitzero" yaml:"labels,omitempty"`
	Values          OrderedMap[any]    `json:"values,omitzero" yaml:"values,omitempty"`
	Infra           OrderedMap[any]    `json:"infra,omitzero" yaml:"infra,omitempty"`
	Provides        OrderedMap[string] `json:"provides,omitzero" yaml:"provides,omitempty"`
}

// StepOutput holds the outputs exported by one pipeline step for inter-step communication.
// Schema: template-context-v1beta1.schema.json#/properties/steps
type StepOutput struct {
	Outputs OrderedMap[string] `json:"outputs" yaml:"outputs"`
}

// BoundaryContext is the boundary-scope view the compiler assembles for the
// templates a FeatureRecipe with spec.executionScope: boundary runs once for the
// boundary, which read .boundary.* in place of .context.*; its injectMapping is
// evaluated per component against that component's context. Population happens
// at feature rendering's boundary-scope dispatch branch; component-scope FRs
// leave the pointer nil. Schema: template-context-v1beta1.schema.json#/properties/boundary
//
// Path names the Release boundary the FeatureRecipe is attached to; AssemblyPath
// names the directory, relative to the build's output directory, that the
// attachment's own output is assembled into — the dispatch path the render routes
// that output under. It equals an edge's SourceAssemblyPath or TargetAssemblyPath
// exactly when that endpoint is assembled into the same file. Carried as opaque
// data; the core does not interpret it.
type BoundaryContext struct {
	Path                           string                    `json:"path" yaml:"path"`
	AssemblyPath                   string                    `json:"assembly_path,omitempty" yaml:"assembly_path,omitempty"`
	BoundaryName                   string                    `json:"boundary_name" yaml:"boundary_name"`
	Components                     OrderedMap[ComponentInfo] `json:"components,omitzero" yaml:"components,omitempty"`
	InternalUsesEdges              []EnrichedEdge            `json:"internal_uses_edges,omitempty" yaml:"internal_uses_edges,omitempty"`
	OutgoingCrossBoundaryUsesEdges []EnrichedEdge            `json:"outgoing_cross_boundary_uses_edges,omitempty" yaml:"outgoing_cross_boundary_uses_edges,omitempty"`
	IncomingCrossBoundaryUsesEdges []EnrichedEdge            `json:"incoming_cross_boundary_uses_edges,omitempty" yaml:"incoming_cross_boundary_uses_edges,omitempty"`
	CrossBoundaryUsesEdges         []EnrichedEdge            `json:"cross_boundary_uses_edges,omitempty" yaml:"cross_boundary_uses_edges,omitempty"`
	Labels                         OrderedMap[string]        `json:"labels,omitzero" yaml:"labels,omitempty"`
	Annotations                    OrderedMap[string]        `json:"annotations,omitzero" yaml:"annotations,omitempty"`
	FeatureAttachments             []TemplateAttachment      `json:"feature_attachments,omitempty" yaml:"feature_attachments,omitempty"`
}

// ComponentInfo is the per-component view exposed via .boundary.components
// in boundary-scope FeatureRecipe templates. One entry per component in
// the boundary's subtree, keyed by instance ID.
//
// The Go type fixes the field set to a contract; the JSON schema for
// .boundary.components stays open (additionalProperties: true) so future
// pillars can be added without a schema-version bump. When new fields
// surface, they extend ComponentInfo and the schema description picks
// them up via documentation rather than schema constraint.
//
// Schema: template-context-v1beta1.schema.json#/properties/boundary/properties/components
type ComponentInfo struct {
	InstanceID      string `json:"instance_id" yaml:"instance_id"`
	Component       string `json:"component" yaml:"component"`
	ResolvedVersion string `json:"resolved_version,omitempty" yaml:"resolved_version,omitempty"`
	BoundaryPath    string `json:"boundary_path,omitempty" yaml:"boundary_path,omitempty"`
}
