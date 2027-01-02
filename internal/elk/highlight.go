package elk

import (
	"sort"
	"strings"
	"unicode"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui/textview"
)

// extractHighlightTerms collects the words a search asks for: the keyword
// query (Lucene/query_string syntax — field:value, quoted phrases, boolean
// operators and wildcards are understood) and the values of the enabled
// equality/contains filters. Excluded values and existence checks add nothing.
func extractHighlightTerms(queryText string, filters []Filter) []string {
	var terms []string
	seen := map[string]bool{}
	add := func(raw string) {
		term := cleanHighlightTerm(raw)
		if term == "" {
			return
		}
		// A wildcard pattern highlights its literal parts: err* → err.
		for _, part := range strings.FieldsFunc(term, func(r rune) bool { return r == '*' || r == '?' }) {
			key := strings.ToLower(part)
			if part == "" || seen[key] {
				continue
			}
			seen[key] = true
			terms = append(terms, part)
		}
	}
	skipNext := false
	for _, tok := range tokenizeQuery(queryText) {
		if skipNext {
			skipNext = false
			continue
		}
		bare := strings.Trim(strings.TrimSpace(tok), "()")
		if bare == "!" || strings.EqualFold(bare, "NOT") {
			skipNext = true
			continue
		}
		add(tok)
	}
	for _, f := range filters {
		if f.Disabled {
			continue
		}
		switch normalizeOp(f.Op) {
		case "=", "contains":
			add(f.Value)
		}
	}
	return terms
}

// tokenizeQuery splits a query-string expression on whitespace, keeping a
// quoted phrase (and escaped characters) inside one token.
func tokenizeQuery(q string) []string {
	var tokens []string
	var b strings.Builder
	quoted, escaped := false, false
	flush := func() {
		if b.Len() > 0 {
			tokens = append(tokens, b.String())
			b.Reset()
		}
	}
	for _, r := range q {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case r == '\\':
			b.WriteRune(r)
			escaped = true
		case r == '"':
			quoted = !quoted
			b.WriteRune(r)
		case !quoted && unicode.IsSpace(r):
			flush()
		default:
			b.WriteRune(r)
		}
	}
	flush()
	return tokens
}

// cleanHighlightTerm turns one query token into the literal text it looks for
// in a displayed log line, or "" when the token is syntax alone.
func cleanHighlightTerm(tok string) string {
	tok = strings.TrimSpace(tok)
	for {
		trimmed := strings.Trim(tok, "()")
		if trimmed == tok {
			break
		}
		tok = trimmed
	}
	if tok == "" {
		return ""
	}
	// -term and !term (like the word after NOT) exclude documents; only the
	// terms a query asks for are highlighted.
	if tok[0] == '-' || tok[0] == '!' {
		return ""
	}
	if tok[0] == '+' {
		tok = tok[1:]
	}
	if tok == "" {
		return ""
	}
	switch strings.ToUpper(tok) {
	case "AND", "OR", "NOT", "TO":
		return ""
	}
	if tok == "&&" || tok == "||" {
		return ""
	}
	if idx := queryFieldColon(tok); idx >= 0 {
		tok = tok[idx+1:]
		// field:(a OR b): the outer parentheses belong to the group.
		tok = strings.Trim(tok, "()")
	}
	if tok == "" {
		return ""
	}
	// Range expressions ([1 TO 5], {a TO b}) are not literal text.
	if strings.HasPrefix(tok, "[") || strings.HasPrefix(tok, "{") ||
		strings.HasSuffix(tok, "]") || strings.HasSuffix(tok, "}") {
		return ""
	}
	if len(tok) >= 2 && tok[0] == '"' && tok[len(tok)-1] == '"' && !escapedAt(tok, len(tok)-1) {
		tok = tok[1 : len(tok)-1]
	}
	tok = unescapeQuery(tok)
	return strings.TrimSpace(tok)
}

// queryFieldColon returns the index of the colon that separates a field name
// from its value (message:ERROR, @timestamp:..., log.level:INFO). A colon in
// quoted text, in a URL (http://…) or in a time (12:30) is not a field.
func queryFieldColon(tok string) int {
	quoted := false
	for i := 0; i < len(tok); i++ {
		switch tok[i] {
		case '\\':
			i++
		case '"':
			quoted = !quoted
		case ':':
			if quoted {
				continue
			}
			if i == 0 || i+1 >= len(tok) || tok[i+1] == '/' {
				return -1
			}
			valid, hasLetter := true, false
			for _, r := range tok[:i] {
				switch {
				case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
					hasLetter = true
				case r >= '0' && r <= '9', r == '_', r == '.', r == '@', r == '-':
				default:
					valid = false
				}
			}
			if valid && hasLetter {
				return i
			}
			return -1
		}
	}
	return -1
}

// escapedAt reports whether the byte at i is preceded by an odd number of
// backslashes.
func escapedAt(s string, i int) bool {
	backslashes := 0
	for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
		backslashes++
	}
	return backslashes%2 == 1
}

// unescapeQuery drops the backslash before an escaped character.
func unescapeQuery(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// highlightRanges returns the sorted, merged byte ranges of text that match
// any term, ignoring letter case and multibyte width.
func highlightRanges(text string, terms []string) [][2]int {
	if text == "" || len(terms) == 0 {
		return nil
	}
	runes, offsets := foldRunes(text)
	var ranges [][2]int
	for _, term := range terms {
		if term == "" {
			continue
		}
		want := make([]rune, 0, len(term))
		for _, r := range term {
			want = append(want, unicode.ToLower(r))
		}
		for i := 0; i+len(want) <= len(runes); i++ {
			match := true
			for j, wr := range want {
				if runes[i+j] != wr {
					match = false
					break
				}
			}
			if !match {
				continue
			}
			ranges = append(ranges, [2]int{offsets[i], offsets[i+len(want)]})
			i += len(want) - 1
		}
	}
	if len(ranges) == 0 {
		return nil
	}
	sort.Slice(ranges, func(i, j int) bool {
		if ranges[i][0] != ranges[j][0] {
			return ranges[i][0] < ranges[j][0]
		}
		return ranges[i][1] < ranges[j][1]
	})
	merged := ranges[:1]
	for _, r := range ranges[1:] {
		last := &merged[len(merged)-1]
		if r[0] <= last[1] {
			if r[1] > last[1] {
				last[1] = r[1]
			}
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

// foldRunes returns the lower-cased runes of s with each rune's starting byte
// offset, plus len(s) as the final offset, so a rune range maps back to bytes.
func foldRunes(s string) ([]rune, []int) {
	runes := make([]rune, 0, len(s))
	offsets := make([]int, 0, len(s)+1)
	for i, r := range s {
		offsets = append(offsets, i)
		runes = append(runes, unicode.ToLower(r))
	}
	offsets = append(offsets, len(s))
	return runes, offsets
}

// highlightBackground is the wash behind a matched word: the active skin's
// accent, lighter on light themes and stronger on dark ones so it stays legible.
func highlightBackground(theme gfx.Theme) gfx.Color {
	alpha := float32(0.18)
	if theme.Background.Red < 0.5 {
		alpha = 0.30
	}
	return theme.Primary.WithAlpha(alpha)
}

// highlightSpans adds one span per match of the applied search terms in text.
func highlightSpans(theme gfx.Theme, terms []string, text string, dst []textview.Span) []textview.Span {
	return highlightSpansForRanges(theme, highlightRanges(text, terms), dst)
}

// highlightSpansForRanges turns precomputed match ranges into spans for the
// current theme, so a repaint does not rescan the log message.
func highlightSpansForRanges(theme gfx.Theme, ranges [][2]int, dst []textview.Span) []textview.Span {
	if len(ranges) == 0 {
		return dst
	}
	bg := highlightBackground(theme)
	for _, r := range ranges {
		dst = append(dst, textview.Span{
			From: r[0],
			To:   r[1],
			// A span paints its text in its own Color: leaving it unset draws
			// the matched text transparent, as just the background block.
			Color:      theme.Foreground,
			Background: bg,
			Bold:       true,
		})
	}
	return dst
}
