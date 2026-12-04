package gox

import (
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestParseSegmentsAndPositions(t *testing.T) {
	src := "---\nscript: ts\n---\n<p>{{ name }}</p>\n{% if x %}y{% end %}{# note #}\n"
	doc, err := Parse("p.gox", []byte(src))
	require.NoError(t, err)
	assert.Equal(t, 4, doc.BodyLine)

	type seg struct {
		kind      SegmentKind
		content   string
		line, col int
	}
	var got []seg
	for _, s := range doc.Segments {
		got = append(got, seg{s.Kind, s.Content, s.Line, s.Col})
		assert.Equal(t, s.Raw, src[s.Offset:s.Offset+len(s.Raw)], "Offset must index into the file")
	}
	assert.Equal(t, []seg{
		{SegText, "<p>", 4, 1},
		{SegExpr, " name ", 4, 4},
		{SegText, "</p>\n", 4, 14},
		{SegStmt, " if x ", 5, 1},
		{SegText, "y", 5, 11},
		{SegStmt, " end ", 5, 12},
		{SegComment, " note ", 5, 21},
		{SegText, "\n", 5, 31},
	}, got)
	assert.Equal(t, doc.Body, doc.TemplateSource())
}

func TestParseIgnoresDelimitersInStrings(t *testing.T) {
	doc, err := Parse("p.gox", []byte("---\nscript: ts\n---\n"+`{% s := "%}" %}{{ "}}" + s }}`))
	require.NoError(t, err)
	require.Len(t, doc.Segments, 2)
	assert.Equal(t, ` s := "%}" `, doc.Segments[0].Content)
	assert.Equal(t, ` "}}" + s `, doc.Segments[1].Content)
}

func TestParseUnterminated(t *testing.T) {
	for src, want := range map[string]string{
		"<p>\n  {% if x \n": `p.gox:2:3: unterminated {% block: missing "%}"`,
		"{{ name":           `p.gox:1:1: unterminated {{ block: missing "}}"`,
		"a {# c":            `p.gox:1:3: unterminated {# block`,
		"{{ \"x }}":         `unterminated {{ block`,
		"---\nscript: ts\n---\n<script lang=\"ts\">let x = 1": `p.gox:4:1: unterminated <script lang="ts"> block`,
	} {
		_, err := Parse("p.gox", []byte(src))
		require.Error(t, err, src)
		assert.Contains(t, err.Error(), want, src)
	}
}

func TestParseTypeScriptBlocks(t *testing.T) {
	src := "---\nscript: ts\n---\n<div>{{ a }}</div>\n<script lang=\"ts\">\nconst n: number = {{1}};\n</script>\n<p>after</p>\n"
	doc, err := Parse("p.gox", []byte(src))
	require.NoError(t, err)
	blocks := doc.ScriptBlocks()
	require.Len(t, blocks, 1)
	b := blocks[0]
	assert.Equal(t, "\nconst n: number = {{1}};\n", b.Content, "template delimiters inside TS are not parsed")
	assert.Equal(t, 5, b.Line)
	assert.Equal(t, 1, b.Col)
	assert.Equal(t, 5, b.ContentLine)
	assert.Equal(t, 19, b.ContentCol)
	assert.Equal(t, b.Content, src[b.ContentOffset:b.ContentOffset+len(b.Content)])
	assert.Equal(t, "<div>{{ a }}</div>\n\n\n\n<p>after</p>\n", doc.TemplateSource(), "TS removed, newlines kept")
}

func TestParseTypeScriptBlockImpliesScriptTS(t *testing.T) {
	tests := []struct {
		name, src  string
		wantScript Script
		wantErr    string
	}{
		{"inferred", "<p>x</p>\n<script lang='ts'>let a = 1</script>", ScriptTS, ""},
		{"explicit ts", "---\nscript: ts\n---\n<script lang='ts'>let a = 1</script>", ScriptTS, ""},
		{"no block stays go", "<p>x</p>", ScriptGo, ""},
		{"explicit go conflicts", "---\nscript: go\n---\n<p>x</p>\n<script lang='ts'>let a = 1</script>", "",
			`p.gox:5:1: <script lang="ts"> block conflicts with "script: go"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Parse("p.gox", []byte(tc.src))
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantScript, doc.Frontmatter.Script)
		})
	}
}

func TestPlainScriptTagIsText(t *testing.T) {
	doc, err := Parse("p.gox", []byte(`<script>let a = 1</script>`))
	require.NoError(t, err)
	require.Len(t, doc.Segments, 1)
	assert.Equal(t, SegText, doc.Segments[0].Kind)
}

func TestParseRejectsScriggoSyntax(t *testing.T) {
	tests := []struct{ src, want string }{
		{"<p>\n{% if x %}y{% end %}", "p.gox:2:1: {% if … %} is Scriggo syntax; write {{ if … }}"},
		{"{% for _, u := range users %}", "{% for … %} is Scriggo syntax; write {{ range .items }}"},
		{"{% n := 1 %}", "statements are Scriggo syntax"},
		{"a {# note #}", "p.gox:1:3: {# … #} is Scriggo syntax; write {{/* … */}}"},
		{"{{ Content() }}", "{{ Content() }} is Scriggo syntax; write {{ Content }}"},
		{"{{ upper(title) }}", "{{ upper(…) }} is Scriggo syntax; call functions without parentheses: {{ upper arg1 arg2 }}"},
		{`{{ form.Errors["name"] }}`, "{{ form.Errors[…] }} is Scriggo syntax; write {{ index .form.Errors key }}"},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			_, err := Parse("p.gox", []byte(tt.src))
			assert.ErrorContains(t, err, tt.want)
		})
	}

	for _, ok := range []string{
		`{{ printf "%s(x)" .a }}`,
		`{{/* it's {% fine %} */}}{{ .a }}`,
		"{{ (index .m 0) }}",
	} {
		_, err := Parse("p.gox", []byte(ok))
		assert.NoError(t, err, ok)
	}
}
