package okf

import (
	"regexp"
	"slices"
	"strings"
)

// mdLink matches an inline Markdown link or image: an optional leading "!"
// (capture 1, marking an image), then [text], then the parenthesized target run
// (capture 2). RE2 has no look-behind, so the "!" is captured, and
// bodyLinkTargets drops images. The target run may include a title; linkTarget
// strips it.
var mdLink = regexp.MustCompile(`(!?)\[[^\]]*\]\(([^)]+)\)`)

// refDef matches a reference-style link definition, "[label]: target". A label
// that starts with "^" is a footnote, not a link (§4.2).
var refDef = regexp.MustCompile(`^ {0,3}\[([^\]^][^\]]*)\]:\s*(\S+)`)

// bracket matches a bracketed run, a candidate reference-style link.
var bracket = regexp.MustCompile(`\[([^\]]*)\]`)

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

// isFenceDelimiter reports whether a line opens or closes a fenced code block
// (``` or ~~~). Heading and link detection is suspended inside a fence.
func isFenceDelimiter(line string) bool {
	line = strings.TrimLeft(line, " \t")
	return strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~")
}

// bodyLinkTargets returns every Markdown link target in body, in
// first-appearance order (§6.1). Inline links and reference-style links (full
// "[text][label]", collapsed "[label][]", and shortcut "[label]" forms whose
// label has a definition) count. Images and links inside fenced code blocks do
// not. When legacy is set, links under a Citations heading are also excluded
// (Appendix B.1).
func bodyLinkTargets(body string, legacy bool) []string {
	lines := strings.Split(body, "\n")
	defs := refDefs(lines)
	var targets []string
	inCitations := false
	citationsLevel := 0
	inFence := false
	for _, line := range lines {
		if isFenceDelimiter(line) {
			inFence = !inFence
			continue
		}
		if inFence {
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
	inFence := false
	for _, line := range lines {
		if isFenceDelimiter(line) {
			inFence = !inFence
			continue
		}
		if inFence {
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

// lineLinkTargets returns the link targets on one line, inline and
// reference-style, in order of position.
func lineLinkTargets(line string, defs map[string]string) []string {
	type hit struct {
		pos    int
		target string
	}
	var hits []hit
	inline := mdLink.FindAllStringSubmatchIndex(line, -1)
	covered := func(i int) bool {
		for _, m := range inline {
			if m[0] <= i && i < m[1] {
				return true
			}
		}
		return false
	}
	for _, m := range inline {
		if m[3] > m[2] { // "!" captured: an image
			continue
		}
		if t := linkTarget(line[m[4]:m[5]]); t != "" {
			hits = append(hits, hit{m[0], t})
		}
	}
	brackets := bracket.FindAllStringSubmatchIndex(line, -1)
	for i := 0; i < len(brackets); i++ {
		m := brackets[i]
		if covered(m[0]) {
			continue
		}
		label := line[m[2]:m[3]]
		image := m[0] > 0 && line[m[0]-1] == '!'
		next := byte(0)
		if m[1] < len(line) {
			next = line[m[1]]
		}
		switch {
		case next == '[' && i+1 < len(brackets) && brackets[i+1][0] == m[1]:
			// Full "[text][label]" or collapsed "[label][]".
			if l := line[brackets[i+1][2]:brackets[i+1][3]]; l != "" {
				label = l
			}
			i++
		case next == '(' || next == ':':
			continue
		}
		if image || strings.HasPrefix(label, "^") {
			continue
		}
		if t, ok := defs[foldLabel(label)]; ok && t != "" {
			hits = append(hits, hit{m[0], t})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return a.pos - b.pos })
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.target
	}
	return out
}

// linkTarget extracts the bare target from a Markdown link's parenthesized run,
// dropping an optional title (the "title" in [x](/p.md "title")) and surrounding
// whitespace, and unwrapping an angle-bracketed <target>.
func linkTarget(raw string) string {
	raw = strings.TrimSpace(raw)
	if i := strings.IndexAny(raw, " \t"); i >= 0 {
		raw = strings.TrimSpace(raw[:i])
	}
	raw = strings.TrimPrefix(raw, "<")
	raw = strings.TrimSuffix(raw, ">")
	return strings.TrimSpace(raw)
}
