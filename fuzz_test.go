package okf

import (
	"bytes"
	"strings"
	"testing"
)

func FuzzSplitFrontmatter(f *testing.F) {
	seeds := []string{
		"",
		"---\ntype: Table\n---\nbody\n",
		"\xef\xbb\xbf---\ntype: Table\n---\nbody\n",
		"---\r\ntype: Table\r\n---\r\nbody\r\n",
		"---\nunclosed\n",
		"---\n---\n---\nbody\n",
		"no frontmatter\njust prose\n",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		fm, body, ok := SplitFrontmatter(input)
		if !ok {
			if fm != "" {
				t.Fatalf("ok=false but fm=%q", fm)
			}
			return
		}
		// Reassembling and re-splitting must recover the same frontmatter and body.
		var reassembled string
		if fm == "" {
			reassembled = "---\n---\n" + body
		} else {
			reassembled = "---\n" + fm + "\n---\n" + body
		}
		fm2, body2, ok2 := SplitFrontmatter(reassembled)
		if !ok2 {
			t.Fatalf("re-split returned ok=false for %q", reassembled)
		}
		if fm2 != fm || body2 != body {
			t.Fatalf("non-idempotent split: (%q, %q) -> (%q, %q)", fm, body, fm2, body2)
		}
	})
}

func FuzzParseConceptRoundTrip(f *testing.F) {
	seeds := []string{
		"---\ntype: Table\ntitle: Orders\n---\n# Orders\n",
		"---\n{type: Table, title: Flow}\n---\nbody\n",
		"---\ntype: Table\ntitle: \"true\"\ntags: [a, b]\n---\n",
		"\xef\xbb\xbf---\ntype: Metric\n---\nbody\n",
		"---\n---\n---\nbody\n",
		"plain markdown without frontmatter\n",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		c1, err := ParseConcept("fuzz", strings.NewReader(input))
		if err != nil {
			return
		}
		var buf bytes.Buffer
		if _, err := c1.WriteTo(&buf); err != nil {
			t.Fatalf("WriteTo failed: %v", err)
		}
		c2, err := ParseConcept("fuzz", strings.NewReader(buf.String()))
		if err != nil {
			t.Fatalf("reparse failed: %v\ninput: %q\nrendered: %q", err, input, buf.String())
		}
		if c1.Type() != c2.Type() || c1.Title() != c2.Title() || c1.Description() != c2.Description() || c1.Body != c2.Body {
			t.Fatalf("round-trip mismatch:\n  c1=(%q,%q,%q,%q)\n  c2=(%q,%q,%q,%q)",
				c1.Type(), c1.Title(), c1.Description(), c1.Body,
				c2.Type(), c2.Title(), c2.Description(), c2.Body)
		}
	})
}

func FuzzParseIndex(f *testing.F) {
	seeds := []string{
		"",
		"# Concepts\n\n* [Orders](orders.md) - one row per order\n",
		"---\nokf_version: \"0.3\"\n---\n# Concepts\n* [A [b\\]](a\\(1\\).md) - desc\n",
		"```md\n# Ignored\n* [X](x.md)\n```\n# Real\n* [Y](y.md)\n",
		"~~~\n* [Z](z.md)\n~~~\n",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		_ = ParseIndex(input)
	})
}

func FuzzParseLog(f *testing.F) {
	seeds := []string{
		"",
		"# Log\n\n## 2026-05-28\n* **Update**: added orders.\n",
		"## 2026-05-28\n- item 1\n+ item 2\n",
		"preamble\nwithout\ndate\n",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		_ = ParseLog(input)
	})
}
