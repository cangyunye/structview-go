package decode

import (
	"strings"
	"testing"

	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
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
