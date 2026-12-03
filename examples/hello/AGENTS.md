# hello

<!-- garmi:begin managed -->
This is a Garmi workspace. Rules for AI agents:

- Build and test with `garmi run build` and `garmi run test`; check boundaries with
  `garmi lint boundaries` and the project graph with `garmi graph --validate`.
- Every feature is a `modkit.ModuleDef`; use only what another module lists in `Exports`.
- Constructor injection only; after adding providers or controllers run `garmi g wire`.
- Persistence: repository port in the feature, sqlc adapter beside it, transactions through
  `uow.UnitOfWork` with the `uow.Session` passed explicitly.
- Pages are `.gox` files under `apps/<web>/pages`; routes follow the file layout.
- AI targets: claude, cursor, copilot, codex (provision with `garmi ai init`; refresh with `garmi ai sync`).
<!-- garmi:end managed -->
