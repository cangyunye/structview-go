package termenc

import (
	"bytes"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"golang.org/x/text/transform"
)

func envOf(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

func decode(c Charset, s string) (string, error) {
	out, _, err := transform.Bytes(c.enc.NewDecoder(), []byte(s))
	return string(out), err
}

// convertIs checks, case by case, that what Convert gives for in reads back
// as want once it is decoded in the charset again.
func convertIs(t *testing.T, c Charset, cases []struct{ in, want string }) {
	t.Helper()
	for _, tc := range cases {
		got, err := decode(c, c.Convert(tc.in))
		if err != nil || got != tc.want {
			t.Errorf("%s.Convert(%q) reads back as %q, %v; want %q", c.Name(), tc.in, got, err, tc.want)
		}
	}
}

func TestFromEnv(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"nothing set", nil, "utf-8"},
		{"C", map[string]string{"LANG": "C"}, "utf-8"},
		{"POSIX", map[string]string{"LANG": "POSIX"}, "utf-8"},
		{"ascii", map[string]string{"LANG": "C.ANSI_X3.4-1968"}, "utf-8"},
		{"utf-8", map[string]string{"LANG": "zh_CN.UTF-8"}, "utf-8"},
		{"utf8 lowercase", map[string]string{"LANG": "C.utf8"}, "utf-8"},
		{"no codeset", map[string]string{"LANG": "zh_CN"}, "utf-8"},
		{"unknown codeset", map[string]string{"LANG": "xx_YY.UNKNOWN"}, "utf-8"},
		{"gbk", map[string]string{"LANG": "zh_CN.GBK"}, "gbk"},
		{"gbk lowercase", map[string]string{"LANG": "zh_CN.gbk"}, "gbk"},
		{"gb2312 is gbk", map[string]string{"LANG": "zh_CN.GB2312"}, "gbk"},
		{"ugbk", map[string]string{"LANG": "zh_CN.ugbk"}, "gbk"},
		{"gb18030", map[string]string{"LANG": "zh_CN.GB18030"}, "gb18030"},
		{"latin-1", map[string]string{"LANG": "en_US.ISO8859-1"}, "iso-8859-1"},
		{"latin-1 dashes", map[string]string{"LANG": "en_US.ISO-8859-1"}, "iso-8859-1"},
		{"latin1 alias", map[string]string{"LANG": "en_US.LATIN1"}, "iso-8859-1"},
		{"windows-1252", map[string]string{"LANG": "en_US.CP1252"}, "windows-1252"},
		{"koi8-r", map[string]string{"LANG": "ru_RU.KOI8-R"}, "koi8-r"},
		{"big5 is not known", map[string]string{"LANG": "zh_TW.Big5"}, "utf-8"},
		{"modifier after codeset", map[string]string{"LANG": "de_DE.UTF-8@euro"}, "utf-8"},
		{"LC_ALL over LANG", map[string]string{"LC_ALL": "zh_CN.GBK", "LANG": "C.UTF-8"}, "gbk"},
		{"LC_CTYPE over LANG", map[string]string{"LC_CTYPE": "zh_CN.GBK", "LANG": "C.UTF-8"}, "gbk"},
		{"empty LC_ALL is unset", map[string]string{"LC_ALL": "", "LC_CTYPE": "zh_CN.GBK", "LANG": "C.UTF-8"}, "gbk"},
		{"empty LANG, then LC_CTYPE", map[string]string{"LC_CTYPE": "zh_CN.GBK", "LANG": ""}, "gbk"},
		{"SV_IOENCODING over locale", map[string]string{"SV_IOENCODING": "gbk", "LANG": "C.UTF-8"}, "gbk"},
		{"SV_IOENCODING back to utf-8", map[string]string{"SV_IOENCODING": "utf-8", "LC_ALL": "zh_CN.GBK"}, "utf-8"},
		{"unknown SV_IOENCODING falls back to the locale", map[string]string{"SV_IOENCODING": "bogus", "LC_ALL": "zh_CN.GBK"}, "gbk"},
		{"empty SV_IOENCODING is unset", map[string]string{"SV_IOENCODING": "", "LC_ALL": "zh_CN.GBK"}, "gbk"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FromEnv(envOf(tc.env)).Name(); got != tc.want {
				t.Errorf("FromEnv(%v).Name() = %q, want %q", tc.env, got, tc.want)
			}
		})
	}
}

func TestLookup(t *testing.T) {
	for _, name := range []string{"GBK", "gbk", "cp936", "GB2312", "gb-2312"} {
		if c, ok := Lookup(name); !ok || c.Name() != "gbk" {
			t.Errorf("Lookup(%q) = %v, %v; want gbk", name, c.Name(), ok)
		}
	}
	if c, ok := Lookup("ISO-8859-1"); !ok || c.Name() != "iso-8859-1" {
		t.Errorf("Lookup(ISO-8859-1) = %v, %v", c.Name(), ok)
	}
	if _, ok := Lookup("no such charset"); ok {
		t.Error("Lookup of an unknown name succeeded")
	}
}

func TestUTF8ConvertsNothing(t *testing.T) {
	t.Setenv("SV_IOENCODING", "utf-8")
	s := "✓ 已修改 ╭──╮ 中文 😀 \xd5\xcb"
	if got := UTF8.Convert(s); got != s {
		t.Errorf("UTF8.Convert changed the text: %q", got)
	}
	var buf bytes.Buffer
	if _, err := UTF8.Writer(&buf).Write([]byte(s)); err != nil || buf.String() != s {
		t.Errorf("UTF8.Writer wrote %q, %v", buf.String(), err)
	}
	if got := UTF8.Decode(s); got != s {
		t.Errorf("UTF8.Decode changed the text: %q", got)
	}
	if r, w, err := os.Pipe(); err == nil {
		defer r.Close()
		defer w.Close()
		if UTF8.Terminal(w) != io.Writer(w) {
			t.Error("UTF8.Terminal wrapped the file")
		}
	}
	args := []string{"a", "\xd5\xcb"}
	if got := Args(args); &got[0] != &args[0] {
		t.Error("Args copied the command line under a UTF-8 locale")
	}
}

func TestConvertGBK(t *testing.T) {
	// "\xd5\xcb" is 账 in GBK, a byte pair that is not valid UTF-8.
	convertIs(t, GBK, []struct{ in, want string }{
		{"ascii only, \x1b[31mcolour\x1b[0m too", "ascii only, \x1b[31mcolour\x1b[0m too"},
		{"中文", "中文"},
		{"✓ 已修改", "√ 已修改"},
		{"✗ 文件不存在", "× 文件不存在"},
		{"⚠ 共 2 条警告", "▲ 共 2 条警告"},
		{"╭──┬──╮", "╭──┬──╮"}, // cp936, which GBK is taken as, has the rounded frame
		{"·×—…←↑→↓≠─│┬┴├┤┼", "·×—…←↑→↓≠─│┬┴├┤┼"},
		{"café αβ", "café αβ"},          // and the accented Latin and the Greek
		{"\uFFFD", "?"},                 // a byte the file encoding could not decode
		{"A😀B", "A〓B"},                  // two cells wide: keeps the row in line
		{"文件 \xd5\xcb.csv", "文件 账.csv"}, // a file name the OS reported in GBK goes out as it came
		{"\xd5\xcb", "账"},               // even when it is the last thing on the line
	})
	// The bytes are the ones glibc's iconv gives for GBK.
	for _, tc := range []struct{ in, want string }{{"中文", "\xd6\xd0\xce\xc4"}, {"✓", "\xa1\xcc"}, {"✗", "\xa1\xc1"}, {"⚠", "\xa1\xf8"}} {
		if got := GBK.Convert(tc.in); got != tc.want {
			t.Errorf("GBK.Convert(%q) = %x, want %x", tc.in, got, tc.want)
		}
	}
}

func TestConvertGB18030(t *testing.T) {
	// GB18030 has bytes for every rune, so nothing is replaced: the status
	// marks keep their shape and even an emoji survives.
	convertIs(t, GB18030, []struct{ in, want string }{
		{"中文", "中文"},
		{"✓ 已修改", "✓ 已修改"},
		{"╭──╮", "╭──╮"},
		{"😀", "😀"},
		{"\uFFFD", "\uFFFD"},
		{"文件 \xd5\xcb", "文件 账"},
	})
	if GB18030.Convert("✓") == GBK.Convert("✓") {
		t.Error("GB18030 replaced ✓ the way GBK does")
	}
}

func TestConvertLatin1(t *testing.T) {
	latin, ok := Lookup("iso-8859-1")
	if !ok {
		t.Fatal("iso-8859-1 is not a known charset")
	}
	convertIs(t, latin, []struct{ in, want string }{
		{"café", "café"},
		{"✓ ok", "v ok"},
		{"✗ 错误", "× ??"},
		{"⚠ warn", "! warn"},
		{"╭─┬─╮", "+-+-+"},
		{"a · b → c ≠ d …", "a · b -> c != d ~"}, // · is Latin-1's own
		// No two-cell stand-in, and no room for one, in this charset.
		{"中文", "??"},
		{"😀", "?"},
		// Raw bytes pass as they are.
		{"\xd5\xcb", "ÕË"},
	})
}

// TestEscapedConversion pins the form json and yaml use: a rune the charset
// cannot hold becomes an escape inside a quoted string, not a stand-in.
func TestEscapedConversion(t *testing.T) {
	for _, tc := range []struct {
		got, want string
	}{
		{GBK.ConvertJSON("中😀"), "\xd6\xd0" + `\ud83d\ude00`},
		{GBK.ConvertYAML("中😀"), "\xd6\xd0" + `\U0001f600`},
		{GBK.ConvertJSON("✓"), `\u2713`}, // data keeps its value, no stand-in
		{UTF8.ConvertJSON("中😀"), "中😀"},
		{UTF8.ConvertYAML("中😀"), "中😀"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
	if !GBK.CanEncode('中') || GBK.CanEncode('😀') || !UTF8.CanEncode('😀') {
		t.Error("CanEncode does not follow the charset")
	}
}

func TestStandInsKeepTheWidth(t *testing.T) {
	latin, _ := Lookup("iso-8859-1")
	// GBK lacks the three status marks and nothing else sv is drawn with.
	if len(GBK.glyphs) != 3 || GBK.glyphs['✓'] == nil || GBK.glyphs['✗'] == nil || GBK.glyphs['⚠'] == nil {
		t.Errorf("GBK has stand-ins for %d symbols; want exactly ✓ ✗ ⚠", len(GBK.glyphs))
	}
	if len(GB18030.glyphs) != 0 {
		t.Errorf("GB18030 has stand-ins for %d symbols; it has bytes for everything", len(GB18030.glyphs))
	}
	// Symbols a frame or a table cell is laid out with, and the status marks.
	for _, symbol := range "╭╮╰╯─│┬┴├┤┼·…—×↑↓✓✗⚠" {
		for _, c := range []Charset{GBK, GB18030, latin} {
			b, ok := c.glyphs[symbol]
			if !ok {
				continue
			}
			text, err := decode(c, string(b))
			if err != nil {
				t.Fatalf("%s: the stand-in for %q does not decode: %v", c.Name(), symbol, err)
			}
			if got, want := ansi.StringWidth(text), ansi.StringWidth(string(symbol)); got != want {
				t.Errorf("%s: the stand-in %q for %q is %d cells wide, the symbol %d", c.Name(), text, symbol, got, want)
			}
		}
	}
	if _, ok := latin.glyphs['→']; !ok {
		t.Error("iso-8859-1 has no stand-in for →")
	}
}

func TestWriterJoinsRunesSplitOverWrites(t *testing.T) {
	var buf bytes.Buffer
	w := GBK.Writer(&buf)
	// "中" is e4 b8 ad in UTF-8.
	if n, err := w.Write([]byte("中")[:2]); n != 2 || err != nil {
		t.Fatalf("Write returned %d, %v", n, err)
	}
	if n, err := w.Write([]byte("中")[2:]); n != 1 || err != nil {
		t.Fatalf("Write returned %d, %v", n, err)
	}
	if got := buf.Bytes(); !bytes.Equal(got, []byte("\xd6\xd0")) {
		t.Errorf("a rune split over two Writes gave %x, want d6d0", got)
	}
}

func TestWriterTakesAnUnfinishedStartAsRawBytes(t *testing.T) {
	// \xd5 could be the first byte of a UTF-8 rune, so the first Write holds
	// it back; "\x2e" then shows it was 账's lead byte cut off by the caller.
	var buf bytes.Buffer
	w := GBK.Writer(&buf)
	for _, p := range []byte{'\xd5', 0x2e} {
		if n, err := w.Write([]byte{p}); n != 1 || err != nil {
			t.Fatalf("Write returned %d, %v", n, err)
		}
	}
	if got := buf.Bytes(); !bytes.Equal(got, []byte("\xd5\x2e")) {
		t.Errorf("got %x, want d5 2e", got)
	}
}

func TestWriterAcrossPieceBoundaries(t *testing.T) {
	// maxPiece is not a multiple of three, so both a piece boundary and a
	// Write can fall inside the third byte of "中".
	if maxPiece%3 == 0 {
		t.Fatalf("maxPiece = %d leaves no boundary inside a three-byte rune", maxPiece)
	}
	src := []byte(strings.Repeat("中", 2*maxPiece/3+2))
	want := bytes.Repeat([]byte("\xd6\xd0"), len(src)/3)

	var buf bytes.Buffer
	w := GBK.Writer(&buf)
	if n, err := w.Write(src[:maxPiece]); n != maxPiece || err != nil {
		t.Fatalf("Write returned %d, %v", n, err)
	}
	if n, err := w.Write(src[maxPiece:]); n != len(src)-maxPiece || err != nil {
		t.Fatalf("Write returned %d, %v", n, err)
	}
	if got := buf.Bytes(); !bytes.Equal(got, want) {
		t.Errorf("%d bytes in, %d bytes out split at %d, want %d", len(src), len(got), maxPiece, len(want))
	}

	buf.Reset()
	w = GBK.Writer(&buf)
	if n, err := w.Write(src); n != len(src) || err != nil {
		t.Fatalf("Write returned %d, %v", n, err)
	}
	if got := buf.Bytes(); !bytes.Equal(got, want) {
		t.Errorf("%d bytes in, %d bytes out in one Write, want %d", len(src), len(got), len(want))
	}
}

func TestWriterReportsAFailingWriter(t *testing.T) {
	w := GBK.Writer(failingWriter{})
	if n, err := w.Write([]byte("中文")); n != 0 || err == nil {
		t.Errorf("Write over a failing writer returned %d, %v; want 0 and the error", n, err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestTerminalStillLooksLikeATerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	out := GBK.Terminal(w)
	f, ok := out.(term.File)
	if !ok {
		t.Fatalf("GBK.Terminal gave a %T, which is not a term.File", out)
	}
	if f.Fd() != w.Fd() {
		t.Errorf("the stand-in hides the terminal: fd %d, want %d", f.Fd(), w.Fd())
	}
	// io.Copy and io.WriteString take a shortcut past Write when the writer
	// has these; the stand-in must not offer it.
	if _, ok := out.(io.ReaderFrom); ok {
		t.Error("the stand-in lets io.Copy bypass the conversion")
	}
	if _, ok := out.(io.StringWriter); ok {
		t.Error("the stand-in lets io.WriteString bypass the conversion")
	}
	if _, err := io.Copy(out, strings.NewReader("✓ 中文")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(out, "！"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatal(err)
	}
	if got, err := decode(GBK, buf.String()); err != nil || got != "√ 中文！" {
		t.Errorf("the terminal received %q, %v; want \"√ 中文！\"", got, err)
	}
}

func TestDecode(t *testing.T) {
	if got := GBK.Decode("\xd6\xd0\xce\xc4.csv"); got != "中文.csv" {
		t.Errorf("GBK.Decode gave %q, want 中文.csv", got)
	}
	// Text that is already UTF-8 is not taken for GBK, so a script holding
	// UTF-8 literals keeps working under the locale.
	for _, s := range []string{"中文.csv", "ascii", ""} {
		if got := GBK.Decode(s); got != s {
			t.Errorf("GBK.Decode(%q) = %q, want it unchanged", s, got)
		}
	}
	latin, _ := Lookup("iso-8859-1")
	if got := latin.Decode("caf\xe9"); got != "café" {
		t.Errorf("iso-8859-1.Decode gave %q, want café", got)
	}
	// A byte the charset cannot make sense of shows as the replacement rune.
	if got := GBK.Decode("\xff"); !strings.ContainsRune(got, '\uFFFD') {
		t.Errorf("GBK.Decode of an invalid byte gave %q, want a replacement rune", got)
	}
}

func TestArgsAndPath(t *testing.T) {
	t.Setenv("SV_IOENCODING", "")
	t.Setenv("LC_ALL", "zh_CN.GBK")
	// 对账.csv and 备注 as a GBK terminal types them.
	raw, note := "\xb6\xd4\xd5\xcb.csv", "#3.\xb1\xb8\xd7\xa2=x"
	args := Args([]string{"read", raw, note})
	if len(args) != 3 || args[0] != "read" || args[1] != "对账.csv" || args[2] != "#3.备注=x" {
		t.Errorf("Args gave %q, want the arguments in UTF-8", args)
	}
	if got := Path(args[1]); got != raw {
		t.Errorf("Path gave %q, want the bytes as typed: %q", got, raw)
	}
	if got := Path("specs/t1-111.yaml"); got != "specs/t1-111.yaml" {
		t.Errorf("Path changed an ordinary path: %q", got)
	}
	// A UTF-8 argument is left alone, and so is its path.
	if got := Args([]string{"中文.csv"})[0]; got != "中文.csv" {
		t.Errorf("Args changed a UTF-8 argument: %q", got)
	}
	if Path("中文.csv") != "中文.csv" {
		t.Errorf("Path changed a UTF-8 path: %q", Path("中文.csv"))
	}

	t.Setenv("LC_ALL", "C.UTF-8")
	if got := Args([]string{raw}); got[0] != raw {
		t.Errorf("Args decoded under a UTF-8 locale: %q", got)
	}
}

func TestForGivesTheLocaleToAFileOnly(t *testing.T) {
	t.Setenv("SV_IOENCODING", "")
	t.Setenv("LC_ALL", "zh_CN.GBK")
	var buf bytes.Buffer
	if got := For(&buf); !got.IsUTF8() {
		t.Errorf("For(buffer) = %s; a writer inside the process takes UTF-8", got.Name())
	}
	out := Output(&buf)
	if _, err := out.Write([]byte("✓")); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "✓" {
		t.Errorf("Output(buffer) wrote %q, want UTF-8 ✓", buf.String())
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if got := For(w); got.Name() != "gbk" {
		t.Errorf("For(pipe) = %s, want gbk", got.Name())
	}
}

// TestShowAndPath pins how a name the OS reported and a path typed under the
// locale meet again: Show turns the bytes into text and Path gives them back.
func TestShowAndPath(t *testing.T) {
	t.Setenv("SV_IOENCODING", "")
	t.Setenv("LC_ALL", "zh_CN.GBK")
	raw := "\xb6\xd4\xd5\xcb.csv" // 对账.csv on disk, GBK bytes
	text := Show(raw)
	if text != "对账.csv" {
		t.Fatalf("Show gave %q, want 对账.csv", text)
	}
	if got := Path(text); got != raw {
		t.Errorf("Path(%q) = %q, want the bytes the OS knows", text, got)
	}
	// Bytes that are not UTF-8 are a name as the OS reports it, not text.
	if got := Path(raw); got != raw {
		t.Errorf("Path re-encoded a name reported in the locale's bytes: %q", got)
	}

	if runtime.GOOS == "windows" {
		return // a Windows path is UTF-16; the OS takes text as UTF-8 and no more
	}
	// A path typed into a page or written in a config file is text of the
	// locale, and the file on disk carries it in the locale's bytes.
	if got, want := Path("备份.x"), "\xb1\xb8\xb7\xdd.x"; got != want {
		t.Errorf("Path(%q) = %q, want %q", "备份.x", got, want)
	}
}
