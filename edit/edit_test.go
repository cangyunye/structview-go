package edit

import (
	"bytes"
	"strings"
	"testing"

	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
	"github.com/cangyunye/structview-go/textenc"
)

func intp(n int) *int { return &n }

func strp(s string) *string { return &s }

func mustEncode(t *testing.T, s, enc string) []byte {
	t.Helper()
	b, err := textenc.Encode(s, enc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func delimitedSpec() *spec.Spec {
	return &spec.Spec{
		Format: "delimited", Encoding: "gbk", Delimiter: "|", Quote: strp(`"`),
		Fields: []model.FieldDef{
			{Name: "商户号", Type: "str"},
			{Name: "交易日期", Type: "date", Fmt: "%Y%m%d"},
			{Name: "交易金额", Type: "dec", Scale: intp(2)},
			{Name: "币种", Type: "enum", Map: map[string]string{"CNY": "人民币", "USD": "美元"},
				MapOrder: []string{"CNY", "USD"}},
			{Name: "备注", Type: "str"},
		},
	}
}

func TestApplyDelimitedKeepsOtherLines(t *testing.T) {
	s := delimitedSpec()
	text := "M1|20260101|10050|CNY|\"备注|一\"\r\nM22|20260102|20000|USD|普通\r\n"
	data := mustEncode(t, text, "gbk")

	res, err := Apply(data, s, "delimited", "gbk", "",
		[]Request{{Record: 2, Field: "交易金额", Value: "300.00"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 1 {
		t.Fatalf("changes = %#v", res.Changes)
	}
	ch := res.Changes[0]
	if ch.OldValue != "200.00" || ch.NewValue != "300.00" || ch.NewRaw != "30000" {
		t.Fatalf("change = %#v", ch)
	}
	first, second := splitCRLF(t, res.Data)
	if !bytes.Equal(first, mustEncode(t, "M1|20260101|10050|CNY|\"备注|一\"", "gbk")) {
		t.Fatalf("first line changed: %q", first)
	}
	if want := mustEncode(t, "M22|20260102|30000|USD|普通", "gbk"); !bytes.Equal(second, want) {
		t.Fatalf("second line = %q, want %q", second, want)
	}
	if !bytes.HasSuffix(res.Data, []byte("\r\n")) {
		t.Fatal("CRLF lost")
	}
}

func splitCRLF(t *testing.T, data []byte) ([]byte, []byte) {
	t.Helper()
	parts := bytes.Split(data, []byte("\r\n"))
	if len(parts) != 3 || len(parts[2]) != 0 {
		t.Fatalf("unexpected CRLF layout: %q", data)
	}
	return parts[0], parts[1]
}

func TestApplyDelimitedQuotesSpecialValue(t *testing.T) {
	s := delimitedSpec()
	data := mustEncode(t, "M1|20260101|10050|CNY|旧备注\n", "gbk")
	res, err := Apply(data, s, "delimited", "gbk", "",
		[]Request{{Record: 1, Field: "备注", Value: `a|b"c`}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Data), `"a|b""c"`) {
		t.Fatalf("not quoted: %q", res.Data)
	}
	if res.Changes[0].NewValue != `a|b"c` {
		t.Fatalf("display value = %q", res.Changes[0].NewValue)
	}
}

func TestApplyDelimitedDisplayForms(t *testing.T) {
	s := delimitedSpec()
	data := mustEncode(t, "M1|20260101|10050|CNY|备注\n", "gbk")
	res, err := Apply(data, s, "delimited", "gbk", "", []Request{
		{Record: 1, Field: "交易日期", Value: "2026-02-03"},
		{Record: 1, Field: "币种", Value: "美元"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := mustEncode(t, "M1|20260203|10050|USD|备注\n", "gbk")
	if !bytes.Equal(res.Data, want) {
		t.Fatalf("converted line = %q, want %q", res.Data, want)
	}
}

func TestApplyDelimitedNoOp(t *testing.T) {
	s := delimitedSpec()
	data := mustEncode(t, "M1|20260101|10050|CNY|备注\n", "gbk")
	res, err := Apply(data, s, "delimited", "gbk", "",
		[]Request{{Record: 1, Field: "备注", Value: "备注"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 0 || len(res.NoOps) != 1 {
		t.Fatalf("changes/noops = %#v / %#v", res.Changes, res.NoOps)
	}
	if !bytes.Equal(res.Data, data) {
		t.Fatal("no-op changed data")
	}
}

func TestApplyDelimitedPreservesInvalidBytesOnOtherLines(t *testing.T) {
	s := delimitedSpec()
	data := []byte("M1|20260101|10050|CNY|ok\nM2|20260102|20000|USD|\xff\n")
	res, err := Apply(data, s, "delimited", "utf-8", "",
		[]Request{{Record: 1, Field: "备注", Value: "new"}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(res.Data, []byte("M2|20260102|20000|USD|\xff\n")) {
		t.Fatalf("invalid bytes on other line changed: %q", res.Data)
	}
}

func fixedSpec() *spec.Spec {
	return &spec.Spec{
		Format: "fixed", Encoding: "gbk",
		Fields: []model.FieldDef{
			{Name: "CODE", Type: "str", Length: intp(8)},
			{Name: "RATE", Type: "dec", Length: intp(7), Scale: intp(5)},
			{Name: "ST", Type: "enum", Length: intp(1), Map: map[string]string{"1": "正常", "0": "停售"}, MapOrder: []string{"1", "0"}},
		},
	}
}

func TestApplyFixedPadsAndKeepsLength(t *testing.T) {
	s := fixedSpec()
	line1 := "P1      00250001"
	line2 := "P2      00300000"
	data := []byte(line1 + "\n" + line2 + "\n")
	res, err := Apply(data, s, "fixed", "utf-8", "", []Request{
		{Record: 1, Field: "RATE", Value: "0.5"},
		{Record: 2, Field: "CODE", Value: "P9"},
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(res.Data), "\n")
	if len(lines[0]) != len(line1) || len(lines[1]) != len(line2) {
		t.Fatalf("line length changed: %q", lines)
	}
	if lines[0] != "P1      00500001" {
		t.Fatalf("line1 = %q", lines[0])
	}
	if lines[1] != "P9      00300000" {
		t.Fatalf("line2 = %q", lines[1])
	}
	if res.Changes[0].NewRaw != "0050000" || res.Changes[0].NewValue != "0.50000" {
		t.Fatalf("change = %#v", res.Changes[0])
	}
}

func TestApplyFixedGBKWidthAndEnumLabel(t *testing.T) {
	s := &spec.Spec{
		Format: "fixed", Encoding: "gbk",
		Fields: []model.FieldDef{
			{Name: "NAME", Type: "str", Length: intp(8)},
			{Name: "ST", Type: "enum", Length: intp(1), Map: map[string]string{"1": "正常", "0": "停售"}, MapOrder: []string{"1", "0"}},
		},
	}
	data := mustEncode(t, "旧名字  0", "gbk")
	res, err := Apply(data, s, "fixed", "gbk", "", []Request{
		{Record: 1, Field: "NAME", Value: "中文"},
		{Record: 1, Field: "ST", Value: "正常"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := mustEncode(t, "中文    1", "gbk")
	if !bytes.Equal(res.Data, want) {
		t.Fatalf("data = %q, want %q", res.Data, want)
	}
}

func TestApplyFixedTooLongAndMissingField(t *testing.T) {
	s := fixedSpec()
	data := []byte("P1      00250001\n")
	if _, err := Apply(data, s, "fixed", "utf-8", "",
		[]Request{{Record: 1, Field: "CODE", Value: "ABCDEFGHI"}}); err == nil {
		t.Fatal("expected too-long error")
	}

	short := &spec.Spec{Format: "fixed", Encoding: "utf-8", AllowShort: true,
		Fields: []model.FieldDef{
			{Name: "CODE", Type: "str", Length: intp(8)},
			{Name: "RATE", Type: "dec", Length: intp(7), Scale: intp(5)},
		}}
	if _, err := Apply([]byte("P1      \n"), short, "fixed", "utf-8", "",
		[]Request{{Record: 1, Field: "RATE", Value: "1"}}); err == nil {
		t.Fatal("expected missing-field error")
	}
}

func TestApplyUTF16BOMAndCRLF(t *testing.T) {
	s := &spec.Spec{
		Format: "delimited", Encoding: "utf-16-le", Delimiter: "|", Quote: strp(`"`),
		Fields: []model.FieldDef{{Name: "A", Type: "str"}, {Name: "B", Type: "int"}},
	}
	data := mustEncode(t, "\uFEFFa|1\r\nb|2\r\n", "utf-16-le")
	res, err := Apply(data, s, "delimited", "utf-16-le", "",
		[]Request{{Record: 2, Field: "B", Value: "20"}})
	if err != nil {
		t.Fatal(err)
	}
	text, err := textenc.DecodeStrict(res.Data, "utf-16-le")
	if err != nil {
		t.Fatal(err)
	}
	if text != "\uFEFFa|1\r\nb|20\r\n" {
		t.Fatalf("decoded = %q", text)
	}
}

func TestApplyErrors(t *testing.T) {
	s := delimitedSpec()
	data := mustEncode(t, "M1|20260101|10050|CNY|备注\n", "gbk")
	if _, err := Apply(data, s, "delimited", "gbk", "",
		[]Request{{Record: 9, Field: "备注", Value: "x"}}); err == nil {
		t.Fatal("expected record error")
	}
	if _, err := Apply(data, s, "delimited", "gbk", "",
		[]Request{{Record: 1, Field: "不存在", Value: "x"}}); err == nil {
		t.Fatal("expected field error")
	}
	if _, err := Apply(data, s, "delimited", "gbk", "",
		[]Request{{Record: 1, Field: "交易金额", Value: "abc"}}); err == nil {
		t.Fatal("expected type error")
	}
	if _, err := Apply(data, s, "delimited", "gbk", "",
		[]Request{{Record: 1, Field: "3", Value: "1"}}); err != nil {
		t.Fatalf("numeric column selector failed: %v", err)
	}
	if _, err := Apply(data, s, "delimited", "gbk", "", []Request{
		{Record: 1, Field: "备注", Value: "a"},
		{Record: 1, Field: "备注", Value: "b"},
	}); err == nil {
		t.Fatal("expected duplicate field error")
	}
}

func TestProtocolRawConversions(t *testing.T) {
	scale := 2
	dec := model.FieldDef{Name: "D", Type: "dec", Scale: &scale}
	if got, err := protocolRaw(dec, "100.50"); err != nil || got != "10050" {
		t.Fatalf("dec display = %q, %v", got, err)
	}
	if got, err := protocolRaw(dec, "10050"); err != nil || got != "10050" {
		t.Fatalf("dec raw = %q, %v", got, err)
	}
	if _, err := protocolRaw(dec, "1.005"); err == nil {
		t.Fatal("expected scale error")
	}
	date := model.FieldDef{Name: "DT", Type: "date", Fmt: "%Y%m%d"}
	if got, err := protocolRaw(date, "2026-02-03"); err != nil || got != "20260203" {
		t.Fatalf("date = %q, %v", got, err)
	}
	dateTime := model.FieldDef{Name: "DTM", Type: "date", Fmt: "%Y%m%d%H%M%S"}
	if _, err := protocolRaw(dateTime, "2026-02-03"); err == nil {
		t.Fatal("expected date+time display conversion error")
	}
	timefd := model.FieldDef{Name: "TM", Type: "time", Fmt: "%H%M%S"}
	if got, err := protocolRaw(timefd, "09:30:00"); err != nil || got != "093000" {
		t.Fatalf("time = %q, %v", got, err)
	}
	enum := model.FieldDef{Name: "ST", Type: "enum", Map: map[string]string{"00": "成功", "01": "失败"}, MapOrder: []string{"00", "01"}}
	if got, err := protocolRaw(enum, "失败"); err != nil || got != "01" {
		t.Fatalf("enum = %q, %v", got, err)
	}
	if got, err := protocolRaw(enum, "01"); err != nil || got != "01" {
		t.Fatalf("enum key = %q, %v", got, err)
	}
	// A value outside the map is refused, and the error lists the options.
	if _, err := protocolRaw(enum, "02"); err == nil || !strings.Contains(err.Error(), "00=成功、01=失败") {
		t.Fatalf("unknown enum value: %v, want it refused with the options", err)
	}
	twin := model.FieldDef{Name: "ST", Type: "enum", Map: map[string]string{"A": "同", "B": "同"}}
	if _, err := protocolRaw(twin, "同"); err == nil || !strings.Contains(err.Error(), "多个键") {
		t.Fatalf("ambiguous label: %v, want it refused", err)
	}
	if keys := EnumKeys(model.FieldDef{Type: "enum", Map: map[string]string{"b": "B", "a": "A"}}); len(keys) != 2 || keys[0] != "a" || keys[1] != "b" {
		t.Fatalf("unordered map keys = %v, want sorted", keys)
	}
	// An enum without a map has nothing to check against.
	if got, err := protocolRaw(model.FieldDef{Name: "ST", Type: "enum"}, "02"); err != nil || got != "02" {
		t.Fatalf("mapless enum = %q, %v", got, err)
	}
	hexfd := model.FieldDef{Name: "H", Type: "hex"}
	if got, err := protocolRaw(hexfd, "aa bb"); err != nil || got != "AABB" {
		t.Fatalf("hex = %q, %v", got, err)
	}
}
