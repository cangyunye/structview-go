package detect

import (
	"strings"
	"testing"
)

func TestDetectFixedAndDelimited(t *testing.T) {
	fixed := []byte("0123456789\nabcdefghij\n")
	det := Detect(fixed)
	if det.Fmt != "fixed" {
		t.Fatalf("fixed detect = %q notes=%#v", det.Fmt, det.Notes)
	}
	delim := []byte("a|b|c\n1|22|3\n")
	det = Detect(delim)
	if det.Fmt != "delimited" || det.Delimiter != "|" {
		t.Fatalf("delimited detect = %q delim=%q", det.Fmt, det.Delimiter)
	}
}

func TestDetectJSONLines(t *testing.T) {
	data := []byte("{\"a\":1}\n{\"a\":2}\n")
	det := Detect(data)
	if det.Fmt != "json" {
		t.Fatalf("json detect = %q notes=%#v", det.Fmt, det.Notes)
	}
	if !strings.Contains(strings.Join(det.Notes, " "), "JSON Lines") {
		t.Fatalf("notes = %#v", det.Notes)
	}
}

func TestDetectLineEndings(t *testing.T) {
	cases := []struct {
		data []byte
		want string
	}{
		{[]byte("a\nb\n"), "unix"},
		{[]byte("a\r\nb\r\n"), "dos"},
		{[]byte("a\rb\r"), "mac"},
		{[]byte("a\r\nb\n"), "mixed"},
		{[]byte("abc"), "none"},
	}
	for _, tc := range cases {
		got, _ := DetectLineEnding(tc.data)
		if got != tc.want {
			t.Fatalf("DetectLineEnding(%q) = %q want %q", tc.data, got, tc.want)
		}
	}
}

func TestScanDelimiter(t *testing.T) {
	d, why := ScanDelimiter([]string{"a;b", "1;2"})
	if d != ";" || !strings.Contains(why, "1") {
		t.Fatalf("ScanDelimiter = %q %q", d, why)
	}
	if d, _ := ScanDelimiter([]string{"a;b", "1;2;3"}); d != "" {
		t.Fatalf("inconsistent delimiter = %q", d)
	}
}
