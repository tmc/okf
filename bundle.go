package okf

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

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
	// Root is the OS filesystem path to the bundle root.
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
	b := &Bundle{
		Root:     dir,
		Concepts: make(map[ConceptID]*Concept),
		Reserved: make(map[string]*ReservedFile),
	}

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
		name := d.Name()
		if !strings.HasSuffix(name, ".md") {
			if !reservedFiles[name] {
				b.Assets = append(b.Assets, rel)
			}
			return nil
		}
		if reservedFiles[name] {
			rf, rerr := parseReservedFile(p, rel, name, filepath.Dir(p) == dir)
			if rerr != nil {
				return rerr
			}
			b.Reserved[rel] = rf
			if rf.Root && name == "index.md" {
				b.Version = rf.OKFVersion()
			}
			return nil
		}

		id := conceptID(rel)
		c, perr := parseConceptTolerant(p, id)
		if perr != nil {
			return perr
		}
		b.Concepts[id] = c
		return nil
	})
	if err != nil {
		return nil, err
	}

	slices.Sort(b.Assets)
	return b, nil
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
func (b *Bundle) WriteConcept(id ConceptID) error {
	c := b.Concepts[id]
	if c == nil {
		return &os.PathError{Op: "okf write", Path: string(id), Err: os.ErrNotExist}
	}
	return WriteConcept(b.path(id), c)
}

// parseConceptTolerant reads a concept file, never failing on a malformed
// frontmatter block: such a file is kept as a generic concept with no node and
// its raw body preserved (§9). A read error is returned.
func parseConceptTolerant(p string, id ConceptID) (*Concept, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	c, perr := parseConcept(id, string(data), p)
	if perr != nil {
		// Present but invalid YAML: keep as a generic concept with its body
		// preserved, so even a malformed file survives a round-trip (§9). The
		// node stays nil (the YAML did not parse) but hadFrontmatter is true, so
		// [Lint] reports the accurate rule.
		_, body, _ := SplitFrontmatter(string(data))
		return &Concept{ID: id, SourcePath: p, hadFrontmatter: true, Body: body}, nil
	}
	return c, nil
}

// parseReservedFile reads an index.md or log.md. Frontmatter is parsed when
// present (its legality is [Lint]'s concern, not Open's).
func parseReservedFile(p, rel, name string, root bool) (*ReservedFile, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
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
	return rf, nil
}

// scalarField returns the string value of a scalar field in a mapping node, or "".
func scalarField(node *yaml.Node, key string) string {
	n := getField(node, key)
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}
