package edit

import (
	"fmt"
	"unicode/utf8"

	"github.com/cangyunye/structview-go/decode"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/textenc"
)

// splice rewrites one field of line and reports the raw value on both sides.
// want turns the current raw value into the value to store, so the caller can
// follow the record's own conventions. The returned line is a new byte slice;
// line itself is never modified.
func (d *Document) splice(line tableLine, part Part, fi int, fd model.FieldDef, want func(oldRaw string) string) (
	oldRaw, raw, token, pad string, newLine []byte, err error) {

	if d.Format == "fixed" {
		oldRaw, raw, pad, newLine, err = d.spliceFixed(line, part, fi, fd, want)
		return oldRaw, raw, "", pad, newLine, err
	}
	return d.spliceCell(line, fi, want)
}

// spliceFixed replaces the bytes [offset, offset+len) of the field. The line
// keeps its length; every other field and the line terminator are untouched.
func (d *Document) spliceFixed(line tableLine, part Part, fi int, fd model.FieldDef, want func(string) string) (
	oldRaw, raw, pad string, newLine []byte, err error) {

	if fd.Length == nil {
		return "", "", "", nil, fmt.Errorf("字段缺少 len")
	}
	length := *fd.Length
	offset, err := fixedOffset(d.Defs(part), fi)
	if err != nil {
		return "", "", "", nil, err
	}
	if offset+length > len(line.Text) {
		return "", "", "", nil, fmt.Errorf(
			"字段在行内不完整（偏移 %d，长度 %d，行长 %d），记录可能被截断",
			offset, length, len(line.Text))
	}
	enc := d.fieldEnc(fd)
	oldRaw, err = decodeChunk(line.Text[offset:offset+length], enc)
	if err != nil {
		return "", "", "", nil, err
	}
	raw, pad, err = padFixed(want(oldRaw), length, enc, oldRaw, fd.Type)
	if err != nil {
		return "", "", "", nil, err
	}
	if raw == oldRaw {
		return oldRaw, oldRaw, "", line.Text, nil
	}
	newBytes, err := encodeStrict(raw, enc)
	if err != nil {
		return "", "", "", nil, err
	}
	if len(newBytes) != length {
		return "", "", "", nil, fmt.Errorf("补位后 %d 字节 ≠ 字段长度 %d 字节", len(newBytes), length)
	}
	return oldRaw, raw, pad, spliceBytes(line.Text, offset, offset+length, newBytes), nil
}

// spliceCell replaces exactly the target cell's byte range in its line,
// quotes included. Every other byte of the line, including the quoting style
// of the other cells, is kept as written in the file.
func (d *Document) spliceCell(line tableLine, fi int, want func(string) string) (
	oldRaw, raw, token, pad string, newLine []byte, err error) {

	text, err := decodeStrict(line.Text, d.lineEnc)
	if err != nil {
		return "", "", "", "", nil, err
	}
	spans := decode.SplitCSVSpans(text, d.Delimiter, d.Quote, d.Escape)
	if fi >= len(spans) {
		return "", "", "", "", nil, fmt.Errorf("该行只有 %d 列，无法定位第 %d 列", len(spans), fi+1)
	}
	oldRaw = spans[fi].Value
	raw = want(oldRaw)
	if raw == oldRaw {
		return oldRaw, oldRaw, "", "", line.Text, nil
	}
	token, err = renderCSVCell(raw, spans[fi].Quoted, d.Delimiter, d.Quote)
	if err != nil {
		return "", "", "", "", nil, err
	}
	start, end, err := cellRange(line.Text, d.lineEnc, text, spans[fi].Start, spans[fi].End)
	if err != nil {
		return "", "", "", "", nil, err
	}
	tokenBytes, err := encodeStrict(token, d.lineEnc)
	if err != nil {
		return "", "", "", "", nil, err
	}
	return oldRaw, raw, token, "", spliceBytes(line.Text, start, end, tokenBytes), nil
}

// spliceBytes returns b with [start, end) replaced by repl.
func spliceBytes(b []byte, start, end int, repl []byte) []byte {
	out := make([]byte, 0, len(b)-(end-start)+len(repl))
	out = append(out, b[:start]...)
	out = append(out, repl...)
	out = append(out, b[end:]...)
	return out
}

// cellRange maps the half-open [start, end) byte range of a cell in the
// decoded text of a line back to its byte range in the encoded line. Text and
// bytes are walked in lockstep, one rune at a time, so a splice never has to
// re-encode the bytes around the cell: some encodings store one character in
// more than one way (GBK holds '€' as 0x80 and as A2E3) and re-encoding would
// silently replace the file's own choice.
func cellRange(line []byte, enc string, text string, start, end int) (int, int, error) {
	if enc == "utf-8" {
		// Strictly decoded UTF-8 is the line's own bytes.
		return start, end, nil
	}
	bi, bStart, bEnd := 0, -1, -1
	// The whole line is walked even after both offsets are known, so a line
	// whose byte layout does not follow encodedLen is rejected outright.
	for ti := 0; ti < len(text); {
		if ti == start {
			bStart = bi
		}
		if ti == end {
			bEnd = bi
		}
		r, size := utf8.DecodeRuneInString(text[ti:])
		n, ok := encodedLen(line, bi, r, enc)
		if !ok || bi+n > len(line) {
			return 0, 0, fmt.Errorf("无法在原始字节中定位单元格（编码 %s）", enc)
		}
		ti += size
		bi += n
	}
	if start == len(text) {
		bStart = bi
	}
	if end == len(text) {
		bEnd = bi
	}
	if bStart < 0 || bEnd < 0 || bi != len(line) {
		return 0, 0, fmt.Errorf("无法在原始字节中定位单元格（编码 %s）", enc)
	}
	return bStart, bEnd, nil
}

// encodedLen returns the width in bytes of the rune stored at line[i]. The
// boundaries follow the x/text decoders, which have already accepted the line
// by the time this runs: GBK and GB18030 lead bytes are 0x81-0xFE (0x80 is a
// one-byte '€'), and a GB18030 lead byte followed by a digit opens a 4-byte
// sequence.
func encodedLen(line []byte, i int, r rune, enc string) (int, bool) {
	switch enc {
	case "latin-1":
		return 1, true
	case "gbk":
		if b := line[i]; b >= 0x81 && b <= 0xFE {
			return 2, true
		}
		return 1, true
	case "gb18030":
		if b := line[i]; b >= 0x81 && b <= 0xFE {
			if i+1 < len(line) && line[i+1] >= '0' && line[i+1] <= '9' {
				return 4, true
			}
			return 2, true
		}
		return 1, true
	case "utf-16-le", "utf-16-be":
		if r > 0xFFFF {
			return 4, true
		}
		return 2, true
	case "utf-32-le", "utf-32-be":
		return 4, true
	}
	return 0, false
}

// decodeChunk strictly decodes one fixed-length field.
func decodeChunk(chunk []byte, enc string) (string, error) {
	enc = textenc.Normalize(enc)
	if enc == "utf-8-sig" {
		enc = "utf-8"
	}
	s, err := textenc.DecodeStrict(chunk, enc)
	if err != nil {
		return "", fmt.Errorf("无法按 %s 严格解码目标字段: %v", enc, err)
	}
	return s, nil
}

// decodedLine decodes a line for inspection, falling back to replacement when
// it is not strictly valid.
func decodedLine(b []byte, enc string) string {
	s, err := decodeStrict(b, enc)
	if err != nil {
		s, _ = textenc.Decode(b, enc)
	}
	return s
}
