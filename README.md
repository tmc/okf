# okf

[![Go Reference](https://pkg.go.dev/badge/github.com/tmc/okf.svg)](https://pkg.go.dev/github.com/tmc/okf)

Package `okf` reads, checks, and writes
[Open Knowledge Format](https://github.com/open-knowledge-format/open-knowledge-format)
(OKF) v0.3 bundles: directories of Markdown files with YAML frontmatter.

Editing a file keeps what the editor does not know. A concept keeps its
frontmatter text, and writing it copies every top-level key that was not
edited, so extension keys at any level, key order, and comments are unchanged
(§4.1).

The only dependency outside the standard library is `go.yaml.in/yaml/v3`.

## Library

```go
b, err := okf.Open("path/to/bundle")
if err != nil {
	log.Fatal(err)
}
for _, issue := range okf.Lint(b) {
	fmt.Println(issue)
}

c := b.Concepts["metrics/revenue"]
fmt.Println(c.Type(), c.Trust(), c.Stale(time.Now()))

// Follow superseded_by to the current concept.
if id, ok := b.Current("metrics/gross-margin-legacy"); ok {
	fmt.Println("current:", id)
}

// Record a review; earlier sign-offs stay as history.
if err := c.AddVerification("human:ahormati", time.Now()); err != nil {
	log.Fatal(err)
}
if err := b.WriteConcept("metrics/revenue"); err != nil {
	log.Fatal(err)
}
```

## Command

```
go install github.com/tmc/okf/cmd/okf@latest

okf -version               # print the OKF specification version and exit
okf lint [-strict] [dir]   # exit 1 if not conformant; -strict also fails on warnings
okf index [dir]            # print the generated root index.md
okf view [dir]             # list concepts by ID, type, and title
```

## Conformance

`Lint` reports a §11.1 violation as an error:

- frontmatter that does not parse as a YAML mapping;
- frontmatter in an `index.md` below the root, or in a `log.md`;
- a `log.md` date heading that is not `YYYY-MM-DD`.

Everything a consumer must accept (§11.2) is a warning: a `.md` file without
`type` (not a concept), null or empty values, one item where a list is
expected, a family entry without its required key, an unknown `status`, a
malformed timestamp or actor, and a broken link. Use `okf lint -strict` to fail
CI on warnings.

## Versions

Writers declare `okf_version: "0.3"`. Readers accept 0.1, 0.2, 0.3, and no
version. For 0.2 or earlier, or no version, a path field that does not resolve
from its file is tried from the bundle root (§12.1). See CHANGELOG.md.
