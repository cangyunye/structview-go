package field

import (
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode"

	"github.com/shopspring/decimal"

	"github.com/cangyunye/structview-go/model"
)

// FormatValue formats a raw field value, returning (display value, error).
// Errors are non-fatal and do not stop other fields.
func FormatValue(fd model.FieldDef, raw string) (string, string) {
	t := NormalizeType(fd.Type)
	s := strings.TrimSpace(raw)
	if t == "str" || s == "" {
		return s, ""
	}
	switch t {
	case "int":
		var n big.Int
		if _, ok := n.SetString(s, 10); ok {
			return n.String(), ""
		}
		return s, "无法解析为整数"
	case "dec":
		scale := 0
		if fd.Scale != nil {
			scale = *fd.Scale
		}
		var d decimal.Decimal
		var err error
		if strings.Contains(s, ".") {
			d, err = decimal.NewFromString(s)
		} else {
			d, err = decimal.NewFromString(s)
			if err == nil {
				d = d.Shift(-int32(scale))
			}
		}
		if err != nil {
			return s, "无法解析为数值"
		}
		if scale != 0 {
			d = d.RoundBank(int32(scale))
			return d.StringFixed(int32(scale)), ""
		}
		return d.String(), ""
	case "date":
		format := fd.Fmt
		if format == "" {
			format = "%Y%m%d"
		}
		tm, err := ParseStrptime(s, format)
		if err != nil {
			return s, fmt.Sprintf("日期不符合 %s", format)
		}
		return tm.Format("2006-01-02"), ""
	case "time":
		format := fd.Fmt
		if format == "" {
			format = "%H%M%S"
		}
		tm, err := ParseStrptime(s, format)
		if err != nil {
			return s, fmt.Sprintf("时间不符合 %s", format)
		}
		return tm.Format("15:04:05"), ""
	case "hex":
		h := strings.ReplaceAll(s, " ", "")
		if h != "" && isHex(h) {
			h = strings.ToUpper(h)
			var parts []string
			for i := 0; i < len(h); i += 2 {
				end := i + 2
				if end > len(h) {
					end = len(h)
				}
				parts = append(parts, h[i:end])
			}
			return strings.Join(parts, " "), ""
		}
		return s, "内容不是十六进制"
	case "enum":
		if fd.Map != nil {
			if v, ok := fd.Map[s]; ok {
				return v, ""
			}
		}
		return s, ""
	default:
		return s, ""
	}
}

// Visible makes padding visible in the detail view.
func Visible(raw string) string {
	return strings.ReplaceAll(strings.ReplaceAll(raw, " ", "·"), "\t", "→")
}

func isHex(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

// ParseStrptime parses a Python strptime-style layout for the subset used by
// protocol specs and returns a UTC time. Unsupported directives are errors.
func ParseStrptime(value, layout string) (tm time.Time, err error) {
	year, month, day := 1900, 1, 1
	hour, minute, sec, micro := 0, 0, 0, 0
	// dayOfYear > 0 means %j was used.
	dayOfYear := 0
	vi, fi := 0, 0
	for fi < len(layout) {
		if layout[fi] != '%' {
			if unicode.IsSpace(rune(layout[fi])) {
				consumed := false
				for vi < len(value) && unicode.IsSpace(rune(value[vi])) {
					vi++
					consumed = true
				}
				if !consumed {
					return time.Time{}, fmt.Errorf("literal whitespace mismatch")
				}
				fi++
				continue
			}
			if vi >= len(value) || value[vi] != layout[fi] {
				return time.Time{}, fmt.Errorf("literal mismatch")
			}
			vi++
			fi++
			continue
		}
		fi++
		if fi >= len(layout) {
			return time.Time{}, fmt.Errorf("trailing %%")
		}
		dir := layout[fi]
		fi++
		switch dir {
		case '%':
			if vi >= len(value) || value[vi] != '%' {
				return time.Time{}, fmt.Errorf("literal mismatch")
			}
			vi++
		case 'Y':
			n, ok := readDigits(value, &vi, 4, 4)
			if !ok {
				return time.Time{}, fmt.Errorf("bad %%Y")
			}
			year = n
		case 'y':
			n, ok := readDigits(value, &vi, 2, 2)
			if !ok {
				return time.Time{}, fmt.Errorf("bad %%y")
			}
			if n >= 69 {
				year = 1900 + n
			} else {
				year = 2000 + n
			}
		case 'm':
			n, ok := readDigits(value, &vi, 1, 2)
			if !ok {
				return time.Time{}, fmt.Errorf("bad %%m")
			}
			month = n
		case 'd':
			n, ok := readDigits(value, &vi, 1, 2)
			if !ok {
				return time.Time{}, fmt.Errorf("bad %%d")
			}
			day = n
		case 'H':
			n, ok := readDigits(value, &vi, 1, 2)
			if !ok {
				return time.Time{}, fmt.Errorf("bad %%H")
			}
			hour = n
		case 'M':
			n, ok := readDigits(value, &vi, 1, 2)
			if !ok {
				return time.Time{}, fmt.Errorf("bad %%M")
			}
			minute = n
		case 'S':
			n, ok := readDigits(value, &vi, 1, 2)
			if !ok {
				return time.Time{}, fmt.Errorf("bad %%S")
			}
			sec = n
		case 'j':
			n, ok := readDigits(value, &vi, 3, 3)
			if !ok {
				return time.Time{}, fmt.Errorf("bad %%j")
			}
			dayOfYear = n
		case 'f':
			start := vi
			for vi < len(value) && vi-start < 6 && value[vi] >= '0' && value[vi] <= '9' {
				vi++
			}
			digits := vi - start
			if digits < 1 {
				return time.Time{}, fmt.Errorf("bad %%f")
			}
			n := 0
			for i := start; i < vi; i++ {
				n = n*10 + int(value[i]-'0')
			}
			for d := digits; d < 6; d++ {
				n *= 10
			}
			micro = n
		case 'p':
			up := strings.ToUpper(value[vi:])
			if strings.HasPrefix(up, "AM") {
				vi += 2
				if hour == 12 {
					hour = 0
				}
			} else if strings.HasPrefix(up, "PM") {
				vi += 2
				if hour != 12 {
					hour += 12
				}
			} else {
				return time.Time{}, fmt.Errorf("bad %%p")
			}
		case 'b', 'B':
			name := ""
			for vi < len(value) && unicode.IsLetter(rune(value[vi])) {
				name += string(value[vi])
				vi++
			}
			m, ok := monthFromName(name, dir == 'B')
			if !ok {
				return time.Time{}, fmt.Errorf("bad month name")
			}
			month = m
		default:
			return time.Time{}, fmt.Errorf("unsupported directive %%%c", dir)
		}
	}
	if vi != len(value) {
		return time.Time{}, fmt.Errorf("trailing input")
	}
	if dayOfYear > 0 {
		base := time.Date(year, 1, 1, hour, minute, sec, micro*1000, time.UTC)
		t := base.AddDate(0, 0, dayOfYear-1)
		if t.Year() != year {
			return time.Time{}, fmt.Errorf("out of range")
		}
		return t, nil
	}
	t := time.Date(year, time.Month(month), day, hour, minute, sec, micro*1000, time.UTC)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day ||
		t.Hour() != hour || t.Minute() != minute || t.Second() != sec ||
		t.Nanosecond() != micro*1000 {
		return time.Time{}, fmt.Errorf("out of range")
	}
	return t, nil
}

func readDigits(s string, vi *int, min, max int) (int, bool) {
	start := *vi
	end := start
	for end < len(s) && end-start < max && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end-start < min {
		return 0, false
	}
	n := 0
	for i := start; i < end; i++ {
		n = n*10 + int(s[i]-'0')
	}
	*vi = end
	return n, true
}

func monthFromName(name string, full bool) (int, bool) {
	names := []string{"January", "February", "March", "April", "May", "June",
		"July", "August", "September", "October", "November", "December"}
	short := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun",
		"Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	for i := range names {
		if full {
			if strings.EqualFold(name, names[i]) {
				return i + 1, true
			}
		} else if strings.EqualFold(name, short[i]) {
			return i + 1, true
		}
	}
	return 0, false
}
