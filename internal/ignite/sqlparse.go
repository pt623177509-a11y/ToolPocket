package ignite

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	reMyBatisPreparing  = regexp.MustCompile(`(?i)Preparing:\s*(.+)$`)
	reMyBatisParameters = regexp.MustCompile(`(?i)Parameters:\s*(.+)$`)
	reMyBatisTotal      = regexp.MustCompile(`(?i)Total:\s*(\d+)\s*$`)
	reLoggerToken       = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)*$`)
)

// extractMyBatisMethod reads the mapper method name from a MyBatis log line:
// "... DEBUG [thread] com.foo.UserMapper.selectById - ==>  Preparing: ..."
// yields "selectById".
func extractMyBatisMethod(line string) string {
	idx := reMyBatisPreparing.FindStringIndex(line)
	if idx == nil {
		return ""
	}
	prefix := strings.TrimSpace(line[:idx[0]])
	for {
		prefix = strings.TrimSpace(prefix)
		if strings.HasSuffix(prefix, "==>") {
			prefix = strings.TrimSpace(strings.TrimSuffix(prefix, "==>"))
			continue
		}
		if strings.HasSuffix(prefix, "-") {
			prefix = strings.TrimSpace(strings.TrimSuffix(prefix, "-"))
			continue
		}
		break
	}
	fields := strings.Fields(prefix)
	for i := len(fields) - 1; i >= 0; i-- {
		tok := fields[i]
		if tok == "" || strings.HasPrefix(tok, "[") || strings.HasPrefix(tok, "(") {
			continue
		}
		switch strings.ToUpper(tok) {
		case "DEBUG", "INFO", "WARN", "ERROR", "TRACE":
			continue
		}
		if reLoggerToken.MatchString(tok) {
			if dot := strings.LastIndexByte(tok, '.'); dot >= 0 {
				return tok[dot+1:]
			}
			return tok
		}
	}
	return ""
}

// parseMyBatisParams splits a MyBatis "Parameters:" line such as
// `123(Long), 张三(String), null, 2026-01-02 03:04:05.0(Timestamp)`
// into the raw values in order.
func parseMyBatisParams(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var out []string
	i := 0
	for i < len(s) {
		if strings.HasPrefix(s[i:], "null") && (i+4 == len(s) || strings.HasPrefix(s[i+4:], ", ")) {
			out = append(out, "")
			i += 4
			if strings.HasPrefix(s[i:], ", ") {
				i += 2
			}
			continue
		}
		// find the "(Type)" that ends this value
		found := false
		for j := i; j < len(s); j++ {
			if s[j] != '(' {
				continue
			}
			closeIdx := strings.IndexByte(s[j:], ')')
			if closeIdx < 0 {
				break
			}
			closeIdx += j
			after := closeIdx + 1
			if after == len(s) || strings.HasPrefix(s[after:], ", ") {
				typ := s[j+1 : closeIdx]
				if isJavaTypeName(typ) {
					out = append(out, s[i:j])
					i = after
					if strings.HasPrefix(s[i:], ", ") {
						i += 2
					}
					found = true
					break
				}
			}
		}
		if !found {
			out = append(out, strings.TrimSpace(s[i:]))
			break
		}
	}
	return out
}

func isJavaTypeName(t string) bool {
	if t == "" {
		return false
	}
	for _, r := range t {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '$' || r == '[' || r == ']') {
			return false
		}
	}
	return true
}

// parseMyBatisParamTypes returns the java types printed beside each parameter.
func parseMyBatisParamTypes(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var types []string
	i := 0
	for i < len(s) {
		if strings.HasPrefix(s[i:], "null") && (i+4 == len(s) || strings.HasPrefix(s[i+4:], ", ")) {
			types = append(types, "null")
			i += 4
			if strings.HasPrefix(s[i:], ", ") {
				i += 2
			}
			continue
		}
		found := false
		for j := i; j < len(s); j++ {
			if s[j] != '(' {
				continue
			}
			closeIdx := strings.IndexByte(s[j:], ')')
			if closeIdx < 0 {
				break
			}
			closeIdx += j
			after := closeIdx + 1
			if after == len(s) || strings.HasPrefix(s[after:], ", ") {
				typ := s[j+1 : closeIdx]
				if isJavaTypeName(typ) {
					types = append(types, typ)
					i = after
					if strings.HasPrefix(s[i:], ", ") {
						i += 2
					}
					found = true
					break
				}
			}
		}
		if !found {
			types = append(types, "")
			break
		}
	}
	return types
}

// formatSQLParam renders one MyBatis parameter as an SQL literal.
func formatSQLParam(value, typ string) string {
	switch {
	case typ == "null" || typ == "":
		if typ == "null" {
			return "NULL"
		}
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	case strings.Contains(typ, "String"), strings.Contains(typ, "Char"),
		strings.Contains(typ, "Date"), strings.Contains(typ, "Time"):
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	case strings.Contains(typ, "Integer"), strings.Contains(typ, "Long"),
		strings.Contains(typ, "Short"), strings.Contains(typ, "Byte"),
		strings.Contains(typ, "BigDecimal"), strings.Contains(typ, "BigInteger"),
		strings.Contains(typ, "Double"), strings.Contains(typ, "Float"),
		strings.Contains(typ, "Boolean"):
		return value
	default:
		if _, err := strconv.ParseFloat(value, 64); err == nil {
			return value
		}
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	}
}

// substituteSQL replaces the ? placeholders of a prepared statement with the
// parameter literals, in order.
func substituteSQL(raw, paramLine string) string {
	values := parseMyBatisParams(paramLine)
	types := parseMyBatisParamTypes(paramLine)
	if len(values) == 0 {
		return raw
	}
	var b strings.Builder
	idx := 0
	inQuote := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '\'' {
			inQuote = !inQuote
		}
		if c == '?' && !inQuote && idx < len(values) {
			typ := "null"
			if idx < len(types) {
				typ = types[idx]
			}
			b.WriteString(formatSQLParam(values[idx], typ))
			idx++
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}
