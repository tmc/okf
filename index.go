package okf

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// An IndexEntry is one line of an index.md listing (§8): a link with an optional
// description.
type IndexEntry struct {
	Title       string // display text of the link
	Target      string // link target (relative URL)
	Description string // optional trailing description
}

// An IndexSection is a heading-grouped set of entries within an index.md (§8).
type IndexSection struct {
	Heading string
	Entries []IndexEntry
}

// ParseIndex parses index.md body text into its sections (§8). Frontmatter, if
// any, is ignored here; its legality is a matter for [Lint]. Headings and list
// bullets inside fenced code blocks (``` or ~~~) are skipped.
func ParseIndex(content string) []IndexSection {
	_, body, _ := SplitFrontmatter(content)

	var sections []IndexSection
	var cur *IndexSection
	var fenceChar byte
	var fenceLen int
	for line := range strings.SplitSeq(body, "\n") {
		if fenceLen > 0 {
			if isClosingFence(line, fenceChar, fenceLen) {
				fenceChar = 0
				fenceLen = 0
			}
			continue
		}
		if ch, n, ok := openingFence(line); ok {
			fenceChar = ch
			fenceLen = n
			continue
		}
		if level, ok := atxHeadingLevel(line); ok && level >= 1 {
			heading := strings.TrimSpace(strings.TrimLeft(strings.TrimLeft(line, " "), "#"))
			sections = append(sections, IndexSection{Heading: heading})
			cur = &sections[len(sections)-1]
			continue
		}
		if entry, ok := parseIndexEntry(strings.TrimSpace(line)); ok {
			if cur == nil {
				sections = append(sections, IndexSection{})
				cur = &sections[len(sections)-1]
			}
			cur.Entries = append(cur.Entries, entry)
		}
	}
	return sections
}

// openingFence reports whether line opens a CommonMark fenced code block
// (at least 3 backticks or tildes), returning the fence character and length.
func openingFence(line string) (byte, int, bool) {
	trimmed := trimUpTo3Spaces(line)
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, false
	}
	ch := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	// CommonMark: backtick fence info strings cannot contain backticks.
	if ch == '`' && strings.IndexByte(trimmed[n:], '`') >= 0 {
		return 0, 0, false
	}
	return ch, n, true
}

// isClosingFence reports whether line closes a fenced code block opened with
// at least minLen repetitions of ch.
func isClosingFence(line string, ch byte, minLen int) bool {
	trimmed := trimUpTo3Spaces(line)
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < minLen {
		return false
	}
	return strings.Trim(trimmed[n:], " \t") == ""
}

// trimUpTo3Spaces strips up to 3 leading ASCII space characters.
func trimUpTo3Spaces(s string) string {
	for range 3 {
		if len(s) > 0 && s[0] == ' ' {
			s = s[1:]
		} else {
			break
		}
	}
	return s
}

// parseIndexEntry parses a bullet line "* [Title](target) - description",
// supporting backslash-escaped "]" in Title and "(" / ")" in target.
func parseIndexEntry(line string) (IndexEntry, bool) {
	line = strings.TrimSpace(line)
	if len(line) < 2 || (line[0] != '*' && line[0] != '+' && line[0] != '-') {
		return IndexEntry{}, false
	}
	if line[1] != ' ' && line[1] != '\t' {
		return IndexEntry{}, false
	}
	s := strings.TrimLeft(line[1:], " \t")
	if !strings.HasPrefix(s, "[") {
		return IndexEntry{}, false
	}

	var title strings.Builder
	i := 1
	closedBracket := false
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == ']' {
			title.WriteByte(']')
			i += 2
			continue
		}
		if s[i] == ']' {
			closedBracket = true
			i++
			break
		}
		title.WriteByte(s[i])
		i++
	}
	if !closedBracket || i >= len(s) || s[i] != '(' {
		return IndexEntry{}, false
	}
	i++

	var target strings.Builder
	closedParen := false
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '(' || s[i+1] == ')') {
			target.WriteByte(s[i+1])
			i += 2
			continue
		}
		if s[i] == ')' {
			closedParen = true
			i++
			break
		}
		target.WriteByte(s[i])
		i++
	}
	if !closedParen || target.Len() == 0 {
		return IndexEntry{}, false
	}

	desc := strings.TrimSpace(s[i:])
	if after, ok := strings.CutPrefix(desc, "-"); ok {
		desc = strings.TrimSpace(after)
	} else if after, ok := strings.CutPrefix(desc, "—"); ok {
		desc = strings.TrimSpace(after)
	}
	return IndexEntry{
		Title:       title.String(),
		Target:      target.String(),
		Description: desc,
	}, true
}

// FormatIndex generates the body of an index.md for directory dir within bundle b
// (§8). dir is a bundle-relative directory ("" for the root). The output lists
// the directory's immediate concepts and, when present, a "# Subdirectories"
// section describing each immediate subdirectory. Generation is deterministic:
// concepts and subdirectories are sorted by ConceptID before rendering, so the
// output never depends on Go's randomized map iteration.
func FormatIndex(b *Bundle, dir string) string {
	if b == nil {
		return ""
	}
	clean, err := cleanDir(dir)
	if err != nil {
		return ""
	}

	concepts, subdirs := b.dirChildren(clean)

	var sb strings.Builder
	if len(concepts) > 0 {
		sb.WriteString("# Concepts\n\n")
		for _, id := range concepts {
			c := b.Concepts[id]
			writeEntry(&sb, c.DisplayTitle(), leaf(string(id))+".md", c.Description())
		}
	}

	if len(subdirs) > 0 {
		if sb.Len() > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString("# Subdirectories\n\n")
		for _, sub := range subdirs {
			writeEntry(&sb, sub, sub+"/", b.subdirDescription(clean, sub))
		}
	}

	return sb.String()
}

// WriteIndexFile generates and writes an index.md for directory dir to disk
// atomically. dir is bundle-relative ("" for the root). A non-root index has no
// frontmatter (§8). For the root index, the frontmatter of the existing root
// index.md is kept byte-for-byte (§8.1: a producer that regenerates index.md
// MUST keep it), including an older okf_version; when there is none, the new
// root index declares okf_version [Version]. It returns [ErrReadOnly] if the
// bundle was opened with [OpenFS].
func WriteIndexFile(b *Bundle, dir string) error {
	if b == nil {
		return errors.New("okf: nil bundle")
	}
	if b.Root == "" {
		return &os.PathError{Op: "okf write", Path: path.Join(dir, "index.md"), Err: ErrReadOnly}
	}
	clean, err := cleanDir(dir)
	if err != nil {
		return &os.PathError{Op: "okf write", Path: dir, Err: err}
	}
	var sb strings.Builder
	if clean == "" {
		if rf := b.Index(); rf != nil && rf.fm != nil {
			fm, err := rf.fm.render()
			if err != nil {
				return err
			}
			sb.WriteString("---\n" + fm + "---\n\n")
		} else {
			fmt.Fprintf(&sb, "---\n%s: %q\n---\n\n", fieldOKFVersion, Version)
		}
	}
	sb.WriteString(FormatIndex(b, clean))
	rel := path.Join(clean, "index.md")
	return writeFileAtomic(filepath.Join(b.Root, filepath.FromSlash(rel)), []byte(sb.String()))
}

// writeEntry writes one "* [title](target) - description" bullet, escaping
// markdown link delimiters and collapsing embedded newlines to single spaces.
func writeEntry(sb *strings.Builder, title, target, desc string) {
	title = strings.ReplaceAll(collapseNewlines(title), "]", `\]`)
	target = strings.NewReplacer("\r", "", "\n", "", "(", `\(`, ")", `\)`).Replace(target)
	desc = collapseNewlines(desc)
	fmt.Fprintf(sb, "* [%s](%s)", title, target)
	if desc != "" {
		fmt.Fprintf(sb, " - %s", desc)
	}
	sb.WriteString("\n")
}

// collapseNewlines replaces CR/LF sequences with single spaces and trims
// surrounding whitespace so a field stays on one index line.
func collapseNewlines(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	s = normalizeNewlines(s)
	return strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
}

// dirChildren returns the ConceptIDs of concepts directly in dir and the names
// of dir's immediate subdirectories, both sorted.
func (b *Bundle) dirChildren(dir string) (concepts []ConceptID, subdirs []string) {
	if b == nil {
		return nil, nil
	}
	subSet := make(map[string]bool)
	for _, id := range b.IDs() {
		parent := id.dir()
		switch {
		case parent == dir:
			concepts = append(concepts, id)
		case dir == "" || strings.HasPrefix(parent, dir+"/"):
			// id lives in a deeper directory; record the immediate child dir.
			rel := strings.TrimPrefix(parent, strings.TrimSuffix(dir+"/", "/"))
			rel = strings.TrimPrefix(rel, "/")
			if rel != "" {
				first, _, _ := strings.Cut(rel, "/")
				subSet[first] = true
			}
		}
	}
	for s := range subSet {
		subdirs = append(subdirs, s)
	}
	slices.Sort(subdirs)
	return concepts, subdirs
}

// subdirDescription resolves a subdirectory's description for the index (§8),
// using a deterministic precedence: (1) a concept inside the subdir whose leaf
// name matches the subdir name; else (2) the lexically-first concept in the
// subdir; else "".
func (b *Bundle) subdirDescription(dir, sub string) string {
	if b == nil {
		return ""
	}
	base := sub
	if dir != "" {
		base = dir + "/" + sub
	}
	var inSub []ConceptID
	for _, id := range b.IDs() {
		if strings.HasPrefix(string(id), base+"/") {
			inSub = append(inSub, id)
		}
	}
	if len(inSub) == 0 {
		return ""
	}
	// (1) leaf name equals subdir name.
	for _, id := range inSub {
		if leaf(string(id)) == sub {
			return b.Concepts[id].Description()
		}
	}
	// (2) lexically-first concept in the subdir.
	return b.Concepts[inSub[0]].Description()
}
