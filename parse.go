package okf

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ParseConcept reads one OKF concept document from r, assigning it the given
// ConceptID. It is permissive (§9): a document with no frontmatter, or with a
// present-but-empty block, parses successfully with an empty type — only a
// malformed YAML block is an error. Use [Lint] to check conformance.
func ParseConcept(id ConceptID, r io.Reader) (*Concept, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("okf: read concept: %w", err)
	}
	return parseConcept(id, string(data), "")
}

// ParseConceptFile reads one OKF concept document from a file. The ConceptID is
// derived from the cleaned path with ".md" removed; pass a path relative to the
// bundle root for a bundle-correct ID, or use [Open] to parse a whole bundle.
func ParseConceptFile(name string) (*Concept, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("okf: read concept file: %w", err)
	}
	id := ConceptID(strings.TrimSuffix(filepath.ToSlash(filepath.Clean(name)), ".md"))
	return parseConcept(id, string(data), name)
}

// parseConcept builds a Concept from raw file content. A present-but-malformed
// YAML frontmatter block is an error; everything else is tolerated.
func parseConcept(id ConceptID, content, sourcePath string) (*Concept, error) {
	c := &Concept{ID: id, SourcePath: sourcePath}
	fm, body, ok := SplitFrontmatter(content)
	if !ok {
		c.Body = content
		return c, nil
	}
	c.hadFrontmatter = true
	c.Body = body
	node, err := parseNode(fm)
	if err != nil {
		return nil, fmt.Errorf("okf: parse frontmatter of %q: %w", id, err)
	}
	c.parseable = true
	c.node = node
	return c, nil
}

// WriteConcept writes a concept back to a file, reassembling its frontmatter AST
// (preserving key order, comments, and unknown keys, §1/§4.1) and its body. The
// parent directory is created as needed and the write is atomic (temp + rename),
// so a crash cannot corrupt an existing file. A concept with no frontmatter is
// written as body only.
func WriteConcept(name string, c *Concept) error {
	out, err := c.render()
	if err != nil {
		return err
	}
	return writeFileAtomic(name, []byte(out))
}

// WriteTo writes the concept's on-disk representation — its fenced frontmatter
// (preserving key order, comments, and unknown keys, §1/§4.1) followed by its
// body — to w. It implements [io.WriterTo], so a concept can be written to a
// buffer, stdout, or an http.ResponseWriter, not only a file. Use [WriteConcept]
// for an atomic write to a named file.
func (c *Concept) WriteTo(w io.Writer) (int64, error) {
	out, err := c.render()
	if err != nil {
		return 0, err
	}
	n, err := io.WriteString(w, out)
	return int64(n), err
}

// render reassembles a concept's on-disk text: its frontmatter (fenced) followed
// by its body.
func (c *Concept) render() (string, error) {
	fm, err := renderFrontmatter(c.node)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	if fm != "" {
		sb.WriteString("---\n")
		sb.WriteString(fm)
		sb.WriteString("---\n")
	}
	sb.WriteString(c.Body)
	return sb.String(), nil
}

// conceptID computes the ConceptID of a bundle-relative file path: the path with
// the ".md" suffix removed (§2). rel is already forward-slash separated — from
// [Bundle.rel] or, in the [OpenFS] path, from fs.WalkDir, which the io/fs spec
// guarantees uses slashes — so this stays in the logical "path" domain and never
// touches "path/filepath".
func conceptID(rel string) ConceptID {
	return ConceptID(strings.TrimSuffix(rel, ".md"))
}

// dir returns the directory portion of a ConceptID, "" for a root concept.
func (id ConceptID) dir() string {
	d := path.Dir(string(id))
	if d == "." {
		return ""
	}
	return d
}
