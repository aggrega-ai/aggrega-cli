// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"

	"github.com/aggrega-ai/aggrega-cli/internal/authoredcontent"
	"github.com/aggrega-ai/aggrega-cli/internal/cliargs"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/importops"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// importFlags carries the `import` command's flag state. It is constructed per
// command so two invocations in one process cannot observe each other's flag
// values.
type importFlags struct {
	format    string
	target    string
	dryRun    bool
	outputDir string
	sync      bool
	upgrade   bool
	answers   string
}

// newImportCmd turns a foreign source description into draft Aggrega authoring
// files. It hands the source — a file, or a directory — to the import operation,
// which reads it, selects the importer for the source format, runs the importer,
// and writes the drafted files to disk — the operator's entry point to adopting
// existing infrastructure without hand-authoring the entities from scratch.
func newImportCmd() *cobra.Command {
	opts := &importFlags{}
	c := &cobra.Command{
		Use:   "import <file or directory>",
		Short: "Turn a foreign source description into draft Aggrega authoring files",
		Long: `Turn a foreign source description into draft Aggrega authoring files.

The importer reads the source, drafts Aggrega entities from it, and writes the
drafted files beneath the root of the workspace the run resolved, from whichever
folder the command is run in (creating parent directories as needed). The
translation is done by the importer plugin that advertises the source format;
import selects it, runs it, and writes what it produces. An importer in the
workspace's catalog has its .wasm read from the places a build reads a plugin
from — beside its Plugin entity in a catalog folder among them.

The compiler's core importers serve their formats in every workspace, with no
catalog entry. The first import that needs one this machine does not hold
fetches it from the workspace's default registry, holds it to the module the
compiler's release publishes, verifies its signature under that registry's
trust policy and the host functions it uses, and keeps it in the workspace's
content cache, so every later import reads it from there and reaches no
network for it. Nothing else is written for it: no lockfile, and no record of trusted
plugins. A module that does not verify is refused, and nothing is kept. Where
the module cannot be fetched — the workspace is offline, its registry cannot be
reached, or the registry does not hold it — import stops, naming the importer
and its version and what puts its module on the machine: running the import
once with the network available, where that would fetch it, or placing the
module beside a Plugin entity of that importer at that version in a catalog
folder.

The catalog an import reads is the one a build resolves against: the
workspace's catalog folders first — those AGGREGA_CATALOG_DIRS and its
configuration's catalog_dirs name, then the catalog folder at its root — and
last the catalog its default registry publishes as one signed snapshot, at
catalog/snapshot. An entity a folder holds is read in place of the published
one of the same identity — its kind, name and version, a Recipe's capability
too, and a library's name alone — and every other published entity stays in
view: the importers, the Components drafts are matched against and the Recipes
--target maps from are the folders' and the published catalog's together. The
Components and Recipes authored in a file the import's own entry in the record
beside the drafts lists are its earlier drafts, not catalog entities: they leave
the view the importer is handed and the view the import composes its Manifest
over and reads owed values against, so a re-run or a --sync is judged against
the catalog rather than against what it drafted before. The check that a Recipe
binds to --target reads the whole catalog, those drafts included. A
parser or an importer the folders hold for a syntax or a format is chosen for
it before any the published catalog holds, so a published one of another name
or a later version is no candidate for that syntax or format, unless a
plugins.importer attachment names that importer. A snapshot is fetched once:
its signature is verified under that registry's trust policy, and it is kept in
the workspace's content cache and read there as a catalog folder, held to its
digest, with no registry asked for it again. Which snapshot an import reads:
with --upgrade, the newest; otherwise the one the import's entry in the record
beside the drafts names, fetched by its digest when this machine does not hold
it; otherwise the one the workspace last fetched as the newest; otherwise the
newest. The entry an import writes names the snapshot it read by its digest. Where the snapshot
cannot be read — the workspace is offline and this machine does not hold it,
the workspace names no default_registry, or the registry cannot be reached or
publishes none — a workspace with catalog folders imports over them alone, and
a warning says why and what reads the snapshot: an import run with the network
available. Such an import keeps the snapshot its entry names, so the next
import that can read it reads the same one. A --sync whose entry names a
snapshot this machine does not hold, and cannot fetch, stops instead, naming
the snapshot: the drafts it judges were drafted against that catalog, and the
folders alone may draft them otherwise. Run it where the registry can be
reached, which keeps the snapshot on this machine for every later sync. A
workspace with no catalog folder stops instead, naming what to run, or, where the registry
publishes no snapshot, imports with no catalog, and a warning says so. A
configuration listing catalog_dirs as an empty list has no catalog folder, the
one at its root included.

The source is a file or a directory. A file is handed to the importer whole. A
directory is read into named sources: exactly the files the importer's declared
file patterns match, at any depth, each named by its path inside the directory
written with forward slashes, in sorted order, and no other file of the
directory is opened. A directory holding the folder aggrega build writes to —
dist/ beneath the workspace root — is read without it, and without the
workspace's catalog folders and its content cache (the artifact_cache_dir
folder): nothing in those folders is recognized or handed to the importer, so a
directory you have built, or that sits beside a catalog, is read as the project
it holds, and a directory that is one of those folders, or lies inside one, is
read as named. A link inside the directory is never followed out
of it: the directory is held to itself wherever it lies, inside the workspace or
outside it, so a link leading out of it — to a directory, or to a file the
importer's patterns match (any importer's, when the format is recognized) — is
refused before anything is read. A link to a directory is never entered, and a
link to a file no pattern matches is passed over unread. An importer that
declares no file patterns reads one file and refuses a directory, and a
directory holding no file its patterns match is refused too. The files the
importer's attachment names under with: sources reach it beside the directory's
files, under their own base names, and a name the two share is refused rather
than one hiding the other.

A plugins.importer attachment attaches the importer its uri names by identity
and version — importer/<name>:<version>, as plugin add importer writes it. An
attached importer that advertises the source format is the one that runs, at
the version its uri names, whatever other importers advertise the format too.
Where more than one importer advertises the format and no single one of them is
attached, import stops and names the importers it could not choose between. The
core importers are among them: a workspace whose catalog holds an importer of
another name for a format a core importer serves attaches the one it wants.
Within one name the highest version runs, and an importer the catalog holds at
the name and version of a core importer, with its module beside it, runs in
its place. A Plugin entity of a core importer's name with no module beside it
is no candidate: the core importer runs in its place at its own version, and
at another version the entity stays a candidate only where an attachment names
exactly that version, or where no importer of that name that can run
advertises the format. An attachment's
with: sources and settings are handed to the importer it attaches and to no
other, so an importer no attachment names is handed none.

Pass --output-dir to write the drafts beneath another directory instead. A
relative path resolves against the directory you run the command in, as every
path you type does, and a drive named bare on Windows, such as D:, is the
current directory on that drive. The directory is resolved before any draft is
placed beneath it, so a draft whose path opens with a separator lands beneath
it rather than at the top of the drive. A directory you name outside
the workspace is used where you named it, and what is written beneath it is
held to it. Wherever the drafts go, a link on the way to one that leads out of
the workspace — or, beneath a directory you named outside it, out of that
directory — is refused, and nothing is written.

Pass --target to draft, beside the importer's drafts, the Manifest the drafted
Release builds against for one provider. The target is a provider capability —
the word a Recipe's spec.capability binds to, such as compose or helm. For each
component type and each feature type the drafts need — on the drafted
Aggregate's components, their connections and its subsystems, on the catalog
Aggregates it composes, and on the drafted Release's attachments — in the order
the drafts first declare it, import looks in the workspace's catalog for the
Recipes, or for a feature type the feature recipes, that implement the type and
bind to that capability: where there is exactly one — several versions of one
count as one — the Manifest maps the type to it by its capability-qualified name
with no version, such as compose/postgres, which the first pull pins in the
lockfile at the highest version available; where there are several of different
names, it maps the one named after the type itself, such as helm/postgres for
core/datastore/postgres; where there is none, or several with none so named, the
type is left unmapped and a warning names it and why, so a build of the drafts
stops naming each instance or attachment of it until you add the mapping. Where
the importer drafts the Manifest itself, to choose the Recipe one instance
renders through or a feature recipe among several, each mapping it wrote that
the catalog offers for that type and capability is kept, any other is dropped
with a warning, and the types it leaves are mapped as above. The Manifest is
written as manifest.yaml beside the drafted Release, with the Release's name
and version, and the Release's spec.manifest is set to that name — the comment
the importer wrote in its place is replaced, and nothing else in the Release
changes. A Release that already names a Manifest is left as it is; where the
import drafts no Release, the Manifest is drafted beside the Aggregate, with its
name and version, and nothing references it. The Manifest and the edited
Release are drafts like the others: recorded, held inside the output directory,
and shown by --dry-run. A target no Recipe in the catalog binds to stops the
import before the importer runs, naming the target and the capabilities the
catalog's Recipes bind to, and nothing is written. Without --target the import
drafts for the target the earlier import was given, under --sync; otherwise for
the target the importer declares its drafts default to, where a Recipe in the
catalog binds to it, and an information diagnostic says so; otherwise no
Manifest is drafted and the drafts are the importer's alone, and where the
importer declares a default no Recipe binds to, an information diagnostic says
why.

Beside its drafts, every import that drafts anything writes its entry in
.aggrega-import.json, the record of what imports wrote there. The record holds
one entry per import format, sorted by format, and each names its format, the
target the import was given, where it was given one, the catalog snapshot it
read, where it read one, and each drafted file and, in a drafted Aggregate or
Release, each key at every depth, with a digest of the text written there; any
other drafted file is recorded whole. A key's text is its line, its value's
lines where its value is not a mapping of keys, and the comment lines written
directly above it at its own indentation. An import replaces its own format's
entry, or adds it, and writes every other entry back as it found it, so imports
of different formats into one directory each keep their own entry and each can
be synced. A record an older version wrote, holding one import's fields and no
format, is read as one entry naming no format, and an import without --sync
keeps it as it is beside its own, reading of it only the catalog snapshot it
names: its target and its answers file may be another import's. A record that
cannot be read stops --sync;
an import without --sync writes it anew, holding its own entry alone, and a
warning says that the entries it held for other formats' imports are lost. The
record is JSON, so nothing that reads the workspace's YAML documents reads it;
keep it beside the drafts for as long as you mean to sync them.

Some values no source can hold: the image of an application built from your
own code, the email of an owner account, a model the source does not name, the
name of a secret resource. The drafts write each such value as an empty
string under a comment saying what it is. After drafting, import reads every
drafted document against its own schema and against the catalog schema of each
Component, Feature and connection it declares, and lists every value still
empty where that schema requires one, or where it declares the key and nothing
supplied it, and in the drafted Release also where the draft leaves a value for
the Release under a key an object of that schema open to any key admits — such
as the identifier of an existing resource the source names in a form the drafts
do not carry, never an empty string the source itself writes there — each
described by the schema's own description, or else by the comment above the
key. The values are
answered from the answers file: --answers names it, and without it import reads
the one the import's entry in the record beside the drafts names, or else
import-answers.yaml beside the source file, or inside the source directory. The answers file holds, under
each drafted file's path, the key path inside that document and its answer as a
string, with the schema's description in a comment above each key. Each answer
is written into the drafts before anything is written or recorded, so an import
of the same source, and --sync, read the same answers and draft the same files.
An answer for a key these drafts do not leave empty — one only another
target's drafts ask for, say — is kept in the file and not applied, so one
answers file serves every target: import adds the keys it owes, sets the
answers it is given, and leaves every other key and comment as it is, writing
the file only where that changes it. The import's entry in the record beside
the drafts names the answers file where it is not the one beside the source,
and holds no answer.

The answers file never holds a secret. A secret's value — one its schema marks
sensitive — is answered with where the secret comes from: a variable name, a
reference such as ${OPENAI_API_KEY}, or the form the key's own comment names for the
target drafted.
Anything else is refused, naming the key and never the answer, and nothing is
written.

Where standard input and standard output are both a terminal, and --dry-run is
not given, import asks one question for each value the answers file leaves
unanswered, worded from the schema's description; an empty answer leaves the
value for later, and a secret's answer that is not a name is refused and asked
again. Every answer is written into the answers file, so a later run asks
nothing. Anywhere else — a pipe, continuous integration, the assistant's import
tool, the editor — nothing is asked: the drafts keep their empty values, the
answers file is written with every owed key present and empty, each owed value
is named on standard error, and import exits 1 with one sentence saying how
many values are owed and where to write them. Under --dry-run nothing is asked
and nothing is written: each owed value is named on standard error, and the
exit status is the dry run's own.

When the drafts include a Release, owe nothing, and the importer finished,
import pulls that Release's dependencies once the drafts are written, exactly
as aggrega pull --release does, writing its release.lock, so aggrega validate
and aggrega build work on the drafts at once. Under --offline nothing is pulled,
and import names the aggrega pull to run next. A pull that fails leaves the
drafts written and stops import, naming why and the pull to run once it is
fixed.

An import never writes over an Aggregate, Component, Feature, Recipe or
FeatureRecipe already at one of its drafted paths: an author goes on editing
such a document once it is drafted, so import stops, naming it and --sync, and
writes nothing — under --dry-run too. Where another format's import into the
directory drafted it, and that import's entry in the record lists it, import
names that import and --output-dir instead, since a sync of this format would
not bring it up to date. Every other file already at a drafted path is written
over, and a file an earlier import drafted that this one does not draft is left
where it is.

--sync brings what an earlier import drafted up to date with the source instead,
changing only what the import wrote. A sync reads and writes its own format's
entry in the record, and leaves every other as it is. A sync of a format the
record holds no entry for reads the entry naming no format, where there is one,
as its own only where that entry lists a file the sync drafts, and then writes
it back under its format; otherwise the sync stops, naming the record, and
writes and removes nothing, since that entry may be another import's. A sync
given no --target drafts for the target its entry names, so it drafts the
Manifest the earlier import drafted;
given one, it drafts for that target and records it in place of the one
recorded. A recorded target no Recipe in the catalog binds to stops the sync as
a target you pass does, saying the target is the recorded one. It judges every
part three ways — what its entry says the import last wrote there, what is on
disk, and what the source drafts now:

  - a part the source left as the import last wrote it stays exactly as it is
    on disk, whether or not you edited it;
  - a part the source changed is written anew, where it is on disk as the
    import last wrote it;
  - a part the source dropped is removed, where it is as the import last wrote
    it and holds nothing you added — a drafted file is deleted whole;
  - a part the source gained is added beside the parts the draft names around
    it.

Everything else stays byte for byte: a key you added anywhere — a parameter, a
Feature, under a drafted Component instance too, another Component, the
environment a drafted Release leaves for you — a comment not written directly
above a drafted key, and every file its entry does not list, another format's
drafts among them. Before anything is written, standard error names each part
that drifted, one line each:

  added|removed|changed <key> in <file>
  added|removed|changed <file>

Where the sync would change or remove a part you edited, add a part where you
already wrote one, or remove a part holding something you added, import stops,
naming each such part and why, and writes no draft (an answer you typed is kept
in the answers file); reconcile them by hand and sync again. A comment you write directly above a drafted key edits that key.
An Aggregate, Component, Feature, Recipe or FeatureRecipe at a drafted path
that its entry does not list stops the sync too, saying so — naming another
format's import where that import's entry lists it — as does a record that
cannot be read. Where the importer reports a diagnostic that stops the import,
a sync writes nothing. A sync into a directory whose record holds no entry it
reads, and nothing at its drafted paths, writes the whole draft.

With --sync, --dry-run writes nothing and names the same drift, or stops on the
same conflicts, and the exit status says which: 0 when the drafts are in step
with the source, 2 when they drifted, and 1 on an error or when the sync is
refused. Standard output carries the files the sync would write, with the
content it would give them.

On Windows, a draft whose path holds a part Windows cannot hold as written — a
name it reserves for a device, such as NUL or aux, with or without an extension
and in any letter case, or a part ending in a full stop or a space — is refused
naming the draft, and nothing is written. On every other platform such a draft
is written as it is named.

The source format selects how the importer reads the source. Pass --format to
name it explicitly. When --format is omitted, import recognizes the format by
the signatures the importers declare — the workspace catalog's and the core
importers' alike: each names the syntax a source is read in, the file names it
applies to and the paths its parsed tree must or must not carry. A file is
parsed once for each syntax a signature applying to its name reads it in, and
the format of the one importer whose signature matches is the one read. The
signatures of the Langflow, Flowise and n8n importers, the MCP importer's for a
registry server description and the LangGraph importer's for a configuration
naming its schema, read a file as JSON and name no file, and
the Dify and Agent Framework importers' read it as YAML and name no file, so
recognizing a file imported on its own reads it as JSON and as YAML too. The Dify importer
recognizes an application Dify exports, under any name, by app at its kind and
by the application's mode at app.mode and the DSL's version at version.
The MCP importer recognizes a client's configuration by its name — .mcp.json,
claude_desktop_config.json and .cursor/mcp.json read as JSON, .vscode/mcp.json
read as JSON with comments, as Visual Studio Code reads it — so such a file under
another name is imported naming --format mcp. The Compose importer reads a file as YAML and recognizes it by the names
Compose reads by default — compose.yaml, compose.yml, docker-compose.yml and
docker-compose.yaml, and their override files compose.override.yml,
compose.override.yaml, docker-compose.override.yml and
docker-compose.override.yaml — and an object at services, so a Compose file
under another name is imported naming --format compose. The CrewAI importer
recognizes a project's declarations by their names: config/agents.yaml and
config/tasks.yaml, read as YAML, and crew.jsonc holding a list at agents and
agents/<name>.jsonc holding a role, read as JSON with comments, as are their
strict-JSON spellings crew.json and agents/<name>.json, a .json file not being
read where its .jsonc spelling is handed too; it is handed those files and no
other, so a crew's program is never read. The LangGraph importer recognizes an
application's configuration, read as JSON with an object at graphs, by its name,
langgraph.json, or, under any name, by https://langgra.ph/schema.json at its
$schema; of a directory it is handed that file alone, so neither the
application's code nor an environment file is ever read, and the environment
file a configuration names is read, for its variables' names alone, only where
the importer's with.sources hands it. The Google ADK importer recognizes an application's root agent
configuration, read as YAML, by its name, root_agent.yaml, and an agent's name
with its instruction or its agent_class; of a directory it is handed each
root_agent.yaml alone, so neither the application's code nor its environment
file is ever read, and the configuration a sub_agents entry names is read only
where the importer's with.sources hands it. The Agent Framework importer
recognizes a declarative agent, under any name, by Prompt at its kind and an
object at its model, read as YAML; it names no file, so a directory is never
handed to it, and a declarative agent is imported as a file of its own. The
CloudFormation, Terraform and Azure Resource Manager schema importers draft no
Aggregate: they draft a Component and a Recipe for each resource type the
importer's resource_types setting names, or for the one type a source holds, and
they are read as JSON. The cloudformation-schema importer recognizes a
resource type's provider schema, in any .json file, by typeName and properties,
and the output of describe-type by TypeName and Schema; the terraform-schema
importer recognizes the export of terraform providers schema -json, in any .json
file, by format_version and provider_schemas; the arm-schema importer recognizes
a Bicep types.json by its first entry's $type. The arm importer reads an
Azure Resource Manager template, in any .json file, as JSON with comments,
recognized by an $schema beginning https://schema.management.azure.com/schemas/
with resources, and its parameters file by that $schema with an object at
parameters; it drafts an Aggregate, a Release and the catalog entities a
resource no Component covers is drafted as, and, where an import names no
--target, a Manifest for arm, where a Recipe in the catalog binds to it. The
cloudformation importer reads a CloudFormation template, an AWS SAM template
among them, in YAML or JSON, recognized by an AWSTemplateFormatVersion line, or
by a Transform beside its Resources, and the parameters file beside it, in any
of the forms the AWS CLI reads; a template with neither a version line nor a
Transform is imported with --format cloudformation. It drafts an Aggregate, a
Release and the catalog entities a resource no Component covers is drafted as,
and, where an import names no --target, a Manifest for cloudformation. The
terraform importer reads a Terraform or OpenTofu configuration, in HCL or JSON,
recognized by a .tf file holding a resource, module, data, variable, output,
provider, terraform or locals block, or a .tf.json file holding resources or
module calls, with the local modules it calls, the variable files, the record of
the modules terraform init installed and the dependency lock file beside it; a
directory is recognized by those files alone. It differs from terraform-schema,
which reads the export of terraform providers schema -json and drafts the
Components and Recipes a provider's resources would take, in that terraform reads
a configuration's own resources: it drafts an Aggregate, a Release and the
catalog entities a resource no Component covers is drafted as, and, where an
import names no --target, a Manifest for terraform. A directory is
recognized the same way over the files it holds: each signature is tried against the files
its file names match, and a signature that names no file applies to none of
them. If no signature matches, import stops, asks for --format and names the
formats the importers advertise — or, for a directory, asks for one of its
files imported on its own or for a format whose importer declares file
patterns, naming only those; if signatures of more than one format match,
it stops and names them. It does not guess. Recognition reads nothing but the
source — of a directory, only the files a signature's file names match — and
reaches no network.

The format also chooses the import's entry in the record beside the drafts,
which names the catalog snapshot the import reads, so it is settled before that
snapshot is read: --format names it; under --sync, a record holding one entry
gives that entry's format; and where the record holds entries of several
formats and --format is not given, the source is recognized first by the
importers of the workspace's catalog folders and the core importers alone.
Where none of them recognizes it, import stops, asking for --format and naming
the formats the record holds.

Recognition and the importer read the source through the parser the
workspace's catalog serves for its syntax, and, for a syntax the catalog
serves no parser for, through the parser the compiler itself carries for it —
JSON, JSON with comments and YAML among them — so a workspace whose catalog holds no parser still
recognizes and imports a source the core importers read. Where the catalog
serves a parser for a syntax, the compiler's own plays no part in reading it.
The compiler's parsers are part of the binary, so nothing is fetched for one.
A syntax neither serves stops the import, naming the syntax no parser serves,
and a source its parser refuses stops the import with the parser's reason.

Before the drafted output, import names on standard error the format it read
the source as and the directory the drafted paths are relative to, then any
diagnostics the importer reported, each followed by a ` + "`  suggestion:`" + ` line where
the importer sent a remediation hint for it, then one line for each source node
the importer mapped, in the importer's order:

  mapped <node id> (<node type>) to <target> as a <mode>, <tier> at <score>

naming the catalog Component or draft it chose for the node, whether it is
referenced or drafted, the match tier, and the score of the best candidate it
weighed. A node the importer weighed no candidate for has no score, and its line
ends at the tier; a node it made no choice for reads "made no choice for <node
id> (<node type>)"; then, under --sync, the drift lines. Standard output
carries only the result — the paths written, and under --sync the paths
removed, or the drafted files themselves under --dry-run — so it can be piped
unchanged.

--dry-run does everything import does except write: standard output carries one
document listing each drafted file's path and its content, so the result can be
reviewed, parsed or piped before anything reaches disk. Every other behaviour is
the write's — the same importer runs over the same source and reports the same
diagnostics — so what a dry run shows is what a write would put on disk, and a
source the write would refuse is refused here too.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// The source is a path typed here, and it is handed on as typed: the
			// operation reads it, a file or a directory, so this surface reads
			// nothing of its own.
			path := args[0]

			rw, err := workspaceFromContext(cmd.Context())
			if err != nil {
				return err
			}

			// A destination named on the command line is a path typed here, and it
			// is handed on as typed: the operation resolves a directory it is
			// named against the folder the command runs in, as every typed path is,
			// in the one place every surface's named directory is made a directory
			// path, and the first line names the directory that resolution gave. With
			// none named, none is handed: the operation's own default — the root of
			// the workspace the run resolved — is the command's, so the command line
			// and every other surface naming no destination land their drafts in one
			// place.
			outputDir := opts.outputDir

			// The flag is turned into a delivery once, here, and every branch
			// below reads that value through its own predicate rather than
			// re-reading the flag. The flag and the delivery carry the same
			// answer today, and a second branch on the flag would be a second
			// spelling of one question — the spelling that stops moving the day a
			// third delivery is admitted.
			delivery := authoredcontent.DeliveryFor(opts.dryRun)
			res, err := importops.Import(cmd.Context(), rw, importops.Options{
				SourcePath:    path,
				SourceName:    path,
				Format:        opts.format,
				Target:        opts.target,
				OutputDir:     outputDir,
				Sync:          opts.sync,
				Upgrade:       opts.upgrade,
				Delivery:      delivery,
				ResolvePlugin: importPluginBytes,
				// The answers file is a path typed here, handed on as typed: the
				// operation resolves it against the folder the command runs in.
				Answers: opts.answers,
				// A question is put only where a person can answer it: standard
				// input and standard output are both a terminal. Anywhere else the
				// asking is left unset, and the import reports what is owed rather
				// than waiting on an answer nobody can give.
				Ask:  importAsker(cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()),
				Pull: importPull(rw, cmd.ErrOrStderr()),
				// The import's commentary — how the source was read, then what the
				// importer reported about it, then how it mapped each node, then
				// what drifted — goes to the error stream, and it goes there once
				// everything is judged and before anything is written. Under
				// --dry-run the standard output stream holds one parseable document
				// and nothing else, so a commentary line there would corrupt what a
				// caller is parsing; putting all of it on one stream is also what
				// lets a reader see which importer raised an unmapped-node warning
				// and what it chose for that node.
				BeforeWrite: func(res importops.Result) {
					reportImportPreamble(cmd.ErrOrStderr(), res)
					reportImportDiagnostics(cmd.ErrOrStderr(), res.Diagnostics)
					reportImportDecisions(cmd.ErrOrStderr(), res.Decisions)
					reportImportDrift(cmd.ErrOrStderr(), res.Drift)
				},
			})
			if err != nil {
				return err
			}

			if delivery.Reports() {
				if err := reportImportedFiles(cmd.OutOrStdout(), res.Files); err != nil {
					return err
				}
			} else {
				for _, name := range res.Written {
					fmt.Fprintf(cmd.OutOrStdout(), "wrote %s\n", name)
				}
				for _, name := range res.Removed {
					fmt.Fprintf(cmd.OutOrStdout(), "removed %s\n", name)
				}
				if res.AnswersWritten {
					fmt.Fprintf(cmd.OutOrStdout(), "wrote %s\n", res.AnswersPath())
				}
			}

			// A pull that failed leaves the drafts written, so what reached disk is
			// reported above before the refusal is.
			if halt := res.Refusal(); halt != nil {
				return halt
			}
			if owed := res.OwedRefusal(); owed != nil {
				return owed
			}
			if pull := res.PullRefusal(); pull != nil {
				return pull
			}
			// Under --sync --dry-run the exit status says whether the drafts drifted,
			// so a check can fail on drift without reading the lines above. The
			// lines already say which parts, so the status carries no message of
			// its own.
			if opts.sync && delivery.Reports() && len(res.Drift) > 0 {
				return exitCodeError{code: importDriftExitStatus}
			}
			return nil
		},
	}
	c.Flags().StringVar(&opts.format, "format", "", "Name the source format explicitly, overriding detection by the importers' signatures (for example langflow, flowise, n8n, mcp, compose, dify, crewai, langgraph, google-adk, agent-framework, cloudformation-schema, terraform-schema, arm-schema, arm, cloudformation or terraform)")
	c.Flags().StringVar(&opts.target, "target", "", "Draft a Manifest for this provider capability — the word a Recipe's spec.capability binds to, for example compose or helm — mapping each component type and feature type the drafts need to the Recipe or feature recipe of that capability the workspace's catalog offers for it, the one there is or, among several, the one named after the type, and point the drafted Release at it. A capability no Recipe in the catalog binds to is refused before the importer runs. Without it the import drafts for the target the importer declares its drafts default to, where a Recipe in the catalog binds to it; an importer declaring none, or one no Recipe binds to, drafts no Manifest; --sync reuses the target the earlier import was given.")
	c.Flags().BoolVar(&opts.dryRun, "dry-run", false, "Do everything except write: hand back the drafted files as content, naming the file each is for, and create or modify nothing. Every other behaviour is the write's, the importer run included. Without it the drafts are written to disk.")
	c.Flags().StringVar(&opts.outputDir, "output-dir", "", "Directory the drafted files are written under. A relative path resolves against the directory you run the command in, and a drive named bare on Windows, such as D:, is the current directory on that drive. Without it the drafts are written beneath the root of the workspace the run resolved.")
	c.Flags().BoolVar(&opts.sync, "sync", false, "Bring what an earlier import drafted up to date with the source, changing only what the import wrote, as its entry in the record beside the drafts lists it, and naming each part that drifted. With --dry-run, exit 0 when in step, 2 when drifted, 1 on an error or a refusal.")
	c.Flags().StringVar(&opts.answers, "answers", "", "The answers file the values the drafts leave empty that no source can hold are read from and written to: under each drafted file's path, the key path inside it and its answer. A relative path resolves against the directory you run the command in. Without it, the answers file the import's entry in the record beside the drafts names, or else import-answers.yaml beside the source file, or inside the source directory. A secret's answer is the name of where the secret comes from, never the secret itself.")
	c.Flags().BoolVar(&opts.upgrade, "upgrade", false, "Re-read the published catalog from current registry state: fetch the newest catalog snapshot the workspace's default registry publishes, verify it, and import against it, holding it as the snapshot this workspace reads from then on in place of the one it holds or the one the import's entry in the record beside the drafts names. The snapshot is read behind the workspace's catalog folders, where it has some. It is refused under --offline, and where no default registry is named or the registry cannot be reached")
	cliargs.Declare(c, cliargs.Positional{Forms: []cliargs.Form{{Args: []cliargs.Arg{{Name: "file or directory"}}}}}, nil)
	return c
}

// importAsker returns how this command puts a value the drafts owe to a person,
// or nil where nobody can answer: standard input or standard output is not a
// terminal. The terminal is asked through the command line's one pair of
// detectors — the input's (isTerminal) and an output stream's (fileTerminal) —
// so this surface and every other prompt the command line makes agree about
// whether a person is there.
//
// Each question goes to errOut, so standard output keeps carrying only the
// result, and each answer is one line read from in, through one reader so a
// line typed ahead is not lost between questions. End of input stops the asking.
func importAsker(in io.Reader, out, errOut io.Writer) importops.Ask {
	if !isTerminal() || !fileTerminal(out) {
		return nil
	}
	lines := bufio.NewReader(in)
	opened := false
	return func(o importops.Owed, refused string) (string, error) {
		if !opened {
			opened = true
			fmt.Fprintln(errOut, "The drafts leave values empty that the source cannot hold. Answer each one, or press "+
				"Enter to leave it for later in the answers file:")
		}
		if refused != "" {
			fmt.Fprintf(errOut, "  refused: %s\n", refused)
		} else {
			fmt.Fprintf(errOut, "\n%s %s\n  %s\n", o.File, o.Key(), o.Question())
			if advice := o.SecretAdvice(); advice != "" {
				fmt.Fprintln(errOut, "  "+advice)
			}
		}
		fmt.Fprint(errOut, "> ")
		line, err := lines.ReadString('\n')
		if err != nil && line == "" {
			fmt.Fprintln(errOut)
			return "", err
		}
		return strings.TrimSpace(line), nil
	}
}

// importPull returns how this command pulls the dependencies of the Release an
// import drafted: the pull command's own path, run over the workspace the import
// resolved, as a build's automatic fill runs it, with its account written to
// errOut so standard output keeps carrying only the import's result. Its account
// is shown there as it is written, so it hands the import no line of it to carry.
func importPull(rw *workspaceconfig.ResolvedWorkspace, errOut io.Writer) func(context.Context, string) ([]string, error) {
	return func(ctx context.Context, release string) ([]string, error) {
		return nil, pullRun(ctx, pullConfig{
			ReleasePath: release,
			ws:          rw,
			DiagOut:     errOut,
			Out:         errOut,
			diag:        withProcessDisplay(buildDiagOptions{quiet: true}),
		})
	}
}

// importDriftExitStatus is the exit status of `import --sync --dry-run` when the
// drafts drifted from the source: 0 is in step, and 1 stays every error and
// refusal, so a check reading only the status tells the three apart.
const importDriftExitStatus = 2

// reportImportDrift writes one line per part a sync brings up to date, in the
// order the draft names them. The sentence is the shared one
// ([importops.DriftLine]), so the assistant's import tool words the same drift
// the same way. An import that is not a sync, and a sync in step, add no line.
func reportImportDrift(w io.Writer, drift []importops.Drift) {
	for _, d := range drift {
		fmt.Fprintln(w, importops.DriftLine(d))
	}
}

// importPluginBytes resolves an importer or parser plugin URI to its module
// bytes through the shared plugin cascade.
//
// It is an adapter rather than a second resolution: the cascade it binds is the
// one the install path, the plugin listing and the runtime plugin runner all
// build from, so a URI one path accepts every other path resolves identically.
// It exists because that cascade's inputs are derived here, in the command
// package, and the operations layer takes the resolution as a seam rather than
// rebuilding it.
//
// The one input it adds is colocated, the directories beside the Plugin entities
// of the catalog view the import seam loaded to select the importer. With them
// the cascade reads a module laid down beside its entity in a catalog directory,
// as a build does, so an importer authored there runs without being published.
// They arrive from that seam rather than being derived here, because only the
// view that selected the plugin knows where its entity sits. The install path,
// the plugin listing and the runtime plugin runner hand none, so what they
// resolve is unchanged.
func importPluginBytes(rw *workspaceconfig.ResolvedWorkspace, uri string,
	colocated map[string]pluginpath.ColocatedDir) (pluginpath.ResolvedPlugin, error) {
	in := workspacePluginResolutionInputs(rw)
	in.colocatedDirs = colocated
	return resolvePluginURI(uri, in)
}

// reportImportedFiles hands the drafted files back as content instead of
// writing them, in the reported form every capability that reports authored
// content answers with.
//
// The form is the shared one rather than a framing written here, and the
// difference is what makes the output parseable rather than a matter of taste.
// A header-line-per-file concatenation cannot be read back: a drafted file
// whose own first line begins with the header marker is indistinguishable from
// the start of the next file, so there is no parse
// that recovers the set, and a caller piping the stream has to invent an
// escaping convention the producer never applied. The shared form is one YAML
// document carrying a documents list, so a caller reads it with the parser it
// already has and content beginning with a comment or a document marker needs
// no escaping at all.
//
// Each entry carries the path the importer returned, relative to the output
// root the commentary line names — the same path the writing delivery lands the
// file at, so what is reported and what would be written address one file.
//
// The files are reported in the order the importer returned them, which the
// shared writer preserves, so the same source reports the same bytes.
func reportImportedFiles(w io.Writer, files []abi.ScaffoldFile) error {
	docs := make([]authoredcontent.Document, 0, len(files))
	for _, f := range files {
		docs = append(docs, authoredcontent.Document{Path: f.Path, Content: f.Content})
	}
	return authoredcontent.Report(w, docs)
}

// reportImportPreamble writes the one line that says how to read everything the
// import prints after it: the source format it ran for, and the directory the
// drafted paths are relative to.
//
// The format is what says which importer read the file, and it is the one fact
// the drafted output does not already carry — with --format omitted the format
// is recognised by the signatures the importers declare, and nothing
// else says which format they recognised. It is named on every run rather than only on a recognised
// one: conditioning the line on how the format was arrived at would make the
// output depend on the route to the fact rather than on the fact, and would put
// a second reading of "was this named explicitly" at a surface whose job is to
// report what the import did.
//
// The output root is named because every drafted path is relative to it and
// carries no anchor of its own — the wrote lines under a writing delivery and
// the reported paths under --dry-run are both root-relative. It is therefore
// true under both deliveries, which is why the line frames the paths rather
// than claiming a destination: under --dry-run nothing is written anywhere, and
// a line announcing a directory the run never touched would be worse than no
// line at all.
//
// The root is a full path — the workspace root where the run named no
// destination, and the --output-dir it named otherwise — and it is printed as
// the command line prints every location it reports, as written rather than
// quoted, so a Windows path reads with its own separators rather than each one
// doubled.
//
// Both are read from the result rather than from the values passed to the call,
// so the line names what the import actually ran with and the two cannot come
// to disagree.
func reportImportPreamble(w io.Writer, res importops.Result) {
	fmt.Fprintf(w, "read as the %s format, with drafted paths relative to %s\n", res.Format, res.OutputDir)
}

// reportImportDiagnostics writes each importer diagnostic to w as a
// "severity: message" line, in the order the importer returned them, so an
// unresolved node or an ambiguous mapping is surfaced loudly rather than
// silently dropped. A diagnostic whose importer sent a remediation hint is
// followed by the hint on its own line ([pipeline.SuggestionLine]).
func reportImportDiagnostics(w io.Writer, diags []abi.Diagnostic) {
	for _, d := range diags {
		fmt.Fprintf(w, "%s: %s\n", d.Severity, d.Message)
		if d.Suggest != "" {
			fmt.Fprintln(w, pipeline.SuggestionLine(d.Suggest))
		}
	}
}

// reportImportDecisions writes one line per mapping decision the importer
// returned, in its order, so an author sees what each source node was mapped to
// and how sure the importer was — where the import guessed — without opening the
// drafts. The sentence is the shared one ([importops.DecisionLine]), so the
// assistant's import tool words the same decision the same way. An importer that
// reports no decisions adds no line.
func reportImportDecisions(w io.Writer, decisions []abi.ImportDecision) {
	for _, d := range decisions {
		fmt.Fprintln(w, importops.DecisionLine(d))
	}
}
