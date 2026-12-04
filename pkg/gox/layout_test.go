package gox

import (
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestDefaultLayout(t *testing.T) {
	layouts := map[string]bool{"main": true, "admin": true, "admin/reports": true}
	has := func(n string) bool { return layouts[n] }
	tests := []struct {
		rel, want string
		has       func(string) bool
	}{
		{"index.gox", "main", has},
		{"admin/users.gox", "admin", has},
		{"admin/reports/q1.gox", "admin/reports", has},
		{"admin/other/x.gox", "admin", has},
		{"shop/cart.gox", "main", has},
		{"index.gox", "", func(string) bool { return false }},
	}
	for _, tc := range tests {
		t.Run(tc.rel, func(t *testing.T) {
			assert.Equal(t, tc.want, DefaultLayout(tc.rel, tc.has))
		})
	}
}

func TestApplyDefaultLayout(t *testing.T) {
	has := func(n string) bool { return n == "main" }
	tests := []struct {
		name, src, want string
	}{
		{"no key", "<p>x</p>", "main"},
		{"explicit layout kept", "---\nlayout: admin\n---\nx", "admin"},
		{"layout: none", "---\nlayout: none\n---\nx", ""},
		{"ts page", "<script lang=\"ts\">let a = 1</script>x", "main"},
		{"templ page gets none", "---\nengine: templ\n---\nx", ""},
		{"quicktemplate page gets none", "---\nengine: quicktemplate\n---\nx", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, err := Parse("p.gox", []byte(tc.src))
			require.NoError(t, err)
			d.ApplyDefaultLayout("p.gox", has)
			assert.Equal(t, tc.want, d.Frontmatter.Layout)
		})
	}
}

func TestLayoutNone(t *testing.T) {
	fm, _, _, err := ParseFrontmatter("a.gox", []byte("---\nlayout: none\n---\nbody"))
	require.NoError(t, err)
	assert.True(t, fm.NoLayout)
	assert.Empty(t, fm.Layout)
}
