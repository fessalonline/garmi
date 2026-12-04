package routing

import (
	"errors"
	"go/token"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestParseDir(t *testing.T) {
	specs, err := ParseDir("testdata/ctl")
	require.NoError(t, err)
	require.Len(t, specs, 4)

	// Files are read in lexical order: posts.go, users.go.
	assert.Equal(t, "PostController", specs[0].Receiver)
	assert.Equal(t, "Upsert", specs[0].Method)
	assert.Equal(t, "POST", specs[0].HTTPMethod)
	assert.Equal(t, []string{"userID"}, specs[0].Params)
	assert.Equal(t, "PUT", specs[1].HTTPMethod)

	show := specs[3]
	assert.Equal(t, "UserController", show.Receiver)
	assert.Equal(t, "Show", show.Method)
	assert.Equal(t, "/users/:id", show.Path)
	assert.Equal(t, "GET /users/{id}", show.Pattern())
	assert.Equal(t, 12, show.Pos.Line)
}

func TestParseDirUse(t *testing.T) {
	specs, err := ParseDir("testdata/use")
	require.NoError(t, err)
	names := func(us []UseSpec) []string {
		var out []string
		for _, u := range us {
			out = append(out, u.Name)
		}
		return out
	}
	tests := []struct {
		method string
		want   []string
	}{
		{"List", []string{"Guard", "auth.RateLimit"}},
		{"Create", []string{"Guard", "auth.RateLimit", "Audit", "Timing"}},
		{"Show", nil},
	}
	require.Len(t, specs, len(tests))
	for i, tc := range tests {
		t.Run(tc.method, func(t *testing.T) {
			assert.Equal(t, tc.method, specs[i].Method)
			assert.Equal(t, tc.want, names(specs[i].Use), "type-level entries come first, across files")
		})
	}
	assert.Equal(t, 5, specs[1].Use[2].Pos.Line)
}

func TestParseFileErrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "bad verb",
			src: `package p
type C struct{}
//go:route FETCH /x
func (C) A() {}`,
			want: []string{"x.go:3:1:", `unknown HTTP method "FETCH"`},
		},
		{
			name: "missing path",
			src: `package p
type C struct{}
//go:route GET
func (C) A() {}`,
			want: []string{"x.go:3:1:", "want"},
		},
		{
			name: "relative path",
			src: `package p
type C struct{}
//go:route GET users
func (C) A() {}`,
			want: []string{"must start with '/'"},
		},
		{
			name: "brace param",
			src: `package p
type C struct{}
//go:route GET /users/{id}
func (C) A() {}`,
			want: []string{"use :name for parameters"},
		},
		{
			name: "plain function",
			src: `package p
//go:route GET /x
func A() {}`,
			want: []string{"x.go:2:1:", "must be on controller methods"},
		},
		{
			name: "detached",
			src: `package p
//go:route GET /x

type C struct{}`,
			want: []string{"x.go:2:1:", "not attached to a method"},
		},
		{
			name: "duplicate",
			src: `package p
type C struct{}
//go:route GET /u/:id
func (C) A() {}
//go:route GET /u/:name
func (*C) B() {}`,
			want: []string{"x.go:5:1:", "duplicate route GET /u/:name (C.B) conflicts with C.A at x.go:3:1"},
		},
		{
			name: "use without entries",
			src: `package p
//go:use
type C struct{}`,
			want: []string{"x.go:2:1:", `want "//go:use Type [pkg.Type ...]"`},
		},
		{
			name: "use with a bad entry",
			src: `package p
type C struct{}
//go:use auth.Guard.Wrap
//go:route GET /x
func (C) A() {}`,
			want: []string{"x.go:3:1:", `entry "auth.Guard.Wrap"`},
		},
		{
			name: "use on a method without a route",
			src: `package p
type C struct{}
//go:use Guard
func (C) A() {}`,
			want: []string{"x.go:3:1:", "on a method with a //go:route tag"},
		},
		{
			name: "use detached",
			src: `package p
//go:use Guard

var x = 1`,
			want: []string{"x.go:2:1:", "//go:use is not attached"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseFile(token.NewFileSet(), "x.go", tt.src)
			require.Error(t, err)
			var te *TagError
			assert.True(t, errors.As(err, &te), "want *TagError, got %T", err)
			for _, w := range tt.want {
				assert.Contains(t, err.Error(), w)
			}
		})
	}
}

func TestValidatePath(t *testing.T) {
	ok := map[string][]string{
		"/":            nil,
		"/users":       nil,
		"/users/:id":   {"id"},
		"/a/:x/b/:y_2": {"x", "y_2"},
	}
	for p, want := range ok {
		got, err := ValidatePath(p)
		require.NoError(t, err, p)
		assert.Equal(t, want, got, p)
	}
	for _, p := range []string{"", "x", "/a/", "/a//b", "/:1x", "/:a/:a", "/a:b", "/*rest", "/:"} {
		_, err := ValidatePath(p)
		assert.ErrorIs(t, err, ErrInvalidPath, p)
	}
}

func TestToServeMuxPattern(t *testing.T) {
	assert.Equal(t, "GET /users/{id}/posts/{postID}", ToServeMuxPattern("GET", "/users/:id/posts/:postID"))
	assert.Equal(t, "GET /{$}", ToServeMuxPattern("GET", "/"))
	assert.Equal(t, "DELETE /x", ToServeMuxPattern("DELETE", "/x"))
}
