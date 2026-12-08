package field

import "strings"

// KnownTypes are the field types supported by the formatter.
var KnownTypes = []string{"str", "int", "dec", "date", "time", "hex", "enum"}

// NormalizeType mirrors Python's normalize_type: empty -> str, lowercase,
// unknown -> str.
func NormalizeType(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	if t == "" {
		return "str"
	}
	for _, known := range KnownTypes {
		if t == known {
			return t
		}
	}
	return "str"
}
