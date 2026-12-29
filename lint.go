package okf

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Severity classifies a lint [Issue]. A violation of the §11.1 bundle
// conformance rules is an error; every case that §11.2 tells consumers to
// accept is a warning.
type Severity string

const (
	// SeverityError marks a §11.1 conformance violation: the bundle is not
	// conformant.
	SeverityError Severity = "error"
	// SeverityWarning marks a finding that leaves the bundle conformant.
	SeverityWarning Severity = "warning"
)

// An Issue is a single finding from [Lint].
type Issue struct {
	File     string   // bundle-relative file the issue concerns
	Rule     string   // short rule identifier, e.g. "frontmatter-parse"
	Detail   string   // human-readable explanation
	Severity Severity // SeverityError fails conformance; SeverityWarning does not
}

// Lint checks a bundle against OKF v0.3 and returns every issue found, sorted
// by file, rule, and detail.
//
// Errors (the bundle is not conformant, §11.1):
//
//   - frontmatter-parse: a .md file's frontmatter does not parse as a YAML
//     mapping (§4).
//   - index-frontmatter: a non-root index.md has frontmatter, or the root
//     index.md frontmatter is not a mapping (§8, §8.1).
//   - log-frontmatter, log-date: a log.md has frontmatter or a date heading
//     that is not YYYY-MM-DD (§9).
//
// Warnings (the bundle stays conformant, §11.2):
//
//   - frontmatter-missing, type-required: a .md file that is not a concept
//     because it has no frontmatter or no type (§3.2 rule 2).
//   - duplicate-key: a concept's frontmatter repeats a top-level YAML key (§4).
//   - title-missing: a concept has no title.
//   - broken-link, link-case: a link to a concept that is not in the bundle,
//     possibly because of a case difference (§6, §6.1).
//   - empty-value: a defined key is null, "", or [] (§11.2 rule 1).
//   - not-a-list: a list field holds one item without a list (§11.2 rule 2).
//   - entry-missing-key: a family entry lacks a required key and is ignored
//     (§11.2 rule 3).
//   - status-unknown: status is outside its vocabulary (§5.4, §11.2 rule 4).
//   - timestamp, actor: a malformed timestamp (§5) or actor (§7).
//   - superseded-by: superseded_by without status deprecated, or not naming a
//     concept (§5.4).
//   - not-attestable: an Attested Computation without a runtime, an attester,
//     or a computation (§10.2, §10.3).
//   - okf-version, okf-version-missing, okf-version-unquoted: the root
//     okf_version is unknown, absent, or not a quoted string (§8.1, §12).
func Lint(b *Bundle) []Issue {
	if b == nil {
		return nil
	}
	var issues []Issue
	for _, id := range b.IDs() {
		issues = append(issues, b.conceptIssues(id, b.Concepts[id])...)
	}
	for _, rel := range sortedKeys(b.Skipped) {
		issues = append(issues, skippedIssues(rel, b.Skipped[rel])...)
	}
	for _, rel := range sortedKeys(b.Reserved) {
		issues = append(issues, reservedIssues(b.Reserved[rel])...)
	}
	issues = append(issues, versionIssues(b)...)
	sortIssues(issues)
	return issues
}

// Conformant reports whether a set of issues contains no §11.1 violations.
func Conformant(issues []Issue) bool {
	for _, i := range issues {
		if i.Severity == SeverityError {
			return false
		}
	}
	return true
}

// skippedIssues reports a .md file that is not a concept (§3.2 rule 2). A
// frontmatter block that does not parse as a mapping is a conformance error
// (§11.1 rule 1) wherever it occurs.
func skippedIssues(rel string, c *Concept) []Issue {
	switch {
	case c.fm == nil:
		return []Issue{{rel, "frontmatter-missing", "no frontmatter, so not a concept (§3.2)", SeverityWarning}}
	case !c.fm.mapping():
		return []Issue{{rel, "frontmatter-parse", "frontmatter does not parse as a YAML mapping (§4, §11.1)", SeverityError}}
	}
	return []Issue{{rel, "type-required", "frontmatter has no non-empty 'type', so not a concept (§3.2)", SeverityWarning}}
}

// conceptIssues reports the warnings for one concept.
func (b *Bundle) conceptIssues(id ConceptID, c *Concept) []Issue {
	file := string(id) + ".md"
	var issues []Issue
	warn := func(rule, format string, args ...any) {
		issues = append(issues, Issue{file, rule, fmt.Sprintf(format, args...), SeverityWarning})
	}
	n := c.node()

	if isMapping(n) {
		seenKey := make(map[string]bool, len(n.Content)/2)
		reported := make(map[string]bool)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if seenKey[k] && !reported[k] {
				reported[k] = true
				warn("duplicate-key", "frontmatter has duplicate key %q (§4)", k)
			}
			seenKey[k] = true
		}
	}
	if strings.TrimSpace(c.Title()) == "" {
		warn("title-missing", "concept has no 'title'")
	}
	for _, key := range definedKeys {
		if v := getField(n, key); v != nil && isAbsent(v) {
			warn("empty-value", "'%s' is empty; read as absent (§11.2)", key)
		}
	}
	for _, key := range []string{fieldTags, fieldSources, fieldParameters} {
		if v := getField(n, key); v != nil && !isAbsent(v) && v.Kind != yaml.SequenceNode {
			warn("not-a-list", "'%s' is one item, not a list; read as a list of one (§11.2)", key)
		}
	}
	lintFamilies(n, warn)

	status := c.Status()
	switch status {
	case StatusDraft, StatusStable, StatusDeprecated:
	default:
		warn("status-unknown", "status %q is not draft, stable, or deprecated; not current (§5.4)", status)
	}
	if v := c.SupersededBy(); v != "" {
		if status != StatusDeprecated {
			warn("superseded-by", "superseded_by has a meaning only with status deprecated (§5.4)")
		} else if _, ok := b.supersededBy(id, c); !ok {
			warn("superseded-by", "superseded_by %q does not name a concept in the bundle (§5.4)", v)
		}
	}
	if c.Type() == TypeAttestedComputation && !b.Attestable(id) {
		warn("not-attestable", "%s", attestReason(b, id, c))
	}
	issues = append(issues, b.linkIssues(id, c)...)
	return issues
}

// definedKeys are the top-level keys this specification defines, other than
// type, whose empty values §11.2 rule 1 reads as absent.
var definedKeys = []string{
	fieldTitle, fieldDescription, fieldResource, fieldTags, fieldSources,
	fieldUsageWindow, fieldGenerated, fieldVerified, fieldStatus,
	fieldSupersededBy, fieldStaleAfter, fieldRuntime, fieldParameters,
	fieldComputation, fieldExecutor, fieldAttester,
}

// lintFamilies reports malformed entries of the provenance, trust, lifecycle,
// and computation families (§5, §10.2).
func lintFamilies(n *yaml.Node, warn func(rule, format string, args ...any)) {
	checkTime := func(key string, v *yaml.Node) {
		if isAbsent(v) {
			return
		}
		if _, err := timestampNode(v); err != nil {
			warn("timestamp", "%s %q is not an RFC 3339 date-time with offset or full-date (§5)", key, scalarValue(v))
		}
	}
	checkActor := func(key string, v *yaml.Node) {
		if a := Actor(scalarValue(v)); a != "" && !a.Valid() {
			warn("actor", "%s %q is not <producer>/<version> or <scheme>:<id> (§7)", key, a)
		}
	}
	checkWindow := func(key string, w *yaml.Node) {
		if isMapping(w) {
			checkTime(key+".from", getField(w, "from"))
			checkTime(key+".to", getField(w, "to"))
		}
	}

	if g := getField(n, fieldGenerated); !isAbsent(g) {
		if !isMapping(g) || scalarValue(getField(g, "by")) == "" {
			warn("entry-missing-key", "generated has no 'by'; ignored (§5.2)")
		} else {
			checkActor("generated.by", getField(g, "by"))
			checkTime("generated.at", getField(g, "at"))
		}
	}
	for i, ev := range listItems(getField(n, fieldVerified)) {
		key := fmt.Sprintf("verified[%d]", i)
		if !isMapping(ev) || scalarValue(getField(ev, "by")) == "" || isAbsent(getField(ev, "at")) {
			warn("entry-missing-key", "%s needs both 'by' and 'at'; ignored (§5.2)", key)
			continue
		}
		checkActor(key+".by", getField(ev, "by"))
		checkTime(key+".at", getField(ev, "at"))
	}
	for i, s := range listItems(getField(n, fieldSources)) {
		key := fmt.Sprintf("sources[%d]", i)
		if !isMapping(s) || scalarValue(getField(s, fieldResource)) == "" {
			warn("entry-missing-key", "%s has no 'resource'; ignored (§5.1)", key)
			continue
		}
		checkActor(key+".author", getField(s, "author"))
		checkTime(key+".last_modified", getField(s, "last_modified"))
		checkWindow(key+".usage_window", getField(s, fieldUsageWindow))
	}
	checkWindow(fieldUsageWindow, getField(n, fieldUsageWindow))
	checkTime(fieldStaleAfter, getField(n, fieldStaleAfter))
	for i, p := range listItems(getField(n, fieldParameters)) {
		if !isMapping(p) || scalarValue(getField(p, "name")) == "" || scalarValue(getField(p, "type")) == "" {
			warn("entry-missing-key", "parameters[%d] needs both 'name' and 'type'; ignored (§10.2)", i)
		}
	}
}

// attestReason explains why an Attested Computation is not attestable.
func attestReason(b *Bundle, id ConceptID, c *Concept) string {
	switch {
	case c.scalar(fieldRuntime) == "":
		return "Attested Computation has no 'runtime' (§10.2)"
	case scalarValue(getField(getField(c.node(), fieldAttester), fieldResource)) == "":
		return "Attested Computation has no 'attester.resource' (§10.2)"
	case c.scalar(fieldComputation) != "":
		return fmt.Sprintf("computation %q is not a file in the bundle (§10.3)", c.scalar(fieldComputation))
	}
	return "no fenced code block in the Computation section (§10.3)"
}

// linkIssues reports links to concepts that are not in the bundle.
func (b *Bundle) linkIssues(id ConceptID, c *Concept) []Issue {
	var issues []Issue
	file := string(id) + ".md"
	seen := make(map[ConceptID]bool)
	for _, target := range bodyLinkTargets(c.Body, profileFor(b.Version).excludeCitations) {
		resolved, ok := b.Resolve(id, target)
		if !ok || seen[resolved] || b.Concepts[resolved] != nil || b.exists(string(resolved)+".md") {
			continue
		}
		seen[resolved] = true
		if match, found := b.matchFold(resolved); found {
			detail := "link '" + string(resolved) + "' differs only in case from concept '" + string(match) + "'; paths are case-sensitive (§6)"
			if b.Concepts[match] == nil {
				detail = "link '" + string(resolved) + "' differs only in case from Markdown file '" + string(match) + ".md'; paths are case-sensitive (§6)"
			}
			issues = append(issues, Issue{file, "link-case", detail, SeverityWarning})
			continue
		}
		issues = append(issues, Issue{file, "broken-link", "link to '" + string(resolved) + "' has no target concept (accepted, §6.1)", SeverityWarning})
	}
	return issues
}

// reservedIssues validates a present index.md or log.md (§8, §9).
func reservedIssues(rf *ReservedFile) []Issue {
	switch rf.Name {
	case "index.md":
		return lintIndex(rf)
	case "log.md":
		return lintLog(rf)
	}
	return nil
}

// lintIndex enforces §8: an index.md in a subdirectory has no frontmatter, and
// the bundle-root index.md may have frontmatter that is a mapping (§8.1). Any
// key is permitted there, extension keys included.
func lintIndex(rf *ReservedFile) []Issue {
	switch {
	case rf.fm == nil:
		return nil
	case !rf.Root:
		return []Issue{{rf.Path, "index-frontmatter", "index.md in a subdirectory must not have frontmatter (§8)", SeverityError}}
	case !rf.fm.mapping():
		return []Issue{{rf.Path, "index-frontmatter", "bundle-root index.md frontmatter does not parse as a YAML mapping (§8.1)", SeverityError}}
	}
	return nil
}

// versionIssues reports on the okf_version of the bundle-root index.md
// (§8.1, §12).
func versionIssues(b *Bundle) []Issue {
	rf := b.Index()
	if rf == nil || rf.node() == nil || isAbsent(getField(rf.node(), fieldOKFVersion)) {
		return []Issue{{"index.md", "okf-version-missing", "bundle-root index.md does not declare okf_version (§8.1)", SeverityWarning}}
	}
	v := getField(rf.node(), fieldOKFVersion)
	var issues []Issue
	if v.Kind == yaml.ScalarNode && v.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) == 0 {
		issues = append(issues, Issue{"index.md", "okf-version-unquoted", "okf_version should be a quoted string, e.g. okf_version: \"0.3\" (§4, §8.1)", SeverityWarning})
	}
	if !profileFor(b.Version).known {
		issues = append(issues, Issue{"index.md", "okf-version", fmt.Sprintf("okf_version %q is not one of %s; read best-effort with v%s rules (§12)", b.Version, strings.Join(supportedVersions, ", "), Version), SeverityWarning})
	}
	return issues
}

// lintLog enforces §9: a log.md has no frontmatter, and its date headings use
// the YYYY-MM-DD form.
//
// §9 does not forbid other ## subheadings in a log, so a ## heading that is
// shaped like a date but is not YYYY-MM-DD is an error, and any other ##
// heading is left alone.
func lintLog(rf *ReservedFile) []Issue {
	var issues []Issue
	if rf.fm != nil {
		issues = append(issues, Issue{rf.Path, "log-frontmatter", "log.md must not have frontmatter (§9)", SeverityError})
	}
	for line := range strings.SplitSeq(rf.Body, "\n") {
		after, ok := strings.CutPrefix(strings.TrimRight(line, " \t\r"), "## ")
		if !ok {
			continue
		}
		date := strings.TrimSpace(after)
		if looksLikeDate(date) && !isISODate(date) {
			issues = append(issues, Issue{rf.Path, "log-date", "log date heading '" + date + "' is not ## YYYY-MM-DD (§9)", SeverityError})
		}
	}
	return issues
}

// looksLikeDate reports whether a heading is plausibly a malformed date group,
// a digit-separated triple such as 2026/5/28 or 2026.05.28, as opposed to a
// prose subheading such as "## Notes" or "## 2026 Roadmap".
func looksLikeDate(s string) bool {
	return dateLikeHeading.MatchString(s)
}

// dateLikeHeading matches a heading shaped like a date with any common
// separator.
var dateLikeHeading = regexp.MustCompile(`^[0-9]{2,4}[-/.][0-9]{1,2}[-/.][0-9]{1,2}$`)

// isISODate reports whether s is a YYYY-MM-DD date that exists in the
// calendar, so that 2026-13-99 is rejected.
func isISODate(s string) bool {
	if len(s) != 10 {
		return false
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

// sortedKeys returns the keys of m in lexical order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// String renders an issue as one line: "file: [severity] rule: detail".
func (i Issue) String() string {
	return i.File + ": [" + string(i.Severity) + "] " + i.Rule + ": " + i.Detail
}

// sortIssues orders issues by file, then rule, then detail, for stable output.
func sortIssues(issues []Issue) {
	slices.SortStableFunc(issues, func(a, b Issue) int {
		return cmp.Or(
			cmp.Compare(a.File, b.File),
			cmp.Compare(a.Rule, b.Rule),
			cmp.Compare(a.Detail, b.Detail),
		)
	})
}
