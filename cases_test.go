package okf

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"go.yaml.in/yaml/v3"
)

// The tests in this file hold the cases of the OKF tests of github.com/tmc/kg,
// whose own OKF package was replaced by this one.

// openFiles writes files into a new directory and opens it as a bundle.
func openFiles(t *testing.T, files map[string]string) *Bundle {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files)
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseLogFields(t *testing.T) {
	entries := ParseLog("# Log\n\n## 2026-05-03\n* **Update**: a\n* **Update**: b\n\n## 2026-05-01\n* **Creation**: c\n")
	want := []LogEntry{
		{"2026-05-03", "**Update**: a"},
		{"2026-05-03", "**Update**: b"},
		{"2026-05-01", "**Creation**: c"},
	}
	if !slices.Equal(entries, want) {
		t.Errorf("ParseLog = %+v, want %+v", entries, want)
	}
}

func TestParseIndexEmDash(t *testing.T) {
	sections := ParseIndex("# Tables\n\n* [Orders](orders.md) - all orders\n* [Customers](customers.md) — all customers\n\n# Subdirectories\n\n* [datasets](datasets/) - the datasets\n")
	if len(sections) != 2 || sections[0].Heading != "Tables" || len(sections[0].Entries) != 2 {
		t.Fatalf("sections = %+v", sections)
	}
	want := []IndexEntry{{"Orders", "orders.md", "all orders"}, {"Customers", "customers.md", "all customers"}}
	if !slices.Equal(sections[0].Entries, want) {
		t.Errorf("entries = %+v, want %+v", sections[0].Entries, want)
	}
}

func TestFormatIndexOrder(t *testing.T) {
	b := openFiles(t, map[string]string{
		"tables/orders.md":    "---\ntype: BigQuery Table\ntitle: Orders\ndescription: One row per order.\n---\nb\n",
		"tables/customers.md": "---\ntype: BigQuery Table\ntitle: Customers\ndescription: One row per customer.\n---\nb\n",
		"datasets/sales.md":   "---\ntype: BigQuery Dataset\ntitle: Sales\ndescription: Sales tables.\n---\nb\n",
	})
	root := FormatIndex(b, "")
	for range 5 {
		if got := FormatIndex(b, ""); got != root {
			t.Fatal("FormatIndex is not deterministic")
		}
	}
	if want := "# Subdirectories\n\n* [datasets](datasets/) - Sales tables.\n* [tables](tables/) - One row per customer.\n"; root != want {
		t.Errorf("root index:\n%s\nwant:\n%s", root, want)
	}
	if got, want := FormatIndex(b, "tables"), "# Concepts\n\n* [Customers](customers.md) - One row per customer.\n* [Orders](orders.md) - One row per order.\n"; got != want {
		t.Errorf("tables index:\n%s\nwant:\n%s", got, want)
	}
}

func TestLintErrorCases(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		rule  string
	}{
		{"unclosed flow sequence", map[string]string{"a.md": "---\ntype: [unclosed\n---\nbody\n"}, "frontmatter-parse"},
		{"calendar-invalid log date", map[string]string{
			"a.md":   "---\ntype: T\n---\n",
			"log.md": "# Log\n\n## 2026-13-99\n* **Update**: x\n",
		}, "log-date"},
	}
	for _, tt := range tests {
		issues := Lint(openFiles(t, tt.files))
		if !hasRule(issues, tt.rule, SeverityError) || Conformant(issues) {
			t.Errorf("%s: want a %s error:\n%s", tt.name, tt.rule, render(issues))
		}
	}
}

func TestLintNonConceptCases(t *testing.T) {
	for _, content := range []string{
		"---\n---\nbody\n",
		"---\ntype: \"\"\ntitle: T\n---\nbody\n",
	} {
		b := openFiles(t, map[string]string{"a.md": content})
		issues := Lint(b)
		if !hasRule(issues, "type-required", SeverityWarning) || !Conformant(issues) || b.Concepts["a"] != nil {
			t.Errorf("%q: want a type-required warning, conformance, and no concept:\n%s", content, render(issues))
		}
	}
}

func TestLintLogProseHeading(t *testing.T) {
	issues := Lint(openFiles(t, map[string]string{
		"a.md":   "---\ntype: T\n---\n",
		"log.md": "# Log\n\n## 2026-05-01\n* **Update**: x\n\n## Notes\nsome prose\n",
	}))
	if !Conformant(issues) {
		t.Errorf("a prose ## heading in log.md is not an error:\n%s", render(issues))
	}
}

func TestOpenPermissive(t *testing.T) {
	b := openFiles(t, map[string]string{
		"good.md":    "---\ntype: Reference\n---\nok\n",
		"bad.md":     "---\ntype: [unclosed\n---\nstill kept\n",
		"nofm.md":    "no frontmatter here\n",
		"index.md":   "# Listing\n",
		"asset.json": `{"x":1}`,
	})
	if got := b.IDs(); !slices.Equal(got, []ConceptID{"good"}) {
		t.Errorf("IDs = %v, want [good]", got)
	}
	for _, rel := range []string{"bad.md", "nofm.md"} {
		if b.Skipped[rel] == nil {
			t.Errorf("%s dropped; want it in Skipped", rel)
		}
	}
	if b.Skipped["bad.md"] != nil && b.Skipped["bad.md"].Body != "still kept\n" {
		t.Errorf("bad.md body = %q", b.Skipped["bad.md"].Body)
	}
	if !slices.Equal(b.Assets, []string{"asset.json"}) {
		t.Errorf("Assets = %v, want [asset.json]", b.Assets)
	}
}

func TestLintIgnoresFencedAndCitedLinks(t *testing.T) {
	body := strings.Join([]string{
		"---", "type: Reference", "---",
		"See [real](/exists.md).",
		"",
		"```sql",
		"-- # Citations",
		"SELECT [not a link](/phantom1.md)",
		"```",
		"",
		"After the fence [real2](/exists.md).",
		"",
		"### Citations",
		"[1] [cited](/phantom2.md)",
	}, "\n")
	issues := Lint(openFiles(t, map[string]string{
		"a.md":      body + "\n",
		"exists.md": "---\ntype: Reference\n---\nok\n",
	}))
	if hasRule(issues, "broken-link", SeverityWarning) {
		t.Errorf("links in a fence or under Citations (no version) are not links:\n%s", render(issues))
	}
}

func TestLintReservedAndDirectoryLinks(t *testing.T) {
	issues := Lint(openFiles(t, map[string]string{
		"a.md": "---\ntype: Reference\n---\nBack to [index](/index.md), the [log](/log.md), and the [datasets](/datasets/).\n",
	}))
	if hasRule(issues, "broken-link", SeverityWarning) {
		t.Errorf("links to reserved files and directories are not broken:\n%s", render(issues))
	}
}

func TestResolveCases(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"tables/Orders.md": {Data: []byte("---\ntype: T\n---\n")},
		"tables/users.md":  {Data: []byte("---\ntype: T\n---\n")},
		"tables/Users.md":  {Data: []byte("---\ntype: T\n---\n")},
		"a.md":             {Data: []byte("---\ntype: T\ntitle: A\n---\nSee [o](/tables/orders.md).\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		from   ConceptID
		target string
		want   ConceptID
		ok     bool
	}{
		{"index", "/overview.md", "overview", true},
		{"a", "tel:12345", "", false},
		{"a/b", "other", "", false},
		{"a", "/tables/orders.md", "tables/orders", true},
		{"a", "/tables/Users.md", "tables/Users", true},
		{"a", "/tables/users.md", "tables/users", true},
	}
	for _, tt := range tests {
		got, ok := b.Resolve(tt.from, tt.target)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Resolve(%q, %q) = (%q, %v), want (%q, %v)", tt.from, tt.target, got, ok, tt.want, tt.ok)
		}
	}
	if !hasRule(Lint(b), "link-case", SeverityWarning) {
		t.Errorf("want link-case for /tables/orders.md:\n%s", render(Lint(b)))
	}
}

func TestEditBytes(t *testing.T) {
	tests := []struct {
		name string
		src  string
		edit func(c *Concept) error
		want string
	}{
		{
			name: "delete before a head comment, append a bool",
			src: "---\ntype: BigQuery Table # the kind\ntitle: Orders\n# a head comment\n" +
				"tags:\n  - sales\n  - orders\ncustom_key: keep me\n---\n# Body\n",
			edit: func(c *Concept) error {
				if err := c.SetField("reviewed", true); err != nil {
					return err
				}
				c.DeleteField("title")
				return nil
			},
			want: "---\ntype: BigQuery Table # the kind\n# a head comment\n" +
				"tags:\n  - sales\n  - orders\ncustom_key: keep me\nreviewed: true\n---\n# Body\n",
		},
		{
			name: "append beside nested unknown keys",
			src: "---\ntype: Metric\nx-acme-owner: \"team:finance\" # who to ask\n" +
				"generated:\n  by: reference_agent/gemini-2.5-pro\n  at: \"2026-06-20T14:00:00Z\"\n  x-acme-run: { id: 42, region: us }\n" +
				"sources:\n  - id: rev-policy\n    resource: https://wiki.acme/finance/revenue-recognition\n    x-acme-confidence: high\n---\nBody.\n",
			edit: func(c *Concept) error { return c.SetField("status", "deprecated") },
			want: "---\ntype: Metric\nx-acme-owner: \"team:finance\" # who to ask\n" +
				"generated:\n  by: reference_agent/gemini-2.5-pro\n  at: \"2026-06-20T14:00:00Z\"\n  x-acme-run: { id: 42, region: us }\n" +
				"sources:\n  - id: rev-policy\n    resource: https://wiki.acme/finance/revenue-recognition\n    x-acme-confidence: high\n" +
				"status: deprecated\n---\nBody.\n",
		},
	}
	for _, tt := range tests {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{"a.md": tt.src})
		b, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := tt.edit(b.Concepts["a"]); err != nil {
			t.Fatal(err)
		}
		if err := b.WriteConcept("a"); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(filepath.Join(dir, "a.md"))
		if string(got) != tt.want {
			t.Errorf("%s:\ngot:\n%s\nwant:\n%s", tt.name, got, tt.want)
		}
	}
}

func TestFrontmatterReflectsSetField(t *testing.T) {
	c, err := ParseConcept("a", strings.NewReader("---\ntype: Reference\n---\nbody\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetField("tags", []string{"x", "y"}); err != nil {
		t.Fatal(err)
	}
	if got, ok := c.Frontmatter()["tags"].([]any); !ok || !slices.Equal(got, []any{"x", "y"}) {
		t.Errorf("Frontmatter()[tags] = %#v, want []any{x, y}", c.Frontmatter()["tags"])
	}
}

func TestSetFieldOnBareFileMakesConcept(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a.md")
	writeFiles(t, dir, map[string]string{"a.md": "no frontmatter body\n"})
	c, err := ParseConceptFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetField("type", "Reference"); err != nil {
		t.Fatal(err)
	}
	if err := WriteConcept(name, c); err != nil {
		t.Fatal(err)
	}
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := b.Concepts["a"]; c == nil || c.Type() != "Reference" || c.Body != "no frontmatter body\n" {
		t.Errorf("after SetField on a bare file: Concepts[a] = %+v", c)
	}
}

func TestSetFieldRejectsNonMapping(t *testing.T) {
	if err := setField(nil, "k", "v"); err == nil {
		t.Error("setField(nil) succeeded")
	}
	if err := setField(&yaml.Node{Kind: yaml.SequenceNode}, "k", "v"); err == nil {
		t.Error("setField on a sequence succeeded")
	}
}

func TestLintPathFieldsAndComputation(t *testing.T) {
	clean := "---\ntitle: A\ntype: Attested Computation\nruntime: bigquery\nattester: {resource: /a.py}\n" +
		"generated: {by: a/1, at: \"2026-06-01T00:00:00Z\"}\nverified: {by: \"team:x\", at: \"2026-06-02\"}\n" +
		"sources: [{resource: \"all queries in project X\", author: \"team:y\"}]\n" +
		"status: deprecated\nsuperseded_by: b.md\nx-acme-owner: [any, shape]\n---\n# Computation\n```sql\nSELECT 1\n```\n"
	issues := Lint(openFiles(t, map[string]string{
		"index.md": "---\nokf_version: \"0.3\"\ntitle: T\nlicense: MIT\nx-acme: 1\n---\n",
		"sub/a.md": clean,
		// Path fields resolve from the containing file (§6.2): sub/b.md.
		"sub/b.md": "---\ntype: T\ntitle: B\n---\n",
	}))
	if len(issues) != 0 {
		t.Errorf("clean bundle has issues:\n%s", render(issues))
	}

	issues = Lint(openFiles(t, map[string]string{
		"index.md": "---\nokf_version: \"0.3\"\n---\n",
		"a.md":     "---\ntitle: A\ntype: Attested Computation\nruntime: bigquery\nattester: {resource: /a.py}\n---\n# Computation\nNo code.\n",
	}))
	if !hasRule(issues, "not-attestable", SeverityWarning) {
		t.Errorf("a Computation section without code: want not-attestable:\n%s", render(issues))
	}
}

func TestLintByVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string // "" means no index.md
		files   map[string]string
		rule    string
		want    bool
	}{
		// A v0.2-style path written from the bundle root resolves for 0.2 and
		// no version (§12.1), but not for 0.3.
		{"superseded_by root path", "", supersededFiles, "superseded-by", false},
		{"superseded_by root path", "0.2", supersededFiles, "superseded-by", false},
		{"superseded_by root path", "0.3", supersededFiles, "superseded-by", true},
		// Citations links count in v0.3 only (Appendix B.1).
		{"citation link", "", citationFiles, "broken-link", false},
		{"citation link", "0.1", citationFiles, "broken-link", false},
		{"citation link", "0.3", citationFiles, "broken-link", true},
	}
	for _, tt := range tests {
		files := map[string]string{}
		for k, v := range tt.files {
			files[k] = v
		}
		if tt.version != "" {
			files["index.md"] = "---\nokf_version: \"" + tt.version + "\"\n---\n"
		}
		issues := Lint(openFiles(t, files))
		if got := hasRule(issues, tt.rule, SeverityWarning); got != tt.want {
			t.Errorf("%s, version %q: %s = %v, want %v:\n%s", tt.name, tt.version, tt.rule, got, tt.want, render(issues))
		}
	}
}

var supersededFiles = map[string]string{
	"metrics/old.md": "---\ntype: T\ntitle: O\nstatus: deprecated\nsuperseded_by: metrics/new.md\n---\n",
	"metrics/new.md": "---\ntype: T\ntitle: N\n---\n",
}

var citationFiles = map[string]string{
	"a.md": "---\ntype: T\ntitle: A\n---\n# Citations\n\n* [paper](/missing.md)\n",
}

func TestVersionField(t *testing.T) {
	tests := []struct {
		index   string
		version string
		rule    string
	}{
		{"", "", "okf-version-missing"},
		{"---\nokf_version: 0.3\n---\n", "0.3", "okf-version-unquoted"},
		{"---\nokf_version: \"9.9\"\n---\n", "9.9", "okf-version"},
	}
	for _, tt := range tests {
		files := map[string]string{"a.md": "---\ntype: T\ntitle: A\n---\n"}
		if tt.index != "" {
			files["index.md"] = tt.index
		}
		b := openFiles(t, files)
		if b.Version != tt.version {
			t.Errorf("index %q: Version = %q, want %q", tt.index, b.Version, tt.version)
		}
		if issues := Lint(b); !hasRule(issues, tt.rule, SeverityWarning) || !Conformant(issues) {
			t.Errorf("index %q: want a %s warning:\n%s", tt.index, tt.rule, render(issues))
		}
	}
}

func TestOpenSkipsDotFiles(t *testing.T) {
	b := openFiles(t, map[string]string{
		"a.md":          "---\ntype: T\n---\n",
		".hidden.md":    "---\ntype: T\n---\n",
		"sub/.draft.md": "---\ntype: T\n---\n",
		".git/x.md":     "---\ntype: T\n---\n",
	})
	if got := b.IDs(); !slices.Equal(got, []ConceptID{"a"}) || len(b.Skipped) != 0 || len(b.Assets) != 0 {
		t.Errorf("IDs = %v, Skipped = %v, Assets = %v; want only a", got, b.Skipped, b.Assets)
	}
}

func TestLintReferenceLinkOnly(t *testing.T) {
	issues := Lint(openFiles(t, map[string]string{
		"index.md": "---\nokf_version: \"0.3\"\n---\n",
		"a.md":     "---\ntype: T\ntitle: A\n---\nSee [the table][t] and ![img](/missing.png).\n\n[t]: /tables/missing.md\n",
	}))
	if len(issues) != 1 || issues[0].Rule != "broken-link" || !strings.Contains(issues[0].Detail, "tables/missing") {
		t.Errorf("want one broken-link for the reference link:\n%s", render(issues))
	}
}

func TestV03GoldenConceptCounts(t *testing.T) {
	for name, want := range map[string]int{"acme_retail": 9, "crypto_bitcoin": 9} {
		if got := len(openV03(t, name).Concepts); got != want {
			t.Errorf("%s: %d concepts, want %d", name, got, want)
		}
	}
}
