# Licensing notice

Garmi uses two licences. This notice says which one applies to which files.

| What | Licence | File |
|---|---|---|
| Source code: Go packages, the `garmi` CLI, templates, tests, build and CI configuration | Apache License 2.0 | [`LICENSE`](LICENSE) |
| AI skill packs and agent definitions (`internal/ai/packs/**`), and the skill, agent and rule files `garmi ai sync` generates from them | Apache License 2.0 | [`LICENSE`](LICENSE) |
| Documentation: `docs/**`, `project.md`, and the prose Markdown files at the repository root (README, CONTRIBUTING, GOVERNANCE, SECURITY, SUPPORT) | Creative Commons Attribution 4.0 International | [`LICENSE-DOCS`](LICENSE-DOCS) |

## Rules

- **Code wins inside docs.** Code samples in the documentation are also licensed under
  Apache-2.0, so you can paste them into your project under the same terms as the code.
- **The packs are code.** The packs are Markdown, but they ship inside the binary and are copied
  into user workspaces. Apache-2.0 lets them be embedded in commercial AI tools.
- **The Code of Conduct** is the Contributor Covenant v2.1, licensed under CC-BY-4.0 by its
  authors.
- **Third-party code** keeps its own licence. See each dependency's module.
- **If a file carries its own licence header, the header applies.**

## Attributing reused documentation

When you reuse Garmi documentation under CC-BY-4.0, credit it like this:

> Based on the Garmi documentation (https://github.com/fessalonline/garmi), licensed under CC BY 4.0.

State whether you changed it.
