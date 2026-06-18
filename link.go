package okf

import (
	"path"
	"slices"
	"strings"
)

// Resolve maps a markdown link target written in concept from to a target
// ConceptID, per OKF §5. It returns ("", false) for external references (URLs,
// mailto:, etc.) and non-concept targets — those are not §5 graph edges.
//
// Resolution is computed entirely with the path package (forward-slash,
// logical), never filepath, so a ConceptID is portable across operating systems
// (§2/§5):
//
//   - A target beginning with "/" is bundle-relative (§5.1).
//   - A relative target is resolved against from's directory (§5.2).
//   - The ".md" suffix is stripped to yield the ConceptID.
//
// The returned ConceptID is matched against the bundle's concepts case-foldedly
// and filesystem-independently: if a concept exists whose folded ID equals the
// target's, that concept's authored ConceptID is returned (so a casing mismatch
// still finds its target on every platform). Absent any concept, the resolved
// ConceptID is returned as-is — a broken link is tolerated (§9) and represents
// not-yet-written knowledge.
func (b *Bundle) Resolve(from ConceptID, target string) (ConceptID, bool) {
	id, ok := resolveID(from, target)
	if !ok {
		return "", false
	}
	if match, ok := b.matchFold(id); ok {
		return match, true
	}
	return id, true
}

// resolveID performs the pure §5 path resolution, with no bundle lookup.
func resolveID(from ConceptID, target string) (ConceptID, bool) {
	target = strings.TrimSpace(target)
	if target == "" || isExternal(target) {
		return "", false
	}
	if i := strings.IndexAny(target, "#?"); i >= 0 {
		target = target[:i]
	}
	if target == "" {
		return "", false
	}

	var resolved string
	if rest, ok := strings.CutPrefix(target, "/"); ok {
		resolved = path.Clean(rest)
	} else {
		resolved = path.Join(from.dir(), target)
	}

	resolved = strings.TrimSuffix(resolved, ".md")
	if resolved == "" || resolved == "." {
		return "", false
	}
	return ConceptID(resolved), true
}

// isExternal reports whether a link target points outside the bundle (a URL or
// other scheme), as opposed to a bundle-relative or relative concept path.
func isExternal(target string) bool {
	for _, scheme := range []string{"http://", "https://", "mailto:", "ftp://", "//"} {
		if strings.HasPrefix(target, scheme) {
			return true
		}
	}
	// A scheme-like "word:" before any slash is external (e.g. "tel:123").
	if i := strings.IndexByte(target, ':'); i > 0 {
		if j := strings.IndexByte(target, '/'); j < 0 || i < j {
			return true
		}
	}
	return false
}

// matchFold finds the concept whose ConceptID case-folds to id. An exact-case
// match wins; absent one, the lexically-first folded match is chosen so the
// result never depends on map iteration order. It reports false when no concept
// folds to id.
func (b *Bundle) matchFold(id ConceptID) (ConceptID, bool) {
	if _, ok := b.Concepts[id]; ok {
		return id, true
	}
	target := strings.ToLower(string(id))
	var candidates []ConceptID
	for cid := range b.Concepts {
		if strings.ToLower(string(cid)) == target {
			candidates = append(candidates, cid)
		}
	}
	if len(candidates) == 0 {
		return "", false
	}
	slices.Sort(candidates)
	return candidates[0], true
}

// Links returns the resolved §5 edges out of concept id: every markdown link in
// its body that resolves to a ConceptID, deduplicated and in first-appearance
// order. Links under a Citations heading (§8) and external URLs are excluded.
// Targets that resolve to a ConceptID with no concept in the bundle are included
// (a tolerated broken link, §9).
func (b *Bundle) Links(id ConceptID) []ConceptID {
	c := b.Concepts[id]
	if c == nil {
		return nil
	}
	var out []ConceptID
	seen := make(map[ConceptID]bool)
	for _, target := range bodyLinkTargets(c.Body) {
		resolved, ok := b.Resolve(id, target)
		if !ok || seen[resolved] {
			continue
		}
		seen[resolved] = true
		out = append(out, resolved)
	}
	return out
}
