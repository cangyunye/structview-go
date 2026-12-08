package textenc

import (
	"strings"
	"testing"
)

func TestDetectUTF8AndGBK(t *testing.T) {
	enc, _ := Detect([]byte("hello"))
	if enc != "utf-8" {
		t.Fatalf("utf-8 detect = %q", enc)
	}
	enc, _ = Detect([]byte{0xD6, 0xD0, 0xCE, 0xC4})
	if enc != "gb18030" {
		t.Fatalf("gbk detect = %q", enc)
	}
}

func TestDetectBOMOrder(t *testing.T) {
	cases := []struct {
		data []byte
		want string
	}{
		{[]byte{0xEF, 0xBB, 0xBF, 'h', 'i'}, "utf-8-sig"},
		{[]byte{0xFF, 0xFE, 0x00, 0x00, 'a', 0, 0, 0}, "utf-32-le"},
		{[]byte{0x00, 0x00, 0xFE, 0xFF, 0, 0, 0, 'a'}, "utf-32-be"},
		{[]byte{0xFF, 0xFE, 'a', 0}, "utf-16-le"},
		{[]byte{0xFE, 0xFF, 0, 'a'}, "utf-16-be"},
	}
	for _, tc := range cases {
		enc, _ := Detect(tc.data)
		if enc != tc.want {
			t.Fatalf("Detect(% x) = %q want %q", tc.data, enc, tc.want)
		}
	}
	if got := StripBOM([]byte{0xEF, 0xBB, 0xBF, 'h'}); string(got) != "h" {
		t.Fatalf("StripBOM = %q", got)
	}
}

func TestResolveNotes(t *testing.T) {
	enc, notes := Resolve("gbk", "utf-8", []byte("abc"))
	if enc != "utf-8" {
		t.Fatalf("cli encoding = %q", enc)
	}
	if len(notes) == 0 || !strings.Contains(notes[0], "覆盖") {
		t.Fatalf("notes = %#v", notes)
	}
	// Spec says gbk but the bytes are valid UTF-8 Chinese; GBK strict decoding
	// fails, so the resolver falls back to detection.
	enc, notes = Resolve("gbk", "", []byte("中文"))
	if enc != "utf-8" {
		t.Fatalf("spec encoding = %q notes=%#v", enc, notes)
	}
	if !strings.Contains(strings.Join(notes, " "), "降级") {
		t.Fatalf("notes = %#v", notes)
	}
	// ASCII is valid in both encodings: keep the spec declaration and warn.
	enc, notes = Resolve("gbk", "", []byte("abc"))
	if enc != "gbk" {
		t.Fatalf("spec encoding = %q", enc)
	}
	if !strings.Contains(strings.Join(notes, " "), "注意") {
		t.Fatalf("notes = %#v", notes)
	}
	// Spec says gbk but the bytes are not valid GBK: fall back to detection.
	data := []byte{0x81, 0x20}
	enc, notes = Resolve("gbk", "", data)
	if enc == "gbk" {
		t.Fatalf("expected fallback, got %q notes=%#v", enc, notes)
	}
	if !strings.Contains(strings.Join(notes, " "), "降级") {
		t.Fatalf("notes = %#v", notes)
	}
}

func TestDecodeReplacementAndEncodeLen(t *testing.T) {
	text, notes := Decode([]byte{0xD6, 0xD0, 0xCE, 0xC4}, "gbk")
	if text != "中文" {
		t.Fatalf("gbk decode = %q", text)
	}
	if len(notes) != 0 {
		t.Fatalf("unexpected notes: %#v", notes)
	}
	text, notes = Decode([]byte{0x81, 0x20}, "gbk")
	if !strings.Contains(text, "\uFFFD") || len(notes) == 0 {
		t.Fatalf("replacement decode = %q notes=%#v", text, notes)
	}
	if got := EncodeLen("中文", "gbk"); got != 4 {
		t.Fatalf("EncodeLen gbk = %d", got)
	}
	if got := EncodeLen("中文", "utf-8"); got != 6 {
		t.Fatalf("EncodeLen utf-8 = %d", got)
	}
}

func TestDecodeUnknownCodec(t *testing.T) {
	_, notes := Decode([]byte("abc"), "no-such-codec")
	if len(notes) == 0 || !strings.Contains(notes[0], "未知编码") {
		t.Fatalf("notes = %#v", notes)
	}
}
