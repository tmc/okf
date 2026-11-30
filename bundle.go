package okf

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ErrReadOnly is returned by a [Bundle]'s write methods when the bundle was
// opened from a read-only source with [OpenFS] (an fs.FS has no write half, and
// no OS root to write back to). Bundles opened with [Open] are writable.
var ErrReadOnly = errors.New("okf: bundle is read-only")

// reservedFiles are the §3.1 filenames: index files and log files at any level
// of the hierarchy. They are never concepts.
var reservedFiles = map[string]bool{
	"index.md": true,
	"log.md":   true,
}

// A Bundle is an opened OKF knowledge bundle: a directory tree of Markdown
// files (§2, §3).
//
// Files are classified by the §3.2 rules. A non-reserved .md file whose
// frontmatter has a non-empty type is a concept, keyed by [ConceptID] in
// Concepts. Any other non-reserved .md file is not a concept and is kept in
// Skipped. Reserved files (index.md, log.md) are kept in Reserved, other files
// are assets, and files or directories whose names start with "." are not part
// of the bundle. The zero Bundle is not usable; obtain one from [Open] or
// [OpenFS].
type Bundle struct {
	// Root is the OS filesystem path to the bundle root. It is empty for a
	// read-only bundle opened with [OpenFS], whose write methods return
	// [ErrReadOnly].
	Root string

	// Version is the okf_version declared in the root index.md (§8.1, §12), or
	// "" when undeclared.
	Version string

	// Concepts holds the bundle's concepts keyed by ConceptID.
	Concepts map[ConceptID]*Concept

	// Skipped holds the .md files that are not concepts (§3.2 rule 2): no
	// frontmatter, no type, or frontmatter that does not parse. They are keyed
	// by bundle-relative path and kept so that [Lint] can report them.
	Skipped map[string]*Concept

	// Reserved holds the bundle's index.md and log.md files, keyed by their
	// bundle-relative path (forward slash).
	Reserved map[string]*ReservedFile

	// Assets holds the bundle-relative paths (forward slash) of files that are
	// not Markdown (§3.2 rule 3), in sorted order.
	Assets []string

	// files records every bundle-relative file path, for §6.2 existence checks.
	files map[string]bool
}

// A ReservedFile is a parsed index.md or log.md (§3.1). Index and log structure
// is interpreted by [ParseIndex] and [ParseLog]. Only the bundle-root index.md
// may carry frontmatter, the bundle metadata of §8.1.
type ReservedFile struct {
	Name string // "index.md" or "log.md"
	Path string // bundle-relative path, forward slash
	Root bool   // whether this is the bundle-root file
	Body string // body after any frontmatter

	// fm is the frontmatter block, or nil when the file has no fence.
	fm *frontmatter
}

// node returns the frontmatter mapping, or nil.
func (rf *ReservedFile) node() *yaml.Node {
	if rf == nil || rf.fm == nil {
		return nil
	}
	return rf.fm.node
}

// OKFVersion returns the okf_version declared in the file's frontmatter
// (§8.1), or "".
func (rf *ReservedFile) OKFVersion() string {
	return scalarValue(getField(rf.node(), fieldOKFVersion))
}

// Title returns the bundle title declared in the file's frontmatter (§8.1), or
// "".
func (rf *ReservedFile) Title() string { return scalarValue(getField(rf.node(), fieldTitle)) }

// Description returns the bundle description declared in the file's
// frontmatter (§8.1), or "".
func (rf *ReservedFile) Description() string {
	return scalarValue(getField(rf.node(), fieldDescription))
}

// License returns the bundle license declared in the file's frontmatter
// (§8.1): an SPDX expression or a path to a license file in the bundle. It is
// "" when undeclared.
func (rf *ReservedFile) License() string { return scalarValue(getField(rf.node(), fieldLicense)) }

// Index returns the bundle-root index.md, or nil when the bundle has none.
func (b *Bundle) Index() *ReservedFile {
	if b == nil {
		return nil
	}
	return b.Reserved["index.md"]
}

// Open reads the bundle rooted at dir.
//
// Open is permissive (§11.2): a file whose frontmatter is malformed is kept in
// Skipped with its text intact, not dropped, and conformance is the job of
// [Lint]. A symbolic link that leads out of the bundle root is not followed
// (§3.2 rule 5), and a symbolic link to a directory is not descended into. An
// I/O error walking the tree is returned.
func Open(dir string) (*Bundle, error) {
	realRoot, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	b := newBundle(dir)
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if skip, skipErr := shouldSkipEntry(p == dir, d, func() bool { return !insideRoot(realRoot, p) }); skip {
			return skipErr
		}
		rel, err := b.rel(p)
		if err != nil {
			return err
		}
		return b.ingestFile(rel, d.Name(), p, func() ([]byte, error) {
			return os.ReadFile(p)
		})
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(b.Assets)
	return b, nil
}

// insideRoot reports whether the symbolic link p resolves to a regular file
// inside realRoot.
func insideRoot(realRoot, p string) bool {
	target, err := filepath.EvalSymlinks(p)
	if err != nil {
		return false
	}
	if fi, err := os.Stat(target); err != nil || fi.IsDir() {
		return false
	}
	rel, err := filepath.Rel(realRoot, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// OpenFS reads the bundle rooted at the root of fsys, such as an embed.FS, a
// zip via archive/zip, or a testing/fstest.MapFS. It classifies files as [Open]
// does, but the returned bundle is read-only: its Root is empty and its write
// methods return [ErrReadOnly]. Because an fs.FS cannot say where a symbolic
// link leads, OpenFS skips symbolic links (§3.2 rule 5). To open a subtree of
// an fs.FS as a bundle, wrap it with [io/fs.Sub] first.
func OpenFS(fsys fs.FS) (*Bundle, error) {
	if fsys == nil {
		return nil, errors.New("okf: nil filesystem")
	}
	b := newBundle("")
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if skip, skipErr := shouldSkipEntry(p == ".", d, func() bool { return true }); skip {
			return skipErr
		}
		return b.ingestFile(p, d.Name(), p, func() ([]byte, error) {
			return fs.ReadFile(fsys, p)
		})
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(b.Assets)
	return b, nil
}

// shouldSkipEntry reports whether a WalkDir entry should be skipped (excluded
// dot-prefixed entries, directories, and disallowed symbolic links).
func shouldSkipEntry(isRoot bool, d fs.DirEntry, skipSymlink func() bool) (bool, error) {
	if !isRoot && excluded(d.Name()) {
		if d.IsDir() {
			return true, fs.SkipDir
		}
		return true, nil
	}
	if d.IsDir() {
		return true, nil
	}
	if d.Type()&fs.ModeSymlink != 0 && skipSymlink() {
		return true, nil
	}
	return false, nil
}

// excluded reports whether a file or directory name is outside the bundle:
// names that start with "." (§3.2 rule 4).
func excluded(name string) bool {
	return strings.HasPrefix(name, ".")
}

// newBundle returns an empty bundle rooted at the given OS path ("" for a
// read-only fs.FS bundle).
func newBundle(root string) *Bundle {
	return &Bundle{
		Root:     root,
		Concepts: make(map[ConceptID]*Concept),
		Skipped:  make(map[string]*Concept),
		Reserved: make(map[string]*ReservedFile),
		files:    make(map[string]bool),
	}
}

// ingestFile classifies one file by its bundle-relative path rel and base name
// (§3.2). Non-Markdown assets are recorded without calling readFile.
// sourcePath is recorded on a concept for diagnostics only.
func (b *Bundle) ingestFile(rel, name, sourcePath string, readFile func() ([]byte, error)) error {
	b.files[rel] = true
	if !strings.HasSuffix(name, ".md") {
		b.Assets = append(b.Assets, rel)
		return nil
	}
	data, err := readFile()
	if err != nil {
		return err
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
	c := readConcept(id, string(data), sourcePath)
	if strings.TrimSpace(c.Type()) == "" {
		b.Skipped[rel] = c
		return nil
	}
	b.Concepts[id] = c
	return nil
}

// IDs returns the bundle's ConceptIDs in lexical order.
func (b *Bundle) IDs() []ConceptID {
	if b == nil {
		return nil
	}
	ids := make([]ConceptID, 0, len(b.Concepts))
	for id := range b.Concepts {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// rel returns p relative to the bundle root, forward-slash separated.
func (b *Bundle) rel(p string) (string, error) {
	r, err := filepath.Rel(b.Root, p)
	if err != nil {
		return "", fmt.Errorf("okf: relative path for %q: %w", p, err)
	}
	return filepath.ToSlash(r), nil
}

// cleanBundleRel validates and cleans a non-empty bundle-relative path,
// rejecting "..", leading "/", backslashes, and OS-absolute paths.
func cleanBundleRel(p string) (string, error) {
	if p == "" {
		return "", errors.New("okf: empty bundle path")
	}
	if filepath.IsAbs(p) || filepath.VolumeName(p) != "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return "", fmt.Errorf("okf: path %q escapes bundle root", p)
	}
	if strings.ContainsRune(p, '\\') {
		return "", fmt.Errorf("okf: path %q contains backslash", p)
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == ".." {
			return "", fmt.Errorf("okf: path %q escapes bundle root", p)
		}
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("okf: path %q escapes bundle root", p)
	}
	return clean, nil
}

// cleanDir validates and cleans a bundle-relative directory path. "", "/", ".",
// and "./" normalize to "" (the bundle root); paths that escape the bundle root
// return an error.
func cleanDir(dir string) (string, error) {
	switch dir {
	case "", "/", ".", "./":
		return "", nil
	}
	return cleanBundleRel(strings.TrimSuffix(dir, "/"))
}

// path returns the OS filesystem path of a concept's file within the bundle.
func (b *Bundle) path(id ConceptID) string {
	return filepath.Join(b.Root, filepath.FromSlash(string(id))+".md")
}

// WriteConcept writes a concept in the bundle back to disk atomically. The
// concept must be in b.Concepts. It returns [ErrReadOnly] (wrapped in an
// *[os.PathError] whose Path is the ConceptID) if the bundle was opened with
// [OpenFS].
func (b *Bundle) WriteConcept(id ConceptID) error {
	if b == nil {
		return errors.New("okf: nil bundle")
	}
	if b.Root == "" {
		return &os.PathError{Op: "okf write", Path: string(id), Err: ErrReadOnly}
	}
	clean, err := cleanBundleRel(string(id))
	if err != nil {
		return &os.PathError{Op: "okf write", Path: string(id), Err: err}
	}
	c := b.Concepts[id]
	if c == nil {
		return &os.PathError{Op: "okf write", Path: filepath.Join(b.Root, filepath.FromSlash(clean)+".md"), Err: os.ErrNotExist}
	}
	return WriteConcept(filepath.Join(b.Root, filepath.FromSlash(clean)+".md"), c)
}

// parseReservedFile builds an index.md or log.md from file bytes.
func parseReservedFile(data []byte, rel, name string, root bool) *ReservedFile {
	rf := &ReservedFile{Name: name, Path: rel, Root: root}
	lines, body, ok := splitFrontmatter(string(data))
	rf.Body = body
	if ok {
		rf.fm = parseFrontmatter(lines)
	}
	return rf
}
