package render

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/cangyunye/structview-go/model"
)

func editFields() []model.Field {
	return []model.Field{
		{Name: "商户号", Alias: "MERCHANT_ID", Type: "str", Raw: "M1", Value: "M1"},
		{Name: "交易金额", Alias: "TXN_AMT", Type: "dec", Raw: "3150", Value: "31.50"},
		{Name: "备注", Type: "str", Raw: "旧", Value: "旧"},
	}
}

// squash collapses runs of spaces so assertions do not depend on column widths.
func squash(s string) string {
	return strings.TrimSpace(regexp.MustCompile(` +`).ReplaceAllString(strings.TrimSpace(s), " "))
}

// wantLines checks that for each expected row some output line matches it
// once column padding is normalised.
func wantLines(t *testing.T, out string, wants ...string) {
	t.Helper()
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		lines = append(lines, squash(line))
	}
	for _, want := range wants {
		found := false
		for _, line := range lines {
			if line == want || strings.Contains(line, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestEditViewRecordHasAliasColumn(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	fields := editFields()
	res := &model.ParseResult{Fmt: "delimited", Encoding: "utf-8", SpecName: "T2",
		Records: []model.Record{{Index: 1, LineNo: 2, Fields: fields}}}
	var buf bytes.Buffer
	v := NewEditView(&buf, res, true)
	if err := v.Record("修改预览 · 记录 #1（行 2）", fields,
		[]EditPreview{{Index: 2, Raw: "新值", Value: "新值"}}, "预览值"); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	wantLines(t, out,
		"── 修改预览 · 记录 #1（行 2） ──",
		"│ # │ 字段 │ alias │ 原始值 │ 预览值 │ 类型 │",
		"│ 1 │ 商户号 │ MERCHANT_ID │ M1 │ M1(2) │ str │",
		"│ 2 │ 交易金额 │ TXN_AMT │ 3150 │ 31.50(4) │ dec │",
		"│ 3 │ 备注 │ — │ 旧 │ 新值(6) │ str │",
	)
	if strings.Contains(out, "解析值") {
		t.Errorf("a preview must label its value column 预览值:\n%s", out)
	}
}

func TestEditViewRecordShowsParsedValuesAndOffsets(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	off0, len8, off8, len7, scale := 0, 8, 8, 7, 5
	fields := []model.Field{
		{Name: "CODE", Alias: "代码", Type: "str", Raw: "P1      ", Value: "P1", Offset: &off0, Length: &len8},
		{Name: "RATE", Type: "dec", Raw: "0025000", Value: "0.25000", Offset: &off8, Length: &len7, Scale: &scale},
	}
	res := &model.ParseResult{Fmt: "fixed", Encoding: "gbk", Records: []model.Record{{Index: 1, LineNo: 1, Fields: fields}}}
	var buf bytes.Buffer
	if err := NewEditView(&buf, res, true).Record("", fields, nil, "解析值"); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	wantLines(t, out,
		"│ # │ 字段 │ alias │ 原始值 │ 解析值 │ 类型 │ 偏移 │",
		"│ 1 │ CODE │ 代码 │ P1······ │ P1(2) │ str(8) │ [0,8) │",
		"│ 2 │ RATE │ — │ 0025000 │ 0.25000(7) │ dec(7,5) │ [8,15) │",
	)
	if strings.Contains(out, "预览值") || strings.Contains(out, "修改预览") {
		t.Errorf("an unedited record has no preview heading:\n%s", out)
	}
}

func TestEditViewSectionBatchAndList(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	res := &model.ParseResult{Fmt: "delimited", Encoding: "utf-8", Records: []model.Record{
		{Index: 1, LineNo: 1, Fields: editFields()[:2]},
		{Index: 2, LineNo: 2, Fields: editFields()[:2]},
	}}
	var buf bytes.Buffer
	v := NewEditView(&buf, res, true)
	sec := &model.Section{Title: "文件头 · 清算头", Fields: []model.Field{
		{Name: "文件标识", Alias: "FILE_ID", Type: "str", Raw: "H", Value: "H"},
		{Name: "总笔数", Type: "int", Raw: "3", Value: "3"},
	}}
	if err := v.Section(sec); err != nil {
		t.Fatal(err)
	}
	if err := v.Batch("批量预览 · 字段 状态 -> 00", []EditBatchRow{
		{Record: 2, LineNo: 3, Field: "状态", Old: "待清算", New: "成功"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := v.List(res.Records, nil); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	wantLines(t, out,
		"│ 字段 │ alias │ 值 │",
		"│ 文件标识 │ FILE_ID │ H │",
		"│ 总笔数 │ — │ 3 │",
		"│ # │ 行 │ 字段 │ 原值 │ 预览值 │",
		"│ 2 │ 3 │ 状态 │ 待清算 │ 成功 │",
		"│ 商户号 · MERCHANT_ID │",
	)
	if !strings.Contains(squash(out), "── 批量预览 · 字段 状态 -> 00 ──") {
		t.Errorf("batch table has no heading:\n%s", out)
	}
}

func TestEditViewIntroNeverStartsTheTUI(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	res := &model.ParseResult{Fmt: "delimited", Encoding: "utf-8", SpecName: "T2",
		Header:  &model.Section{Title: "文件头 · 清算头", Fields: []model.Field{{Name: "文件标识", Raw: "H", Value: "H"}}},
		Records: []model.Record{{Index: 1, LineNo: 2, Fields: editFields()}}}
	var buf bytes.Buffer
	if err := NewEditView(&buf, res, true).Intro("T2.333.2026.csv", []string{"spec 来源: spec match: specs/t2-333.yaml"}); err != nil {
		t.Fatal(err)
	}
	wantLines(t, buf.String(),
		"T2.333.2026.csv · T2 · 变长分隔符 · utf-8 · 1 条记录",
		"spec 来源: spec match: specs/t2-333.yaml",
		"── 文件头 · 清算头 ──",
		"│ # │ 字段 │ alias │ 原始值 │ 解析值 │ 类型 │",
		"│ 1 │ 文件标识 │ — │ H │ H(1) │ str │",
	)
	// The record on screen belongs to the caller, not to the intro.
	if strings.Contains(buf.String(), "记录 1/1") || strings.Contains(buf.String(), "记录 #") {
		t.Errorf("Intro still renders a body record: %s", buf.String())
	}
}

func TestEditViewValueHint(t *testing.T) {
	scale, length := 2, 7
	cases := []struct {
		fd   model.FieldDef
		want string
	}{
		{model.FieldDef{Name: "ST", Type: "enum", Map: map[string]string{"00": "成功", "01": "失败"}, MapOrder: []string{"00", "01"}},
			"可选 00=成功、01=失败（写键或显示值均可）"},
		{model.FieldDef{Name: "D", Type: "date", Fmt: "%Y%m%d"}, "格式 %Y%m%d，可写 YYYY-MM-DD 或文件原始形式"},
		{model.FieldDef{Name: "D2", Type: "date"}, "格式 %Y%m%d，可写 YYYY-MM-DD 或文件原始形式"},
		{model.FieldDef{Name: "T", Type: "time"}, "格式 %H%M%S，可写 HH:MM:SS 或文件原始形式"},
		{model.FieldDef{Name: "A", Type: "dec", Scale: &scale, Length: &length}, "展示形式的小数，按 scale=2 还原为原始值 · 定长 7B，当前 3B"},
		{model.FieldDef{Name: "S", Type: "str"}, ""},
	}
	v := NewEditView(&bytes.Buffer{}, &model.ParseResult{Encoding: "utf-8"}, true)
	for _, c := range cases {
		if got := v.ValueHint(c.fd, model.Field{Raw: "315"}); got != c.want {
			t.Errorf("ValueHint(%s) = %q, want %q", c.fd.Name, got, c.want)
		}
	}
}

func TestLineEndingLabel(t *testing.T) {
	if got := LineEndingLabel("unix"); got != "Unix(LF)" || LineEndingLabel("none") != "" {
		t.Errorf("LineEndingLabel = %q / %q", got, LineEndingLabel("none"))
	}
}
