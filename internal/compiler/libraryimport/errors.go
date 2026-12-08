// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package libraryimport

import (
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// ErrMappingImportShape fires when a valuesMapping $import: (or a recursive
// MappingLibrary entry body's field-root $import:) is neither a host-bearing
// reference nor a well-formed bare-name `<Library>#/mappings/<entry>` identity.
//
// A reference writing the retired `@` version separator is refused under it
// wherever it is met: by the resolution of a Release's dependencies, which meets
// the reference before anything renders and also reports it as an invalid library
// reference, and by the mapping resolver for a render that skips that resolution.
func ErrMappingImportShape() cerrors.Identity { return errMappingImportShape }

var errMappingImportShape = cerrors.Register("mapping-import-shape", cerrors.Meta{
	ShortCode: "E0045",
	Message:   "valuesMapping $import: is not a bare-name mapping-library reference (<Library>#/mappings/<entry>)",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrMappingLibraryNotFound fires when a bare-name mapping-library import
// names a MappingLibrary absent from the resolved set (the local catalog plus
// any lockfile-pinned libraries bridged in at load).
//
// It is the refusal wherever the fault is met: by the resolution of a Release's
// dependencies, which meets the reference before anything renders and also
// reports it as a reference nothing resolved, and by the mapping resolver for a
// render that skips that resolution.
//
// # Why no rule over the authored reference is declared for it
//
// The resolution refuses the reference on every surface that resolves a Release's
// dependencies before it renders, and the resolver refuses it on a render that
// skips that resolution, so a rule over the authored reference would add no
// refusal and is not declared.
//
// The resolver arms that raise this condition stay where they are: they are the
// refusal for the values mapping a FeatureRecipe carries, for a reference lifted
// out of a library entry's own body by the recursion, and for a caller assembling
// a render's input without resolving dependencies first.
func ErrMappingLibraryNotFound() cerrors.Identity { return errMappingLibraryNotFound }

var errMappingLibraryNotFound = cerrors.Register("mapping-library-not-found", cerrors.Meta{
	ShortCode: "E0046",
	Message:   "mapping-library import references a MappingLibrary not present in the catalog",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrMappingEntryNotFound fires when a bare-name mapping-library import names
// an entry absent from the resolved MappingLibrary's mappings map.
func ErrMappingEntryNotFound() cerrors.Identity { return errMappingEntryNotFound }

var errMappingEntryNotFound = cerrors.Register("mapping-entry-not-found", cerrors.Meta{
	ShortCode: "E0044",
	Message:   "mapping-library import references an entry not present in the MappingLibrary",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrWorkloadImportShape fires when a workload $import: (or a recursive
// WorkloadLibrary entry body's field-root $import:) is neither a host-bearing
// reference nor a well-formed bare-name `<Library>#/workloads/<entry>` identity.
//
// A reference writing the retired `@` version separator is refused under it
// wherever it is met: by the resolution of a Release's dependencies, which meets
// the reference before anything renders and also reports it as an invalid library
// reference, and by the workload resolver for a render that skips that resolution.
func ErrWorkloadImportShape() cerrors.Identity { return errWorkloadImportShape }

var errWorkloadImportShape = cerrors.Register("workload-import-shape", cerrors.Meta{
	ShortCode: "E0064",
	Message:   "workload $import: is not a bare-name workload-library reference (<Library>#/workloads/<entry>)",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrWorkloadLibraryNotFound fires when a bare-name workload-library import
// names a WorkloadLibrary absent from the resolved set (the local catalog plus
// any lockfile-pinned libraries bridged in at load).
//
// It is the refusal wherever the fault is met: by the resolution of a Release's
// dependencies, which meets the reference before anything renders and also
// reports it as a reference nothing resolved, and by the workload resolver for a
// render that skips that resolution.
//
// # Why no rule over the authored reference is declared for it
//
// The resolution refuses the reference on every surface that resolves a Release's
// dependencies before it renders, and the resolver refuses it on a render that
// skips that resolution, so a rule over the authored reference would add no
// refusal and is not declared.
//
// The resolver arms that raise this condition stay where they are: they are the
// refusal for the workload a FeatureRecipe carries, for a reference lifted out of
// a library entry's own body by the recursion, and for a caller assembling a
// render's input without resolving dependencies first.
func ErrWorkloadLibraryNotFound() cerrors.Identity { return errWorkloadLibraryNotFound }

var errWorkloadLibraryNotFound = cerrors.Register("workload-library-not-found", cerrors.Meta{
	ShortCode: "E0065",
	Message:   "workload-library import references a WorkloadLibrary not present in the catalog",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrWorkloadEntryNotFound fires when a bare-name workload-library import names
// an entry absent from the resolved WorkloadLibrary's workloads map.
func ErrWorkloadEntryNotFound() cerrors.Identity { return errWorkloadEntryNotFound }

var errWorkloadEntryNotFound = cerrors.Register("workload-entry-not-found", cerrors.Meta{
	ShortCode: "E0063",
	Message:   "workload-library import references an entry not present in the WorkloadLibrary",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrArtifactImportShape fires when an artifacts entry `$import:` value is
// neither a host-bearing reference nor a well-formed bare-name
// `<Library>#/artifacts/<entry>` identity — including a field-root `$import:`
// nested inside a bundle file body, which is not supported (a single bundle
// file cannot expand into another bundle; compose at the consumption site).
//
// A reference writing the retired `@` version separator is refused under it
// wherever it is met: by the resolution of a Release's dependencies, which meets
// the reference before anything renders and also reports it as an invalid library
// reference, by the rule over an artifacts entry a Recipe authors, and by the
// artifact resolver for a render that skips that resolution.
func ErrArtifactImportShape() cerrors.Identity { return errArtifactImportShape }

var errArtifactImportShape = cerrors.Register("artifact-import-shape", cerrors.Meta{
	ShortCode: "E0027",
	Message:   "artifacts $import: is not a bare-name artifact-library reference (<Library>#/artifacts/<entry>)",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrArtifactLibraryNotFound fires when a bare-name artifact-library import
// names an ArtifactLibrary absent from the resolved set (the local catalog
// plus any lockfile-pinned libraries bridged in at load).
//
// It is the refusal wherever the fault is met: by the resolution of a Release's
// dependencies, which meets the reference before anything renders and also
// reports it as a reference nothing resolved, by the rule over an artifacts entry
// a Recipe authors, and by the artifact resolver for a render that skips that
// resolution.
func ErrArtifactLibraryNotFound() cerrors.Identity { return errArtifactLibraryNotFound }

var errArtifactLibraryNotFound = cerrors.Register("artifact-library-not-found", cerrors.Meta{
	ShortCode: "E0031",
	Message:   "artifact-library import references an ArtifactLibrary not present in the catalog",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrArtifactLibraryEntryNotFound fires when a bare-name artifact-library
// import names a bundle absent from the resolved ArtifactLibrary's artifacts map.
func ErrArtifactLibraryEntryNotFound() cerrors.Identity { return errArtifactLibraryEntryNotFound }

var errArtifactLibraryEntryNotFound = cerrors.Register("artifact-library-entry-not-found", cerrors.Meta{
	ShortCode: "E0030",
	Message:   "artifact-library import references a bundle not present in the ArtifactLibrary",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrHostInLibraryImport fires when a library $import: carries a
// registry host — the `oci://…` form. It is shared by all three $import
// fragment surfaces: valuesMapping (`<Library>#/mappings/<entry>`),
// workload (`<Library>#/workloads/<entry>`) and artifacts
// (`<Library>#/artifacts/<entry>`). A library import is addressed by
// bare-name identity, never by physical registry location — the library
// name resolves against the loaded catalog and the version is supplied by
// the lockfile. A host in the reference is rejected so physical location
// cannot leak into authored source. The per-surface wrapping context names
// which surface carried the host.
//
// # Why no rule over the authored reference is declared for it
//
// The reference an entity itself authors never reaches this sentinel. A Recipe
// or FeatureRecipe carrying an `oci://` prefix at any of its three $import
// positions is refused when its document envelope is validated as the catalog
// loads, because no entity schema admits one there. That file is skipped, so the
// catalog holds nothing under the identity it declares. On the surfaces that
// resolve dependencies, the reference then fails to resolve ahead of any render,
// so no rule over the authored reference is declared for it here.
//
// What still reaches this sentinel is the reference no entity schema describes:
// one lifted out of a library entry's own body by the recursion the mapping and
// workload resolvers perform. A library entry body is under no such constraint,
// and the reference is one the consuming entity never wrote, so no rule over
// that entity's authored text can see it however completely its own references
// are covered.
//
// The arms that raise this condition therefore stay where they are: they are the
// refusal for a reference the recursion lifts out of a library entry's body, for
// the values mapping and the workload a FeatureRecipe carries, and for a caller
// assembling a render's input without loading it through the catalog first.
func ErrHostInLibraryImport() error { return errHostInLibraryImport }

// HostInLibraryImportRemedy is the remedy every raise site of
// ErrHostInLibraryImport offers an author: the reference names the library, and
// the version comes from the lockfile.
const HostInLibraryImportRemedy = "reference the library by bare-name identity"

var errHostInLibraryImport = cerrors.Register("host-in-library-import", cerrors.Meta{
	ShortCode: "E0040",
	Message:   "library $import: carries a registry host",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})
