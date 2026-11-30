package okf

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkOpen(b *testing.B) {
	dir := filepath.Join("testdata", "bundles", "ga4")
	b.ReportAllocs()
	for b.Loop() {
		bundle, err := Open(dir)
		if err != nil {
			b.Fatal(err)
		}
		if len(bundle.Concepts) == 0 {
			b.Fatal("empty bundle")
		}
	}
}

func BenchmarkLint(b *testing.B) {
	dir := filepath.Join("testdata", "bundles", "ga4")
	bundle, err := Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = Lint(bundle)
	}
}

func BenchmarkRoundTrip(b *testing.B) {
	doc := "---\ntype: BigQuery Table\ntitle: Orders\ndescription: One row per order.\ntags:\n  - core\n  - commerce\n---\n\n# Orders\n\nSee [customers](customers.md).\n"
	b.ReportAllocs()
	for b.Loop() {
		c, err := ParseConcept("tables/orders", strings.NewReader(doc))
		if err != nil {
			b.Fatal(err)
		}
		if err := c.SetField("title", "Orders v2"); err != nil {
			b.Fatal(err)
		}
		var buf bytes.Buffer
		if _, err := c.WriteTo(&buf); err != nil {
			b.Fatal(err)
		}
	}
}
