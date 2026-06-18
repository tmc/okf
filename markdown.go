package okf

import (
	"regexp"
	"slices"
	"strings"
)

// mdLink matches a markdown link or image: an optional leading "!" (capture 1,
// marking an image embed ![alt](src)), then [text], then the parenthesized
// target run (capture 2). Go's RE2 has no look-behind, so the "!" is captured
// rather than excluded, and bodyLinkTargets drops image matches. The target run
// may include a title (e.g. /p.md "Title"); linkTarget strips it.
var mdLink = regexp.MustCompile(`(!?)\[[^\]]*\]\(([^)]+)\)`)

// citationsHeading matches a "Citations" section heading at any level, with or
// without ATX closing hashes. OKF §8 says citations SHOULD be under
// "# Citations"; §9 requires tolerating variation, so this keys on the heading
// text, not its depth, and tolerates a trailing "###".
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
// (``` or ~~~). Heading and link detection is suspended inside a fence so a
// heading- or link-shaped line of code (common in OKF's code-heavy bodies, §4.2)
// is not mistaken for real markdown.
func isFenceDelimiter(line string) bool {
	line = strings.TrimLeft(line, " \t")
	return strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~")
}

// bodyLinkTargets returns every standard markdown link target in body, in
// first-appearance order, excluding links under a Citations heading (§8) and
// links inside fenced code blocks (§4.2).
func bodyLinkTargets(body string) []string {
	var targets []string
	inCitations := false
	citationsLevel := 0
	inFence := false
	for line := range strings.SplitSeq(body, "\n") {
		if isFenceDelimiter(line) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if level, ok := atxHeadingLevel(line); ok {
			if citationsHeading.MatchString(strings.TrimRight(line, " \t\r")) {
				inCitations = true
				citationsLevel = level
				continue
			}
			if inCitations && level <= citationsLevel {
				inCitations = false
			}
		}
		if inCitations {
			continue
		}
		for _, m := range mdLink.FindAllStringSubmatch(line, -1) {
			if m[1] == "!" {
				continue // image embed ![alt](src), not a §5 graph edge
			}
			if t := linkTarget(m[2]); t != "" {
				targets = append(targets, t)
			}
		}
	}
	return slices.Clip(targets)
}

// linkTarget extracts the bare target from a markdown link's parenthesized run,
// dropping an optional title (the "title" in [x](/p.md "title")) and surrounding
// whitespace, and unwrapping an angle-bracketed <target>.
func linkTarget(raw string) string {
	raw = strings.TrimSpace(raw)
	// A title is whitespace-separated and quoted; cut at the first unquoted space.
	if i := strings.IndexAny(raw, " \t"); i >= 0 {
		raw = strings.TrimSpace(raw[:i])
	}
	raw = strings.TrimPrefix(raw, "<")
	raw = strings.TrimSuffix(raw, ">")
	return strings.TrimSpace(raw)
}
