package edit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Assignment is one "selector.field = value" request. Selector is the record
// selector as typed ("3", "1-5", "1,3,7", "*" for every body record, "0" for
// the file header, "-1" for the file trailer). Field is a spec field name, or
// empty when Column names a 1-based column. Value is the literal text to
// store; Expr is the expression it came from and is used in messages.
type Assignment struct {
	Selector string
	Field    string
	Column   int
	Value    string
	Expr     string
}

// Selector is a parsed record selector: every body record, the header, the
// trailer, or a list of body record numbers and closed ranges.
type Selector struct {
	Text  string // as typed, without the leading '#'
	All   bool
	Part  Part          // Header or Trailer for "#0" / "#-1"; Body otherwise
	Items []RecordRange // in typed order; bounds are checked against the file
}

// RecordRange is a closed range of 1-based body record numbers.
type RecordRange struct {
	First, Last int
}

// String renders the assignment back as an expression.
func (a Assignment) String() string {
	sel := a.Selector
	if !strings.HasPrefix(sel, "#") {
		sel = "#" + sel
	}
	var field string
	switch {
	case a.Column > 0:
		field = "[" + strconv.Itoa(a.Column) + "]"
	case a.Field == "" || strings.ContainsAny(a.Field, ".=[]\"'\r\n") || strings.TrimSpace(a.Field) != a.Field:
		field = `["` + strings.ReplaceAll(a.Field, `"`, `\"`) + `"]`
	default:
		field = "." + a.Field
	}
	return sel + field + `="` + strings.ReplaceAll(a.Value, `"`, `\"`) + `"`
}

func (a Assignment) display() string {
	if a.Expr != "" {
		return a.Expr
	}
	return a.String()
}

// ParseSelector parses the record selector of an assignment, with or without
// its leading '#': "*", "0", "-1", "3", "1-5", or "1,3,7-9". Whether the
// records exist is checked when the selector is expanded against a Document.
func ParseSelector(text string) (Selector, error) {
	s := strings.Join(strings.Fields(strings.TrimSpace(text)), "")
	s = strings.TrimPrefix(s, "#")
	switch s {
	case "":
		return Selector{}, errors.New("记录选择器不能为空")
	case "*":
		return Selector{Text: s, All: true}, nil
	case "0":
		return Selector{Text: s, Part: Header}, nil
	case "-1":
		return Selector{Text: s, Part: Trailer}, nil
	}
	sel := Selector{Text: s}
	for _, item := range strings.Split(s, ",") {
		if item == "0" || item == "-1" {
			return Selector{}, fmt.Errorf("无效的记录选择器 #%s：文件头 #0 和文件尾 #-1 不能与其他记录混选", s)
		}
		r, err := parseRecordRange(item)
		if err != nil {
			return Selector{}, fmt.Errorf("无效的记录选择器 #%s：%v", s, err)
		}
		sel.Items = append(sel.Items, r)
	}
	return sel, nil
}

func parseRecordRange(item string) (RecordRange, error) {
	first, last, isRange := strings.Cut(item, "-")
	lo, err := recordNumber(first)
	if err != nil {
		return RecordRange{}, err
	}
	if !isRange {
		return RecordRange{lo, lo}, nil
	}
	hi, err := recordNumber(last)
	if err != nil {
		return RecordRange{}, err
	}
	if hi < lo {
		return RecordRange{}, fmt.Errorf("区间终点 %d 小于起点 %d", hi, lo)
	}
	return RecordRange{lo, hi}, nil
}

// recordNumber parses a 1-based record number: digits only, at least 1.
func recordNumber(s string) (int, error) {
	if s == "" {
		return 0, errors.New("记录序号不能为空")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("%q 不是记录序号", s)
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%q 超出范围", s)
	}
	if n < 1 {
		return 0, errors.New("记录序号须从 1 开始（#0 是文件头，#-1 是文件尾）")
	}
	return n, nil
}

// ParseAssignments parses the expression arguments of `sv edit`. Each argument
// holds one assignment, or several separated by ";" outside quotes.
func ParseAssignments(args []string) ([]Assignment, error) {
	var out []Assignment
	for _, arg := range args {
		for _, part := range splitOutsideQuotes(arg, ';') {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			a, err := ParseAssignment(part)
			if err != nil {
				return nil, err
			}
			out = append(out, a)
		}
	}
	return out, nil
}

// ParseAssignment parses one expression:
//
//	assignment := '#' ( '*' | record_set ) [ '|' ] field '=' value
//	record_set  := record ( ',' record )*
//	record      := INT | INT '-' INT | '-1'
//	field       := '.' name | '[' quoted_name ']' | '[' INT ']'
//	value       := bare_value | quoted_value
//
// Whitespace is free around '|', '=', ',' and '-'. A bare value is trimmed; a
// value in double or single quotes is taken literally (the quote doubles or
// takes a backslash to escape itself).
func ParseAssignment(expr string) (Assignment, error) {
	a := Assignment{Expr: expr}
	bad := func(format string, args ...any) error {
		return fmt.Errorf("无效的表达式 %q：%s", expr, fmt.Sprintf(format, args...))
	}

	s := strings.TrimSpace(expr)
	if !strings.HasPrefix(s, "#") {
		return a, bad("应以 # 开头（如 '#3.交易金额=200.00'）")
	}
	rest := s[1:]
	if strings.HasPrefix(rest, "*") {
		a.Selector = "*"
		rest = rest[1:]
	} else {
		i := 0
		for i < len(rest) && isSelectorByte(rest[i]) {
			i++
		}
		a.Selector = strings.TrimSpace(rest[:i])
		if a.Selector == "" {
			return a, bad("缺少记录序号（如 #3、#1-5、#*）")
		}
		if _, err := ParseSelector(a.Selector); err != nil {
			return a, bad("%v", err)
		}
		rest = rest[i:]
	}

	rest = strings.TrimLeft(rest, " \t")
	rest = strings.TrimPrefix(rest, "|")
	field, column, tail, err := parseFieldSelector(strings.TrimLeft(rest, " \t"))
	if err != nil {
		return a, bad("%v", err)
	}
	a.Field, a.Column = field, column
	tail = strings.TrimLeft(tail, " \t")
	if !strings.HasPrefix(tail, "=") {
		return a, bad("字段后缺少 =")
	}
	if a.Value, err = ParseValue(tail[1:]); err != nil {
		return a, bad("%v", err)
	}
	return a, nil
}

// ParseValue reads the text after "=": a bare value is trimmed and may be
// empty; a value in quotes is taken literally.
func ParseValue(text string) (string, error) {
	s := strings.TrimLeft(text, " \t")
	if s == "" {
		return "", nil
	}
	if s[0] != '"' && s[0] != '\'' {
		return strings.TrimSpace(s), nil
	}
	value, tail, err := unquote(s, s[0])
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(tail) != "" {
		return "", errors.New("值的引号后有多余内容")
	}
	return value, nil
}

func isSelectorByte(c byte) bool {
	return c >= '0' && c <= '9' || c == ',' || c == '-' || c == ' ' || c == '\t'
}

// parseFieldSelector reads ".name", "[\"name\"]", or "[3]" at the start of s
// and returns the field name or 1-based column, plus the unread text starting
// at "=".
func parseFieldSelector(s string) (field string, column int, tail string, err error) {
	switch {
	case strings.HasPrefix(s, "."):
		eq := strings.IndexByte(s, '=')
		if eq < 0 {
			return "", 0, "", errors.New("缺少 =（格式：#记录.字段=值）")
		}
		field = strings.TrimSpace(s[len("."):eq])
		if field == "" {
			return "", 0, "", errors.New("缺少字段名")
		}
		return field, 0, s[eq:], nil
	case strings.HasPrefix(s, "["):
		inner, after, err := parseBracket(s)
		if err != nil {
			return "", 0, "", err
		}
		inner = strings.TrimSpace(inner)
		if inner == "" {
			return "", 0, "", errors.New("字段名不能为空")
		}
		if inner[0] == '"' || inner[0] == '\'' {
			field, tail, err := unquote(inner, inner[0])
			if err != nil || strings.TrimSpace(tail) != "" || field == "" {
				return "", 0, "", errors.New("括号内应为列序号（如 [3]）或带引号的字段名（如 [\"字段名\"]）")
			}
			return field, 0, strings.TrimLeft(after, " \t"), nil
		}
		column, err = recordNumber(inner)
		if err != nil {
			return "", 0, "", errors.New("括号内应为列序号（如 [3]）或带引号的字段名（如 [\"字段名\"]）")
		}
		return "", column, strings.TrimLeft(after, " \t"), nil
	}
	return "", 0, "", errors.New(`字段须写成 .字段名、["字段名"] 或 [列序号]`)
}

// parseBracket splits "[...]" at the start of s. inner keeps the quotes when
// the field name is quoted.
func parseBracket(s string) (inner, after string, err error) {
	i := 1
	var quote byte
	if i < len(s) && (s[i] == '"' || s[i] == '\'') {
		quote = s[i]
		i++
	}
	if quote == 0 {
		j := strings.IndexByte(s, ']')
		if j < 0 {
			return "", "", errors.New("字段选择器的 ] 未闭合")
		}
		return s[1:j], s[j+1:], nil
	}
	for i < len(s) {
		switch s[i] {
		case '\\':
			if i+1 < len(s) && (s[i+1] == quote || s[i+1] == '\\') {
				i += 2
			} else {
				i++
			}
		case quote:
			if i+1 < len(s) && s[i+1] == quote {
				i += 2
				continue
			}
			if rest := strings.TrimLeft(s[i+1:], " \t"); strings.HasPrefix(rest, "]") {
				return s[1 : i+1], rest[1:], nil
			}
			return "", "", errors.New("字段名的引号后应为 ]")
		default:
			i++
		}
	}
	return "", "", errors.New("字段名的引号未闭合")
}

// unquote reads the quoted string at the start of s and returns its content
// and the text after the closing quote.
func unquote(s string, quote byte) (value, tail string, err error) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			if i+1 < len(s) && (s[i+1] == quote || s[i+1] == '\\') {
				i++
				b.WriteByte(s[i])
			} else {
				b.WriteByte(c)
			}
		case quote:
			if i+1 < len(s) && s[i+1] == quote {
				i++
				b.WriteByte(quote)
				continue
			}
			return b.String(), s[i+1:], nil
		default:
			b.WriteByte(c)
		}
	}
	return "", "", errors.New("引号未闭合")
}

// splitOutsideQuotes splits s on sep, ignoring separators inside single or
// double quotes. A backslash escapes the next character only inside quotes.
func splitOutsideQuotes(s string, sep byte) []string {
	var parts []string
	start, quote := 0, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0 && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case quote == 0 && c == sep:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}
