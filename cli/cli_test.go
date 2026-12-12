package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func capture(t *testing.T, args ...string) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	root := newRoot()
	root.SetArgs(args)
	runErr := root.Execute()
	_ = w.Close()
	os.Stdout = old
	data, _ := io.ReadAll(r)
	return string(data), runErr
}

func TestRecordRange(t *testing.T) {
	var r recordRange
	if err := r.Set("1-3,5"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 2, 3, 5} {
		if !r.set[n] {
			t.Fatalf("missing %d in %#v", n, r.set)
		}
	}
	if r.set[4] {
		t.Fatal("unexpected 4")
	}
	if err := r.Set("x"); err == nil {
		t.Fatal("expected invalid range error")
	}
}

func setupReadFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	specPath := filepath.Join(dir, "t.yaml")
	dataPath := filepath.Join(dir, "T1.111.2026.csv")
	if err := os.WriteFile(specPath, []byte(`name: T1
match: ["T1.*.csv"]
format: delimited
delimiter: "|"
fields:
  - {name: 商户号, type: str}
  - {name: 交易日期, type: date}
  - {name: 交易金额, type: dec, scale: 2}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath, []byte("M1|20260101|10050\nM22|20260102|20000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return specPath, dataPath
}

func TestReadWithProtoAndSegments(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupReadFixture(t)
	out, err := capture(t, "read", dataPath, "-p", specPath, "--per-line", "2")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"T1 ·", "2026-01-01", "100.50", "接上 · 字段 3-3/3"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestReadRecordFilter(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupReadFixture(t)
	out, err := capture(t, "read", dataPath, "-p", specPath, "-r", "2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "1 条记录") || !strings.Contains(out, "2026-01-02") || strings.Contains(out, "2026-01-01") {
		t.Fatalf("unexpected filtered output:\n%s", out)
	}
}

func TestSpecCheck(t *testing.T) {
	specPath, _ := setupReadFixture(t)
	out, err := capture(t, "spec", "check", specPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"✓ spec 合法：T1", "format=delimited", "交易日期", "交易金额"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestDetect(t *testing.T) {
	_, dataPath := setupReadFixture(t)
	out, err := capture(t, "detect", dataPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"编码", "分隔符", "'|'", "变长分隔符"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestVersion(t *testing.T) {
	out, err := capture(t, "-V")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "sv 0.3.0" {
		t.Fatalf("version output = %q", out)
	}
}

func writeFixedShortFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	specPath := filepath.Join(dir, "short.yaml")
	dataPath := filepath.Join(dir, "short.dat")
	if err := os.WriteFile(specPath, []byte(`name: Short
format: fixed
encoding: utf-8
record_len: 10
allow_short: true
fields:
  - {name: A, type: str, len: 4}
  - {name: B, type: str, len: 4}
  - {name: C, type: str, len: 2}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath, []byte("abcd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return specPath, dataPath
}

func TestReadAllowShortDetail(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := writeFixedShortFixture(t)
	out, err := capture(t, "read", dataPath, "-p", specPath, "-t", "detail", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"— 未提供", "短于协议长度"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "不足") {
		t.Fatalf("unexpected per-field warning:\n%s", out)
	}
}

func TestReadAllowShortTable(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := writeFixedShortFixture(t)
	out, err := capture(t, "read", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "—") || strings.Contains(out, "不足") {
		t.Fatalf("unexpected table output:\n%s", out)
	}
}

func TestSpecCheckAllowShort(t *testing.T) {
	specPath, _ := writeFixedShortFixture(t)
	out, err := capture(t, "spec", "check", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "allow_short=true") {
		t.Fatalf("missing allow_short in output:\n%s", out)
	}
}

func TestReadEditDelimited(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupReadFixture(t)
	out, err := capture(t, "read", dataPath, "-p", specPath,
		"--edit", "2.交易金额=300.00", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"✓ 已修改", "200.00 → 300.00", "仅改写 1 行"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	data, err := os.ReadFile(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "M1|20260101|10050\nM22|20260102|30000\n" {
		t.Fatalf("file = %q", data)
	}
}

func TestReadEditDryRunAndNoOp(t *testing.T) {
	specPath, dataPath := setupReadFixture(t)
	before, _ := os.ReadFile(dataPath)
	out, err := capture(t, "read", dataPath, "-p", specPath,
		"--edit", "1.交易金额=999.00", "--dry-run", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "预演（未写入）") {
		t.Fatalf("missing dry-run label:\n%s", out)
	}
	if after, _ := os.ReadFile(dataPath); string(after) != string(before) {
		t.Fatalf("dry-run modified file: %q", after)
	}

	out, err = capture(t, "read", dataPath, "-p", specPath,
		"--edit", "1.交易金额=100.50", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "已是 100.50，未改动") || !strings.Contains(out, "文件未改动") {
		t.Fatalf("unexpected no-op output:\n%s", out)
	}
	if after, _ := os.ReadFile(dataPath); string(after) != string(before) {
		t.Fatalf("no-op modified file: %q", after)
	}
}

func TestReadEditFixed(t *testing.T) {
	specPath, dataPath := writeFixedShortFixture(t)
	out, err := capture(t, "read", dataPath, "-p", specPath,
		"--edit", "1.A=xy", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "✓ 已修改") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	data, _ := os.ReadFile(dataPath)
	if string(data) != "xy  \n" {
		t.Fatalf("file = %q", data)
	}
	if _, err := capture(t, "read", dataPath, "-p", specPath,
		"--edit", "1.B=x", "--no-color"); err == nil {
		t.Fatal("expected missing-field error")
	}
}

func TestReadEditFlagErrors(t *testing.T) {
	specPath, dataPath := setupReadFixture(t)
	if _, err := capture(t, "read", dataPath, "-p", specPath,
		"--edit", "bad", "--no-color"); err == nil {
		t.Fatal("expected edit syntax error")
	}
	if _, err := capture(t, "read", dataPath, "-p", specPath,
		"--dry-run", "--no-color"); err == nil {
		t.Fatal("expected dry-run without edit error")
	}
	if _, err := capture(t, "read", "-", "-p", specPath,
		"--edit", "1.交易金额=1", "--no-color"); err == nil {
		t.Fatal("expected stdin edit error")
	}
	if _, err := capture(t, "read", dataPath, "-p", specPath,
		"--edit", "9.交易金额=1", "--no-color"); err == nil {
		t.Fatal("expected record-range error")
	}
}

func TestReadConfigOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".structview"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "specs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".structview", "config.yaml"), []byte(`specs_dir: specs
overrides:
  - {glob: "DATA.*.csv", spec: specs/x.yaml}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "specs", "x.yaml"), []byte(`name: OverrideSpec
format: delimited
delimiter: ";"
fields:
  - {name: A, type: str}
  - {name: B, type: int}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(dir, "DATA.1.csv")
	if err := os.WriteFile(data, []byte("x;7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	out, err := capture(t, "read", data)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"OverrideSpec", "overrides['DATA.*.csv']"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestNoTUIEnv(t *testing.T) {
	t.Setenv("SV_NO_TUI", "")
	if noTUI(false) || !noTUI(true) {
		t.Fatal("empty SV_NO_TUI must leave the choice to --no-tui")
	}
	t.Setenv("SV_NO_TUI", "1")
	if !noTUI(false) {
		t.Fatal("SV_NO_TUI must disable the interactive view")
	}
}
