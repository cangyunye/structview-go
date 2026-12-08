package spec

import (
	"regexp"
	"strings"
)

// MatchGlob implements the subset of Python's fnmatch used by spec match
// patterns: *, ?, [seq], [!seq]. Matching is case-sensitive and applies to a
// basename. Invalid patterns fall back to literal equality.
func MatchGlob(pattern, name string) bool {
	re, err := CompileGlob(pattern)
	if err != nil {
		return pattern == name
	}
	return re.MatchString(name)
}

// CompileGlob translates a Python fnmatch pattern into a regexp.
func CompileGlob(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString(`(?s)^`)
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			b.WriteString(`.*`)
		case '?':
			b.WriteString(`.`)
		case '[':
			// Find a closing ']', allowing ']' as the first member.
			j := i + 1
			if j < len(pattern) && pattern[j] == '!' {
				j++
			}
			if j < len(pattern) && pattern[j] == ']' {
				j++
			}
			for j < len(pattern) && pattern[j] != ']' {
				j++
			}
			if j >= len(pattern) {
				// Unterminated class: Python treats '[' literally.
				b.WriteString(`\[`)
				continue
			}
			content := pattern[i+1 : j]
			b.WriteByte('[')
			if strings.HasPrefix(content, "!") {
				b.WriteByte('^')
				content = content[1:]
			}
			b.WriteString(escapeClass(content))
			b.WriteByte(']')
			i = j
		default:
			b.WriteString(regexp.QuoteMeta(string(pattern[i])))
		}
	}
	b.WriteString(`$`)
	return regexp.Compile(b.String())
}

func escapeClass(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\', ']':
			b.WriteByte('\\')
			b.WriteByte(s[i])
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
