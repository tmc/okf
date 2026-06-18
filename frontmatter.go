package okf

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// SplitFrontmatter separates a markdown document into its YAML frontmatter text
// (without the --- fences) and its body, reporting whether a frontmatter block
// was present.
//
// The split is line-aware, not a substring search (§4.1: "--- on its own
// line"): the opening --- must be the first line, and the closing --- must be a
// line that is exactly "---" (trailing spaces allowed). A document that merely
// opens with a "---" horizontal rule as body — or one whose fence is never
// closed — has no frontmatter, and its whole content is returned as the body.
// Carriage returns are normalized so CRLF files parse identically.
func SplitFrontmatter(content string) (frontmatter, body string, ok bool) {
	content = normalizeNewlines(content)
	lines := strings.Split(content, "\n")
	// The opening fence must be line 1, exactly "---" (trailing space tolerated,
	// symmetric with the closing fence — §4.1 "--- on its own line").
	if len(lines) == 0 || !isFence(lines[0]) {
		return "", content, false
	}
	for i := 1; i < len(lines); i++ {
		if isFence(lines[i]) {
			fm := strings.Join(lines[1:i], "\n")
			body := ""
			if i+1 < len(lines) {
				body = strings.Join(lines[i+1:], "\n")
			}
			return fm, body, true
		}
	}
	// No closing fence: the document has no frontmatter.
	return "", content, false
}

// isFence reports whether a line is exactly a "---" frontmatter fence (trailing
// whitespace tolerated).
func isFence(line string) bool {
	return strings.TrimRight(line, " \t\r") == "---"
}

// parseNode parses YAML frontmatter text into its root mapping node, returning
// nil with no error when the text is empty or not a mapping (a present but empty
// or non-mapping block), and an error only when the YAML itself is malformed.
func parseNode(frontmatter string) (*yaml.Node, error) {
	if strings.TrimSpace(frontmatter) == "" {
		return nil, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(frontmatter), &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil
	}
	return root, nil
}

// renderFrontmatter serializes a mapping node back to YAML frontmatter text
// (without the --- fences). A nil or empty node yields an empty string.
func renderFrontmatter(node *yaml.Node) (string, error) {
	if node == nil || len(node.Content) == 0 {
		return "", nil
	}
	data, err := yaml.Marshal(node)
	if err != nil {
		return "", fmt.Errorf("okf: render frontmatter: %w", err)
	}
	return string(data), nil
}

// setField inserts or replaces key in a frontmatter mapping node, editing the
// AST in place so sibling key order and comments are preserved. When the field
// already exists its value is replaced, carrying over the old value node's
// comments and scalar style so a round-trip stays diff-clean; otherwise the
// key/value pair is appended after the existing keys.
//
// node must be a non-nil mapping node. Callers building frontmatter for a
// concept that has none should use [Concept.SetField], which creates the mapping
// first.
func setField(node *yaml.Node, key string, value any) error {
	if node == nil || node.Kind != yaml.MappingNode {
		return fmt.Errorf("okf: set field on non-mapping node")
	}
	valNode, err := valueNode(value)
	if err != nil {
		return err
	}
	if valNode == nil {
		return fmt.Errorf("okf: set field %q to nil node", key)
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			carryOverStyle(node.Content[i+1], valNode)
			node.Content[i+1] = valNode
			return nil
		}
	}
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		valNode,
	)
	return nil
}

// carryOverStyle copies the comments and (for a scalar) the quoting style from
// an old value node to its replacement, so editing a field's value does not drop
// an inline comment or re-quote a bare scalar.
func carryOverStyle(old, repl *yaml.Node) {
	repl.HeadComment = old.HeadComment
	repl.LineComment = old.LineComment
	repl.FootComment = old.FootComment
	if old.Kind == yaml.ScalarNode && repl.Kind == yaml.ScalarNode {
		repl.Style = old.Style
	}
}

// deleteField removes key from a frontmatter mapping node, preserving the order
// and comments of the remaining keys. It reports whether the key was present.
func deleteField(node *yaml.Node, key string) bool {
	if node == nil || node.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node.Content = slices.Delete(node.Content, i, i+2)
			return true
		}
	}
	return false
}

// getField returns the value node for key in a mapping node, or nil if absent.
func getField(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

// newMapping returns a new, empty YAML mapping node.
func newMapping() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

// valueNode renders an arbitrary Go value into a YAML node by marshaling and
// re-parsing, so lists, maps, and scalars all become faithful AST.
func valueNode(value any) (*yaml.Node, error) {
	if n, ok := value.(*yaml.Node); ok {
		return n, nil
	}
	data, err := yaml.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("okf: marshal field value: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("okf: reparse field value: %w", err)
	}
	if len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}, nil
	}
	return doc.Content[0], nil
}

// normalizeNewlines converts CRLF and lone CR line endings to LF.
func normalizeNewlines(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
