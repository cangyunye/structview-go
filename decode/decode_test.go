package decode

import (
	"strings"
	"testing"

	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
	"github.com/cangyunye/structview-go/textenc"
)

func intp(n int) *int { return &n }

func TestParseFixed(t *testing.T) {
	s := &spec.Spec{
		Name: "P", Format: "fixed", Encoding: "gbk",
		Fields: []model.FieldDef{
			{Name: "CODE", Type: "str", Length: intp(8)},
			{Name: "RATE", Type: "dec", Length: intp(7), Scale: intp(5)},
			{Name: "ST", Type: "enum", Length: intp(1), Map: map[string]string{"1": "正常"}},
		},
	}
	data := []byte("P1      00250001\n")
	res, err := ParseFixed(data, s, "gbk")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 1 {
		t.Fatalf("records = %d", len(res.Records))
	}
	r := res.Records[0]
	if r.Fields[1].Value != "0.25000" {
		t.Fatalf("dec value = %q", r.Fields[1].Value)
	}
	if r.Fields[2].Value != "正常" {
		t.Fatalf("enum value = %q", r.Fields[2].Value)
	}
	if r.Fields[2].Offset == nil || *r.Fields[2].Offset != 15 || r.Fields[2].Length == nil || *r.Fields[2].Length != 1 {
		t.Fatalf("offset/length = %#v/%#v", r.Fields[2].Offset, r.Fields[2].Length)
	}
}

func TestAliasPropagates(t *testing.T) {
	fixed := &spec.Spec{
		Name: "P", Format: "fixed", Encoding: "utf-8",
		Fields: []model.FieldDef{{Name: "CODE", Alias: "代码", Type: "str", Length: intp(4)}},
	}
	res, err := ParseFixed([]byte("ABCD\n"), fixed, "utf-8")
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Records[0].Fields[0].Alias; got != "代码" {
		t.Fatalf("fixed alias = %q", got)
	}

	quote := `"`
	delimited := &spec.Spec{
		Format: "delimited", Encoding: "utf-8", Delimiter: "|", Quote: &quote,
		Fields:       []model.FieldDef{{Name: "A", Alias: "甲", Type: "str"}},
		HeaderFields: []model.FieldDef{{Name: "H", Alias: "头", Type: "str"}},
		TailFields:   []model.FieldDef{{Name: "T", Alias: "尾", Type: "str"}},
	}
	res, err = ParseDelimited([]byte("h|1\na|2\nt|3\n"), delimited, "utf-8", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Header.Fields[0].Alias; got != "头" {
		t.Fatalf("header alias = %q", got)
	}
	if got := res.Records[0].Fields[0].Alias; got != "甲" {
		t.Fatalf("record alias = %q", got)
	}
	if got := res.Trailer.Fields[0].Alias; got != "尾" {
		t.Fatalf("trailer alias = %q", got)
	}
}

func TestParseFixedTrailingBytesAndShortField(t *testing.T) {
	s := &spec.Spec{
		Format: "fixed", Encoding: "utf-8",
		Fields: []model.FieldDef{{Name: "A", Type: "str", Length: intp(4)}},
	}
	res, err := ParseFixed([]byte("abcdEXTRA\nab\n"), s, "utf-8")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records[0].Fields) != 2 || res.Records[0].Fields[1].Name != "…尾料" {
		t.Fatalf("trailing fields = %#v", res.Records[0].Fields)
	}
	if !strings.Contains(strings.Join(res.Warnings, " "), "尾料") {
		t.Fatalf("warnings = %#v", res.Warnings)
	}
	if !strings.Contains(strings.Join(res.Warnings, " "), "不足 4 字节") {
		t.Fatalf("warnings = %#v", res.Warnings)
	}
}

func TestParseDelimitedQuotingAndWarnings(t *testing.T) {
	quote := `"`
	s := &spec.Spec{
		Format: "delimited", Encoding: "utf-8", Delimiter: "|", Quote: &quote,
		Fields: []model.FieldDef{{Name: "A", Type: "str"}, {Name: "B", Type: "str"}, {Name: "C", Type: "str"}},
	}
	res, err := ParseDelimited([]byte("a|b|c\n1|2\n3|4|5|6\n\"x|y\"|z|w\n"), s, "utf-8", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 4 {
		t.Fatalf("records = %d", len(res.Records))
	}
	if res.Records[1].Fields[2].Value != "" {
		t.Fatalf("missing cell = %q", res.Records[1].Fields[2].Value)
	}
	if res.Records[2].Warning == "" {
		t.Fatal("expected extra-cell warning")
	}
	if res.Records[3].Fields[0].Value != "x|y" {
		t.Fatalf("quoted cell = %q", res.Records[3].Fields[0].Value)
	}
}

func TestParseDelimitedSections(t *testing.T) {
	s := &spec.Spec{
		Format: "delimited", Encoding: "utf-8", Delimiter: "|",
		Fields:       []model.FieldDef{{Name: "A", Type: "str"}, {Name: "B", Type: "str"}},
		HeaderFields: []model.FieldDef{{Name: "H", Type: "str"}, {Name: "HC", Type: "int"}},
		TailFields:   []model.FieldDef{{Name: "T", Type: "str"}, {Name: "TC", Type: "int"}},
		HeaderName:   "清算头",
		TailName:     "清算尾",
	}
	res, err := ParseDelimited([]byte("H|3\nA|1\nB|2\nT|2\n"), s, "utf-8", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Header == nil || res.Header.Title != "文件头 · 清算头" || res.Header.Fields[1].Value != "3" {
		t.Fatalf("header = %#v", res.Header)
	}
	if res.Trailer == nil || res.Trailer.Title != "文件尾 · 清算尾" {
		t.Fatalf("trailer = %#v", res.Trailer)
	}
	if len(res.Records) != 2 || res.Records[0].LineNo != 2 {
		t.Fatalf("records = %#v", res.Records)
	}
}

func TestParseGenericDelimited(t *testing.T) {
	res, err := ParseDelimited([]byte("a,b,c\n1,2,3\n"), nil, "utf-8", ",")
	if err != nil {
		t.Fatal(err)
	}
	if res.Fmt != "generic" || res.Delimiter != "," {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Records[0].Fields) != 3 || res.Records[0].Fields[0].Name != "col1" {
		t.Fatalf("fields = %#v", res.Records[0].Fields)
	}
}

func TestParseFixedWithoutSpec(t *testing.T) {
	if _, err := ParseFixed([]byte("abc\n"), nil, "utf-8"); err == nil {
		t.Fatal("expected error")
	}
}

func TestParseFixedWideCRLFNoTrailer(t *testing.T) {
	s := &spec.Spec{
		Format: "fixed", Encoding: "utf-16-be", RecordLen: 20,
		Fields: []model.FieldDef{{Name: "A", Type: "str", Length: intp(20)}},
	}
	data, err := textenc.Encode("\ufeffABCDEFGHIJ\r\nKLMNOPQRST\r\n", "utf-16-be")
	if err != nil {
		t.Fatal(err)
	}
	res, err := ParseFixed(data, s, "utf-16-be")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("warnings = %#v", res.Warnings)
	}
	if len(res.Records) != 2 || res.Records[0].Fields[0].Value != "ABCDEFGHIJ" {
		t.Fatalf("records = %#v", res.Records)
	}
}

func TestParseFixedAllowShort(t *testing.T) {
	s := &spec.Spec{
		Format: "fixed", Encoding: "utf-8", RecordLen: 10, AllowShort: true,
		Fields: []model.FieldDef{
			{Name: "A", Type: "str", Length: intp(4)},
			{Name: "B", Type: "str", Length: intp(4)},
			{Name: "C", Type: "str", Length: intp(2)},
		},
	}
	res, err := ParseFixed([]byte("abcd\n"), s, "utf-8")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("warnings = %#v", res.Warnings)
	}
	fields := res.Records[0].Fields
	if fields[0].Missing || !fields[1].Missing || !fields[2].Missing {
		t.Fatalf("missing flags = %#v", fields)
	}
	if len(res.Notes) == 0 || !strings.Contains(res.Notes[0], "短于协议长度") {
		t.Fatalf("notes = %#v", res.Notes)
	}

	// 截断在字段中间：仍按严格模式告警。
	res, _ = ParseFixed([]byte("abc\n"), s, "utf-8")
	warns := strings.Join(res.Warnings, " ")
	if !strings.Contains(warns, "不足 4 字节") || !strings.Contains(warns, "record_len") {
		t.Fatalf("mid-field warnings = %#v", res.Warnings)
	}
	if res.Records[0].Fields[0].Missing {
		t.Fatal("partial field must not be marked missing")
	}

	// 行尾多出字节：尾料告警不受 allow_short 影响。
	res, _ = ParseFixed([]byte("abcdefghZZZZ\n"), s, "utf-8")
	if !strings.Contains(strings.Join(res.Warnings, " "), "尾料") {
		t.Fatalf("overlong warnings = %#v", res.Warnings)
	}
}

func TestParseFixedAllowShortHeader(t *testing.T) {
	s := &spec.Spec{
		Format: "fixed", Encoding: "utf-8", AllowShort: true,
		Fields:       []model.FieldDef{{Name: "A", Type: "str", Length: intp(4)}},
		HeaderFields: []model.FieldDef{{Name: "H", Type: "str", Length: intp(2)}, {Name: "HC", Type: "str", Length: intp(2)}},
	}
	res, err := ParseFixed([]byte("HH\nabcd\n"), s, "utf-8")
	if err != nil {
		t.Fatal(err)
	}
	if res.Header == nil || res.Header.Fields[0].Value != "HH" || !res.Header.Fields[1].Missing {
		t.Fatalf("header = %#v", res.Header)
	}
	if strings.Contains(strings.Join(res.Warnings, " "), "HC") {
		t.Fatalf("header warnings = %#v", res.Warnings)
	}
	if len(res.Notes) == 0 || !strings.Contains(strings.Join(res.Notes, " "), "文件头短于") {
		t.Fatalf("notes = %#v", res.Notes)
	}
}

func TestSplitCSVSpans(t *testing.T) {
	line := `a|"x|y"|"q""q"|`
	spans := SplitCSVSpans(line, "|", `"`, "")
	want := []string{"a", "x|y", `q"q`, ""}
	if len(spans) != len(want) {
		t.Fatalf("spans = %#v", spans)
	}
	for i, w := range want {
		if spans[i].Value != w {
			t.Fatalf("span %d value = %q, want %q", i, spans[i].Value, w)
		}
	}
	if spans[0].Quoted || !spans[1].Quoted || !spans[2].Quoted || spans[3].Quoted {
		t.Fatalf("quoted flags = %#v", spans)
	}
	// Splicing just the quoted cell leaves every other byte untouched.
	got := line[:spans[1].Start] + `"new|val"` + line[spans[1].End:]
	if got != `a|"new|val"|"q""q"|` {
		t.Fatalf("spliced = %q", got)
	}
	// Multi-char delimiter and disabled quoting use plain spans.
	plain := SplitCSVSpans("a::b::c", "::", `"`, "")
	if len(plain) != 3 || plain[1].Value != "b" {
		t.Fatalf("plain spans = %#v", plain)
	}
}
