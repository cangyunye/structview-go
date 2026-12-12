package edit

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
	"github.com/cangyunye/structview-go/textenc"
)

func A(selector, field, value string) Assignment {
	return Assignment{Selector: selector, Field: field, Value: value}
}

func mustOpen(t *testing.T, data []byte, s *spec.Spec, format, enc, delim string) *Document {
	t.Helper()
	d, err := Open(data, s, format, enc, delim)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func mustBuild(t *testing.T, d *Document, mode Mode, assigns ...Assignment) *Result {
	t.Helper()
	res, err := d.Build(assigns, mode)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// wantErr fails unless err is non-nil and its message contains every want.
func wantErr(t *testing.T, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("got nil, want an error mentioning %q", want)
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not mention %q", err, w)
		}
	}
}

func wantPlanError(t *testing.T, err error, want ...string) *PlanError {
	t.Helper()
	var pe *PlanError
	if !errors.As(err, &pe) {
		t.Fatalf("got %v, want a PlanError", err)
	}
	wantErr(t, err, want...)
	return pe
}

// t2Spec mirrors the sample T2 clearing file: five body fields with aliases.
func t2Spec(sidecars bool) *spec.Spec {
	s := &spec.Spec{
		Name: "T2 清算文件", Format: "delimited", Encoding: "gbk", Delimiter: "|", Quote: strp(`"`),
		Fields: []model.FieldDef{
			{Name: "商户号", Alias: "MERCHANT_ID", Type: "str"},
			{Name: "交易日期", Alias: "TXN_DATE", Type: "date", Fmt: "%Y%m%d"},
			{Name: "交易金额", Alias: "TXN_AMT", Type: "dec", Scale: intp(2)},
			{Name: "币种", Alias: "CURRENCY", Type: "enum",
				Map: map[string]string{"CNY": "人民币", "USD": "美元"}, MapOrder: []string{"CNY", "USD"}},
			{Name: "状态", Alias: "STATUS", Type: "enum",
				Map:      map[string]string{"00": "成功", "01": "待清算", "02": "失败"},
				MapOrder: []string{"00", "01", "02"}},
		},
	}
	if sidecars {
		s.HeaderName = "清算头"
		s.HeaderFields = []model.FieldDef{
			{Name: "文件标识", Type: "str"},
			{Name: "总笔数", Type: "int"},
			{Name: "总金额", Type: "dec", Scale: intp(2)},
		}
		s.TailName = "清算尾"
		s.TailFields = []model.FieldDef{
			{Name: "文件尾标识", Type: "str"},
			{Name: "总笔数", Type: "int"},
			{Name: "总金额", Type: "dec", Scale: intp(2)},
			{Name: "校验码", Type: "str"},
		}
	}
	return s
}

const t2Body = "M00012345|20261001|10050|CNY|00\r\n" +
	"M00067890|20261002|3150|CNY|01\r\n" +
	"M00011111|20261003|1000|USD|02\r\n"

const t2Text = "H|0001|142.00\r\n" + t2Body + "T|3|142.00|A1B2C3D4\r\n"

// plainFields returns n untyped string fields for parser-level fixtures.
func plainFields(n int) []model.FieldDef {
	fields := make([]model.FieldDef, n)
	for i := range fields {
		fields[i] = model.FieldDef{Name: fmt.Sprintf("col%d", i+1), Type: "str"}
	}
	return fields
}

func changedRecords(res *Result) []int {
	var out []int
	for _, ch := range res.Changes {
		out = append(out, ch.Record)
	}
	return out
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestProbeSeparatesWritableTargetsFromFailures(t *testing.T) {
	// Record 2 lacks the status column, so it cannot take the batch value.
	data := []byte("M1|20260101|10050|CNY|00\nM2|20260102|20000\nM3|20260103|30000|CNY|02\n")
	d := mustOpen(t, data, t2Spec(false), "delimited", "utf-8", "")
	res, failures, err := d.Probe([]Assignment{A("*", "状态", "00")}, Strict)
	if err != nil {
		t.Fatal(err)
	}
	// Every record the selector names is counted, whatever became of it.
	if res.Targets != 3 || !res.Partial || res.Data != nil {
		t.Fatalf("targets %d, partial %v, data %q", res.Targets, res.Partial, res.Data)
	}
	if !sameInts(changedRecords(res), []int{3}) || len(res.NoOps) != 1 || res.NoOps[0].Record != 1 {
		t.Errorf("changes %v, no-ops %+v", changedRecords(res), res.NoOps)
	}
	if len(failures) != 1 || failures[0].Record != 2 || failures[0].LineNo != 2 || failures[0].FieldName != "状态" {
		t.Errorf("failures = %+v", failures)
	}
	// A partial probe never becomes bytes to write, even when asked twice.
	if res.Targets != len(res.Changes)+len(res.NoOps)+len(failures) {
		t.Errorf("targets %d do not add up", res.Targets)
	}
	_, err = d.Build([]Assignment{A("*", "状态", "00")}, Strict)
	wantPlanError(t, err, "整次未修改")

	// A clean probe counts and describes the changes, but never carries bytes:
	// only Build makes something that can be written.
	res, failures, err = d.Probe([]Assignment{A("1,3", "状态", "01")}, Strict)
	if err != nil || failures != nil || res.Partial || res.Targets != 2 || len(res.Changes) != 2 || res.Data != nil {
		t.Fatalf("clean probe: %v, failures %v, %+v", err, failures, res)
	}
	// Nothing to change still describes the targets.
	res, failures, err = d.Probe([]Assignment{A("1", "状态", "00")}, Strict)
	if err != nil || failures != nil || res.Partial || res.Targets != 1 || len(res.NoOps) != 1 || res.Data != nil {
		t.Fatalf("no-change probe: %v, failures %v, %+v", err, failures, res)
	}
	if _, _, err := d.Probe(nil, Strict); err == nil {
		t.Fatal("an empty probe should be an error")
	}
}

func TestBuildTargetsCountEveryNamedField(t *testing.T) {
	d := mustOpen(t, []byte(t2Text), t2Spec(true), "delimited", "utf-8", "")
	res := mustBuild(t, d, Strict, A("1-3", "状态", "00"), A("2", "交易金额", "9.99"), A("0", "总笔数", "3"), A("-1", "总金额", "9.99"))
	if res.Targets != 6 {
		t.Errorf("targets = %d, want 3 + 1 + 1 + 1", res.Targets)
	}
	parts := map[Part]int{}
	for _, ch := range res.Changes {
		parts[ch.Part]++
	}
	if parts[Body] != 3 || parts[Header] != 1 || parts[Trailer] != 1 || len(res.NoOps) != 1 {
		t.Errorf("changes by part %v, no-ops %+v", parts, res.NoOps)
	}
}

func TestAssignmentErrorNamesTheAssignment(t *testing.T) {
	d := mustOpen(t, []byte(t2Body), t2Spec(false), "delimited", "utf-8", "")
	_, err := d.Build([]Assignment{A("1", "状态", "00"), A("2", "交易金额", "abc")}, Strict)
	// With several assignments the message says which one; the error also
	// carries it, for a front end that reports it against the field.
	var ae *AssignmentError
	if !errors.As(err, &ae) || ae.Assignment.Selector != "2" || ae.Assignment.Field != "交易金额" {
		t.Fatalf("err = %v (%T)", err, err)
	}
	wantErr(t, err, `#2.交易金额="abc": 无法解析为数值`)
	if ae.Err.Error() != "无法解析为数值" {
		t.Errorf("reason = %q, want it without the prefix", ae.Err)
	}
	// On its own the assignment is not prefixed.
	_, err = d.Build([]Assignment{A("2", "交易金额", "abc")}, Strict)
	wantErr(t, err, "无法解析为数值")
	if strings.Contains(err.Error(), "#2") {
		t.Errorf("a single assignment is still prefixed: %v", err)
	}
	// A record that cannot take a valid value is not about the assignment.
	short := mustOpen(t, []byte("M1|20260101|10050|CNY|00\nM2|20260102|20000\n"), t2Spec(false), "delimited", "utf-8", "")
	_, err = short.Build([]Assignment{A("*", "状态", "01")}, Strict)
	if errors.As(err, &ae) {
		t.Errorf("a short record was reported as %v", err)
	}
	wantPlanError(t, err, "整次未修改")
}

func TestLocateSaysWhereAnAssignmentLands(t *testing.T) {
	// Header on line 1, body on lines 2-4, trailer on line 5.
	d := mustOpen(t, []byte(t2Text), t2Spec(true), "delimited", "utf-8", "")
	cases := []struct {
		a    Assignment
		want Location
	}{
		{A("2", "交易金额", "1"), Location{Part: Body, Record: 2, Line: 3, Column: 3, Field: "交易金额"}},
		{A("1-3", "状态", "1"), Location{Part: Body, Record: 1, Line: 2, Column: 5, Field: "状态"}},
		{A("0", "总笔数", "1"), Location{Part: Header, Record: 0, Line: 1, Column: 2, Field: "总笔数"}},
		{A("-1", "总金额", "1"), Location{Part: Trailer, Record: -1, Line: 5, Column: 3, Field: "总金额"}},
		// What cannot be resolved is left out.
		{A("2", "没有这个字段", "1"), Location{Part: Body, Record: 2, Line: 3}},
		{Assignment{Selector: "2", Column: 9}, Location{Part: Body, Record: 2, Line: 3}},
		{A("9", "交易金额", "1"), Location{}},
		{A("x", "交易金额", "1"), Location{}},
	}
	for _, c := range cases {
		if got := d.Locate(c.a); got != c.want {
			t.Errorf("Locate(%+v) = %+v, want %+v", c.a, got, c.want)
		}
	}
}

func TestBuildBatchRangeListAndAll(t *testing.T) {
	d := mustOpen(t, mustEncode(t, t2Body, "gbk"), t2Spec(false), "delimited", "gbk", "")
	cases := []struct {
		selector string
		want     []int
	}{
		{"*", []int{1, 2, 3}},
		{"1-2", []int{1, 2}},
		{"2-3", []int{2, 3}},
		{"3-3", []int{3}},
		{"1,3", []int{1, 3}},
		{"3,1", []int{3, 1}},
		{"1-1,3", []int{1, 3}},
		{"1-2,2-3", nil},
		{"1,1", nil},
	}
	for _, c := range cases {
		res, err := d.Build([]Assignment{A(c.selector, "交易金额", "9.99")}, Strict)
		if c.want == nil {
			if err == nil {
				t.Errorf("selector #%s: expected a duplicate error", c.selector)
			}
			continue
		}
		if err != nil {
			t.Errorf("selector #%s: %v", c.selector, err)
			continue
		}
		if got := changedRecords(res); !sameInts(got, c.want) {
			t.Errorf("selector #%s changed %v, want %v", c.selector, got, c.want)
		}
		if len(res.Groups) != 1 || res.Groups[0].TargetCount != len(c.want) {
			t.Errorf("selector #%s: groups = %#v", c.selector, res.Groups)
		}
		for _, ch := range res.Changes {
			if ch.NewRaw != "999" || ch.NewValue != "9.99" || ch.Token != "999" || ch.Pad != "" ||
				ch.FieldName != "交易金额" || ch.FieldAlias != "TXN_AMT" || ch.FieldNo != 3 || ch.LineNo != ch.Record {
				t.Errorf("selector #%s: change = %#v", c.selector, ch)
			}
		}
	}
}

func TestBuildBatchIsAllOrNothing(t *testing.T) {
	data := []byte("M1|20260101|10050|CNY|a\nM2|20260102|20000\nM3|20260103|30000|CNY|c\n")
	d := mustOpen(t, data, delimitedSpec(), "delimited", "utf-8", "")
	_, err := d.Build([]Assignment{A("*", "备注", "x")}, Strict)
	pe := wantPlanError(t, err, "整次未修改", "记录 #2（行2）字段 备注：该行只有 3 列，无法定位第 5 列")
	if len(pe.Failures) != 1 || pe.Failures[0].Record != 2 || pe.Failures[0].LineNo != 2 {
		t.Fatalf("failures = %#v", pe.Failures)
	}

	// Naming only the records that can take the value is fine.
	res := mustBuild(t, d, Strict, A("1,3", "备注", "x"))
	if len(res.Changes) != 2 || !bytes.Contains(res.Data, []byte("M2|20260102|20000\n")) {
		t.Fatalf("changes = %#v, data = %q", res.Changes, res.Data)
	}
}

func TestBuildSelectorErrors(t *testing.T) {
	d := mustOpen(t, mustEncode(t, t2Body, "gbk"), t2Spec(false), "delimited", "gbk", "")
	_, err := d.Build([]Assignment{A("4", "状态", "x")}, Strict)
	wantErr(t, err, "记录 #4 不存在（共 3 条）")
	_, err = d.Build([]Assignment{A("2-9", "状态", "x")}, Strict)
	wantErr(t, err, "记录 #9 不存在")
	_, err = d.Build([]Assignment{A("9-12", "状态", "x")}, Strict)
	wantErr(t, err, "记录 #9 不存在")
	_, err = d.Build([]Assignment{A("1", "1-2", "x")}, Strict)
	wantErr(t, err, `字段 "1-2" 不存在`, "可用字段: 商户号, 交易日期, 交易金额, 币种, 状态")

	_, err = d.Build([]Assignment{A("1", "状态", "00"), A("1", "状态", "01")}, Strict)
	wantErr(t, err, "记录 #1 字段 状态 在本次编辑中重复指定")
	_, err = d.Build([]Assignment{A("1-3", "状态", "00"), A("2,3", "状态", "01")}, Strict)
	wantErr(t, err, "记录 #2 字段 状态 在本次编辑中重复指定")
	// The same record with different fields, or the same field on different records, is fine.
	mustBuild(t, d, Strict, A("1", "状态", "00"), A("1", "币种", "美元"), A("2", "状态", "00"))

	// With several expressions the offending one is named.
	_, err = d.Build([]Assignment{A("1", "状态", "00"), A("9", "状态", "00")}, Strict)
	wantErr(t, err, `#9.状态="00": 记录 #9 不存在`)

	if _, err := d.Build(nil, Strict); err == nil {
		t.Error("expected an error for no assignments")
	}

	_, err = d.Build([]Assignment{A("0", "文件标识", "X")}, Strict)
	wantErr(t, err, "文件头不可用", "#0")
	_, err = d.Build([]Assignment{A("-1", "总金额", "1.00")}, Strict)
	wantErr(t, err, "文件尾不可用", "#-1")
}

func TestBuildHeaderAndTrailer(t *testing.T) {
	data := mustEncode(t, t2Text, "gbk")
	d := mustOpen(t, data, t2Spec(true), "delimited", "gbk", "")
	if !d.HasHeader() || !d.HasTrailer() || d.HeaderLineNo() != 1 || d.TrailerLineNo() != 5 {
		t.Fatalf("header/tail lines = %d/%d", d.HeaderLineNo(), d.TrailerLineNo())
	}
	if n := len(d.Res.Records); n != 3 {
		t.Fatalf("body records = %d, header and trailer must not be counted", n)
	}
	res := mustBuild(t, d, Strict,
		A("0", "总笔数", "4"),
		A("0", "总金额", "9.5"),
		A("-1", "总金额", "150.00"),
		A("-1", "校验码", "Z"),
		A("*", "状态", "成功"),
	)
	// The header and trailer write amounts with a decimal point ("142.00"), so
	// a typed decimal is stored as typed instead of being shifted by scale.
	want := "H|4|9.5\r\n" +
		"M00012345|20261001|10050|CNY|00\r\n" +
		"M00067890|20261002|3150|CNY|00\r\n" +
		"M00011111|20261003|1000|USD|00\r\n" +
		"T|3|150.00|Z\r\n"
	if got := string(res.Data); got != want {
		t.Fatalf("data = %q, want %q", got, want)
	}
	if len(res.Changes) != 6 || len(res.Groups) != 5 || len(res.NoOps) != 1 {
		t.Fatalf("changes = %#v noops = %#v groups = %d", res.Changes, res.NoOps, len(res.Groups))
	}
	head := res.Changes[0]
	if head.Part != Header || head.Record != 0 || head.LineNo != 1 || head.OldRaw != "0001" || head.NewRaw != "4" {
		t.Errorf("header change = %#v", head)
	}
	tail := res.Changes[2]
	if tail.Part != Trailer || tail.Record != -1 || tail.LineNo != 5 || tail.NewRaw != "150.00" || tail.NewValue != "150.00" {
		t.Errorf("trailer change = %#v", tail)
	}
	// Record #1 already holds 成功 (00): a no-op, not a change.
	if noop := res.NoOps[0]; noop.Record != 1 || noop.NewValue != noop.OldValue {
		t.Errorf("no-op = %#v", noop)
	}
	if res.TotalLines != 5 || len(res.Lines) != 4 {
		t.Errorf("lines = %#v of %d", res.Lines, res.TotalLines)
	}
	for _, lc := range res.Lines {
		if lc.LineNo == 2 {
			t.Errorf("record #1 was rewritten although it was a no-op: %#v", lc)
		}
	}
	if !bytes.Equal(d.Data, data) {
		t.Error("Build modified the document")
	}
}

func TestBuildDecimalFollowsTheRecordConvention(t *testing.T) {
	// A typed decimal ("100.50") is shifted by scale only when the record
	// stores implied decimals; a record that writes "100.50" keeps it as is.
	s := &spec.Spec{Fields: []model.FieldDef{{Name: "AMT", Type: "dec", Scale: intp(2)}}}
	mixed := []byte("10050\n100.50\n")
	d := mustOpen(t, mixed, s, "delimited", "utf-8", "|")
	res := mustBuild(t, d, Strict, A("*", "AMT", "200.50"))
	if got, want := string(res.Data), "20050\n200.50\n"; got != want {
		t.Fatalf("data = %q, want %q", got, want)
	}

	// The plan's own example is a no-op on the sample file: the trailer already
	// holds 142.00.
	d = mustOpen(t, mustEncode(t, t2Text, "gbk"), t2Spec(true), "delimited", "gbk", "")
	res = mustBuild(t, d, Strict, A("-1", "总金额", "142.00"))
	if len(res.Changes) != 0 || len(res.NoOps) != 1 || !bytes.Equal(res.Data, d.Data) {
		t.Fatalf("result = changes %#v noops %#v", res.Changes, res.NoOps)
	}

	// A fixed field that writes explicit decimals is padded with spaces, never
	// with zeros on the left.
	fixed := &spec.Spec{Format: "fixed", Encoding: "utf-8",
		Fields: []model.FieldDef{{Name: "RATE", Type: "dec", Length: intp(8), Scale: intp(5)}}}
	d = mustOpen(t, []byte("0.25000 \n"), fixed, "fixed", "utf-8", "")
	res = mustBuild(t, d, Strict, A("1", "RATE", "0.5"))
	if got := string(res.Data); got != "0.5     \n" {
		t.Fatalf("data = %q", got)
	}
}

func TestBuildHeaderTrailerShortLine(t *testing.T) {
	data := mustEncode(t, "H|0001\r\nM00012345|20261001|10050|CNY|00\r\nT|3|142.00|A1B2C3D4\r\n", "gbk")
	d := mustOpen(t, data, t2Spec(true), "delimited", "gbk", "")
	_, err := d.Build([]Assignment{A("0", "总金额", "9.5")}, Strict)
	wantPlanError(t, err, "文件头（行1）字段 总金额：该行只有 2 列，无法定位第 3 列")
}

func TestBuildHeaderTrailerBlankLines(t *testing.T) {
	// Delimited files skip blank lines when picking the header and trailer.
	data := []byte("\nH|0001|142.00\nM1|20260101|10050|CNY|00\n\nT|3|142.00|A1B2C3D4\n\n")
	d := mustOpen(t, data, t2Spec(true), "delimited", "utf-8", "")
	if d.HeaderLineNo() != 2 || d.TrailerLineNo() != 5 {
		t.Fatalf("header/tail lines = %d/%d", d.HeaderLineNo(), d.TrailerLineNo())
	}
	res := mustBuild(t, d, Strict, A("0", "文件标识", "X"), A("-1", "校验码", "Y"))
	want := "\nX|0001|142.00\nM1|20260101|10050|CNY|00\n\nT|3|142.00|Y\n\n"
	if string(res.Data) != want {
		t.Fatalf("data = %q, want %q", res.Data, want)
	}
}

func TestBuildOverrideLetsLaterAssignmentWin(t *testing.T) {
	d := mustOpen(t, mustEncode(t, t2Body, "gbk"), t2Spec(false), "delimited", "gbk", "")
	res := mustBuild(t, d, Override,
		A("*", "状态", "成功"),
		A("2,3", "状态", "失败"),
	)
	// #1 already holds 成功, #2 ends at 失败, and #3 is written back to its
	// original 失败 by the later assignment. Both records the later assignment
	// took over are reported under it, so the batch group has no change left.
	want := "M00012345|20261001|10050|CNY|00\r\n" +
		"M00067890|20261002|3150|CNY|02\r\n" +
		"M00011111|20261003|1000|USD|02\r\n"
	if got := string(res.Data); got != want {
		t.Fatalf("data = %q, want %q", got, want)
	}
	if got := changedRecords(res); !sameInts(got, []int{2}) {
		t.Errorf("changes = %#v", res.Changes)
	}
	if len(res.NoOps) != 2 || len(res.Groups) != 2 ||
		len(res.Groups[0].Changes) != 0 || res.Groups[0].NoOps[0].Record != 1 ||
		len(res.Groups[1].Changes) != 1 || res.Groups[1].Changes[0].Record != 2 ||
		len(res.Groups[1].NoOps) != 1 || res.Groups[1].NoOps[0].Record != 3 {
		t.Errorf("noops = %#v groups = %#v", res.NoOps, res.Groups)
	}
}

func TestBuildDelimitedKeepsOtherCellBytes(t *testing.T) {
	keep := "M1|20260101|10050|CNY|  \"备注|\"\"一\"\"  \"\r\nM22|20260102|20000|USD|普通 \r\n"
	d := mustOpen(t, mustEncode(t, keep, "gbk"), t2Spec(false), "delimited", "gbk", "")
	res := mustBuild(t, d, Strict, A("1,2", "交易金额", "300.00"))
	want := mustEncode(t, "M1|20260101|30000|CNY|  \"备注|\"\"一\"\"  \"\r\nM22|20260102|30000|USD|普通 \r\n", "gbk")
	if !bytes.Equal(res.Data, want) {
		t.Fatalf("data = %x, want %x", res.Data, want)
	}
}

func TestBuildDelimitedKeepsNonCanonicalBytes(t *testing.T) {
	// GBK stores '€' as the single byte 0x80, but the encoder writes A2E3.
	// Only the target cell may change; re-encoding the line would rewrite it.
	data := []byte("M1\x80|20260101|10050|CNY|00\n")
	d := mustOpen(t, data, t2Spec(false), "delimited", "gbk", "")
	res := mustBuild(t, d, Strict, A("1", "交易金额", "1"))
	if want := []byte("M1\x80|20260101|1|CNY|00\n"); !bytes.Equal(res.Data, want) {
		t.Fatalf("data = %x, want %x", res.Data, want)
	}
}

func TestBuildDelimitedLatin1KeepsBytes(t *testing.T) {
	s := &spec.Spec{Fields: []model.FieldDef{{Name: "A", Type: "str"}, {Name: "B", Type: "int"}}}
	d := mustOpen(t, []byte("caf\xe9|1\nr\xe9sum\xe9|2\n"), s, "delimited", "latin-1", "|")
	res := mustBuild(t, d, Strict, A("*", "B", "7"))
	if got, want := string(res.Data), "caf\xe9|7\nr\xe9sum\xe9|7\n"; got != want {
		t.Fatalf("data = %x, want %x", got, want)
	}
}

func TestBuildDelimitedQuoting(t *testing.T) {
	const prefix = "M1|20260101|10050|CNY|"
	cases := []struct {
		name   string
		cell   string
		value  string
		want   string
		errHas string
	}{
		{"quote when needed", "旧", `a|b"c`, `"a|b""c"`, ""},
		{"keep quoted style", `"旧"`, "new", `"new"`, ""},
		{"quotes are not forced", "旧", "new", "new", ""},
		{"clear", "旧", "", "", ""},
		{"clear quoted", `"旧"`, "", `""`, ""},
		{"newline rejected", "旧", "a\nb", "", "值不能包含换行"},
		{"CR rejected", "旧", "a\rb", "", "值不能包含换行"},
		{"unencodable rejected", "旧", "😀", "", "无法用 gbk 编码"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := mustOpen(t, mustEncode(t, prefix+c.cell+"\n", "gbk"), delimitedSpec(), "delimited", "gbk", "")
			res, err := d.Build([]Assignment{A("1", "备注", c.value)}, Strict)
			if c.errHas != "" {
				wantErr(t, err, c.errHas)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, want := string(res.Data), prefix+c.want+"\n"; got != want {
				t.Fatalf("data = %q, want %q", got, want)
			}
		})
	}

	t.Run("multi-char delimiter", func(t *testing.T) {
		multi := &spec.Spec{Delimiter: "||", Fields: plainFields(3)}
		d := mustOpen(t, []byte("a||b||c\n"), multi, "delimited", "utf-8", "")
		res := mustBuild(t, d, Strict, A("1", "col3", "x"))
		if string(res.Data) != "a||b||x\n" {
			t.Fatalf("data = %q", res.Data)
		}
		_, err := d.Build([]Assignment{A("1", "col3", "x||y")}, Strict)
		wantErr(t, err, `当前分隔符 "||" 不支持引号规则`, "值不能包含分隔符")
	})

	t.Run("quoting disabled", func(t *testing.T) {
		noQuote := &spec.Spec{Delimiter: "|", Fields: plainFields(3)}
		noQuote.Quote = nil
		d := mustOpen(t, []byte("a|b|say \"hi\"\n"), noQuote, "delimited", "utf-8", "")
		res := mustBuild(t, d, Strict, A("1", "col2", `say "there"`))
		if string(res.Data) != "a|say \"there\"|say \"hi\"\n" {
			t.Fatalf("data = %q", res.Data)
		}
		_, err := d.Build([]Assignment{A("1", "col2", "a|b")}, Strict)
		wantErr(t, err, "值不能包含分隔符")
	})
}

func TestBuildLineEndingsAndBOM(t *testing.T) {
	s := &spec.Spec{Fields: []model.FieldDef{{Name: "A", Type: "int"}}}
	for eol, name := range map[string]string{"\n": "LF", "\r\n": "CRLF", "\r": "CR"} {
		d := mustOpen(t, []byte("1"+eol+"2"+eol+"3"), s, "delimited", "utf-8", "|")
		res := mustBuild(t, d, Strict, A("2", "A", "20"))
		if got, want := string(res.Data), "1"+eol+"20"+eol+"3"; got != want {
			t.Errorf("%s: data = %q, want %q", name, got, want)
		}
	}
	d := mustOpen(t, []byte("1\r\n2\n3\r4\r\n"), s, "delimited", "utf-8", "|")
	res := mustBuild(t, d, Strict, A("*", "A", "9"))
	if got, want := string(res.Data), "9\r\n9\n9\r9\r\n"; got != want {
		t.Errorf("mixed: data = %q, want %q", got, want)
	}

	bom := []byte{0xEF, 0xBB, 0xBF}
	ab := &spec.Spec{Fields: []model.FieldDef{{Name: "A", Type: "int"}, {Name: "B", Type: "int"}}}
	d = mustOpen(t, append(append([]byte{}, bom...), "a|1\r\nb|2\r\n"...), ab, "delimited", "utf-8-sig", "|")
	res = mustBuild(t, d, Strict, A("2", "B", "20"))
	if got, want := string(res.Data), "\uFEFFa|1\r\nb|20\r\n"; got != want {
		t.Errorf("UTF-8 BOM: data = %q, want %q", got, want)
	}
}

func TestBuildWideEncodingsKeepBytesAroundTheCell(t *testing.T) {
	s := &spec.Spec{Fields: []model.FieldDef{{Name: "A", Type: "str"}, {Name: "B", Type: "int"}}}
	for _, enc := range []string{"utf-16-le", "utf-16-be"} {
		bom := []byte{0xFF, 0xFE}
		if enc == "utf-16-be" {
			bom = []byte{0xFE, 0xFF}
		}
		data := append(append([]byte{}, bom...), mustEncode(t, "中文😀|1\r\nb|2\r\n", enc)...)
		d := mustOpen(t, data, s, "delimited", enc, "|")
		res := mustBuild(t, d, Strict, A("1", "B", "7"))
		text, err := textenc.DecodeStrict(res.Data, enc)
		if err != nil {
			t.Fatal(err)
		}
		if want := "\uFEFF中文😀|7\r\nb|2\r\n"; text != want {
			t.Errorf("%s: decoded = %q, want %q", enc, text, want)
		}
		if !bytes.HasPrefix(res.Data, bom) {
			t.Errorf("%s: BOM lost", enc)
		}
	}
}

func TestBuildFixedPaddingStyles(t *testing.T) {
	s := fixedSpec() // CODE(8) RATE(7, dec scale 5) ST(1, enum)
	cases := []struct {
		name, line, field, value, want, pad string
	}{
		{"zero pad follows record", "P1      00250001", "RATE", "0.5", "P1      00500001", "左补 0 至 7B"},
		{"space pad follows record", "P1      25     1", "RATE", "0.5", "P1      50000  1", "右补空格至 7B"},
		{"text pad follows record", "P2      00000001", "CODE", "AB", "AB      00000001", "右补空格至 8B"},
		{"exact fit", "P1      00250001", "CODE", "12345678", "1234567800250001", ""},
		{"negative keeps its sign", "P1      00250001", "RATE", "-0.5", "P1      -0500001", "左补 0 至 7B"},
		{"clear pads with spaces", "P1      00250001", "CODE", "", "        00250001", "右补空格至 8B"},
		{"clear numeric pads with spaces", "P1      00250001", "RATE", "", "P1             1", "右补空格至 7B"},
		{"last field without trailing bytes", "P1      00250001", "ST", "停售", "P1      00250000", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := mustOpen(t, []byte(c.line+"\r\n"), s, "fixed", "utf-8", "")
			res := mustBuild(t, d, Strict, A("1", c.field, c.value))
			if got := string(res.Data); got != c.want+"\r\n" {
				t.Fatalf("data = %q, want %q", got, c.want)
			}
			if res.Changes[0].Pad != c.pad {
				t.Errorf("pad note = %q, want %q", res.Changes[0].Pad, c.pad)
			}
		})
	}
}

func TestBuildFixedBatchPaddingIsPerRecord(t *testing.T) {
	data := []byte("P1      0025000\nP2      25     \nP3      0000002\n")
	d := mustOpen(t, data, fixedSpec(), "fixed", "utf-8", "")
	res := mustBuild(t, d, Strict, A("*", "RATE", "1"))
	want := "P1      0000001\nP2      1      \nP3      0000001\n"
	if got := string(res.Data); got != want {
		t.Fatalf("data = %q, want %q", got, want)
	}
	if len(res.Changes) != 3 ||
		res.Changes[0].Pad != "左补 0 至 7B" || res.Changes[1].Pad != "右补空格至 7B" || res.Changes[2].Pad != "左补 0 至 7B" {
		t.Fatalf("changes = %#v", res.Changes)
	}
}

func TestBuildFixedErrors(t *testing.T) {
	d := mustOpen(t, []byte("P1      00250001\nP2      00300000\n"), fixedSpec(), "fixed", "utf-8", "")
	_, err := d.Build([]Assignment{A("1", "CODE", "ABCDEFGHI")}, Strict)
	wantErr(t, err, `值 "ABCDEFGHI" 编码后 9 字节，超过字段长度 8 字节`)
	_, err = d.Build([]Assignment{A("1", "RATE", "0.123456")}, Strict)
	wantErr(t, err, "小数位超过字段 scale=5")
	_, err = d.Build([]Assignment{A("1", "NOPE", "x")}, Strict)
	wantErr(t, err, `字段 "NOPE" 不存在（可用字段: CODE, RATE, ST）`)
	_, err = d.Build([]Assignment{{Selector: "1", Column: 9, Value: "x"}}, Strict)
	wantErr(t, err, "列序号 9 超出范围（1-3）")
	_, err = d.Build([]Assignment{A("1", "CODE", "a\nb")}, Strict)
	wantErr(t, err, "值不能包含换行")

	gbk := &spec.Spec{Format: "fixed", Encoding: "gbk",
		Fields: []model.FieldDef{{Name: "NAME", Type: "str", Length: intp(8)}}}
	d = mustOpen(t, mustEncode(t, "旧名字  \n", "gbk"), gbk, "fixed", "gbk", "")
	_, err = d.Build([]Assignment{A("1", "NAME", "一二三四五")}, Strict)
	wantErr(t, err, "编码后 10 字节，超过字段长度 8 字节")
	_, err = d.Build([]Assignment{A("1", "NAME", "😀")}, Strict)
	wantErr(t, err, "无法用 gbk 编码")

	short := &spec.Spec{Format: "fixed", Encoding: "utf-8", AllowShort: true,
		Fields: []model.FieldDef{
			{Name: "CODE", Type: "str", Length: intp(8)},
			{Name: "RATE", Type: "dec", Length: intp(7), Scale: intp(5)},
		}}
	d = mustOpen(t, []byte("P1      0025000\nP2      \nP3      \n"), short, "fixed", "utf-8", "")
	_, err = d.Build([]Assignment{A("*", "RATE", "1")}, Strict)
	pe := wantPlanError(t, err, "2 条目标记录无法修改", "整次未修改",
		"记录 #2（行2）字段 RATE：字段在行内不完整（偏移 8，长度 7，行长 8）",
		"记录 #3（行3）字段 RATE")
	if len(pe.Failures) != 2 {
		t.Fatalf("failures = %#v", pe.Failures)
	}
}

func TestBuildFixedHeaderAndTrailer(t *testing.T) {
	s := &spec.Spec{Format: "fixed", Encoding: "utf-8",
		Fields: []model.FieldDef{
			{Name: "CODE", Type: "str", Length: intp(4)},
			{Name: "AMT", Type: "int", Length: intp(4)},
		},
		HeaderFields: []model.FieldDef{{Name: "HCOUNT", Type: "int", Length: intp(8)}},
		TailFields:   []model.FieldDef{{Name: "TSUM", Type: "int", Length: intp(8)}},
	}
	d := mustOpen(t, []byte("00000002\nA   1000\nB   2000\n00003000\n"), s, "fixed", "utf-8", "")
	res := mustBuild(t, d, Strict, A("0", "HCOUNT", "5"), A("-1", "TSUM", "1"), A("*", "AMT", "7"))
	want := "00000005\nA   0007\nB   0007\n00000001\n"
	if got := string(res.Data); got != want {
		t.Fatalf("data = %q, want %q", got, want)
	}
	if res.Changes[0].Part != Header || res.Changes[1].Part != Trailer {
		t.Fatalf("parts = %#v", res.Changes)
	}
	for _, lc := range res.Lines {
		if lc.LineNo == 2 && (lc.Old != "A···1000" || lc.New != "A···0007") {
			t.Errorf("fixed line preview = %#v", lc)
		}
	}
}

func TestBuildDisplayValueForms(t *testing.T) {
	d := mustOpen(t, mustEncode(t, t2Body, "gbk"), t2Spec(false), "delimited", "gbk", "")
	assigns, err := ParseAssignments([]string{`#1.交易日期=2026-12-31`, `#2.币种=美元`, `#3["交易金额"] = 7`})
	if err != nil {
		t.Fatal(err)
	}
	res := mustBuild(t, d, Strict, assigns...)
	want := "M00012345|20261231|10050|CNY|00\r\n" +
		"M00067890|20261002|3150|USD|01\r\n" +
		"M00011111|20261003|7|USD|02\r\n"
	if got := string(res.Data); got != want {
		t.Fatalf("data = %q, want %q", got, want)
	}
}

func TestBuildFieldNamesThatLookLikeNumbers(t *testing.T) {
	s := &spec.Spec{Fields: []model.FieldDef{{Name: "1", Type: "int"}, {Name: "2", Type: "int"}}}
	d := mustOpen(t, []byte("10|20\n"), s, "delimited", "utf-8", "|")
	// ".N" names a field, "[N]" is always a column.
	assigns, err := ParseAssignments([]string{"#1.2=11", "#1[1]=22"})
	if err != nil {
		t.Fatal(err)
	}
	res := mustBuild(t, d, Strict, assigns...)
	if string(res.Data) != "22|11\n" {
		t.Fatalf("data = %q", res.Data)
	}
}

func TestOpenRejectsUneditableInput(t *testing.T) {
	if _, err := Open(nil, nil, "json", "utf-8", ""); err == nil {
		t.Error("json should not be editable")
	}
	if _, err := Open([]byte("a|b\n"), nil, "fixed", "utf-8", ""); err == nil {
		t.Error("fixed without a spec should not be editable")
	}
	if _, err := Open([]byte("a|b\n"), nil, "delimited", "", ""); err == nil {
		t.Error("a missing encoding should not be editable")
	}
	loneSurrogate := []byte{0xFF, 0xFE, 'a', 0, '|', 0, 0x00, 0xD8}
	if _, err := Open(loneSurrogate, nil, "delimited", "utf-16-le", "|"); err == nil {
		t.Error("a file that cannot be decoded strictly should not be editable")
	}
}

func TestBuildGenericColumnNames(t *testing.T) {
	d := mustOpen(t, []byte("a|1|x\nb|2|y\n"), nil, "delimited", "utf-8", "")
	assigns, err := ParseAssignments([]string{`#*.col2=9`, `#2[3]=zed`})
	if err != nil {
		t.Fatal(err)
	}
	res := mustBuild(t, d, Strict, assigns...)
	if got, want := string(res.Data), "a|9|x\nb|9|zed\n"; got != want {
		t.Fatalf("data = %q, want %q", got, want)
	}
	_, err = d.Build([]Assignment{A("1", "col9", "9")}, Strict)
	wantErr(t, err, `字段 "col9" 不存在（可用字段: col1, col2, col3）`)
	_, err = d.Build([]Assignment{A("0", "col1", "9")}, Strict)
	wantErr(t, err, "文件头不可用")
}

func TestBuildNoChangeReturnsOriginalBytes(t *testing.T) {
	data := mustEncode(t, t2Body, "gbk")
	d := mustOpen(t, data, t2Spec(false), "delimited", "gbk", "")
	res := mustBuild(t, d, Strict, A("2", "交易金额", "31.50"))
	if len(res.Changes) != 0 || len(res.NoOps) != 1 || !bytes.Equal(res.Data, data) || len(res.Lines) != 0 {
		t.Fatalf("result = %#v", res)
	}

	empty := mustOpen(t, []byte("\n"), &spec.Spec{Fields: []model.FieldDef{{Name: "A"}}}, "delimited", "utf-8", "|")
	_, err := empty.Build([]Assignment{A("*", "A", "x")}, Strict)
	wantErr(t, err, "文件没有体记录")
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.csv")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Fatalf("file = %q", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "a.csv" {
		t.Fatalf("temp file left behind: %v", entries)
	}
	// A path that does not exist yet (-o to a new copy) is created.
	fresh := filepath.Join(dir, "fresh", "new.csv")
	if err := os.MkdirAll(filepath.Dir(fresh), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(fresh, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(fresh); string(got) != "x" {
		t.Fatalf("fresh file = %q", got)
	}
	if err := WriteFileAtomic(filepath.Join(dir, "no-such-dir", "new.csv"), []byte("x")); err == nil {
		t.Fatal("expected an error for a directory that does not exist")
	}
}

func TestWriteFileAtomicReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the read-only permission bit")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "ro.csv")
	if err := os.WriteFile(path, []byte("old"), 0o444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o644)
	// Renaming only needs a writable directory, so without the write probe a
	// read-only file would be replaced on Unix.
	err := WriteFileAtomic(path, []byte("new"))
	if err == nil {
		t.Fatal("expected a read-only file to be refused")
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Fatalf("read-only file was changed: %q", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}

func TestWriteFileAtomicKeepsMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not meaningful on Windows")
	}
	path := filepath.Join(t.TempDir(), "a.csv")
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v, want -rw-r-----", info.Mode())
	}
}

func TestWriteFileAtomicFileInUse(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows refuses to replace a file that another handle has open")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "busy.csv")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := WriteFileAtomic(path, []byte("new")); err == nil {
		t.Fatal("expected an error while the file is open elsewhere")
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Fatalf("file was replaced while open: %q", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}
