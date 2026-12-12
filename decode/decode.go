package decode

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/cangyunye/structview-go/detect"
	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
	"github.com/cangyunye/structview-go/textenc"
)

// Parse dispatches to the fixed or delimited decoder. format may be forced by
// the CLI; when empty it is taken from the spec (or delimited for a nil spec).
func Parse(data []byte, s *spec.Spec, format, encoding, delimiter string) (*model.ParseResult, error) {
	if format == "" {
		if s != nil {
			format = s.Format
		} else {
			format = "delimited"
		}
	}
	switch format {
	case "delimited":
		return ParseDelimited(data, s, encoding, delimiter)
	case "fixed":
		return ParseFixed(data, s, encoding)
	default:
		return nil, fmt.Errorf("未启用格式: %s", format)
	}
}

// ParseFixed implements byte-sliced fixed-length records.
func ParseFixed(data []byte, s *spec.Spec, encoding string) (*model.ParseResult, error) {
	if s == nil {
		return nil, fmt.Errorf("定长解析需要 spec：用 -p 指定，或将 spec 放入 specs/ 目录按文件名匹配")
	}
	for _, group := range [][]model.FieldDef{s.Fields, s.HeaderFields, s.TailFields} {
		for _, fd := range group {
			if fd.Length == nil {
				return nil, fmt.Errorf("定长解析需要字段 len（字段 %s）", fd.Name)
			}
		}
	}
	var warnings []string
	if wide := detect.ResolveWideEncoding(encoding, data); wide != "" {
		encoding = wide
	}
	data = textenc.StripBOM(data)
	lines := detect.SplitLines(data, encoding)
	n := len(lines)

	shortAt := func(line []byte, defs []model.FieldDef) bool {
		return s.AllowShort && shortAtBoundary(len(line), defs)
	}

	headTitle := "文件头"
	if s.HeaderName != "" {
		headTitle += " · " + s.HeaderName
	}
	tailTitle := "文件尾"
	if s.TailName != "" {
		tailTitle += " · " + s.TailName
	}

	var header, trailer *model.Section
	lo, hi := 0, n
	if len(s.HeaderFields) > 0 {
		if n == 0 {
			warnings = append(warnings, "文件为空，缺少头记录")
		} else {
			header = parseSection(lines[0], s.HeaderFields, encoding, 1, &warnings, headTitle,
				shortAt(lines[0], s.HeaderFields))
			lo = 1
		}
	}
	if len(s.TailFields) > 0 {
		if n <= lo {
			warnings = append(warnings, "文件行数不足，缺少尾记录")
		} else {
			trailer = parseSection(lines[n-1], s.TailFields, encoding, n, &warnings, tailTitle,
				shortAt(lines[n-1], s.TailFields))
			hi = n - 1
		}
	}

	body := lines[lo:hi]
	shortFlags := make([]bool, len(body))
	shortCount := 0
	for k, line := range body {
		shortFlags[k] = shortAt(line, s.Fields)
		if shortFlags[k] {
			shortCount++
		}
		if s.RecordLen > 0 && len(line) != s.RecordLen && !shortFlags[k] {
			warnings = append(warnings, fmt.Sprintf("行%d: 行长 %dB ≠ record_len %dB", lo+k+1, len(line), s.RecordLen))
		}
	}
	records := make([]model.Record, 0, len(body))
	for j, line := range body {
		records = append(records, model.Record{
			Index:  j + 1,
			LineNo: lo + j + 1,
			Fields: parseFixedLine(line, s.Fields, encoding, lo+j+1, &warnings, shortFlags[j]),
		})
	}
	var notes []string
	if shortCount > 0 {
		notes = append(notes, fmt.Sprintf("%d 条记录短于协议长度，尾部缺失字段按“未提供”展示", shortCount))
	}
	if header != nil && anyMissing(header.Fields) {
		notes = append(notes, "文件头短于声明长度，尾部缺失字段按“未提供”展示")
	}
	if trailer != nil && anyMissing(trailer.Fields) {
		notes = append(notes, "文件尾短于声明长度，尾部缺失字段按“未提供”展示")
	}
	return &model.ParseResult{
		Fmt:      "fixed",
		Encoding: encoding,
		SpecName: s.Name,
		Records:  records,
		Header:   header,
		Trailer:  trailer,
		Warnings: warnings,
		Notes:    notes,
	}, nil
}

// shortAtBoundary reports whether n ends exactly at a field boundary and is
// shorter than the full record (0 < n < total). allow_short only accepts whole
// missing fields; a line ending inside a field is still treated as truncation.
func shortAtBoundary(n int, defs []model.FieldDef) bool {
	if n <= 0 || len(defs) == 0 {
		return false
	}
	acc := 0
	for i := 0; i < len(defs)-1; i++ {
		if defs[i].Length == nil {
			continue
		}
		acc += *defs[i].Length
		if n == acc {
			return true
		}
	}
	return false
}

func anyMissing(fields []model.Field) bool {
	for _, f := range fields {
		if f.Missing {
			return true
		}
	}
	return false
}

func parseFixedLine(line []byte, defs []model.FieldDef, encoding string, lineNo int, warnings *[]string, allowShort bool) []model.Field {
	var out []model.Field
	pos := 0
	for _, fd := range defs {
		length := *fd.Length
		var chunk []byte
		if pos < len(line) {
			end := pos + length
			if end > len(line) {
				end = len(line)
			}
			chunk = line[pos:end]
		}
		missing := allowShort && len(chunk) == 0
		if len(chunk) < length && !missing {
			*warnings = append(*warnings, fmt.Sprintf("行%d: 字段 %s 不足 %d 字节（仅 %dB）", lineNo, fd.Name, length, len(chunk)))
		}
		enc := encoding
		if fd.Encoding != "" {
			enc = fd.Encoding
		}
		text := textenc.DecodeChunk(chunk, enc)
		value, errMsg := field.FormatValue(fd, text)
		offset := pos
		lenCopy := length
		out = append(out, model.Field{
			Name: fd.Name, Alias: fd.Alias, Type: fd.Type, Raw: text, Value: value, Error: errMsg,
			Offset: &offset, Length: &lenCopy, Scale: fd.Scale, Missing: missing,
		})
		pos += length
	}
	if pos < len(line) {
		rest := line[pos:]
		*warnings = append(*warnings, fmt.Sprintf("行%d: 按字段合计 %dB，行内多出 %dB 尾料", lineNo, pos, len(rest)))
		text := textenc.DecodeChunk(rest, encoding)
		offset := pos
		length := len(rest)
		out = append(out, model.Field{
			Name: "…尾料", Type: "str", Raw: text, Value: field.Visible(text),
			Offset: &offset, Length: &length,
		})
	}
	return out
}

func parseSection(line []byte, defs []model.FieldDef, encoding string, lineNo int, warnings *[]string, title string, allowShort bool) *model.Section {
	return &model.Section{Title: title, Fields: parseFixedLine(line, defs, encoding, lineNo, warnings, allowShort)}
}

// ParseDelimited implements delimiter-separated records with CSV quoting for
// single-character delimiters.
func ParseDelimited(data []byte, s *spec.Spec, encoding, delimiter string) (*model.ParseResult, error) {
	text, notes := textenc.Decode(data, encoding)
	warnings := append([]string(nil), notes...)
	delim := delimiter
	if delim == "" && s != nil {
		delim = s.Delimiter
	}
	allLines := detect.SplitTextLines(text)
	if delim == "" {
		var raw []string
		for _, line := range allLines {
			raw = append(raw, line.Text)
		}
		d, why := detect.ScanDelimiter(raw)
		if d == "" {
			d = "|"
			warnings = append(warnings, "未显式指定分隔符，启发式选定 '|'（默认 |）")
		} else {
			warnings = append(warnings, "未显式指定分隔符，启发式选定 "+repr(d)+"（"+why+"）")
		}
		delim = d
	}
	quote := `"`
	escape := ""
	if s != nil {
		if s.Quote != nil {
			quote = *s.Quote
		} else {
			quote = ""
		}
		if s.Escape != nil {
			escape = *s.Escape
		}
	}

	var entries []detect.TextLine
	for _, line := range allLines {
		if strings.TrimSpace(line.Text) != "" {
			entries = append(entries, line)
		}
	}

	var header, trailer *model.Section
	lo, hi := 0, len(entries)
	if s != nil && len(s.HeaderFields) > 0 {
		title := "文件头"
		if s.HeaderName != "" {
			title += " · " + s.HeaderName
		}
		if len(entries) == 0 {
			warnings = append(warnings, "文件为空，缺少头记录")
		} else {
			header = parseDelimitedSection(entries[0], s.HeaderFields, delim, quote, escape, &warnings, title)
			lo = 1
		}
	}
	if s != nil && len(s.TailFields) > 0 {
		title := "文件尾"
		if s.TailName != "" {
			title += " · " + s.TailName
		}
		if len(entries) <= lo {
			warnings = append(warnings, "文件行数不足，缺少尾记录")
		} else {
			trailer = parseDelimitedSection(entries[len(entries)-1], s.TailFields, delim, quote, escape, &warnings, title)
			hi = len(entries) - 1
		}
	}

	var names []string
	if s != nil && len(s.Fields) > 0 {
		for _, fd := range s.Fields {
			names = append(names, fd.Name)
		}
	}
	rows := entries[lo:hi]
	maxCols := len(names)
	for _, entry := range rows {
		cells := splitCSVLine(entry.Text, delim, quote, escape)
		if len(cells) > maxCols {
			maxCols = len(cells)
		}
	}
	if len(names) == 0 {
		for i := 1; i <= maxCols; i++ {
			names = append(names, fmt.Sprintf("col%d", i))
		}
	}

	records := make([]model.Record, 0, len(rows))
	for idx, entry := range rows {
		cells := splitCSVLine(entry.Text, delim, quote, escape)
		warning := ""
		if len(cells) < len(names) {
			warning = fmt.Sprintf("行%d: 字段数 %d < %d，缺失字段留空", entry.No, len(cells), len(names))
		} else if len(cells) > len(names) {
			warning = fmt.Sprintf("行%d: 字段数 %d > %d，多余内容截断", entry.No, len(cells), len(names))
		}
		if warning != "" {
			warnings = append(warnings, warning)
		}
		fields := make([]model.Field, 0, len(names))
		for j, name := range names {
			cell := ""
			if j < len(cells) {
				cell = cells[j]
			}
			if s != nil && j < len(s.Fields) {
				fd := s.Fields[j]
				value, errMsg := field.FormatValue(fd, cell)
				fields = append(fields, model.Field{
					Name: name, Alias: fd.Alias, Type: fd.Type, Raw: cell, Value: value, Error: errMsg, Scale: fd.Scale,
				})
			} else {
				fields = append(fields, model.Field{
					Name: name, Type: "str", Raw: cell, Value: strings.TrimSpace(cell),
				})
			}
		}
		records = append(records, model.Record{
			Index: idx + 1, LineNo: entry.No, Fields: fields, Warning: warning,
		})
	}

	fmtName := "generic"
	specName := ""
	if s != nil {
		fmtName = "delimited"
		specName = s.Name
	}
	return &model.ParseResult{
		Fmt:       fmtName,
		Encoding:  encoding,
		Delimiter: delim,
		SpecName:  specName,
		Records:   records,
		Header:    header,
		Trailer:   trailer,
		Warnings:  warnings,
	}, nil
}

func parseDelimitedSection(entry detect.TextLine, defs []model.FieldDef, delim, quote, escape string, warnings *[]string, title string) *model.Section {
	cells := splitCSVLine(entry.Text, delim, quote, escape)
	fields := make([]model.Field, 0, len(defs))
	for j, fd := range defs {
		cell := ""
		if j < len(cells) {
			cell = cells[j]
		}
		value, errMsg := field.FormatValue(fd, cell)
		fields = append(fields, model.Field{
			Name: fd.Name, Alias: fd.Alias, Type: fd.Type, Raw: cell, Value: value, Error: errMsg, Scale: fd.Scale,
		})
	}
	if len(cells) != len(defs) {
		*warnings = append(*warnings, fmt.Sprintf("行%d: %s字段数 %d ≠ 声明 %d", entry.No, title, len(cells), len(defs)))
	}
	return &model.Section{Title: title, Fields: fields}
}

// CellSpan describes one delimited cell: the byte range of its full token in
// the line (quotes included), whether the token started with a quote, and the
// decoded value after quote/escape processing. Start/End are half-open byte
// offsets, so callers can splice exactly one cell and leave every other byte
// of the line untouched.
type CellSpan struct {
	Start  int
	End    int
	Quoted bool
	Value  string
}

// SplitCSVSpans implements the Python csv.reader subset: single-character
// delimiter with optional quote/escape and doubled-quote escaping. Multi-char
// delimiters or disabled quoting fall back to plain split. Unclosed quotes
// also fall back to plain split, mirroring splitCSVLine.
func SplitCSVSpans(line, delim, quote, escape string) []CellSpan {
	dRunes := []rune(delim)
	qRunes := []rune(quote)
	eRunes := []rune(escape)
	if delim == "" || len(dRunes) != 1 || quote == "" || len(qRunes) != 1 {
		return plainSpans(line, delim)
	}
	var d, q rune = dRunes[0], qRunes[0]
	var e rune
	hasEscape := len(eRunes) == 1
	if hasEscape {
		e = eRunes[0]
	}

	type runePos struct {
		r          rune
		start, end int
	}
	var rs []runePos
	for i := 0; i < len(line); {
		r, size := utf8.DecodeRuneInString(line[i:])
		rs = append(rs, runePos{r: r, start: i, end: i + size})
		i += size
	}

	var spans []CellSpan
	var b strings.Builder
	inQuotes := false
	quoted := false
	fieldStarted := false
	fieldStart := 0
	flush := func(end int) {
		spans = append(spans, CellSpan{Start: fieldStart, End: end, Quoted: quoted, Value: b.String()})
		b.Reset()
		quoted = false
		fieldStarted = false
	}
	for i := 0; i < len(rs); i++ {
		rp := rs[i]
		r := rp.r
		if inQuotes {
			if hasEscape && r == e {
				if i+1 < len(rs) {
					i++
					b.WriteRune(rs[i].r)
				}
				continue
			}
			if r == q {
				if i+1 < len(rs) && rs[i+1].r == q {
					b.WriteRune(q)
					i++
					continue
				}
				inQuotes = false
				continue
			}
			b.WriteRune(r)
			continue
		}
		if r == q && !fieldStarted && b.Len() == 0 {
			inQuotes = true
			quoted = true
			fieldStarted = true
			continue
		}
		if r == d {
			flush(rp.start)
			fieldStart = rp.end
			continue
		}
		b.WriteRune(r)
		fieldStarted = true
	}
	if inQuotes {
		// Python's csv.reader raises on an unclosed quote; _split_line falls
		// back to plain split in that case.
		return plainSpans(line, delim)
	}
	flush(len(line))
	return spans
}

// plainSpans splits on a literal delimiter, matching strings.Split including
// its empty-cell and empty-delimiter behavior.
func plainSpans(line, delim string) []CellSpan {
	if delim == "" {
		if line == "" {
			return nil
		}
		var out []CellSpan
		for i := 0; i < len(line); {
			r, size := utf8.DecodeRuneInString(line[i:])
			out = append(out, CellSpan{Start: i, End: i + size, Value: string(r)})
			i += size
		}
		return out
	}
	var out []CellSpan
	start := 0
	for {
		i := strings.Index(line[start:], delim)
		if i < 0 {
			out = append(out, CellSpan{Start: start, End: len(line), Value: line[start:]})
			return out
		}
		end := start + i
		out = append(out, CellSpan{Start: start, End: end, Value: line[start:end]})
		start = end + len(delim)
	}
}

func splitCSVLine(line, delim, quote, escape string) []string {
	spans := SplitCSVSpans(line, delim, quote, escape)
	fields := make([]string, len(spans))
	for i, sp := range spans {
		fields[i] = sp.Value
	}
	return fields
}

func repr(s string) string {
	if s == "\t" {
		return `'\t'`
	}
	if !utf8.ValidString(s) {
		return "'" + s + "'"
	}
	return "'" + s + "'"
}
