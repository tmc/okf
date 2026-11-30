package okf

import (
	"fmt"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// An Actor identifies who or what did an action (§7). It has one of two forms:
// "<producer>/<version>" for agents and tools, such as
// "reference_agent/gemini-2.5-pro", or "<scheme>:<id>" for other actors, such
// as "human:ahormati", "team:finance-fpa", or "process:finance-nightly".
type Actor string

// Scheme returns the scheme of a "<scheme>:<id>" actor, such as "human", or ""
// for a "<producer>/<version>" actor or a malformed one.
func (a Actor) Scheme() string {
	scheme, id, ok := strings.Cut(string(a), ":")
	if !ok || id == "" || !isScheme(scheme) {
		return ""
	}
	return scheme
}

// Human reports whether the actor is a person: a "human:" actor (§7). Only a
// human actor gives the human-reviewed trust tier; "team:" and every other
// scheme are non-human.
func (a Actor) Human() bool { return a.Scheme() == "human" }

// Valid reports whether the actor has one of the two §7 forms.
func (a Actor) Valid() bool {
	if a.Scheme() != "" {
		return true
	}
	producer, version, ok := strings.Cut(string(a), "/")
	return ok && producer != "" && version != "" && !strings.ContainsAny(string(a), " \t")
}

// isScheme reports whether s is an RFC 3986 URI scheme:
// ALPHA *( ALPHA / DIGIT / "+" / "-" / "." ).
func isScheme(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z':
		case i > 0 && ('0' <= c && c <= '9' || c == '+' || c == '-' || c == '.'):
		default:
			return false
		}
	}
	return true
}

// ParseTimestamp parses an OKF timestamp (§5). The two valid forms are an RFC
// 3339 date-time with an offset ("2026-06-30T14:00:00Z") and an RFC 3339
// full-date ("2026-06-30"), which means the start of that day in UTC. A
// date-time without an offset is not valid.
func ParseTimestamp(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("okf: invalid timestamp %q: want RFC 3339 date-time with offset or full-date", s)
}

// timestampNode parses a timestamp value node. A YAML-native timestamp and a
// quoted string are read the same way, from the node's text (§5).
func timestampNode(n *yaml.Node) (time.Time, error) {
	return ParseTimestamp(scalarValue(n))
}

// A Tier is a trust tier (§5.3), ordered from lowest to highest.
type Tier int

const (
	Unverified       Tier = iota // no current verification event
	MachineConfirmed             // current events from non-human actors only
	HumanReviewed                // a current event from a human: actor
)

// String returns the tier's name as the specification writes it.
func (t Tier) String() string {
	switch t {
	case Unverified:
		return "unverified"
	case MachineConfirmed:
		return "machine-confirmed"
	case HumanReviewed:
		return "human-reviewed"
	}
	return fmt.Sprintf("Tier(%d)", int(t))
}

// A Verification is one event of a concept's verified list (§5.2).
type Verification struct {
	By Actor
	At time.Time

	// Current reports whether the event is at or after generated.at, or the
	// concept has no generated (§5.3). Only current events count toward the
	// trust tier; earlier events are history.
	Current bool
}

// Generated returns the concept's generated.by and generated.at (§5.2). ok is
// false when generated is absent or has no by, the required key, in which case
// the entry is ignored (§11.2 rule 3). at is the zero time when generated.at is
// absent; err reports a generated.at that is present but not a valid
// timestamp.
func (c *Concept) Generated() (by Actor, at time.Time, ok bool, err error) {
	return generated(c.node())
}

// generated is the core of [Concept.Generated].
func generated(node *yaml.Node) (by Actor, at time.Time, ok bool, err error) {
	g := getField(node, fieldGenerated)
	if g == nil || g.Kind != yaml.MappingNode {
		return "", time.Time{}, false, nil
	}
	by = Actor(scalarValue(getField(g, "by")))
	if by == "" {
		return "", time.Time{}, false, nil
	}
	atNode := getField(g, "at")
	if isAbsent(atNode) {
		return by, time.Time{}, true, nil
	}
	at, err = timestampNode(atNode)
	return by, at, true, err
}

// Verifications returns the concept's verification events in file order (§5.2),
// each marked current or not (§5.3). A bare mapping is a list of one. An event
// without both by and a valid at is ignored (§11.2 rule 3).
//
// When generated.at is present but not a valid timestamp, no event is current:
// the concept cannot show that a verification follows its last change.
func (c *Concept) Verifications() []Verification {
	return verifications(c.node())
}

// verifications is the core of [Concept.Verifications].
func verifications(node *yaml.Node) []Verification {
	_, genAt, hasGen, genErr := generated(node)
	var out []Verification
	for _, ev := range listItems(getField(node, fieldVerified)) {
		if ev.Kind != yaml.MappingNode {
			continue
		}
		by := Actor(scalarValue(getField(ev, "by")))
		at, err := timestampNode(getField(ev, "at"))
		if by == "" || err != nil {
			continue
		}
		out = append(out, Verification{By: by, At: at, Current: current(at, genAt, hasGen, genErr)})
	}
	return out
}

// current reports whether a verification at time at is current (§5.3): at or
// after generated.at, or with no generated to compare against.
func current(at, genAt time.Time, hasGen bool, genErr error) bool {
	switch {
	case !hasGen:
		return true
	case genErr != nil:
		return false
	case genAt.IsZero():
		return true
	}
	return !at.Before(genAt)
}

// Trust returns the concept's trust tier (§5.3), computed only from current
// verification events.
func (c *Concept) Trust() Tier {
	return trust(c.Verifications())
}

// trust is the core of [Concept.Trust].
func trust(events []Verification) Tier {
	t := Unverified
	for _, ev := range events {
		if !ev.Current {
			continue
		}
		if ev.By.Human() {
			return HumanReviewed
		}
		t = MachineConfirmed
	}
	return t
}

// SetGenerated records that by made the concept's current content at time at
// (§5.2). It edits generated.by and generated.at in place, so other keys inside
// generated, such as extension keys, survive. The time is written in RFC 3339
// form in UTC.
func (c *Concept) SetGenerated(by Actor, at time.Time) error {
	if c.fm == nil {
		c.fm = new(frontmatter)
	}
	root := c.fm.ensure()
	g := getField(root, fieldGenerated)
	if g == nil || g.Kind != yaml.MappingNode {
		g = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: yaml.FlowStyle}
		if err := setField(root, fieldGenerated, g); err != nil {
			return err
		}
	}
	if err := setField(g, "by", quoted(string(by))); err != nil {
		return err
	}
	if err := setField(g, "at", quoted(formatTimestamp(at))); err != nil {
		return err
	}
	c.fm.markEdited(fieldGenerated)
	return nil
}

// AddVerification appends a verification event by actor by at time at (§5.2).
// Existing events stay in the list as history (§5.3); a bare-mapping verified
// becomes a list that holds it first.
func (c *Concept) AddVerification(by Actor, at time.Time) error {
	if c.fm == nil {
		c.fm = new(frontmatter)
	}
	root := c.fm.ensure()
	ev := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: yaml.FlowStyle}
	if err := setField(ev, "by", quoted(string(by))); err != nil {
		return err
	}
	if err := setField(ev, "at", quoted(formatTimestamp(at))); err != nil {
		return err
	}
	v := getField(root, fieldVerified)
	switch {
	case v != nil && v.Kind == yaml.SequenceNode:
		v.Content = append(v.Content, ev)
	case v != nil && !isAbsent(v):
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{v, ev}}
		if err := setField(root, fieldVerified, seq); err != nil {
			return err
		}
		v.HeadComment, v.LineComment, v.FootComment = "", "", "" // moved to seq
	default:
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{ev}}
		if err := setField(root, fieldVerified, seq); err != nil {
			return err
		}
	}
	c.fm.markEdited(fieldVerified)
	return nil
}

// quoted returns a double-quoted string scalar, the form §4 recommends for
// values that look like numbers, booleans, or timestamps.
func quoted(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s, Style: yaml.DoubleQuotedStyle}
}

// formatTimestamp formats t in the RFC 3339 date-time form, in UTC (§5).
func formatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
