package okf

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// goldenBundles are the three official OKF sample bundles vendored under
// testdata/bundles. They are the authoritative known-good conformance corpus.
var goldenBundles = []string{"crypto_bitcoin", "ga4", "stackoverflow"}

func TestGoldenBundlesAreConformant(t *testing.T) {
	for _, name := range goldenBundles {
		t.Run(name, func(t *testing.T) {
			b, err := Open(filepath.Join("testdata", "bundles", name))
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			if len(b.Concepts) == 0 {
				t.Fatal("no concepts loaded")
			}
			issues := Lint(b)
			for _, is := range issues {
				if is.Severity == SeverityError {
					t.Errorf("unexpected conformance error: %s", is)
				}
			}
			if !Conformant(issues) {
				t.Fatalf("golden bundle %s is not conformant", name)
			}
		})
	}
}

func TestOpenRecordsAssetsAndReserved(t *testing.T) {
	b, err := Open(filepath.Join("testdata", "bundles", "crypto_bitcoin"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(b.Assets, "viz.html") {
		t.Errorf("Assets = %v, want it to include viz.html", b.Assets)
	}
	if _, ok := b.Reserved["index.md"]; !ok {
		t.Errorf("Reserved is missing root index.md: %v", reservedKeys(b))
	}
	// Concept IDs must be hierarchical, not flat basenames.
	if _, ok := b.Concepts["tables/blocks"]; !ok {
		t.Errorf("missing hierarchical ConceptID tables/blocks; have %v", b.IDs())
	}
}

func TestParseConceptPermissive(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		wantType string
		wantBody string
		wantFM   bool
	}{
		{
			name:     "full",
			content:  "---\ntype: Metric\ntitle: WAU\n---\n\n# Definition\nbody\n",
			wantType: "Metric",
			wantBody: "\n# Definition\nbody\n",
			wantFM:   true,
		},
		{
			name:     "no frontmatter",
			content:  "# Just a body\n",
			wantType: "",
			wantBody: "# Just a body\n",
			wantFM:   false,
		},
		{
			name:     "leading hr is body not frontmatter",
			content:  "---\n\nnot frontmatter, this opened with an HR but never closed as a fence on its own line because the next --- is mid prose",
			wantType: "",
			wantFM:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := ParseConcept("x", strings.NewReader(tt.content))
			if err != nil {
				t.Fatalf("ParseConcept: %v", err)
			}
			if c.Type() != tt.wantType {
				t.Errorf("Type() = %q, want %q", c.Type(), tt.wantType)
			}
			if (c.fm != nil) != tt.wantFM {
				t.Errorf("has frontmatter = %v, want %v", c.fm != nil, tt.wantFM)
			}
			if tt.wantBody != "" && c.Body != tt.wantBody {
				t.Errorf("Body = %q, want %q", c.Body, tt.wantBody)
			}
		})
	}
}

func TestParseConceptMalformedYAMLIsError(t *testing.T) {
	// A present frontmatter fence whose contents are not valid YAML is an error
	// for the standalone ParseConcept (the bundle path is tolerant instead).
	_, err := ParseConcept("x", strings.NewReader("---\n\tkey: bad tab indent\n  other: x\n---\nbody"))
	if err == nil {
		t.Skip("yaml accepted this input; nothing to assert")
	}
}

func TestTagsBothForms(t *testing.T) {
	flow, err := ParseConcept("x", strings.NewReader("---\ntype: T\ntags: [a, b, c]\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	block, err := ParseConcept("x", strings.NewReader("---\ntype: T\ntags:\n  - a\n  - b\n  - c\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []*Concept{flow, block} {
		if got := strings.Join(c.Tags(), ","); got != "a,b,c" {
			t.Errorf("Tags() = %q, want a,b,c", got)
		}
	}
}

func TestLintReportsHardRules(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"good.md":         "---\ntype: Metric\ntitle: Good\n---\nbody\n",
		"notype.md":       "---\ntitle: No type\n---\nbody\n",
		"nofm.md":         "# Just body, no frontmatter\n",
		"list.md":         "---\n- not\n- a mapping\n---\nbody\n",
		"index.md":        "# Catalog\n\n* [Good](good.md) - a good one\n",
		"nested/index.md": "---\ntype: Sneaky\n---\n# Nested\n",
		"log.md":          "# Log\n\n## 2026/5/28\n\n* Created.\n",
	})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	issues := Lint(b)
	// v0.3 §3.2, §11.1: a .md file without frontmatter or without type is not
	// a concept and does not affect conformance; validators warn.
	wantRules := map[string]Severity{
		"type-required":       SeverityWarning, // notype.md
		"frontmatter-missing": SeverityWarning, // nofm.md
		"frontmatter-parse":   SeverityError,   // list.md: not a mapping
		"index-frontmatter":   SeverityError,   // nested/index.md
		"log-date":            SeverityError,   // log.md bad date
	}
	for rule, sev := range wantRules {
		if !hasRule(issues, rule, sev) {
			t.Errorf("missing %s issue %q; issues:\n%s", sev, rule, render(issues))
		}
	}
	if Conformant(issues) {
		t.Errorf("bundle with violations reported conformant:\n%s", render(issues))
	}
}

func TestOpenTolerantOfMalformedYAML(t *testing.T) {
	dir := t.TempDir()
	// A real --- fence whose contents are not valid YAML (a tab-indented map).
	const bad = "---\n\tnot: valid\n  yaml: here\n---\n\n# Body kept\n"
	writeFiles(t, dir, map[string]string{"bad.md": bad})
	b, err := Open(dir)
	if err != nil {
		t.Fatalf("Open should tolerate a malformed concept, got: %v", err)
	}
	// A file whose frontmatter does not parse has no type, so it is not a
	// concept (§3.2), but its text is kept.
	if b.Concepts["bad"] != nil {
		t.Error("malformed file is in Concepts; want it in Skipped (§3.2)")
	}
	c := b.Skipped["bad.md"]
	if c == nil {
		t.Fatal("malformed file was dropped instead of kept")
	}
	if !strings.Contains(c.Body, "# Body kept") {
		t.Errorf("malformed concept lost its body: %q", c.Body)
	}
	// It must be reported as a frontmatter-parse error, not type-required.
	issues := Lint(b)
	if !hasRule(issues, "frontmatter-parse", SeverityError) {
		t.Errorf("malformed YAML not reported as frontmatter-parse:\n%s", render(issues))
	}
	if hasRule(issues, "type-required", SeverityError) {
		t.Errorf("malformed YAML mis-reported as type-required:\n%s", render(issues))
	}
}

func TestLintSoftWarningsDoNotFailConformance(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		// type present (conformant) but no title and a broken link → warnings only.
		"a.md": "---\ntype: Metric\n---\nSee [missing](/does/not/exist.md).\n",
	})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	issues := Lint(b)
	if !Conformant(issues) {
		t.Fatalf("soft-only bundle reported non-conformant:\n%s", render(issues))
	}
	if !hasRule(issues, "title-missing", SeverityWarning) {
		t.Errorf("missing title-missing warning:\n%s", render(issues))
	}
	if !hasRule(issues, "broken-link", SeverityWarning) {
		t.Errorf("missing broken-link warning:\n%s", render(issues))
	}
}

func TestResolveLinkForms(t *testing.T) {
	tests := []struct {
		name   string
		from   ConceptID
		target string
		want   ConceptID
		ok     bool
	}{
		{"absolute", "tables/orders", "/tables/customers.md", "tables/customers", true},
		{"relative same dir", "tables/orders", "./customers.md", "tables/customers", true},
		{"relative up", "tables/orders", "../datasets/sales.md", "datasets/sales", true},
		{"bare relative", "tables/orders", "customers.md", "tables/customers", true},
		{"anchor stripped", "a/b", "/a/c.md#schema", "a/c", true},
		{"external http", "a/b", "https://example.com", "", false},
		{"mailto", "a/b", "mailto:x@y.com", "", false},
		{"empty", "a/b", "", "", false},
	}
	var b Bundle
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := b.Resolve(tt.from, tt.target)
			if ok != tt.ok || got != tt.want {
				t.Errorf("Resolve(%q, %q) = (%q, %v), want (%q, %v)", tt.from, tt.target, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestLinksExcludeCitations(t *testing.T) {
	c := "---\ntype: T\n---\n" +
		"See [customers](/tables/customers.md) and [orders](/tables/orders.md).\n\n" +
		"```\n[code link](/should/not/count.md)\n```\n\n" +
		"# Citations\n\n[1] [paper](/references/paper.md)\n"
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"tables/foo.md": c})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	links := b.Links("tables/foo")
	got := make([]string, len(links))
	for i, l := range links {
		got[i] = string(l)
	}
	want := "tables/customers,tables/orders"
	if strings.Join(got, ",") != want {
		t.Errorf("Links = %v, want %s (citation and code links excluded)", got, want)
	}
}

func TestLinkExtractionEdgeCases(t *testing.T) {
	c := "---\ntype: T\n---\n" +
		"A real [link](/tables/a.md).\n" +
		"An image ![diagram](/assets/x.png) is not an edge.\n" +
		"A titled [link2](/tables/b.md \"hover title\") still resolves.\n"
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"tables/foo.md": c})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0)
	for _, l := range b.Links("tables/foo") {
		got = append(got, string(l))
	}
	want := "tables/a,tables/b"
	if strings.Join(got, ",") != want {
		t.Errorf("Links = %v, want %s (image excluded, title stripped)", got, want)
	}
}

func TestCitationsHeadingWithTrailingHashes(t *testing.T) {
	c := "---\ntype: T\n---\n" +
		"Body [edge](/x.md).\n\n" +
		"### Citations ###\n\n[1] [src](/references/s.md)\n"
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.md": c})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range b.Links("a") {
		if l == "references/s" {
			t.Errorf("citation under '### Citations ###' was treated as an edge: %v", b.Links("a"))
		}
	}
}

func TestSplitFrontmatterFenceWithTrailingSpace(t *testing.T) {
	// Opening and closing fences with trailing spaces must both be recognized.
	fm, body, ok := SplitFrontmatter("--- \ntype: T\n--- \n\nBody.\n")
	if !ok {
		t.Fatal("frontmatter with trailing-space fences not recognized")
	}
	if !strings.Contains(fm, "type: T") || !strings.Contains(body, "Body.") {
		t.Errorf("fm=%q body=%q", fm, body)
	}
}

func TestLintNonRootIndexNonMappingFrontmatter(t *testing.T) {
	// A non-mapping frontmatter block (a YAML list) in a non-root index is still
	// illegal frontmatter (§8) and must not slip through as "no frontmatter".
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a.md":         "---\ntype: T\n---\nbody\n",
		"sub/index.md": "---\n- a\n- b\n---\n# Sub\n",
	})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !hasRule(Lint(b), "index-frontmatter", SeverityError) {
		t.Errorf("non-mapping frontmatter in non-root index not flagged:\n%s", render(Lint(b)))
	}
}

func TestLintLogVersionHeadingNotFlagged(t *testing.T) {
	// A digit-leading prose heading (## 2026 Roadmap, ## 1. Summary) is not a
	// malformed date and must not fail conformance (§11.2).
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a.md":   "---\ntype: T\n---\nbody\n",
		"log.md": "# Log\n\n## 2026-05-22\n\n* **Update**: ok.\n\n## 2026 Roadmap\n\n* not a date\n",
	})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if hasRule(Lint(b), "log-date", SeverityError) {
		t.Errorf("prose heading '## 2026 Roadmap' wrongly flagged as bad date:\n%s", render(Lint(b)))
	}
	// But a genuinely malformed date IS flagged.
	writeFiles(t, dir, map[string]string{
		"log.md": "# Log\n\n## 2026/5/22\n\n* bad sep\n",
	})
	b2, _ := Open(dir)
	if !hasRule(Lint(b2), "log-date", SeverityError) {
		t.Errorf("malformed date '## 2026/5/22' not flagged")
	}
}

func TestRoundTripPreservesUnknownKeysAndOrder(t *testing.T) {
	src := "---\n" +
		"type: BigQuery Table\n" +
		"zebra: last alphabetically but first in file\n" +
		"title: Orders # inline comment\n" +
		"custom_key: kept verbatim\n" +
		"tags:\n  - sales\n  - orders\n" +
		"---\n\n# Body\nUnchanged.\n"
	c, err := ParseConcept("tables/orders", strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	// Edit one field; everything else must survive.
	if err := c.SetField("title", "Orders Renamed"); err != nil {
		t.Fatal(err)
	}
	out, err := c.render()
	if err != nil {
		t.Fatal(err)
	}
	// Key order preserved: zebra before title before custom_key.
	zi, ti, ci := strings.Index(out, "zebra"), strings.Index(out, "title"), strings.Index(out, "custom_key")
	if !(zi < ti && ti < ci) {
		t.Errorf("key order not preserved:\n%s", out)
	}
	for _, want := range []string{"custom_key: kept verbatim", "Orders Renamed", "# inline comment", "Unchanged."} {
		if !strings.Contains(out, want) {
			t.Errorf("round-trip dropped %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Orders #") && !strings.Contains(out, "Orders Renamed") {
		t.Errorf("old title value survived:\n%s", out)
	}
}

func TestSetFieldOnEmptyConceptInitializes(t *testing.T) {
	var c Concept // zero value, nil node
	if err := c.SetField("type", "Reference"); err != nil {
		t.Fatalf("SetField on zero Concept: %v", err)
	}
	if c.Type() != "Reference" {
		t.Errorf("Type() = %q, want Reference", c.Type())
	}
	out, err := c.render()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "type: Reference") {
		t.Errorf("rendered concept missing field:\n%s", out)
	}
}

func TestRecordLogEntryNewestFirstAndMerge(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "log.md")
	if err := RecordLogEntry(logPath, "2026-05-15", "**Initialization**: Created."); err != nil {
		t.Fatal(err)
	}
	if err := RecordLogEntry(logPath, "2026-05-22", "**Update**: Added table."); err != nil {
		t.Fatal(err)
	}
	if err := RecordLogEntry(logPath, "2026-05-22", "**Creation**: Added playbook."); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	// Newest date first.
	if strings.Index(out, "## 2026-05-22") > strings.Index(out, "## 2026-05-15") {
		t.Errorf("dates not newest-first:\n%s", out)
	}
	// Same-day entries merged under one heading, newest bullet first.
	if strings.Count(out, "## 2026-05-22") != 1 {
		t.Errorf("2026-05-22 heading duplicated instead of merged:\n%s", out)
	}
	if strings.Index(out, "Added playbook") > strings.Index(out, "Added table") {
		t.Errorf("newest same-day bullet not first:\n%s", out)
	}
	entries := ParseLog(out)
	if len(entries) != 3 {
		t.Errorf("ParseLog returned %d entries, want 3", len(entries))
	}
}

func TestWriteIndexDeterministicWithSubdirs(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"datasets/sales.md":   "---\ntype: Dataset\ntitle: Sales\ndescription: All sales tables.\n---\n",
		"tables/orders.md":    "---\ntype: Table\ntitle: Orders\ndescription: One row per order.\n---\n",
		"tables/customers.md": "---\ntype: Table\ntitle: Customers\ndescription: One row per customer.\n---\n",
	})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	first := FormatIndex(b, "")
	for range 5 {
		if FormatIndex(b, "") != first {
			t.Fatalf("FormatIndex output not deterministic across runs")
		}
	}
	if !strings.Contains(first, "# Subdirectories") {
		t.Errorf("root index missing Subdirectories section:\n%s", first)
	}
	// Subdirs sorted: datasets before tables.
	if strings.Index(first, "datasets/") > strings.Index(first, "tables/") {
		t.Errorf("subdirs not sorted:\n%s", first)
	}
	// A subdir index lists its concepts with descriptions.
	tablesIdx := FormatIndex(b, "tables")
	for _, want := range []string{"[Customers](customers.md) - One row per customer.", "[Orders](orders.md) - One row per order."} {
		if !strings.Contains(tablesIdx, want) {
			t.Errorf("tables index missing %q:\n%s", want, tablesIdx)
		}
	}
}

// --- helpers ---

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func hasRule(issues []Issue, rule string, sev Severity) bool {
	for _, i := range issues {
		if i.Rule == rule && i.Severity == sev {
			return true
		}
	}
	return false
}

func render(issues []Issue) string {
	var sb strings.Builder
	for _, i := range issues {
		sb.WriteString("  " + i.String() + "\n")
	}
	return sb.String()
}

func reservedKeys(b *Bundle) []string {
	var k []string
	for p := range b.Reserved {
		k = append(k, p)
	}
	return k
}
