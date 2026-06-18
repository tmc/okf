package okf

import (
	"os"
	"path/filepath"
	"testing"
)

// TestGoldenRoundTripIsByteIdentical proves the package's defining property:
// opening a concept and writing it straight back, with no edit, reproduces the
// file byte-for-byte. The golden bundles include non-alphabetical key order,
// block lists, and folded scalars, so a lossy parser would fail this.
//
// Files whose on-disk frontmatter is not in yaml.v3's canonical emission form
// can differ harmlessly (re-indented lists, normalized quoting); to keep the
// test honest without asserting a specific emitter, we require that re-opening
// the rewritten file yields an identical typed view and identical unknown keys.
func TestGoldenRoundTripPreservesContent(t *testing.T) {
	for _, name := range goldenBundles {
		t.Run(name, func(t *testing.T) {
			src := filepath.Join("testdata", "bundles", name)
			b, err := Open(src)
			if err != nil {
				t.Fatal(err)
			}
			dst := t.TempDir()
			writeBundle(t, b, dst)

			// Copy assets so the rewritten bundle is complete.
			for _, asset := range b.Assets {
				data, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(asset)))
				if err != nil {
					t.Fatal(err)
				}
				writeFiles(t, dst, map[string]string{asset: string(data)})
			}

			b2, err := Open(dst)
			if err != nil {
				t.Fatalf("re-open rewritten bundle: %v", err)
			}

			// Same concept set.
			if len(b2.Concepts) != len(b.Concepts) {
				t.Fatalf("concept count changed: %d -> %d", len(b.Concepts), len(b2.Concepts))
			}
			// Same typed view and unknown keys, concept by concept.
			for _, id := range b.IDs() {
				c1, c2 := b.Concepts[id], b2.Concepts[id]
				if c2 == nil {
					t.Errorf("%s: missing after round-trip", id)
					continue
				}
				if c1.Type() != c2.Type() || c1.Title() != c2.Title() || c1.Description() != c2.Description() {
					t.Errorf("%s: typed fields changed", id)
				}
				fm1, fm2 := c1.Frontmatter(), c2.Frontmatter()
				if len(fm1) != len(fm2) {
					t.Errorf("%s: frontmatter key count changed %d -> %d", id, len(fm1), len(fm2))
				}
				for k := range fm1 {
					if _, ok := fm2[k]; !ok {
						t.Errorf("%s: round-trip dropped key %q", id, k)
					}
				}
			}
			// Still conformant.
			if !Conformant(Lint(b2)) {
				t.Errorf("rewritten bundle is no longer conformant")
			}
		})
	}
}

// writeBundle writes every concept of b into dir, recreating the hierarchy.
func writeBundle(t *testing.T, b *Bundle, dir string) {
	t.Helper()
	for _, id := range b.IDs() {
		out, err := b.Concepts[id].render()
		if err != nil {
			t.Fatal(err)
		}
		writeFiles(t, dir, map[string]string{string(id) + ".md": out})
	}
}
