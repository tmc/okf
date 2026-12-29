package okf

import (
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// The lifecycle status values of §5.4.
const (
	StatusDraft      = "draft"
	StatusStable     = "stable"
	StatusDeprecated = "deprecated"
)

// Status returns the concept's status (§5.4). An absent, null, or empty status
// is [StatusStable]. Any other value is returned as written, so a consumer can
// show it; a value outside the vocabulary is not stable.
func (c *Concept) Status() string {
	if s := c.scalar(fieldStatus); s != "" {
		return s
	}
	return StatusStable
}

// SupersededBy returns the concept's superseded_by path (§5.4), as written, or
// "". It has a meaning only when the status is [StatusDeprecated].
func (c *Concept) SupersededBy() string { return c.scalar(fieldSupersededBy) }

// Stale reports whether the concept is stale at time now (§5.5): now is at or
// after stale_after. A concept with an absent, null, or empty stale_after is
// not stale. A stale_after that does not parse is never fresh, so Stale
// reports true for it.
func (c *Concept) Stale(now time.Time) bool {
	n := getField(c.node(), fieldStaleAfter)
	if isAbsent(n) {
		return false
	}
	t, err := timestampNode(n)
	if err != nil {
		return true
	}
	return !now.Before(t)
}

// Current returns the concept that holds the current knowledge for id (§5.4).
// A stable concept is its own current concept. A deprecated concept with
// superseded_by is replaced by the concept that the path names, followed in turn
// until a stable concept is reached.
//
// Current reports false when no current concept is reached: id is not in the
// bundle, a concept on the way is a draft or has a status outside the
// vocabulary, a deprecated concept has no superseded_by, a superseded_by does
// not resolve to a concept in the bundle, or the chain has a cycle.
func (b *Bundle) Current(id ConceptID) (ConceptID, bool) {
	if b == nil {
		return "", false
	}
	seen := make(map[ConceptID]bool)
	for {
		c := b.Concepts[id]
		if c == nil || seen[id] {
			return "", false
		}
		seen[id] = true
		switch c.Status() {
		case StatusStable:
			return id, true
		case StatusDeprecated:
			next, ok := b.supersededBy(id, c)
			if !ok {
				return "", false
			}
			id = next
		default:
			return "", false
		}
	}
}

// supersededBy resolves a concept's superseded_by path to a ConceptID in the
// bundle.
func (b *Bundle) supersededBy(id ConceptID, c *Concept) (ConceptID, bool) {
	v := c.SupersededBy()
	if v == "" {
		return "", false
	}
	rel, ok := b.resolvePath(id.dir(), v)
	if !ok {
		return "", false
	}
	next, ok := conceptRel(rel)
	if !ok || b.Concepts[next] == nil {
		return "", false
	}
	return next, true
}

// The type of an attested computation concept (§10).
const TypeAttestedComputation = "Attested Computation"

// Attestable reports whether concept id is an attested computation that a
// consumer can attest (§10): its type is [TypeAttestedComputation], it has a
// runtime and an attester.resource (§10.2), and its computation can be found
// (§10.3). The computation is the file that the computation path field names,
// which must exist in the bundle, or else the first fenced code block in the
// section headed "Computation".
func (b *Bundle) Attestable(id ConceptID) bool {
	if b == nil {
		return false
	}
	c := b.Concepts[id]
	if c == nil || c.Type() != TypeAttestedComputation {
		return false
	}
	n := c.node()
	if c.scalar(fieldRuntime) == "" || scalarValue(getField(getField(n, fieldAttester), fieldResource)) == "" {
		return false
	}
	if v := c.scalar(fieldComputation); v != "" {
		rel, ok := b.resolvePath(id.dir(), v)
		return ok && b.exists(rel)
	}
	return hasComputationBlock(c.Body)
}

// hasComputationBlock reports whether body has a fenced code block in the
// section headed "Computation", at any ATX level. The section ends at the next
// heading of the same or a higher level (§10.3).
func hasComputationBlock(body string) bool {
	in, level := false, 0
	var fence fenceState
	for line := range strings.SplitSeq(body, "\n") {
		wasActive := fence.active()
		if fence.update(line) {
			if in && !wasActive {
				return true
			}
			continue
		}
		if fence.active() {
			continue
		}
		l, ok := atxHeadingLevel(line)
		if !ok {
			continue
		}
		if in && l <= level {
			return false
		}
		if !in && headingText(line) == "Computation" {
			in, level = true, l
		}
	}
	return false
}

// headingText returns the text of an ATX heading line, without the opening and
// closing hashes.
func headingText(line string) string {
	s := strings.TrimLeft(strings.TrimSpace(line), "#")
	s = strings.TrimSpace(s)
	if t := strings.TrimRight(s, "#"); t != s && (t == "" || strings.HasSuffix(t, " ")) {
		s = strings.TrimSpace(t)
	}
	return s
}

// isMapping reports whether n is a mapping node.
func isMapping(n *yaml.Node) bool { return n != nil && n.Kind == yaml.MappingNode }
