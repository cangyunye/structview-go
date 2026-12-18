package cli

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func capture(t *testing.T, args ...string) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// Read while the command runs: output larger than the pipe buffer (the
	// detail view's field tables reach it) would otherwise deadlock.
	read := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(r)
		read <- string(data)
	}()
	os.Stdout = w
	root := newRoot()
	root.SetArgs(args)
	runErr := root.Execute()
	_ = w.Close()
	os.Stdout = old
	return <-read, runErr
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
	out, err := capture(t, "read", dataPath, "-p", specPath, "-t", "table", "--per-line", "2")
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

// renderStructured is the part of the json/yaml view the tests read back.
type renderStructured struct {
	Encoding string `json:"encoding" yaml:"encoding"`
	Records  []struct {
		Fields []struct {
			Name  string `json:"name" yaml:"name"`
			Value string `json:"value" yaml:"value"`
		} `json:"fields" yaml:"fields"`
	} `json:"records" yaml:"records"`
}

// TestReadView pins the view `sv read` shows: detail by default, then what
// SV_VIEW says, then what --view says.
func TestReadView(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupReadFixture(t)
	isDetail := func(out string) bool { return strings.Contains(out, "解析值") }

	t.Setenv("SV_VIEW", "")
	out, err := capture(t, "read", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if !isDetail(out) {
		t.Fatalf("the default view is not detail:\n%s", out)
	}

	t.Setenv("SV_VIEW", "table")
	out, err = capture(t, "read", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if isDetail(out) {
		t.Fatalf("SV_VIEW=table still showed detail:\n%s", out)
	}

	t.Setenv("SV_VIEW", "detail")
	out, err = capture(t, "read", dataPath, "-p", specPath, "-t", "table", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if isDetail(out) {
		t.Fatalf("--view lost to SV_VIEW:\n%s", out)
	}

	t.Setenv("SV_VIEW", "hex")
	out, err = capture(t, "read", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "00000000") || isDetail(out) {
		t.Fatalf("SV_VIEW=hex did not show the hex dump:\n%s", out)
	}

	t.Setenv("SV_VIEW", "json")
	out, err = capture(t, "read", dataPath, "-p", specPath)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid([]byte(out)) || !strings.Contains(out, `"encoding": "utf-8"`) {
		t.Fatalf("SV_VIEW=json did not print JSON:\n%s", out)
	}

	t.Setenv("SV_VIEW", "table")
	out, err = capture(t, "read", dataPath, "-p", specPath, "-t", "yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc renderStructured
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("-t yaml lost to SV_VIEW or is not YAML: %v\n%s", err, out)
	}
	if len(doc.Records) == 0 || doc.Records[0].Fields[0].Value == "" {
		t.Fatalf("yaml view has no records:\n%s", out)
	}

	t.Setenv("SV_VIEW", "bogus")
	if _, err := capture(t, "read", dataPath, "-p", specPath); err == nil || !strings.Contains(err.Error(), "SV_VIEW") {
		t.Fatalf("err = %v, want an error naming SV_VIEW", err)
	}
	if _, err := capture(t, "read", dataPath, "-p", specPath, "-t", "bogus"); err == nil || !strings.Contains(err.Error(), "--view") {
		t.Fatalf("err = %v, want an error naming --view", err)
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
	if strings.TrimSpace(out) != "sv 0.7.0" {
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
	out, err := capture(t, "read", dataPath, "-p", specPath, "-t", "table", "--no-color")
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

// read is read-only since editing moved to `sv edit`.
func TestReadHasNoEditFlags(t *testing.T) {
	t.Setenv("COLUMNS", "200")
	specPath, dataPath := setupReadFixture(t)
	before, _ := os.ReadFile(dataPath)
	for _, flag := range []string{"--edit", "--dry-run"} {
		_, err := capture(t, "read", dataPath, "-p", specPath, flag, "1.交易金额=1", "--no-color")
		if !errors.Is(err, errFlag) {
			t.Fatalf("read %s: err = %v, want a usage error", flag, err)
		}
	}
	out, err := capture(t, "read", dataPath, "-p", specPath, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"T1 ·", "2026-01-01", "100.50", "2026-01-02"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in read output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "已修改") {
		t.Fatalf("read reported a modification:\n%s", out)
	}
	if after, _ := os.ReadFile(dataPath); string(after) != string(before) {
		t.Fatalf("read modified file: %q", after)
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
