package okf

import (
	"regexp"
	"slices"
	"strings"
)

// refDef matches a reference-style link definition, "[label]: target". A label
// that starts with "^" is a footnote, not a link (§4.2).
var refDef = regexp.MustCompile(`^ {0,3}\[([^\]^][^\]]*)\]:\s*(\S.*)`)

// citationsHeading matches a "Citations" section heading at any level, with or
// without closing hashes: the v0.1 citation list (Appendix B.1).
var citationsHeading = regexp.MustCompile(`(?i)^#{1,6}\s+citations\s*#*\s*$`)

// atxHeadingLevel reports the ATX heading level (1-6) of a line, if it is one.
func atxHeadingLevel(line string) (int, bool) {
	line = strings.TrimLeft(line, " ")
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n == 0 || n > 6 || n >= len(line) || line[n] != ' ' {
		return 0, false
	}
	return n, true
}

// fenceState tracks whether a line-by-line scan is inside a CommonMark fenced
// code block, recording the opening delimiter character ('`' or '~') and run
// length so a shorter or mismatched fence inside the block does not close it.
type fenceState struct {
	char byte
	n    int
}

// active reports whether the scanner is currently inside a fenced code block.
func (f *fenceState) active() bool { return f.n > 0 }

// update processes line and reports whether line is a fence delimiter (opening
// or closing). Heading and link detection is suspended inside a fence.
func (f *fenceState) update(line string) bool {
	s := strings.TrimLeft(line, " \t")
	if len(s) < 3 || (s[0] != '`' && s[0] != '~') {
		return false
	}
	ch := s[0]
	n := 0
	for n < len(s) && s[n] == ch {
		n++
	}
	if n < 3 {
		return false
	}
	rest := strings.TrimRight(s[n:], " \t\r")
	if f.n == 0 {
		// CommonMark: backtick fence info strings cannot contain backticks.
		if ch == '`' && strings.ContainsRune(rest, '`') {
			return false
		}
		f.char = ch
		f.n = n
		return true
	}
	if ch == f.char && n >= f.n && rest == "" {
		f.char = 0
		f.n = 0
		return true
	}
	return false
}

// bodyLinkTargets returns every Markdown link target in body, in
// first-appearance order (§6.1). Inline links and reference-style links (full
// "[text][label]", collapsed "[label][]", and shortcut "[label]" forms whose
// label has a definition) count. Images, inline code spans, and links inside
// fenced code blocks do not. When legacy is set, links under a Citations
// heading are also excluded (Appendix B.1).
func bodyLinkTargets(body string, legacy bool) []string {
	lines := strings.Split(body, "\n")
	defs := refDefs(lines)
	var targets []string
	inCitations := false
	citationsLevel := 0
	var fence fenceState
	for _, line := range lines {
		if fence.update(line) || fence.active() {
			continue
		}
		if level, ok := atxHeadingLevel(line); ok {
			if legacy && citationsHeading.MatchString(strings.TrimRight(line, " \t\r")) {
				inCitations = true
				citationsLevel = level
				continue
			}
			if inCitations && level <= citationsLevel {
				inCitations = false
			}
		}
		if inCitations || refDef.MatchString(line) {
			continue
		}
		targets = append(targets, lineLinkTargets(line, defs)...)
	}
	return slices.Clip(targets)
}

// refDefs collects the reference-style link definitions in lines, outside
// fenced code, keyed by case-folded label. The first definition of a label
// wins, as in CommonMark.
func refDefs(lines []string) map[string]string {
	defs := make(map[string]string)
	var fence fenceState
	for _, line := range lines {
		if fence.update(line) || fence.active() {
			continue
		}
		if m := refDef.FindStringSubmatch(line); m != nil {
			label := foldLabel(m[1])
			if _, ok := defs[label]; !ok {
				defs[label] = linkTarget(m[2])
			}
		}
	}
	return defs
}

// foldLabel normalizes a reference label for matching: case-folded, with runs
// of white space collapsed.
func foldLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

type byteSpan struct {
	start, end int
}

// inlineCodeSpans returns the non-overlapping [start, end) ranges of CommonMark
// inline code spans in line in strictly linear time.
func inlineCodeSpans(line string) []byteSpan {
	if strings.IndexByte(line, '`') < 0 {
		return nil
	}
	type btRun struct {
		pos int
		n   int
	}
	var runs []btRun
	byLen := make(map[int][]int)
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		start := i
		for i < len(line) && line[i] == '`' {
			i++
		}
		n := i - start
		byLen[n] = append(byLen[n], len(runs))
		runs = append(runs, btRun{pos: start, n: n})
	}
	var spans []byteSpan
	cur := 0
	for idx, r := range runs {
		if r.pos < cur {
			continue
		}
		q := byLen[r.n]
		for len(q) > 0 && q[0] <= idx {
			q = q[1:]
		}
		byLen[r.n] = q
		if len(q) == 0 {
			continue
		}
		closeRun := runs[q[0]]
		byLen[r.n] = q[1:]
		end := closeRun.pos + closeRun.n
		spans = append(spans, byteSpan{start: r.pos, end: end})
		cur = end
	}
	return spans
}

// lineLinkTargets returns the link targets on one line, inline and
// reference-style, in order of position. It runs in O(len(line)) time and
// ignores inline code spans.
func lineLinkTargets(line string, defs map[string]string) []string {
	if strings.IndexByte(line, '[') < 0 {
		return nil
	}
	codeSpans := inlineCodeSpans(line)
	cs := 0
	skipCode := func(pos int) (int, bool) {
		for cs < len(codeSpans) && codeSpans[cs].end <= pos {
			cs++
		}
		if cs < len(codeSpans) && codeSpans[cs].start <= pos && pos < codeSpans[cs].end {
			return codeSpans[cs].end, true
		}
		return pos, false
	}

	var out []string
	noCloseParen := false
	for i := 0; i < len(line); {
		if next, skipped := skipCode(i); skipped {
			i = next
			continue
		}
		if line[i] != '[' {
			i++
			continue
		}
		image := i > 0 && line[i-1] == '!'
		j := i + 1
		for j < len(line) {
			if next, skipped := skipCode(j); skipped {
				j = next
				continue
			}
			if line[j] == ']' || line[j] == '[' {
				break
			}
			j++
		}
		if j >= len(line) {
			break
		}
		if line[j] == '[' {
			i = j
			continue
		}
		text := line[i+1 : j]
		next := byte(0)
		if j+1 < len(line) {
			next = line[j+1]
		}
		switch next {
		case '(':
			if noCloseParen {
				i = j + 1
				continue
			}
			k := findLinkCloseParen(line, j+2)
			if k < 0 {
				noCloseParen = true
				i = j + 1
				continue
			}
			if !image {
				if t := linkTarget(line[j+2 : k]); t != "" {
					out = append(out, t)
				}
			}
			i = k + 1
		case '[':
			k := j + 2
			for k < len(line) && line[k] != ']' && line[k] != '[' {
				k++
			}
			if k < len(line) && line[k] == ']' {
				label := line[j+2 : k]
				if label == "" {
					label = text
				}
				if !image && !strings.HasPrefix(label, "^") {
					if t, ok := defs[foldLabel(label)]; ok && t != "" {
						out = append(out, t)
					}
				}
				i = k + 1
			} else {
				i = j + 1
			}
		case ':':
			i = j + 1
		default:
			if !image && !strings.HasPrefix(text, "^") {
				if t, ok := defs[foldLabel(text)]; ok && t != "" {
					out = append(out, t)
				}
			}
			i = j + 1
		}
	}
	return out
}

// findLinkCloseParen returns the index of the ')' closing an inline link target
// starting at start, or -1 if none exists. An angle-bracketed <destination>
// may contain spaces or parentheses before its closing '>'.
func findLinkCloseParen(line string, start int) int {
	k := start
	for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
		k++
	}
	if k < len(line) && line[k] == '<' {
		if end := strings.IndexByte(line[k+1:], '>'); end >= 0 {
			k += 1 + end + 1
		}
	}
	if end := strings.IndexByte(line[k:], ')'); end >= 0 {
		return k + end
	}
	return -1
}

// linkTarget extracts the bare target from a Markdown link's parenthesized run,
// unwrapping an angle-bracketed <target> before dropping an optional title
// (the "title" in [x](/p.md "title")) and surrounding whitespace.
func linkTarget(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "<") {
		if end := strings.IndexByte(raw[1:], '>'); end >= 0 {
			return strings.TrimSpace(raw[1 : 1+end])
		}
	}
	if i := strings.IndexAny(raw, " \t"); i >= 0 {
		raw = strings.TrimSpace(raw[:i])
	}
	return raw
}
