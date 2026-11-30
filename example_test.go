package okf_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing/fstest"
	"time"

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
		"index.md":         {Data: []byte("---\nokf_version: \"0.3\"\n---\n")},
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
	c, err := okf.ParseConcept("tables/orders", strings.NewReader(`---
type: BigQuery Table
title: Orders
custom: kept
---

Body.
`))
	if err != nil {
		panic(err)
	}
	// Editing one field preserves every other key, its order, and comments.
	if err := c.SetField("title", "Customer Orders"); err != nil {
		panic(err)
	}
	fmt.Println(c.Title())
	fmt.Println(c.Frontmatter()["custom"])
	// Output:
	// Customer Orders
	// kept
}

func ExampleConcept_DeleteField() {
	c, err := okf.ParseConcept("tables/orders", strings.NewReader(`---
type: BigQuery Table
title: Orders
description: Legacy description
---
`))
	if err != nil {
		panic(err)
	}
	removed := c.DeleteField("description")
	fmt.Println(removed, c.Description() == "", c.Title())
	// Output:
	// true true Orders
}

// A Concept implements io.WriterTo, so it can be streamed to any writer.
func ExampleConcept_WriteTo() {
	c, err := okf.ParseConcept("tables/orders", strings.NewReader(`---
type: BigQuery Table
title: Orders
---
Body.
`))
	if err != nil {
		panic(err)
	}
	if _, err := c.WriteTo(os.Stdout); err != nil {
		panic(err)
	}
	// Output:
	// ---
	// type: BigQuery Table
	// title: Orders
	// ---
	// Body.
}

// A verification counts toward the trust tier only if it is at or after
// generated.at (§5.3). After an agent rewrites a reviewed concept, the earlier
// human sign-off is history until someone confirms the new content.
func ExampleConcept_Trust() {
	c, err := okf.ParseConcept("metrics/revenue", strings.NewReader(`---
type: Metric
generated: { by: reference_agent/gemini-2.5-pro, at: "2026-06-20T14:00:00Z" }
verified: { by: "human:ahormati", at: "2026-06-25T09:00:00Z" }
---
`))
	if err != nil {
		panic(err)
	}
	fmt.Println(c.Trust())

	if err := c.SetGenerated("reference_agent/gemini-3", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		panic(err)
	}
	fmt.Println(c.Trust())

	if err := c.AddVerification("process:finance-nightly", time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC)); err != nil {
		panic(err)
	}
	fmt.Println(c.Trust())
	// Output:
	// human-reviewed
	// unverified
	// machine-confirmed
}

// Current follows superseded_by from a deprecated concept to its replacement
// (§5.4).
func ExampleBundle_Current() {
	b, err := okf.Open(filepath.Join("testdata", "v0.3", "acme_retail"))
	if err != nil {
		panic(err)
	}
	fmt.Println(b.Concepts["metrics/gross-margin-legacy"].Status())
	fmt.Println(b.Current("metrics/gross-margin-legacy"))
	// Output:
	// deprecated
	// metrics/gross-margin true
}

func ExampleBundle_Resolve() {
	b, err := okf.OpenFS(fstest.MapFS{
		"index.md":           {Data: []byte("---\nokf_version: \"0.3\"\n---\n")},
		"metrics/revenue.md": {Data: []byte("---\ntype: Metric\n---\n")},
		"tables/orders.md":   {Data: []byte("---\ntype: Table\n---\n")},
	})
	if err != nil {
		panic(err)
	}
	id, ok := b.Resolve("metrics/revenue", "../tables/orders.md#schema")
	fmt.Println(id, ok)
	_, ext := b.Resolve("metrics/revenue", "https://example.com")
	fmt.Println(ext)
	// Output:
	// tables/orders true
	// false
}

func ExampleBundle_Links() {
	b, err := okf.OpenFS(fstest.MapFS{
		"index.md": {Data: []byte("---\nokf_version: \"0.3\"\n---\n")},
		"metrics/revenue.md": {Data: []byte(`---
type: Metric
---
Computed from [orders](../tables/orders.md) and [docs](https://example.com).
`)},
		"tables/orders.md": {Data: []byte("---\ntype: Table\n---\n")},
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(b.Links("metrics/revenue"))
	// Output:
	// [tables/orders]
}

func ExampleParseIndex() {
	sections := okf.ParseIndex(`# Concepts

* [Orders](orders.md) - Customer orders table
`)
	for _, s := range sections {
		fmt.Println(s.Heading)
		for _, e := range s.Entries {
			fmt.Printf("  %s -> %s (%s)\n", e.Title, e.Target, e.Description)
		}
	}
	// Output:
	// Concepts
	//   Orders -> orders.md (Customer orders table)
}

func ExampleFormatIndex() {
	b, err := okf.OpenFS(fstest.MapFS{
		"index.md":         {Data: []byte("---\nokf_version: \"0.3\"\n---\n")},
		"tables/orders.md": {Data: []byte("---\ntype: Table\ntitle: Orders\ndescription: Customer orders\n---\n")},
	})
	if err != nil {
		panic(err)
	}
	fmt.Print(okf.FormatIndex(b, "tables"))
	// Output:
	// # Concepts
	//
	// * [Orders](orders.md) - Customer orders
}

func ExampleParseLog() {
	entries := okf.ParseLog(`# Changelog

## 2026-07-02
* **Update**: Verified metrics/revenue.

## 2026-07-01
* **Init**: Created bundle.
`)
	for _, e := range entries {
		fmt.Printf("%s: %s\n", e.Date, e.Text)
	}
	// Output:
	// 2026-07-02: **Update**: Verified metrics/revenue.
	// 2026-07-01: **Init**: Created bundle.
}

func ExampleRecordLogEntry() {
	dir, err := os.MkdirTemp("", "okf-log-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	logPath := filepath.Join(dir, "log.md")
	if err := okf.RecordLogEntry(logPath, "2026-07-01", "**Init**: Created bundle."); err != nil {
		panic(err)
	}
	if err := okf.RecordLogEntry(logPath, "2026-07-02", "**Update**: Verified metrics/revenue."); err != nil {
		panic(err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		panic(err)
	}
	fmt.Print(string(data))
	// Output:
	// ## 2026-07-02
	// * **Update**: Verified metrics/revenue.
	//
	// ## 2026-07-01
	// * **Init**: Created bundle.
}
