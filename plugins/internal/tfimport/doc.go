// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package tfimport holds the mapping table by which a Terraform or OpenTofu
// configuration's resources and module calls are taken to the catalog's
// Components and the terraform Recipes realizing them, and the rules by which
// one resource of a configuration is read as part of another.
//
// The table's generated rows are read from the hub's terraform Recipes: a
// Recipe sourcing a published module by its repository gives a row keyed by
// the module's registry address, and one writing its resources, in its
// artifacts, in a local directory it sources or in an ArtifactLibrary body it
// imports, a row keyed by the type of the one resource, written once, that no
// other such resource references and that references no other the row does not
// read. A resource a sourced module deploys as its own maps through the row
// derived for its type from the module's row, each path read through the
// equivalences the hand file writes of the resource's paths and the module's
// parameters and outputs. The rows the hand file writes, the Whens it writes
// for Recipes whose text does not tell their resources apart, and the Recipes
// no row reaches, each with why, sit beside them ([Table]).
//
// A read-in rule ([ReadIns]) names an attribute by which a resource references
// another it owns, such as the task definition an Amazon ECS service runs: the
// owned resource's attributes are read in place of the reference, beneath that
// attribute, so the referencing resource's row places them as its own. The
// table's generator reads the hub's Recipes by these rules, which this package
// holds so that one list serves every reader of Terraform resources. A parent
// link ([ParentLinks]) names an attribute by which a child names the resource
// it belongs to, such as the server a database is created on: the child is
// read as part of that resource, and its row folds it; the table's generator
// reads no such child as the instance of a Recipe writing both.
//
// The format's type rules leave the substrate a configuration creates to the
// operator, and carry none of the types no Recipe takes; its attach rules
// write a random secret, or a secret store's secret, an instance reads at a
// credential slot as a Feature attachment on that instance.
package tfimport
