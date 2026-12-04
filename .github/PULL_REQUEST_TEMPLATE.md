## What and why

<!-- One logical change. What does it do, and why is it needed? -->

Closes #

## Checklist

- [ ] Every commit is signed off (`git commit -s`). The DCO check must pass
- [ ] The PR title follows Conventional Commits (`feat(scope): …`, `fix: …`, `docs: …`)
- [ ] `go build ./... && go vet ./... && go test ./...` pass locally
- [ ] `gofmt -l .` is empty
- [ ] `garmi lint boundaries` and `garmi graph --validate` pass in `examples/hello`
- [ ] New packages have unit tests. `.gox` or template changes have golden tests, with the diff reviewed
- [ ] Missing toolchains return a named `Err…NotAvailable` error (no faked output)
- [ ] No new dependency outside `docs/dependencies.md`, or one was agreed on an issue and added there
- [ ] Documentation (`project.md`, `docs/`, README) is updated if behaviour changed
- [ ] An architectural change has an accepted ADR in `docs/adr/`, or is not an architectural change

## How was this tested?

<!-- Commands you ran, platforms checked, screenshots for UI changes. -->
