package okf

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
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
// chronological order: a new date group is placed in reverse-chronological
// position, and if a group for date already exists it is merged into rather
// than duplicated. The new entry is added as the first bullet of its day. The
// file is created if absent and is rewritten atomically (temp file + rename)
// so a crash cannot corrupt it.
//
// date must be ISO 8601 YYYY-MM-DD; text is the entry prose (the conventional
// leading bold word such as "**Update**" is the caller's to include, §9).
// Neither date nor text may contain newlines.
func RecordLogEntry(logPath, date, text string) error {
	if strings.ContainsAny(date, "\r\n") {
		return fmt.Errorf("okf: invalid log date %q: contains newline", date)
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return fmt.Errorf("okf: invalid log date %q: %w", date, err)
	}
	if strings.ContainsAny(text, "\r\n") {
		return errors.New("okf: log entry text must not contain newlines")
	}

	var existing string
	if data, err := os.ReadFile(logPath); err == nil {
		existing = normalizeNewlines(string(data))
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("okf: read log: %w", err)
	}

	updated := insertLogEntry(existing, date, text)
	return writeFileAtomic(logPath, []byte(updated))
}

// insertLogEntry returns content with a new entry recorded under date in
// reverse-chronological order. Any leading preamble (title and prose before
// the first "## " heading) and blank lines inside date groups are preserved.
func insertLogEntry(content, date, text string) string {
	preamble, groups := parseLogDocument(content)
	bullet := "* " + text

	// Merge into an existing group for date.
	for i := range groups {
		if groups[i].date == date {
			// Preserve any leading blank lines directly after the heading.
			pos := 0
			for pos < len(groups[i].lines) && strings.TrimSpace(groups[i].lines[pos]) == "" {
				pos++
			}
			groups[i].lines = slices.Insert(groups[i].lines, pos, bullet)
			return renderLog(preamble, groups)
		}
	}

	// Insert new group in reverse-chronological order (newest first).
	idx := len(groups)
	for i, g := range groups {
		if g.date < date {
			idx = i
			break
		}
	}
	groups = slices.Insert(groups, idx, logGroup{date: date, lines: []string{bullet}})
	return renderLog(preamble, groups)
}

type logGroup struct {
	date  string
	lines []string
}

// parseLogDocument splits a log.md document into its preamble (all lines before
// the first "## " heading) and its date-keyed groups, preserving internal blank
// lines within both.
func parseLogDocument(content string) (string, []logGroup) {
	var preambleLines []string
	var groups []logGroup
	var cur *logGroup

	for line := range strings.SplitSeq(content, "\n") {
		trimmed := strings.TrimRight(line, " \t")
		if after, ok := strings.CutPrefix(trimmed, "## "); ok {
			groups = append(groups, logGroup{date: strings.TrimSpace(after)})
			cur = &groups[len(groups)-1]
			continue
		}
		if cur == nil {
			preambleLines = append(preambleLines, trimmed)
		} else {
			cur.lines = append(cur.lines, trimmed)
		}
	}

	// Trim leading and trailing blank lines from preamble.
	for len(preambleLines) > 0 && preambleLines[0] == "" {
		preambleLines = preambleLines[1:]
	}
	for len(preambleLines) > 0 && preambleLines[len(preambleLines)-1] == "" {
		preambleLines = preambleLines[:len(preambleLines)-1]
	}

	// Trim trailing blank lines from each group (renderLog adds group separators).
	for i := range groups {
		lines := groups[i].lines
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		groups[i].lines = lines
	}

	return strings.Join(preambleLines, "\n"), groups
}

// renderLog renders a preamble and date groups back to log.md text (§9).
func renderLog(preamble string, groups []logGroup) string {
	var sb strings.Builder
	if preamble != "" {
		sb.WriteString(preamble)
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
