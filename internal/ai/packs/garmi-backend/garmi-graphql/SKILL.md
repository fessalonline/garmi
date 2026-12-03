---
name: garmi-graphql
description: Add a GraphQL API to a Garmi app with gqlgen (schema files, resolver stubs, dataloaders wired through constructors, TypeScript client types). Use when adding or changing GraphQL types or resolvers.
---

# GraphQL with gqlgen

1. Scaffold: `garmi g graphql <name> -p <app>`. The first call writes `gqlgen.yml`,
   `graph/schema/schema.graphql` (root `Query`), `graph/schema/<name>.graphql`, and the `graph`
   feature module: `resolver.go` (`NewResolver`), `dataloader.go` (`NewLoaderFactory`),
   `controller.go` (`//go:route POST /graphql` and `GET /graphql`) and `module.go`. It also
   writes `graph/client/types.ts` and adds the `graphql` task to `project.yaml`. Later calls
   add only the schema file and refresh the TypeScript types.
2. Add the runtime once: `(cd apps/<app> && go get github.com/99designs/gqlgen@<pinned>)`.
3. Generate: `garmi run graphql <app>` (the `graphql-gen` executor). It runs gqlgen, which
   writes `graph/generated.go`, `graph/model` and the `*.resolvers.go` stubs, and then
   regenerates `graph/client/types.ts`.
4. Implement the resolver methods in `graph/*.resolvers.go`; gqlgen keeps them when it
   regenerates. Inject services through `NewResolver` parameters (constructor injection).
5. Batch N+1 lookups with `LoadersFrom(ctx)`. The controller creates one `Loaders` value per
   request from `LoaderFactory`, so give `NewLoaderFactory` the services it batch-loads from.
6. `garmi g wire -p <app>`, then `go build ./...`.

gqlgen is pinned. If it is not on PATH, Garmi runs `go run github.com/99designs/gqlgen@<pinned>`.
`gqlgen.yml` sets `skip_mod_tidy` because modules resolve through `go.work`.
