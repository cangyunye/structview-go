// Package edit rewrites one field value in a parsed protocol file while
// preserving every byte outside the targeted physical line.
//
// The record number is the same 1-based body index shown in the table "#"
// column. Delimited files are edited by splicing just the target cell's byte
// range inside its line; fixed-length files are edited by splicing the byte
// range [offset, offset+len) of the field. Other lines are copied verbatim,
// including their original encoding, BOM, and line terminators.
package edit

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/cangyunye/structview-go/decode"
	"github.com/cangyunye/structview-go/detect"
	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
	"github.com/cangyunye/structview-go/textenc"
)

// Request is one value change: the 1-based body record number, a field name
// (or 1-based column number), and the new value.
type Request struct {
	Record int
	Field  string
	Value  string
}

// Change is one applied field edit, with both protocol-raw and display values.
type Change struct {
	Record    int
	LineNo    int
	FieldNo   int // 1-based within the record
	FieldName string
	OldRaw    string
	NewRaw    string
	OldValue  string
	NewValue  string
}

// LineChange previews one rewritten physical line. Fixed-length lines are
// rendered with padding made visible ("·"); delimited lines are shown as-is.
type LineChange struct {
	LineNo int
	Old    string
	New    string
}

// Result is the rebuilt file plus a summary of what changed.
type Result struct {
	Data           []byte
	Changes        []Change
	NoOps          []Change // requested fields that already held the target value
	Lines          []LineChange
	Encoding       string
	LineEnding     string
	LineEndingDesc string
	TotalLines     int
}

type tableLine struct {
	Text []byte
	EOL  []byte
}

// Apply edits data according to reqs. It parses the file with the same spec,
// format, encoding, and delimiter as read, applies the edits in memory, then
// re-parses the result to verify every changed field and to prove that no
// untouched line changed.
func Apply(data []byte, s *spec.Spec, format, encoding, delimiter string,
	reqs []Request) (*Result, error) {
	if len(reqs) == 0 {
		return nil, fmt.Errorf("没有要修改的字段")
	}
	if format == "" {
		if s != nil {
			format = s.Format
		} else {
			format = "delimited"
		}
	}
	if format == "generic" {
		format = "delimited"
	}
	if format != "fixed" && format != "delimited" {
		return nil, fmt.Errorf("当前格式 %s 不支持编辑（仅支持定长/分隔符）", format)
	}
	if encoding == "" {
		return nil, fmt.Errorf("缺少文件编码，无法安全编辑")
	}
	if textenc.Normalize(encoding) == "auto" {
		encoding, _ = textenc.Detect(data)
	}

	parseEnc := encoding
	if wide := detect.ResolveWideEncoding(encoding, data); wide != "" {
		parseEnc = wide
	}
	// The BOM is file metadata, not field content. Stripping it here keeps the
	// parsed value identical to the line table (which preserves and re-attaches
	// the BOM) and fixes UTF-16/32 BOM being decoded as a leading U+FEFF.
	parseData := textenc.StripBOM(data)
	res, err := decode.Parse(parseData, s, format, parseEnc, delimiter)
	if err != nil {
		return nil, err
	}
	defs := fieldDefs(s, res)
	if len(defs) == 0 {
		return nil, fmt.Errorf("没有可编辑的字段")
	}
	delim := delimiter
	if delim == "" {
		delim = res.Delimiter
	}
	if format == "delimited" && delim == "" {
		return nil, fmt.Errorf("未确定分隔符，无法定位字段")
	}
	quote, escape := quoteEscape(s)

	bom, lines, lineEnc, _, err := buildLineTable(data, parseEnc)
	if err != nil {
		return nil, err
	}
	origLines := append([]tableLine(nil), lines...)

	var changes []Change
	var noOps []Change
	lineChanges := make(map[int]*LineChange)
	targetLines := make(map[int]bool)
	type fieldKey struct{ record, field int }
	seen := make(map[fieldKey]bool)

	for _, req := range reqs {
		rec := findRecord(res, req.Record)
		if rec == nil {
			return nil, fmt.Errorf("记录 #%d 不存在（共 %d 条）", req.Record, len(res.Records))
		}
		li := rec.LineNo - 1
		if li < 0 || li >= len(lines) {
			return nil, fmt.Errorf("记录 #%d 的行号 %d 超出文件范围", req.Record, rec.LineNo)
		}
		fi, fd, err := resolveField(defs, req.Field)
		if err != nil {
			return nil, err
		}
		if fi >= len(rec.Fields) {
			return nil, fmt.Errorf("记录 #%d 缺少字段 %q（该行只有 %d 列）",
				req.Record, fd.Name, len(rec.Fields))
		}
		key := fieldKey{record: req.Record, field: fi}
		if seen[key] {
			return nil, fmt.Errorf("记录 #%d 字段 %s 在本次编辑中重复指定", req.Record, fd.Name)
		}
		seen[key] = true

		offset := 0
		if format == "fixed" {
			offset, err = fixedOffset(defs, fi)
			if err != nil {
				return nil, err
			}
		}
		oldRaw, newRaw, newLine, err := editOne(format, lines[li], lineEnc, fd, fi, offset,
			req.Value, delim, quote, escape)
		if err != nil {
			return nil, fmt.Errorf("记录 #%d 字段 %s: %v", req.Record, fd.Name, err)
		}
		if newRaw == oldRaw {
			value, _ := field.FormatValue(fd, oldRaw)
			noOps = append(noOps, Change{
				Record: req.Record, LineNo: rec.LineNo, FieldNo: fi + 1, FieldName: fd.Name,
				OldRaw: oldRaw, NewRaw: oldRaw, OldValue: value, NewValue: value,
			})
			continue
		}
		lines[li].Text = newLine

		oldValue, _ := field.FormatValue(fd, oldRaw)
		newValue, errMsg := field.FormatValue(fd, newRaw)
		if errMsg != "" {
			return nil, fmt.Errorf("记录 #%d 字段 %s: 新值 %q 校验失败: %s",
				req.Record, fd.Name, newRaw, errMsg)
		}
		changes = append(changes, Change{
			Record: req.Record, LineNo: rec.LineNo, FieldNo: fi + 1, FieldName: fd.Name,
			OldRaw: oldRaw, NewRaw: newRaw, OldValue: oldValue, NewValue: newValue,
		})
		if _, ok := lineChanges[li]; !ok {
			lineChanges[li] = &LineChange{
				LineNo: rec.LineNo,
				Old:    previewLine(origLines[li], lineEnc, format == "fixed"),
			}
		}
		targetLines[li] = true
	}

	lineEnding, lineEndingDesc := detect.DetectLineEnding(data, encoding)
	if len(changes) == 0 {
		return &Result{
			Data: data, Encoding: encoding, NoOps: noOps, TotalLines: len(lines),
			LineEnding: lineEnding, LineEndingDesc: lineEndingDesc,
		}, nil
	}
	for li, lc := range lineChanges {
		lc.New = previewLine(lines[li], lineEnc, format == "fixed")
	}

	newData := joinLineTable(bom, lines)
	if err := verify(data, newData, parseEnc, format, delimiter, s, res, changes, targetLines); err != nil {
		return nil, err
	}

	out := make([]LineChange, 0, len(lineChanges))
	for _, lc := range lineChanges {
		out = append(out, *lc)
	}
	sortLineChanges(out)
	return &Result{
		Data: newData, Changes: changes, NoOps: noOps, Lines: out, Encoding: encoding,
		LineEnding: lineEnding, LineEndingDesc: lineEndingDesc, TotalLines: len(lines),
	}, nil
}

func sortLineChanges(out []LineChange) {
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].LineNo < out[j-1].LineNo; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
}

func editOne(format string, line tableLine, lineEnc string, fd model.FieldDef,
	fi, offset int, input, delim, quote, escape string) (oldRaw, newRaw string, newLine []byte, err error) {
	if format == "fixed" {
		enc := lineEnc
		if fd.Encoding != "" {
			enc = fd.Encoding
		}
		if fd.Length == nil {
			return "", "", nil, fmt.Errorf("字段缺少 len")
		}
		length := *fd.Length
		if offset < 0 || offset+length > len(line.Text) {
			return "", "", nil, fmt.Errorf(
				"字段在行内不完整（偏移 %d，长度 %d，行长 %d），记录可能被截断",
				offset, length, len(line.Text))
		}
		oldRaw, err = decodeStrict(line.Text[offset:offset+length], enc)
		if err != nil {
			return "", "", nil, err
		}
		converted, err := protocolRaw(fd, input)
		if err != nil {
			return "", "", nil, err
		}
		newRaw, err = padFixed(converted, length, enc, oldRaw, fd.Type)
		if err != nil {
			return "", "", nil, err
		}
		if newRaw == oldRaw {
			return oldRaw, oldRaw, line.Text, nil
		}
		newBytes, err := encodeStrict(newRaw, enc)
		if err != nil {
			return "", "", nil, err
		}
		if len(newBytes) != length {
			return "", "", nil, fmt.Errorf("补位后 %d 字节 ≠ 字段长度 %d 字节", len(newBytes), length)
		}
		newLine = make([]byte, 0, len(line.Text))
		newLine = append(newLine, line.Text[:offset]...)
		newLine = append(newLine, newBytes...)
		newLine = append(newLine, line.Text[offset+length:]...)
		return oldRaw, newRaw, newLine, nil
	}
	text, err := decodeStrict(line.Text, lineEnc)
	if err != nil {
		return "", "", nil, err
	}
	spans := decode.SplitCSVSpans(text, delim, quote, escape)
	if fi >= len(spans) {
		return "", "", nil, fmt.Errorf("该行只有 %d 列，无法定位第 %d 列", len(spans), fi+1)
	}
	oldRaw = spans[fi].Value
	newRaw, err = protocolRaw(fd, input)
	if err != nil {
		return "", "", nil, err
	}
	if newRaw == oldRaw {
		return oldRaw, oldRaw, line.Text, nil
	}
	token, err := renderCSVCell(newRaw, spans[fi].Quoted, delim, quote)
	if err != nil {
		return "", "", nil, err
	}
	newText := text[:spans[fi].Start] + token + text[spans[fi].End:]
	if got := decode.SplitCSVSpans(newText, delim, quote, escape); len(got) != len(spans) {
		return "", "", nil, fmt.Errorf("修改后列数 %d ≠ 原列数 %d（值含分隔符/换行？）", len(got), len(spans))
	}
	newLine, err = encodeStrict(newText, lineEnc)
	if err != nil {
		return "", "", nil, err
	}
	return oldRaw, newRaw, newLine, nil
}

func fixedOffset(defs []model.FieldDef, fi int) (int, error) {
	off := 0
	for i := 0; i < fi; i++ {
		if i >= len(defs) {
			return 0, fmt.Errorf("字段序号 %d 超出范围", fi+1)
		}
		if defs[i].Length == nil {
			return 0, fmt.Errorf("字段 %s 缺少 len", defs[i].Name)
		}
		off += *defs[i].Length
	}
	return off, nil
}

func fieldDefs(s *spec.Spec, res *model.ParseResult) []model.FieldDef {
	if s != nil && len(s.Fields) > 0 {
		return s.Fields
	}
	if len(res.Records) == 0 {
		return nil
	}
	first := res.Records[0].Fields
	defs := make([]model.FieldDef, len(first))
	for i, f := range first {
		defs[i] = model.FieldDef{Name: f.Name, Type: f.Type}
	}
	return defs
}

func quoteEscape(s *spec.Spec) (string, string) {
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
	return quote, escape
}

func findRecord(res *model.ParseResult, index int) *model.Record {
	for i := range res.Records {
		if res.Records[i].Index == index {
			return &res.Records[i]
		}
	}
	return nil
}

func resolveField(defs []model.FieldDef, sel string) (int, model.FieldDef, error) {
	var hit = -1
	for i, fd := range defs {
		if fd.Name != sel {
			continue
		}
		if hit >= 0 {
			return 0, model.FieldDef{}, fmt.Errorf("字段名 %q 重复，请改用列序号选择", sel)
		}
		hit = i
	}
	if hit >= 0 {
		return hit, defs[hit], nil
	}
	if n, err := strconv.Atoi(sel); err == nil {
		if n < 1 || n > len(defs) {
			return 0, model.FieldDef{}, fmt.Errorf("字段序号 %d 超出范围（1-%d）", n, len(defs))
		}
		return n - 1, defs[n-1], nil
	}
	return 0, model.FieldDef{}, fmt.Errorf("字段 %q 不存在（可用字段: %s）", sel, fieldNames(defs))
}

func fieldNames(defs []model.FieldDef) string {
	names := make([]string, len(defs))
	for i, fd := range defs {
		names[i] = fd.Name
	}
	return strings.Join(names, ", ")
}

// buildLineTable splits the file into physical lines while preserving the BOM
// and each line's exact terminator. Wide encodings are decoded to text first so
// 0x0A/0x0D bytes inside code units are not mistaken for line breaks.
func buildLineTable(data []byte, encoding string) (bom []byte, lines []tableLine, lineEnc string, wide bool, err error) {
	payload := textenc.StripBOM(data)
	bom = data[:len(data)-len(payload)]
	lineEnc = textenc.Normalize(encoding)
	if lineEnc == "utf-8-sig" {
		lineEnc = "utf-8"
	}
	if w := detect.ResolveWideEncoding(lineEnc, data); w != "" {
		wide = true
		lineEnc = w
		text, derr := textenc.DecodeStrict(payload, w)
		if derr != nil {
			return nil, nil, "", false,
				fmt.Errorf("文件无法按 %s 严格解码，无法安全编辑: %v", w, derr)
		}
		for _, tl := range splitTextLinesWithEOL(text) {
			textBytes, e1 := encodeStrict(tl.Text, w)
			eolBytes, e2 := encodeStrict(tl.EOL, w)
			if e1 != nil || e2 != nil {
				return nil, nil, "", false, fmt.Errorf("按 %s 重新编码失败", w)
			}
			lines = append(lines, tableLine{Text: textBytes, EOL: eolBytes})
		}
		return bom, lines, lineEnc, wide, nil
	}
	return bom, splitBytesWithEOL(payload), lineEnc, false, nil
}

type textLine struct {
	Text string
	EOL  string
}

func splitTextLinesWithEOL(text string) []textLine {
	var out []textLine
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] != '\r' && text[i] != '\n' {
			continue
		}
		end, eolEnd := i, i+1
		if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
			eolEnd = i + 2
		}
		out = append(out, textLine{Text: text[start:end], EOL: text[end:eolEnd]})
		start = eolEnd
		i = eolEnd - 1
	}
	if start < len(text) {
		out = append(out, textLine{Text: text[start:]})
	}
	return out
}

func splitBytesWithEOL(data []byte) []tableLine {
	var out []tableLine
	start := 0
	for i := 0; i < len(data); i++ {
		if data[i] != '\r' && data[i] != '\n' {
			continue
		}
		end, eolEnd := i, i+1
		if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
			eolEnd = i + 2
		}
		out = append(out, tableLine{
			Text: append([]byte(nil), data[start:end]...),
			EOL:  append([]byte(nil), data[end:eolEnd]...),
		})
		start = eolEnd
		i = eolEnd - 1
	}
	if start < len(data) {
		out = append(out, tableLine{Text: append([]byte(nil), data[start:]...)})
	}
	return out
}

func joinLineTable(bom []byte, lines []tableLine) []byte {
	size := len(bom)
	for _, ln := range lines {
		size += len(ln.Text) + len(ln.EOL)
	}
	out := make([]byte, 0, size)
	out = append(out, bom...)
	for _, ln := range lines {
		out = append(out, ln.Text...)
		out = append(out, ln.EOL...)
	}
	return out
}

func previewLine(line tableLine, enc string, fixed bool) string {
	text, err := decodeStrict(line.Text, enc)
	if err != nil {
		return fmt.Sprintf("<%d 字节，无法解码>", len(line.Text))
	}
	if fixed {
		text = field.Visible(text)
	}
	return text
}

func verify(origData, newData []byte, encoding, format, delimiter string, s *spec.Spec,
	origRes *model.ParseResult, changes []Change, targetLines map[int]bool) error {
	newRes, err := decode.Parse(textenc.StripBOM(newData), s, format, encoding, delimiter)
	if err != nil {
		return fmt.Errorf("编辑结果回读失败: %v", err)
	}
	if len(newRes.Records) != len(origRes.Records) {
		return fmt.Errorf("编辑结果记录数 %d ≠ 原记录数 %d", len(newRes.Records), len(origRes.Records))
	}
	for _, ch := range changes {
		rec := findRecord(newRes, ch.Record)
		if rec == nil {
			return fmt.Errorf("编辑结果缺少记录 #%d", ch.Record)
		}
		if ch.FieldNo-1 >= len(rec.Fields) {
			return fmt.Errorf("编辑结果记录 #%d 缺少字段 %s", ch.Record, ch.FieldName)
		}
		f := rec.Fields[ch.FieldNo-1]
		if f.Raw != ch.NewRaw {
			return fmt.Errorf("编辑结果校验失败: 记录 #%d 字段 %s 原始值 %q ≠ %q",
				ch.Record, ch.FieldName, f.Raw, ch.NewRaw)
		}
		if f.Value != ch.NewValue {
			return fmt.Errorf("编辑结果校验失败: 记录 #%d 字段 %s 显示值 %q ≠ %q",
				ch.Record, ch.FieldName, f.Value, ch.NewValue)
		}
	}

	// Prove the "only the target line changed" invariant on the encoded bytes.
	_, origLines, _, _, err := buildLineTable(origData, encoding)
	if err != nil {
		return err
	}
	_, newLines, _, _, err := buildLineTable(newData, encoding)
	if err != nil {
		return err
	}
	if len(newLines) != len(origLines) {
		return fmt.Errorf("编辑结果行数 %d ≠ 原行数 %d", len(newLines), len(origLines))
	}
	for i := range origLines {
		if targetLines[i] {
			if format == "fixed" && len(newLines[i].Text) != len(origLines[i].Text) {
				return fmt.Errorf("编辑结果改动了定长记录行长 第 %d 行", i+1)
			}
			continue
		}
		if !bytes.Equal(newLines[i].Text, origLines[i].Text) ||
			!bytes.Equal(newLines[i].EOL, origLines[i].EOL) {
			return fmt.Errorf("编辑结果改动了非目标行 第 %d 行", i+1)
		}
	}
	return nil
}
