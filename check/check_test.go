package check

import (
	"strings"
	"testing"

	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
)

func testDefs() (body, head, tail []model.FieldDef) {
	intp := func(n int) *int { return &n }
	body = []model.FieldDef{
		{Name: "商户号", Alias: "MERCHANT_ID", Type: "str"},
		{Name: "交易日期", Alias: "TXN_DATE", Type: "date", Fmt: "%Y%m%d"},
		{Name: "交易金额", Alias: "TXN_AMT", Type: "dec", Scale: intp(2)},
		{Name: "币种", Alias: "CURRENCY", Type: "enum", Map: map[string]string{"CNY": "人民币", "USD": "美元"}},
		{Name: "状态", Alias: "STATUS", Type: "enum", Map: map[string]string{"00": "成功", "01": "待清算"}},
		{Name: "卡号", Alias: "CARD_NO", Type: "int"},
		{Name: "交易时间", Alias: "TXN_TIME", Type: "time", Fmt: "%H%M%S"},
		{Name: "备注", Alias: "REMARK", Type: "str"},
	}
	head = []model.FieldDef{
		{Name: "文件标识", Alias: "FILE_ID", Type: "str"},
		{Name: "机构号", Alias: "ORG_CODE", Type: "str"},
		{Name: "业务日期", Alias: "BUS_DATE", Type: "date", Fmt: "%Y%m%d"},
		{Name: "总笔数", Alias: "TOTAL_COUNT", Type: "int"},
		{Name: "总金额", Alias: "TOTAL_AMOUNT", Type: "dec", Scale: intp(2)},
		{Name: "校验时间", Alias: "CHECK_TIME", Type: "time", Fmt: "%H%M%S"},
	}
	tail = []model.FieldDef{
		{Name: "记录类型", Alias: "REC_TYPE", Type: "str"},
		{Name: "总笔数", Alias: "TOTAL_COUNT", Type: "int"},
		{Name: "总金额", Alias: "TOTAL_AMOUNT", Type: "dec", Scale: intp(2)},
		{Name: "校验码", Alias: "CHECK_CODE", Type: "str"},
	}
	return
}

func parsedFields(defs []model.FieldDef, raws []string) []model.Field {
	out := make([]model.Field, 0, len(raws))
	for i, raw := range raws {
		if i >= len(defs) {
			out = append(out, model.Field{Name: "extra", Type: "str", Raw: raw, Value: raw})
			continue
		}
		fd := defs[i]
		value, ferr := field.FormatValue(fd, raw)
		out = append(out, model.Field{
			Name: fd.Name, Alias: fd.Alias, Type: fd.Type, Raw: raw, Value: value, Error: ferr,
		})
	}
	return out
}

func testInput(strict bool, bodyRaws [][]string) Input {
	bodyDefs, headDefs, tailDefs := testDefs()
	res := &model.ParseResult{
		SpecName: "T", Fmt: "delimited", Encoding: "utf-8", Delimiter: "|", LineEnding: "unix",
		Header:  &model.Section{Title: "文件头 · 头", Fields: parsedFields(headDefs, []string{"H", "001", "20141230", "0000120", "10050", "231000"})},
		Trailer: &model.Section{Title: "文件尾 · 尾", Fields: parsedFields(tailDefs, []string{"T", "3", "10050", "ABCD"})},
	}
	for i, raws := range bodyRaws {
		res.Records = append(res.Records, model.Record{Index: i + 1, LineNo: i + 2, Fields: parsedFields(bodyDefs, raws)})
	}
	return Input{
		Filename: "boss.03", SpecName: "T", Format: "delimited", Encoding: "utf-8", LineEnding: "unix", Delimiter: "|",
		Res: res,
		Spec: &spec.Spec{
			Name: "T", Format: "delimited", Delimiter: "|",
			Fields: bodyDefs, HeaderFields: headDefs, TailFields: tailDefs,
			HeaderName: "头", TailName: "尾",
		},
		Strict: strict,
	}
}

func validBody() [][]string {
	return [][]string{
		{"M1", "20260101", "10050", "CNY", "00", "00001", "090000", "ok"},
		{"M2", "20260102", "20000", "USD", "01", "00002", "091500", " x "},
		{"M3", "20260103", "10050", "CNY", "00", "00003", "231000", "ok"},
	}
}

func runExpr(t *testing.T, in Input, expr string) *Result {
	t.Helper()
	res, err := Run(in, expr)
	if err != nil {
		t.Fatalf("Run(%q): %v", expr, err)
	}
	return res
}

func TestParseEmptyAndSeparators(t *testing.T) {
	for _, src := range []string{"", "   ", "; ;", " ;\n; "} {
		prog, err := Parse(src)
		if err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
		if len(prog.Checks) != 0 {
			t.Fatalf("Parse(%q) checks = %d, want 0", src, len(prog.Checks))
		}
	}
	prog, err := Parse(`body[1].1 == "a"; head[1].2 != "b"; tail.1 =~ "^T";`)
	if err != nil {
		t.Fatal(err)
	}
	if len(prog.Checks) != 3 {
		t.Fatalf("checks = %d, want 3", len(prog.Checks))
	}
	if prog.Checks[1].Text != `head[1].2 != "b"` {
		t.Fatalf("check text = %q", prog.Checks[1].Text)
	}
}

func TestParseErrors(t *testing.T) {
	bad := []string{
		`body.1 == "a"`,
		`L.body[1].1 == "a"`,
		`body[1].1 = "a"`,
		`body[1].1 == abc`,
		`body[1].1 == "x`,
		`foo(body) == 1`,
		`body[0].1 == "a"`,
		`body[2-1].1 == "a"`,
		`body[1].1 == "a" && body[1].2 == "b"`,
		`int(body[1].1, 2) == 3`,
		`body[1]. == "a"`,
	}
	for _, src := range bad {
		if _, err := Parse(src); err == nil {
			t.Errorf("Parse(%q) succeeded, want syntax error", src)
		} else if _, ok := err.(*ParseError); !ok {
			t.Errorf("Parse(%q) error type %T, want *ParseError", src, err)
		}
	}
}

func TestRunRawValues(t *testing.T) {
	in := testInput(false, validBody())
	expr := `
  head[1].1 == "H";
  head[1].3 == "20141230";
  head[1].4 == "0000120";
  head[1].5 == "10050";
  head[1].6 == "231000";
  body[3].2 == "20260103";
  body[3].3 == "10050";
  body[3].4 == "CNY";
  body[3].5 == "00";
  body[3].6 == "00003";
  body[3].7 == "231000";
  body[3].交易金额 == "10050";
  body[3]["交易金额"] == "10050";
  tail[1].1 == "T";
  tail[1].2 == "3";
  int(tail[1].2) == count(body);
  trim(body[2].8) == "x";
  head.2 == "001";
  tail.1 == "T"
`
	res := runExpr(t, in, expr)
	if res.Failed != 0 {
		for _, cr := range res.Checks {
			if !cr.OK {
				t.Errorf("failed: %s\n  actual=%q expected=%q reason=%q", cr.Text, cr.Actual, cr.Expected, cr.Reason)
			}
		}
		t.Fatalf("failed = %d, want 0", res.Failed)
	}
}

func TestDisplayFormatsDoNotMatchRaw(t *testing.T) {
	in := testInput(false, validBody())
	cases := map[string]string{
		`body[3].2 == "2026-01-03"`: "date display",
		`body[3].3 == "100.50"`:     "dec display",
		`body[3].4 == "人民币"`:        "enum label",
		`body[3].5 == "成功"`:         "enum status label",
		`body[3].6 == "3"`:          "int display",
		`body[3].7 == "23:10:00"`:   "time display",
		`head[1].3 == "2014-12-30"`: "head date display",
		`head[1].4 == "120"`:        "head int display",
		`head[1].5 == "100.50"`:     "head dec display",
		`head[1].6 == "23:10:00"`:   "head time display",
	}
	for expr, what := range cases {
		res := runExpr(t, in, expr)
		if res.Failed != 1 {
			t.Errorf("%s: %s failed=%d, want 1", what, expr, res.Failed)
		}
	}
}

func TestExplicitFunctions(t *testing.T) {
	in := testInput(false, validBody())
	expr := `
  date(head[1].3) == "2014-12-30";
  int(head[1].4) == 120;
  dec(head[1].5) == "100.50";
  time(head[1].6) == "23:10:00";
  date(body[3].2) == "2026-01-03";
  int(body[3].6) == 3;
  dec(body[3].3) == "100.50";
  time(body[3].7) == "23:10:00";
  date(trim(body[3].2)) == "2026-01-03";
  dec(trim(body[3].3)) == "100.50";
  int(trim(body[3].6)) == 3
`
	res := runExpr(t, in, expr)
	if res.Failed != 0 {
		for _, cr := range res.Checks {
			if !cr.OK {
				t.Errorf("failed: %s\n  actual=%q expected=%q reason=%q", cr.Text, cr.Actual, cr.Expected, cr.Reason)
			}
		}
		t.Fatalf("failed = %d, want 0", res.Failed)
	}

	fails := []string{
		`date(body[3].3) == "2026-01-03"`,  // dec field, not date
		`date("20260103") == "2026-01-03"`, // no field declaration
		`int(body[3].1) == 1`,              // merchant id is not a number
		`dec(body[3].1) == "1"`,
		`time(head[1].3) == "00:00:00"`, // date field, not time
	}
	for _, expr := range fails {
		res := runExpr(t, in, expr)
		if res.Failed != 1 {
			t.Errorf("%s failed=%d, want 1", expr, res.Failed)
		}
	}
}

func TestStrictModeOnlyReferencedFields(t *testing.T) {
	badBody := [][]string{{"M1", "20141301", "10050", "99", "00", "abc", "231000", "ok"}}
	// Field 2 date invalid, field 4 enum unknown, field 6 int invalid.
	// Field 1 and 5 and 7 are valid.
	validFieldExprs := []string{
		`body[1].1 == "M1"`,
		`body[1].5 == "00"`,
		`body[1].7 == "231000"`,
		`head[1].3 == "20141230"`, // head is valid; body's bad fields are not referenced
		`count(body) == 1`,        // count does not validate fields
	}
	for _, expr := range validFieldExprs {
		if res := runExpr(t, testInput(false, badBody), expr); res.Failed != 0 {
			t.Errorf("non-strict %s failed: %#v", expr, res.Checks[0])
		}
		if res := runExpr(t, testInput(true, badBody), expr); res.Failed != 0 {
			t.Errorf("strict %s failed even though no invalid field is referenced: %#v", expr, res.Checks[0])
		}
	}

	// Raw equality passes in non-strict and fails type validation in strict.
	rawCases := []string{
		`body[1].2 == "20141301"`,
		`body[1].4 == "99"`,
		`body[1].6 == "abc"`,
	}
	for _, expr := range rawCases {
		if res := runExpr(t, testInput(false, badBody), expr); res.Failed != 0 {
			t.Errorf("non-strict %s failed: %#v", expr, res.Checks[0])
		}
		res := runExpr(t, testInput(true, badBody), expr)
		if res.Failed != 1 || !res.Checks[0].TypeError {
			t.Errorf("strict %s = %#v, want type failure", expr, res.Checks[0])
		}
	}

	// Whole record references every field, so strict sees the bad ones.
	res := runExpr(t, testInput(true, badBody), `body[1] == body[1]`)
	if res.Failed != 1 || !res.Checks[0].TypeError {
		t.Fatalf("strict whole-record = %#v, want type failure", res.Checks[0])
	}
}

func TestStrictValidValuesStillUseRawComparison(t *testing.T) {
	in := testInput(true, validBody())
	pass := []string{
		`body[3].2 == "20260103"`,
		`body[3].3 == "10050"`,
		`body[3].4 == "CNY"`,
		`body[3].5 == "00"`,
		`body[3].6 == "00003"`,
	}
	for _, expr := range pass {
		if res := runExpr(t, in, expr); res.Failed != 0 {
			t.Errorf("strict raw %s failed: %#v", expr, res.Checks[0])
		}
	}
	// Valid declared type, but the raw text is not normalized by strict mode.
	res := runExpr(t, in, `body[3].6 == "3"`)
	if res.Failed != 1 || res.Checks[0].TypeError {
		t.Fatalf("strict raw int display check = %#v, want value mismatch, not type error", res.Checks[0])
	}
	// Enum display label is not a valid expected value.
	res = runExpr(t, in, `body[3].4 == "人民币"`)
	if res.Failed != 1 || res.Checks[0].TypeError {
		t.Fatalf("enum label check = %#v, want value mismatch", res.Checks[0])
	}
}

func TestEnumStrictMembership(t *testing.T) {
	body := [][]string{{"M1", "20260101", "10050", "CNY", "99", "00001", "090000", "ok"}}
	// state field 5 has raw 99 not in map; currency field 4 is referenced and valid.
	if res := runExpr(t, testInput(false, body), `body[1].5 == "99"`); res.Failed != 0 {
		t.Fatalf("non-strict enum raw failed: %#v", res.Checks[0])
	}
	res := runExpr(t, testInput(true, body), `body[1].5 == "99"`)
	if res.Failed != 1 || !res.Checks[0].TypeError || !strings.Contains(res.Checks[0].Reason, "enum") {
		t.Fatalf("strict enum unknown = %#v", res.Checks[0])
	}
	// An enum with no map has no membership set to validate.
	in := testInput(true, body)
	in.Spec.Fields[4].Map = nil
	in.Res.Records[0].Fields[4].Error = ""
	if res := runExpr(t, in, `body[1].5 == "99"`); res.Failed != 0 {
		t.Fatalf("strict enum without map failed: %#v", res.Checks[0])
	}
}

func TestSelectorsCountsAndErrors(t *testing.T) {
	in := testInput(false, validBody())
	pass := []string{
		`count(body) == 3`,
		`count(head) == 1`,
		`count(head[1]) == 6`,
		`count(tail) == 1`,
		`count(body[2-3]) == 2`,
		`count(body[*]) == 3`,
		`count(body[*].2) == 3`,
		`body[last].1 == "M3"`,
		`body[2-3].5 == body[2-3].5`,
		`count(body[last]) == 8`,
		`body[1-3].4 == body[1-3].4`,
	}
	for _, expr := range pass {
		if res := runExpr(t, in, expr); res.Failed != 0 {
			t.Errorf("%s failed: %#v", expr, res.Checks[0])
		}
	}

	fails := map[string]string{
		`body[4].1 == "x"`:           "不存在",
		`body[1].9 == "x"`:           "第 9 个字段",
		`body[1].STATUS == "00"`:     "alias",
		`body[1].不存在 == "x"`:         "没有字段",
		`body[2-4].1 == "x"`:         "超出范围",
		`count(body) == 4`:           "值不匹配",
		`body[1-2].1 == body[2-3].1`: "不同",
	}
	for expr, want := range fails {
		res := runExpr(t, in, expr)
		if res.Failed != 1 {
			t.Errorf("%s failed=%d, want 1", expr, res.Failed)
			continue
		}
		cr := res.Checks[0]
		blob := cr.Reason + cr.Actual + cr.Expected
		if !strings.Contains(blob, want) {
			t.Errorf("%s result %#v does not mention %q", expr, cr, want)
		}
	}
}

func TestOperatorsAndRegex(t *testing.T) {
	in := testInput(false, validBody())
	pass := []string{
		`head[1].1 =~ "^H"`,
		`head[1].1 !~ "^X"`,
		`head[1].1 != "X"`,
		`body[3].2 =~ "^2026"`,
		`date(body[3].2) =~ "^2026-01"`,
		`count(body) != 4`,
	}
	for _, expr := range pass {
		if res := runExpr(t, in, expr); res.Failed != 0 {
			t.Errorf("%s failed: %#v", expr, res.Checks[0])
		}
	}
	fails := map[string]string{
		`head[1].1 == "X"`:        "值不匹配",
		`head[1].1 != "H"`:        "两侧相等",
		`head[1].1 =~ "^X"`:       "不匹配正则",
		`head[1].1 !~ "^H"`:       "不应匹配",
		`head[1].1 =~ "["`:        "正则表达式无效",
		`body[*].2 =~ "^2026"`:    "单个字符串",
		`int(head[1].4) == "120"`: "无法比较",
		`head[1].4 == 120`:        "无法比较",
		`body[1-2].1 == "M1"`:     "无法比较",
	}
	for expr, want := range fails {
		res := runExpr(t, in, expr)
		if res.Failed != 1 {
			t.Errorf("%s failed=%d, want 1", expr, res.Failed)
			continue
		}
		if blob := res.Checks[0].Reason + res.Checks[0].Actual + res.Checks[0].Expected; !strings.Contains(blob, want) {
			t.Errorf("%s result %#v does not mention %q", expr, res.Checks[0], want)
		}
	}
}

func TestRunSyntaxErrorIsNotCheckFailure(t *testing.T) {
	if _, err := Run(testInput(false, validBody()), `body[1].1 == "x"`+"\n"+";"); err != nil {
		t.Fatalf("valid trailing semicolon: %v", err)
	}
	if _, err := Run(testInput(false, validBody()), `body[1].1 = "x"`); err == nil {
		t.Fatal("syntax error should be returned, not treated as a failed check")
	} else if _, ok := err.(*ParseError); !ok {
		t.Fatalf("error = %T, want *ParseError", err)
	}
}
