package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		pattern, name string
		want          bool
	}{
		{"T1.111.*.csv", "T1.111.2020.csv", true},
		{"T1.111.*.csv", "T1.112.2020.csv", false},
		{"a?.txt", "ab.txt", true},
		{"a?.txt", "abc.txt", false},
		{"[!a]*.txt", "b.txt", true},
		{"[!a]*.txt", "a.txt", false},
	}
	for _, tc := range cases {
		if got := MatchGlob(tc.pattern, tc.name); got != tc.want {
			t.Fatalf("MatchGlob(%q,%q)=%v want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
}

func TestLoadSpecDelimitedAndEnumKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "t.yaml")
	writeFile(t, path, `name: T1
match: ["T1.*.csv"]
format: delimited
encoding: gbk
delimiter: "|"
fields:
  - {name: 状态, type: enum, map: {"00": 成功, "01": 失败}}
  - {name: 金额, type: dec, scale: 2}
`)
	s, err := LoadSpec(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "T1" || s.Format != "delimited" || s.Delimiter != "|" {
		t.Fatalf("unexpected spec: %+v", s)
	}
	if got := s.Fields[0].Map["00"]; got != "成功" {
		t.Fatalf("enum map 00 = %q", got)
	}
	if len(s.Fields[0].MapOrder) != 2 || s.Fields[0].MapOrder[0] != "00" {
		t.Fatalf("map order = %#v", s.Fields[0].MapOrder)
	}
	if s.Fields[1].Scale == nil || *s.Fields[1].Scale != 2 {
		t.Fatalf("scale = %#v", s.Fields[1].Scale)
	}
	if s.Quote == nil || *s.Quote != `"` {
		t.Fatalf("default quote = %#v", s.Quote)
	}
}

func TestLoadSpecAlias(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.yaml")
	writeFile(t, path, `format: delimited
delimiter: "|"
fields:
  - {name: PROD_CD, alias: 产品代码, type: str}
  - {name: RATE, alias: "  费率  ", type: dec, scale: 2}
`)
	s, err := LoadSpec(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Fields[0].Alias != "产品代码" {
		t.Fatalf("alias = %q", s.Fields[0].Alias)
	}
	if s.Fields[1].Alias != "费率" {
		t.Fatalf("alias should be trimmed, got %q", s.Fields[1].Alias)
	}
}

func TestLoadSpecAliasMustBeScalar(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	writeFile(t, path, "format: delimited\ndelimiter: \"|\"\nfields:\n  - {name: A, alias: {zh: 甲}, type: str}\n")
	if _, err := LoadSpec(path); err == nil || !strings.Contains(err.Error(), "alias") {
		t.Fatalf("expected alias scalar error, got %v", err)
	}
}

func TestSidecarAlias(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "t.yaml")
	writeFile(t, main, "format: delimited\ndelimiter: \"|\"\nfields:\n  - {name: A, type: str}\n")
	writeFile(t, filepath.Join(dir, "t.head.yaml"), "fields:\n  - {name: H, alias: 头部字段, type: str}\n")
	s, err := LoadSpec(main)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.HeaderFields) != 1 || s.HeaderFields[0].Alias != "头部字段" {
		t.Fatalf("header alias not parsed: %#v", s.HeaderFields)
	}
}

func TestLoadSpecFixedRequiresLen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	writeFile(t, path, "format: fixed\nfields:\n  - {name: A, type: str}\n")
	if _, err := LoadSpec(path); err == nil || !strings.Contains(err.Error(), "len") {
		t.Fatalf("expected len error, got %v", err)
	}
}

func TestLoadSpecRecordLenMismatchWarning(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.yaml")
	writeFile(t, path, "format: fixed\nrecord_len: 10\nfields:\n  - {name: A, type: str, len: 4}\n")
	s, err := LoadSpec(path)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range s.Warnings {
		if strings.Contains(w, "≠") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected record_len warning, got %#v", s.Warnings)
	}
}

func TestLoadSpecAllowShort(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.yaml")
	writeFile(t, path, "format: fixed\nallow_short: true\nfields:\n  - {name: A, type: str, len: 4}\n")
	s, err := LoadSpec(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.AllowShort {
		t.Fatal("allow_short not parsed")
	}
}

func TestLoadSpecAllowShortMustBeBool(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.yaml")
	writeFile(t, path, "format: fixed\nallow_short: maybe\nfields:\n  - {name: A, type: str, len: 4}\n")
	if _, err := LoadSpec(path); err == nil || !strings.Contains(err.Error(), "true/false") {
		t.Fatalf("expected bool error, got %v", err)
	}
}

func TestLoadSpecAllowShortOnlyFixed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "d.yaml")
	writeFile(t, path, "format: delimited\ndelimiter: \"|\"\nallow_short: true\nfields:\n  - {name: A, type: str}\n")
	s, err := LoadSpec(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.Warnings, " "), "allow_short") {
		t.Fatalf("warnings = %#v", s.Warnings)
	}
}

func TestSidecarMappingAndList(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "t.yaml")
	writeFile(t, main, "format: delimited\ndelimiter: \"|\"\nfields:\n  - {name: A, type: str}\n")
	writeFile(t, filepath.Join(dir, "t.head.yaml"), "name: 清算头\nfields:\n  - {name: H, type: str}\n")
	writeFile(t, filepath.Join(dir, "t.tail.yaml"), "- {name: T, type: int}\n")
	s, err := LoadSpec(main)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.HeaderFields) != 1 || s.HeaderName != "清算头" {
		t.Fatalf("header = %#v name=%q", s.HeaderFields, s.HeaderName)
	}
	if len(s.TailFields) != 1 || s.TailName != "" {
		t.Fatalf("tail = %#v name=%q", s.TailFields, s.TailName)
	}
}

func TestFindSpecSkipsInvalidAndSidecars(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.yaml"), "format: delimited\ndelimiter: \"|\"\nmatch: [\"T1.*.csv\"]\nfields:\n  - {name: A, type: str}\n")
	writeFile(t, filepath.Join(dir, "b.yaml"), "format: fixed\n")
	writeFile(t, filepath.Join(dir, "x.head.yaml"), "format: delimited\ndelimiter: \"|\"\nfields:\n  - {name: H, type: str}\n")
	s, notes := FindSpec("T1.111.2020.csv", []string{dir})
	if s == nil {
		t.Fatalf("expected match, notes=%#v", notes)
	}
	if _, notes := FindSpec("other.txt", []string{dir}); len(notes) == 0 {
		t.Fatalf("expected invalid spec note, got %#v", notes)
	}
	// A directory containing only a sidecar must not produce a spec.
	only := t.TempDir()
	writeFile(t, filepath.Join(only, "x.head.yaml"), "fields:\n  - {name: H, type: str}\n")
	if s, _ := FindSpec("x.head.yaml", []string{only}); s != nil {
		t.Fatalf("sidecar should not be a standalone spec: %+v", s)
	}
}

func TestJSONFormatRejected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "j.yaml")
	writeFile(t, path, "format: json\n")
	if _, err := LoadSpec(path); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("expected JSON rejection, got %v", err)
	}
}
