# Aggrega

[![Four short clips in turn: Install runs the one-line installer and aggrega version; Use with AI has Claude Code turn a LangGraph agent into an Aggrega workspace through Aggrega's MCP tools, then validate and build it; VS Code drafts an entity and draws the workspace as a graph; Docker and Kubernetes starts the build with Docker Compose, chats with the agent, then builds Kubernetes manifests](docs/assets/aggrega-demo.gif)](https://aggrega.ai/#demo)

Aggrega is an open-source compiler for infrastructure as code in the AI era.
You can describe your applications and systems using a catalog of configurable
components. The compiler will check and validate the description, pointing at each
error it finds. The build is reproducible and compatible with GitOps concepts.
The compiler produces files in the languages you already know, which can be deployed 
with CI and deployment tools you are used to.
The language and the catalog support advanced concepts like the relationship between components,
policies, for example an agentic AI system with flows of information and guardrails.

- **Developers describe, Ops implement.** Developers declare components, their
  features and who uses whom; the platform team decides how and where each one
  runs.
- **One application, many platforms.** The same application runs on Docker
  Compose on a laptop and on Kubernetes in production: changing target changes a
  mapping, not your code.
- **Reproducible and governed.** Same input, same output, with every dependency
  pinned in a lockfile. Your policies plug into the compiler and stop a build
  that breaks them, saying what to fix.

This repository holds the compiler and its command-line interface, the `aggrega`
binary.

## An Aggregate and its Release

The developer's Aggregate declares a web application, the PostgreSQL database it
uses and the connection between them:

<!-- quotes: examples:quickstart-web/1/aggregate.yaml -->
```yaml
kind: Aggregate
[… omitted: the metadata]
spec:
  components:
    [… omitted: comments]
    web:
      type: core/compute/server
      [… omitted: the password the application signs in with]
      uses:
        database:
          db:
            target: db
```

The Release places that Aggregate: it names the Manifest that decides where it
runs and the image the web application runs.

<!-- quotes: examples:quickstart-web/1/release.yaml -->
```yaml
kind: Release
[… omitted: the metadata]
spec:
  aggregate: quickstart-web
  manifest: quickstart-web-compose
  components:
    web:
      infra:
        [… omitted: comments]
        image: hub.aggrega.ai/tools/quickstart-web:1.1.0@sha256:72d42d6db51d34d1268108eca1989e1467ccb2c66d15ed3e50ca97e09003c8fb
        [… omitted: comments]
        port: 8080
```

[The example](https://aggrega.ai/docs/language-reference/examples/quickstart-web/) shows every file and what `aggrega build` writes from
them, then grows the application step by step, from Docker Compose on your
machine to Terraform for AWS.

Aggrega writes Helm charts, Kubernetes manifests, Docker Compose files,
Terraform and CloudFormation files from the same kind of description.

## Install

`curl -fsSL https://aggrega.ai/install.sh | sh` on Linux and macOS, or
`irm https://aggrega.ai/install.ps1 | iex` in PowerShell on Windows, installs the
`aggrega` binary for the current user.
[Install Aggrega](https://aggrega.ai/docs/install/#install-the-binary) covers what
the command does, the manual download, and connecting an AI assistant.

## Use it with your AI assistant

An assistant that can run commands on your machine can install Aggrega, add the
Aggrega skill to itself and connect itself to the Aggrega MCP server, from one
prompt you paste into it:
[Set up Aggrega with your AI assistant](https://aggrega.ai/docs/ai-assistants/set-up/)
gives the prompt. To connect a client yourself, follow
[Connect an MCP client](https://aggrega.ai/docs/install/#connect-an-mcp-client).

## Use it in your editor

The [Aggrega extension for Visual Studio Code](https://github.com/aggrega-ai/aggrega-vscode-extension)
brings validation, navigation, hover and completion to Aggrega YAML, backed by
the `aggrega` binary.

## How it works

Aggrega is an Ahead-of-Time compiler: it reads the files you author and writes
static artifacts, byte-identical for identical input, and leaves deploying them
to other tools, such as ArgoCD or Flux. It has no access to runtime
information, so it never reaches a running cluster or a cloud account; it builds
no images and reconciles no state.

Three of Aggrega's invariants (identical output, nothing emitted that was not
declared, and every connection value reaching the consumers its connections
name) are stated as theorems in Lean about a model of the compiler's shared
core. The model lives in `verification/`; a differential test compares it with
the compiler over example and generated Releases, and
`scripts/verification-report.sh` builds the proofs, runs that test and prints
what was compared. These are theorems about a model, not a proof about the Go
code. [The Verified Core](https://aggrega.ai/docs/architecture/17-verified-core/)
states what is proved, of what, and what is not covered.

## Where to go next

- [Getting Started with Authoring](https://aggrega.ai/docs/authoring/getting-started/)
  — the authoring loop, from a blank file to a validated one.
- [Runnable Examples](https://aggrega.ai/docs/language-reference/examples/) —
  complete workspaces you can build with the `aggrega` CLI.
- [CLI Overview](https://aggrega.ai/docs/language-reference/07-cli/) — every
  `aggrega` subcommand.
- [Compatibility](https://aggrega.ai/docs/language-reference/compatibility/) —
  what a release promises for the schemas, the commands and flags, the
  assistant tools, the error codes and the plugin kits.
- [About Aggrega](https://aggrega.ai/about/) — who builds it, how to reach them and how to
  report a problem.
- [Building](#building) and [Testing](#testing) below — building and testing the
  compiler from this repository.

## Building

The module root is this directory. Build the CLI with the Go toolchain:

```bash
go build ./cmd/aggrega
```

Every module this one depends on, the schemas, the Go plugin kit and the Go ABI
among them, resolves at the version `go.mod` requires, so a clone of this
repository builds on its own.

The CLI embeds the provider rendering guests. These are reproducible build
outputs generated from guest source, not tracked files, so a plain `go build`
embeds whatever guest artifacts already sit on disk from an earlier build, and
nothing in a fresh clone. In a fresh clone, and after changing a guest or the
shared render core it reuses, regenerate before building:

```bash
go generate ./internal/wasm/embedded/... && go build ./cmd/aggrega
```

A binary built without them runs no command: it names the guest files it lacks
and the build above. A binary built by `go install` is one of them, because the
module it fetches carries no guests.

This repository's `scripts/check-embedded-guests.sh` helper reports any
embedded guest that is older than its source.

## Testing

Run the fast suite with:

```bash
go test ./...
```

The integration suite is build-tagged `integration` and is excluded from the
fast run (its in-process OCI registry harness pulls in test-only dependencies
that never enter the production binary):

```bash
go test -tags=integration ./...
```

Some tests in both suites also read a companion repository: the standard
catalog, the worked examples, the plugin kit's examples, the shared ABI wire
vectors, the schemas or the plugin publishing script. They expect it checked out
**as a sibling directory** next to this one, under its repository name, which is
load-bearing:

```text
<parent>/
  <this-repo>/     # the compiler and CLI (this module)
  aggrega-hub/     # the standard catalog (under aggrega-catalog/)
  aggrega-docs/    # the language-reference worked examples
  aggrega-pdk/     # the plugin kit examples some fixtures are built from
  aggrega-abi/     # the shared wire vectors and the generated guest codecs
  aggrega-schemas/ # the JSON Schemas the validation tests compare
  aggrega-plugins/ # the publishing script whose artifact file names a test compares
```

Check out `aggrega-pdk`, `aggrega-abi` and `aggrega-schemas` at the release tag
of the version `go.mod` requires of their Go modules
(`github.com/aggrega-ai/aggrega-pdk/go`, `github.com/aggrega-ai/aggrega-abi/go`
and `github.com/aggrega-ai/aggrega-schemas`), so the examples, vectors and
schemas the tests read match the code this module builds against.

A test that needs a sibling skips when it is absent, and its skip message names
the repository and what the test reads from it. A sibling that is present but
lacks what the test reads fails the test. Full coverage needs all of them
present.

Besides Go, the tests run `git` and `bash`. Regenerate the embedded guests
before running them, as [Building](#building) says: without them, tests that read
a guest skip or fail.

Tests also build Rust guests, with `cargo` from [rustup](https://rustup.rs). A
crate with no `rust-toolchain.toml`, such as some of the plugin kit's Rust
examples, builds with the default toolchain, which has to be 1.85 (the plugin
kit's minimum) or later and have both WebAssembly targets. This sets such a
default:

```bash
rustup toolchain install 1.85 --profile minimal --target wasm32-unknown-unknown --target wasm32-wasip1
rustup default 1.85
```

Every other crate builds with the release its `rust-toolchain.toml` names. Run
`rustup toolchain install` in each directory holding one, under `plugins/` here
and in `aggrega-pdk`, to install that release with its targets.

Some tests build the plugin kit's TypeScript examples. Those builds need Node
with npm, `wasm-merge` and `wasm-opt` from
[binaryen](https://github.com/WebAssembly/binaryen), and
[`extism-js`](https://github.com/extism/js-pdk) on `PATH`; without them the
tests skip, naming what is missing.

The Plugin entities of the core plugins the binary embeds are generated from the
plugin overlays in `aggrega-hub`, by `scripts/gen-embedded-plugin-entities.sh`,
and are not tracked files. Without `aggrega-hub` the binary embeds the core
plugins' guests but none of their entities, and the tests that read what the
binary resolves through them skip, saying so.

### Regenerating the guest codecs

The guest-side ABI codecs committed in `aggrega-abi` are generated from the
canonical schemas by this repository's type generator,
`go generate ./internal/tools/typegen`. That step writes
into `aggrega-abi`, so it needs both checkouts: check out `aggrega-abi` beside
this repository first. Without it the generator stops with an error naming the
directory it expected.

## License

The Aggrega compiler and CLI are released under the Apache License, Version 2.0; the full text is in the
[`LICENSE`](LICENSE) file.
