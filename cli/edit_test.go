package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cangyunye/structview-go/edit"
	"github.com/cangyunye/structview-go/open"
	"github.com/cangyunye/structview-go/render"
)

const t2Header = "H|0001|142.00\r\n"
const t2Trailer = "T|8|121.50|A1B2C3D4\r\n"

var t2Body = []string{
	"M00012345|20261001|10050|CNY|00",
	"M00067890|20261002|3150|CNY|01",
	"M00011111|20261003|1000|USD|02",
	"M00022222|20261004|2200|CNY|01",
	"M00033333|20261005|3300|CNY|02",
	"M00044444|20261006|4400|USD|00",
	"M00055555|20261007|5500|USD|01",
	"M00066666|20261008|6600|CNY|02",
}

// t2File is the fixture as it sits on disk: CRLF, eight body records between
// a header and a trailer, amounts written as implied decimals in the body and
// with a decimal point in the header and trailer.
func t2File(replace map[int]string) string {
	var b strings.Builder
	b.WriteString(t2Header)
	for i, line := range t2Body {
		if r, ok := replace[i]; ok {
			line = r
		}
		b.WriteString(line + "\r\n")
	}
	b.WriteString(t2Trailer)
	return b.String()
}

// setupEditFixture writes a delimited file with its spec and head/tail
// sidecars.
func setupEditFixture(t *testing.T) (specPath, dataPath string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"t2.yaml": `name: T2 清算文件
format: delimited
delimiter: "|"
fields:
  - {name: 商户号,   alias: MERCHANT_ID, type: str}
  - {name: 交易日期, alias: TXN_DATE,    type: date, fmt: "%Y%m%d"}
  - {name: 交易金额, alias: TXN_AMT,     type: dec,  scale: 2}
  - {name: 币种,     alias: CURRENCY,    type: enum, map: {CNY: 人民币, USD: 美元}}
  - {name: 状态,     alias: STATUS,      type: enum, map: {"00": 成功, "01": 待清算, "02": 失败}}
`,
		"t2.head.yaml": `name: 清算头
fields:
  - {name: 文件标识, alias: FILE_ID,       type: str}
  - {name: 总笔数,   alias: TOTAL_COUNT,  type: int}
  - {name: 总金额,   alias: TOTAL_AMOUNT, type: dec, scale: 2}
`,
		"t2.tail.yaml": `name: 清算尾
fields:
  - {name: 文件尾标识, alias: FILE_END,    type: str}
  - {name: 总笔数,     alias: TOTAL_COUNT, type: int}
  - {name: 总金额,     alias: TOTAL_AMT,   type: dec, scale: 2}
  - {name: 校验码,     alias: CHECK_CODE,  type: str}
`,
		"T2.333.2026.csv": t2File(nil),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "t2.yaml"), filepath.Join(dir, "T2.333.2026.csv")
}

// captureAll runs the CLI with the given stdin and returns stdout, stderr,
// and the error Main would turn into an exit code.
func captureAll(t *testing.T, stdin io.Reader, args ...string) (string, string, error) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr, oldStdin := os.Stdout, os.Stderr, editStdin
	os.Stdout, os.Stderr, editStdin = outW, errW, stdin
	defer func() { os.Stdout, os.Stderr, editStdin = oldOut, oldErr, oldStdin }()

	type result struct {
		text string
		err  error
	}
	read := func(r *os.File) <-chan result {
		ch := make(chan result, 1)
		go func() {
			data, err := io.ReadAll(r)
			ch <- result{string(data), err}
		}()
		return ch
	}
	outCh, errCh := read(outR), read(errR)

	root := newRoot()
	root.SetArgs(args)
	runErr := root.Execute()
	outW.Close()
	errW.Close()
	stdout, stderr := <-outCh, <-errCh
	if stdout.err != nil || stderr.err != nil {
		t.Fatal(stdout.err, stderr.err)
	}
	return stdout.text, stderr.text, runErr
}

func wantUsage(t *testing.T, err error, msg string) {
	t.Helper()
	if !errors.Is(err, errFlag) {
		t.Fatalf("err = %v, want a usage error", err)
	}
	if msg != "" && !strings.Contains(err.Error(), msg) {
		t.Errorf("usage error %q does not mention %q", err, msg)
	}
}

func wantData(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("got nil, want a data error")
	}
	if errors.Is(err, errFlag) {
		t.Fatalf("err = %v, want a data error rather than a usage error", err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEditSingleRecordWritesInPlace(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color", `#2.交易金额 = 100.00`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"✓ 已修改 " + dataPath,
		"记录 #2（行3）交易金额：31.50 → 100.00  [原始 3150 → 10000]",
		"仅改写 1 行，其余 9 行保持原样",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("--no-color still emitted ANSI:\n%q", out)
	}
	want := t2File(map[int]string{1: "M00067890|20261002|10000|CNY|01"})
	if got := mustRead(t, dataPath); got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
}

func TestEditDryRunAndNoOpLeaveTheFileAlone(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	before := mustRead(t, dataPath)
	out, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color",
		"--dry-run", "#0.总笔数 = 8", `#-1.总金额 = 999.99`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"预演（未写入） " + dataPath,
		"文件头（行1）总笔数：1 → 8",
		"文件尾（行10）总金额：121.50 → 999.99",
		"行1 旧: H|0001|142.00",
		"行1 新: H|8|142.00",
		"行10 新: T|8|999.99|A1B2C3D4",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if got := mustRead(t, dataPath); got != before {
		t.Fatalf("dry-run modified file: %q", got)
	}

	out, _, err = captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color", `#-1.总金额 = 121.50`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "· 目标字段已是相同值，文件未改动") ||
		!strings.Contains(out, "文件尾（行10）总金额：已是 121.50，未改动") {
		t.Fatalf("unexpected no-op output:\n%s", out)
	}
	if got := mustRead(t, dataPath); got != before {
		t.Fatalf("no-op modified file: %q", got)
	}
}

func TestEditBatchAggregatesAndVerboseLists(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color",
		"--dry-run", `#*.状态 = "00"`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"#*.状态 → 00（成功）：修改 6 条（旧值 01×3、02×3）",
		"样例：#2（行3）、#3（行4）、#4（行5）...",
		"其中 2 条已是 00（成功），未改动",
		"改写 6 行，其余 4 行保持原样",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "记录 #2（行3）状态") {
		t.Errorf("a batch of six was listed record by record:\n%s", out)
	}
	if n := strings.Count(out, "  行"); n > 42 { // 20 lines × 2 + a little slack
		t.Errorf("dry-run printed %d line previews, want them capped", n)
	}

	out, _, err = captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color",
		"--dry-run", "--verbose", `#*.状态 = "00"`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"记录 #2（行3）状态：待清算 → 成功", "记录 #8（行9）状态：失败 → 成功",
		"记录 #1（行2）状态：已是 00（成功），未改动"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in verbose output:\n%s", want, out)
		}
	}
}

func TestEditRangeListAndColumnSelectors(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	_, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color",
		`#2-3.状态 = 成功`, `#5[1] = M99999999`, `#1.交易日期=2026-12-31; #4.币种=美元`)
	if err != nil {
		t.Fatal(err)
	}
	want := t2File(map[int]string{
		0: "M00012345|20261231|10050|CNY|00",
		1: "M00067890|20261002|3150|CNY|00",
		2: "M00011111|20261003|1000|USD|00",
		3: "M00022222|20261004|2200|USD|01",
		4: "M99999999|20261005|3300|CNY|02",
	})
	if got := mustRead(t, dataPath); got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
}

func TestEditCellThatNeedsQuotes(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color",
		`#1.商户号 = "M|1 ""x"""`, `#2.商户号=`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `[写入 "M|1 ""x"""]`) {
		t.Errorf("missing the quoted token in:\n%s", out)
	}
	if got := mustRead(t, dataPath); !strings.Contains(got, "\"M|1 \"\"x\"\"\"|20261001|10050|CNY|00\r\n") ||
		!strings.Contains(got, "|20261002|3150|CNY|01\r\n") {
		t.Errorf("file = %q", got)
	}
}

func TestEditOutWritesACopy(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	copyPath := filepath.Join(t.TempDir(), "out.csv")
	out, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color",
		"-o", copyPath, `#*.状态 = "00"`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "✓ 已写入副本 "+copyPath) {
		t.Errorf("unexpected output:\n%s", out)
	}
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("original changed: %q", got)
	}
	// A copy is written even when nothing changes, so scripts can rely on it.
	want := t2File(map[int]string{
		1: "M00067890|20261002|3150|CNY|00",
		2: "M00011111|20261003|1000|USD|00",
		3: "M00022222|20261004|2200|CNY|00",
		4: "M00033333|20261005|3300|CNY|00",
		6: "M00055555|20261007|5500|USD|00",
		7: "M00066666|20261008|6600|CNY|00",
	})
	if got := mustRead(t, copyPath); got != want {
		t.Fatalf("copy = %q, want %q", got, want)
	}
	empty := filepath.Join(t.TempDir(), "same.csv")
	if _, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color",
		"-o", empty, `#1.状态 = "00"`); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, empty); got != t2File(nil) {
		t.Fatalf("unchanged copy = %q", got)
	}
}

func TestEditStdoutKeepsStdoutToTheContent(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, stderr, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color",
		"--stdout", `#1.状态 = 失败`)
	if err != nil {
		t.Fatal(err)
	}
	if want := t2File(map[int]string{0: "M00012345|20261001|10050|CNY|02"}); out != want {
		t.Fatalf("stdout = %q, want the edited file %q", out, want)
	}
	if !strings.Contains(stderr, "✓ 已输出到 stdout") || !strings.Contains(stderr, "记录 #1（行2）状态") {
		t.Errorf("summary did not go to stderr:\n%s", stderr)
	}
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("--stdout modified the original: %q", got)
	}
}

func TestEditJSON(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--json",
		"--dry-run", `#2-3.状态 = "00"`, `#0.总笔数 = 8`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "\x1b[") || !strings.HasPrefix(out, "{") {
		t.Fatalf("not plain JSON:\n%s", out)
	}
	var summary struct {
		File         string `json:"file"`
		Out          string `json:"out"`
		Mode         string `json:"mode"`
		Written      bool   `json:"written"`
		Changed      bool   `json:"changed"`
		Encoding     string `json:"encoding"`
		LineEnding   string `json:"line_ending"`
		TotalLines   int    `json:"total_lines"`
		ChangedLines int    `json:"changed_lines"`
		Changes      []struct {
			Part    string `json:"part"`
			Record  int    `json:"record"`
			Line    int    `json:"line"`
			FieldNo int    `json:"field_no"`
			Field   string `json:"field"`
			Alias   string `json:"alias"`
			OldRaw  string `json:"old_raw"`
			NewRaw  string `json:"new_raw"`
			Old     string `json:"old"`
			New     string `json:"new"`
		} `json:"changes"`
		NoOps []json.RawMessage `json:"noop"`
	}
	if err := json.Unmarshal([]byte(out), &summary); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if summary.File != dataPath || summary.Mode != "dry-run" || summary.Written || !summary.Changed ||
		summary.Encoding != "utf-8" || summary.LineEnding != "dos" || summary.TotalLines != 10 ||
		summary.ChangedLines != 3 || len(summary.Changes) != 3 || len(summary.NoOps) != 0 {
		t.Errorf("summary = %+v", summary)
	}
	// Changes follow the order of the expressions: two body records, then the header.
	first := summary.Changes[0]
	if first.Part != "body" || first.Record != 2 || first.Line != 3 || first.FieldNo != 5 ||
		first.Field != "状态" || first.Alias != "STATUS" || first.OldRaw != "01" || first.NewRaw != "00" ||
		first.Old != "待清算" || first.New != "成功" {
		t.Errorf("first change = %+v", first)
	}
	if header := summary.Changes[2]; header.Part != "header" || header.Record != 0 || header.Line != 1 ||
		header.Field != "总笔数" || header.OldRaw != "0001" || header.NewRaw != "8" {
		t.Errorf("header change = %+v", header)
	}

	// A written edit reports written=true and the new value in both forms.
	out, _, err = captureAll(t, nil, "edit", dataPath, "-p", specPath, "--json", `#2.交易金额 = 100.00`)
	if err != nil {
		t.Fatal(err)
	}
	var written struct {
		Written bool   `json:"written"`
		Mode    string `json:"mode"`
		Changes []struct {
			Old string `json:"old"`
			New string `json:"new"`
		} `json:"changes"`
	}
	if err := json.Unmarshal([]byte(out), &written); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if !written.Written || written.Mode != "write" || len(written.Changes) != 1 ||
		written.Changes[0].Old != "31.50" || written.Changes[0].New != "100.00" {
		t.Errorf("summary = %+v\n%s", written, out)
	}
}

func TestEditJSONReportsFailures(t *testing.T) {
	specPath, dataPath := setupEditFixture(t)
	data := t2File(nil)
	data = strings.Replace(data, t2Body[1]+"\r\n", "M00067890|20261002|3150\r\n", 1)
	if err := os.WriteFile(dataPath, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--json", `#*.状态 = "00"`)
	wantData(t, err)
	var failure struct {
		Error    string `json:"error"`
		Failures []struct {
			Part    string `json:"part"`
			Record  int    `json:"record"`
			Line    int    `json:"line"`
			Field   string `json:"field"`
			Message string `json:"message"`
		} `json:"failures"`
	}
	if err := json.Unmarshal([]byte(out), &failure); err != nil {
		t.Fatalf("stdout is not JSON: %q", out)
	}
	if !strings.Contains(failure.Error, "整次未修改") || len(failure.Failures) != 1 ||
		failure.Failures[0].Record != 2 || failure.Failures[0].Field != "状态" {
		t.Errorf("failure = %+v\n%s", failure, out)
	}
	if got := mustRead(t, dataPath); got != data {
		t.Fatalf("a failed batch modified file: %q", got)
	}
}

func TestEditUsageErrors(t *testing.T) {
	specPath, dataPath := setupEditFixture(t)
	cases := []struct {
		args []string
		want string
	}{
		{nil, "需要一个文件路径"},
		{[]string{"-"}, "stdin"},
		{[]string{dataPath, "-p", specPath, "'3.金额=1'"}, ""},
		{[]string{dataPath, "-p", specPath, "3.金额=1"}, "应以 # 开头"},
		{[]string{dataPath, "-p", specPath, "#x.状态=1"}, "缺少记录序号"},
		{[]string{dataPath, "-p", specPath, "#1,状态=1"}, "无效的记录选择器"},
		{[]string{dataPath, "-p", specPath, "#5-1.状态=1"}, "区间终点"},
		{[]string{dataPath, "-p", specPath, "#0,1.状态=1"}, "不能与其他记录混选"},
		{[]string{dataPath, "-p", specPath, "#2.状态"}, "缺少 ="},
		{[]string{dataPath, "-p", specPath, "#2[状态]=1"}, "列序号"},
		{[]string{dataPath, "-p", specPath, `#2.备注="a`}, "引号未闭合"},
		{[]string{dataPath, "--dry-run", "-o", "x", "#1.状态=1"}, "不能与 -o 同时使用"},
		{[]string{dataPath, "--dry-run", "--stdout", "#1.状态=1"}, "不能与 --stdout 同时使用"},
		{[]string{dataPath, "-o", "x", "--stdout", "#1.状态=1"}, "只能选一个"},
		{[]string{dataPath, "-f", "xml", "#1.状态=1"}, "无效的 --format"},
		{[]string{dataPath, "--bogus", "#1.状态=1"}, "unknown flag"},
	}
	for _, c := range cases {
		args := append([]string{"edit"}, c.args...)
		_, _, err := captureAll(t, nil, args...)
		wantUsage(t, err, c.want)
	}
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("a usage error modified file: %q", got)
	}
}

func TestEditDataErrors(t *testing.T) {
	specPath, dataPath := setupEditFixture(t)
	for _, expr := range []string{
		`#9.状态=1`,   // out of range
		`#1-9.状态=1`, // range end out of range
		`#1.不存在=1`,  // unknown field
		`#1[9]=1`,   // column out of range
		`#1.交易金额=abc`,
		`#1.交易金额=1; #1.交易金额=2`, // duplicate record + field
		`#1-2.状态=1; #2.状态=2`,   // overlapping selectors
	} {
		_, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color", expr)
		wantData(t, err)
	}
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("a failed edit modified file: %q", got)
	}

	_, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color", "#0.总笔数=9", "#9.状态=1")
	wantData(t, err)
	if !strings.Contains(err.Error(), "#9.状态=1: 记录 #9 不存在") {
		t.Errorf("the offending expression is not named: %v", err)
	}

	_, _, err = captureAll(t, nil, "edit", filepath.Join(t.TempDir(), "nope.csv"), "#1.状态=1")
	wantData(t, err)
	if !strings.Contains(err.Error(), "文件不存在") {
		t.Errorf("missing file: %v", err)
	}
}

func TestEditHeaderNeedsSidecar(t *testing.T) {
	specPath, dataPath := setupReadFixture(t)
	for expr, want := range map[string]string{"#0.商户号=1": "文件头不可用", "#-1.商户号=1": "文件尾不可用"} {
		_, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color", expr)
		wantData(t, err)
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want it to mention %q", expr, err, want)
		}
	}
}

func TestEditRefusesReadOnlyFile(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	if os.Geteuid() == 0 {
		t.Skip("root ignores the read-only permission bit")
	}
	specPath, dataPath := setupEditFixture(t)
	if err := os.Chmod(dataPath, 0o444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dataPath, 0o644)
	_, _, err := captureAll(t, nil, "edit", dataPath, "-p", specPath, "--no-color", `#1.状态 = 失败`)
	wantData(t, err)
	if !strings.Contains(err.Error(), "只读") {
		t.Errorf("unexpected error for a read-only file: %v", err)
	}
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("read-only file was changed: %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(dataPath))
	if len(entries) != 4 {
		t.Errorf("temp file left behind: %v", entries)
	}
}

func TestMainExitCodes(t *testing.T) {
	specPath, dataPath := setupEditFixture(t)
	oldArgs, oldOut, oldErr := os.Args, os.Stdout, os.Stderr
	t.Cleanup(func() { os.Args, os.Stdout, os.Stderr = oldArgs, oldOut, oldErr })
	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{"sv", "edit", dataPath, "-p", specPath, "--no-color", `#1.状态 = 失败`}, 0},
		{[]string{"sv", "edit", dataPath, "-p", specPath, `#9.状态 = 失败`}, 1},
		{[]string{"sv", "edit", dataPath, "-p", specPath, `#x.状态 = 失败`}, 2},
		{[]string{"sv", "edit"}, 2},
	} {
		devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		os.Args, os.Stdout, os.Stderr = c.args, devNull, devNull
		code := Main()
		devNull.Close()
		if code != c.code {
			t.Errorf("%v: exit code = %d, want %d", c.args[1:], code, c.code)
		}
	}
	if got := mustRead(t, dataPath); got != t2File(map[int]string{0: "M00012345|20261001|10050|CNY|02"}) {
		t.Errorf("file = %q", got)
	}
}

// --- interactive mode ---

// scriptInteractive makes the CLI believe stdin is a terminal and feeds it
// the typed lines, one per entry.
func scriptInteractive(t *testing.T, lines ...string) io.Reader {
	t.Helper()
	old := stdinIsTerminal
	stdinIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdinIsTerminal = old })
	if len(lines) == 0 {
		return strings.NewReader("")
	}
	return strings.NewReader(strings.Join(lines, "\n") + "\n")
}

// setupHundredFixture writes the T2 spec with a file of 100 body records, so
// the browse view can be tested at a size where listing records is not an
// option.
func setupHundredFixture(t *testing.T) (specPath, dataPath string) {
	t.Helper()
	specPath, dataPath = setupEditFixture(t)
	var b strings.Builder
	b.WriteString(t2Header)
	statuses := []string{"00", "01", "02"}
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&b, "M%08d|202610%02d|%05d|CNY|%s\r\n", i, (i%28)+1, 1000+i, statuses[i%len(statuses)])
	}
	b.WriteString("T|100|142.00|A1B2C3D4\r\n")
	if err := os.WriteFile(dataPath, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return specPath, dataPath
}

func wantOutput(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func wantNoOutput(t *testing.T, out string, unwanted ...string) {
	t.Helper()
	for _, text := range unwanted {
		if strings.Contains(out, text) {
			t.Errorf("unexpected %q in:\n%s", text, out)
		}
	}
}

func TestEditInteractiveStagesAndSaves(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, scriptInteractive(t, "2", "e", "3", "100.00", "s"),
		"edit", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	// The opening screen shows the file, the header, and the first record in
	// the same detail view that read uses; it does not enumerate records.
	wantOutput(t, out,
		"T2 清算文件 · 变长分隔符 '|' · utf-8 · DOS(CRLF) · 8 条记录",
		"spec 来源: CLI --proto", "文件头 · 清算头", "FILE_ID", "MERCHANT_ID", "TXN_AMT",
		"T2.333.2026.csv · 记录 1/8（行 2）", "── 记录 #1（行 2） ──",
		"n 下一条 · b 上一条",
	)
	wantNoOutput(t, out, "第 1 条体记录", "请选择要修改的位置", "1    第")
	// Jumping and editing reuse the same table and the field number.
	wantOutput(t, out,
		"T2.333.2026.csv · 记录 2/8（行 3）", "── 记录 #2（行 3） ──",
		"字段> ", "新值（当前 31.50；直接回车保持不变）> ",
		"✓ 校验通过：dec(2) 写为原始值 10000，预览 100.00",
		"修改预览 · 记录 #2（行 3）", "预览值",
		"变更行：#3 交易金额 31.50 -> 100.00（原始 3150 -> 10000）",
		"［未保存 1 处修改］ #2.交易金额=\"100.00\"", "✓ 已修改", "仅改写 1 行，其余 9 行保持原样",
	)
	if got := mustRead(t, dataPath); got != t2File(map[int]string{1: "M00067890|20261002|10000|CNY|01"}) {
		t.Fatalf("file = %q", got)
	}
}

func TestEditInteractiveUndoAndDiscard(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, scriptInteractive(t, "1", "e", "5", "失败", "d", "1", "e", "5", "失败", "q"),
		"edit", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	wantOutput(t, out, `↶ 已撤销 #1.状态="失败"`, "已放弃 1 处修改，文件未改动")
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("a discarded session modified file: %q", got)
	}
}

func TestEditInteractiveBatchThenSingleOverride(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, scriptInteractive(t, "*", "5", "失败", "2", "e", "5", "成功", "s"),
		"edit", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	wantOutput(t, out,
		"批量修改 8 条记录（行 2-9）",
		"新值（写入 8 条记录；直接回车取消）> ", "批量预览 · 字段 状态 -> 02（失败）",
		"共 8 条：5 条将修改，3 条无变化。", "［未保存 1 处修改］ #*.状态=\"失败\"", "✓ 已修改",
		"记录 #2（行3）状态：待清算 → 成功",
	)
	wantNoOutput(t, out, "已放弃")
	// The batch turns every record to 失败; the single edit then overrides #2.
	want := t2File(map[int]string{
		0: "M00012345|20261001|10050|CNY|02",
		1: "M00067890|20261002|3150|CNY|00",
		3: "M00022222|20261004|2200|CNY|02",
		5: "M00044444|20261006|4400|USD|02",
		6: "M00055555|20261007|5500|USD|02",
	})
	if got := mustRead(t, dataPath); got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
}

func TestEditInteractiveHeaderAndDryRun(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, scriptInteractive(t, "0", "e", "2", "9", "s"),
		"edit", dataPath, "-p", specPath, "--no-color", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	wantOutput(t, out,
		"文件头（行 1）", "── 文件头 · 清算头 ──",
		"✓ 校验通过：int 写为原始值 9，预览 9",
		"变更行：#2 总笔数 1 -> 9（原始 0001 -> 9）", "预演（未写入）", "文件头（行1）总笔数：1 → 9",
	)
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("--dry-run modified file: %q", got)
	}
}

func TestEditInteractiveRetriesAfterInvalidInput(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, scriptInteractive(t, "x", "2", "e", "9", "abc", "3", "abc", "100.00", "s"),
		"edit", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	wantOutput(t, out,
		`✗ 未知命令 "x"（? 查看帮助）`,
		"✗ 字段序号须在 1-5 之间，直接回车返回",
		`✗ 字段 "abc" 不存在（可用字段: 商户号, 交易日期, 交易金额, 币种, 状态）`,
		"✗ 无法解析为数值", "（本次输入未暂存，请重新输入，直接回车返回）", "✓ 已修改",
	)
	if got := mustRead(t, dataPath); got != t2File(map[int]string{1: "M00067890|20261002|10000|CNY|01"}) {
		t.Fatalf("file = %q", got)
	}
}

func TestEditInteractiveEndOfInputDiscards(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, scriptInteractive(t, "2", "e", "3", "100.00"),
		"edit", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	wantOutput(t, out, "已放弃 1 处修改，文件未改动")
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("file = %q", got)
	}
}

func TestEditInteractiveWithoutChangesSavesNothing(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, _, err := captureAll(t, scriptInteractive(t, "s", "d", "l", "q", "q"),
		"edit", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	wantOutput(t, out,
		"还没有修改：先选择记录与字段，或按 q 退出", "没有可撤销的修改",
		"记录列表 1-8 / 共 8 条", "2026-10-08",
	)
	wantNoOutput(t, out, "已放弃")
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("file = %q", got)
	}
}

func TestEditInteractiveBrowseHundredRecords(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupHundredFixture(t)
	out, _, err := captureAll(t, scriptInteractive(t,
		"n", "pgdn", ":50", "G", "b", "0", "-1", "200", "12", "e 交易金额", "1.23", "q"),
		"edit", dataPath, "-p", specPath, "--no-color", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"记录 2/100（行 3）",
		"记录 22/100（行 23）", // pgdn moves a page of 20
		"记录 50/100（行 51）",
		"记录 100/100（行 101）",
		"记录 99/100（行 100）",
		"文件头（行 1）",
		"文件尾（行 102）",
		"✗ 记录 #200 不存在（共 100 条）",
		"记录 12/100（行 13）",
		"✓ 校验通过：dec(2) 写为原始值 123，预览 1.23",
		"记录 12/100（行 13） · 编辑中",
		"已放弃 1 处修改，文件未改动",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// One screen per command, and no list of 100 records.
	if strings.Contains(out, "第 1 条体记录") || strings.Contains(out, "第 100 条体记录") {
		t.Errorf("the browse view still enumerates records:\n%s", out)
	}
	if got := mustRead(t, dataPath); got != "" && strings.Contains(got, "|123|") {
		t.Fatalf("--dry-run wrote the file: %q", got)
	}
}

func TestEditInteractiveListPagesAndJumps(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupHundredFixture(t)
	out, _, err := captureAll(t, scriptInteractive(t, "l", "n", "75", "q"),
		"edit", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	wantOutput(t, out,
		"记录列表 1-50 / 共 100 条", "记录列表 51-100 / 共 100 条",
		"列表> ", "记录 75/100（行 76）",
	)
	if got := mustRead(t, dataPath); got == "" {
		t.Fatal("the fixture is empty")
	}
}

func TestEditInteractiveStdoutKeepsStdoutToTheContent(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	out, stderr, err := captureAll(t, scriptInteractive(t, "2", "e", "5", "失败", "s"),
		"edit", dataPath, "-p", specPath, "--no-color", "--stdout")
	if err != nil {
		t.Fatal(err)
	}
	if want := t2File(map[int]string{1: "M00067890|20261002|3150|CNY|02"}); out != want {
		t.Fatalf("stdout = %q, want the edited file", out)
	}
	wantOutput(t, stderr, "命令> ", "字段> ", "✓ 已输出到 stdout")
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("--stdout modified the original: %q", got)
	}
}

func TestEditInteractiveNeedsATerminal(t *testing.T) {
	specPath, dataPath := setupEditFixture(t)
	old := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = old })
	_, _, err := captureAll(t, strings.NewReader(""), "edit", dataPath, "-p", specPath, "--no-color")
	wantUsage(t, err, "stdin 不是终端")
	if got := mustRead(t, dataPath); got != t2File(nil) {
		t.Fatalf("file = %q", got)
	}
}

func TestInteractiveCommandLanguage(t *testing.T) {
	cases := []struct {
		line string
		want command
	}{
		{"", command{kind: cmdNone}},
		{"n", command{kind: cmdNext}},
		{"next", command{kind: cmdNext}},
		{"j", command{kind: cmdNext}},
		{"b", command{kind: cmdPrev}},
		{"pgdn", command{kind: cmdPageDown}},
		{"]", command{kind: cmdPageDown}},
		{"pgup", command{kind: cmdPageUp}},
		{"g", command{kind: cmdFirst}},
		{"G", command{kind: cmdLast}},
		{"end", command{kind: cmdLast}},
		{"3", command{kind: cmdJump, arg: "3"}},
		{"0", command{kind: cmdJump, arg: "0"}},
		{"-1", command{kind: cmdJump, arg: "-1"}},
		{":50", command{kind: cmdJump, arg: "50"}},
		{"1-3", command{kind: cmdRange, arg: "1-3"}},
		{"1,3", command{kind: cmdRange, arg: "1,3"}},
		{"*", command{kind: cmdRange, arg: "*"}},
		{"e", command{kind: cmdEdit}},
		{"e3", command{kind: cmdEdit, arg: "3"}},
		{"e 3", command{kind: cmdEdit, arg: "3"}},
		{"e 交易金额", command{kind: cmdEdit, arg: "交易金额"}},
		{"edit 2", command{kind: cmdEdit, arg: "2"}},
		{"l", command{kind: cmdList}},
		{"s", command{kind: cmdSave}},
		{":s", command{kind: cmdSave}},
		{"d", command{kind: cmdUndo}},
		{"q", command{kind: cmdQuit}},
		{":q", command{kind: cmdQuit}},
		{"?", command{kind: cmdHelp}},
	}
	for _, c := range cases {
		got, err := parseCommand(c.line)
		if err != nil || got != c.want {
			t.Errorf("parseCommand(%q) = %+v, %v, want %+v", c.line, got, err, c.want)
		}
	}
	for _, bad := range []string{"x", "3x", "1..2", "+1"} {
		if _, err := parseCommand(bad); err == nil {
			t.Errorf("parseCommand(%q) did not fail", bad)
		}
	}
}

func TestInteractiveKeyDecoder(t *testing.T) {
	// Arrows, page keys, home/end, then plain keys, a lone Esc whose byte is
	// handed to the key after it, and the control keys.
	input := "\x1b[A\x1b[B\x1b[6~\x1b[5~\x1b[H\x1b[F" + " nqb3-,\r\x7f\x03\x1bQ"
	s := &editSession{in: bufio.NewReader(strings.NewReader(input))}
	want := []string{
		"up", "down", "pgdn", "pgup", "home", "end",
		"space", "n", "q", "b", "3", "-", ",", "enter", "backspace", "ctrl-c", "esc", "Q",
	}
	for i, key := range want {
		got, err := s.readKey()
		if err != nil {
			t.Fatalf("key %d: %v", i, err)
		}
		if got != key {
			t.Fatalf("key %d = %q, want %q", i, got, key)
		}
	}
}

func TestInteractiveLoneEscape(t *testing.T) {
	// With the key pump running an escape sequence arrives whole, while a
	// lone Esc is followed by nothing until the next key press.
	s := &editSession{in: bufio.NewReader(strings.NewReader("\x1b[A\x1b" + "q"))}
	s.startPump()
	for i, key := range []string{"up", "esc", "q"} {
		got, err := s.readKey()
		if err != nil || got != key {
			t.Fatalf("key %d = %q, %v; want %q", i, got, err, key)
		}
	}

	// An Esc that stands alone is reported once escWait has passed, without
	// waiting for the key the user presses afterwards.
	r, w := io.Pipe()
	defer r.Close()
	s = &editSession{in: bufio.NewReader(r)}
	s.startPump()
	go func() {
		w.Write([]byte("\x1b"))
		time.Sleep(4 * escWait)
		w.Write([]byte("n"))
		w.Close()
	}()
	defer w.Close()
	start := time.Now()
	keys, err := s.readKey()
	if err != nil || keys != "esc" {
		t.Fatalf("first key = %q, %v; want esc", keys, err)
	}
	if waited := time.Since(start); waited > 3*escWait {
		t.Errorf("a lone Esc took %v, longer than escWait", waited)
	}
	if got, err := s.readKey(); err != nil || got != "n" {
		t.Errorf("key after the lone Esc = %q, %v; want n", got, err)
	}
}

func TestInteractiveTypedLineThroughThePump(t *testing.T) {
	s := &editSession{in: bufio.NewReader(strings.NewReader("字段\r\nx\npartial"))}
	s.startPump()
	for _, want := range []string{"字段", "x", "partial", ""} {
		got, ok := s.readTypedLine()
		if ok != (want != "") || got != want {
			t.Fatalf("readTypedLine() = %q, %v; want %q", got, ok, want)
		}
	}
}

// openFixture opens the edit fixture the way the command does.
func openFixture(t *testing.T, specPath, dataPath string) (*open.File, *edit.Document) {
	t.Helper()
	f, err := open.Open(dataPath, open.Options{Proto: specPath})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := edit.Open(f.Data, f.Spec, f.Format, f.Encoding, f.Delimiter)
	if err != nil {
		t.Fatal(err)
	}
	return f, doc
}

func TestCRLFWriter(t *testing.T) {
	on := true
	var buf bytes.Buffer
	w := &crlfWriter{w: &buf, raw: func() bool { return on }}
	for _, chunk := range []string{"a\n", "b", "\n\n", "c"} {
		if n, err := w.Write([]byte(chunk)); err != nil || n != len(chunk) {
			t.Fatalf("Write(%q) = %d, %v", chunk, n, err)
		}
	}
	if got := buf.String(); got != "a\r\nb\r\n\r\nc" {
		t.Errorf("raw mode turned the output into %q", got)
	}
	buf.Reset()
	on = false
	w.Write([]byte("d\n"))
	if got := buf.String(); got != "d\n" {
		t.Errorf("the typed-line mode turned the output into %q", got)
	}
}

// MakeRaw switches off the terminal's own "\n" -> "\r\n" conversion, so in
// the single-key mode every line end the session writes has to carry the
// carriage return; otherwise each line starts where the previous one ended.
func TestEditInteractiveRawScreenEndsLinesWithCRLF(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupEditFixture(t)
	f, doc := openFixture(t, specPath, dataPath)
	var raw, typed bytes.Buffer
	s := newEditSession(&raw, strings.NewReader(""), f, doc, editOptions{noColor: true})
	s.keys = &keyMode{fd: -1, raw: true}
	s.cur = 2
	s.show()
	if got := raw.String(); strings.Count(got, "\n") == 0 || strings.Count(got, "\n") != strings.Count(got, "\r\n") {
		t.Errorf("a screen drawn in raw mode has line ends other than CRLF:\n%q", got)
	}
	wantOutput(t, raw.String(), "── 记录 #2（行 3） ──", "31.50(4)")

	s = newEditSession(&typed, strings.NewReader(""), f, doc, editOptions{noColor: true})
	s.cur = 2
	s.show()
	if strings.Contains(typed.String(), "\r") {
		t.Errorf("the typed-line mode must keep plain line ends:\n%q", typed.String())
	}
}

// The printer recognises a terminal, and with it colour and width, only
// through the *os.File it is given, so the session has to hand it the output
// file itself rather than the wrapper the single-key mode writes through.
func TestEditSessionPrinterSeesTheFileBehindTheOutput(t *testing.T) {
	var seen io.Writer
	old := newEditPrinter
	newEditPrinter = func(w io.Writer, noColor bool) *render.Printer {
		seen = w
		return render.NewPrinter(w, noColor)
	}
	t.Cleanup(func() { newEditPrinter = old })

	specPath, dataPath := setupEditFixture(t)
	f, doc := openFixture(t, specPath, dataPath)
	file, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	s := newEditSession(file, strings.NewReader(""), f, doc, editOptions{noColor: true})
	if seen != file {
		t.Errorf("the printer was built from %T, not from the output file", seen)
	}
	if _, ok := s.out.(*crlfWriter); !ok {
		t.Errorf("the output does not go through the CRLF writer: %T", s.out)
	}
}

func TestEditInteractiveListKeysOnATerminal(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupHundredFixture(t)
	f, doc := openFixture(t, specPath, dataPath)
	onTerminal := func(input string, cur int) string {
		t.Helper()
		var out bytes.Buffer
		s := newEditSession(&out, strings.NewReader(input), f, doc, editOptions{noColor: true})
		s.keys = &keyMode{fd: -1, raw: true}
		s.cur = cur
		s.startPump()
		s.showList()
		if s.eof {
			t.Fatalf("the list ran out of input on %q", input)
		}
		return out.String()
	}

	// n turns the page without Enter; a number is typed, corrected with
	// Backspace, and applied with Enter.
	out := onTerminal("n7\x7f5\r", 1)
	wantOutput(t, out,
		"记录列表 1-50 / 共 100 条（n 下一页，b 上一页，数字跳转，q 或 Esc 返回）",
		"记录列表 51-100 / 共 100 条", "记录> 7", "记录 5/100（行 6）",
	)
	wantNoOutput(t, out, "列表> ")

	// Esc returns to the record the session is on.
	out = onTerminal("\x1b", 3)
	wantOutput(t, out, "记录列表 1-50 / 共 100 条", "记录 3/100（行 4）")

	// A number outside the file is refused and the list stays open.
	out = onTerminal("999\r\x1b", 1)
	wantOutput(t, out, "✗ 请输入 1-100 的记录号", "记录 1/100（行 2）")

	// Esc also cancels a number that is only half typed.
	out = onTerminal("4\x1bq", 1)
	wantOutput(t, out, "记录列表 1-50 / 共 100 条", "记录 1/100（行 2）")
}

func TestThousands(t *testing.T) {
	for in, want := range map[int]string{0: "0", 7: "7", 999: "999", 1000: "1,000", 99997: "99,997", 1234567: "1,234,567"} {
		if got := thousands(in); got != want {
			t.Errorf("thousands(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestEditSummaryHelpers(t *testing.T) {
	changes := []edit.Change{
		{Record: 2, LineNo: 3, OldValue: "待清算", OldRaw: "01"},
		{Record: 3, LineNo: 4, OldValue: "待清算", OldRaw: "01"},
		{Record: 4, LineNo: 5, OldValue: "失败", OldRaw: "02"},
	}
	g := edit.Group{Assignment: edit.Assignment{Selector: "*", Field: "状态", Value: "00"},
		FieldName: "状态", NewValue: "成功", NewRaw: "00", TargetCount: 10, Changes: changes}
	if got, want := groupLine(g), "  #*.状态 → 00（成功）：修改 3 条（旧值 01×2、02×1）"; got != want {
		t.Errorf("groupLine = %q, want %q", got, want)
	}
	if got, want := sampleLine(changes), "#2（行3）、#3（行4）、#4（行5）..."; got != want {
		t.Errorf("sampleLine = %q, want %q", got, want)
	}
	if got, want := noOpLine(edit.Group{Assignment: g.Assignment, FieldName: "状态", NewRaw: "00", NewValue: "成功",
		TargetCount: 1000}), "  #*.状态：1,000 条已是 00（成功），未改动"; got != want {
		t.Errorf("noOpLine = %q, want %q", got, want)
	}
	ch := edit.Change{Part: edit.Trailer, Record: -1, LineNo: 9, FieldName: "总金额", OldRaw: "1.00", NewRaw: "2.00",
		OldValue: "1.00", NewValue: "2.00", Pad: "右补空格至 8B"}
	if got, want := changeLine(ch), "  文件尾（行9）总金额：1.00 → 2.00（右补空格至 8B）"; got != want {
		t.Errorf("changeLine = %q, want %q", got, want)
	}
}
