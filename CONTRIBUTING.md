# Contributing to Garmi

Thank you for helping build Garmi. Fixing a typo, triaging an issue or designing a new executor
all count. Everyone taking part agrees to follow our [Code of Conduct](CODE_OF_CONDUCT.md).

## Development environment

Required:

- **Go 1.26 or newer** (the floor set in `go.mod`)
- **git**

Optional (only for the features that use them):

- **TinyGo**: WASM islands (`garmi run wasm`)
- **gqlgen**: GraphQL. If it isn't on `PATH`, Garmi runs a pinned version with `go run`.
- **TypeScript 7.1 (native compiler)**: only for pages with `script: ts`. Garmi builds it with
  `go install` on first use (Go 1.27, fetched by `GOTOOLCHAIN=auto`); set `GARMI_TSC` to test
  against an existing build.
- **gomobile**, the **Android SDK and NDK r26+**, and **Xcode 15+**: only for mobile builds

`garmi doctor` lists what is installed and what is missing.

Build and test:

```sh
go build ./...
go vet ./...
go test ./...
go run ./cmd/garmi --help
go build -o bin/garmi ./cmd/garmi    # then try it on examples/hello
```

## Sign your commits (DCO)

All commits must be signed off with `git commit -s`. The DCO GitHub App enforces this. Do not
submit a PR without sign-off.

Contributions are offered under the project's license (inbound=outbound). By signing off, you
certify you have the right to submit the contribution under the Apache License 2.0.

The sign-off is a `Signed-off-by: Your Name <you@example.org>` line, and it means you agree to the
[Developer Certificate of Origin 1.1](https://developercertificate.org/). Use your real name and
an email address you control. If you forgot to sign off:

```sh
git commit --amend -s --no-edit              # the last commit
git rebase --signoff main                    # every commit on your branch
git push --force-with-lease
```

We do not use a Contributor License Agreement. [ADR 0002](docs/adr/0002-use-dco-not-cla.md)
explains why. The DCO check applies to pull-request commits. History from before the public
launch was not signed off and is not rechecked.

For maintainers: enforcement uses the [DCO GitHub App](https://github.com/apps/dco), installed on
the repository and required in branch protection. The `dco` workflow
(`.github/workflows/dco.yml`) runs the same check as a fallback.

## Code conventions

- **Formatting**: `gofmt` and `go vet` must be clean. CI rejects unformatted files.
- **Boundaries**: `garmi lint boundaries` must pass, both for the example workspace and for any
  workspace your change generates. A feature imports another feature only through its exported
  port. `pkg/` never imports `internal/`.
- **Architecture rules**: the rules in [`AGENTS.md`](AGENTS.md) and [`project.md`](project.md)
  apply to humans too:
  - constructor injection only, never a container;
  - explicit `uow.Session`;
  - no generic repositories;
  - missing toolchains return a named `Err…NotAvailable` error.
- **Errors**: wrap with `%w`. Sentinel errors are exported `Err…` variables.
- **Dependencies**: the standard library comes first ([ADR 0009](docs/adr/0009-standard-library-first.md)).
  Do not add a module or tool that is not listed in [`docs/dependencies.md`](docs/dependencies.md).
  Open an issue first; an accepted one is added to that file in the same change.
- **Commit messages**: use [Conventional Commits](https://www.conventionalcommits.org/), for
  example:

  ```
  feat(executors): add a dart-build executor
  fix(gox): report the frontmatter line for unknown keys
  docs: explain the go-import meta tag
  ```

  The type is one of `feat`, `fix`, `docs`, `test`, `refactor`, `perf`, `build`, `ci` or `chore`.
  Add `!` for breaking changes.
- **Branch names**: `<type>/<short-topic>`, for example `feat/dart-executor`,
  `fix/gox-frontmatter-line` or `docs/registration`.

## How to contribute

1. **Find something to work on.** Issues labelled
   [`good-first-issue`](https://github.com/fessalonline/garmi/labels/good-first-issue) are scoped
   for newcomers. [`help-wanted`](https://github.com/fessalonline/garmi/labels/help-wanted) marks
   issues the maintainers would welcome help with. Comment on the issue to claim it.
2. **Propose before you build.** For anything larger than a bug fix, open an issue first:
   - a new command, executor or generator;
   - a new dependency;
   - a change to a public API.

   A short discussion saves a rejected pull request.
3. **Architectural changes need an ADR first.** Examples are a new module rule, a change to the
   DI model, or a new template engine. Add a record to [`docs/adr/`](docs/adr/) using the template
   in its README, and get it accepted before you implement.
4. **Open a pull request** against `main`. Fill in the template, keep it to one logical change,
   and link the issue.
5. **Review.** A maintainer aims to give a first response within a week. Address comments with
   new commits. The maintainer squashes or rebases when merging. A pull request needs approval
   from a maintainer and green CI, including the DCO check.

## Testing requirements

- **New packages** come with unit tests. These are table-driven and use `internal/testkit`:
  `require` for preconditions and `assert` for checks.
- **Template and `.gox` changes** come with a golden-file test in `testdata/`. Regenerate the
  golden files with `go test ./pkg/gox -run Golden -update` and review the diff before you commit
  it.
- **Generators** produce code that compiles. Extend the generator tests that build their output.
- **Before submitting**, run the tests of every project your change affects:

  ```sh
  garmi run test --affected --base main      # inside a workspace such as examples/hello
  go test ./...                              # the framework itself
  ```

- Tests that need an external toolchain must skip cleanly when it is missing, and still assert
  the named `Err…NotAvailable` error.

## Documentation

Documentation is licensed under CC-BY-4.0 (see [LICENSING-NOTICE.md](LICENSING-NOTICE.md)). If
your change alters behaviour, update `project.md` or `docs/` in the same pull request.
