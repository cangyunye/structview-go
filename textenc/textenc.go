package textenc

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

var aliases = map[string]string{
	"utf8":      "utf-8",
	"utf-8":     "utf-8",
	"gb2312":    "gb18030",
	"gbk":       "gbk",
	"cp936":     "gbk",
	"gb18030":   "gb18030",
	"latin1":    "latin-1",
	"latin-1":   "latin-1",
	"utf-8-sig": "utf-8-sig",
}

var boms = []struct {
	bom []byte
	enc string
}{
	{[]byte{0xEF, 0xBB, 0xBF}, "utf-8-sig"},
	{[]byte{0xFF, 0xFE, 0x00, 0x00}, "utf-32-le"},
	{[]byte{0x00, 0x00, 0xFE, 0xFF}, "utf-32-be"},
	{[]byte{0xFF, 0xFE}, "utf-16-le"},
	{[]byte{0xFE, 0xFF}, "utf-16-be"},
}

// Normalize maps common aliases to the canonical encoding names used here.
func Normalize(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if v, ok := aliases[n]; ok {
		return v
	}
	return strings.TrimSpace(name)
}

// Detect runs the Python-compatible auto chain: BOM -> strict UTF-8 ->
// GB18030 -> Latin-1.
func Detect(data []byte) (string, []string) {
	var notes []string
	for _, b := range boms {
		if bytes.HasPrefix(data, b.bom) {
			notes = append(notes, fmt.Sprintf("命中 %s BOM", b.enc))
			return b.enc, notes
		}
	}
	if utf8.Valid(data) {
		notes = append(notes, "utf-8 严格解码通过")
		return "utf-8", notes
	}
	if _, err := DecodeStrict(data, "gb18030"); err == nil {
		notes = append(notes, "utf-8 失败，gb18030（GBK 超集）解码通过")
		return "gb18030", notes
	}
	notes = append(notes, "utf-8 / gb18030 均失败，按 latin-1 兜底")
	return "latin-1", notes
}

// Resolve implements CLI > spec (falling back on strict failure) > auto.
func Resolve(specEnc, cliEnc string, data []byte) (string, []string) {
	var notes []string
	if cliEnc != "" {
		enc := Normalize(cliEnc)
		if specEnc != "" {
			notes = append(notes, fmt.Sprintf("CLI 强制编码 %s（覆盖 spec 声明）", enc))
		} else {
			notes = append(notes, fmt.Sprintf("CLI 指定编码 %s", enc))
		}
		if enc == "auto" {
			e2, n2 := Detect(data)
			return e2, append(notes, n2...)
		}
		return enc, notes
	}
	if specEnc != "" && Normalize(specEnc) != "auto" {
		enc := Normalize(specEnc)
		if _, err := DecodeStrict(data, enc); err != nil {
			notes = append(notes, fmt.Sprintf("spec 声明编码 %s 无法严格解码，降级 auto 探测", enc))
			e2, n2 := Detect(data)
			return e2, append(notes, n2...)
		}
		if (enc == "gbk" || enc == "gb18030") && utf8.Valid(data) {
			notes = append(notes, fmt.Sprintf("注意：数据可按 utf-8 严格解码，但 spec 声明 %s；如出现乱码可用 -e utf-8 覆盖", enc))
		}
		notes = append(notes, fmt.Sprintf("使用 spec 声明编码 %s", enc))
		return enc, notes
	}
	e2, n2 := Detect(data)
	return e2, append(notes, n2...)
}

// StripBOM removes a leading BOM if one of the supported signatures matches.
func StripBOM(data []byte) []byte {
	for _, b := range boms {
		if bytes.HasPrefix(data, b.bom) {
			return data[len(b.bom):]
		}
	}
	return data
}

// DecodeStrict decodes without replacing invalid sequences.
func DecodeStrict(data []byte, enc string) (string, error) {
	enc = Normalize(enc)
	switch enc {
	case "utf-8":
		if !utf8.Valid(data) {
			return "", errors.New("invalid utf-8")
		}
		return string(data), nil
	case "utf-8-sig":
		data = StripBOM(data)
		if !utf8.Valid(data) {
			return "", errors.New("invalid utf-8")
		}
		return string(data), nil
	case "utf-16-le":
		return decodeUTF16Strict(data, false)
	case "utf-16-be":
		return decodeUTF16Strict(data, true)
	case "utf-32-le":
		return decodeUTF32Strict(data, false)
	case "utf-32-be":
		return decodeUTF32Strict(data, true)
	case "latin-1":
		return string(runeSlice(data)), nil
	default:
		dec, ok := encodingFor(enc)
		if !ok {
			return "", fmt.Errorf("unknown encoding %s", enc)
		}
		out, _, err := transform.Bytes(dec.NewDecoder(), data)
		if err != nil {
			return "", err
		}
		text := string(out)
		// x/text decoders sometimes replace invalid bytes with U+FFFD without
		// returning an error; treat that as a strict-decode failure to match
		// Python's errors="strict".
		if strings.ContainsRune(text, '\uFFFD') {
			return "", errors.New("invalid sequence")
		}
		return text, nil
	}
}

// Decode decodes and replaces invalid sequences with U+FFFD, returning notes
// compatible with the Python implementation.
func Decode(data []byte, enc string) (string, []string) {
	enc = Normalize(enc)
	text, err := DecodeStrict(data, enc)
	if err == nil {
		return text, nil
	}
	var notes []string
	switch enc {
	case "utf-8", "utf-8-sig":
		if enc == "utf-8-sig" {
			data = StripBOM(data)
		}
		text, bad := replaceUTF8(data)
		notes = append(notes, fmt.Sprintf("编码 %s 存在 %d 个无法解码字符（以 � 显示），可用 -e 强制其它编码", enc, bad))
		return text, notes
	case "utf-16-le", "utf-16-be":
		be := enc == "utf-16-be"
		text, bad := decodeUTF16Replace(data, be)
		notes = append(notes, fmt.Sprintf("编码 %s 存在 %d 个无法解码字符（以 � 显示），可用 -e 强制其它编码", enc, bad))
		return text, notes
	case "utf-32-le", "utf-32-be":
		be := enc == "utf-32-be"
		text, bad := decodeUTF32Replace(data, be)
		notes = append(notes, fmt.Sprintf("编码 %s 存在 %d 个无法解码字符（以 � 显示），可用 -e 强制其它编码", enc, bad))
		return text, notes
	case "latin-1":
		return string(runeSlice(data)), nil
	default:
		dec, ok := encodingFor(enc)
		if !ok {
			text, bad := replaceUTF8(data)
			notes = append(notes, fmt.Sprintf("未知编码 %s，按 utf-8 替换解码", enc))
			_ = bad
			return text, notes
		}
		text, bad := decodeWithReplacement(data, dec)
		notes = append(notes, fmt.Sprintf("编码 %s 存在 %d 个无法解码字符（以 � 显示），可用 -e 强制其它编码", enc, bad))
		return text, notes
	}
}

// DecodeChunk decodes a fixed-width chunk, ignoring notes.
func DecodeChunk(data []byte, enc string) string {
	text, _ := Decode(data, enc)
	return text
}

// Encode converts text back to bytes in enc. It is used by the encoding-aware
// line splitter to re-encode individual lines without adding a BOM.
func Encode(s, enc string) ([]byte, error) {
	enc = Normalize(enc)
	switch enc {
	case "utf-8", "utf-8-sig":
		return []byte(s), nil
	case "latin-1":
		out := make([]byte, 0, len(s))
		for _, r := range s {
			out = append(out, byte(r))
		}
		return out, nil
	case "utf-16-le", "utf-16-be":
		units := utf16.Encode([]rune(s))
		out := make([]byte, len(units)*2)
		be := enc == "utf-16-be"
		for i, u := range units {
			if be {
				out[i*2] = byte(u >> 8)
				out[i*2+1] = byte(u)
			} else {
				out[i*2] = byte(u)
				out[i*2+1] = byte(u >> 8)
			}
		}
		return out, nil
	case "utf-32-le", "utf-32-be":
		runes := []rune(s)
		out := make([]byte, len(runes)*4)
		be := enc == "utf-32-be"
		for i, r := range runes {
			v := uint32(r)
			if be {
				out[i*4] = byte(v >> 24)
				out[i*4+1] = byte(v >> 16)
				out[i*4+2] = byte(v >> 8)
				out[i*4+3] = byte(v)
			} else {
				out[i*4] = byte(v)
				out[i*4+1] = byte(v >> 8)
				out[i*4+2] = byte(v >> 16)
				out[i*4+3] = byte(v >> 24)
			}
		}
		return out, nil
	default:
		encd, ok := encodingFor(enc)
		if !ok {
			return nil, fmt.Errorf("unknown encoding %s", enc)
		}
		out, _, err := transform.Bytes(encd.NewEncoder(), []byte(s))
		return out, err
	}
}

// EncodeLen returns the byte length of s in the requested encoding, matching
// the detail view's "(n bytes)" suffix.
func EncodeLen(s, enc string) int {
	enc = Normalize(enc)
	switch enc {
	case "utf-8", "utf-8-sig", "latin-1":
		return len([]byte(s))
	case "utf-16-le", "utf-16-be":
		return len(utf16.Encode([]rune(s))) * 2
	case "utf-32-le", "utf-32-be":
		return len([]rune(s)) * 4
	default:
		dec, ok := encodingFor(enc)
		if !ok {
			return len([]byte(s))
		}
		out, _, err := transform.Bytes(dec.NewEncoder(), []byte(s))
		if err != nil {
			return len([]byte(s))
		}
		return len(out)
	}
}

// Valid reports whether data decodes strictly in enc.
func Valid(data []byte, enc string) bool {
	_, err := DecodeStrict(data, enc)
	return err == nil
}

func encodingFor(name string) (encoding.Encoding, bool) {
	switch name {
	case "gbk":
		return simplifiedchinese.GBK, true
	case "gb18030":
		return simplifiedchinese.GB18030, true
	case "latin-1":
		return charmap.ISO8859_1, true
	default:
		return nil, false
	}
}

func runeSlice(data []byte) []rune {
	out := make([]rune, len(data))
	for i, b := range data {
		out[i] = rune(b)
	}
	return out
}

func replaceUTF8(data []byte) (string, int) {
	var b strings.Builder
	bad := 0
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size == 1 {
			b.WriteRune('\uFFFD')
			bad++
			data = data[1:]
			continue
		}
		b.WriteRune(r)
		data = data[size:]
	}
	return b.String(), bad
}

func decodeUTF16Strict(data []byte, bigEndian bool) (string, error) {
	if len(data)%2 != 0 {
		return "", errors.New("odd utf-16 length")
	}
	units := make([]uint16, 0, len(data)/2)
	for i := 0; i+1 < len(data); i += 2 {
		if bigEndian {
			units = append(units, uint16(data[i])<<8|uint16(data[i+1]))
		} else {
			units = append(units, uint16(data[i+1])<<8|uint16(data[i]))
		}
	}
	for i := 0; i < len(units); i++ {
		u := units[i]
		switch {
		case u >= 0xD800 && u <= 0xDBFF:
			if i+1 >= len(units) || units[i+1] < 0xDC00 || units[i+1] > 0xDFFF {
				return "", errors.New("invalid utf-16 surrogate")
			}
			i++
		case u >= 0xDC00 && u <= 0xDFFF:
			return "", errors.New("invalid utf-16 surrogate")
		}
	}
	return string(utf16.Decode(units)), nil
}

func decodeUTF16Replace(data []byte, bigEndian bool) (string, int) {
	var b strings.Builder
	bad := 0
	for i := 0; i+1 < len(data); i += 2 {
		var u uint16
		if bigEndian {
			u = uint16(data[i])<<8 | uint16(data[i+1])
		} else {
			u = uint16(data[i+1])<<8 | uint16(data[i])
		}
		if u >= 0xD800 && u <= 0xDBFF {
			if i+3 < len(data) {
				var u2 uint16
				if bigEndian {
					u2 = uint16(data[i+2])<<8 | uint16(data[i+3])
				} else {
					u2 = uint16(data[i+3])<<8 | uint16(data[i+2])
				}
				if u2 >= 0xDC00 && u2 <= 0xDFFF {
					b.WriteRune(utf16.DecodeRune(rune(u), rune(u2)))
					i += 2
					continue
				}
			}
			b.WriteRune('\uFFFD')
			bad++
			continue
		}
		if u >= 0xDC00 && u <= 0xDFFF {
			b.WriteRune('\uFFFD')
			bad++
			continue
		}
		b.WriteRune(rune(u))
	}
	if len(data)%2 != 0 {
		b.WriteRune('\uFFFD')
		bad++
	}
	return b.String(), bad
}

func decodeUTF32Strict(data []byte, bigEndian bool) (string, error) {
	if len(data)%4 != 0 {
		return "", errors.New("invalid utf-32 length")
	}
	var b strings.Builder
	for i := 0; i+3 < len(data); i += 4 {
		var u uint32
		if bigEndian {
			u = uint32(data[i])<<24 | uint32(data[i+1])<<16 | uint32(data[i+2])<<8 | uint32(data[i+3])
		} else {
			u = uint32(data[i+3])<<24 | uint32(data[i+2])<<16 | uint32(data[i+1])<<8 | uint32(data[i])
		}
		r := rune(u)
		if !utf8.ValidRune(r) || (r >= 0xD800 && r <= 0xDFFF) {
			return "", errors.New("invalid utf-32 codepoint")
		}
		b.WriteRune(r)
	}
	return b.String(), nil
}

func decodeUTF32Replace(data []byte, bigEndian bool) (string, int) {
	var b strings.Builder
	bad := 0
	i := 0
	for ; i+3 < len(data); i += 4 {
		var u uint32
		if bigEndian {
			u = uint32(data[i])<<24 | uint32(data[i+1])<<16 | uint32(data[i+2])<<8 | uint32(data[i+3])
		} else {
			u = uint32(data[i+3])<<24 | uint32(data[i+2])<<16 | uint32(data[i+1])<<8 | uint32(data[i])
		}
		r := rune(u)
		if !utf8.ValidRune(r) || (r >= 0xD800 && r <= 0xDFFF) {
			b.WriteRune('\uFFFD')
			bad++
			continue
		}
		b.WriteRune(r)
	}
	if i < len(data) {
		b.WriteRune('\uFFFD')
		bad++
	}
	return b.String(), bad
}

func decodeWithReplacement(data []byte, enc encoding.Encoding) (string, int) {
	var out strings.Builder
	bad := 0
	src := data
	for len(src) > 0 {
		dst := make([]byte, len(src)*4+16)
		dec := enc.NewDecoder()
		nDst, nSrc, err := dec.Transform(dst, src, true)
		out.Write(dst[:nDst])
		if err == nil {
			if nSrc == 0 {
				break
			}
			src = src[nSrc:]
			continue
		}
		if err == transform.ErrShortDst {
			continue
		}
		out.WriteRune('\uFFFD')
		bad++
		if nSrc <= 0 {
			nSrc = 1
		}
		src = src[nSrc:]
	}
	text := out.String()
	if n := strings.Count(text, "\uFFFD"); n > bad {
		bad = n
	}
	return text, bad
}
