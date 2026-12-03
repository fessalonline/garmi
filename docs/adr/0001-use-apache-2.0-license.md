# 0001. Use the Apache License 2.0

## Status

Accepted (2026-12-03)

## Context

Garmi is released as open source before the first public commit, and a repository without a
licence is not open source. The licence has to meet four needs:

- Companies must be able to adopt Garmi without lengthy legal review. Its target users are teams
  building enterprise Go services.
- Garmi is a framework. It implements patterns, such as module systems, task caching and template
  compilation, that may later be standardised or patented elsewhere. Users and contributors need
  protection from patent claims by other contributors.
- The AI skill packs ship inside the binary and are copied into user workspaces and AI tools,
  including commercial ones.
- The documentation should be reusable in training material and third-party docs.

The options considered were MIT, Apache-2.0 and copyleft licences (GPL-3.0, MPL-2.0).

- **MIT** is short and permissive, but it has no explicit patent grant and no patent-retaliation
  clause.
- **Copyleft** licences (GPL, AGPL) would make applications built on the framework subject to
  copyleft obligations. That blocks most enterprise adoption. MPL-2.0 is weaker but still adds
  file-level obligations that legal teams have to evaluate.
- **Apache-2.0** is permissive, includes an explicit patent licence from each contributor with
  termination on patent litigation, and is on almost every corporate pre-approved list.

## Decision

- Code and CLI are licensed under the **Apache License 2.0** (`LICENSE`).
- The AI skill packs and agent definitions are licensed under **Apache-2.0**, because they are
  shipped as part of the code.
- Documentation (`docs/`, `project.md` and the root prose files) is licensed under
  **CC-BY-4.0** (`LICENSE-DOCS`).
- `LICENSING-NOTICE.md` sets out which licence applies to which files. Code samples in the docs
  are also licensed under Apache-2.0.

## Consequences

- Enterprises can adopt, fork and embed Garmi, and contributors and users get patent protection.
- Contributions arrive under Apache-2.0 (inbound=outbound). No CLA is needed (see
  [ADR 0002](0002-use-dco-not-cla.md)).
- Garmi cannot stop proprietary forks. That is an accepted trade-off of a permissive licence.
- Redistributors must keep `LICENSE` and the copyright notices, and must state significant
  changes, as Apache-2.0 §4 requires.
- Two licences need explaining, so `LICENSING-NOTICE.md` must be kept accurate when the
  repository layout changes.
- Relicensing later would need agreement from every contributor. Garmi accepts this, because it
  has no plans to relicense.
