package okf

import (
	"testing"
)

// The tests in this file hold the cases of the OKF tests of github.com/tmc/kg,
// whose own OKF package was replaced by this one.

// openFiles writes files into a new directory and opens it as a bundle.
func openFiles(t *testing.T, files map[string]string) *Bundle {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files)
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLintErrorCases(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		rule  string
	}{
		{"unclosed flow sequence", map[string]string{"a.md": "---\ntype: [unclosed\n---\nbody\n"}, "frontmatter-parse"},
		{"calendar-invalid log date", map[string]string{
			"a.md":   "---\ntype: T\n---\n",
			"log.md": "# Log\n\n## 2026-13-99\n* **Update**: x\n",
		}, "log-date"},
	}
	for _, tt := range tests {
		issues := Lint(openFiles(t, tt.files))
		if !hasRule(issues, tt.rule, SeverityError) || Conformant(issues) {
			t.Errorf("%s: want a %s error:\n%s", tt.name, tt.rule, render(issues))
		}
	}
}
