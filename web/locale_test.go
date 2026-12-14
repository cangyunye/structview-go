package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// GBK bytes for the directory 备份 and the file 对账.csv in it, as a legacy
// tool on a GBK-locale machine would have made them.
const (
	gbkDir  = "\xb1\xb8\xb7\xdd"
	gbkFile = "\xb6\xd4\xd5\xcb.csv"
)

// TestListingUnderGBKLocale browses a directory whose names are GBK bytes and
// opens what it lists by the text path the page would send back.
func TestListingUnderGBKLocale(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Windows file name is UTF-16; there are no GBK bytes to give it")
	}
	t.Setenv("SV_IOENCODING", "")
	t.Setenv("LC_ALL", "zh_CN.GBK")

	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, gbkDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, gbkDir, gbkFile), []byte("a|b\n1|234\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(root)

	listing := get(t, s.list, "/api/list?path="+url.QueryEscape("备份"))
	for _, want := range []string{`"name":"对账.csv"`, `"path":"备份/对账.csv"`, `"rel":"备份"`} {
		if !strings.Contains(listing, want) {
			t.Fatalf("listing has no %s:\n%s", want, listing)
		}
	}

	file := get(t, s.file, "/api/file?path="+url.QueryEscape("备份/对账.csv"))
	for _, want := range []string{`"filename":"对账.csv"`, `"record_count":2`} {
		if !strings.Contains(file, want) {
			t.Fatalf("/api/file has no %s:\n%s", want, file)
		}
	}
}

func get(t *testing.T, h func(http.ResponseWriter, *http.Request), target string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", target, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}
