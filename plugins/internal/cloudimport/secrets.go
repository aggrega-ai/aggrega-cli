// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cloudimport

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/alphanumeric"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/draftyaml"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
)

// A secret is attached by reference and never written as a value. A value a
// mapped instance's row places in a credential slot is attached on that slot in
// the form the kit gives the target: a secure parameter the parameters file
// gives as a reference to a secret store is a core/referenced-secret whose
// origin is that secret's locator, one it gives none for takes the form
// Secret.Form gives the import's target, a secret a store holds is a
// core/referenced-secret whose origin is the store's locator, and a
// credential read from another resource is a core/referenced-secret whose
// origin is left for the Release. A slot an attached node's attachment fills
// takes that attachment alone. A
// literal the source writes there, as a parameter's default or the file's value,
// is a credential the empty_credentials setting judges, named in a warning
// that never shows it. A secret of a resource drafted from the source stays the
// drafted template's deploy-time parameter, and the entry's comment names it.

// credentialWhere completes the report of a credential the setting judges.
const credentialWhere = "in the draft, which attaches the secret by reference and writes no value"

// variableOf returns the variable name a secret read from the template
// parameter name is written with: the name itself where it is one, else the
// kit's variable name for it.
func variableOf(name string) string {
	if regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(name) {
		return name
	}
	return "_" + importer.VariableName(name)
}

// judge applies the empty_credentials setting to a literal the source holds for
// the credential field of node, named name, and reports the decision: the value
// itself is not written either way.
func (w *aggregateWriter) judge(name, field string) {
	doc, err := json.Marshal(map[string]string{name: "literal"})
	if err != nil {
		return
	}
	located := []importer.Credential{{Node: name, Field: field, Pointer: importer.Pointer(name),
		Class: importer.CredentialMarked}}
	_, diags, err := importer.CarryCredentials(w.in.Settings, doc, credentialWhere, located)
	if err != nil {
		w.diags = append(w.diags, Report(CodeValueNotCarried, fmt.Sprintf("the literal %s of %s could not be "+
			"judged as a credential, so it is not written: write the secret's origin by hand", field, name)))
		return
	}
	w.diags = append(w.diags, diags...)
}

// literalHeld reports whether v is a literal that holds something to judge.
func literalHeld(v Value) bool {
	l, ok := v.(Literal)
	if !ok {
		return false
	}
	switch strings.TrimSpace(string(l.JSON)) {
	case `""`, "null", "":
		return false
	}
	return true
}

// paramSecret returns the secret the slot of an instance takes from the
// template parameter p, and judges what the template or the parameters file
// holds as its value.
func (w *aggregateWriter) paramSecret(path string, p *Parameter) importer.Secret {
	s := importer.Secret{Path: path, Variable: variableOf(p.Name),
		Text: "the template parameter " + draftyaml.Comment(p.Name)}
	w.noteSecretValue(p)
	if p.StoreRef != "" {
		s.Referenced, s.Origin = true, p.StoreRef
	}
	return s
}

// noteSecretValue judges the literals the secure parameter p holds, the
// parameters file's first, and warns of a default the format marks generated
// each time the template deploys.
func (w *aggregateWriter) noteSecretValue(p *Parameter) {
	if w.noted[p.Name] {
		return
	}
	w.noted[p.Name] = true
	switch {
	case literalHeld(p.Supplied):
		w.judge(p.Name, "value")
	case literalHeld(p.Default):
		w.judge(p.Name, "defaultValue")
	}
	if p.Generated != "" {
		w.diags = append(w.diags, Report(CodeValueNotCarried, fmt.Sprintf("the default of the template parameter %s "+
			"is %s, which the template evaluates when it deploys: the template generates no secret store entry, "+
			"so the secret is attached by its form and its value is kept where the attachment's origin names", p.Name,
			p.Generated)))
	}
}

// mappedSecrets returns the secrets the credential slots of the instance cl
// take, off the properties the row's Secrets place there, each read as the
// row's placements are read, each slot once; a slot an attachment fills, or
// one [admit] replaces, takes none of them.
func (w *aggregateWriter) mappedSecrets(cl *Classified) []importer.Secret {
	if cl.Row == nil {
		return nil
	}
	var out []importer.Secret
	taken := map[string]bool{}
	for _, at := range w.attachedOn(cl.Node.ID) {
		taken[at.a.Slot] = true
	}
	for _, r := range cl.Replaced {
		taken[r.Slot] = true
	}
	for _, pl := range cl.Row.Secrets {
		r := w.readOff(cl, pl.From)
		if !r.ok || taken[pl.Key] {
			continue
		}
		path := "features." + pl.Key
		if s, ok := w.secretOf(path, r.node, pl, r.prop); ok {
			taken[pl.Key] = true
			out = append(out, s)
		}
	}
	return out
}

// secretOf returns the secret attached at path for the value p of source's
// property placed in the slot pl, false where the source holds none there.
func (w *aggregateWriter) secretOf(path string, source *Node, pl Placement, p Prop) (importer.Secret, bool) {
	v := p.Value
	if c, ok := v.(Compose); ok {
		v = firstSecretPart(c)
	}
	switch v := v.(type) {
	case Param:
		if declared := w.param(v.Name); declared != nil {
			return w.paramSecret(path, declared), true
		}
	case Credential:
		return importer.Secret{Path: path, Referenced: true,
			Text: "the credential of " + draftyaml.Comment(v.Node) + " the source reads"}, true
	case Stored:
		text := "the secret " + draftyaml.Comment(v.Locator) + " the " + draftyaml.Comment(v.Store) + " store holds"
		return importer.Secret{Path: path, Variable: variableOf(pl.Key), Referenced: true, Origin: v.Locator,
			Text: text}, true
	case Literal:
		if !literalHeld(v) {
			return importer.Secret{}, false
		}
		w.judge(pl.Key, pathText(pl.From))
		return importer.Secret{Path: path, Variable: variableOf(pl.Key),
			Text: "the " + draftyaml.Comment(pl.Key) + " the source writes"}, true
	}
	w.diags = append(w.diags, Report(CodeValueNotCarried, fmt.Sprintf("%s writes %s as a value the draft does not "+
		"read as a credential or a secure parameter, so it is not written: the Release attaches the secret on the slot "+
		"%s by its form", source.ID, pathText(pl.From), pl.Key)))
	return importer.Secret{Path: path, Variable: variableOf(pl.Key),
		Text: "the " + draftyaml.Comment(pl.Key) + " of " + draftyaml.Comment(source.ID)}, true
}

// attachedSecrets returns the secrets the attachments on the instance cl
// attach in its Release entry: each that is the kit's referenced secret, in
// the order the attached nodes are classified, but at a slot [admit]
// replaces.
func (w *aggregateWriter) attachedSecrets(cl *Classified) []importer.Secret {
	var out []importer.Secret
	for _, at := range w.attachedOn(cl.Node.ID) {
		if at.a.Secret != nil && !cl.replaced(at.a.Slot) {
			out = append(out, *at.a.Secret)
		}
	}
	return out
}

// replaced reports whether [admit] replaces the secret cl's instance takes at
// slot.
func (cl *Classified) replaced(slot string) bool {
	return slices.ContainsFunc(cl.Replaced, func(r Replacement) bool { return r.Slot == slot })
}

// slotSecret is the secret an instance takes at a credential slot: the slot,
// the feature type the secret takes there, and the attached node it comes
// from, nil for a value the instance's row places there.
type slotSecret struct {
	slot, form string
	node       *Node
}

// slotSecrets returns the secret the instance of cl, a node a row maps, takes
// at each credential slot, as its Release entry and the Aggregate write them:
// each attachment's on it, in order, then each its row's Secrets place at a
// slot no attachment fills; each slot once.
func (w *aggregateWriter) slotSecrets(cl *Classified) []slotSecret {
	var out []slotSecret
	seen := map[string]bool{}
	for _, at := range w.attachedOn(cl.Node.ID) {
		if !seen[at.a.Slot] {
			seen[at.a.Slot] = true
			out = append(out, slotSecret{slot: at.a.Slot, form: at.a.Feature, node: at.node})
		}
	}
	for _, s := range w.mappedSecrets(cl) {
		if slot := strings.TrimPrefix(s.Path, "features."); !seen[slot] {
			seen[slot] = true
			out = append(out, slotSecret{slot: slot, form: s.Form(w.in.Target).Type})
		}
	}
	return out
}

// admit replaces, on the instance of each node of out a row maps, each
// secret its Recipe refuses at a credential slot, as the format's Admitted
// says: the slot takes an attachment of the one type the Recipe admits there,
// declared in the Aggregate with no value ([aggregateWriter.features]), the
// source's secret is attached nowhere, and the decisions on the node and on
// the node attached there, if any, say so. Where the admitted type is one the
// Release attaches — the kit's referenced secret or the target's secret
// value — the slot keeps the source's secret, and the decision on the node
// says the build halts there. Each slot's secret is read as the Release entry
// reads it, by a writer of its own whose reports are dropped, as the writers
// of the Aggregate and the Release report them.
func admit(in aggrega.ImportInput, f Format, g *Graph, out []Classified) {
	if f.Admitted == nil && f.Generated == nil {
		return
	}
	w := newAggregateWriter(in, f, g, out, true)
	written := []string{importer.Secret{}.Form(in.Target).Type, importer.Secret{Referenced: true}.Form(in.Target).Type}
	for _, cl := range w.out {
		if !mappedByRow(cl) || cl.Key == "" {
			continue
		}
		secrets := w.slotSecrets(cl)
		for _, s := range secrets {
			if f.Admitted == nil {
				break
			}
			feature, only := f.Admitted(cl.Row.Recipe, s.slot)
			if !only || feature == s.form {
				continue
			}
			admits := fmt.Sprintf("the Recipe %s admits only %s at the slot %s", cl.Row.Recipe, feature, s.slot)
			if slices.Contains(written, feature) {
				cl.Decision.Rationale = joinNonEmpty("; ", cl.Decision.Rationale, fmt.Sprintf("%s, where the "+
					"instance takes %s, so the build halts at that slot: give the instance a %s of its own", admits,
					s.form, feature))
				continue
			}
			cl.Replaced = append(cl.Replaced, Replacement{Slot: s.slot, Feature: feature, From: s.form})
			cl.Decision.Rationale = joinNonEmpty("; ", cl.Decision.Rationale, fmt.Sprintf("%s, so the instance "+
				"takes %s there, declared with no value, in place of the %s the source gives, which the draft "+
				"does not carry", admits, feature, s.form))
			if s.node == nil {
				continue
			}
			if from := w.cs.byID[s.node.ID]; from != nil {
				from.Decision.Rationale = joinNonEmpty("; ", from.Decision.Rationale, fmt.Sprintf("%s, so the "+
					"instance %s takes %s there in its place", admits, cl.Key, feature))
			}
		}
		generated(f, cl, secrets)
	}
}

// generatedSecretFeature is the feature type of a credential the service a Recipe
// deploys generates.
const generatedSecretFeature = "core/generated-secret"

// generated gives the instance of cl, a node a row maps, an attachment of
// core/generated-secret at each slot the format's Generated says its Recipe
// admits it alone at, where no secret of the source's — those secrets lists —
// and no replacement already takes the slot: the attachment is declared in
// the Aggregate with no value, and the decision on the node says so.
func generated(f Format, cl *Classified, secrets []slotSecret) {
	if f.Generated == nil {
		return
	}
	for _, slot := range f.Generated(cl.Row.Recipe) {
		if cl.replaced(slot) || slices.ContainsFunc(secrets, func(s slotSecret) bool {
			return s.slot == slot && s.form == generatedSecretFeature
		}) {
			continue
		}
		cl.Replaced = append(cl.Replaced, Replacement{Slot: slot, Feature: generatedSecretFeature})
		cl.Decision.Rationale = joinNonEmpty("; ", cl.Decision.Rationale, fmt.Sprintf("the Recipe %s admits only "+
			"%s at the slot %s, as it has the service generate that credential, so the instance takes it there, "+
			"declared with no value", cl.Row.Recipe, generatedSecretFeature, slot))
	}
}

// firstSecretPart returns the first credential, else the first parameter, c
// composes; c itself where it composes neither.
func firstSecretPart(c Compose) Value {
	for _, part := range c.Parts {
		if cr, ok := part.(Credential); ok {
			return cr
		}
	}
	for _, part := range c.Parts {
		if p, ok := part.(Param); ok {
			return p
		}
	}
	return c
}

// draftedSecrets returns the comment lines naming the secrets of the resource
// cl is drafted from: each stays the deploy-time parameter the drafted Recipe
// declares, which no attachment carries.
func (w *aggregateWriter) draftedSecrets(cl *Classified) []string {
	var out []string
	for _, in := range cl.Inputs {
		if in.Source.Pillar != schemadraft.PillarSecret || in.Property == nil {
			continue
		}
		deploy := alphanumeric.CapitalizedWords(cl.Key) + schemadraft.SecretParameter(in.Property)
		line := fmt.Sprintf("The secret at %s is the deploy-time parameter %s of the drafted template, so no "+
			"attachment carries it: pass its value when the template is deployed", pathText(in.Property.Path),
			draftyaml.Comment(deploy))
		if p, ok := nodeProp(cl.Node, in.Property.Path); ok {
			v := p.Value
			if c, isCompose := v.(Compose); isCompose {
				v = firstSecretPart(c)
			}
			if pr, isParam := v.(Param); isParam {
				if declared := w.param(pr.Name); declared != nil {
					w.noteSecretValue(declared)
					if declared.StoreRef != "" {
						line += "; the parameters file gives the template parameter " + draftyaml.Comment(declared.Name) +
							" as a Key Vault reference, so pass that reference in the parameters file the template is deployed with"
					}
				}
			} else if literalHeld(v) {
				w.judge(in.Source.Key, pathText(in.Property.Path))
			}
		}
		out = append(out, line+".")
	}
	return out
}
