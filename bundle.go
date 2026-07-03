package okf

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrReadOnly is returned by a [Bundle]'s write methods when the bundle was
// opened from a read-only source with [OpenFS] (an fs.FS has no write half, and
// no OS root to write back to). Bundles opened with [Open] are writable.
var ErrReadOnly = errors.New("okf: bundle is read-only")

// reservedFiles are the OKF §3.1 filenames that carry directory structure rather
// than concept content.
var reservedFiles = map[string]bool{
	"index.md": true,
	"log.md":   true,
}

// excludedDir reports whether a directory below the bundle root is tooling noise
// rather than concept content: dot-directories (.git, .github, .obsidian, …) and
// .templates. The bundle root itself is never excluded.
func excludedDir(name string) bool {
	return strings.HasPrefix(name, ".") || name == ".templates"
}

// A Bundle is an opened OKF knowledge bundle: a directory of concepts (§2, §3).
//
// Concepts are keyed by [ConceptID]; reserved files (index.md, log.md) are
// recorded separately and excluded from the concept set, and non-markdown files
// are recorded as assets for round-trip preservation. The zero Bundle is not
// usable; obtain one from [Open].
type Bundle struct {
	// Root is the OS filesystem path to the bundle root. It is empty for a
	// read-only bundle opened with [OpenFS], whose write methods return
	// [ErrReadOnly].
	Root string

	// Version is the okf_version declared in the root index.md (§11), or "" when
	// undeclared.
	Version string

	// Concepts holds the bundle's concepts keyed by ConceptID.
	Concepts map[ConceptID]*Concept

	// Reserved holds the bundle's index.md and log.md files, keyed by their
	// bundle-relative path (forward slash).
	Reserved map[string]*ReservedFile

	// Assets holds non-markdown, non-reserved files, bundle-relative
	// (forward slash), in sorted order. Their bytes are preserved across a
	// round-trip; they are not concepts and never enter the graph.
	Assets []string
}

// A ReservedFile is a parsed index.md or log.md (§3.1). Index and log structure
// is interpreted by [ParseIndex] and [ParseLog]; this records the raw file plus
// whether it is the bundle-root index, which alone may carry frontmatter (§6,
// §11).
type ReservedFile struct {
	Name string // "index.md" or "log.md"
	Path string // bundle-relative path, forward slash
	Root bool   // whether this is the bundle-root file
	Body string // body after any frontmatter

	// frontmatter is the parsed frontmatter mapping node, or nil. It is
	// unexported to keep the yaml.v3 AST out of the public API (as with
	// [Concept]); read it through [ReservedFile.OKFVersion].
	frontmatter *yaml.Node

	// hasFence reports whether a --- frontmatter fence was present, regardless of
	// whether its contents parsed as a mapping. A non-mapping or malformed block
	// leaves frontmatter nil but is still illegal frontmatter for a non-root
	// index (§6) and any log (§7), so [Lint] keys on this, not on frontmatter.
	hasFence bool
}

// OKFVersion returns the okf_version declared in a root index.md's frontmatter
// (§11), or "" when undeclared or not the root index.
func (rf *ReservedFile) OKFVersion() string {
	return scalarField(rf.frontmatter, fieldOKFVersion)
}

// frontmatterKeys returns the frontmatter mapping's keys in document order, or
// nil when there is no parsed mapping. It lets [Lint] check the root index's
// §11 single-key rule without exposing the yaml.Node.
func (rf *ReservedFile) frontmatterKeys() []string {
	if rf.frontmatter == nil {
		return nil
	}
	keys := make([]string, 0, len(rf.frontmatter.Content)/2)
	for i := 0; i+1 < len(rf.frontmatter.Content); i += 2 {
		keys = append(keys, rf.frontmatter.Content[i].Value)
	}
	return keys
}

// Open reads the bundle rooted at dir. It computes each concept's ConceptID,
// parses its frontmatter into a yaml.Node AST (for lossless writing), records
// reserved files, and records non-markdown assets.
//
// Open is permissive (§9): a concept whose frontmatter is malformed YAML is
// still included as a generic concept with its raw body preserved, not dropped.
// Hard conformance failure is the job of [Lint], not Open. An I/O error walking
// the tree is returned.
func Open(dir string) (*Bundle, error) {
	b := newBundle(dir)

	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && excludedDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel := b.rel(p)
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		return b.ingestFile(rel, d.Name(), p, data)
	})
	if err != nil {
		return nil, err
	}

	slices.Sort(b.Assets)
	return b, nil
}

// OpenFS reads the bundle rooted at the root of fsys, an arbitrary filesystem
// such as an embed.FS, a zip via archive/zip, or a testing/fstest.MapFS. It is
// the storage-agnostic counterpart of [Open]: it reads, parses, and records the
// bundle identically, but the returned bundle is read-only — its Root is empty
// and its write methods return [ErrReadOnly], because an fs.FS has no write half.
//
// Like Open, OpenFS is permissive (§9); conformance is [Lint]'s job. To open a
// subtree of an fs.FS as a bundle, wrap it with [io/fs.Sub] first.
func OpenFS(fsys fs.FS) (*Bundle, error) {
	b := newBundle("") // no OS root: read-only

	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != "." && excludedDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		data, rerr := fs.ReadFile(fsys, p)
		if rerr != nil {
			return rerr
		}
		// fs.WalkDir already yields forward-slash paths rooted at ".".
		return b.ingestFile(p, d.Name(), p, data)
	})
	if err != nil {
		return nil, err
	}

	slices.Sort(b.Assets)
	return b, nil
}

// newBundle returns an empty bundle rooted at the given OS path ("" for a
// read-only fs.FS bundle).
func newBundle(root string) *Bundle {
	return &Bundle{
		Root:     root,
		Concepts: make(map[ConceptID]*Concept),
		Reserved: make(map[string]*ReservedFile),
	}
}

// ingestFile classifies one already-read file by its bundle-relative path rel
// (forward slash) and base name, recording it as a concept, a reserved file, or
// an asset. sourcePath is the origin recorded on a concept for diagnostics (an
// OS path from [Open], the fs path from [OpenFS]); it is not used for I/O.
func (b *Bundle) ingestFile(rel, name, sourcePath string, data []byte) error {
	if !strings.HasSuffix(name, ".md") {
		if !reservedFiles[name] {
			b.Assets = append(b.Assets, rel)
		}
		return nil
	}
	if reservedFiles[name] {
		rf := parseReservedFile(data, rel, name, path.Dir(rel) == ".")
		b.Reserved[rel] = rf
		if rf.Root && name == "index.md" {
			b.Version = rf.OKFVersion()
		}
		return nil
	}
	id := conceptID(rel)
	b.Concepts[id] = parseConceptTolerant(data, id, sourcePath)
	return nil
}

// IDs returns the bundle's ConceptIDs in deterministic, lexical order.
func (b *Bundle) IDs() []ConceptID {
	ids := make([]ConceptID, 0, len(b.Concepts))
	for id := range b.Concepts {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// rel returns p relative to the bundle root, forward-slash separated.
func (b *Bundle) rel(p string) string {
	r, err := filepath.Rel(b.Root, p)
	if err != nil {
		r = filepath.Base(p)
	}
	return filepath.ToSlash(r)
}

// path returns the OS filesystem path of a concept's file within the bundle.
func (b *Bundle) path(id ConceptID) string {
	return filepath.Join(b.Root, filepath.FromSlash(string(id))+".md")
}

// WriteConcept writes a concept in the bundle back to disk atomically,
// preserving its frontmatter AST and body. The concept must be in b.Concepts.
// It returns [ErrReadOnly] (wrapped in an *[os.PathError] whose Path is the
// logical ConceptID, there being no OS path) if the bundle was opened with
// [OpenFS].
func (b *Bundle) WriteConcept(id ConceptID) error {
	if b.Root == "" {
		return &os.PathError{Op: "okf write", Path: string(id), Err: ErrReadOnly}
	}
	c := b.Concepts[id]
	if c == nil {
		return &os.PathError{Op: "okf write", Path: b.path(id), Err: os.ErrNotExist}
	}
	return WriteConcept(b.path(id), c)
}

// parseConceptTolerant builds a concept from already-read file bytes, never
// failing on a malformed frontmatter block: such a file is kept as a generic
// concept with no node and its raw body preserved (§9). sourcePath is recorded
// for diagnostics only.
func parseConceptTolerant(data []byte, id ConceptID, sourcePath string) *Concept {
	c, err := parseConcept(id, string(data), sourcePath)
	if err != nil {
		// Present but invalid YAML: keep as a generic concept with its body
		// preserved, so even a malformed file survives a round-trip (§9). The
		// node stays nil (the YAML did not parse) but hadFrontmatter is true, so
		// [Lint] reports the accurate rule.
		_, body, _ := SplitFrontmatter(string(data))
		return &Concept{ID: id, SourcePath: sourcePath, hadFrontmatter: true, Body: body}
	}
	return c
}

// parseReservedFile builds an index.md or log.md from already-read bytes.
// Frontmatter is parsed when present (its legality is [Lint]'s concern).
func parseReservedFile(data []byte, rel, name string, root bool) *ReservedFile {
	rf := &ReservedFile{Name: name, Path: rel, Root: root}
	fm, body, ok := SplitFrontmatter(string(data))
	if ok {
		rf.hasFence = true
		if node, nerr := parseNode(fm); nerr == nil {
			rf.frontmatter = node
		}
		rf.Body = body
	} else {
		rf.Body = normalizeNewlines(string(data))
	}
	return rf
}

// scalarField returns the string value of a scalar field in a mapping node, or "".
func scalarField(node *yaml.Node, key string) string {
	n := getField(node, key)
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}
