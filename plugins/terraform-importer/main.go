// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build wasip1

// Command terraform-importer is the Terraform importer Wasm guest. It reads a
// Terraform or OpenTofu configuration, in HCL or in JSON, the local modules it
// calls, the variable files Terraform reads beside it, the record of the
// modules terraform init installed and the dependency lock file, and drafts an
// Aggregate holding one instance per resource and module call, of the catalog
// Component its type matches, connected as its references and dependencies say,
// a Release beside it carrying what the configuration states for its variables
// and the variable files supply, and the catalog entities a resource no
// Component covers is drafted as. An import naming no target drafts its Manifest
// for the terraform target, where a catalog Recipe binds to it.
//
// The guest holds what the host reads off it: this descriptor, the signatures a
// configuration's files are recognised by, and the export wiring. What it does
// with a source is the tfimport package (plugins/internal/tfimport), which
// builds on the shared cloud importer core. The table it maps resource types
// and module calls through is generated from the hub's terraform Recipes by the
// tool in that package and compiled in; the descriptor names the hub revision
// it was read from.
//
// It obtains each file's tree through the host rather than parsing it with a
// grammar of its own: the import export hands the file to the
// aggrega_parse_source host function, and the descriptor declares that host
// function on its import export.
//
// The import payload is decoded and the result encoded through the generated ABI
// codec (github.com/aggrega-ai/aggrega-abi/go/pkg/abi, re-exported by the plugin
// kit), in the canonical CBOR the importer socket carries in both directions.
//
// Build: GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -ldflags "-X github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega.Version=<version>" -o terraform.wasm ./plugins/terraform-importer
package main

import (
	"encoding/json"
	"fmt"

	pdk "github.com/extism/go-pdk"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/tfimport"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// descriptor is the static describe() self-report: an importer plugin serving
// the terraform format, whose import export imports the aggrega_parse_source
// host function it uses to obtain each file's tree, the signatures a
// configuration's files are recognised by, and the target an import names none
// for. The host reads this once at load, validates it, and cross-checks the
// declared host functions against the binary's imports and the signatures
// against the ones the importer's Plugin entity records.
func descriptor() aggrega.PluginDescriptor {
	return aggrega.PluginDescriptor{
		AbiVersion: aggrega.APIVersion,
		PluginType: "importer",
		Description: "Import Terraform and OpenTofu configurations, in HCL or JSON, with the local modules they " +
			"call, the variable files, the record of the installed modules and the dependency lock file beside " +
			"them, into a draft Aggregate holding one instance per resource and module call, of the catalog " +
			"Component its type matches, connected as its references and dependencies say, a draft Release " +
			"carrying what the configuration states for its variables, and the catalog entities a resource no " +
			"Component covers is drafted as. An import that names no target drafts for terraform, where a " +
			"catalog Recipe binds to it. Resource types and module calls are matched through a table generated " +
			"from the terraform Recipes of aggrega-hub at " + tfimport.TableRevision + ".",
		Capabilities: []string{"import:" + tfimport.Format.Name},
		Exports: []aggrega.PluginExport{{
			Name:          "import",
			HostFunctions: []string{"aggrega_parse_source"},
		}},
		Importer: &aggrega.ImporterContract{Detect: detect, DefaultTarget: tfimport.Format.Target},
		Metadata: &aggrega.PluginDescriptorMeta{Author: "aggrega", License: "Apache-2.0"},
	}
}

// detect is how a configuration's files are recognised when an import names no
// format, declared in describe() and recorded on the importer's Plugin entity:
// a .tf file holding a block of any top-level kind Terraform reads, a
// .tf.json file holding resources or module calls, a variable file, the
// dependency lock file holding a provider, and the record of the installed
// modules holding a Modules list. Every signature names its files, so a
// directory hands the importer those files and no other, and a file imported on
// its own is recognised by the name it carries. The host evaluates the
// signatures without knowing what Terraform is.
var detect = func() []aggrega.DetectSignature {
	var signatures []aggrega.DetectSignature
	for _, kind := range []string{"resource", "module", "data", "variable", "output", "provider", "terraform", "locals"} {
		signatures = append(signatures, aggrega.DetectSignature{Syntax: "hcl", Files: []string{"*.tf"},
			Match: []aggrega.PathMatch{{Path: kind, Is: "present"}}})
	}
	return append(signatures,
		aggrega.DetectSignature{Syntax: "json", Files: []string{"*.tf.json"},
			Match: []aggrega.PathMatch{{Path: "resource", Is: "object"}}},
		aggrega.DetectSignature{Syntax: "json", Files: []string{"*.tf.json"},
			Match: []aggrega.PathMatch{{Path: "module", Is: "object"}}},
		aggrega.DetectSignature{Syntax: "hcl", Files: []string{"*.tfvars"}},
		aggrega.DetectSignature{Syntax: "json", Files: []string{"*.tfvars.json"}},
		aggrega.DetectSignature{Syntax: "hcl", Files: []string{".terraform.lock.hcl"},
			Match: []aggrega.PathMatch{{Path: "provider", Is: "present"}}},
		aggrega.DetectSignature{Syntax: "json", Files: []string{".terraform/modules/modules.json"},
			Match: []aggrega.PathMatch{{Path: "Modules", Is: "array"}}},
	)
}()

//go:wasmexport describe
func describe() int32 {
	out, err := aggrega.MarshalDescriptor(descriptor())
	if err != nil {
		pdk.SetError(err)
		return 1
	}
	pdk.Output(out)
	return 0
}

// importArtifact is the import export. The Go function is named differently from
// the export because "import" is a Go keyword; the //go:wasmexport directive
// carries the export name the host dispatches.
//
//go:wasmexport import
func importArtifact() int32 {
	var in aggrega.ImportInput
	if err := in.DecodeCBOR(pdk.Input()); err != nil {
		pdk.SetError(fmt.Errorf("terraform importer: decode ImportInput: %w", err))
		return 1
	}

	// The parse callback is the guest's only channel to a parser: it asks the
	// host to run the parser for the syntactic format, which refuses a source
	// that is not in it with the parser's reason.
	out := tfimport.Import(in, func(syntax string, source []byte) (json.RawMessage, error) {
		return aggrega.ParseSource(syntax, source, nil)
	})

	raw, err := out.EncodeCBOR()
	if err != nil {
		pdk.SetError(fmt.Errorf("terraform importer: encode ImportOutput: %w", err))
		return 1
	}
	pdk.Output(raw)
	return 0
}

func main() {}
