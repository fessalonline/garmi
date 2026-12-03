# Launch checklist

The repository already contains everything Garmi needs to launch: licences, the module path,
community-health files, documentation, and the Scorecard and DCO workflows. The steps
below happen **outside the repository**, and only the Lead Maintainer can do them. Do them in
order: each step depends on the ones before it.

## 1. Make the repository public

- [x] Create the repository at **`https://github.com/fessalonline/garmi`**, which is the module
      path and the URL the badges and docs point to.
- [x] Push `main` and make the repository public. The module proxy cannot fetch a private
      repository.

The vanity domain `garmi.dev` is deferred ([ADR 0004](adr/0004-github-module-path.md)). The
steps for moving to it later are in
[registration.md §5](registration.md#5-moving-to-garmidev-later).

## 2. Turn on the GitHub settings the docs rely on

- [ ] **Private vulnerability reporting**: *Settings → Code security → Private vulnerability
      reporting → Enable*. [SECURITY.md](../SECURITY.md) sends every report there.
- [ ] **DCO GitHub App**: install it from <https://github.com/apps/dco> on the repository.
      [CONTRIBUTING.md](../CONTRIBUTING.md) says it enforces sign-off.
- [ ] **Discussions**: *Settings → General → Features → Discussions*.
      [SUPPORT.md](../SUPPORT.md) sends questions there.
- [ ] **Labels**: create `good-first-issue`, `help-wanted`, `bug`, `enhancement` and
      `needs-triage`. CONTRIBUTING.md and the issue templates use them.

The commits made before launch (up to and including `b5fd183`) are not signed off. The DCO
App and `.github/workflows/dco.yml` check only pull-request commits, so this needs no action.
Do not enable a setting that rechecks the existing history.

## 3. Tag v0.1.0 (this registers the module)

Tag only when all of these are true: step 1 is done, `go.mod` declares
`module github.com/fessalonline/garmi`, `LICENSE` is at the root, and CI is green on `main`.

- [ ] Tag and push `v0.1.0`, then ask the proxy to fetch it. The commands are in
      [registration.md §3](registration.md#3-register-by-tagging-v010).
- [ ] Check that `https://pkg.go.dev/github.com/fessalonline/garmi@v0.1.0` lists the version. If not, click
      **Request**.
- [ ] Never move or delete a pushed tag. Fix mistakes with a new patch version.

## 4. Scorecard follow-ups

The [Scorecard workflow](../.github/workflows/scorecard.yml) tracks the baseline score. The
launch already passes **License** and **Security-Policy**. These checks remain:

- [ ] **Branch protection on `main`**:
      - require pull requests, with one approving review;
      - require the `ci`, `dco` and DCO App status checks;
      - block force-pushes and deletion.
- [ ] **Signed releases**:
      - sign tags (`git tag -s`);
      - add a release workflow that attaches signed artefacts (Sigstore or cosign) and SLSA
        provenance.
- [ ] **Pinned dependencies**: pin the actions in `.github/workflows/ci.yml` to commit SHAs with
      a version comment, as `scorecard.yml` and `dco.yml` already do. Resolve each SHA with
      `git ls-remote https://github.com/<owner>/<action> 'refs/tags/<tag>^{}'`.

When an item is done, tick it in a pull request, so this file always shows what is left.
