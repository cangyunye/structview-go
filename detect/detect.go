package detect

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/cangyunye/structview-go/textenc"
)

// CandidateDelims is the delimiter scan order used by the Python version.
var CandidateDelims = []string{"|", "\t", ";", ",", "^", "~"}

// Detection is the content heuristic result.
type Detection struct {
	Encoding       string
	EncodingNotes  []string
	Fmt            string
	Delimiter      string
	LineCount      int
	LineLens       []int
	LineEnding     string
	LineEndingDesc string
	Notes          []string
}

// ResolveWideEncoding returns a concrete UTF-16/32 codec for enc, choosing
// endianness from the BOM for the generic utf-16/utf-32 names. It returns ""
// for encodings whose newline bytes are single-byte.
func ResolveWideEncoding(enc string, data []byte) string {
	switch textenc.Normalize(enc) {
	case "utf-16":
		if bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
			return "utf-16-be"
		}
		return "utf-16-le"
	case "utf-32":
		if bytes.HasPrefix(data, []byte{0x00, 0x00, 0xFE, 0xFF}) {
			return "utf-32-be"
		}
		return "utf-32-le"
	case "utf-16-le", "utf-16-be", "utf-32-le", "utf-32-be":
		return textenc.Normalize(enc)
	default:
		return ""
	}
}

// SplitLines splits raw bytes into lines on CRLF, LF, or CR and drops one final
// empty element. UTF-16/32 newlines span multiple bytes (e.g. BE CRLF is
// 00 0D 00 0A), so those encodings are decoded, split as text, and re-encoded;
// slicing them on a single LF would leave stray bytes that fixed-width parsing
// mistakes for trailing material. Mirrors detect.split_lines in Python.
func SplitLines(data []byte, encoding ...string) [][]byte {
	enc := ""
	if len(encoding) > 0 {
		enc = encoding[0]
	}
	wide := ResolveWideEncoding(enc, data)
	data = textenc.StripBOM(data)
	if wide != "" {
		text, _ := textenc.Decode(data, wide)
		lines := SplitTextLines(text)
		out := make([][]byte, 0, len(lines))
		for _, line := range lines {
			b, err := textenc.Encode(line.Text, wide)
			if err != nil {
				b = []byte(line.Text)
			}
			out = append(out, b)
		}
		return out
	}
	var out [][]byte
	start := 0
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '\r':
			out = append(out, data[start:i])
			if i+1 < len(data) && data[i+1] == '\n' {
				i++
			}
			start = i + 1
		case '\n':
			out = append(out, data[start:i])
			start = i + 1
		}
	}
	if start < len(data) {
		out = append(out, data[start:])
	}
	return out
}

// TextLine is one logical line with its original 1-based line number.
type TextLine struct {
	No   int
	Text string
}

// SplitTextLines handles CRLF, LF, and CR, preserving original line numbers.
func SplitTextLines(text string) []TextLine {
	var out []TextLine
	no := 1
	start := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\r':
			out = append(out, TextLine{No: no, Text: text[start:i]})
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
			no++
			start = i + 1
		case '\n':
			out = append(out, TextLine{No: no, Text: text[start:i]})
			no++
			start = i + 1
		}
	}
	if start < len(text) {
		out = append(out, TextLine{No: no, Text: text[start:]})
	}
	return out
}

// ScanDelimiter finds a delimiter that appears the same positive number of
// times on every non-empty line.
func ScanDelimiter(lines []string) (string, string) {
	var nonempty []string
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			nonempty = append(nonempty, line)
		}
	}
	if len(nonempty) == 0 {
		return "", ""
	}
	for _, d := range CandidateDelims {
		counts := make([]int, len(nonempty))
		for i, line := range nonempty {
			counts[i] = strings.Count(line, d)
		}
		if counts[0] < 1 {
			continue
		}
		allEqual := true
		for _, c := range counts {
			if c != counts[0] {
				allEqual = false
				break
			}
		}
		if allEqual {
			return d, "每个非空行固定出现 " + itoa(counts[0]) + " 次"
		}
	}
	return "", ""
}

// DetectLineEnding returns (code, description). UTF-16/32 newlines are
// multi-byte sequences, so those encodings are decoded and counted as text.
func DetectLineEnding(data []byte, encoding ...string) (string, string) {
	enc := ""
	if len(encoding) > 0 {
		enc = encoding[0]
	}
	if wide := ResolveWideEncoding(enc, data); wide != "" {
		text, _ := textenc.Decode(textenc.StripBOM(data), wide)
		return lineEndingFromCounts(strings.Count(text, "\r\n"),
			strings.Count(text, "\n")-strings.Count(text, "\r\n"),
			strings.Count(text, "\r")-strings.Count(text, "\r\n"))
	}
	s := string(data)
	crlf := strings.Count(s, "\r\n")
	return lineEndingFromCounts(crlf, strings.Count(s, "\n")-crlf, strings.Count(s, "\r")-crlf)
}

func lineEndingFromCounts(crlf, lf, cr int) (string, string) {
	var kinds []string
	if crlf > 0 {
		kinds = append(kinds, "dos")
	}
	if lf > 0 {
		kinds = append(kinds, "unix")
	}
	if cr > 0 {
		kinds = append(kinds, "mac")
	}
	if len(kinds) == 0 {
		return "none", "无换行"
	}
	if len(kinds) == 1 {
		switch kinds[0] {
		case "dos":
			return "dos", "DOS（CRLF × " + itoa(crlf) + "）"
		case "unix":
			return "unix", "Unix（LF × " + itoa(lf) + "）"
		default:
			return "mac", "Mac（CR × " + itoa(cr) + "）"
		}
	}
	var parts []string
	if crlf > 0 {
		parts = append(parts, "CRLF ×"+itoa(crlf))
	}
	if lf > 0 {
		parts = append(parts, "LF ×"+itoa(lf))
	}
	if cr > 0 {
		parts = append(parts, "CR ×"+itoa(cr))
	}
	return "mixed", "混用（" + strings.Join(parts, " + ") + "）"
}

// Detect runs the content heuristic chain: JSON -> fixed -> delimited ->
// generic. JSON is recognized for diagnostics even though this Go build does
// not render JSON.
func Detect(data []byte) Detection {
	det := Detection{}
	det.Encoding, det.EncodingNotes = textenc.Detect(data)
	rawLines := SplitLines(data, det.Encoding)
	det.LineLens = make([]int, 0, len(rawLines))
	for _, line := range rawLines {
		det.LineLens = append(det.LineLens, len(line))
	}
	for _, line := range rawLines {
		if strings.TrimSpace(string(line)) != "" {
			det.LineCount++
		}
	}
	det.LineEnding, det.LineEndingDesc = DetectLineEnding(data, det.Encoding)
	text, _ := textenc.Decode(data, det.Encoding)
	lines := SplitTextLines(text)

	stripped := strings.TrimLeftFunc(text, isSpace)
	if strings.HasPrefix(stripped, "{") || strings.HasPrefix(stripped, "[") {
		if json.Valid([]byte(stripped)) {
			det.Fmt = "json"
			det.Notes = append(det.Notes, "整体可作为 JSON 解析")
			return det
		}
		var jsonl []string
		for _, line := range lines {
			if strings.TrimSpace(line.Text) != "" {
				jsonl = append(jsonl, line.Text)
			}
		}
		if len(jsonl) > 0 {
			all := true
			for _, line := range jsonl {
				trimmed := strings.TrimLeftFunc(line, isSpace)
				if !(strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) || !json.Valid([]byte(trimmed)) {
					all = false
					break
				}
			}
			if all {
				det.Fmt = "json"
				det.Notes = append(det.Notes, "每行均为独立 JSON（JSON Lines）")
				return det
			}
		}
		det.Notes = append(det.Notes, "含 JSON 特征但整体/逐行均解析失败，回退行扫描")
	}

	var lens []int
	for _, n := range det.LineLens {
		if n > 0 {
			lens = append(lens, n)
		}
	}
	if len(lens) >= 2 {
		allEqual := true
		for _, n := range lens {
			if n != lens[0] {
				allEqual = false
				break
			}
		}
		if allEqual {
			det.Fmt = "fixed"
			det.Notes = append(det.Notes, "非空行字节长度一致（"+itoa(lens[0])+"B × "+itoa(len(lens))+" 行）")
			return det
		}
	}

	var textLines []string
	for _, line := range lines {
		textLines = append(textLines, line.Text)
	}
	if d, why := ScanDelimiter(textLines); d != "" {
		det.Fmt = "delimited"
		det.Delimiter = d
		det.Notes = append(det.Notes, "分隔符 "+repr(d)+"："+why)
		return det
	}

	det.Fmt = "generic"
	det.Notes = append(det.Notes, "未识别出明确特征，按兜底表格展示")
	return det
}

func isSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func repr(s string) string {
	if s == "\t" {
		return `'\t'`
	}
	return "'" + s + "'"
}
