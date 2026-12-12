package edit

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/textenc"
)

// protocolRaw converts a user-supplied value into the form stored in the file.
// Raw protocol values always work; display forms are accepted where they are
// unambiguous: dec "100.50" -> implied-scale "10050", date "2026-01-01" ->
// spec fmt, time "09:30:00" -> spec fmt, enum label -> key, hex "AA BB" -> "AABB".
func protocolRaw(fd model.FieldDef, input string) (string, error) {
	typ := field.NormalizeType(fd.Type)
	if typ == "str" {
		return input, nil
	}
	s := strings.TrimSpace(input)
	if s == "" {
		return "", nil
	}
	switch typ {
	case "int":
		if _, msg := field.FormatValue(fd, s); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return s, nil
	case "dec":
		if strings.Contains(s, ".") {
			d, err := decimal.NewFromString(s)
			if err != nil {
				return "", fmt.Errorf("无法解析为数值: %q", s)
			}
			scale := 0
			if fd.Scale != nil {
				scale = *fd.Scale
			}
			d = d.Shift(int32(scale))
			if !d.IsInteger() {
				return "", fmt.Errorf("小数位超过字段 scale=%d，无法无损写入", scale)
			}
			return d.StringFixed(0), nil
		}
		if _, msg := field.FormatValue(fd, s); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return s, nil
	case "date":
		if _, msg := field.FormatValue(fd, s); msg == "" {
			return s, nil
		}
		t, err := time.ParseInLocation("2006-01-02", s, time.UTC)
		if err != nil {
			return "", fmt.Errorf("日期须为文件原始格式或 YYYY-MM-DD")
		}
		layout := fd.Fmt
		if layout == "" {
			layout = "%Y%m%d"
		}
		if layoutHasAny(layout, "HMSfp") {
			return "", fmt.Errorf("字段格式 %q 含时间部分，展示形式会丢失时间，请用文件原始格式", layout)
		}
		out, err := strftime(t, layout)
		if err != nil {
			return "", err
		}
		return out, nil
	case "time":
		if _, msg := field.FormatValue(fd, s); msg == "" {
			return s, nil
		}
		t, err := time.ParseInLocation("15:04:05", s, time.UTC)
		if err != nil {
			return "", fmt.Errorf("时间须为文件原始格式或 HH:MM:SS")
		}
		layout := fd.Fmt
		if layout == "" {
			layout = "%H%M%S"
		}
		if layoutHasAny(layout, "YymdjbB") {
			return "", fmt.Errorf("字段格式 %q 含日期部分，展示形式会丢失日期，请用文件原始格式", layout)
		}
		out, err := strftime(t, layout)
		if err != nil {
			return "", err
		}
		return out, nil
	case "hex":
		h := strings.ReplaceAll(s, " ", "")
		if _, msg := field.FormatValue(fd, h); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return strings.ToUpper(h), nil
	case "enum":
		// An enum with a map has a closed set of values. Reading is lenient
		// about unknown keys, but writing one would store what the spec says
		// can never occur, so it is refused like any other type error.
		if len(fd.Map) > 0 {
			if _, ok := fd.Map[s]; ok {
				return s, nil
			}
			key, hits := "", 0
			for _, k := range EnumKeys(fd) {
				if fd.Map[k] == s {
					key, hits = k, hits+1
				}
			}
			switch hits {
			case 1:
				return key, nil
			case 0:
				return "", fmt.Errorf("%q 不是 %s 的可选值（可写键或显示值：%s）", s, fd.Name, strings.Join(EnumOptions(fd), "、"))
			default:
				return "", fmt.Errorf("枚举显示值 %q 对应多个键，请直接写键", s)
			}
		}
		return s, nil
	default:
		return s, nil
	}
}

// EnumKeys lists the keys of an enum field in the order the spec declares
// them, or sorted when it declares none.
func EnumKeys(fd model.FieldDef) []string {
	keys := fd.MapOrder
	if len(keys) == 0 {
		for k := range fd.Map {
			keys = append(keys, k)
		}
		sort.Strings(keys)
	}
	return keys
}

// EnumOptions lists an enum field as "key=label", for hints and errors.
func EnumOptions(fd model.FieldDef) []string {
	keys := EnumKeys(fd)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+fd.Map[k])
	}
	return out
}

// padFixed pads raw to exactly length bytes. It follows the original field's
// padding style when possible (trailing spaces, leading spaces, or leading
// zeros), falling back to the protocol convention: numeric left-padded with
// zero, text right-padded with spaces. An empty value clears the field and is
// always padded with spaces. The note describes the padding applied and is
// empty when the value already fit.
func padFixed(raw string, length int, enc, origRaw, typ string) (string, string, error) {
	cur, err := encodeStrict(raw, enc)
	if err != nil {
		return "", "", err
	}
	if len(cur) > length {
		return "", "", fmt.Errorf("值 %q 编码后 %d 字节，超过字段长度 %d 字节", raw, len(cur), length)
	}
	if len(cur) == length {
		return raw, "", nil
	}
	side, pad := paddingStyle(origRaw, typ)
	if raw == "" {
		// Clearing a field pads with spaces whatever the old style was.
		side, pad = "right", ' '
	} else if side == "left" && pad == '0' && strings.Contains(raw, ".") {
		// An explicit decimal is never zero-padded on the left: "0.5" would
		// turn into "00000.5".
		side, pad = "right", ' '
	}
	unit, err := encodeStrict(string(pad), enc)
	if err != nil {
		return "", "", err
	}
	rem := length - len(cur)
	if len(unit) == 0 || rem%len(unit) != 0 {
		return "", "", fmt.Errorf("字段长度 %d 字节与补位字符宽度不匹配", length)
	}
	n := rem / len(unit)
	var padded string
	switch {
	case side == "left" && pad == '0':
		sign, body := "", raw
		if strings.HasPrefix(body, "+") || strings.HasPrefix(body, "-") {
			sign, body = body[:1], body[1:]
		}
		padded = sign + strings.Repeat("0", n) + body
	case side == "left":
		padded = strings.Repeat(string(pad), n) + raw
	default:
		padded = raw + strings.Repeat(string(pad), n)
	}
	out, err := encodeStrict(padded, enc)
	if err != nil {
		return "", "", err
	}
	if len(out) != length {
		return "", "", fmt.Errorf("补位后 %d 字节 ≠ 字段长度 %d 字节", len(out), length)
	}
	return padded, padNote(side, pad, length), nil
}

// padNote words the padding the way the summaries show it: "左补 0 至 7B".
func padNote(side string, pad byte, length int) string {
	where := "右"
	if side == "left" {
		where = "左"
	}
	if pad == ' ' {
		return fmt.Sprintf("%s补空格至 %dB", where, length)
	}
	return fmt.Sprintf("%s补 %s 至 %dB", where, string(pad), length)
}

func paddingStyle(origRaw, typ string) (string, byte) {
	if origRaw != "" {
		if strings.HasSuffix(origRaw, " ") {
			return "right", ' '
		}
		if strings.HasPrefix(origRaw, " ") {
			return "left", ' '
		}
		if isZeroPadded(origRaw) {
			return "left", '0'
		}
	}
	switch typ {
	case "int", "dec", "date", "time", "hex":
		return "left", '0'
	default:
		return "right", ' '
	}
}

func isZeroPadded(s string) bool {
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if len(s) < 2 || s[0] != '0' {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// renderCSVCell writes one cell token, quoting it when the original cell was
// quoted or the value contains the delimiter/quote. Newlines are rejected
// because the reader splits physical lines before applying CSV rules.
func renderCSVCell(value string, wasQuoted bool, delim, quote string) (string, error) {
	if strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("值不能包含换行（当前解析器不支持跨行引号字段）")
	}
	dRunes := []rune(delim)
	qRunes := []rune(quote)
	if len(dRunes) != 1 || len(qRunes) != 1 {
		if delim != "" && strings.Contains(value, delim) {
			return "", fmt.Errorf("当前分隔符 %q 不支持引号规则，值不能包含分隔符", delim)
		}
		return value, nil
	}
	q := string(qRunes[0])
	needs := strings.Contains(value, delim) || strings.ContainsRune(value, qRunes[0])
	if wasQuoted || needs {
		return q + strings.ReplaceAll(value, q, q+q) + q, nil
	}
	return value, nil
}

func layoutHasAny(layout, directives string) bool {
	for i := 0; i < len(layout); i++ {
		if layout[i] != '%' {
			continue
		}
		i++
		if i >= len(layout) {
			break
		}
		if strings.ContainsRune(directives, rune(layout[i])) {
			return true
		}
	}
	return false
}

func strftime(t time.Time, layout string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(layout); i++ {
		if layout[i] != '%' {
			b.WriteByte(layout[i])
			continue
		}
		i++
		if i >= len(layout) {
			return "", fmt.Errorf("日期格式 %q 末尾多出 %%", layout)
		}
		switch layout[i] {
		case 'Y':
			b.WriteString(t.Format("2006"))
		case 'y':
			b.WriteString(t.Format("06"))
		case 'm':
			b.WriteString(t.Format("01"))
		case 'd':
			b.WriteString(t.Format("02"))
		case 'H':
			b.WriteString(t.Format("15"))
		case 'M':
			b.WriteString(t.Format("04"))
		case 'S':
			b.WriteString(t.Format("05"))
		case 'j':
			b.WriteString(fmt.Sprintf("%03d", t.YearDay()))
		case 'f':
			b.WriteString(fmt.Sprintf("%06d", t.Nanosecond()/1000))
		case '%':
			b.WriteByte('%')
		default:
			return "", fmt.Errorf("日期格式 %q 含不支持的指令 %%%c", layout, layout[i])
		}
	}
	return b.String(), nil
}

func decodeStrict(data []byte, enc string) (string, error) {
	enc = textenc.Normalize(enc)
	if enc == "utf-8-sig" {
		enc = "utf-8"
	}
	s, err := textenc.DecodeStrict(data, enc)
	if err != nil {
		return "", fmt.Errorf("无法按 %s 严格解码目标行: %v", enc, err)
	}
	return s, nil
}

func encodeStrict(s, enc string) ([]byte, error) {
	enc = textenc.Normalize(enc)
	if enc == "utf-8-sig" {
		enc = "utf-8"
	}
	if enc == "latin-1" {
		for _, r := range s {
			if r > 0xFF {
				return nil, fmt.Errorf("字符 %q 无法用 latin-1 编码", r)
			}
		}
	}
	out, err := textenc.Encode(s, enc)
	if err != nil {
		return nil, fmt.Errorf("无法用 %s 编码 %q: %v", enc, s, err)
	}
	return out, nil
}
