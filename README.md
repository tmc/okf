# okf

[![Go Reference](https://pkg.go.dev/badge/github.com/tmc/okf.svg)](https://pkg.go.dev/github.com/tmc/okf)

Package `okf` implements the [Open Knowledge Format (OKF)](https://github.com/GoogleCloudPlatform/knowledge-catalog/tree/main/okf)
v0.1 — an open format for representing knowledge as a directory of markdown
files with YAML frontmatter.

It reads, validates, and writes OKF bundles, with **round-trip fidelity** as its
defining property: importing a bundle, editing one field, and writing it back
leaves every other frontmatter key, its order, and its comments byte-for-byte
unchanged — the diffability OKF is built for.

The only non-standard-library dependency is `gopkg.in/yaml.v3`.

## Library

```go
bundle, err := okf.Open("path/to/bundle")
if err != nil {
	log.Fatal(err)
}

// Conformance check (§9): hard errors fail, soft guidance warns.
for _, issue := range okf.Lint(bundle) {
	fmt.Println(issue)
}

// Navigate by stable ConceptID.
c := bundle.Concepts["tables/orders"]
fmt.Println(c.Type(), c.DisplayTitle())

// Resolved §5 graph edges out of a concept (citations and images excluded).
edges := bundle.Links("tables/orders")

// Edit a field losslessly and write back atomically.
c.SetField("title", "Customer Orders")
bundle.WriteConcept("tables/orders")
```

Key types and functions:

- [`Open`](https://pkg.go.dev/github.com/tmc/okf#Open) — read a bundle directory from disk (writable).
- [`OpenFS`](https://pkg.go.dev/github.com/tmc/okf#OpenFS) — read a bundle from any `fs.FS` (`embed.FS`, a zip, `testing/fstest`) for read-only linting and query.
- [`Bundle`](https://pkg.go.dev/github.com/tmc/okf#Bundle) — concepts keyed by `ConceptID`, plus reserved files and assets.
- [`Concept`](https://pkg.go.dev/github.com/tmc/okf#Concept) — one markdown document; frontmatter held as a `yaml.Node` for fidelity, with typed accessors (`Type`, `Title`, `Description`, `Resource`, `Tags`, `Timestamp`) and `io.WriterTo`.
- [`Lint`](https://pkg.go.dev/github.com/tmc/okf#Lint) — the §9 conformance rules; `Conformant` reports pass/fail.
- [`Bundle.Resolve`](https://pkg.go.dev/github.com/tmc/okf#Bundle.Resolve) / [`Bundle.Links`](https://pkg.go.dev/github.com/tmc/okf#Bundle.Links) — §5 link resolution.
- [`ParseIndex`](https://pkg.go.dev/github.com/tmc/okf#ParseIndex) / [`FormatIndex`](https://pkg.go.dev/github.com/tmc/okf#FormatIndex) — `index.md` (§6).
- [`ParseLog`](https://pkg.go.dev/github.com/tmc/okf#ParseLog) / [`RecordLogEntry`](https://pkg.go.dev/github.com/tmc/okf#RecordLogEntry) — `log.md`, newest-first (§7).

## Command

```
go install github.com/tmc/okf/cmd/okf@latest

okf lint  [dir]   # check §9 conformance; non-zero exit on failure (CI-friendly)
okf index [dir]   # print the generated root index.md (§6)
okf view  [dir]   # list concepts by ID with their type and title
```

## Conformance

A bundle is conformant with OKF v0.1 (§9) when:

1. Every non-reserved `.md` file has a parseable YAML frontmatter block.
2. Every such block has a non-empty `type` field.
3. Present `index.md` / `log.md` follow §6 / §7 structure.

Everything else is soft guidance: missing optional fields, unknown `type`
values, unknown keys, broken cross-links, and missing `index.md` never reject a
bundle. `Lint` encodes this asymmetry — hard rules are `SeverityError`,
everything else is `SeverityWarning`.
