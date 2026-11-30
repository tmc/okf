package okf

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// SplitFrontmatter separates a markdown document into its YAML frontmatter text
// (without the --- fences) and its body, reporting whether a frontmatter block
// was present.
//
// The split is line-aware (§4): the first line must be exactly "---", and the
// block ends at the next line that is exactly "---". Trailing spaces on a fence
// line are tolerated. A document whose first line is not a fence, or whose
// fence is never closed, has no frontmatter, and its whole content is returned
// as the body. Carriage returns are normalized so CRLF files parse identically.
func SplitFrontmatter(content string) (frontmatter, body string, ok bool) {
	lines, body, ok := splitFrontmatter(content)
	if !ok {
		return "", body, false
	}
	return strings.Join(lines, "\n"), body, true
}

// splitFrontmatter is the core of [SplitFrontmatter]. It returns the lines
// between the fences, without newlines. An optional leading UTF-8 BOM is
// stripped before checking for the opening fence.
func splitFrontmatter(content string) (lines []string, body string, ok bool) {
	content = strings.TrimPrefix(content, "\xef\xbb\xbf")
	content = normalizeNewlines(content)
	all := strings.Split(content, "\n")
	if !isFence(all[0]) {
		return nil, content, false
	}
	for i := 1; i < len(all); i++ {
		if isFence(all[i]) {
			if i+1 < len(all) {
				body = strings.Join(all[i+1:], "\n")
			}
			return all[1:i], body, true
		}
	}
	return nil, content, false
}

// isFence reports whether a line is exactly a "---" frontmatter fence (trailing
// whitespace tolerated).
func isFence(line string) bool {
	return strings.TrimRight(line, " \t\r") == "---"
}

// A frontmatter is the YAML block of a concept or reserved file. It holds the
// block in two forms: the parsed mapping node, which accessors read and setters
// edit, and the original text, cut into one segment per top-level key.
// Rendering copies the original segment of every key that was not edited, so a
// producer that changes one field leaves the others byte-for-byte unchanged
// (§4: a producer SHOULD NOT re-serialize values that it did not change).
type frontmatter struct {
	node   *yaml.Node        // root mapping, or nil
	raw    string            // original block text without fences; each line ends in "\n"
	err    error             // YAML syntax error, or nil
	shape  yaml.Kind         // kind of the root value; 0 for an empty block
	segs   map[string]string // top-level key -> original text of its lines
	edited map[string]bool   // top-level keys changed since parsing
}

// parseFrontmatter parses the lines of a fenced block. It never fails: a block
// that is not valid YAML records the error in fm.err and keeps its text, so the
// file still round-trips.
func parseFrontmatter(lines []string) *frontmatter {
	fm := new(frontmatter)
	for _, l := range lines {
		fm.raw += l + "\n"
	}
	if strings.TrimSpace(fm.raw) == "" {
		return fm
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(fm.raw), &doc); err != nil {
		fm.err = err
		return fm
	}
	if len(doc.Content) == 0 {
		return fm
	}
	root := doc.Content[0]
	fm.shape = root.Kind
	if root.Kind == yaml.MappingNode {
		fm.node = root
		fm.segs = segments(fm.raw, root)
	}
	return fm
}

// mapping reports whether the block is empty or parses as a YAML mapping, the
// §11.1 rule 1 condition. An empty block is treated as an empty mapping.
func (fm *frontmatter) mapping() bool {
	return fm.err == nil && (fm.shape == 0 || fm.shape == yaml.MappingNode)
}

// segments cuts text into the lines that belong to each top-level key of node.
// A key's segment runs from its line to the line before the next key; lines
// before the first key belong to the first key. It returns nil when the mapping
// uses flow style, has duplicate top-level keys, or has line numbers that do
// not partition the text, and rendering then uses the node.
func segments(text string, node *yaml.Node) map[string]string {
	if len(node.Content) == 0 || node.Style&yaml.FlowStyle != 0 {
		return nil
	}
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	// starts[k] is the first line of the k'th key's segment: the key's own line,
	// moved up over the comment lines directly above it.
	n := len(node.Content) / 2
	starts := make([]int, n+1)
	for k := range n {
		line := node.Content[2*k].Line - 1
		if line < 0 || line >= len(lines) {
			return nil
		}
		for line > 0 && strings.HasPrefix(strings.TrimSpace(lines[line-1]), "#") {
			line--
		}
		starts[k] = line
	}
	starts[0] = 0
	starts[n] = len(lines)
	segs := make(map[string]string, n)
	for k := range n {
		if starts[k] >= starts[k+1] {
			return nil
		}
		key := node.Content[2*k].Value
		if _, dup := segs[key]; dup {
			return nil
		}
		segs[key] = strings.Join(lines[starts[k]:starts[k+1]], "")
	}
	return segs
}

// ensure returns the root mapping, creating an empty one when the block has
// none. It discards a non-mapping or malformed block, which a write replaces.
func (fm *frontmatter) ensure() *yaml.Node {
	if fm.node == nil {
		fm.node = newMapping()
		fm.err = nil
		fm.shape = yaml.MappingNode
		fm.segs = nil
		fm.markEdited("")
	}
	return fm.node
}

// markEdited records that a top-level key changed and must be re-serialized.
func (fm *frontmatter) markEdited(key string) {
	if fm.edited == nil {
		fm.edited = make(map[string]bool)
	}
	fm.edited[key] = true
}

// render returns the block text without fences. Unedited keys are copied from
// the original text; an unedited block is returned exactly as read.
func (fm *frontmatter) render() (string, error) {
	if len(fm.edited) == 0 {
		return fm.raw, nil
	}
	if fm.node == nil {
		return "", nil
	}
	var sb strings.Builder
	for i := 0; i+1 < len(fm.node.Content); i += 2 {
		key, val := fm.node.Content[i], fm.node.Content[i+1]
		if seg, ok := fm.segs[key.Value]; ok && !fm.edited[key.Value] {
			sb.WriteString(seg)
			continue
		}
		out, err := encodeNode(&yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{key, val}})
		if err != nil {
			return "", err
		}
		sb.WriteString(out)
	}
	return sb.String(), nil
}

// encodeNode serializes a node as YAML with two-space indentation.
func encodeNode(n *yaml.Node) (string, error) {
	var sb strings.Builder
	enc := yaml.NewEncoder(&sb)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return "", fmt.Errorf("okf: render frontmatter: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("okf: render frontmatter: %w", err)
	}
	return sb.String(), nil
}

// setField inserts or replaces key in a frontmatter mapping node, editing the
// AST in place so sibling key order and comments are preserved. When the field
// already exists its value is replaced, carrying over the old value node's
// comments and scalar style; otherwise the pair is appended after the existing
// keys.
func setField(node *yaml.Node, key string, value any) error {
	if node == nil || node.Kind != yaml.MappingNode {
		return fmt.Errorf("okf: set field on non-mapping node")
	}
	valNode, err := valueNode(value)
	if err != nil {
		return err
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

// carryOverStyle copies the comments and (when YAML-safe) the quoting style
// from an old value node to its replacement, so editing a field's value does
// not drop an inline comment or re-quote a bare scalar without breaking YAML
// typing (e.g. keeping "true", "0.1", or "2026-01-01" quoted as strings).
func carryOverStyle(old, repl *yaml.Node) {
	repl.HeadComment = old.HeadComment
	repl.LineComment = old.LineComment
	repl.FootComment = old.FootComment
	if old.Kind == yaml.ScalarNode && repl.Kind == yaml.ScalarNode {
		if repl.Tag != "!!str" {
			return
		}
		switch old.Style {
		case 0:
			// Keep repl.Style so values that yaml.Marshal quoted for safety
			// (e.g. "true", "false", "null", "0.1", "2026-01-01") stay quoted.
		case yaml.LiteralStyle, yaml.FoldedStyle:
			if strings.Contains(repl.Value, "\n") {
				repl.Style = old.Style
			}
		case yaml.SingleQuotedStyle:
			if !strings.ContainsAny(repl.Value, "\n\r\t") {
				repl.Style = old.Style
			}
		case yaml.DoubleQuotedStyle:
			repl.Style = old.Style
		}
		return
	}
	if old.Kind == repl.Kind && old.Kind != yaml.ScalarNode {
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
		if n == nil {
			return nil, fmt.Errorf("okf: nil value node")
		}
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

// maxAliasDepth bounds YAML alias dereferencing so adversarial alias cycles
// cannot overflow the stack.
const maxAliasDepth = 16

// resolveAlias follows YAML alias nodes up to maxAliasDepth hops, returning
// nil if a cycle or overly deep chain is encountered.
func resolveAlias(n *yaml.Node) *yaml.Node {
	for range maxAliasDepth {
		if n == nil || n.Kind != yaml.AliasNode {
			return n
		}
		n = n.Alias
	}
	if n != nil && n.Kind == yaml.AliasNode {
		return nil
	}
	return n
}

// isAbsent reports whether a value node counts as absent (§11.2 rule 1): a
// missing key, a null, an empty string, or an empty list.
func isAbsent(n *yaml.Node) bool {
	n = resolveAlias(n)
	if n == nil {
		return true
	}
	switch n.Kind {
	case yaml.ScalarNode:
		return n.Tag == "!!null" || n.Value == ""
	case yaml.SequenceNode:
		return len(n.Content) == 0
	}
	return false
}

// scalarValue returns the text of a scalar node, or "" when it is absent or not
// a scalar. A null scalar ("null", "~") is "" (§11.2 rule 1).
func scalarValue(n *yaml.Node) string {
	n = resolveAlias(n)
	if n == nil || n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return ""
	}
	return n.Value
}

// listItems returns the items of a list field. A single item that is not a
// list is a list of one (§11.2 rule 2); an absent value is an empty list.
func listItems(n *yaml.Node) []*yaml.Node {
	n = resolveAlias(n)
	if isAbsent(n) {
		return nil
	}
	if n.Kind == yaml.SequenceNode {
		return n.Content
	}
	return []*yaml.Node{n}
}

// normalizeNewlines converts CRLF and lone CR line endings to LF.
func normalizeNewlines(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
