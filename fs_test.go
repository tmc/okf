package okf

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"
)

func TestOpenFSReadsMapFS(t *testing.T) {
	fsys := fstest.MapFS{
		"index.md":         {Data: []byte("---\nokf_version: \"0.1\"\n---\n\n# Concepts\n")},
		"tables/orders.md": {Data: []byte("---\ntype: BigQuery Table\ntitle: Orders\n---\nbody\n")},
		"tables/index.md":  {Data: []byte("# Concepts\n")},
		"viz.html":         {Data: []byte("<html></html>")},
		".git/config":      {Data: []byte("ignored")},
	}
	b, err := OpenFS(fsys)
	if err != nil {
		t.Fatalf("OpenFS: %v", err)
	}
	if b.Root != "" {
		t.Errorf("OpenFS bundle Root = %q, want empty (read-only)", b.Root)
	}
	if b.Version != "0.1" {
		t.Errorf("Version = %q, want 0.1", b.Version)
	}
	c, ok := b.Concepts["tables/orders"]
	if !ok {
		t.Fatalf("concept tables/orders not found; got %v", b.IDs())
	}
	if c.Type() != "BigQuery Table" || c.Title() != "Orders" {
		t.Errorf("type/title = %q / %q", c.Type(), c.Title())
	}
	if _, ok := b.Reserved["index.md"]; !ok {
		t.Error("root index.md not recorded as reserved")
	}
	// Assets are recorded; the .git tree is excluded.
	if len(b.Assets) != 1 || b.Assets[0] != "viz.html" {
		t.Errorf("Assets = %v, want [viz.html]", b.Assets)
	}
	if !Conformant(Lint(b)) {
		t.Errorf("MapFS bundle not conformant:\n%s", render(Lint(b)))
	}
}

// TestOpenFSMatchesOpen proves the fs.FS read path and the OS read path produce
// identical bundles for the same golden corpus: same IDs, types, bodies, assets.
func TestOpenFSMatchesOpen(t *testing.T) {
	for _, name := range []string{"crypto_bitcoin", "ga4", "stackoverflow"} {
		t.Run(name, func(t *testing.T) {
			dir := "testdata/bundles/" + name
			osB, err := Open(dir)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			fsB, err := OpenFS(os.DirFS(dir))
			if err != nil {
				t.Fatalf("OpenFS: %v", err)
			}
			if osB.Version != fsB.Version {
				t.Errorf("Version: os=%q fs=%q", osB.Version, fsB.Version)
			}
			osIDs, fsIDs := osB.IDs(), fsB.IDs()
			if len(osIDs) != len(fsIDs) {
				t.Fatalf("concept count: os=%d fs=%d", len(osIDs), len(fsIDs))
			}
			for i, id := range osIDs {
				if fsIDs[i] != id {
					t.Fatalf("id[%d]: os=%q fs=%q", i, id, fsIDs[i])
				}
				oc, fc := osB.Concepts[id], fsB.Concepts[id]
				if oc.Type() != fc.Type() || oc.Body != fc.Body {
					t.Errorf("%s: concept differs between Open and OpenFS", id)
				}
			}
			if len(osB.Assets) != len(fsB.Assets) {
				t.Errorf("asset count: os=%d fs=%d", len(osB.Assets), len(fsB.Assets))
			}
		})
	}
}

func TestOpenFSBundleIsReadOnly(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"tables/orders.md": {Data: []byte("---\ntype: T\n---\nbody\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Concepts["tables/orders"].SetField("title", "New"); err != nil {
		t.Fatal(err)
	}
	if err := b.WriteConcept("tables/orders"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("WriteConcept on read-only bundle = %v, want ErrReadOnly", err)
	}
	if err := WriteIndexFile(b, ""); !errors.Is(err, ErrReadOnly) {
		t.Errorf("WriteIndexFile on read-only bundle = %v, want ErrReadOnly", err)
	}
}

func TestOpenFSSubTree(t *testing.T) {
	fsys := fstest.MapFS{
		"bundle/tables/orders.md": {Data: []byte("---\ntype: T\n---\nbody\n")},
	}
	sub, err := fs.Sub(fsys, "bundle")
	if err != nil {
		t.Fatal(err)
	}
	b, err := OpenFS(sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Concepts["tables/orders"]; !ok {
		t.Errorf("fs.Sub bundle missing tables/orders; got %v", b.IDs())
	}
}

func TestConceptWriteTo(t *testing.T) {
	c := &Concept{ID: "tables/orders", Body: "\n# Schema\n"}
	if err := c.SetField("type", "BigQuery Table"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	n, err := c.WriteTo(&buf)
	if err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if int(n) != buf.Len() {
		t.Errorf("WriteTo reported n=%d, buffer has %d bytes", n, buf.Len())
	}
	out := buf.String()
	if want := "---\ntype: BigQuery Table\n---\n\n# Schema\n"; out != want {
		t.Errorf("WriteTo =\n%q\nwant\n%q", out, want)
	}
	// WriteTo and the internal render() must agree on the bytes.
	rendered, err := c.render()
	if err != nil {
		t.Fatal(err)
	}
	if out != rendered {
		t.Errorf("WriteTo output differs from render():\n%q\n%q", out, rendered)
	}
}
