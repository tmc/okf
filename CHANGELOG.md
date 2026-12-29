# Changes

## v0.3.1

- Treat a nil bundle as empty in Current, Attestable, Links, Edges, and
  ResolvePath. Relative paths still resolve from the referring concept.
- Keep lint results independent of changes to the exported Versions slice.
- Use LF checkouts on Windows and test atomic file permissions under the
  host filesystem and umask.

The OKF specification version remains 0.3.

## v0.3.0

The package now implements OKF v0.3 (SPEC.md at
open-knowledge-format/open-knowledge-format commit 527e81a). Version is "0.3".

Hardening, CLI, and CI improvements:

- Core & parser hardening: fix top-level flow-style/duplicate-key frontmatter
  edits, preserve safe quoting in `SetField`, strip UTF-8 BOM, enforce bundle
  path containment in `WriteConcept`/`WriteIndexFile`, defer non-`.md` asset
  reads in `Open`/`OpenFS`, preserve file modes and `Sync()` in atomic writes,
  harden Markdown fence/inline-code/index/log parsing, centralize spec-version
  policy, and add native Go fuzz and benchmark suites.
- `cmd/okf`: add `-version`, scope `-strict` to `lint` only, reject unexpected
  extra positional arguments with exit code 2, and extract `run` for fast
  in-process CLI testing.
- CI & toolchain: add cross-platform GitHub Actions workflow (`gofmt`,
  `go vet`, `go test -race`, fuzzing, `govulncheck`), lower `go.mod` to
  `go 1.24`, migrate YAML dependency from `gopkg.in/yaml.v3` to
  `go.yaml.in/yaml/v3`, and add `testdata/sync.sh` for refreshing pinned
  upstream testdata.
- Docs & examples: check all returned errors in `README.md` and
  `example_test.go`, and add runnable examples for `Bundle.Resolve`,
  `Bundle.Links`, `ParseIndex`, `FormatIndex`, `ParseLog`, `RecordLogEntry`,
  and `Concept.DeleteField`.

Behavior changes:

- A .md file without frontmatter or without type is not a concept (§3.2). It
  is in Bundle.Skipped, not Bundle.Concepts, and Lint warns instead of
  reporting an error. Frontmatter that does not parse as a YAML mapping is
  still an error (§11.1).
- Files whose names start with "." are not part of the bundle, and Open does
  not follow a symbolic link out of the bundle root (§3.2).
- The bundle-root index.md may carry any frontmatter keys: okf_version, title,
  description, license, and extension keys (§8.1). WriteIndexFile keeps the
  existing root frontmatter instead of replacing it.
- Resolve is case-sensitive, percent-decodes targets, reports false for
  targets outside the bundle root, and reports false for targets that are not
  .md concept files (§6, §6.1). A link that differs only in case from a
  concept, or from a .md file that is not a concept, is a broken link with a
  link-case warning.
- A log.md date heading must be a calendar date: "## 2026-13-99" is a
  log-date error (§9).
- Links under a "Citations" heading are graph edges in a v0.3 bundle; they are
  excluded only in bundles that declare 0.2 or earlier, or no version.
- Writing a concept no longer re-serializes keys that were not edited, so an
  unedited concept is written back byte-for-byte.

Additions:

- Trust (§5.2, §5.3, §7): Actor, Tier, Verification, Concept.Generated,
  Concept.Verifications, Concept.Trust, Concept.SetGenerated,
  Concept.AddVerification, ParseTimestamp.
- Lifecycle (§5.4, §5.5): Concept.Status, Concept.SupersededBy, Concept.Stale,
  Bundle.Current.
- Paths and graph (§6.2, §6.4): Bundle.ResolvePath, with the §12.1 fallback,
  and Bundle.Edges. Reference-style links are links.
- Bundle metadata (§8.1): Bundle.Index and ReservedFile.Title, Description,
  and License.
- Attested computations (§10): Bundle.Attestable.
- Lint warnings for the §11.2 lenient cases, and okf lint -strict.

## OKF v0.1

Initial release.
