package okf_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing/fstest"

	"github.com/tmc/okf"
)

func ExampleOpen() {
	bundle, err := okf.Open(filepath.Join("testdata", "bundles", "crypto_bitcoin"))
	if err != nil {
		panic(err)
	}
	fmt.Println(len(bundle.Concepts) > 0)
	fmt.Println(bundle.Concepts["tables/blocks"].Type())
	// Output:
	// true
	// BigQuery Table
}

// OpenFS reads a bundle from any fs.FS — an embed.FS, a zip, or an in-memory
// filesystem — for reading and linting without touching the OS filesystem. The
// returned bundle is read-only.
func ExampleOpenFS() {
	fsys := fstest.MapFS{
		"index.md":         {Data: []byte("---\nokf_version: \"0.1\"\n---\n")},
		"tables/orders.md": {Data: []byte("---\ntype: BigQuery Table\ntitle: Orders\n---\n")},
	}
	bundle, err := okf.OpenFS(fsys)
	if err != nil {
		panic(err)
	}
	fmt.Println(bundle.Concepts["tables/orders"].DisplayTitle())
	fmt.Println("conformant:", okf.Conformant(okf.Lint(bundle)))
	// Output:
	// Orders
	// conformant: true
}

func ExampleParseConcept() {
	c, err := okf.ParseConcept("metrics/wau", strings.NewReader(`---
type: Metric
title: Weekly active users
tags: [growth, engagement]
---

# Definition

Users active in a seven-day window.
`))
	if err != nil {
		panic(err)
	}
	fmt.Println(c.Type())
	fmt.Println(c.DisplayTitle())
	fmt.Println(strings.Join(c.Tags(), ", "))
	// Output:
	// Metric
	// Weekly active users
	// growth, engagement
}

func ExampleLint() {
	bundle, err := okf.Open(filepath.Join("testdata", "bundles", "ga4"))
	if err != nil {
		panic(err)
	}
	issues := okf.Lint(bundle)
	fmt.Println("conformant:", okf.Conformant(issues))
	// Output:
	// conformant: true
}

func ExampleConcept_SetField() {
	c, _ := okf.ParseConcept("tables/orders", strings.NewReader(`---
type: BigQuery Table
title: Orders
custom: kept
---

Body.
`))
	// Editing one field preserves every other key, its order, and comments.
	c.SetField("title", "Customer Orders")
	fmt.Println(c.Title())
	fmt.Println(c.Frontmatter()["custom"])
	// Output:
	// Customer Orders
	// kept
}

// A Concept implements io.WriterTo, so it can be streamed to any writer.
func ExampleConcept_WriteTo() {
	c, _ := okf.ParseConcept("tables/orders", strings.NewReader(`---
type: BigQuery Table
title: Orders
---
Body.
`))
	c.WriteTo(os.Stdout)
	// Output:
	// ---
	// type: BigQuery Table
	// title: Orders
	// ---
	// Body.
}
