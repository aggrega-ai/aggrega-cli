// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"slices"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/draftyaml"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// randomTypes are the types of the resources drawing a random secret when a
// configuration is applied: random_password, and random_string, which draws
// the same and shows it.
var randomTypes = []string{"random_password", "random_string"}

// randomValues place what a random secret writes as terraform/random-password
// reads it: its length, and whether it holds special characters as symbols.
var randomValues = []cloudimport.Placement{
	{From: propPath("length"), Key: "length"},
	{From: propPath("special"), Key: "symbols"},
}

// secretRules returns the attach rules of a secret store's secret of the type
// typ: the kit's referenced secret on each reader, its origin the text the
// secret writes as a literal at the first attribute of origins it writes,
// none where it writes none of them.
func secretRules(typ string, origins ...string) []cloudimport.AttachRule {
	var out []cloudimport.AttachRule
	for _, attr := range origins {
		out = append(out, cloudimport.AttachRule{Type: typ,
			When:   []cloudimport.Pred{{Path: propPath(attr), Op: cloudimport.OpPresent}},
			Via:    cloudimport.AttachReader,
			Values: []cloudimport.Placement{{From: propPath(attr), Key: "origin", Conv: "string"}},
			Secret: true,
		})
	}
	return append(out, cloudimport.AttachRule{Type: typ, Via: cloudimport.AttachReader, Secret: true})
}

// attachRules are the terraform format's attach rules: a random secret or a
// secret store's secret an instance a row maps reads at a credential slot is
// no instance of its own. A random_password or random_string is the
// core/random-password the terraform/random-password FeatureRecipe draws, on
// the first reader, its length and whether it holds special characters read
// from it, and the kit's referenced secret on each other reader, naming the
// first's; a reader whose Recipe admits another feature type alone at the
// slot takes that type in its place, as the format's Admitted has it
// ([AdmittedFeature]). A secret of AWS Secrets Manager, Azure Key Vault or
// Google Secret Manager, which a configuration creates or reads as a data
// source, is the kit's referenced secret on each reader, its origin the name,
// the ARN or the ID the configuration writes for it as a literal, and its
// value is never written. The drafted Manifest maps no realization for it:
// terraform/key-vault-secret, the one FeatureRecipe of the hub realizing such
// a secret on terraform, takes an Azure Key Vault secret's resource ID as its
// origin, which a configuration writes as no literal of the secret, composing
// it of the vault's ID and the secret's name, so the name the rule places
// would halt its assertion.
var attachRules = slices.Concat(
	[]cloudimport.AttachRule{
		{Type: "random_password", Feature: "core/random-password", Via: cloudimport.AttachReader,
			Values: randomValues, Others: "core/referenced-secret"},
		{Type: "random_string", Feature: "core/random-password", Via: cloudimport.AttachReader,
			Values: randomValues, Others: "core/referenced-secret"},
	},
	secretRules("aws_secretsmanager_secret", "name", "arn"),
	secretRules("aws_secretsmanager_secret_version", "secret_id"),
	secretRules("azurerm_key_vault_secret", "name"),
	secretRules("google_secret_manager_secret", "secret_id"),
	secretRules("google_secret_manager_secret_version", "secret"),
)

// masterPassword is where a resource or a module call whose Recipe has the
// service generate the master password writes it — as an argument, or as a
// write-only one — and where it asks the service to manage it.
type masterPassword struct {
	typ       string
	paths     [][]string
	generates []string
}

// masterPasswordAt are the resources and module calls the RDS, Aurora and
// Redshift Serverless Recipes map, whose master password the service generates
// and keeps in AWS Secrets Manager: an RDS instance, an Aurora cluster, a
// Redshift Serverless namespace — and the workgroup reading it in place of its
// reference — and the calls of the RDS and Aurora modules, whose inputs at the
// versions the Recipes source are the write-only forms.
var masterPasswordAt = []masterPassword{
	{typ: "aws_db_instance", paths: [][]string{propPath("password"), propPath("password_wo")},
		generates: propPath("manage_master_user_password")},
	{typ: "aws_rds_cluster", paths: [][]string{propPath("master_password"), propPath("master_password_wo")},
		generates: propPath("manage_master_user_password")},
	{typ: "aws_redshiftserverless_namespace",
		paths:     [][]string{propPath("admin_user_password"), propPath("admin_user_password_wo")},
		generates: propPath("manage_admin_password")},
	{typ: "aws_redshiftserverless_workgroup", paths: [][]string{propPath("namespace_name", "admin_user_password"),
		propPath("namespace_name", "admin_user_password_wo")},
		generates: propPath("namespace_name", "manage_admin_password")},
	{typ: "terraform-aws-modules/rds/aws", paths: [][]string{propPath("password_wo"), propPath("password")},
		generates: propPath("manage_master_user_password")},
	{typ: "terraform-aws-modules/rds-aurora/aws",
		paths:     [][]string{propPath("master_password_wo"), propPath("master_password")},
		generates: propPath("manage_master_user_password")},
}

// masterPasswordOf returns where a node of the type typ writes its master
// password, false where its type writes none the service generates.
func masterPasswordOf(typ string) (masterPassword, bool) {
	i := slices.IndexFunc(masterPasswordAt, func(m masterPassword) bool { return strings.EqualFold(m.typ, typ) })
	if i < 0 {
		return masterPassword{}, false
	}
	return masterPasswordAt[i], true
}

// at returns which of m's paths the path of a read sits at or beneath, false
// where it sits beneath none.
func (m masterPassword) at(path []string) ([]string, bool) {
	for _, p := range m.paths {
		if len(path) >= len(p) && slices.Equal(path[:len(p)], p) {
			return p, true
		}
	}
	return nil, false
}

// masterPasswords records, on each node of g writing a master password the
// service generates, what the Recipe a row maps it to makes of it: a password
// it writes is never attached, as the Recipe has the service generate the
// master password and keep it in AWS Secrets Manager, admitting no credential
// but core/generated-secret in its slot; and asking the service to manage it
// is the Recipe's own. A resource drafted from the source keeps both, so
// neither is said where no row maps it.
func masterPasswords(g *cloudimport.Graph) {
	for _, n := range g.Nodes {
		if n == nil {
			continue
		}
		m, ok := masterPasswordOf(n.Type)
		if !ok {
			continue
		}
		for _, p := range m.paths {
			if propAt(n.Body, p) != nil {
				n.SaysIfMapped = append(n.SaysIfMapped, "its master password, written at "+strings.Join(p, ".")+
					", is never attached: the Recipe has the service generate the master password and keep it in "+
					"AWS Secrets Manager, and admits no credential but "+generatedSecret+" in the master password's "+
					"slot, so a client reads the password the service keeps there")
			}
		}
		if propAt(n.Body, m.generates) != nil {
			n.SaysIfMapped = append(n.SaysIfMapped, "it writes "+strings.Join(m.generates, ".")+", which the "+
				"Recipe writes true itself, the service generating the master password and keeping it in AWS "+
				"Secrets Manager")
		}
	}
}

// sqlUserPasswords says, of each Cloud SQL user writing a password, that the
// password is not carried: the fold writing the user into its instance writes
// the user's name alone, and the credential at the instance's password slot
// is the author's to set.
func sqlUserPasswords(g *cloudimport.Graph) {
	for _, n := range g.Nodes {
		if n == nil || !strings.EqualFold(n.Type, "google_sql_user") || propAt(n.Body, propPath("password")) == nil {
			continue
		}
		n.Says = append(n.Says, "its password, written at password, is not carried: the instance it is folded into "+
			"takes its name alone, so set the credential at the instance's password slot where the instance is "+
			"configured")
	}
}

// isRandom reports whether typ is one of randomTypes, regardless of case.
func isRandom(typ string) bool {
	return slices.ContainsFunc(randomTypes, func(t string) bool { return strings.EqualFold(t, typ) })
}

// nodeRead is one read of a node: the node reading it and the property path
// the reference or the credential sits at.
type nodeRead struct {
	by   *cloudimport.Node
	path []string
}

// generatedPasswords leaves out of g each random_password or random_string a
// configuration reads only at master passwords the service generates: each
// read of it sits at or beneath the master password of a node — or, for a
// node another reads in place of its reference, of a node reading it so — a
// row of t maps, that the source creates, whose row's Recipe admits
// core/generated-secret alone at a credential slot, and whose Component the
// importer kit references for it, as the import decides it. The Recipe has
// the service generate that password and attaches none, so nothing in the
// draft reads the random secret, and drafting it would give a Component
// nothing reads: it is no node of the graph, each master password reading it
// is no property of its reader's body, the body as written kept for a draft,
// and no node depends on it any more. Each one left out is reported
// resource-not-carried, naming the Recipes, and a line naming it is added to
// the comment opening the Aggregate. A random secret read anywhere else — at
// another slot, by an output, by a node no row maps to such a Recipe, a node
// the source reads and does not create, a node a mapping_overrides entry
// maps to another Component, or one whose row's When does not hold — is kept,
// and attaches as the attach rules say.
func generatedPasswords(in aggrega.ImportInput, g *cloudimport.Graph, t cloudimport.Table) []aggrega.Diagnostic {
	if g == nil {
		return nil
	}
	byID := map[string]*cloudimport.Node{}
	for _, n := range g.Nodes {
		if n != nil {
			byID[n.ID] = n
		}
	}
	generating := map[string]string{}
	recipeOf := func(n *cloudimport.Node) (string, bool) {
		if recipe, seen := generating[n.ID]; seen {
			return recipe, recipe != ""
		}
		generating[n.ID] = ""
		if n.Existing {
			return "", false
		}
		row, _, ok := t.Resolve(n, g)
		if !ok || !generatesSecret(row.Recipe) {
			return "", false
		}
		if _, entity, mapped := cloudimport.Decide(in, n, &row, n.ID); !mapped || entity.Name != row.Component {
			return "", false
		}
		generating[n.ID] = row.Recipe
		return row.Recipe, true
	}
	var diags []aggrega.Diagnostic
	var left []string
	for _, r := range g.Nodes {
		if r == nil || r.Existing || !isRandom(r.Type) {
			continue
		}
		reads, others := readsOf(g, r.ID)
		if len(reads) == 0 || others {
			continue
		}
		var recipes []string
		kept := false
		for _, rd := range reads {
			recipe, ok := generatedAt(rd, byID, recipeOf)
			if !ok {
				kept = true
				break
			}
			if !slices.Contains(recipes, recipe) {
				recipes = append(recipes, recipe)
			}
		}
		if kept {
			continue
		}
		for _, rd := range reads {
			m, _ := masterPasswordOf(rd.by.Type)
			at, _ := m.at(rd.path)
			if rd.by.AsWritten == nil {
				rd.by.AsWritten = cloneProps(rd.by.Body)
			}
			rd.by.Body = withoutProp(rd.by.Body, at)
		}
		left = append(left, r.ID)
		g.Notes = append(g.Notes, "The "+r.Type+" "+draftyaml.Comment(r.ID)+" at "+draftyaml.Comment(r.Source)+
			" is read only at master passwords the service generates, as the Recipe "+andList(recipes)+" has it do, "+
			"so nothing is drafted for it.")
		d := cloudimport.Report(cloudimport.CodeResourceNotCarried, r.ID+" ("+r.Type+") is read only at the "+
			"master password of resources the Recipe "+andList(recipes)+" maps, which has the service generate the "+
			"master password and attaches none, so nothing is drafted for it: where the password is wanted, read "+
			"the one the service keeps in AWS Secrets Manager")
		d.SourceRef = r.Source
		diags = append(diags, d)
	}
	if len(left) == 0 {
		return diags
	}
	g.Nodes = slices.DeleteFunc(g.Nodes, func(n *cloudimport.Node) bool {
		return n != nil && slices.Contains(left, n.ID)
	})
	for _, n := range g.Nodes {
		if n != nil && slices.ContainsFunc(n.DependsOn, func(id string) bool { return slices.Contains(left, id) }) {
			n.DependsOn = slices.DeleteFunc(slices.Clone(n.DependsOn), func(id string) bool {
				return slices.Contains(left, id)
			})
		}
	}
	return diags
}

// readsOf returns each read of the node id by a node of g, in the order of
// g's nodes and their bodies, and whether an output of g reads it too.
func readsOf(g *cloudimport.Graph, id string) ([]nodeRead, bool) {
	var out []nodeRead
	for _, n := range g.Nodes {
		if n == nil {
			continue
		}
		for _, p := range n.Body {
			out = readsIn(out, n, p, []string{p.Name}, id)
		}
	}
	for _, o := range g.Outputs {
		if readsValue(o.Value, id) {
			return out, true
		}
	}
	return out, false
}

// readsIn appends each read of the node id p, written at path in n's body,
// holds.
func readsIn(out []nodeRead, n *cloudimport.Node, p cloudimport.Prop, path []string, id string) []nodeRead {
	if readsValue(p.Value, id) {
		out = append(out, nodeRead{by: n, path: path})
	}
	for _, m := range p.Props {
		out = readsIn(out, n, m, append(slices.Clone(path), m.Name), id)
	}
	for i, item := range p.Items {
		out = readsIn(out, n, item, append(slices.Clone(path), strconv.Itoa(i)), id)
	}
	return out
}

// readsValue reports whether v reads the node id, by a reference or a
// credential, a part of composed text included.
func readsValue(v cloudimport.Value, id string) bool {
	switch v := v.(type) {
	case cloudimport.Ref:
		return v.Node == id
	case cloudimport.Credential:
		return v.Node == id
	case cloudimport.Compose:
		return slices.ContainsFunc(v.Parts, func(p cloudimport.Value) bool { return readsValue(p, id) })
	}
	return false
}

// generatedAt returns the Recipe having the service generate the master
// password rd sits at or beneath, false where rd is no such read: its node
// writes no master password the service generates there, or recipeOf gives
// no such Recipe for it — or, for a node another reads in place of its
// reference, for any node reading it so.
func generatedAt(rd nodeRead, byID map[string]*cloudimport.Node,
	recipeOf func(*cloudimport.Node) (string, bool)) (string, bool) {
	m, ok := masterPasswordOf(rd.by.Type)
	if !ok {
		return "", false
	}
	if _, at := m.at(rd.path); !at {
		return "", false
	}
	if len(rd.by.ReadIn) == 0 {
		return recipeOf(rd.by)
	}
	for _, id := range rd.by.ReadIn {
		if reader := byID[id]; reader != nil {
			if recipe, ok := recipeOf(reader); ok {
				return recipe, true
			}
		}
	}
	return "", false
}

// withoutProp returns body without the property at path, the properties
// holding it rebuilt and every other shared; body itself where it writes none
// there.
func withoutProp(body []cloudimport.Prop, path []string) []cloudimport.Prop {
	if len(path) == 0 {
		return body
	}
	for i, p := range body {
		if p.Name != path[0] {
			continue
		}
		if len(path) == 1 {
			return slices.Concat(body[:i:i], body[i+1:])
		}
		out := slices.Clone(body)
		out[i].Props = withoutProp(p.Props, path[1:])
		return out
	}
	return body
}
