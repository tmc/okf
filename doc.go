// Package okf reads, checks, and writes Open Knowledge Format (OKF) v0.3
// bundles: directories of Markdown files with YAML frontmatter.
//
// The specification is at
// https://github.com/open-knowledge-format/open-knowledge-format (SPEC.md).
// A copy is in testdata/SPEC.md. References of the form "§N" cite its
// sections.
//
// The core notions are:
//
//   - A [Bundle] is a directory tree of concepts (§2, §3), opened from disk
//     with [Open] or from any [io/fs.FS] with [OpenFS]. Files are classified
//     by the §3.2 rules: a .md file without a type is not a concept.
//   - A [Concept] is one Markdown document, identified by a [ConceptID], its
//     bundle-relative path without ".md" (§2), and parsed standalone with
//     [ParseConcept].
//   - [Lint] checks a bundle. Only §11.1 violations are errors; the cases a
//     consumer must accept (§11.2) are warnings.
//   - [Bundle.Resolve] and [Bundle.ResolvePath] apply the §6 link and path
//     rules; [Bundle.Links] and [Bundle.Edges] return the bundle graph (§6.4).
//   - [Concept.Trust] computes the trust tier from current verification events
//     only (§5.3); [Concept.Stale] and [Bundle.Current] apply the lifecycle
//     fields (§5.4, §5.5).
//   - [ParseIndex]/[FormatIndex]/[WriteIndexFile] handle index.md (§8), and
//     [ParseLog]/[RecordLogEntry] handle log.md (§9).
//
// A producer that edits a file must keep the keys it does not know (§4.1).
// A Concept keeps its frontmatter's original text, and writing it copies every
// top-level key that was not edited, so unknown keys at any level, key order,
// comments, and quoting are unchanged.
//
// Writers declare okf_version "0.3". Readers accept 0.1, 0.2, 0.3, and no
// version. For 0.2 or earlier, or no version, a path field that does not
// resolve from its file is tried from the bundle root (§12.1), and links under a
// v0.1 "Citations" heading are not graph edges. An unknown version is read
// with the v0.3 rules (§12).
package okf

// Version is the OKF specification version this package writes.
const Version = "0.3"
