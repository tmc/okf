package okf_test

import (
	"fmt"
	"path/filepath"
	"strings"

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
