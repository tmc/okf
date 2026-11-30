package okf

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"go.yaml.in/yaml/v3"
)

func TestUTF8BOMFrontmatter(t *testing.T) {
	bom := "\xef\xbb\xbf"
	doc := bom + "---\ntype: Table\ntitle: Orders\n---\n# Orders\n"

	fm, body, ok := SplitFrontmatter(doc)
	if !ok {
		t.Fatal("SplitFrontmatter returned ok=false for BOM-prefixed document")
	}
	if !strings.Contains(fm, "type: Table") {
		t.Errorf("frontmatter = %q, want type: Table", fm)
	}
	if body != "# Orders\n" {
		t.Errorf("body = %q, want %q", body, "# Orders\n")
	}

	b, err := OpenFS(fstest.MapFS{
		"orders.md": &fstest.MapFile{Data: []byte(doc)},
	})
	if err != nil {
		t.Fatalf("OpenFS: %v", err)
	}
	if len(b.Skipped) != 0 {
		t.Errorf("BOM-prefixed concept was demoted to Skipped: %v", b.Skipped)
	}
	c := b.Concepts["orders"]
	if c == nil || c.Type() != "Table" || c.Title() != "Orders" {
		t.Fatalf("concept = %+v, want Type=Table Title=Orders", c)
	}
}

func TestFlowStyleFrontmatterEdit(t *testing.T) {
	input := "---\n{type: Table, title: Old}\n---\nBody text.\n"
	c, err := ParseConcept("orders", strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseConcept: %v", err)
	}
	if err := c.SetField("title", "New"); err != nil {
		t.Fatalf("SetField: %v", err)
	}
	var buf bytes.Buffer
	if _, err := c.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	reparsed, err := ParseConcept("orders", strings.NewReader(buf.String()))
	if err != nil {
		t.Fatalf("reparse after flow-style edit failed: %v\noutput:\n%s", err, buf.String())
	}
	if reparsed.Type() != "Table" || reparsed.Title() != "New" || reparsed.Body != "Body text.\n" {
		t.Errorf("reparsed = (type=%q, title=%q, body=%q), want (Table, New, Body text.\\n)",
			reparsed.Type(), reparsed.Title(), reparsed.Body)
	}
}

func TestDuplicateTopLevelYAMLKeysEdit(t *testing.T) {
	input := "---\ntype: Table\ntitle: First\ntitle: Second\ndescription: Old\n---\nbody\n"
	c, err := ParseConcept("dup", strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseConcept: %v", err)
	}
	if err := c.SetField("description", "New"); err != nil {
		t.Fatalf("SetField: %v", err)
	}
	var buf bytes.Buffer
	if _, err := c.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	out := buf.String()
	// Ensure the second value wasn't duplicated over the first.
	if strings.Count(out, "Second") != 1 {
		t.Errorf("duplicate key segment was duplicated:\n%s", out)
	}
	if strings.Count(out, "First") != 1 {
		t.Errorf("first key value was lost:\n%s", out)
	}
	if _, err := ParseConcept("dup", strings.NewReader(out)); err != nil {
		t.Fatalf("reparse failed: %v\n%s", err, out)
	}
}

func TestCarryOverStyleQuotingSafety(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"bool_true", "true"},
		{"bool_false", "false"},
		{"null_word", "null"},
		{"float_str", "0.1"},
		{"date_str", "2026-01-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ParseConcept("x", strings.NewReader("---\ntype: Table\ntitle: PlainTitle\n---\n"))
			if err != nil {
				t.Fatalf("ParseConcept: %v", err)
			}
			if err := c.SetField("title", tc.value); err != nil {
				t.Fatalf("SetField: %v", err)
			}
			var buf bytes.Buffer
			if _, err := c.WriteTo(&buf); err != nil {
				t.Fatalf("WriteTo: %v", err)
			}
			reparsed, err := ParseConcept("x", strings.NewReader(buf.String()))
			if err != nil {
				t.Fatalf("reparse: %v\n%s", err, buf.String())
			}
			if got := reparsed.Title(); got != tc.value {
				t.Errorf("Title() = %q, want %q\nrendered:\n%s", got, tc.value, buf.String())
			}
			valNode := getField(reparsed.node(), "title")
			if valNode == nil || valNode.Tag != "!!str" {
				t.Errorf("title node tag = %v, want !!str\nrendered:\n%s", valNode, buf.String())
			}
		})
	}
}

func TestCarryOverStyleBlockToSingleLine(t *testing.T) {
	input := "---\ntype: Table\ndescription: |\n  line one\n  line two\n---\n"
	c, err := ParseConcept("x", strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseConcept: %v", err)
	}
	for _, val := range []string{"single line", ""} {
		if err := c.SetField("description", val); err != nil {
			t.Fatalf("SetField(%q): %v", val, err)
		}
		var buf bytes.Buffer
		if _, err := c.WriteTo(&buf); err != nil {
			t.Fatalf("WriteTo: %v", err)
		}
		reparsed, err := ParseConcept("x", strings.NewReader(buf.String()))
		if err != nil {
			t.Fatalf("reparse(%q): %v\n%s", val, err, buf.String())
		}
		if got := reparsed.Description(); got != val {
			t.Errorf("Description() = %q, want %q\nrendered:\n%s", got, val, buf.String())
		}
	}
}

func TestAliasCycleSafety(t *testing.T) {
	a := &yaml.Node{Kind: yaml.AliasNode}
	b := &yaml.Node{Kind: yaml.AliasNode, Alias: a}
	a.Alias = b

	if !isAbsent(a) {
		t.Error("isAbsent on alias cycle = false, want true")
	}
	if got := scalarValue(a); got != "" {
		t.Errorf("scalarValue on alias cycle = %q, want empty", got)
	}
	if got := listItems(a); got != nil {
		t.Errorf("listItems on alias cycle = %v, want nil", got)
	}
}

func TestDeleteAllFieldsWithFenceBody(t *testing.T) {
	body := "---\nfake: frontmatter\n---\nreal body\n"
	c, err := ParseConcept("x", strings.NewReader("---\ntype: Table\n---\n"+body))
	if err != nil {
		t.Fatalf("ParseConcept: %v", err)
	}
	if !c.DeleteField("type") {
		t.Fatal("DeleteField(type) = false, want true")
	}
	var buf bytes.Buffer
	if _, err := c.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	reparsed, err := ParseConcept("x", strings.NewReader(buf.String()))
	if err != nil {
		t.Fatalf("reparse: %v\n%s", err, buf.String())
	}
	if reparsed.Frontmatter() != nil {
		t.Errorf("Frontmatter() = %v, want nil (body was parsed as frontmatter!)", reparsed.Frontmatter())
	}
	if reparsed.Body != body {
		t.Errorf("Body = %q, want %q", reparsed.Body, body)
	}
}

func TestPathContainment(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"orders.md": "---\ntype: Table\ntitle: Orders\n---\n",
	})
	b, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	badIDs := []ConceptID{"../escape", "/abs/path", "a/../../escape", `a\b`, "", "."}
	for _, id := range badIDs {
		b.Concepts[id] = &Concept{ID: id, Body: "x"}
		if err := b.WriteConcept(id); err == nil {
			t.Errorf("Bundle.WriteConcept(%q) succeeded, want error", id)
		}
		delete(b.Concepts, id)
	}

	badDirs := []string{"../escape", "/etc", "a/../../escape", `sub\dir`}
	for _, d := range badDirs {
		if err := WriteIndexFile(b, d); err == nil {
			t.Errorf("WriteIndexFile(b, %q) succeeded, want error", d)
		}
	}

	// Both "/" and "./" normalize to root and emit okf_version frontmatter.
	for _, rootDir := range []string{"/", "./"} {
		if err := WriteIndexFile(b, rootDir); err != nil {
			t.Fatalf("WriteIndexFile(b, %q): %v", rootDir, err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "index.md"))
		if err != nil {
			t.Fatalf("ReadFile root index.md: %v", err)
		}
		if !strings.Contains(string(data), "okf_version:") {
			t.Errorf("WriteIndexFile(b, %q) missing okf_version:\n%s", rootDir, data)
		}
	}
}

// noReadAssetFS wraps an fs.FS and fails if Open is called on a non-.md file.
type noReadAssetFS struct {
	fsys fs.FS
}

func (n noReadAssetFS) Open(name string) (fs.File, error) {
	if strings.HasSuffix(name, ".parquet") || strings.HasSuffix(name, ".sqlite") {
		return nil, errors.New("asset bytes must not be read")
	}
	return n.fsys.Open(name)
}

func (n noReadAssetFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return fs.ReadDir(n.fsys, name)
}

func (n noReadAssetFS) Stat(name string) (fs.FileInfo, error) {
	return fs.Stat(n.fsys, name)
}

func TestOpenFSDefersNonMarkdownReads(t *testing.T) {
	mfs := fstest.MapFS{
		"orders.md":         &fstest.MapFile{Data: []byte("---\ntype: Table\n---\n")},
		"data/huge.parquet": &fstest.MapFile{Data: []byte("should not be read")},
		"data/cache.sqlite": &fstest.MapFile{Data: []byte("should not be read")},
	}
	b, err := OpenFS(noReadAssetFS{mfs})
	if err != nil {
		t.Fatalf("OpenFS read non-.md asset bytes: %v", err)
	}
	wantAssets := []string{"data/cache.sqlite", "data/huge.parquet"}
	if !slices.Equal(b.Assets, wantAssets) {
		t.Errorf("Assets = %v, want %v", b.Assets, wantAssets)
	}
}

func TestWriteFileAtomicModePreservation(t *testing.T) {
	dir := t.TempDir()
	newFile := filepath.Join(dir, "new.md")
	if err := writeFileAtomic(newFile, []byte("hello")); err != nil {
		t.Fatalf("writeFileAtomic new: %v", err)
	}
	fi, err := os.Stat(newFile)
	if err != nil {
		t.Fatalf("Stat new: %v", err)
	}
	if fi.Mode().Perm() == 0o600 {
		t.Errorf("new file mode = %04o, should not be hardcoded 0600", fi.Mode().Perm())
	}

	// Preserve an explicit existing mode across atomic overwrite.
	existing := filepath.Join(dir, "existing.md")
	if err := os.WriteFile(existing, []byte("v1"), 0o640); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.Chmod(existing, 0o640); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	if err := writeFileAtomic(existing, []byte("v2")); err != nil {
		t.Fatalf("writeFileAtomic existing: %v", err)
	}
	fi, err = os.Stat(existing)
	if err != nil {
		t.Fatalf("Stat existing: %v", err)
	}
	if got := fi.Mode().Perm(); got != 0o640 {
		t.Errorf("preserved mode = %04o, want 0640", got)
	}
}

func TestCRLFNormalization(t *testing.T) {
	cases := []struct {
		name  string
		input string
		body  string
	}{
		{
			name:  "with_frontmatter",
			input: "---\r\ntype: Table\r\ntitle: Orders\r\n---\r\nline1\r\nline2\r\n",
			body:  "line1\nline2\n",
		},
		{
			name:  "without_frontmatter",
			input: "# Heading\r\nline1\r\nline2\r\n",
			body:  "# Heading\nline1\nline2\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ParseConcept("x", strings.NewReader(tc.input))
			if err != nil {
				t.Fatalf("ParseConcept: %v", err)
			}
			if strings.Contains(c.Body, "\r") {
				t.Errorf("Body still contains CR: %q", c.Body)
			}
			if c.Body != tc.body {
				t.Errorf("Body = %q, want %q", c.Body, tc.body)
			}
		})
	}
}

func TestNilSafety(t *testing.T) {
	if err := WriteConcept(filepath.Join(t.TempDir(), "x.md"), nil); err == nil {
		t.Error("WriteConcept(path, nil) = nil, want error")
	}
	if _, err := ParseConcept("x", nil); err == nil {
		t.Error("ParseConcept(x, nil) = nil, want error")
	}
	if _, err := OpenFS(nil); err == nil {
		t.Error("OpenFS(nil) = nil, want error")
	}
	if got := FormatIndex(nil, ""); got != "" {
		t.Errorf("FormatIndex(nil, \"\") = %q, want empty", got)
	}
	if err := WriteIndexFile(nil, ""); err == nil {
		t.Error("WriteIndexFile(nil, \"\") = nil, want error")
	}

	var nb *Bundle
	if nb.Index() != nil || nb.IDs() != nil {
		t.Error("nil *Bundle accessors should return nil")
	}
	if err := nb.WriteConcept("a"); err == nil {
		t.Error("(*Bundle)(nil).WriteConcept = nil, want error")
	}

	var nc *Concept
	if nc.Type() != "" || nc.Title() != "" || nc.Description() != "" ||
		nc.Resource() != "" || nc.Timestamp() != "" || nc.DisplayTitle() != "" ||
		nc.Tags() != nil || nc.Frontmatter() != nil {
		t.Error("nil *Concept accessors should return zero values")
	}
	if err := nc.SetField("a", "b"); err == nil {
		t.Error("(*Concept)(nil).SetField = nil, want error")
	}
	if nc.DeleteField("a") {
		t.Error("(*Concept)(nil).DeleteField = true, want false")
	}
	if _, err := nc.WriteTo(&bytes.Buffer{}); err == nil {
		t.Error("(*Concept)(nil).WriteTo = nil, want error")
	}

	var nrf *ReservedFile
	if nrf.OKFVersion() != "" || nrf.Title() != "" || nrf.Description() != "" || nrf.License() != "" {
		t.Error("nil *ReservedFile accessors should return empty strings")
	}
}

func TestRecordLogEntryValidationPreambleAndBackdate(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "log.md")

	// Reject invalid dates and newlines.
	for _, badDate := range []string{"", "2026-02-30", "not-a-date", "2026-05-01\n## 2026-05-02"} {
		if err := RecordLogEntry(logPath, badDate, "entry"); err == nil {
			t.Errorf("RecordLogEntry with bad date %q succeeded, want error", badDate)
		}
	}
	for _, badText := range []string{"line1\nline2", "line1\rline2"} {
		if err := RecordLogEntry(logPath, "2026-05-20", badText); err == nil {
			t.Errorf("RecordLogEntry with newline text %q succeeded, want error", badText)
		}
	}

	// Seed a log with preamble prose and internal blank lines inside a date group.
	seed := "# Bundle Log\n\nThis log tracks changes to the bundle.\n\n## 2026-05-28\n* Latest change.\n\n  Additional detail paragraph.\n\n## 2026-05-20\n* Initial import.\n"
	if err := os.WriteFile(logPath, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	// Insert a backdated entry between 2026-05-28 and 2026-05-20.
	if err := RecordLogEntry(logPath, "2026-05-25", "**Backfill**: Added orders."); err != nil {
		t.Fatalf("RecordLogEntry backdate: %v", err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, "This log tracks changes to the bundle.") {
		t.Errorf("preamble prose was lost:\n%s", got)
	}
	if !strings.Contains(got, "* Latest change.\n\n  Additional detail paragraph.") {
		t.Errorf("blank line inside date group was lost:\n%s", got)
	}
	entries := ParseLog(got)
	wantDates := []string{"2026-05-28", "2026-05-25", "2026-05-20"}
	if len(entries) != len(wantDates) {
		t.Fatalf("got %d entries (%+v), want %d", len(entries), entries, len(wantDates))
	}
	for i, want := range wantDates {
		if entries[i].Date != want {
			t.Errorf("entry[%d].Date = %q, want %q\nfull log:\n%s", i, entries[i].Date, want, got)
		}
	}
}

func TestIndexEscapingAndFencedCodeBlocks(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"a(1).md": &fstest.MapFile{Data: []byte("---\ntype: Table\ntitle: \"Orders [v2]\\nDraft\"\ndescription: \"Line one\\nLine two\"\n---\n")},
	})
	if err != nil {
		t.Fatalf("OpenFS: %v", err)
	}
	formatted := FormatIndex(b, "")
	sections := ParseIndex(formatted)
	if len(sections) != 1 || len(sections[0].Entries) != 1 {
		t.Fatalf("ParseIndex(FormatIndex) = %+v\nformatted:\n%s", sections, formatted)
	}
	e := sections[0].Entries[0]
	if e.Title != "Orders [v2] Draft" {
		t.Errorf("Title = %q, want %q", e.Title, "Orders [v2] Draft")
	}
	if e.Target != "a(1).md" {
		t.Errorf("Target = %q, want %q", e.Target, "a(1).md")
	}
	if e.Description != "Line one Line two" {
		t.Errorf("Description = %q, want %q", e.Description, "Line one Line two")
	}

	// Fenced code blocks (backticks of length 4 and tildes) must be ignored by ParseIndex.
	doc := strings.Join([]string{
		"# Concepts",
		"",
		"* [Real](real.md) - real entry",
		"",
		"````markdown",
		"# Fake Heading",
		"```",
		"* [Fake1](fake1.md) - inside 4-backtick fence",
		"````",
		"",
		"~~~",
		"# Fake Tilde Heading",
		"* [Fake2](fake2.md) - inside tilde fence",
		"~~~",
		"",
		"* [After](after.md) - after fences",
	}, "\n")
	parsed := ParseIndex(doc)
	if len(parsed) != 1 {
		t.Fatalf("got %d sections, want 1: %+v", len(parsed), parsed)
	}
	if len(parsed[0].Entries) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(parsed[0].Entries), parsed[0].Entries)
	}
	if parsed[0].Entries[0].Target != "real.md" || parsed[0].Entries[1].Target != "after.md" {
		t.Errorf("unexpected entries: %+v", parsed[0].Entries)
	}
}
