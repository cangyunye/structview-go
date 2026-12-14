package render

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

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
	if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv", View: "table", NoColor: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "接上 · 字段") {
		t.Fatalf("expected auto segmentation:\n%s", buf.String())
	}
}

func TestTableAutoWideFitsOneBlock(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	var buf bytes.Buffer
	if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv", View: "table", NoColor: true}); err != nil {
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
	if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv", View: "table", NoColor: true, PerLine: &zero}); err != nil {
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

// TestDefaultViewIsDetail pins the zero view: sv read shows detail unless
// asked otherwise.
func TestDefaultViewIsDetail(t *testing.T) {
	var buf bytes.Buffer
	if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv", NoColor: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "解析值") || strings.Contains(buf.String(), "接上") {
		t.Fatalf("the zero view is not detail:\n%s", buf.String())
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

func TestTableFullBoxAliasAndAlignment(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	res := &model.ParseResult{
		Fmt: "delimited", Encoding: "utf-8", Delimiter: "|", SpecName: "demo",
		Records: []model.Record{{
			Index: 1, LineNo: 1,
			Fields: []model.Field{
				{Name: "NAME", Alias: "名称", Type: "str", Raw: "foo", Value: "foo"},
				{Name: "RATE", Alias: "费率", Type: "dec", Raw: "1250", Value: "12.50"},
			},
		}},
	}
	var buf bytes.Buffer
	if err := Show(&buf, res, Options{Filename: "demo.csv", View: "table", NoColor: true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"╭", "┬", "┼", "┴", "╯", "│", "NAME · 名称", "RATE · 费率"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	var header, body string
	for _, line := range lines {
		switch {
		case strings.Contains(line, "RATE · 费率"):
			header = line
		case strings.Contains(line, "12.50"):
			body = line
		}
	}
	if header == "" || body == "" {
		t.Fatalf("missing header/body line:\n%s", out)
	}
	hw, bw := boxedCellWidths(header), boxedCellWidths(body)
	if len(hw) != len(bw) {
		t.Fatalf("cell count differs: header=%v body=%v", hw, bw)
	}
	for i := range hw {
		if hw[i] != bw[i] {
			t.Fatalf("column %d width differs: header=%v body=%v\n%s", i, hw, bw, out)
		}
	}
	for _, line := range lines {
		if w := lipgloss.Width(line); w > 80 {
			t.Fatalf("line wider than terminal (%d): %q", w, line)
		}
	}
}

// boxedCellWidths returns the display width of each cell between the outer
// frame glyphs, which proves header and body columns occupy the same width.
func boxedCellWidths(line string) []int {
	parts := strings.Split(line, "│")
	if len(parts) < 3 {
		return nil
	}
	out := make([]int, 0, len(parts)-2)
	for _, p := range parts[1 : len(parts)-1] {
		out = append(out, lipgloss.Width(p))
	}
	return out
}

func TestDetailFullBoxAndAlias(t *testing.T) {
	t.Setenv("COLUMNS", "120")
	off, length, scale := 8, 7, 5
	res := &model.ParseResult{
		Fmt: "fixed", Encoding: "gbk", SpecName: "P",
		Records: []model.Record{{
			Index: 1, LineNo: 1,
			Fields: []model.Field{{
				Name: "RATE", Alias: "费率", Type: "dec", Raw: "0025000", Value: "0.25000",
				Offset: &off, Length: &length, Scale: &scale,
			}},
		}},
	}
	var buf bytes.Buffer
	if err := Show(&buf, res, Options{Filename: "p.txt", View: "detail", NoColor: true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"╭", "┬", "┼", "┴", "╯", "RATE · 费率", "dec(7,5)", "[8,15)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestTableWidthCapped(t *testing.T) {
	t.Setenv("COLUMNS", "40")
	long := strings.Repeat("x", 200)
	res := &model.ParseResult{
		Fmt: "delimited", Encoding: "utf-8", Delimiter: "|",
		Records: []model.Record{{
			Index: 1, LineNo: 1,
			Fields: []model.Field{{Name: "LONG", Type: "str", Raw: long, Value: long}},
		}},
	}
	var buf bytes.Buffer
	if err := Show(&buf, res, Options{Filename: "x.csv", View: "table", NoColor: true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if !strings.HasPrefix(line, "╭") && !strings.HasPrefix(line, "│") &&
			!strings.HasPrefix(line, "├") && !strings.HasPrefix(line, "╰") {
			continue
		}
		if w := lipgloss.Width(line); w > 40 {
			t.Fatalf("table line wider than 40 (%d): %q", w, line)
		}
	}
	if !strings.Contains(out, "…") {
		t.Fatalf("expected truncation marker:\n%s", out)
	}
}

func TestFieldsTableAlias(t *testing.T) {
	var buf bytes.Buffer
	p := NewPrinter(&buf, true)
	p.Width = 100
	if err := FieldsTable(p, []model.FieldDef{{Name: "A", Alias: "甲", Type: "str"}}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "alias") || !strings.Contains(out, "甲") || !strings.Contains(out, "╭") {
		t.Fatalf("alias column missing:\n%s", out)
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
