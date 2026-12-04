package graphqlts

import (
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestGenerate(t *testing.T) {
	out, err := Generate(map[string]string{
		"a.graphql": `
"""A user."""
type User implements Node & Entity @key(fields: "id") {
  id: ID!
  "display name"
  name: String
  posts(first: Int = 10, after: String): [Post!]!
  role: Role!
}
# comment
enum Role { ADMIN USER @deprecated(reason: "x") }
scalar Time
union Item = User | Post
directive @key(fields: String!) on OBJECT | INTERFACE
`,
		"b.graphql": `
type Post { id: ID! title: String! at: Time }
input NewPost { title: String! tags: [String] = [] draft: Boolean = false }
extend type Query { users: [User!]! user(id: ID!): User }
type Query { ping: Boolean! }
`,
	})
	require.NoError(t, err)
	assert.Equal(t, Header+`
export interface User {
  id: string;
  name: string | null;
  posts: Array<Post>;
  role: Role;
}

export type Role = "ADMIN" | "USER";

export type Time = unknown;

export type Item = User | Post;

export interface Post {
  id: string;
  title: string;
  at: Time | null;
}

export interface NewPost {
  title: string;
  tags?: Array<string | null> | null;
  draft?: boolean | null;
}

export interface Query {
  users: Array<User>;
  user: User | null;
  ping: boolean;
}
`, out)

	_, err = Generate(map[string]string{"x.graphql": "type A { b }"})
	assert.ErrorContains(t, err, "x.graphql: type A: expected : after field b")
}
