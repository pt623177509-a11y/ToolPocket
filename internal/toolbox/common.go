package toolbox

import (
	"strings"
	"time"
)

// splitLines splits text into lines the way the original util page did:
// on LF or CRLF, dropping lines that are empty after trimming whitespace.
func splitNonEmptyLines(text string) []string {
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		kept = append(kept, line)
	}
	return kept
}

func quoteJoin(items []string) string {
	return "'" + strings.Join(items, "','") + "'"
}

// idsToInCondition turns one ID per line into a SQL IN list: 'a','b','c'.
func idsToInCondition(text string) string {
	return quoteJoin(splitNonEmptyLines(text))
}

// removeSpacesToInCondition removes spaces and tabs first, then converts the
// remaining lines like idsToInCondition.
func removeSpacesToInCondition(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r == ' ' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return idsToInCondition(b.String())
}

// commaSplitToInCondition turns values separated by English or Chinese commas
// into a SQL IN list.
func commaSplitToInCondition(text string) string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == '，'
	})
	kept := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		kept = append(kept, field)
	}
	return quoteJoin(kept)
}

// backupTableSQL builds the backup-table statement stamped with year, month,
// day and hour.
func backupTableSQL(table string, now time.Time) string {
	table = strings.TrimSpace(table)
	if table == "" {
		return ""
	}
	return "create table BAK_" + now.Format("20060102_15") + "_" + table + " as select * from " + table + ";"
}
