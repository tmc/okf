// Package okf implements the Open Knowledge Format (OKF) v0.1: an open format
// for representing knowledge as a directory of markdown files with YAML
// frontmatter.
//
// OKF is the spec Google Cloud published at
// https://github.com/GoogleCloudPlatform/knowledge-catalog/tree/main/okf
// (SPEC.md). A vendored copy lives in this package's testdata at
// testdata/SPEC.md. References below of the form "§N" cite sections of that
// document.
//
// The package owns OKF's structural vocabulary and nothing else — no CLI, no
// network, no I/O policy beyond reading and writing bundles. It is the single
// place a future OKF version bump is absorbed.
//
// The core notions are:
//
//   - A [Bundle] is a directory of concepts (§2, §3), opened from disk with
//     [Open] or from any fs.FS (embed.FS, a zip, testing/fstest) with [OpenFS].
//   - A [Concept] is one markdown document; its identity is a [ConceptID], the
//     bundle-relative path with ".md" removed (§2). It implements
//     [io.WriterTo].
//   - [Lint] checks a bundle against the §9 conformance rules.
//   - [Bundle.Resolve] maps a markdown link target to a ConceptID (§5).
//   - [ParseIndex]/[FormatIndex] handle index.md (§6); [ParseLog]/[RecordLogEntry]
//     handle log.md (§7).
//   - [Concept.SetField]/[Concept.DeleteField] mutate frontmatter through a
//     yaml.Node so key order, comments, and unknown keys survive a round-trip
//     (§1, §4.1).
//
// Frontmatter round-trip fidelity is the package's defining property: a concept
// holds its frontmatter as the yaml.v3 AST, so importing, editing one field, and
// writing back leaves every other key, its order, and its comments byte-for-byte
// unchanged — the diffability OKF is built for (§1).
//
// Supported version: OKF v0.1. The only non-standard-library dependency is
// gopkg.in/yaml.v3.
package okf

// Version is the OKF specification version this package implements.
const Version = "0.1"
