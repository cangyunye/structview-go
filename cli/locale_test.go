package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cangyunye/structview-go/termenc"
)

// TestMain keeps the environment's locale out of the tests: they compare UTF-8
// text, which is what sv writes under a UTF-8 locale. A test that wants the
// GBK output sets LC_ALL itself.
func TestMain(m *testing.M) {
	os.Setenv("LC_ALL", "C.UTF-8")
	os.Unsetenv("SV_IOENCODING")
	os.Unsetenv("SV_VIEW")
	os.Exit(m.Run())
}

// runMain runs the real entry point with os.Args and stdout swapped, the way
// a shell starts sv, and returns the exit code and what stdout received.
func runMain(t *testing.T, args ...string) (int, string) {
	t.Helper()
	oldArgs, oldOut := os.Args, os.Stdout
	t.Cleanup(func() { os.Args, os.Stdout = oldArgs, oldOut })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// Read while sv runs: the detail view's output is larger than the pipe
	// buffer, and reading only after Main returns would deadlock.
	read := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(r)
		read <- string(data)
	}()
	os.Args = append([]string{"sv"}, args...)
	os.Stdout = w
	code := Main()
	w.Close()
	os.Stdout = oldOut
	return code, <-read
}

// gbkEnv puts the process in the locale of the terminals this is about.
func gbkEnv(t *testing.T) {
	t.Helper()
	t.Setenv("SV_IOENCODING", "")
	t.Setenv("LC_ALL", "zh_CN.GBK")
}

func TestGBKLocaleOutput(t *testing.T) {
	gbkEnv(t)
	specPath, dataPath := setupEditFixture(t)
	code, out := runMain(t, "read", dataPath, "-p", specPath, "--no-color")
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	text := termenc.GBK.Decode(out)
	if out == text {
		t.Fatal("the output is still UTF-8; it is not in the locale's character set")
	}
	for _, want := range []string{"交易金额", "人民币", "╭", "·", "条记录"} {
		if !strings.Contains(text, want) {
			t.Errorf("output does not read back with %q:\n%s", want, text)
		}
	}
}

func TestGBKLocaleErrorOnStderr(t *testing.T) {
	gbkEnv(t)
	oldErr := os.Stderr
	t.Cleanup(func() { os.Stderr = oldErr })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	code, _ := runMain(t, "read", filepath.Join(t.TempDir(), "nope.csv"))
	os.Stderr = oldErr
	w.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	text := termenc.GBK.Decode(string(data))
	if !strings.Contains(text, "× 文件不存在: ") {
		t.Errorf("stderr does not read back as a GBK error message: %q", text)
	}
	if strings.Contains(text, "✗") {
		t.Errorf("the mark was not replaced by one GBK has: %q", text)
	}
}

func TestGBKLocaleExpressionTypedInGBK(t *testing.T) {
	gbkEnv(t)
	specPath, dataPath := setupEditFixture(t)
	expr := termenc.GBK.Encode("#2.交易金额 = 100.00")
	code, out := runMain(t, "edit", dataPath, "-p", specPath, "--dry-run", expr)
	if code != 0 {
		t.Fatalf("exit code = %d; the GBK-typed expression was not understood", code)
	}
	text := termenc.GBK.Decode(out)
	if !strings.Contains(text, "记录 #2（行3）交易金额：31.50 → 100.00") {
		t.Errorf("summary:\n%s", text)
	}
	if got := mustRead(t, dataPath); strings.Contains(got, "10000") {
		t.Error("--dry-run wrote the file")
	}
}

func TestGBKLocaleLineTypedInGBK(t *testing.T) {
	gbkEnv(t)
	specPath, dataPath := setupEditFixture(t)
	// 2 → record 2, e → edit, 5 → field 5 (状态), 失败 → the value, s → save.
	typed := termenc.GBK.Encode("2\ne\n5\n失败\ns\n")
	old := stdinIsTerminal
	stdinIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdinIsTerminal = old })

	stdout, stderr, err := captureAll(t, strings.NewReader(typed),
		"edit", dataPath, "-p", specPath, "--no-color", "--stdout")
	if err != nil {
		t.Fatal(err)
	}
	if want := t2File(map[int]string{1: "M00067890|20261002|3150|CNY|02"}); stdout != want {
		t.Fatalf("stdout = %q, want the edited file", stdout)
	}
	text := termenc.GBK.Decode(stderr)
	for _, want := range []string{"字段> ", "√ 已输出到 stdout"} {
		if !strings.Contains(text, want) {
			t.Errorf("stderr does not read back with %q:\n%s", want, text)
		}
	}
}

func TestGBKLocaleHelp(t *testing.T) {
	gbkEnv(t)
	code, out := runMain(t, "--help")
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if out == termenc.GBK.Decode(out) {
		t.Fatal("the help is still UTF-8")
	}
	if text := termenc.GBK.Decode(out); !strings.Contains(text, "终端协议文件美化打印工具") {
		t.Errorf("help does not read back:\n%s", text)
	}
}

// TestGBKLocaleStructuredOutput pins that -t json and -t yaml go out in the
// locale's charset, like every other view, and stay UTF-8 when the locale is.
func TestGBKLocaleStructuredOutput(t *testing.T) {
	gbkEnv(t)
	specPath, dataPath := setupEditFixture(t)

	code, out := runMain(t, "read", dataPath, "-p", specPath, "-t", "json")
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if utf8.ValidString(out) {
		t.Fatalf("the JSON is UTF-8, want the locale's GBK:\n%q", out)
	}
	text := termenc.GBK.Decode(out)
	var doc renderStructured
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("not JSON once decoded as GBK: %v\n%s", err, text)
	}
	if doc.Encoding != "utf-8" || len(doc.Records) == 0 || doc.Records[0].Fields[0].Name != "商户号" {
		t.Fatalf("doc = %+v", doc)
	}

	code, out = runMain(t, "read", dataPath, "-p", specPath, "-t", "yaml")
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if utf8.ValidString(out) || !strings.Contains(termenc.GBK.Decode(out), "encoding: utf-8") {
		t.Fatalf("the YAML is not GBK:\n%q", out)
	}

	// SV_IOENCODING is the way back to UTF-8 in such a locale.
	t.Setenv("SV_IOENCODING", "utf-8")
	code, out = runMain(t, "read", dataPath, "-p", specPath, "-t", "json")
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if !utf8.ValidString(out) {
		t.Fatalf("SV_IOENCODING=utf-8 did not give UTF-8:\n%q", out)
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
}
