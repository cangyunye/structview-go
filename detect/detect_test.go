package detect

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cangyunye/structview-go/textenc"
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

func TestSplitLinesCRAndWide(t *testing.T) {
	if got := SplitLines([]byte("a\rb\r")); !reflect.DeepEqual(got, [][]byte{[]byte("a"), []byte("b")}) {
		t.Fatalf("CR split = %#v", got)
	}
	body, err := textenc.Encode("\ufeff甲\r\n乙\r\n", "utf-16-be")
	if err != nil {
		t.Fatal(err)
	}
	wantA, _ := textenc.Encode("甲", "utf-16-be")
	wantB, _ := textenc.Encode("乙", "utf-16-be")
	if got := SplitLines(body, "utf-16-be"); !reflect.DeepEqual(got, [][]byte{wantA, wantB}) {
		t.Fatalf("UTF-16BE split = %#v", got)
	}
	if code, _ := DetectLineEnding(body, "utf-16-be"); code != "dos" {
		t.Fatalf("UTF-16BE line ending = %q", code)
	}
}

func TestDetectWideFixedLines(t *testing.T) {
	data, err := textenc.Encode("\ufeffABCDEFGHIJ\r\nKLMNOPQRST\r\n", "utf-16-be")
	if err != nil {
		t.Fatal(err)
	}
	det := Detect(data)
	if det.Fmt != "fixed" {
		t.Fatalf("fmt = %q notes=%#v", det.Fmt, det.Notes)
	}
	if det.LineEnding != "dos" {
		t.Fatalf("line ending = %q", det.LineEnding)
	}
	if !reflect.DeepEqual(det.LineLens, []int{20, 20}) {
		t.Fatalf("line lens = %#v", det.LineLens)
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
