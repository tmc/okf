package okf

import (
	"regexp"
	"sort"
	"strings"
)

// Severity classifies a lint [Issue]. The §9 conformance rules are errors;
// everything else OKF tells consumers to tolerate is a warning.
type Severity string

const (
	// SeverityError marks a §9 conformance violation: the bundle is not
	// conformant. Named SeverityError, not Error, so it does not read as the
	// error interface at call sites (if is.Severity == okf.SeverityError).
	SeverityError Severity = "error"
	// SeverityWarning marks soft guidance: the bundle is still conformant (§9).
	SeverityWarning Severity = "warning"
)

// An Issue is a single finding from [Lint].
type Issue struct {
	File     string   // bundle-relative file the issue concerns
	Rule     string   // short rule identifier, e.g. "type-required"
	Detail   string   // human-readable explanation
	Severity Severity // SeverityError fails conformance; SeverityWarning is soft guidance
}

// Lint checks a bundle against the OKF v0.1 conformance rules (§9) and returns
// every issue found, sorted by file then rule for deterministic output.
//
// Hard rules (Severity Error, a non-conformant bundle):
//
//  1. Every non-reserved .md file has a parseable YAML frontmatter block.
//  2. Every such block has a non-empty type (§4.1).
//  3. A present index.md/log.md follows §6/§7 structure (no frontmatter in a
//     non-root index except okf_version; ## YYYY-MM-DD date headings in a log).
//
// Soft guidance (Severity Warning, never fails conformance per §9): a missing
// title, a broken cross-link, an unrecognized okf_version, and a link whose
// casing differs from its target's on-disk casing.
func Lint(b *Bundle) []Issue {
	var issues []Issue

	for _, id := range b.IDs() {
		c := b.Concepts[id]
		file := string(id) + ".md"

		// Rule 1: a present, parseable YAML frontmatter block (§9). A present but
		// empty or non-mapping block is "parseable" — its real defect is rule 2.
		if !c.hadFrontmatter || !c.parseable {
			issues = append(issues, Issue{file, "frontmatter-parse", "missing or unparseable YAML frontmatter block", SeverityError})
			continue
		}

		// Rule 2: non-empty type.
		if strings.TrimSpace(c.Type()) == "" {
			issues = append(issues, Issue{file, "type-required", "frontmatter has no non-empty 'type' field", SeverityError})
		}

		// Soft: recommended title (§4.1).
		if strings.TrimSpace(c.Title()) == "" {
			issues = append(issues, Issue{file, "title-missing", "concept has no 'title' (recommended)", SeverityWarning})
		}

		// Soft: broken cross-links and casing mismatches (§5/§9).
		issues = append(issues, b.linkIssues(id, c)...)
	}

	// Rule 3: reserved files.
	for _, path := range sortedReservedPaths(b) {
		issues = append(issues, b.reservedIssues(b.Reserved[path])...)
	}

	// Soft: okf_version recognition (§11).
	if b.Version != "" && b.Version != Version {
		issues = append(issues, Issue{"index.md", "okf-version", "declared okf_version " + b.Version + " is not recognized (this tool implements " + Version + "); attempting best-effort consumption", SeverityWarning})
	}

	sortIssues(issues)
	return issues
}

// Conformant reports whether a set of issues contains no §9 violations.
func Conformant(issues []Issue) bool {
	for _, i := range issues {
		if i.Severity == SeverityError {
			return false
		}
	}
	return true
}

// linkIssues reports broken §5 links and casing mismatches in a concept's body.
func (b *Bundle) linkIssues(id ConceptID, c *Concept) []Issue {
	var issues []Issue
	file := string(id) + ".md"
	seen := make(map[ConceptID]bool)
	for _, target := range bodyLinkTargets(c.Body) {
		resolved, ok := resolveID(id, target)
		if !ok || seen[resolved] {
			continue
		}
		seen[resolved] = true

		match, found := b.matchFold(resolved)
		switch {
		case !found:
			issues = append(issues, Issue{file, "broken-link", "link to '" + string(resolved) + "' has no target concept (tolerated, §9)", SeverityWarning})
		case match != resolved:
			issues = append(issues, Issue{file, "link-case", "link '" + string(resolved) + "' differs in casing from target '" + string(match) + "' (collides on case-insensitive filesystems)", SeverityWarning})
		}
	}
	return issues
}

// reservedIssues validates a present index.md or log.md (§6/§7).
func (b *Bundle) reservedIssues(rf *ReservedFile) []Issue {
	if rf == nil {
		return nil
	}
	switch rf.Name {
	case "index.md":
		return lintIndex(rf)
	case "log.md":
		return lintLog(rf)
	}
	return nil
}

// lintIndex enforces §6: an index.md contains no frontmatter, except the root
// index which may declare okf_version (§11).
func lintIndex(rf *ReservedFile) []Issue {
	// Key on the fence, not the parsed node: a non-mapping or malformed block
	// (e.g. "---\n- a\n---") leaves Frontmatter nil yet is still illegal
	// frontmatter for a non-root index.
	if !rf.hasFence {
		return nil
	}
	if !rf.Root {
		return []Issue{{rf.Path, "index-frontmatter", "non-root index.md must not contain frontmatter (§6)", SeverityError}}
	}
	// Root index: a fence is permitted but must be a mapping declaring only
	// okf_version (§11).
	if rf.Frontmatter == nil {
		return []Issue{{rf.Path, "index-frontmatter", "root index.md frontmatter must be a mapping declaring okf_version (§11)", SeverityError}}
	}
	for i := 0; i+1 < len(rf.Frontmatter.Content); i += 2 {
		if key := rf.Frontmatter.Content[i].Value; key != fieldOKFVersion {
			return []Issue{{rf.Path, "index-frontmatter", "root index.md frontmatter may only declare okf_version (§11), found '" + key + "'", SeverityError}}
		}
	}
	return nil
}

// lintLog enforces §7: a log's date-group headings use the ## YYYY-MM-DD form.
//
// §7 mandates that form but does not forbid other ## subheadings in a log, and
// §9's permissive model says consumers should not reject over soft structure. So
// a ## heading that is clearly meant as a date (it begins with a digit) but is
// malformed is an Error; any other ## heading is left alone.
func lintLog(rf *ReservedFile) []Issue {
	var issues []Issue
	if rf.hasFence {
		issues = append(issues, Issue{rf.Path, "log-frontmatter", "log.md must not contain frontmatter (§7)", SeverityError})
	}
	for line := range strings.SplitSeq(rf.Body, "\n") {
		after, ok := strings.CutPrefix(strings.TrimRight(line, " \t\r"), "## ")
		if !ok {
			continue
		}
		date := strings.TrimSpace(after)
		if looksLikeDate(date) && !isISODate(date) {
			issues = append(issues, Issue{rf.Path, "log-date", "log date heading '" + date + "' is not ## YYYY-MM-DD (§7)", SeverityError})
		}
	}
	return issues
}

// looksLikeDate reports whether a heading is plausibly a malformed date group —
// a near-ISO date a producer got slightly wrong — as opposed to a prose
// subheading such as "## Notes" or a numbered/year heading such as "## 1.
// Summary" or "## 2026 Roadmap". It requires a digit-separated triple
// (e.g. 2026/5/28 or 2026.05.28), so only genuine date attempts are flagged for
// the §7 ## YYYY-MM-DD rule; everything else is left alone (§9 permissiveness).
func looksLikeDate(s string) bool {
	return dateLikeHeading.MatchString(s)
}

// dateLikeHeading matches a heading shaped like a date with any common separator
// (digits-sep-digits-sep-digits), used to distinguish a malformed date group
// from ordinary prose. The ISO form is the strict subset isISODate accepts.
var dateLikeHeading = regexp.MustCompile(`^[0-9]{2,4}[-/.][0-9]{1,2}[-/.][0-9]{1,2}$`)

// isISODate reports whether s is a YYYY-MM-DD date.
func isISODate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i, ch := range s {
		if i == 4 || i == 7 {
			continue
		}
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

// sortedReservedPaths returns the bundle's reserved-file paths in lexical order.
func sortedReservedPaths(b *Bundle) []string {
	paths := make([]string, 0, len(b.Reserved))
	for p := range b.Reserved {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// String renders an issue as one line: "file: [severity] rule: detail".
func (i Issue) String() string {
	return i.File + ": [" + string(i.Severity) + "] " + i.Rule + ": " + i.Detail
}

// sortIssues orders issues by file, then rule, then detail, for stable output.
func sortIssues(issues []Issue) {
	sort.SliceStable(issues, func(i, j int) bool {
		a, b := issues[i], issues[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		return a.Detail < b.Detail
	})
}
