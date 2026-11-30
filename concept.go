package okf

import (
	"errors"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ConceptID is a concept's bundle-relative path with the ".md" suffix removed,
// always forward-slash separated regardless of operating system (§2). For
// example, the file tables/orders.md has ConceptID "tables/orders". It is a
// logical path, manipulated with the standard library "path" package, never
// "path/filepath", so it is portable across systems.
type ConceptID string

// A Concept is one OKF concept document (§4): a YAML frontmatter block and a
// markdown body.
//
// The frontmatter is held as a yaml.Node together with its original text. The
// typed accessors ([Concept.Type], [Concept.Title], …) read the node; the
// setters ([Concept.SetField], [Concept.DeleteField], [Concept.SetGenerated],
// [Concept.AddVerification]) edit it in place. Writing the concept copies every
// top-level key that was not edited from the original text, so key order,
// comments, quoting, and unknown keys at any level survive (§4, §4.1).
//
// The zero Concept is a usable, empty concept: its frontmatter accessors return
// "" and a first [Concept.SetField] creates the frontmatter.
type Concept struct {
	// ID is the concept's identity within its bundle (§2). It is empty for a
	// concept parsed outside a bundle with [ParseConcept].
	ID ConceptID

	// SourcePath is the path the concept was read from, or "" when it was
	// parsed from a reader.
	SourcePath string

	// fm is the frontmatter block, or nil when the file has none.
	fm *frontmatter

	// Body is the markdown body (everything after the frontmatter), preserved
	// verbatim from disk.
	Body string
}

// Frontmatter field names defined by the specification.
const (
	fieldType         = "type"
	fieldTitle        = "title"
	fieldDescription  = "description"
	fieldResource     = "resource"
	fieldTags         = "tags"
	fieldTimestamp    = "timestamp"
	fieldOKFVersion   = "okf_version"
	fieldLicense      = "license"
	fieldSources      = "sources"
	fieldUsageWindow  = "usage_window"
	fieldGenerated    = "generated"
	fieldVerified     = "verified"
	fieldStatus       = "status"
	fieldSupersededBy = "superseded_by"
	fieldStaleAfter   = "stale_after"
	fieldRuntime      = "runtime"
	fieldParameters   = "parameters"
	fieldComputation  = "computation"
	fieldExecutor     = "executor"
	fieldAttester     = "attester"
)

// node returns the frontmatter mapping, or nil.
func (c *Concept) node() *yaml.Node {
	if c == nil || c.fm == nil {
		return nil
	}
	return c.fm.node
}

// Type returns the concept's type field (§4.1), or "" if absent.
func (c *Concept) Type() string { return c.scalar(fieldType) }

// Title returns the concept's title field (§4.1), or "" if absent.
func (c *Concept) Title() string { return c.scalar(fieldTitle) }

// Description returns the concept's description field (§4.1), or "" if absent.
func (c *Concept) Description() string { return c.scalar(fieldDescription) }

// Resource returns the concept's resource field (§4.1), or "" if absent.
func (c *Concept) Resource() string { return c.scalar(fieldResource) }

// Timestamp returns the legacy v0.1 timestamp field, or "" if absent. v0.2
// replaced it with generated.at (Appendix B.1).
func (c *Concept) Timestamp() string { return c.scalar(fieldTimestamp) }

// Tags returns the concept's tags (§4.1), or nil if absent. A scalar value is
// one tag; it is not split at commas (§11.2 rule 2).
func (c *Concept) Tags() []string {
	var tags []string
	for _, item := range listItems(getField(c.node(), fieldTags)) {
		if v := scalarValue(item); v != "" {
			tags = append(tags, v)
		}
	}
	return tags
}

// DisplayTitle returns the concept's title, falling back to the leaf of its
// ConceptID when no title is set (§4.1: consumers MAY make a title from the
// filename).
func (c *Concept) DisplayTitle() string {
	if c == nil {
		return ""
	}
	if t := c.Title(); t != "" {
		return t
	}
	return leaf(string(c.ID))
}

// Frontmatter returns the concept's frontmatter as a map for read-only use
// (search, analysis). It is decoded from the node on each call; mutating the
// returned map does not change the concept. The map is nil when the concept has
// no frontmatter mapping.
func (c *Concept) Frontmatter() map[string]any {
	n := c.node()
	if n == nil {
		return nil
	}
	var m map[string]any
	if err := n.Decode(&m); err != nil {
		return nil
	}
	return m
}

// scalar returns the string value of a scalar frontmatter field, or "".
func (c *Concept) scalar(key string) string {
	return scalarValue(getField(c.node(), key))
}

// SetField inserts or replaces a top-level frontmatter field, editing the node
// in place so sibling key order and comments are preserved (§4.1). If the
// concept has no frontmatter yet, a mapping is created. The value may be any Go
// value (string, []string, map, …) or a *yaml.Node.
func (c *Concept) SetField(key string, value any) error {
	if c == nil {
		return errors.New("okf: set field on nil concept")
	}
	if c.fm == nil {
		c.fm = new(frontmatter)
	}
	if err := setField(c.fm.ensure(), key, value); err != nil {
		return err
	}
	c.fm.markEdited(key)
	return nil
}

// DeleteField removes a top-level frontmatter field, preserving the order and
// comments of the remaining keys. It reports whether the key was present.
func (c *Concept) DeleteField(key string) bool {
	if c == nil {
		return false
	}
	if !deleteField(c.node(), key) {
		return false
	}
	c.fm.markEdited(key)
	return true
}

// leaf returns the final path element of a forward-slash path.
func leaf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}
