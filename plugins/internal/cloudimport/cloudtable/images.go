// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/gotmpl"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/imageref"
)

// imageLocal is the locals entry a container product's Recipe holds its
// default image in, and imageKey the infra key under which a Release writes the
// whole image the Recipe runs instead, as the published container libraries
// name them.
const (
	imageLocal = "default_image"
	imageKey   = "image"
)

// imageRowOf returns the image row of the Recipe r, a container product's: its
// locals name a literal default image, whose repository, read as the Compose
// image table reads it, is the row's. The image key is imageKey where the
// Recipe's valuesMapping or fragments, every library they import resolved,
// read that infra key, and empty where they read none. It reports false for a
// Recipe whose locals name no default image, or one that is no image
// reference, holding a template action.
func imageRowOf(r recipeSource) (cloudimport.ImageRow, bool) {
	image, ok := r.locals[imageLocal]
	if !ok {
		return cloudimport.ImageRow{}, false
	}
	repository, ok := imageref.Repository(image)
	if !ok {
		return cloudimport.ImageRow{}, false
	}
	row := cloudimport.ImageRow{Repository: repository, Component: r.component, Recipe: r.name}
	texts := []string{r.valuesMapping}
	for _, f := range r.fragments {
		texts = append(texts, f.text)
	}
	for _, text := range texts {
		if readsInfraKey(text, imageKey) {
			row.ImageKey = imageKey
			break
		}
	}
	return row, true
}

// readsInfraKey reports whether text reads the infra key key: as a field,
// .infra.<key> or a path below it, or through optional, index or hasKey
// handed .infra and the key as a string literal. Text that does not parse
// reads nothing.
func readsInfraKey(text, key string) bool {
	if text == "" {
		return false
	}
	root, err := gotmpl.ParseTree(text, "{{", "}}")
	if err != nil {
		return false
	}
	field := ".infra." + key
	for _, path := range gotmpl.TreeFieldAccesses(root) {
		if path == field || strings.HasPrefix(path, field+".") {
			return true
		}
	}
	found := false
	eachCommand(root, func(args []argument) {
		found = found || len(args) >= 3 && args[0].kind == argIdentifier &&
			slices.Contains([]string{"optional", "index", "hasKey"}, args[0].text) &&
			args[1].kind == argField && args[1].text == ".infra" && args[2].kind == argString && args[2].text == key
	})
	return found
}

// imageConflict is two or more Recipes naming one image repository on one
// host, or one of them on none.
type imageConflict struct {
	repositories []string
	recipes      [][]string
}

// Error names each repository with the Recipes naming it and their hosts, and
// what to do.
func (c *imageConflict) Error() string {
	var lines []string
	for i, repository := range c.repositories {
		lines = append(lines, "the image repository "+repository+" is named by the Recipes "+
			strings.Join(c.recipes[i], " and "))
	}
	return strings.Join(lines, "; ") + "; an image maps, on the host whose row maps a resource running it, to one " +
		"container product's Recipe, and the hub's text does not say which, so no table is written: choose one of " +
		"them, or none, for the repository on that host in the importer's table.go (its ImageChoices), or name the " +
		"repository in one of them alone"
}

// add records the rows of one repository that conflict.
func (c *imageConflict) add(capability string, rows []cloudimport.ImageRow) {
	var recipes []string
	for _, r := range rows {
		recipes = append(recipes, capability+"/"+r.Recipe+" implementing "+r.Component+" on "+hostText(r.Host))
	}
	c.repositories = append(c.repositories, rows[0].Repository)
	c.recipes = append(c.recipes, recipes)
}

// hostText names the host an image row names, or says it refines the row of
// any host.
func hostText(host string) string {
	if host == "" {
		return "any host"
	}
	return host
}

// rendered is what a product's host is told by: the bodies a Recipe renders
// and the type label of the Component it implements.
type rendered struct {
	typ    string
	bodies []string
}

// productImage is a product Recipe's image row, with what tells its host.
type productImage struct {
	row      cloudimport.ImageRow
	identity string
	rendered
}

// generateImages generates the image rows of h's capability, ordered by
// repository, host and Recipe. A product is a Recipe, read at the version a
// reference naming it without one resolves to, whose locals name a literal
// default image ([imageRowOf]), and each gives one row. A product
// implementing a Component the hub holds no version of is refused.
//
// A row's host is the Recipe of rows, the table's generated rows, or of the
// hand rows of hand, a product's own excepted, that renders a body the
// product renders — an ArtifactLibrary entry both import, at any version —
// and implements a Component whose type label is the product's Component's.
// A row names no host where no such Recipe is found, and a product two such
// Recipes would host is refused, naming them.
//
// hand's image choices are applied to the rows in order: of the rows of a
// choice's repository and host, the one of the Recipe chosen is kept and
// every other is not written, or none is where it chooses none. A choice is
// refused where it matches no row, chooses a Recipe the rows there do not
// name, chooses the one Recipe there, or chooses none for a row conflicting
// with no other, which would drop that product's mapping. Two rows left
// naming one repository on one host, or one of them on no host, which
// refines the row of any host, are refused.
func generateImages(h *hubCatalog, rows []cloudimport.Row, hand cloudimport.Table) ([]cloudimport.ImageRow, error) {
	var (
		products []productImage
		missing  missingComponent
	)
	renders := map[string]rendered{}
	isProduct := map[string]bool{}
	for _, name := range h.recipeNames() {
		r, ok := h.recipe(name)
		if !ok {
			continue
		}
		src, err := h.read(r)
		if err != nil {
			return nil, err
		}
		renders[name] = rendered{typ: h.labels[src.component][types.ComponentTypeLabel], bodies: src.bodies}
		row, ok := imageRowOf(src)
		if !ok {
			continue
		}
		identity := h.capability + "/" + name + ":" + r.Metadata.Version
		if _, ok := h.labels[row.Component]; !ok {
			missing.recipes = append(missing.recipes, identity)
			missing.components = append(missing.components, row.Component)
			continue
		}
		isProduct[name] = true
		products = append(products, productImage{row: row, identity: identity, rendered: renders[name]})
	}
	if len(missing.recipes) > 0 {
		return nil, &missing
	}
	named := map[string]bool{}
	for _, r := range slices.Concat(rows, hand.Hand) {
		if _, held := renders[r.Recipe]; held && !isProduct[r.Recipe] {
			named[r.Recipe] = true
		}
	}
	hosts := slices.Sorted(maps.Keys(named))
	var (
		images  []cloudimport.ImageRow
		refused refusedRecipes
	)
	for _, p := range products {
		var on, shared []string
		for _, host := range hosts {
			hr := renders[host]
			if p.typ == "" || hr.typ != p.typ {
				continue
			}
			if i := slices.IndexFunc(p.bodies, func(b string) bool { return slices.Contains(hr.bodies, b) }); i >= 0 {
				on = append(on, host)
				if !slices.Contains(shared, p.bodies[i]) {
					shared = append(shared, p.bodies[i])
				}
			}
		}
		if len(on) > 1 {
			refused.lines = append(refused.lines, "the Recipe "+p.identity+" renders what the hosts "+
				strings.Join(on, " and ")+" of its type, "+p.typ+", render ("+strings.Join(shared, ", ")+"), so "+
				"the host whose row its image refines is not known: tell those hosts' bodies apart, or list each "+
				"of them but one in notImported in the importer's table.go, which drops every row of those hosts "+
				"from the table, not this product's image row alone")
			continue
		}
		row := p.row
		if len(on) == 1 {
			row.Host = on[0]
		}
		images = append(images, row)
	}
	if len(refused.lines) > 0 {
		return nil, &refused
	}
	slices.SortFunc(images, func(a, b cloudimport.ImageRow) int {
		return cmp.Or(cmp.Compare(a.Repository, b.Repository), cmp.Compare(a.Host, b.Host),
			cmp.Compare(a.Recipe, b.Recipe))
	})
	for _, c := range hand.ImageChoices {
		var there []string
		for _, r := range images {
			if r.Repository == c.Repository && r.Host == c.Host {
				there = append(there, r.Recipe)
			}
		}
		chosen, where := "no Recipe", "the image repository "+c.Repository+" on "+hostText(c.Host)
		if c.Recipe != "" {
			chosen = "the Recipe " + c.Recipe
		}
		switch {
		case len(there) == 0:
			refused.lines = append(refused.lines, "the importer's table.go chooses "+chosen+" for "+where+", which "+
				"no product Recipe names there: remove the choice")
		case c.Recipe != "" && !slices.Contains(there, c.Recipe):
			refused.lines = append(refused.lines, "the importer's table.go chooses "+chosen+" for "+where+", which "+
				"is not one of the Recipes naming it there, "+strings.Join(there, " and ")+": choose one of them, or none")
		case c.Recipe != "" && len(there) == 1:
			refused.lines = append(refused.lines, "the importer's table.go chooses "+chosen+" for "+where+", which "+
				"no other Recipe names there: remove the choice")
		case c.Recipe == "" && !conflicting(images, c.Repository, c.Host):
			refused.lines = append(refused.lines, "the importer's table.go chooses "+chosen+" for "+where+", whose "+
				"one Recipe there, "+there[0]+", conflicts with no other: remove the choice, which would drop that "+
				"product's image row")
		default:
			images = slices.DeleteFunc(images, func(r cloudimport.ImageRow) bool {
				return r.Repository == c.Repository && r.Host == c.Host && r.Recipe != c.Recipe
			})
		}
	}
	if len(refused.lines) > 0 {
		return nil, &refused
	}
	var conflict imageConflict
	for i := 0; i < len(images); {
		j := i + 1
		for j < len(images) && images[j].Repository == images[i].Repository {
			j++
		}
		// The rows are ordered by host, so a row of no host comes first.
		if group := images[i:j]; group[0].Host == "" && len(group) > 1 {
			conflict.add(h.capability, group)
		} else {
			for k := 0; k < len(group); {
				l := k + 1
				for l < len(group) && group[l].Host == group[k].Host {
					l++
				}
				if l-k > 1 {
					conflict.add(h.capability, group[k:l])
				}
				k = l
			}
		}
		i = j
	}
	if len(conflict.repositories) > 0 {
		return nil, &conflict
	}
	return images, nil
}

// conflicting reports whether the rows of images naming repository on host
// conflict with another row: there are two of them, or a row of repository
// is on no host where host is one, or on a host where host is none.
func conflicting(images []cloudimport.ImageRow, repository, host string) bool {
	n := 0
	for _, r := range images {
		switch {
		case r.Repository != repository:
		case r.Host == host:
			n++
		case r.Host == "" || host == "":
			return true
		}
	}
	return n > 1
}

// generateImagesFromHub generates f's image rows from the checkout at hub, its
// hosts read from rows, the table's generated rows, and from hand, the
// importer's hand table, whose image choices are applied.
func generateImagesFromHub(hub string, f format, rows []cloudimport.Row,
	hand cloudimport.Table) ([]cloudimport.ImageRow, error) {
	h, err := loadHub(hub, f.capability)
	if err != nil {
		return nil, err
	}
	return generateImages(h, rows, hand)
}
