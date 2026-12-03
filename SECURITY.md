# Security policy

## Supported versions

We fix security issues in the latest release and in the previous minor release.

| Version | Supported |
|---|---|
| Latest minor (for example `v0.2.x`) | Yes |
| Previous minor (for example `v0.1.x`) | Yes, security fixes only |
| Older releases | No. Upgrade first. |

Before `v1.0.0`, minor releases may contain breaking changes. Security fixes are still backported
to the previous minor.

## Reporting a vulnerability

**Do not open a public issue, discussion or pull request for a vulnerability.**

Report it privately with GitHub's private vulnerability reporting:
open the [Security tab](https://github.com/fessalonline/garmi/security) and click
**Report a vulnerability**. Only the maintainers can see the report. Please include:

- the affected version or commit, and how to reproduce the problem;
- the impact as you understand it;
- any proof-of-concept code or logs.

## What to expect

- We acknowledge reports within **three working days**.
- We confirm or reject the issue and keep you informed while we work on it.
- We aim to ship a fix within **ninety days** of the report, and sooner for severe issues.
- We publish a GitHub Security Advisory and request a CVE when it applies.

## Scope

In scope:

- the `garmi` CLI (`cmd/garmi`, `internal/**`), including generators, executors, the task cache
  and the MCP server (`garmi ai mcp`);
- the framework packages under `pkg/**`;
- the `.gox` template engine (`pkg/gox`) and the code it generates;
- the code that the generators write into user workspaces.

Out of scope:

- vulnerabilities in third-party dependencies. Report those upstream. We will update the
  dependency once a fix exists.
- application code written by Garmi users;
- external toolchains Garmi invokes (Go, TinyGo, gomobile, Xcode, the Android SDK, Node.js).

## Coordinated disclosure

We ask you to keep the issue private until a fix is released. We will credit you in the advisory
unless you prefer otherwise.
