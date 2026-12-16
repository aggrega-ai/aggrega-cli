# Contributing to the Aggrega compiler and CLI

Thank you for helping. This page says how to build and test a change, how to write
its commit, and where to ask a question or report a problem.

## Building

[Building](README.md#building) in the README builds the CLI. In a fresh clone, and
after a change to a guest or to the shared render core it reuses, run the
`go generate` step that section names before `go build`.

## Testing

[Testing](README.md#testing) in the README describes the fast suite
(`go test ./...`), the `integration` build tag, and the sibling checkouts some
tests read (`aggrega-hub`, `aggrega-docs`, `aggrega-pdk`, `aggrega-abi`). A test
that needs a sibling skips, naming it, when it is absent.

While you work, run the tests of the package you changed, or one test by name:

```bash
go test -run 'TestName' -count=1 ./internal/<package>
```

A pull request runs the checks in `.github/workflows/checks.yml`: `go build` of
every package, `gofmt`, `go vet` (also under the `integration` tag), and the tests
of the packages that do not embed the guests. Run `gofmt -l .` and `go vet ./...`
before you push. The rest of the tests run in `.github/workflows/full-checks.yml`.

## Commits

One subject line, `type(scope): summary`, in the terms of the code you changed, for
example:

```text
fix(pull): keep the pull remedy on a refusal for a missing signature bundle
docs(readme): say what the verified core proves and how it is compared with the compiler
```

The types in use are `feat`, `fix`, `docs`, `test`, `refactor`, `build`, `ci` and
`chore`. The scope names the package or area.

## Questions

Ask in [Discussions, Q&A](https://github.com/aggrega-ai/aggrega-cli/discussions/categories/q-a).

## Reporting a problem

Open an issue with the [bug report form](https://github.com/aggrega-ai/aggrega-cli/issues/new?template=bug_report.yml)
and include the output of `aggrega version`. For a feature, use the
[feature request form](https://github.com/aggrega-ai/aggrega-cli/issues/new?template=feature_request.yml).

Report a vulnerability through the
[security policy](https://github.com/aggrega-ai/aggrega-cli/security/policy), not
in a public issue.

## License

The compiler and CLI are released under the Apache License, Version 2.0
([`LICENSE`](LICENSE)). Section 5 of that license says:

> 5. Submission of Contributions. Unless You explicitly state otherwise,
>    any Contribution intentionally submitted for inclusion in the Work
>    by You to the Licensor shall be under the terms and conditions of
>    this License, without any additional terms or conditions.
>    Notwithstanding the above, nothing herein shall supersede or modify
>    the terms of any separate license agreement you may have executed
>    with Licensor regarding such Contributions.
