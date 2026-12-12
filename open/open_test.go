package open

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupOpen writes a fixed-length file and its spec into a temp directory,
// with the spec where a bare `sv read` would find it. It returns the path of
// the data file.
func setupOpen(t *testing.T, spec string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		filepath.Join("specs", "prod.yaml"): spec,
		"prod.1.txt":                        "P00000010025000\r\nP00000020010000\r\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Specs are looked up from the working directory.
	t.Chdir(dir)
	return filepath.Join(dir, "prod.1.txt")
}

const fixedSpec = `name: PROD
match: ["prod*.txt"]
format: fixed
fields:
  - {name: PROD_CD, type: str, len: 8}
  - {name: RATE,    type: dec, len: 7, scale: 5}
`

func TestZeroOptionsFollowTheSpec(t *testing.T) {
	dataPath := setupOpen(t, fixedSpec)
	f, err := Open(dataPath, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The zero value must mean "auto": without a spec the detection decides,
	// with one the spec does. Two equal-length lines would be detected as
	// fixed only by luck, and a spec-less delimited file needs the other way.
	if f.Format != "fixed" || f.Spec == nil || f.Spec.Name != "PROD" || f.Generic {
		t.Fatalf("format %q, spec %v, generic %v", f.Format, f.Spec, f.Generic)
	}
	if len(f.Res.Records) != 2 || f.Res.Records[0].Fields[0].Value != "P0000001" ||
		f.Res.Records[0].Fields[1].Value != "0.25000" {
		t.Fatalf("records = %+v", f.Res.Records)
	}
	if f.Encoding != "utf-8" || f.Filename != "prod.1.txt" || f.SpecSource == "" {
		t.Errorf("encoding %q, filename %q, spec source %q", f.Encoding, f.Filename, f.SpecSource)
	}
}

func TestMissingFileIsReportedAsNotExist(t *testing.T) {
	setupOpen(t, fixedSpec)
	_, err := Open("nope.txt", Options{})
	if err == nil || !errors.Is(err, os.ErrNotExist) || !strings.HasPrefix(err.Error(), "文件不存在: ") {
		t.Fatalf("missing file: %v", err)
	}
	// A path that exists but cannot be read as a file is a different failure.
	_, err = Open(".", Options{})
	if err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("directory: %v, want an error that is not ErrNotExist", err)
	}
}
