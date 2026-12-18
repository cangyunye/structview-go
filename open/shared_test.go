package open

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupSharedSpecs(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		filepath.Join("specs", "a.yaml"): "name: A\nmatch: [\"A.*.csv\"]\nformat: delimited\ndelimiter: \"|\"\nfields: [{name: a, type: str}, {name: b, type: str}]\n",
		filepath.Join("specs", "b.yaml"): "name: B\nmatch: [\"B.*.csv\"]\nformat: delimited\ndelimiter: \"|\"\nfields: [{name: a, type: str}, {name: b, type: str}]\n",
		"A.1.csv":                        "x|y\n",
		"B.1.csv":                        "x|y\n",
		"unknown.csv":                    "x|y\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	return dir
}

func TestOpenSharedRequiresOneProtocol(t *testing.T) {
	dir := setupSharedSpecs(t)
	_, _, err := OpenShared(filepath.Join(dir, "A.1.csv"), filepath.Join(dir, "B.1.csv"), Options{})
	if err == nil || !strings.Contains(err.Error(), "两侧自动识别协议不同") {
		t.Fatalf("different auto specs err = %v", err)
	}
}

func TestOpenSharedUsesSingleMatchedSpecForBoth(t *testing.T) {
	dir := setupSharedSpecs(t)
	left, right, err := OpenShared(filepath.Join(dir, "A.1.csv"), filepath.Join(dir, "unknown.csv"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if left.Spec == nil || right.Spec == nil || left.Spec.Name != "A" || right.Spec.Name != "A" {
		t.Fatalf("shared specs = %v / %v, want both A", left.Spec, right.Spec)
	}
}
func TestOpenSharedExplicitProtoWins(t *testing.T) {
	dir := setupSharedSpecs(t)
	left, right, err := OpenShared(filepath.Join(dir, "A.1.csv"), filepath.Join(dir, "B.1.csv"), Options{
		Proto: filepath.Join(dir, "specs", "a.yaml"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if left.Spec.Name != "A" || right.Spec.Name != "A" {
		t.Fatalf("explicit shared proto = %q / %q, want both A", left.Spec.Name, right.Spec.Name)
	}
	if right.SpecSource == "" {
		t.Fatal("right spec source should name the explicit proto")
	}
}

func TestOpenSharedGenericFallbackWarnsBothSides(t *testing.T) {
	dir := t.TempDir()
	lp, rp := filepath.Join(dir, "one.dat"), filepath.Join(dir, "two.dat")
	for _, p := range []string{lp, rp} {
		if err := os.WriteFile(p, []byte("a|b\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	left, right, err := OpenShared(lp, rp, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if left.Spec != nil || right.Spec != nil || !left.Generic || !right.Generic {
		t.Fatalf("generic fallback specs = %v / %v", left.Spec, right.Spec)
	}
	for _, f := range []*File{left, right} {
		found := false
		for _, w := range f.Res.Warnings {
			if strings.Contains(w, "兜底解析") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s generic fallback warning missing: %#v", f.Filename, f.Res.Warnings)
		}
	}
}
