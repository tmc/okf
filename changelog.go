package okf

import (
	"fmt"
	"os"
	"strings"
)

// A LogEntry is one bullet within a log.md date group (§9).
type LogEntry struct {
	Date string // ISO 8601 YYYY-MM-DD
	Text string // entry prose, e.g. "**Update**: …"
}

// ParseLog parses log.md content into its entries, preserving document order
// (newest first, §9). Lines that are not under a date heading are ignored.
func ParseLog(content string) []LogEntry {
	var entries []LogEntry
	date := ""
	for line := range strings.SplitSeq(normalizeNewlines(content), "\n") {
		trimmed := strings.TrimRight(line, " \t")
		if after, ok := strings.CutPrefix(trimmed, "## "); ok {
			date = strings.TrimSpace(after)
			continue
		}
		if text := bulletText(trimmed); text != "" && date != "" {
			entries = append(entries, LogEntry{Date: date, Text: text})
		}
	}
	return entries
}

// bulletText returns the text of a "* …"/"- …"/"+ …" bullet, or "".
func bulletText(line string) string {
	line = strings.TrimLeft(line, " \t")
	for _, prefix := range []string{"* ", "- ", "+ "} {
		if after, ok := strings.CutPrefix(line, prefix); ok {
			return strings.TrimSpace(after)
		}
	}
	return ""
}

// RecordLogEntry inserts a dated entry into a log.md, keeping §9's reverse-
// chronological order: today's date group goes at the top, and if a group for
// date already exists it is merged into rather than duplicated. The new entry is
// added as the first bullet of its day. The file is created if absent and is
// rewritten atomically (temp file + rename) so a crash cannot corrupt it.
//
// date must be ISO 8601 YYYY-MM-DD; text is the entry prose (the conventional
// leading bold word such as "**Update**" is the caller's to include, §9).
func RecordLogEntry(logPath, date, text string) error {
	var existing string
	if data, err := os.ReadFile(logPath); err == nil {
		existing = normalizeNewlines(string(data))
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("okf: read log: %w", err)
	}

	updated := insertLogEntry(existing, date, text)
	return writeFileAtomic(logPath, []byte(updated))
}

// insertLogEntry returns content with a new entry recorded under date, newest
// first. A title line ("# …") at the top is preserved.
func insertLogEntry(content, date, text string) string {
	title, rest := splitLogTitle(content)
	groups := parseLogGroups(rest)
	bullet := "* " + text

	// Merge into an existing group for date, else create a new top group.
	for i := range groups {
		if groups[i].date == date {
			groups[i].lines = append([]string{bullet}, groups[i].lines...)
			return renderLog(title, groups)
		}
	}
	groups = append([]logGroup{{date: date, lines: []string{bullet}}}, groups...)
	return renderLog(title, groups)
}

type logGroup struct {
	date  string
	lines []string
}

// splitLogTitle separates a leading "# …" title line (if any) from the rest.
func splitLogTitle(content string) (title, rest string) {
	content = strings.TrimLeft(content, "\n")
	before, after, found := strings.Cut(content, "\n")
	if !found {
		if level, ok := atxHeadingLevel(content); ok && level == 1 {
			return strings.TrimRight(content, " \t"), ""
		}
		return "", content
	}
	if level, ok := atxHeadingLevel(before); ok && level == 1 {
		return strings.TrimRight(before, " \t"), after
	}
	return "", content
}

// parseLogGroups splits log body text into date-keyed groups in document order.
func parseLogGroups(body string) []logGroup {
	var groups []logGroup
	var cur *logGroup
	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimRight(line, " \t")
		if after, ok := strings.CutPrefix(trimmed, "## "); ok {
			groups = append(groups, logGroup{date: strings.TrimSpace(after)})
			cur = &groups[len(groups)-1]
			continue
		}
		if cur != nil && strings.TrimSpace(trimmed) != "" {
			cur.lines = append(cur.lines, trimmed)
		}
	}
	return groups
}

// renderLog renders a title and date groups back to log.md text (§9).
func renderLog(title string, groups []logGroup) string {
	var sb strings.Builder
	if title != "" {
		sb.WriteString(title)
		sb.WriteString("\n\n")
	}
	for i, g := range groups {
		if i > 0 {
			sb.WriteString("\n")
		}
		fmt.Fprintf(&sb, "## %s\n", g.date)
		for _, line := range g.lines {
			sb.WriteString(line)
			sb.WriteString("\n")
		}
	}
	return sb.String()
}
