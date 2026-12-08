package render

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/cangyunye/structview-go/model"
)

func sampleWide() *model.ParseResult {
	var fields []model.Field
	for j := 1; j <= 12; j++ {
		fields = append(fields, model.Field{Name: fmt.Sprintf("col%d", j), Type: "str", Raw: fmt.Sprintf("v%d", j), Value: fmt.Sprintf("v%d", j)})
	}
	return &model.ParseResult{
		Fmt: "delimited", Encoding: "utf-8", Delimiter: "|", SpecName: "demo",
		Records: []model.Record{
			{Index: 1, LineNo: 1, Fields: fields},
			{Index: 2, LineNo: 2, Fields: fields},
		},
	}
}

func TestTableSegmentationPerLine(t *testing.T) {
	perLine := 4
	var buf bytes.Buffer
	err := Show(&buf, sampleWide(), Options{Filename: "demo.csv", View: "table", NoColor: true, PerLine: &perLine})
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "接上 · 字段 5-8/12") || !strings.Contains(out, "接上 · 字段 9-12/12") {
		t.Fatalf("missing continuation headings:\n%s", out)
	}
}

func TestTableAutoNarrow(t *testing.T) {
	t.Setenv("COLUMNS", "40")
	var buf bytes.Buffer
	if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv", NoColor: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "接上 · 字段") {
		t.Fatalf("expected auto segmentation:\n%s", buf.String())
	}
}

func TestTableAutoWideFitsOneBlock(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	var buf bytes.Buffer
	if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv", NoColor: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "接上") {
		t.Fatalf("unexpected segmentation:\n%s", buf.String())
	}
}

func TestTablePerLineZeroDisablesSegmentation(t *testing.T) {
	t.Setenv("COLUMNS", "40")
	zero := 0
	var buf bytes.Buffer
	if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv", NoColor: true, PerLine: &zero}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "接上") {
		t.Fatalf("unexpected segmentation:\n%s", buf.String())
	}
}

func TestNoColorHasNoANSI(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	var buf bytes.Buffer
	if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "\x1b[") {
		t.Fatalf("found ANSI escapes:\n%q", buf.String())
	}
}

func TestForceColorHasANSI(t *testing.T) {
	t.Setenv("FORCE_COLOR", "1")
	var buf bytes.Buffer
	if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "\x1b[") {
		t.Fatal("expected ANSI escapes with FORCE_COLOR")
	}
}

func TestDetailFixed(t *testing.T) {
	off0, len8 := 0, 8
	off8, len7 := 8, 7
	off15, len1 := 15, 1
	scale := 5
	res := &model.ParseResult{
		Fmt: "fixed", Encoding: "gbk", SpecName: "P",
		Records: []model.Record{{
			Index: 1, LineNo: 1,
			Fields: []model.Field{
				{Name: "CODE", Type: "str", Raw: "P1      ", Value: "P1", Offset: &off0, Length: &len8},
				{Name: "RATE", Type: "dec", Raw: "0025000", Value: "0.25000", Offset: &off8, Length: &len7, Scale: &scale},
				{Name: "ST", Type: "enum", Raw: "1", Value: "正常", Offset: &off15, Length: &len1},
			},
		}},
	}
	var buf bytes.Buffer
	if err := Show(&buf, res, Options{Filename: "p.txt", View: "detail", NoColor: true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"记录 1/1", "P1(2)", "0.25000(7)", "str(8)", "dec(7,5)", "[0,8)", "[8,15)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestTableNoRecords(t *testing.T) {
	var buf bytes.Buffer
	if err := Show(&buf, &model.ParseResult{Fmt: "delimited", Encoding: "utf-8"}, Options{Filename: "empty.csv", NoColor: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "（无记录）") {
		t.Fatalf("missing empty marker: %s", buf.String())
	}
}

func TestHexdump(t *testing.T) {
	var buf bytes.Buffer
	if err := Show(&buf, &model.ParseResult{Fmt: "fixed", Encoding: "utf-8"}, Options{Filename: "x", View: "hex", NoColor: true, Data: []byte("hello")}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "hexdump（前 5 字节 / 共 5 字节）") || !strings.Contains(out, "00000000  68 65 6c 6c 6f") {
		t.Fatalf("unexpected hexdump:\n%s", out)
	}
}
