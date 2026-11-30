package okf

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ParseConcept reads one OKF document from r, assigning it the given
// ConceptID. Only a frontmatter block that is not valid YAML is an error. A
// document with no frontmatter, or with no type, parses with an empty type;
// such a file is not a concept (§3.2), which [Bundle] and [Lint] account for.
func ParseConcept(id ConceptID, r io.Reader) (*Concept, error) {
	if r == nil {
		return nil, errors.New("okf: nil reader")
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("okf: read concept: %w", err)
	}
	return parseConcept(id, string(data), "")
}

// ParseConceptFile reads one OKF document from a file. The ConceptID is the
// cleaned path with ".md" removed; pass a path relative to the bundle root for
// a bundle-correct ID, or use [Open] to read a whole bundle.
func ParseConceptFile(name string) (*Concept, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("okf: read concept file: %w", err)
	}
	id := ConceptID(strings.TrimSuffix(filepath.ToSlash(filepath.Clean(name)), ".md"))
	return parseConcept(id, string(data), name)
}

// parseConcept builds a Concept from file content, reporting a frontmatter
// block that is not valid YAML as an error.
func parseConcept(id ConceptID, content, sourcePath string) (*Concept, error) {
	c := readConcept(id, content, sourcePath)
	if c.fm != nil && c.fm.err != nil {
		return nil, fmt.Errorf("okf: parse frontmatter of %q: %w", id, c.fm.err)
	}
	return c, nil
}

// readConcept builds a Concept from file content and never fails. A block that
// is not valid YAML is kept as text with its error recorded, so the file
// round-trips and [Lint] can report it.
func readConcept(id ConceptID, content, sourcePath string) *Concept {
	c := &Concept{ID: id, SourcePath: sourcePath}
	lines, body, ok := splitFrontmatter(content)
	c.Body = body
	if ok {
		c.fm = parseFrontmatter(lines)
	}
	return c
}

// WriteConcept writes a concept to a file. Unedited frontmatter keys are copied
// from the original text, so unknown keys, key order, and comments survive
// (§4, §4.1). The parent directory is created as needed and the write is atomic
// (temp file and rename).
func WriteConcept(name string, c *Concept) error {
	if c == nil {
		return errors.New("okf: nil concept")
	}
	out, err := c.render()
	if err != nil {
		return err
	}
	return writeFileAtomic(name, []byte(out))
}

// WriteTo writes the concept's file content, its fenced frontmatter followed by
// its body, to w. It implements [io.WriterTo]. Use [WriteConcept] for an atomic
// write to a named file.
func (c *Concept) WriteTo(w io.Writer) (int64, error) {
	if c == nil {
		return 0, errors.New("okf: nil concept")
	}
	out, err := c.render()
	if err != nil {
		return 0, err
	}
	n, err := io.WriteString(w, out)
	return int64(n), err
}

// render reassembles a concept's file content.
func (c *Concept) render() (string, error) {
	if c == nil {
		return "", errors.New("okf: nil concept")
	}
	if c.fm == nil {
		return c.Body, nil
	}
	fm, err := c.fm.render()
	if err != nil {
		return "", err
	}
	if fm != "" && !strings.HasSuffix(fm, "\n") {
		fm += "\n"
	}
	return "---\n" + fm + "---\n" + c.Body, nil
}

// conceptID computes the ConceptID of a bundle-relative, forward-slash file
// path: the path with the ".md" suffix removed (§2).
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
