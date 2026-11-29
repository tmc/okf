package okf

import (
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Resolve maps a link target written in concept from to the ConceptID it refers
// to (§6, §6.1). It reports false when the target does not refer to a concept:
//
//   - a value with a URI scheme ("https:", "mailto:") or a network-path
//     reference ("//host") is an absolute URL (§6 rule 1);
//   - a value that resolves outside the bundle root is external (§6);
//   - a target that is not a .md file, or is a reserved index.md or log.md, is
//     a valid link that does not refer to a concept (§6.1).
//
// A value that starts with "/" resolves from the bundle root (§6 rule 2); any
// other value resolves from the directory of from (§6 rule 3). The #fragment and
// ?query are dropped and the path is percent-decoded (§6 "Identifiers"). Paths
// are case-sensitive.
//
// A target that resolves to a .md path with no concept in the bundle is still
// returned with ok true: a broken link is not malformed (§6.1).
func (b *Bundle) Resolve(from ConceptID, target string) (ConceptID, bool) {
	rel, ok := resolveRel(from.dir(), target)
	if !ok {
		return "", false
	}
	return conceptRel(rel)
}

// ResolvePath resolves the value of a path field (§6.2), such as resource or
// superseded_by, written in concept from, to a bundle-relative file path. It
// follows the rules of [Bundle.Resolve], except that the target may be any file
// (a concept, an asset) and need not exist.
//
// For a bundle that declares okf_version 0.2 or earlier, or declares no
// version, a value without a leading "/" that does not resolve to a file from
// the directory of from is tried again from the bundle root (§6.2, §12.1).
func (b *Bundle) ResolvePath(from ConceptID, value string) (string, bool) {
	return b.resolvePath(from.dir(), value)
}

// resolvePath is the core of [Bundle.ResolvePath]; dir is the bundle-relative
// directory of the containing file.
func (b *Bundle) resolvePath(dir, value string) (string, bool) {
	rel, ok := resolveRel(dir, value)
	if !ok || b.exists(rel) || dir == "" || strings.HasPrefix(strings.TrimSpace(value), "/") || !legacyVersion(b.Version) {
		return rel, ok
	}
	if root, ok := resolveRel("", value); ok && b.exists(root) {
		return root, true
	}
	return rel, ok
}

// exists reports whether rel names a file in the bundle.
func (b *Bundle) exists(rel string) bool {
	if b.files[rel] {
		return true
	}
	// A bundle assembled in memory has no file set; fall back to its concepts.
	if id, ok := conceptRel(rel); ok {
		return b.Concepts[id] != nil
	}
	return false
}

// resolveRel applies the §6 resolution rules to target, written in a file in
// the bundle-relative directory dir. It returns the cleaned bundle-relative
// path, or false for an absolute URL, an empty target, the bundle root itself,
// or a path outside the bundle root.
func resolveRel(dir, target string) (string, bool) {
	target = strings.TrimSpace(target)
	if target == "" || isExternal(target) {
		return "", false
	}
	if i := strings.IndexAny(target, "#?"); i >= 0 {
		target = target[:i]
	}
	if p, err := url.PathUnescape(target); err == nil {
		target = p
	}
	if target == "" {
		return "", false
	}
	var rel string
	if rest, ok := strings.CutPrefix(target, "/"); ok {
		// From the bundle root; "/.." cannot climb above it.
		rel = strings.TrimPrefix(path.Clean("/"+rest), "/")
	} else {
		rel = path.Join(dir, target)
	}
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}

// conceptRel returns the ConceptID of a bundle-relative path, if the path can
// name a concept: a .md file that is not a reserved file (§3.1, §3.2).
func conceptRel(rel string) (ConceptID, bool) {
	if !strings.HasSuffix(rel, ".md") || reservedFiles[path.Base(rel)] {
		return "", false
	}
	return conceptID(rel), true
}

// isExternal reports whether a target is an absolute URL: it has an RFC 3986
// scheme, or is a network-path reference ("//host/...").
func isExternal(target string) bool {
	if strings.HasPrefix(target, "//") {
		return true
	}
	scheme, _, ok := strings.Cut(target, ":")
	return ok && !strings.Contains(scheme, "/") && isScheme(scheme)
}

// legacyVersion reports whether a declared okf_version is 0.2 or earlier, or
// absent, the bundles to which the §12.1 fallbacks apply. A version that does
// not parse as <major>.<minor> is unknown and gets no fallbacks; a consumer
// reads it best-effort with the current rules (§12).
func legacyVersion(v string) bool {
	if v == "" {
		return true
	}
	major, minor, ok := parseVersion(v)
	return ok && major == 0 && minor <= 2
}

// parseVersion parses an OKF version of the form <major>.<minor> (§12).
func parseVersion(v string) (major, minor int, ok bool) {
	a, b, found := strings.Cut(strings.TrimSpace(v), ".")
	if !found {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(a)
	minor, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || major < 0 || minor < 0 {
		return 0, 0, false
	}
	return major, minor, true
}

// matchFold finds a Markdown file in the bundle, a concept or a skipped file,
// whose ConceptID equals id ignoring case. Paths are case-sensitive (§6), so a
// fold match is not a resolution; [Lint] uses it to explain a broken link. The
// lexically first match is returned.
func (b *Bundle) matchFold(id ConceptID) (ConceptID, bool) {
	target := strings.ToLower(string(id))
	var candidates []ConceptID
	for cid := range b.Concepts {
		if strings.ToLower(string(cid)) == target {
			candidates = append(candidates, cid)
		}
	}
	for rel := range b.Skipped {
		if cid := conceptID(rel); strings.ToLower(string(cid)) == target {
			candidates = append(candidates, cid)
		}
	}
	if len(candidates) == 0 {
		return "", false
	}
	slices.Sort(candidates)
	return candidates[0], true
}

// Links returns the concepts that concept id links to (§6.1): every Markdown
// link in its body whose target refers to a concept, deduplicated and in
// first-appearance order. Inline and reference-style links count; images,
// links in fenced code, and external URLs do not. A target with no concept in
// the bundle is included, since a broken link is not malformed.
//
// For a bundle that declares okf_version 0.2 or earlier, or no version, links
// under a "Citations" heading are excluded: in v0.1 that list held provenance,
// not relationships (Appendix B.1).
func (b *Bundle) Links(id ConceptID) []ConceptID {
	c := b.Concepts[id]
	if c == nil {
		return nil
	}
	var out []ConceptID
	seen := make(map[ConceptID]bool)
	for _, target := range bodyLinkTargets(c.Body, legacyVersion(b.Version)) {
		resolved, ok := b.Resolve(id, target)
		if !ok || seen[resolved] {
			continue
		}
		seen[resolved] = true
		out = append(out, resolved)
	}
	return out
}

// Edges returns the bundle-graph edges out of concept id (§6.4): its links, as
// [Bundle.Links] returns them, followed by its path fields (§6.2) that resolve
// to a concept in the bundle. The result is deduplicated.
func (b *Bundle) Edges(id ConceptID) []ConceptID {
	c := b.Concepts[id]
	if c == nil {
		return nil
	}
	out := b.Links(id)
	seen := make(map[ConceptID]bool)
	for _, e := range out {
		seen[e] = true
	}
	for _, v := range pathFields(c.node()) {
		rel, ok := b.resolvePath(id.dir(), v)
		if !ok {
			continue
		}
		cid, ok := conceptRel(rel)
		if !ok || b.Concepts[cid] == nil || seen[cid] {
			continue
		}
		seen[cid] = true
		out = append(out, cid)
	}
	return out
}

// pathFields returns the values of a concept's path fields in a fixed order
// (§6.2): resource, sources[].resource, computation, executor.resource,
// attester.resource, and superseded_by.
func pathFields(node *yaml.Node) []string {
	var vals []string
	add := func(n *yaml.Node) {
		if v := scalarValue(n); v != "" {
			vals = append(vals, v)
		}
	}
	add(getField(node, fieldResource))
	for _, s := range listItems(getField(node, fieldSources)) {
		add(getField(s, fieldResource))
	}
	add(getField(node, fieldComputation))
	add(getField(getField(node, fieldExecutor), fieldResource))
	add(getField(getField(node, fieldAttester), fieldResource))
	add(getField(node, fieldSupersededBy))
	return vals
}
