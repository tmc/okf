package okf

import (
	"strings"

	"gopkg.in/yaml.v3"
)

// ConceptID is a concept's bundle-relative path with the ".md" suffix removed,
// always forward-slash separated regardless of operating system (§2). For
// example, the file tables/orders.md has ConceptID "tables/orders". It is a
// logical path, manipulated with the standard library "path" package, never
// "filepath", so it is portable across systems (§5.1).
type ConceptID string

// A Concept is one OKF concept document (§4): a YAML frontmatter block and a
// markdown body.
//
// The frontmatter is held as a yaml.Node — the yaml.v3 AST — so that key order,
// comments, scalar quoting, and unknown keys survive a round-trip unchanged
// (§1, §4.1). The typed accessors ([Concept.Type], [Concept.Title], …) read the
// standard fields (§4.1) from that node; mutation goes through
// [Concept.SetField] and [Concept.DeleteField], which edit the node in place.
// There is one representation, so the typed view and the on-disk bytes never
// drift apart.
//
// The zero Concept is a usable, empty concept: its frontmatter accessors return
// "" and a first [Concept.SetField] initializes the node.
type Concept struct {
	// ID is the concept's identity within its bundle (§2). It is empty for a
	// concept parsed outside a bundle with [ParseConcept].
	ID ConceptID

	// SourcePath is the OS filesystem path the concept was read from, or "" when
	// it was parsed from a reader.
	SourcePath string

	// node is the frontmatter mapping node (the source of truth for fields), or
	// nil when the concept has no frontmatter yet.
	node *yaml.Node

	// hadFrontmatter reports whether the file presented a --- frontmatter fence.
	// parseable reports whether that fence's contents parsed as YAML. Together
	// they let [Lint] report the accurate §9 rule-1 result: a block is conformant
	// only when a fence was present and its YAML parsed (an empty or non-mapping
	// block parses and so satisfies rule 1; its real defect, if any, is rule 2).
	// A nil node with hadFrontmatter && parseable means the block was a valid but
	// empty/non-mapping YAML document.
	hadFrontmatter bool
	parseable      bool

	// Body is the markdown body (everything after the frontmatter), preserved
	// verbatim from disk.
	Body string
}

// standardField names the OKF §4.1 frontmatter fields the typed accessors read.
const (
	fieldType        = "type"
	fieldTitle       = "title"
	fieldDescription = "description"
	fieldResource    = "resource"
	fieldTags        = "tags"
	fieldTimestamp   = "timestamp"
	fieldOKFVersion  = "okf_version"
)

// Type returns the concept's required type field (§4.1), or "" if absent.
func (c *Concept) Type() string { return c.scalar(fieldType) }

// Title returns the concept's title field (§4.1), or "" if absent.
func (c *Concept) Title() string { return c.scalar(fieldTitle) }

// Description returns the concept's description field (§4.1), or "" if absent.
func (c *Concept) Description() string { return c.scalar(fieldDescription) }

// Resource returns the concept's resource URI field (§4.1), or "" if absent.
func (c *Concept) Resource() string { return c.scalar(fieldResource) }

// Timestamp returns the concept's timestamp field (§4.1), an ISO 8601 datetime,
// or "" if absent.
func (c *Concept) Timestamp() string { return c.scalar(fieldTimestamp) }

// Tags returns the concept's tags (§4.1), or nil if absent. Both the inline
// flow form ("tags: [a, b]") and the block form are recognized.
func (c *Concept) Tags() []string {
	n := getField(c.node, fieldTags)
	if n == nil || n.Kind != yaml.SequenceNode {
		// A scalar tags value is tolerated as a single tag.
		if n != nil && n.Kind == yaml.ScalarNode && n.Value != "" {
			return []string{n.Value}
		}
		return nil
	}
	tags := make([]string, 0, len(n.Content))
	for _, item := range n.Content {
		if item.Kind == yaml.ScalarNode && item.Value != "" {
			tags = append(tags, item.Value)
		}
	}
	if len(tags) == 0 {
		return nil
	}
	return tags
}

// DisplayTitle returns the concept's title, falling back to the leaf of its
// ConceptID when no title is set (§4.1: consumers MAY derive a title from the
// filename).
func (c *Concept) DisplayTitle() string {
	if t := c.Title(); t != "" {
		return t
	}
	return leaf(string(c.ID))
}

// Frontmatter returns the concept's frontmatter as a map view for read-only
// consumption (search, analysis). It is derived from the node on each call;
// mutating the returned map does not change the concept. Use [Concept.SetField]
// and [Concept.DeleteField] to modify frontmatter. The map is nil when the
// concept has no frontmatter.
func (c *Concept) Frontmatter() map[string]any {
	if c.node == nil {
		return nil
	}
	var m map[string]any
	if err := c.node.Decode(&m); err != nil {
		return nil
	}
	return m
}

// scalar returns the string value of a scalar frontmatter field, or "".
func (c *Concept) scalar(key string) string {
	n := getField(c.node, key)
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

// SetField inserts or replaces a frontmatter field, editing the AST in place so
// sibling key order and comments are preserved (§4.1). If the concept has no
// frontmatter yet, a mapping is created so the write is always retained. The
// value may be any Go value (string, []string, map, …) or a *yaml.Node.
func (c *Concept) SetField(key string, value any) error {
	if c.node == nil {
		c.node = newMapping()
		c.hadFrontmatter = true
		c.parseable = true
	}
	return setField(c.node, key, value)
}

// DeleteField removes a frontmatter field, preserving the order and comments of
// the remaining keys. It reports whether the key was present.
func (c *Concept) DeleteField(key string) bool {
	return deleteField(c.node, key)
}

// leaf returns the final path element of a forward-slash path.
func leaf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}
