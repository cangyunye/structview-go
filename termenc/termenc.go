// Package termenc adapts the text sv exchanges with the terminal to the
// locale's character set, the way the Python version inherits it through
// sys.stdout.encoding. Go holds text as UTF-8 whatever the locale says, so a
// GBK terminal shows mojibake unless three kinds of text are converted where
// they cross the boundary:
//
//   - what sv prints, converted on its way to stdout and stderr;
//   - what the user types on the command line or into the interactive editor,
//     converted on its way in;
//   - file names, which are bytes: sv shows them as text but opens the file
//     with the bytes the user typed.
//
// The files sv parses are not part of this: their encoding comes from the
// spec, -e, or detection.
//
// Under a UTF-8 locale, and when the locale names no character set sv knows or
// none at all, nothing is converted.
package termenc

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

// EnvForce is the environment variable that sets the terminal's character set
// ahead of the locale: SV_IOENCODING=gbk, utf-8, gb18030, iso-8859-1, ...
const EnvForce = "SV_IOENCODING"

// Charset is a character set for text going to or coming from the terminal.
// The zero value is UTF-8, for which nothing is ever converted.
type Charset struct {
	name   string
	enc    encoding.Encoding // nil for UTF-8
	glyphs map[rune][]byte   // stand-ins, already encoded, for the symbols the charset lacks
	wide   []byte            // a two-cell stand-in for wide runes the charset lacks
}

var (
	UTF8    = Charset{name: "utf-8"}
	GBK     = newCharset("gbk", simplifiedchinese.GBK)
	GB18030 = newCharset("gb18030", simplifiedchinese.GB18030)
)

// standIns lists the symbols sv draws with and, for each, comma-separated
// look-alikes in the order they are tried. The ones a frame or a table cell is
// laid out with come first: every look-alike of those is one cell wide like
// the symbol it stands for, so the layout made with the original holds.
//
// GBK has all of them but the three status marks; the others come into play
// under 8-bit locales.
var standIns = map[rune]string{
	'╭': "┌,+", '╮': "┐,+", '╰': "└,+", '╯': "┘,+",
	'─': "-", '│': "|", '┬': "+", '┴': "+", '├': "+", '┤': "+", '┼': "+",
	'·': ".", '…': "~", '—': "-", '×': "x", '↑': "^", '↓': "v",
	'✓': "√,v", '✗': "×,x", '⚠': "▲,!",
	// In running text only, where the width is free.
	'→': "->,>", '←': "<-,<", '≠': "!=",
}

// wideStandIn marks a two-cell rune the charset cannot hold.
const wideStandIn = "〓"

func newCharset(name string, enc encoding.Encoding) Charset {
	c := Charset{name: name, enc: enc}
	for symbol, candidates := range standIns {
		if _, ok := encoded(enc, string(symbol)); ok {
			continue
		}
		for _, candidate := range strings.Split(candidates, ",") {
			if b, ok := encoded(enc, candidate); ok {
				if c.glyphs == nil {
					c.glyphs = map[rune][]byte{}
				}
				c.glyphs[symbol] = b
				break
			}
		}
	}
	if ansi.StringWidth(wideStandIn) == 2 {
		if b, ok := encoded(enc, wideStandIn); ok {
			c.wide = b
		}
	}
	return c
}

// encoded is s in enc, or false when the charset has no bytes for all of it.
func encoded(enc encoding.Encoding, s string) ([]byte, bool) {
	out, _, err := transform.Bytes(enc.NewEncoder(), []byte(s))
	return out, err == nil
}

// names maps a character set name, or the codeset of a locale name, to its
// charset. Keys keep only letters and digits, lower-cased: GBK, gbk, GBK and
// "zh_CN.GBK" all end up as gbk.
var names = map[string]Charset{
	// ASCII and the C locale are read as UTF-8: the terminals that still
	// carry them are UTF-8 capable, and Python prints UTF-8 under them too.
	"utf8": UTF8, "utf8sig": UTF8,
	"ascii": UTF8, "usascii": UTF8, "ansix341968": UTF8, "iso646us": UTF8, "646": UTF8,

	// GBK stands in for its subsets and aliases, GB2312 included: the bytes
	// it gives them are theirs.
	"gbk": GBK, "gb2312": GBK, "csgb2312": GBK, "csiso58gb231280": GBK,
	"cp936": GBK, "ms936": GBK, "windows936": GBK, "euccn": GBK, "ugbk": GBK, "xgbk": GBK,
	"gb18030": GB18030,
	"cp54936": GB18030,

	"koi8r": newCharset("koi8-r", charmap.KOI8R),
	"koi8u": newCharset("koi8-u", charmap.KOI8U),
}

// init adds the 8-bit charsets glibc locales are built on one by one — ISO
// 8859 and its Windows counterparts — with the names they go by.
func init() {
	// The numbers have a gap: there is no ISO 8859-12, and x/text has no
	// ISO 8859-11.
	latin := []struct {
		n int
		m *charmap.Charmap
	}{
		{1, charmap.ISO8859_1}, {2, charmap.ISO8859_2}, {3, charmap.ISO8859_3}, {4, charmap.ISO8859_4},
		{5, charmap.ISO8859_5}, {6, charmap.ISO8859_6}, {7, charmap.ISO8859_7}, {8, charmap.ISO8859_8},
		{9, charmap.ISO8859_9}, {10, charmap.ISO8859_10}, {13, charmap.ISO8859_13},
		{14, charmap.ISO8859_14}, {15, charmap.ISO8859_15}, {16, charmap.ISO8859_16},
	}
	for _, e := range latin {
		names[fmt.Sprintf("iso8859%d", e.n)] = newCharset(fmt.Sprintf("iso-8859-%d", e.n), e.m)
	}
	windows := []*charmap.Charmap{
		charmap.Windows1250, charmap.Windows1251, charmap.Windows1252, charmap.Windows1253,
		charmap.Windows1254, charmap.Windows1255, charmap.Windows1256, charmap.Windows1257,
		charmap.Windows1258,
	}
	for i, m := range windows {
		c := newCharset(fmt.Sprintf("windows-%d", 1250+i), m)
		names[fmt.Sprintf("windows%d", 1250+i)] = c
		names[fmt.Sprintf("cp%d", 1250+i)] = c
	}
	for alias, name := range map[string]string{
		"latin1": "iso88591", "l1": "iso88591", "cp819": "iso88591", "ibm819": "iso88591",
		"latin9": "iso885915",
	} {
		names[alias] = names[name]
	}
}

// Name is the canonical name of the charset: utf-8, gbk, gb18030,
// iso-8859-1, windows-1252, ...
func (c Charset) Name() string {
	if c.name == "" {
		return "utf-8"
	}
	return c.name
}

// IsUTF8 reports whether text goes through unchanged.
func (c Charset) IsUTF8() bool { return c.enc == nil }

// Lookup finds the charset of a name as a locale or a -e flag spells it: GBK,
// gb2312, ISO-8859-1, cp1252, UTF-8.
func Lookup(name string) (Charset, bool) {
	c, ok := names[normalizeName(name)]
	return c, ok
}

func normalizeName(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// FromEnv resolves the terminal's character set from getenv: SV_IOENCODING
// when it names one, otherwise the codeset of LC_ALL, LC_CTYPE or LANG, the
// first of them that is set to something.
func FromEnv(getenv func(string) string) Charset {
	if v := getenv(EnvForce); v != "" {
		if c, ok := Lookup(v); ok {
			return c
		}
	}
	name := getenv("LC_ALL")
	if name == "" {
		name = getenv("LC_CTYPE")
	}
	if name == "" {
		name = getenv("LANG")
	}
	// language_TERRITORY.codeset@modifier: the codeset runs from the first
	// dot to the modifier.
	i := strings.IndexByte(name, '.')
	if i < 0 {
		return UTF8
	}
	codeset := name[i+1:]
	if j := strings.IndexByte(codeset, '@'); j >= 0 {
		codeset = codeset[:j]
	}
	c, ok := Lookup(codeset)
	if !ok {
		return UTF8
	}
	return c
}

// Locale is the character set of what comes in from the terminal: arguments
// and typed lines.
func Locale() Charset { return FromEnv(os.Getenv) }

// For is the character set of the text written to w. Only a file carries text
// out of the process — the terminal, a pipe, a redirect — so only a file gets
// the locale's character set; a buffer or another writer inside the process
// still takes UTF-8. A Windows console is written as UTF-16 and takes UTF-8 as
// it is.
func For(w io.Writer) Charset {
	f, ok := w.(*os.File)
	if !ok {
		return UTF8
	}
	if runtime.GOOS == "windows" && term.IsTerminal(f.Fd()) {
		return UTF8
	}
	return Locale()
}

// Output is w with its text converted to the character set For gives it.
func Output(w io.Writer) io.Writer { return For(w).Writer(w) }

// Convert is s in the charset, or s itself when nothing in it changes. Since
// nothing follows s, a sequence cut off at its end is not UTF-8 either and
// goes out as it is.
func (c Charset) Convert(s string) string {
	if c.enc == nil || !hasHigh(s) {
		return s
	}
	out, rest := c.convert(nil, []byte(s))
	return string(append(out, rest...))
}

// Writer is w with the text written to it converted to the charset.
func (c Charset) Writer(w io.Writer) io.Writer {
	if c.enc == nil {
		return w
	}
	return &convWriter{w: w, c: c}
}

// Terminal is f for a program that draws the screen itself, as bubbletea
// does: f, or a stand-in that still answers "this is a terminal" — the
// program looks for a file behind its output to learn the window size and to
// use colour — but writes the text converted.
func (c Charset) Terminal(f *os.File) io.Writer {
	if c.enc == nil {
		return f
	}
	// No *os.File is embedded on purpose: its ReadFrom and WriteString would
	// be inherited along with the rest and let io.Copy and io.WriteString
	// past the conversion.
	return &convTerminal{f: f, w: c.Writer(f)}
}

type convTerminal struct {
	f *os.File
	w io.Writer
}

func (t *convTerminal) Read(p []byte) (int, error)  { return t.f.Read(p) }
func (t *convTerminal) Write(p []byte) (int, error) { return t.w.Write(p) }
func (t *convTerminal) Close() error                { return t.f.Close() }
func (t *convTerminal) Fd() uintptr                 { return t.f.Fd() }

var _ term.File = (*convTerminal)(nil)

// Decode turns bytes that came from the terminal — a command-line argument,
// a line typed into the interactive editor — into the UTF-8 sv works with.
// Text that is already valid UTF-8 is returned unchanged, so a script holding
// UTF-8 literals keeps working under any locale.
func (c Charset) Decode(s string) string {
	if c.enc == nil || utf8.ValidString(s) {
		return s
	}
	out, _, err := transform.Bytes(c.enc.NewDecoder(), []byte(s))
	if err != nil {
		return s
	}
	return string(out)
}

// Encode is s in the charset, as the bytes the OS may know a file by, or s
// itself when the charset has no bytes for all of it.
func (c Charset) Encode(s string) string {
	out, _, err := transform.Bytes(c.enc.NewEncoder(), []byte(s))
	if err != nil {
		return s
	}
	return string(out)
}

// Args is the command line converted to UTF-8; under a UTF-8 locale it is
// args itself. From here on an argument is text, and Path gives the OS back
// the bytes of a path among them.
func Args(args []string) []string {
	c := Locale()
	if c.enc == nil {
		return args
	}
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = c.Decode(a)
		if hasHigh(a) {
			Remember(out[i], a) // converted or not: these are the bytes that were typed
		}
	}
	return out
}

// typed pairs a path as sv names it, in UTF-8, with the bytes the OS knows the
// file by.
var (
	typedMu sync.Mutex
	typed   = map[string]string{}
)

// Remember records that the OS knows a file as raw while sv names it text, for
// a path put together from an argument or reported by the OS. Path is its
// reverse.
func Remember(text, raw string) {
	typedMu.Lock()
	defer typedMu.Unlock()
	typed[text] = raw
}

// Show is a path the OS reported, as text; Path gives the OS the same path
// again for it.
func Show(raw string) string {
	text := Locale().Decode(raw)
	Remember(text, raw)
	return text
}

func remembered(text string) (string, bool) {
	typedMu.Lock()
	defer typedMu.Unlock()
	raw, ok := typed[text]
	return raw, ok
}

// Path is the bytes the OS knows a file by for the path s names as text:
// those it was typed or reported as, where sv knows them (Args, Remember), and
// otherwise s itself. Under a locale that is not UTF-8, s that is not known
// is text of that locale — a path typed into a page or written in a config
// file — and is written in its character set; bytes that are not UTF-8 are a
// name as the OS reports it and stay. Windows is left out: it takes a path as
// UTF-16 and needs none of this.
func Path(s string) string {
	if raw, ok := remembered(s); ok {
		return raw
	}
	c := Locale()
	if c.enc == nil || runtime.GOOS == "windows" || !hasHigh(s) || !utf8.ValidString(s) {
		return s
	}
	return c.Encode(s)
}

func hasHigh(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

// maxPiece is how much is handed to the encoder at once, so that the room
// kept aside for its output stays small whatever the size of the text.
const maxPiece = 32 << 10

// convert appends src in the charset to dst. The second result is the start
// of an UTF-8 sequence that src cuts in two; the next call has to begin with
// it. Bytes that are not UTF-8 did not come out of sv — they are a file name
// as the OS reported it — and go out as they came in.
func (c Charset) convert(dst, src []byte) (out, rest []byte) {
	return c.convertWith(dst, src, c.standIn)
}

// convertWith is convert with the bytes to use for a rune the charset cannot
// hold: a stand-in, or an escape where the syntax has them.
func (c Charset) convertWith(dst, src []byte, standIn func([]byte, rune) []byte) (out, rest []byte) {
	for len(src) > 0 {
		if n := utf8Run(src); n > 0 {
			dst = c.encodeWith(dst, src[:n], standIn)
			src = src[n:]
		}
		if len(src) == 0 {
			break
		}
		if !utf8.FullRune(src) {
			return dst, src
		}
		dst = append(dst, src[0])
		src = src[1:]
	}
	return dst, nil
}

// utf8Run is the length of the leading run of src that is whole, valid UTF-8.
func utf8Run(src []byte) int {
	for i := 0; i < len(src); {
		if src[i] < utf8.RuneSelf {
			i++
			continue
		}
		_, n := utf8.DecodeRune(src[i:])
		if n == 1 {
			return i
		}
		i += n
	}
	return len(src)
}

func (c Charset) encode(dst, src []byte) []byte {
	return c.encodeWith(dst, src, c.standIn)
}

// encodeWith is encode with the bytes to use for a rune the charset cannot
// hold.
func (c Charset) encodeWith(dst, src []byte, standIn func([]byte, rune) []byte) []byte {
	enc := c.enc.NewEncoder()
	for len(src) > 0 {
		piece := src[:min(len(src), maxPiece)]
		for len(piece) < len(src) && src[len(piece)]&0xC0 == 0x80 {
			piece = piece[:len(piece)-1]
		}
		// Four bytes is the most any charset here gives for one byte of UTF-8.
		dst = slices.Grow(dst, 4*len(piece))
		nDst, nSrc, err := enc.Transform(dst[len(dst):cap(dst)], piece, false)
		dst = dst[:len(dst)+nDst]
		switch err {
		case nil:
			src = src[len(piece):]
			continue
		case transform.ErrShortSrc, transform.ErrShortDst:
			// Neither can happen: piece is valid UTF-8 and the room is four
			// bytes per input byte. Go by one rune rather than loop or drop
			// text if one does.
		}
		// Anything else is the encoder stopping at a rune it has no bytes for.
		enc = c.enc.NewEncoder()
		r, size := utf8.DecodeRune(src[nSrc:])
		dst = standIn(dst, r)
		src = src[nSrc+size:]
	}
	return dst
}

func (c Charset) standIn(dst []byte, r rune) []byte {
	if b, ok := c.glyphs[r]; ok {
		return append(dst, b...)
	}
	if c.wide != nil && ansi.StringWidth(string(r)) > 1 {
		return append(dst, c.wide...)
	}
	return append(dst, '?')
}

// CanEncode reports whether the charset has bytes for r. UTF-8 has them for
// every rune.
func (c Charset) CanEncode(r rune) bool {
	if c.enc == nil {
		return true
	}
	_, ok := encoded(c.enc, string(r))
	return ok
}

// ConvertJSON is Convert for a JSON document: a rune the charset cannot hold
// becomes a JSON \u escape instead of a stand-in, so nothing in the document
// is lost. That escape is only valid inside a JSON string, and a string is the
// only place a non-ASCII rune occurs in one.
func (c Charset) ConvertJSON(s string) string { return c.convertEscaped(s, jsonEscape) }

// ConvertYAML is ConvertJSON for YAML, whose escapes are \uXXXX and, above
// U+FFFF, \UXXXXXXXX — valid inside double-quoted scalars.
func (c Charset) ConvertYAML(s string) string { return c.convertEscaped(s, yamlEscape) }

func (c Charset) convertEscaped(s string, escape func(rune) string) string {
	if c.enc == nil || !hasHigh(s) {
		return s
	}
	out, rest := c.convertWith(nil, []byte(s), func(dst []byte, r rune) []byte {
		return append(dst, escape(r)...)
	})
	return string(append(out, rest...))
}

// jsonEscape is r as a JSON string escape, a surrogate pair above U+FFFF.
func jsonEscape(r rune) string {
	if r > 0xFFFF {
		r -= 0x10000
		return fmt.Sprintf(`\u%04x\u%04x`, 0xD800+(r>>10), 0xDC00+(r&0x3FF))
	}
	return fmt.Sprintf(`\u%04x`, r)
}

// yamlEscape is r as an escape for a YAML double-quoted scalar.
func yamlEscape(r rune) string {
	if r > 0xFFFF {
		return fmt.Sprintf(`\U%08x`, r)
	}
	return fmt.Sprintf(`\u%04x`, r)
}

type convWriter struct {
	w    io.Writer
	c    Charset
	rest []byte // start of an UTF-8 sequence that the last Write cut in two
}

// Write takes p as written in full once it has passed on what came of it. A
// sequence the next Write does not complete turns out not to be UTF-8 and is
// written as it is then.
func (cw *convWriter) Write(p []byte) (int, error) {
	src := p
	if len(cw.rest) > 0 {
		src = append(cw.rest, p...)
		cw.rest = nil
	}
	out, rest := cw.c.convert(nil, src)
	if len(rest) > 0 {
		cw.rest = append([]byte(nil), rest...)
	}
	if len(out) > 0 {
		if _, err := cw.w.Write(out); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}
