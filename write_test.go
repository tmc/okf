package okf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteConceptAndParseConceptFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "tables", "orders.md")
	c := &Concept{ID: "tables/orders", Body: "\n# Schema\n\nrows.\n"}
	for k, v := range map[string]string{
		"type":      "BigQuery Table",
		"title":     "Orders",
		"resource":  "https://example.com/orders",
		"timestamp": "2026-05-28T00:00:00Z",
	} {
		if err := c.SetField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteConcept(name, c); err != nil {
		t.Fatalf("WriteConcept: %v", err)
	}
	got, err := ParseConceptFile(name)
	if err != nil {
		t.Fatalf("ParseConceptFile: %v", err)
	}
	if got.Type() != "BigQuery Table" || got.Title() != "Orders" {
		t.Errorf("type/title not round-tripped: %q / %q", got.Type(), got.Title())
	}
	if got.Resource() != "https://example.com/orders" {
		t.Errorf("Resource() = %q", got.Resource())
	}
	if got.Timestamp() != "2026-05-28T00:00:00Z" {
		t.Errorf("Timestamp() = %q", got.Timestamp())
	}
	if !strings.Contains(got.Body, "# Schema") {
		t.Errorf("body not round-tripped: %q", got.Body)
	}
}

func TestBundleWriteConceptAtomicEdit(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"tables/orders.md": "---\ntype: T\ntitle: Old\ncomment_key: keep # c\n---\nbody\n",
	})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Concepts["tables/orders"].SetField("title", "New"); err != nil {
		t.Fatal(err)
	}
	if err := b.WriteConcept("tables/orders"); err != nil {
		t.Fatalf("Bundle.WriteConcept: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "tables", "orders.md"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	if !strings.Contains(out, "title: New") {
		t.Errorf("edit not written:\n%s", out)
	}
	if !strings.Contains(out, "comment_key: keep") {
		t.Errorf("unknown key not preserved on disk:\n%s", out)
	}
	// Writing an unknown ConceptID is an error, not a panic.
	if err := b.WriteConcept("does/not/exist"); err == nil {
		t.Error("WriteConcept of missing concept should error")
	}
}

func TestDeleteField(t *testing.T) {
	c, err := ParseConcept("x", strings.NewReader("---\ntype: T\ndrop_me: gone\nkeep: yes\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !c.DeleteField("drop_me") {
		t.Error("DeleteField reported absent for a present key")
	}
	if c.DeleteField("never_existed") {
		t.Error("DeleteField reported present for an absent key")
	}
	out, err := c.render()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "drop_me") {
		t.Errorf("deleted key survived:\n%s", out)
	}
	if !strings.Contains(out, "keep: yes") {
		t.Errorf("sibling key lost on delete:\n%s", out)
	}
}

func TestWriteIndexFileRootHasVersion(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"tables/orders.md": "---\ntype: T\ntitle: Orders\ndescription: d.\n---\n",
	})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteIndexFile(b, ""); err != nil {
		t.Fatalf("WriteIndexFile root: %v", err)
	}
	if err := WriteIndexFile(b, "tables"); err != nil {
		t.Fatalf("WriteIndexFile tables: %v", err)
	}
	root, _ := os.ReadFile(filepath.Join(dir, "index.md"))
	if !strings.Contains(string(root), "okf_version:") {
		t.Errorf("root index missing okf_version:\n%s", root)
	}
	sub, _ := os.ReadFile(filepath.Join(dir, "tables", "index.md"))
	if strings.Contains(string(sub), "okf_version") {
		t.Errorf("non-root index must not carry frontmatter:\n%s", sub)
	}
	// Re-open: both indexes must lint clean.
	b2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !Conformant(Lint(b2)) {
		t.Errorf("generated indexes are not conformant:\n%s", render(Lint(b2)))
	}
}

func TestParseIndex(t *testing.T) {
	sections := ParseIndex("# Concepts\n\n* [Orders](orders.md) - one row per order\n* [Customers](customers.md)\n\n# Subdirectories\n\n* [tables](tables/) - the tables\n")
	if len(sections) != 2 {
		t.Fatalf("got %d sections, want 2: %+v", len(sections), sections)
	}
	if sections[0].Heading != "Concepts" || len(sections[0].Entries) != 2 {
		t.Errorf("section 0 = %+v", sections[0])
	}
	e := sections[0].Entries[0]
	if e.Title != "Orders" || e.Target != "orders.md" || e.Description != "one row per order" {
		t.Errorf("entry 0 = %+v", e)
	}
	if sections[1].Heading != "Subdirectories" || sections[1].Entries[0].Target != "tables/" {
		t.Errorf("section 1 = %+v", sections[1])
	}
}

func TestIssueString(t *testing.T) {
	i := Issue{File: "a.md", Rule: "type-required", Detail: "no type", Severity: SeverityError}
	if got := i.String(); got != "a.md: [error] type-required: no type" {
		t.Errorf("Issue.String() = %q", got)
	}
}
