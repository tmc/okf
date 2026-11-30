package okf

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSpecProfile(t *testing.T) {
	tests := []struct {
		version string
		want    specProfile
	}{
		{"", specProfile{known: false, excludeCitations: true, rootPathFallback: true, allowRootIndexMeta: true}},
		{"0.1", specProfile{known: true, excludeCitations: true, rootPathFallback: true, allowRootIndexMeta: false}},
		{"0.2", specProfile{known: true, excludeCitations: true, rootPathFallback: true, allowRootIndexMeta: true}},
		{"0.3", specProfile{known: true, excludeCitations: false, rootPathFallback: false, allowRootIndexMeta: true}},
		{"0.4", specProfile{known: false, excludeCitations: false, rootPathFallback: false, allowRootIndexMeta: true}},
		{"1.0", specProfile{known: false, excludeCitations: false, rootPathFallback: false, allowRootIndexMeta: true}},
		{"garbage", specProfile{known: false, excludeCitations: false, rootPathFallback: false, allowRootIndexMeta: true}},
	}
	for _, tt := range tests {
		if got := profileFor(tt.version); got != tt.want {
			t.Errorf("profileFor(%q) = %+v, want %+v", tt.version, got, tt.want)
		}
	}
}

func TestSkippedMarkdownExcludedFromResolveLinksEdges(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"index.md":       {Data: []byte("---\nokf_version: \"0.3\"\n---\n")},
		"README.md":      {Data: []byte("# Readme\n")},
		"notes/Draft.md": {Data: []byte("---\ntitle: Draft\n---\n")},
		"b.md":           {Data: []byte("---\ntype: T\ntitle: B\n---\n")},
		"c.md":           {Data: []byte("---\ntype: T\ntitle: C\n---\n")},
		"a.md": {Data: []byte(
			"---\ntype: T\ntitle: A\nresource: README.md\nsources: [{resource: c.md}]\n---\n" +
				"See [readme](README.md), [draft](notes/Draft.md), [b](b.md), and [missing](missing.md).\n",
		)},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, ok := b.Resolve("a", "README.md"); ok || got != "" {
		t.Errorf("Resolve(a, README.md) = (%q, %v), want (\"\", false)", got, ok)
	}
	if got, ok := b.Resolve("a", "notes/Draft.md"); ok || got != "" {
		t.Errorf("Resolve(a, notes/Draft.md) = (%q, %v), want (\"\", false)", got, ok)
	}
	if got, ok := b.ResolvePath("a", "README.md"); !ok || got != "README.md" {
		t.Errorf("ResolvePath(a, README.md) = (%q, %v), want (\"README.md\", true)", got, ok)
	}
	if got, want := b.Links("a"), []ConceptID{"b", "missing"}; !slices.Equal(got, want) {
		t.Errorf("Links(a) = %v, want %v", got, want)
	}
	if got, want := b.Edges("a"), []ConceptID{"b", "c"}; !slices.Equal(got, want) {
		t.Errorf("Edges(a) = %v, want %v", got, want)
	}
}

func TestLinkCaseSkippedFileWording(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"index.md":       {Data: []byte("---\nokf_version: \"0.3\"\n---\n")},
		"notes/Draft.md": {Data: []byte("---\ntitle: Draft\n---\n")},
		"a.md":           {Data: []byte("---\ntype: T\ntitle: A\n---\nSee [d](notes/draft.md).\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	issues := Lint(b)
	found := false
	for _, is := range issues {
		if is.Rule == "link-case" {
			found = true
			if strings.Contains(is.Detail, "concept") {
				t.Errorf("link-case for skipped file should not say concept: %s", is.Detail)
			}
			if !strings.Contains(is.Detail, "Markdown file") {
				t.Errorf("link-case for skipped file should mention Markdown file: %s", is.Detail)
			}
		}
	}
	if !found {
		t.Fatalf("want link-case warning:\n%s", render(issues))
	}
}

func TestLintVersionAbsentValues(t *testing.T) {
	for _, index := range []string{
		"---\nokf_version: \"\"\n---\n",
		"---\nokf_version: null\n---\n",
		"---\nokf_version: ~\n---\n",
		"---\nokf_version: []\n---\n",
	} {
		b, err := OpenFS(fstest.MapFS{
			"index.md": {Data: []byte(index)},
			"a.md":     {Data: []byte("---\ntype: T\ntitle: A\n---\n")},
		})
		if err != nil {
			t.Fatal(err)
		}
		issues := Lint(b)
		if !hasRule(issues, "okf-version-missing", SeverityWarning) {
			t.Errorf("index %q: want okf-version-missing:\n%s", index, render(issues))
		}
		if hasRule(issues, "okf-version", SeverityWarning) {
			t.Errorf("index %q: unexpected okf-version warning:\n%s", index, render(issues))
		}
		if !Conformant(issues) {
			t.Errorf("index %q: should stay conformant:\n%s", index, render(issues))
		}
	}
}

func TestLintDuplicateYAMLKey(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"index.md": {Data: []byte("---\nokf_version: \"0.3\"\n---\n")},
		"a.md":     {Data: []byte("---\ntype: Metric\ntitle: First\ntitle: Second\n---\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	issues := Lint(b)
	if !hasRule(issues, "duplicate-key", SeverityWarning) {
		t.Errorf("want duplicate-key warning:\n%s", render(issues))
	}
	if !Conformant(issues) {
		t.Errorf("duplicate key warning should not fail conformance:\n%s", render(issues))
	}
}

func TestLintNilBundle(t *testing.T) {
	if issues := Lint(nil); issues != nil {
		t.Errorf("Lint(nil) = %v, want nil", issues)
	}
}

func TestNestedFences(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{
			name: "4-backtick containing 3-backtick",
			body: "````markdown\n```sql\nSELECT 1\n```\n[inside](inside.md)\n````\n[outside](outside.md)\n",
			want: []string{"outside.md"},
		},
		{
			name: "backtick containing tilde",
			body: "```\n~~~\n[inside](inside.md)\n```\n[outside](outside.md)\n",
			want: []string{"outside.md"},
		},
		{
			name: "tilde containing backtick",
			body: "~~~\n```\n[inside](inside.md)\n~~~\n[outside](outside.md)\n",
			want: []string{"outside.md"},
		},
		{
			name: "inline triple backticks do not open fence",
			body: "```inline``` [real](real.md)\n",
			want: []string{"real.md"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bodyLinkTargets(tt.body, false); !slices.Equal(got, tt.want) {
				t.Errorf("bodyLinkTargets = %q, want %q", got, tt.want)
			}
		})
	}

	compTests := []struct {
		name string
		body string
		want bool
	}{
		{
			name: "heading inside 4-backtick after 3-backtick",
			body: "````md\n```\ncode\n```\n# Computation\n```\nSELECT 1\n```\n````\n",
			want: false,
		},
		{
			name: "heading inside backtick after tilde",
			body: "```\n~~~\n# Computation\n~~~\n```\n",
			want: false,
		},
		{
			name: "real Computation after nested fence",
			body: "````md\n```\ncode\n```\n````\n# Computation\n```sql\nSELECT 1\n```\n",
			want: true,
		},
	}
	for _, tt := range compTests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasComputationBlock(tt.body); got != tt.want {
				t.Errorf("hasComputationBlock = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestInlineCodeAndAngleBracketLinks(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{"single backtick span", "Use `[a](b.md)` in prose.\n", nil},
		{"double backtick span", "Use ``[a](b.md)`` in prose.\n", nil},
		{"double backtick containing single", "Use `` ` [a](b.md) `` in prose.\n", nil},
		{"shortcut inside inline code", "Use `[ref]` here.\n\n[ref]: target.md\n", nil},
		{"inline code inside link text", "See [`orders`](orders.md).\n", []string{"orders.md"}},
		{"angle bracket path with spaces", "See [s](<path with spaces.md>).\n", []string{"path with spaces.md"}},
		{"angle bracket path with spaces and title", "See [s](<path with spaces.md> \"a title\").\n", []string{"path with spaces.md"}},
		{"ref def angle bracket with spaces", "See [s].\n\n[s]: <path with spaces.md> \"title\"\n", []string{"path with spaces.md"}},
		{"unclosed backtick does not swallow link", "A `stray tick and [ok](ok.md).\n", []string{"ok.md"}},
		{"pathological open brackets", strings.Repeat("[", 20000) + "[ok](ok.md)\n", []string{"ok.md"}},
		{"pathological unclosed parens", strings.Repeat("[a](", 10000) + "\n", nil},
		{"pathological backticks", strings.Repeat("`", 20000) + "\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bodyLinkTargets(tt.body, false); !slices.Equal(got, tt.want) {
				t.Errorf("bodyLinkTargets = %q, want %q", got, tt.want)
			}
		})
	}
}

func FuzzResolve(f *testing.F) {
	f.Add("a/b", "c.md")
	f.Add("a/b", "/tables/orders.md#col")
	f.Add("a/b", "../../escape.md")
	f.Add("a/b", "https://example.com/a.md")
	f.Add("a/b", "my%20concept.md?q=1#frag")
	f.Add("a/b", "README.md")
	b := &Bundle{
		Concepts: map[ConceptID]*Concept{"a/b": {}, "a/c": {}},
		Skipped:  map[string]*Concept{"a/README.md": {}},
	}
	f.Fuzz(func(t *testing.T, from, target string) {
		id, ok := b.Resolve(ConceptID(from), target)
		if ok {
			if id == "" || strings.HasPrefix(string(id), "/") || strings.HasPrefix(string(id), "../") {
				t.Fatalf("Resolve(%q, %q) returned invalid ConceptID %q", from, target, id)
			}
			if b.Skipped[string(id)+".md"] != nil {
				t.Fatalf("Resolve(%q, %q) returned skipped file %q", from, target, id)
			}
		}
	})
}

func FuzzBodyLinkTargets(f *testing.F) {
	f.Add("[a](b.md)\n", false)
	f.Add("`[a](b.md)` and [`x`](y.md)\n", false)
	f.Add("````\n```\n[a](b.md)\n````\n", false)
	f.Add("[x](<a b.md> \"t\")\n# Citations\n[c](c.md)\n", true)
	f.Add("[[[[[[[a]((", false)
	f.Fuzz(func(t *testing.T, body string, legacy bool) {
		_ = bodyLinkTargets(body, legacy)
	})
}
