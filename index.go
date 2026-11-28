package okf

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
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
// any, is ignored here; its legality is a matter for [Lint].
func ParseIndex(content string) []IndexSection {
	_, body, ok := SplitFrontmatter(content)
	if !ok {
		body = normalizeNewlines(content)
	}

	var sections []IndexSection
	var cur *IndexSection
	for line := range strings.SplitSeq(body, "\n") {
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

// indexEntryPattern matches a list bullet whose content begins with a markdown
// link, capturing the bullet's link text (1), target (2), and trailing
// description (3): "* [Title](target) - description".
var indexEntryPattern = regexp.MustCompile(`^[*+-]\s+\[([^\]]*)\]\(([^)]+)\)\s*[-—]?\s*(.*)$`)

// parseIndexEntry parses a bullet line "* [Title](target) - description".
func parseIndexEntry(line string) (IndexEntry, bool) {
	m := indexEntryPattern.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return IndexEntry{}, false
	}
	return IndexEntry{
		Title:       m[1],
		Target:      m[2],
		Description: strings.TrimSpace(m[3]),
	}, true
}

// FormatIndex generates the body of an index.md for directory dir within bundle b
// (§8). dir is a bundle-relative directory ("" for the root). The output lists
// the directory's immediate concepts and, when present, a "# Subdirectories"
// section describing each immediate subdirectory. Generation is deterministic:
// concepts and subdirectories are sorted by ConceptID before rendering, so the
// output never depends on Go's randomized map iteration.
func FormatIndex(b *Bundle, dir string) string {
	dir = strings.Trim(path.Clean("/"+dir), "/")
	if dir == "." {
		dir = ""
	}

	concepts, subdirs := b.dirChildren(dir)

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
			writeEntry(&sb, sub, sub+"/", b.subdirDescription(dir, sub))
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
	if b.Root == "" {
		return &os.PathError{Op: "okf write", Path: path.Join(dir, "index.md"), Err: ErrReadOnly}
	}
	dir = strings.Trim(path.Clean("/"+dir), "/")
	var sb strings.Builder
	if dir == "" {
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
	sb.WriteString(FormatIndex(b, dir))
	rel := path.Join(dir, "index.md")
	return writeFileAtomic(filepath.Join(b.Root, filepath.FromSlash(rel)), []byte(sb.String()))
}

// writeEntry writes one "* [title](target) - description" bullet.
func writeEntry(sb *strings.Builder, title, target, desc string) {
	fmt.Fprintf(sb, "* [%s](%s)", title, target)
	if desc != "" {
		fmt.Fprintf(sb, " - %s", desc)
	}
	sb.WriteString("\n")
}

// dirChildren returns the ConceptIDs of concepts directly in dir and the names
// of dir's immediate subdirectories, both sorted.
func (b *Bundle) dirChildren(dir string) (concepts []ConceptID, subdirs []string) {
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
	slices.Sort(concepts)
	slices.Sort(subdirs)
	return concepts, subdirs
}

// subdirDescription resolves a subdirectory's description for the index (§8),
// using a deterministic precedence: (1) a concept inside the subdir whose leaf
// name matches the subdir name; else (2) the lexically-first concept in the
// subdir; else "".
func (b *Bundle) subdirDescription(dir, sub string) string {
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
	slices.Sort(inSub)
	// (1) leaf name equals subdir name.
	for _, id := range inSub {
		if leaf(string(id)) == sub {
			return b.Concepts[id].Description()
		}
	}
	// (2) lexically-first concept in the subdir.
	return b.Concepts[inSub[0]].Description()
}
