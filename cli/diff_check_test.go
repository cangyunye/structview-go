package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func wantExitStatus(t *testing.T, err error, code int) {
	t.Helper()
	var st exitStatus
	if !errors.As(err, &st) {
		t.Fatalf("err = %v (%T), want exitStatus(%d)", err, err, code)
	}
	if int(st) != code {
		t.Fatalf("exitStatus = %d, want %d", int(st), code)
	}
}

const diffSpec = `name: C
encoding: utf-8
format: delimited
delimiter: "|"
fields:
  - {name: 商户号,   alias: MERCHANT_ID, type: str}
  - {name: 交易日期, alias: TXN_DATE,    type: date, fmt: "%Y%m%d"}
  - {name: 交易金额, alias: TXN_AMT,     type: dec, scale: 2}
  - {name: 币种,     alias: CURRENCY,    type: enum, map: {CNY: 人民币, USD: 美元}}
  - {name: 状态,     alias: STATUS,      type: enum, map: {"00": 成功, "01": 待清算}}
  - {name: 卡号,     alias: CARD_NO,     type: int}
  - {name: 交易时间, alias: TXN_TIME,    type: time, fmt: "%H%M%S"}
  - {name: 备注,     alias: REMARK,      type: str}
`

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupDiffFixture(t *testing.T, left, right string) (specPath, leftPath, rightPath string) {
	t.Helper()
	dir := t.TempDir()
	specPath = filepath.Join(dir, "c.yaml")
	leftPath = filepath.Join(dir, "left.csv")
	rightPath = filepath.Join(dir, "right.csv")
	writeTestFile(t, specPath, []byte(diffSpec))
	writeTestFile(t, leftPath, []byte(left))
	writeTestFile(t, rightPath, []byte(right))
	return
}

func diffFixtureData() (string, string) {
	left := "M1|20260101|10050|CNY|00|00001|090000|ok\r\n" +
		"M2|20260102|20000|USD|01|00002|091500|right\r\n" +
		"M3|20260103|10050|CNY|00|00003|231000|ok\r\n"
	right := "M1|20260101|10050|CNY|00|00001|090000|ok\n" +
		"M2|20260102|20000|USD|01|00002|091500|changed\n" +
		"M3|20260103|10050|CNY|00|00003|231000|ok\n" +
		"M4|20260104|30000|CNY|00|00004|100000|extra\n"
	return left, right
}

func TestDiffOnlyViewAndStatus(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	left, right := diffFixtureData()
	spec, lp, rp := setupDiffFixture(t, left, right)
	out, err := capture(t, "diff", lp, rp, "-p", spec, "-t", "diff", "--no-color")
	wantExitStatus(t, err, 1)
	for _, want := range []string{
		"L  left.csv", "R  right.csv",
		"文件级", "行尾", "DOS(CRLF) → Unix(LF)",
		"体 #2", "备注 · REMARK", "right → changed",
		"体 #4", "仅右侧存在",
		"差异：3 处（文件级 1，头部 0，体 2，尾部 0）",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("diff output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "商户号") {
		t.Errorf("diff-only output should not print unchanged fields:\n%s", out)
	}
}

func TestDiffIdenticalAndExitZero(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	left, _ := diffFixtureData()
	spec, lp, rp := setupDiffFixture(t, left, left)
	out, err := capture(t, "diff", lp, rp, "-p", spec, "--no-color")
	if err != nil {
		t.Fatalf("identical diff: %v", err)
	}
	if !strings.Contains(out, "✓ 无差异") {
		t.Fatalf("missing equal marker:\n%s", out)
	}
}

func TestDiffDetailViewAndEnvPrecedence(t *testing.T) {
	t.Setenv("COLUMNS", "240")
	left, right := diffFixtureData()
	spec, lp, rp := setupDiffFixture(t, left, right)

	t.Setenv("SV_DIFF_VIEW", "detail")
	out, err := capture(t, "diff", lp, rp, "-p", spec, "--no-color")
	wantExitStatus(t, err, 1)
	for _, want := range []string{
		"解析值", "差异", "记录 4/4", "仅右侧存在", "changed", "原始值",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("detail output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "记录 3/4") || !strings.Contains(out, "记录 1/4") {
		t.Errorf("detail must show unchanged records too:\n%s", out)
	}

	// Flag wins over SV_DIFF_VIEW.
	out, err = capture(t, "diff", lp, rp, "-p", spec, "-t", "diff", "--no-color")
	wantExitStatus(t, err, 1)
	if strings.Contains(out, "解析值") {
		t.Errorf("-t diff lost to SV_DIFF_VIEW:\n%s", out)
	}
}

func TestDiffJSONView(t *testing.T) {
	t.Setenv("SV_IOENCODING", "utf-8")
	left, right := diffFixtureData()
	spec, lp, rp := setupDiffFixture(t, left, right)
	out, err := capture(t, "diff", lp, rp, "-p", spec, "-t", "json")
	wantExitStatus(t, err, 1)
	var doc struct {
		Left            struct{ File string } `json:"left"`
		Right           struct{ File string } `json:"right"`
		FileDifferences []struct {
			Field string `json:"field"`
			Left  string `json:"left"`
			Right string `json:"right"`
		} `json:"file_differences"`
		Body struct {
			HasDifferences bool `json:"has_differences"`
			Records        []struct {
				Index       int    `json:"index"`
				Status      string `json:"status"`
				Differences []struct {
					Index int     `json:"index"`
					Name  string  `json:"name"`
					Left  *string `json:"left"`
					Right *string `json:"right"`
				} `json:"field_differences"`
			} `json:"records"`
		} `json:"body"`
		Summary struct {
			Different bool `json:"different"`
			File      int  `json:"file"`
			Body      int  `json:"body"`
			Total     int  `json:"total"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("diff -t json is not JSON: %v\n%s", err, out)
	}
	if doc.Left.File != "left.csv" || doc.Right.File != "right.csv" {
		t.Errorf("files = %q / %q", doc.Left.File, doc.Right.File)
	}
	if len(doc.FileDifferences) != 1 || doc.FileDifferences[0].Field != "line_ending" || doc.FileDifferences[0].Left != "dos" || doc.FileDifferences[0].Right != "unix" {
		t.Errorf("file differences = %#v", doc.FileDifferences)
	}
	if !doc.Body.HasDifferences || !doc.Summary.Different || doc.Summary.File != 1 || doc.Summary.Body != 2 || doc.Summary.Total != 3 {
		t.Errorf("summary = %#v", doc.Summary)
	}
	if len(doc.Body.Records) != 4 || doc.Body.Records[1].Status != "changed" || doc.Body.Records[3].Status != "right_only" {
		t.Errorf("body records = %#v", doc.Body.Records)
	}
	d := doc.Body.Records[1].Differences
	if len(d) != 1 || d[0].Index != 8 || d[0].Name != "备注" || d[0].Left == nil || *d[0].Left != "right" || d[0].Right == nil || *d[0].Right != "changed" {
		t.Errorf("record 2 differences = %#v", d)
	}
}

func TestDiffUsageAndReadErrorsAreUsageErrors(t *testing.T) {
	left, right := diffFixtureData()
	spec, lp, rp := setupDiffFixture(t, left, right)
	_, err := capture(t, "diff", lp, "-p", spec)
	if !errors.Is(err, errFlag) {
		t.Fatalf("one file err = %v, want usage error", err)
	}
	missing := filepath.Join(t.TempDir(), "missing.csv")
	_, err = capture(t, "diff", missing, rp, "-p", spec)
	if !errors.Is(err, errFlag) {
		t.Fatalf("missing file err = %v, want exit-2 error", err)
	}
	_, err = capture(t, "check", missing, `body[1].1 == "x"`, "-p", spec)
	if !errors.Is(err, errFlag) {
		t.Fatalf("check missing file err = %v, want exit-2 error", err)
	}
}

func TestDiffInvalidView(t *testing.T) {
	t.Setenv("SV_DIFF_VIEW", "bogus")
	left, right := diffFixtureData()
	spec, lp, rp := setupDiffFixture(t, left, right)
	_, err := capture(t, "diff", lp, rp, "-p", spec)
	if !errors.Is(err, errFlag) || !strings.Contains(err.Error(), "SV_DIFF_VIEW") {
		t.Fatalf("invalid SV_DIFF_VIEW err = %v", err)
	}
	t.Setenv("SV_DIFF_VIEW", "detail")
	_, err = capture(t, "diff", lp, rp, "-p", spec, "-t", "bogus")
	if !errors.Is(err, errFlag) || !strings.Contains(err.Error(), "--view") {
		t.Fatalf("invalid -t err = %v", err)
	}
}

func TestDiffSharedProtocolRules(t *testing.T) {
	// No matching spec: both sides use generic fallback, with a warning.
	dir := t.TempDir()
	t.Chdir(dir)
	lp, rp := filepath.Join(dir, "x.dat"), filepath.Join(dir, "y.dat")
	writeTestFile(t, lp, []byte("a|b\n"))
	writeTestFile(t, rp, []byte("a|c\n"))
	out, err := capture(t, "diff", lp, rp, "-t", "diff", "--no-color")
	wantExitStatus(t, err, 1)
	if !strings.Contains(out, "兜底解析") || !strings.Contains(out, "b → c") {
		t.Errorf("generic fallback diff:\n%s", out)
	}

	// Two files auto-match different specs: refuse instead of guessing.
	specDir := filepath.Join(dir, "specs")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(specDir, "a.yaml"), []byte("name: A\nmatch: [\"A.*.csv\"]\nformat: delimited\ndelimiter: \"|\"\nfields: [{name: a, type: str}, {name: b, type: str}]\n"))
	writeTestFile(t, filepath.Join(specDir, "b.yaml"), []byte("name: B\nmatch: [\"B.*.csv\"]\nformat: delimited\ndelimiter: \"|\"\nfields: [{name: a, type: str}, {name: b, type: str}]\n"))
	ap, bp, other := filepath.Join(dir, "A.1.csv"), filepath.Join(dir, "B.1.csv"), filepath.Join(dir, "other.csv")
	writeTestFile(t, ap, []byte("x|y\n"))
	writeTestFile(t, bp, []byte("x|y\n"))
	writeTestFile(t, other, []byte("x|y\n"))
	_, err = capture(t, "diff", ap, bp, "-t", "diff", "--no-color")
	if err == nil || !strings.Contains(err.Error(), "两侧自动识别协议不同") {
		t.Fatalf("auto protocol conflict err = %v", err)
	}

	// One side auto-matches a spec, the other is generic: the matched spec is
	// shared and both files parse with it.
	out, err = capture(t, "diff", ap, other, "-t", "diff", "--no-color")
	if err != nil {
		t.Fatalf("shared single matched spec: %v\n%s", err, out)
	}
	if !strings.Contains(out, "无差异") {
		t.Errorf("one matched spec should parse both under A:\n%s", out)
	}
}

func setupCheckFixture(t *testing.T, body string) (specPath, dataPath string) {
	t.Helper()
	dir := t.TempDir()
	specPath = filepath.Join(dir, "c.yaml")
	dataPath = filepath.Join(dir, "boss.03")
	writeTestFile(t, specPath, []byte(diffSpec))
	writeTestFile(t, dataPath, []byte(body))
	return
}

func validCheckBody() string {
	return "M1|20260101|10050|CNY|00|00001|090000|ok\n" +
		"M2|20260102|20000|USD|01|00002|091500|x\n" +
		"M3|20260103|10050|CNY|00|00003|231000|ok\n"
}

func TestCheckPassAndEmptyExpression(t *testing.T) {
	t.Setenv("COLUMNS", "220")
	spec, data := setupCheckFixture(t, validCheckBody())
	expr := `
  head == head;
  body[3].交易日期 == "20260103";
  body[3].交易金额 == "10050";
  body[3].币种 == "CNY";
  body[3].状态 == "00";
  body[3].卡号 == "00003";
  body[3].交易时间 == "231000";
  date(body[1].交易日期) == "2026-01-01";
  int(body[3].卡号) == 3;
  dec(body[3].交易金额) == "100.50";
  time(body[3].交易时间) == "23:10:00";
  int("3") == count(body)
`
	out, err := capture(t, "check", data, expr, "-p", spec, "--no-color")
	if err != nil {
		t.Fatalf("check pass: %v\n%s", err, out)
	}
	for _, want := range []string{
		"检查模式：非严格", "── 预期检查", "✓", "实际: 20260103", "结果：通过", "全部通过",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("check output missing %q:\n%s", want, out)
		}
	}

	out, err = capture(t, "check", data, "", "-p", spec, "--no-color")
	if err != nil {
		t.Fatalf("empty expression: %v\n%s", err, out)
	}
	if !strings.Contains(out, "结果：通过（空表达式）") || !strings.Contains(out, "没有检查项") {
		t.Errorf("empty expression output:\n%s", out)
	}
}

func TestCheckExpressionRequiredAndSyntaxError(t *testing.T) {
	spec, data := setupCheckFixture(t, validCheckBody())
	_, err := capture(t, "check", data, "-p", spec)
	if !errors.Is(err, errFlag) {
		t.Fatalf("missing expression err = %v, want usage error", err)
	}
	_, err = capture(t, "check", data, `body[1].1 = "M1"`, "-p", spec)
	if !errors.Is(err, errFlag) || !strings.Contains(err.Error(), "表达式第") {
		t.Fatalf("syntax error err = %v, want usage error with position", err)
	}
	// Alias is not a selector: this is a failed check (exit 1), not syntax.
	_, err = capture(t, "check", data, `body[1].STATUS == "00"`, "-p", spec)
	wantExitStatus(t, err, 1)
}

func TestCheckFailureOutput(t *testing.T) {
	t.Setenv("COLUMNS", "220")
	spec, data := setupCheckFixture(t, validCheckBody())
	expr := `
  body[3].交易金额 == "100.50";
  body[3].状态 == "成功";
  body[1].交易日期 == "2026-01-01";
  body[4].1 == "M4"
`
	out, err := capture(t, "check", data, expr, "-p", spec, "--no-color")
	wantExitStatus(t, err, 1)
	for _, want := range []string{"✗ body[3].交易金额", "实际: 10050", `预期: "100.50"`, "原因: 值不匹配", "不存在", "结果：失败", "共 4 项", "4 项未通过"} {
		if !strings.Contains(out, want) {
			t.Errorf("failure output missing %q:\n%s", want, out)
		}
	}
}

func TestCheckStrictFlagAndEnv(t *testing.T) {
	t.Setenv("COLUMNS", "220")
	// Field 6 (卡号) is declared int but contains abc.
	body := "M1|20260101|10050|CNY|00|abc|090000|ok\n"
	spec, data := setupCheckFixture(t, body)
	expr := `body[1].卡号 == "abc"`

	// Default: non-strict, raw match passes.
	out, err := capture(t, "check", data, expr, "-p", spec, "--no-color")
	if err != nil {
		t.Fatalf("non-strict: %v\n%s", err, out)
	}
	if !strings.Contains(out, "检查模式：非严格") {
		t.Errorf("missing non-strict mode line:\n%s", out)
	}

	// Flag enables strict type validation.
	out, err = capture(t, "check", "--strict", data, expr, "-p", spec, "--no-color")
	wantExitStatus(t, err, 1)
	if !strings.Contains(out, "检查模式：严格") || !strings.Contains(out, "类型校验失败") {
		t.Errorf("strict flag output:\n%s", out)
	}

	// Env enables strict, flag --strict=false overrides it.
	t.Setenv("SV_CHECK_STRICT", "1")
	_, err = capture(t, "check", data, expr, "-p", spec, "--no-color")
	wantExitStatus(t, err, 1)
	out, err = capture(t, "check", "--strict=false", data, expr, "-p", spec, "--no-color")
	if err != nil {
		t.Fatalf("--strict=false did not override env: %v\n%s", err, out)
	}
	if !strings.Contains(out, "检查模式：非严格") {
		t.Errorf("--strict=false output:\n%s", out)
	}

	// Invalid env value is a usage error unless the flag overrides it.
	t.Setenv("SV_CHECK_STRICT", "maybe")
	_, err = capture(t, "check", data, expr, "-p", spec)
	if !errors.Is(err, errFlag) || !strings.Contains(err.Error(), "SV_CHECK_STRICT") {
		t.Fatalf("invalid env err = %v", err)
	}
	out, err = capture(t, "check", "--strict=false", data, expr, "-p", spec, "--no-color")
	if err != nil {
		t.Fatalf("flag should override invalid env: %v\n%s", err, out)
	}
}

func TestCheckStrictDoesNotValidateUnreferencedFields(t *testing.T) {
	t.Setenv("COLUMNS", "220")
	// Date field 2 invalid, field 1 valid.
	body := "M1|20141301|10050|CNY|00|00001|090000|ok\n"
	spec, data := setupCheckFixture(t, body)
	out, err := capture(t, "check", "--strict", data, `body[1].商户号 == "M1"`, "-p", spec, "--no-color")
	if err != nil {
		t.Fatalf("strict unrelated field failed: %v\n%s", err, out)
	}
	_, err = capture(t, "check", "--strict", data, `body[1].交易日期 == "20141301"`, "-p", spec, "--no-color")
	wantExitStatus(t, err, 1)
}

func TestCheckEnumStrictOutput(t *testing.T) {
	t.Setenv("COLUMNS", "220")
	body := "M1|20260101|10050|CNY|99|00001|090000|ok\n"
	spec, data := setupCheckFixture(t, body)
	out, err := capture(t, "check", data, `body[1].状态 == "99"`, "-p", spec, "--no-color")
	if err != nil {
		t.Fatalf("non-strict enum: %v\n%s", err, out)
	}
	out, err = capture(t, "check", "--strict", data, `body[1].状态 == "99"`, "-p", spec, "--no-color")
	wantExitStatus(t, err, 1)
	if !strings.Contains(out, "enum") || !strings.Contains(out, "不在枚举集合中") {
		t.Errorf("strict enum output:\n%s", out)
	}
	// Display label is never a valid expected value, strict or not.
	_, err = capture(t, "check", "--strict", data, `body[1].状态 == "成功"`, "-p", spec, "--no-color")
	wantExitStatus(t, err, 1)
}
