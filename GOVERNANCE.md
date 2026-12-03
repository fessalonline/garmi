# Governance

Garmi is a small project, and its governance is sized to match: one decision-maker, a clear path
to more responsibility, and a commitment to change the model as the project grows.

## Current model: BDFL

Garmi uses a **Benevolent Dictator For Life (BDFL)** model. The **Lead Maintainer** has final
authority over technical direction, releases, membership and this document. Other maintainers
and contributors advise.

**Lead Maintainer: [@fessalonline](https://github.com/fessalonline)**

The Lead Maintainer is expected to:

- decide in the open, on the relevant issue, pull request or ADR, and give reasons;
- seek input from maintainers before significant or irreversible decisions;
- record architectural decisions as ADRs in [`docs/adr/`](docs/adr/).

## Roles

| Role | Who | Can |
|---|---|---|
| **Contributor** | Anyone with a merged contribution: code, docs, triage or reviews | Open issues and pull requests, review, and take part in discussions |
| **Maintainer** | Contributors promoted by the Lead Maintainer | Everything above, plus triage and label, approve and merge pull requests, and cut patch releases |
| **Lead Maintainer** | The BDFL | Everything above, plus final decisions, minor and major releases, granting and removing roles, and security advisories |

## Contributor ladder

1. **Participant**: uses Garmi, asks questions and reports bugs.
2. **Contributor**: has at least one merged pull request or substantial triage or review work.
   Contributors are listed automatically in the GitHub contributors graph.
3. **Maintainer**: nominated by the Lead Maintainer or by an existing maintainer. The usual
   criteria are:
   - sustained contributions over at least three months;
   - good judgment in reviews;
   - familiarity with the architecture rules in `project.md`;
   - adherence to the Code of Conduct.

   The Lead Maintainer decides. Promotions are announced in a GitHub Discussion.
4. **Lead Maintainer**: see succession below.

Moving up the ladder is never automatic. Anyone may ask a maintainer what they would need to do
to move up.

## Decision process

- Day-to-day changes are decided in pull request review. One maintainer approval and green CI
  are enough.
- Architectural changes need an accepted ADR before implementation. See
  [CONTRIBUTING.md](CONTRIBUTING.md).
- Disagreements are discussed on the issue. If there is no consensus, the Lead Maintainer decides.

## Inactivity

A maintainer who has had no reviews, merges, commits or issue activity for **six months** is
contacted. If the maintainer does not reply within a month, or asks to step down, they become
**emeritus**. Their merge rights are removed, and they are thanked in this file. Emeritus
maintainers can return by asking. They are reinstated once they become active again.

If the Lead Maintainer is inactive for six months, the maintainers may choose an interim Lead
Maintainer from among themselves by simple majority.

## Succession

The Lead Maintainer may name a successor at any time by updating this file. If the role becomes
vacant without a named successor, the maintainers choose a new Lead Maintainer by simple majority.

## How this model will evolve

The BDFL model fits a solo or small project. When Garmi has **three to ten regular maintainers**,
the Lead Maintainer will propose replacing it with a **maintainer council**. The council would
make decisions by lazy consensus, fall back to majority votes, and rotate the chair. The proposal
will be made in an ADR. Beyond that size, or if a company or foundation becomes a significant
stakeholder, the project will consider a foundation home with a written charter.

Changes to this document follow the decision process above, through a pull request that stays
open for at least seven days.

## Emeritus maintainers

None yet.
