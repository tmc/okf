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

	c.SetGenerated("reference_agent/gemini-3", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC))
	fmt.Println(c.Trust())

	c.AddVerification("process:finance-nightly", time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC))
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
