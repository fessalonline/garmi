# 0002. Use the DCO, not a CLA

## Status

Accepted (2026-12-03)

## Context

Garmi needs a record that each contributor had the right to submit their contribution. There are
two common mechanisms:

- A **Contributor License Agreement (CLA)**. Contributors sign a separate legal agreement, often
  granting the project owner broad rights, including the right to relicense. It needs signing
  infrastructure, deters casual contributors, and is mainly justified when the owner wants to
  relicense or run a dual-licence business, selling proprietary licences alongside the open
  source one.
- The **Developer Certificate of Origin (DCO)**. Contributors add a `Signed-off-by:` line to each
  commit, certifying the DCO 1.1 statement. The contribution is licensed under the project's own
  licence (inbound=outbound). The Linux kernel, CNCF projects and many Go projects use it.

Garmi is licensed under Apache-2.0 ([ADR 0001](0001-use-apache-2.0-license.md)). It has no plans
to relicense and no dual-licence business model.

## Decision

- Garmi uses the **DCO**. Every commit in a pull request needs a `Signed-off-by: Name <email>`
  line, produced by `git commit -s`.
- Contributions are offered under the project's licence (inbound=outbound). By signing off,
  contributors certify they have the right to submit the contribution under the Apache License
  2.0.
- Enforcement uses the **DCO GitHub App**, which is a required status check in branch protection.
  `.github/workflows/dco.yml` runs the same check as a fallback.
- Commits made before the public launch are not signed off. They were written by the Lead
  Maintainer and are not rechecked.

## Consequences

- There is no signing portal, no legal review for contributors, and a one-flag workflow.
- The project cannot relicense without agreement from every contributor. Apache-2.0 still allows
  any downstream use, so this costs nothing today.
- Contributors who forget to sign off must amend or rebase. CONTRIBUTING.md documents the
  commands.

**When to revisit:** only if Garmi adopts a business model that needs relicensing optionality,
such as dual licensing or an open-core proprietary edition, or if it joins a foundation whose
charter requires a CLA. A switch would need a new ADR that supersedes this one, and it would not
apply retroactively.
