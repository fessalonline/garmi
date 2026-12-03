---
name: garmi-persistence
description: Add or change persistence in Garmi (repository ports, sqlc default adapters, Ent/GORM opt-in, explicit Unit of Work with uow.Session, migrations). Use when touching the database layer.
---

# Persistence

- The repository interface (port) lives in the feature package next to the domain types;
  the adapter is a sibling file. Default engine **sqlc**:
  `garmi g repository <module> -p <app>` (`--engine=ent` for graph-heavy domains,
  `--engine=gorm` only for prototypes: it carries a performance tax).
- Transactions are explicit:

```go
err := s.work.Do(ctx, func(ctx context.Context, tx uow.Session) error {
	u, err := s.repo.Get(ctx, tx, id)
	...
	return s.repo.Save(ctx, tx, u)
})
```

- Repository methods take the `uow.Session` parameter. Never put a transaction in
  `context.Context`; no ambient or proxy transactions. Nested `Do` returns
  `uow.ErrNestedUnitOfWork`.
- Feature-specific interfaces only: no `BaseRepository[T]`; duplication across modules is fine.
- Schema changes: `garmi g migration <name> -p <app>`; regenerate sqlc after editing
  `sql/queries.sql`.
