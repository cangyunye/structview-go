package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeConfig(t *testing.T, base, content string) {
	t.Helper()
	dir := filepath.Join(base, ".structview")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMissingUsesDefaults(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.SpecsDir) != 2 || cfg.SpecsDir[0] != "specs" {
		t.Fatalf("defaults = %#v", cfg.SpecsDir)
	}
}

func TestLoadStringSpecsDirAndOverrides(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "specs_dir: my-specs\noverrides:\n  - {glob: \"T1.*.csv\", spec: specs/t1.yaml}\n")
	cfg, err := Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.SpecsDir) != 1 || cfg.SpecsDir[0] != "my-specs" {
		t.Fatalf("specs_dir = %#v", cfg.SpecsDir)
	}
	if len(cfg.Overrides) != 1 || cfg.Overrides[0].Glob != "T1.*.csv" {
		t.Fatalf("overrides = %#v", cfg.Overrides)
	}
	dirs := cfg.SearchDirs(base)
	if len(dirs) != 1 || dirs[0] != filepath.Join(base, "my-specs") {
		t.Fatalf("search dirs = %#v", dirs)
	}
}

func TestLoadEmptyStringSpecsDirFallsBack(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "specs_dir: \"\"\n")
	cfg, err := Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.SpecsDir) != 2 {
		t.Fatalf("expected defaults, got %#v", cfg.SpecsDir)
	}
}

func TestSearchDirsAbsolute(t *testing.T) {
	base := t.TempDir()
	abs := t.TempDir()
	cfg := &Config{SpecsDir: []string{abs}}
	dirs := cfg.SearchDirs(base)
	if dirs[0] != filepath.Clean(abs) {
		t.Fatalf("absolute dir = %q", dirs[0])
	}
}

func TestFindBaseWalksUpFromExecutable(t *testing.T) {
	root := t.TempDir()
	writeConfig(t, root, "specs_dir: specs\n")
	cwd := t.TempDir()
	exe := filepath.Join(root, "bin", "sv")
	if got := FindBase(exe, cwd); got != root {
		t.Fatalf("FindBase = %q want %q", got, root)
	}
}

func TestFindBaseUsesSpecsDirWithoutConfig(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "specs"), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	exe := filepath.Join(root, "sv")
	if got := FindBase(exe, cwd); got != root {
		t.Fatalf("FindBase = %q want %q", got, root)
	}
}

func TestFindBaseFallsBackToCwd(t *testing.T) {
	isolated := t.TempDir()
	cwd := t.TempDir()
	exe := filepath.Join(isolated, "nested", "sv")
	if got := FindBase(exe, cwd); got != cwd {
		t.Fatalf("FindBase = %q want cwd %q", got, cwd)
	}
}
