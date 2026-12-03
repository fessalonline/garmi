# Launch checklist

The repository already contains everything Garmi needs to launch: licences, the vanity module
path, community-health files, documentation, and the Scorecard and DCO workflows. The steps
below happen **outside the repository**, and only the Lead Maintainer can do them. Do them in
order: each step depends on the ones before it.

## 1. Register the domain and serve the import path

- [ ] Register **`garmi.dev`** and turn on auto-renewal. If the domain lapses, `go get` breaks
      for anyone who doesn't have the module cached.
- [ ] Serve it over HTTPS, which is mandatory because `.dev` is HSTS-preloaded.
- [ ] Serve the `go-import` and `go-source` meta tags for `/garmi` and every subpath. The exact
      HTML is in [registration.md §2](registration.md#2-serve-the-go-import-meta-tag).
- [ ] Check that both commands print the tag:

  ```sh
  curl -s 'https://garmi.dev/garmi?go-get=1' | grep go-import
  curl -s 'https://garmi.dev/garmi/cmd/garmi?go-get=1' | grep go-import
  ```

Until this is done, `go install garmi.dev/garmi/cmd/garmi@latest` does not resolve.

## 2. Make the repository public

- [ ] Create or move the repository at **`https://github.com/fessalonline/garmi`**, which is the
      URL the meta tags, badges and docs point to.
- [ ] Push `main` and make the repository public. The module proxy cannot fetch a private
      repository.

## 3. Turn on the GitHub settings the docs rely on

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

## 4. Tag v0.1.0 (this registers the module)

Tag only when all of these are true: steps 1 and 2 are done, `go.mod` declares
`module garmi.dev/garmi`, and `LICENSE` is at the root.

- [ ] Tag and push `v0.1.0`, then ask the proxy to fetch it. The commands are in
      [registration.md §4](registration.md#4-register-by-tagging-v010).
- [ ] Check that `https://pkg.go.dev/garmi.dev/garmi@v0.1.0` lists the version. If not, click
      **Request**.
- [ ] Never move or delete a pushed tag. Fix mistakes with a new patch version.

## 5. Scorecard follow-ups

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
