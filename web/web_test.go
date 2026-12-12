package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cangyunye/structview-go/edit"
)

const (
	dataName  = "T2.333.2026.csv"
	fixedName = "prod.1.txt"
)

// t2Spec mirrors the sample T2 clearing file: implied-decimal amounts, enums
// with aliases, and a header and trailer declared as sidecars.
const t2Spec = `name: T2 清算文件
match: ["T2.*.csv"]
format: delimited
delimiter: "|"
fields:
  - {name: 商户号,   alias: MERCHANT_ID, type: str}
  - {name: 交易日期, alias: TXN_DATE,    type: date, fmt: "%Y%m%d"}
  - {name: 交易金额, alias: TXN_AMT,     type: dec,  scale: 2}
  - {name: 币种,     alias: CURRENCY,    type: enum, map: {CNY: 人民币, USD: 美元}}
  - {name: 状态,     alias: STATUS,      type: enum, map: {"00": 成功, "01": 待清算, "02": 失败}}
`

const t2Head = `name: 清算头
fields:
  - {name: 文件标识, alias: FILE_ID,       type: str}
  - {name: 总笔数,   alias: TOTAL_COUNT,  type: int}
  - {name: 总金额,   alias: TOTAL_AMOUNT, type: dec, scale: 2}
`

const t2Tail = `name: 清算尾
fields:
  - {name: 文件尾标识, alias: FILE_END,    type: str}
  - {name: 总笔数,     alias: TOTAL_COUNT, type: int}
  - {name: 总金额,     alias: TOTAL_AMT,   type: dec, scale: 2}
  - {name: 校验码,     alias: CHECK_CODE,  type: str}
`

const prodSpec = `name: PROD
match: ["prod*.txt"]
format: fixed
fields:
  - {name: PROD_CD, alias: 产品代码, type: str,   len: 8}
  - {name: PROD_NM, alias: 产品名称, type: str,   len: 12}
  - {name: RATE,    alias: 费率,     type: dec,   len: 7, scale: 5}
  - {name: EFF_DT,  alias: 生效日期, type: date,  len: 8, fmt: "%Y%m%d"}
  - {name: ST,      alias: 状态,     type: enum,  len: 1, map: {1: 正常, 0: 停售}}
`

// fixedFile has two 36-byte records. The names are ten bytes followed by two
// spaces, so a new name there must be padded the same way.
const fixedFile = "P0000001货币基A  0025000202601011\r\n" +
	"P0000002债券基B  0010000202602010\r\n"

// bodyLines are the body records of the T2 fixture: amounts as implied
// decimals, statuses covering all three enum keys.
var bodyLines = []string{
	"M00012345|20261001|10050|CNY|00",
	"M00067890|20261002|3150|CNY|01",
	"M00011111|20261003|1000|USD|02",
	"M00022222|20261004|2200|CNY|01",
	"M00033333|20261005|3300|CNY|02",
	"M00044444|20261006|4400|USD|00",
	"M00055555|20261007|5500|USD|01",
	"M00066666|20261008|6600|CNY|02",
}

// fixture is the T2 file as it sits on disk: CRLF, eight body records between
// a header and a trailer. replace swaps body records, counted from 0.
func fixture(replace map[int]string) string {
	var b bytes.Buffer
	b.WriteString("H|0001|142.00\r\n")
	for i, line := range bodyLines {
		if r, ok := replace[i]; ok {
			line = r
		}
		b.WriteString(line + "\r\n")
	}
	b.WriteString("T|8|121.50|A1B2C3D4\r\n")
	return b.String()
}

// statusAll is the fixture with the status of every body record set to s.
func statusAll(s string) string {
	repl := make(map[int]string, len(bodyLines))
	for i, line := range bodyLines {
		repl[i] = line[:len(line)-2] + s
	}
	return fixture(repl)
}

// writeFile writes content to name below dir, creating parent directories.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// setupWeb writes the T2 file, a fixed-length file, a spec-less file, and
// their specs into a temp directory and makes it the working directory, which
// is where spec lookup starts, as for sv read. It returns the server rooted
// there and the path of the T2 file.
func setupWeb(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		filepath.Join("specs", "t2.yaml"):      t2Spec,
		filepath.Join("specs", "t2.head.yaml"): t2Head,
		filepath.Join("specs", "t2.tail.yaml"): t2Tail,
		filepath.Join("specs", "prod.yaml"):    prodSpec,
		dataName:                               fixture(nil),
		fixedName:                              fixedFile,
		// Lines of different lengths so detection falls back to columns.
		"plain.txt": "a|b|c\r\nxx|yyy|zzzz\r\n",
	} {
		writeFile(t, dir, name, content)
	}
	t.Chdir(dir)
	return New(dir), filepath.Join(dir, dataName)
}

// call sends one request through the handler and returns the status and body.
func call(t *testing.T, s *Server, method, path string, body any) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != nil || method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// okJSON sends a request that must succeed and decodes its JSON answer into
// a zeroed out, so fields the answer omits never keep the value of an
// earlier call.
func okJSON(t *testing.T, s *Server, method, path string, body any, out any) {
	t.Helper()
	status, text := call(t, s, method, path, body)
	if status != http.StatusOK {
		t.Fatalf("%s %s = %d: %s", method, path, status, text)
	}
	v := reflect.ValueOf(out)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		t.Fatalf("out must be a pointer, got %T", out)
	}
	v.Elem().Set(reflect.Zero(v.Elem().Type()))
	if err := json.Unmarshal([]byte(text), out); err != nil {
		t.Fatalf("%s %s: not JSON (%v): %s", method, path, err, text)
	}
}

// refused sends a request that must fail and checks status and message.
func refused(t *testing.T, s *Server, method, path string, body any, status int, want ...string) errorOut {
	t.Helper()
	gotStatus, text := call(t, s, method, path, body)
	var out errorOut
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s %s = %d: not JSON (%v): %s", method, path, gotStatus, err, text)
	}
	if gotStatus != status {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, gotStatus, status, text)
	}
	for _, w := range want {
		if !strings.Contains(out.Error, w) {
			t.Errorf("%s %s: error %q does not mention %q", method, path, out.Error, w)
		}
	}
	return out
}

// assignment is one assignment in the shape the page sends it.
type assignment = map[string]any

func assign(selector, field, value string) assignment {
	return assignment{"selector": selector, "field": field, "column": 0, "value": value}
}

func edits(path, version string, assigns ...assignment) map[string]any {
	return map[string]any{"path": path, "version": version, "assignments": assigns}
}

func batch(path, version, selector, field, value string) map[string]any {
	return map[string]any{
		"path": path, "version": version, "selector": selector, "field": field, "column": 0, "value": value,
	}
}

func fileQuery(path string, extra ...string) string {
	q := url.Values{"path": {path}}
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	return "/api/file?" + q.Encode()
}

// currentVersion is the version token the server hands out for the file.
func currentVersion(t *testing.T, s *Server, path string) string {
	t.Helper()
	var f fileOut
	okJSON(t, s, "GET", fileQuery(path), nil, &f)
	return f.Version
}

// --- listing ---

func listQuery(path string) string {
	return "/api/list?" + url.Values{"path": {path}}.Encode()
}

func TestListReturnsTheEntriesOfADirectory(t *testing.T) {
	s, dataPath := setupWeb(t)
	root := filepath.Dir(dataPath)
	writeFile(t, root, ".hidden", "secret")
	writeFile(t, root, filepath.Join("data", "z.txt"), "x")
	writeFile(t, root, filepath.Join("data", "a.txt"), "yy")

	var out listingOut
	okJSON(t, s, "GET", listQuery(""), nil, &out)
	if out.Path != root || out.Rel != "" || !out.InRoot || out.Root != root {
		t.Errorf("listing the root: %+v", out)
	}
	if want := filepath.Dir(root); out.Parent != want {
		t.Errorf("above the root the parent is %q, want the absolute %q", out.Parent, want)
	}
	type entry struct {
		name string
		dir  bool
	}
	var got []entry
	for _, e := range out.Entries {
		got = append(got, entry{e.Name, e.Dir})
		if filepath.IsAbs(e.Path) {
			t.Errorf("%s is inside the root but named by the absolute path %q", e.Name, e.Path)
		}
		if e.Dir && e.Size != 0 {
			t.Errorf("%s is a directory with a size of %d", e.Name, e.Size)
		}
		if !e.Dir && e.Size == 0 {
			t.Errorf("%s is a file without a size", e.Name)
		}
		if _, err := time.Parse(time.RFC3339, e.Modified); err != nil {
			t.Errorf("%s: modified %q is not a time: %v", e.Name, e.Modified, err)
		}
	}
	// Directories first, each group in name order; the dot entry is left out.
	want := []entry{{"data", true}, {"specs", true}, {dataName, false}, {"plain.txt", false}, {fixedName, false}}
	if !reflect.DeepEqual(got, want) || out.Total != len(want) || out.Truncated {
		t.Errorf("entries %+v, total %d, truncated %v; want %+v", got, out.Total, out.Truncated, want)
	}

	okJSON(t, s, "GET", listQuery(filepath.Join("data", "a.txt", "..")), nil, &out)
	if out.Rel != "data" || out.Parent != "" || len(out.Entries) != 2 || out.Entries[0].Path != filepath.Join("data", "a.txt") {
		t.Errorf("listing data: %+v", out)
	}

	// Above the root the entries are named by absolute paths, and there is no
	// position relative to the root any more.
	okJSON(t, s, "GET", listQuery(".."), nil, &out)
	if out.InRoot || out.Rel != "" || out.Parent != filepath.Dir(filepath.Dir(root)) || len(out.Entries) == 0 {
		t.Errorf("listing above the root: %+v", out)
	}
	for _, e := range out.Entries {
		// The root itself is one of the entries up there, still named "".
		if !filepath.IsAbs(e.Path) && e.Path != "" {
			t.Errorf("above the root %s is named %q, which is not absolute", e.Name, e.Path)
		}
	}

	refused(t, s, "GET", listQuery(dataName), nil, http.StatusBadRequest, "不是目录")
	refused(t, s, "GET", listQuery(filepath.Join(root, "nope")), nil, http.StatusNotFound)

	page, err := static.ReadFile("static/index.html")
	if err != nil || !strings.Contains(string(page), "/api/list") {
		t.Errorf("the page does not ask for directory listings (%v)", err)
	}
}

func TestListCutsOffAtItsLimit(t *testing.T) {
	s, dataPath := setupWeb(t)
	old := maxListEntries
	maxListEntries = 3
	t.Cleanup(func() { maxListEntries = old })
	for i := 0; i < 5; i++ {
		writeFile(t, filepath.Dir(dataPath), fmt.Sprintf("f%d.txt", i), "x")
	}

	var out listingOut
	okJSON(t, s, "GET", listQuery(""), nil, &out)
	// One directory and eight files sit in the root.
	if out.Total != 9 || len(out.Entries) != 3 || !out.Truncated {
		t.Errorf("total %d, %d entries, truncated %v; want 9, 3, true", out.Total, len(out.Entries), out.Truncated)
	}
	if got := []string{out.Entries[0].Name, out.Entries[1].Name, out.Entries[2].Name}; !out.Entries[0].Dir || !reflect.DeepEqual(got, []string{"specs", dataName, "f0.txt"}) {
		t.Errorf("a cut-off listing keeps the directory and the first names: %+v", out.Entries)
	}
}

func TestBrowserCommands(t *testing.T) {
	old := osRelease
	t.Cleanup(func() { osRelease = old })
	page := "http://127.0.0.1:8765"

	osRelease = func() string { return "6.6.87.2-microsoft-standard-WSL2\n" }
	wsl, underWSL := browserCommands(page), isWSL()
	osRelease = func() string { return "6.8.0-50-generic\n" }
	linux, plainLinux := browserCommands(page), isWSL()

	if !underWSL || plainLinux {
		t.Errorf("isWSL() = %v under a WSL kernel, %v under a plain Linux one", underWSL, plainLinux)
	}
	switch runtime.GOOS {
	case "windows":
		if wsl[0][0] != "rundll32" || !reflect.DeepEqual(wsl, linux) {
			t.Errorf("on Windows: %+v / %+v", wsl, linux)
		}
	case "darwin":
		if wsl[0][0] != "open" || !reflect.DeepEqual(wsl, linux) {
			t.Errorf("on macOS: %+v / %+v", wsl, linux)
		}
	default:
		if want := [][]string{{"cmd.exe", "/c", "start", "", page}, {"xdg-open", page}}; !reflect.DeepEqual(wsl, want) {
			t.Errorf("under WSL: %+v, want %+v", wsl, want)
		}
		if want := [][]string{{"xdg-open", page}}; !reflect.DeepEqual(linux, want) {
			t.Errorf("on Linux: %+v, want %+v", linux, want)
		}
	}
}

// --- startup ---

// signalBuffer is a buffer that closes done once marker has been written.
type signalBuffer struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	marker string
	done   chan struct{}
	once   sync.Once
}

func newSignalBuffer(marker string) *signalBuffer {
	return &signalBuffer{marker: marker, done: make(chan struct{})}
}

func (b *signalBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.buf.Write(p)
	if strings.Contains(b.buf.String(), b.marker) {
		b.once.Do(func() { close(b.done) })
	}
	return n, err
}

func (b *signalBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestMainServesTheFileGivenOnTheCommandLine(t *testing.T) {
	_, dataPath := setupWeb(t)

	var srv *http.Server
	browserDone := make(chan string, 1)
	listen = func(s *http.Server, addr string) (net.Listener, error) {
		srv = s
		return net.Listen("tcp", addr)
	}
	openInBrowser = func(page string, _ io.Writer) { browserDone <- page }
	t.Cleanup(func() { listen, openInBrowser = netListen, openBrowser })

	stdout := newSignalBuffer("打开 ")
	var stderr bytes.Buffer
	exit := make(chan int, 1)
	go func() { exit <- Main([]string{"--addr", "127.0.0.1:0", "--open", dataPath}, stdout, &stderr) }()

	select {
	case <-stdout.done:
	case <-time.After(15 * time.Second):
		t.Fatal("sv-web did not print its address")
	}
	page := regexp.MustCompile(`http://\S+`).FindString(stdout.String())
	if page == "" {
		t.Fatalf("no address in the banner:\n%s", stdout.String())
	}

	// The page and the API answer over the real socket.
	res, err := http.Get(page)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "sv-web") {
		t.Fatalf("GET / = %d, %d bytes", res.StatusCode, len(body))
	}
	var startup startupOut
	if err := getJSON(page+"/api/startup", &startup); err != nil {
		t.Fatal(err)
	}
	if startup.Path != dataPath {
		t.Errorf("startup path = %q, want %q", startup.Path, dataPath)
	}
	var f fileOut
	if err := getJSON(page+fileQuery(dataPath), &f); err != nil {
		t.Fatal(err)
	}
	if f.RecordCount != 8 || f.Spec != "T2 清算文件" {
		t.Errorf("file = %d records, spec %q", f.RecordCount, f.Spec)
	}

	select {
	case opened := <-browserDone:
		if opened != page {
			t.Errorf("--open opened %q, want %q", opened, page)
		}
	case <-time.After(15 * time.Second):
		t.Error("--open did not open the browser")
	}

	// Closing the socket is how the server is stopped; Main then returns 0.
	srv.Close()
	select {
	case code := <-exit:
		if code != 0 {
			t.Errorf("exit code = %d, stderr:\n%s", code, stderr.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("sv-web did not stop after its socket was closed")
	}
	if msg := stderr.String(); msg != "" {
		t.Errorf("unexpected stderr:\n%s", msg)
	}
	banner := stdout.String()
	for _, want := range []string{"打开 " + page, "文件 " + dataPath, "spec T2 清算文件（自动匹配）", "Ctrl-C 退出"} {
		if !strings.Contains(banner, want) {
			t.Errorf("banner lacks %q:\n%s", want, banner)
		}
	}
}

func getJSON(u string, out any) error {
	res, err := http.Get(u)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("GET %s = %d", u, res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func TestPrepareChecksTheCommandLine(t *testing.T) {
	_, dataPath := setupWeb(t)
	cases := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"unknown flag", []string{"--nope"}, 2, "not defined"},
		{"two files", []string{dataName, fixedName}, 2, "一次只打开一个文件"},
		{"missing file", []string{"nope.csv"}, 1, "文件不存在"},
		{"missing root", []string{"--root", "no-such-dir"}, 1, "--root 不是可用目录"},
	}
	for _, c := range cases {
		var stderr bytes.Buffer
		if _, code := prepare(c.args, &stderr); code != c.code {
			t.Errorf("%s: code = %d, want %d: %s", c.name, code, c.code, stderr.String())
		}
		if !strings.Contains(stderr.String(), c.want) {
			t.Errorf("%s: stderr %q lacks %q", c.name, stderr.String(), c.want)
		}
	}

	var stderr bytes.Buffer
	l, code := prepare(nil, &stderr)
	if code != 0 || l.server.startPath != "" || l.specLine != "" || l.addr != defaultAddr || l.openPage {
		t.Fatalf("no arguments: code %d, start %q, addr %q, open %v", code, l.server.startPath, l.addr, l.openPage)
	}

	// A file is opened before the socket exists, so a bad one is reported now.
	l, code = prepare([]string{dataName}, &stderr)
	if code != 0 || l.server.startPath != dataPath || l.specLine != "  spec T2 清算文件（自动匹配）" {
		t.Fatalf("start file: code %d, start %q, %q", code, l.server.startPath, l.specLine)
	}
	l, code = prepare([]string{"plain.txt"}, &stderr)
	if code != 0 || !strings.Contains(l.specLine, "未匹配") {
		t.Fatalf("spec-less file: code %d, %q", code, l.specLine)
	}
}

func TestPrepareResolvesPathsAndSpecsFromRoot(t *testing.T) {
	dir := t.TempDir()
	// --root may be given while working somewhere else entirely.
	root := filepath.Join(dir, "data")
	for name, content := range map[string]string{
		filepath.Join("specs", "t2.yaml"):      t2Spec,
		filepath.Join("specs", "t2.head.yaml"): t2Head,
		filepath.Join("specs", "t2.tail.yaml"): t2Tail,
		dataName:                               fixture(nil),
	} {
		writeFile(t, root, name, content)
	}
	t.Chdir(dir)
	var stderr bytes.Buffer
	l, code := prepare([]string{"--root", root, "--addr", "127.0.0.1:9999", "--open", dataName}, &stderr)
	if code != 0 {
		t.Fatalf("code %d: %s", code, stderr.String())
	}
	want := filepath.Join(root, dataName)
	if l.server.startPath != want || l.server.root != root || l.addr != "127.0.0.1:9999" || !l.openPage {
		t.Fatalf("launch = start %q root %q addr %q open %v", l.server.startPath, l.server.root, l.addr, l.openPage)
	}
	// Specs are looked up below the root, exactly as sv read would from there.
	if !strings.Contains(l.specLine, "T2 清算文件") {
		t.Errorf("spec was not found below --root: %q", l.specLine)
	}
	// A relative path from the page means the same file.
	var f fileOut
	okJSON(t, l.server, "GET", fileQuery(dataName), nil, &f)
	if f.Path != want || f.RecordCount != 8 {
		t.Errorf("file = %q with %d records", f.Path, f.RecordCount)
	}
}

func TestMainReportsAnAddressInUse(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	var out, stderr bytes.Buffer
	if code := Main([]string{"--addr", taken.Addr().String()}, &out, &stderr); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "监听失败") || out.Len() != 0 {
		t.Errorf("stdout %q, stderr %q", out.String(), stderr.String())
	}
}

// --- page and guard ---

func TestPageIsServedForEveryRoute(t *testing.T) {
	s, dataPath := setupWeb(t)
	for _, path := range []string{"/", "/file?path=x", "/record/2?path=x", "/record/-1?path=x"} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") ||
			!strings.Contains(rec.Body.String(), "sv-web") {
			t.Errorf("GET %s = %d %q", path, rec.Code, rec.Header().Get("Content-Type"))
		}
		for header, want := range map[string]string{
			"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY",
		} {
			if got := rec.Header().Get(header); got != want {
				t.Errorf("GET %s: %s = %q, want %q", path, header, got, want)
			}
		}
	}
	var startup startupOut
	okJSON(t, s, "GET", "/api/startup", nil, &startup)
	if startup.Root != filepath.Dir(dataPath) || startup.Path != "" {
		t.Errorf("startup = %+v", startup)
	}
}

func TestGuardRefusesForeignSitesAndForms(t *testing.T) {
	s, _ := setupWeb(t)
	in := edits(dataName, "", assign("2", "交易金额", "100.00"))

	// A plain HTML form cannot send application/json.
	status, _ := callWith(t, s, "POST", "/api/preview", in, "Content-Type", "text/plain")
	if status != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain = %d, want 415", status)
	}
	// A page on another site is not allowed to read or write through the browser.
	for _, target := range []string{"/api/preview", "/api/save", fileQuery(dataName)} {
		method := "GET"
		if target == "/api/preview" || target == "/api/save" {
			method = "POST"
		}
		status, _ := callWith(t, s, method, target, in, "Origin", "http://evil.example")
		if status != http.StatusForbidden {
			t.Errorf("%s %s from another origin = %d, want 403", method, target, status)
		}
	}
	// The page's own origin passes the guard and reaches the handler.
	status, _ = callWith(t, s, "POST", "/api/preview", in, "Origin", "http://example.com")
	if status != http.StatusOK {
		t.Errorf("same origin = %d, want 200", status)
	}
	// Bodies are bounded, so a stray upload cannot exhaust memory.
	huge := edits(dataName, "", assign("2", "商户号", strings.Repeat("x", maxBody)))
	refused(t, s, "POST", "/api/preview", huge, http.StatusBadRequest, "请求体不是合法的 JSON")
	refused(t, s, "POST", "/api/preview", nil, http.StatusBadRequest, "请求体不是合法的 JSON")
	refused(t, s, "POST", "/api/preview", map[string]any{"assignments": []assignment{}},
		http.StatusBadRequest, "缺少文件路径")
}

// callWith is call with extra request headers.
func callWith(t *testing.T, s *Server, method, path string, body any, header, value string) (int, string) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(header, value)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// --- listing and record form ---

func TestFileListsHeaderBodyAndTrailer(t *testing.T) {
	s, dataPath := setupWeb(t)
	var f fileOut
	okJSON(t, s, "GET", fileQuery(dataPath), nil, &f)
	if f.Path != dataPath || f.Filename != dataName || f.Version != version([]byte(fixture(nil))) {
		t.Errorf("file identity = %q %q %q", f.Path, f.Filename, f.Version)
	}
	if f.Spec != "T2 清算文件" || !strings.Contains(f.SpecSource, "spec match:") {
		t.Errorf("spec = %q from %q", f.Spec, f.SpecSource)
	}
	if f.Format != "delimited" || f.FormatDesc != "变长分隔符 '|'" || f.Delimiter != "|" ||
		f.Encoding != "utf-8" || f.LineEndingLabel != "DOS(CRLF)" {
		t.Errorf("format = %q %q %q %q %q", f.Format, f.FormatDesc, f.Delimiter, f.Encoding, f.LineEndingLabel)
	}
	if f.RecordCount != 8 || f.TotalLines != 10 || f.Warnings == nil {
		t.Errorf("%d records, %d lines, warnings %v", f.RecordCount, f.TotalLines, f.Warnings)
	}
	wantNames := []string{"商户号", "交易日期", "交易金额", "币种", "状态"}
	for i, fd := range f.Fields {
		if fd.Name != wantNames[i] || fd.Alias == "" {
			t.Errorf("fields[%d] = %+v", i, fd)
		}
	}
	if opts := f.Fields[4].Options; len(opts) != 3 || opts[2] != (optionOut{Key: "02", Label: "失败"}) {
		t.Errorf("status options = %+v", opts)
	}

	if !f.HasHeader || f.HeaderLine != 1 || f.Header.Title != "文件头 · 清算头" ||
		len(f.Header.Fields) != 3 || f.Header.Fields[2].Value != "142.00" || f.Header.Fields[1].Alias != "TOTAL_COUNT" {
		t.Errorf("header = %+v", f.Header)
	}
	if !f.HasTrailer || f.TrailerLine != 10 || len(f.Trailer.Fields) != 4 || f.Trailer.Fields[3].Raw != "A1B2C3D4" {
		t.Errorf("trailer = %+v", f.Trailer)
	}
	if len(f.Records) != 8 {
		t.Fatalf("%d records listed", len(f.Records))
	}
	r := f.Records[1]
	if r.Record != 2 || r.Line != 3 || strings.Join(r.Values, ",") != "M00067890,2026-10-02,31.50,人民币,待清算" ||
		strings.Join(r.Raws, ",") != "M00067890,20261002,3150,CNY,01" {
		t.Errorf("record 2 = %+v", r)
	}

	// Pages are windows over the whole list.
	okJSON(t, s, "GET", fileQuery(dataPath, "offset", "6", "limit", "3"), nil, &f)
	if len(f.Records) != 2 || f.Records[0].Record != 7 || f.Records[1].Record != 8 || f.Offset != 6 || f.Limit != 3 {
		t.Errorf("last page = %+v", f.Records)
	}
	okJSON(t, s, "GET", fileQuery(dataPath, "offset", "99"), nil, &f)
	if len(f.Records) != 0 || f.RecordCount != 8 {
		t.Errorf("offset past the end listed %d records", len(f.Records))
	}
	for _, q := range []string{"limit=0", "limit=1001", "limit=x", "offset=-1"} {
		refused(t, s, "GET", "/api/file?path="+url.QueryEscape(dataPath)+"&"+q, nil, http.StatusBadRequest)
	}

	// A relative path is taken relative to the root.
	okJSON(t, s, "GET", fileQuery(dataName), nil, &f)
	if f.Path != dataPath {
		t.Errorf("relative path resolved to %q", f.Path)
	}
	refused(t, s, "GET", fileQuery(filepath.Join(filepath.Dir(dataPath), "nope.csv")), nil, http.StatusNotFound, "文件不存在")
	refused(t, s, "GET", fileQuery(""), nil, http.StatusBadRequest, "缺少文件路径")
}

func TestFileWithoutSpecFallsBackToColumns(t *testing.T) {
	s, _ := setupWeb(t)
	var f fileOut
	okJSON(t, s, "GET", fileQuery("plain.txt"), nil, &f)
	if f.Spec != "" || f.SpecSource != "" || f.RecordCount != 2 || f.HasHeader || f.HasTrailer {
		t.Errorf("spec-less file = spec %q from %q, %d records, header %v trailer %v",
			f.Spec, f.SpecSource, f.RecordCount, f.HasHeader, f.HasTrailer)
	}
	if len(f.Fields) != 3 || f.Fields[2].Name != "col3" || f.Records[1].Values[2] != "zzzz" {
		t.Errorf("columns = %+v, record 2 = %+v", f.Fields, f.Records[1])
	}
	// The columns are editable by their generated names.
	var res resultOut
	okJSON(t, s, "POST", "/api/save", edits("plain.txt", f.Version, assign("2", "col2", "B")), &res)
	if !res.Written || readFile(t, f.Path) != "a|b|c\r\nxx|B|zzzz\r\n" {
		t.Errorf("save = %+v, file %q", res, readFile(t, f.Path))
	}
}

func TestRecordFormDescribesHeaderBodyAndTrailer(t *testing.T) {
	s, dataPath := setupWeb(t)
	var rec recordDetail
	okJSON(t, s, "GET", "/api/record?path="+url.QueryEscape(dataPath)+"&n=2", nil, &rec)
	if rec.Part != "body" || rec.Record != 2 || rec.Line != 3 || rec.Label != edit.RecordLabel(edit.Body, 2) || len(rec.Fields) != 5 {
		t.Fatalf("record 2 = %+v", rec)
	}
	amt, status := rec.Fields[2], rec.Fields[4]
	if amt.Name != "交易金额" || amt.Alias != "TXN_AMT" || amt.Raw != "3150" || amt.Value != "31.50" ||
		amt.TypeDesc != "dec(2)" || !amt.Editable || !strings.Contains(amt.Hint, "scale=2") {
		t.Errorf("amount field = %+v", amt)
	}
	if status.Raw != "01" || status.Value != "待清算" || len(status.Options) != 3 ||
		!strings.Contains(status.Hint, "00=成功、01=待清算、02=失败") {
		t.Errorf("status field = %+v", status)
	}
	if h := rec.Fields[1].Hint; !strings.Contains(h, "%Y%m%d") || !strings.Contains(h, "YYYY-MM-DD") {
		t.Errorf("date hint = %q", h)
	}

	okJSON(t, s, "GET", "/api/record?path="+url.QueryEscape(dataPath)+"&n=0", nil, &rec)
	if rec.Part != "header" || rec.Line != 1 || rec.Label != "文件头" || len(rec.Fields) != 3 ||
		rec.Fields[1].Raw != "0001" || rec.Fields[1].Value != "1" || rec.Fields[2].Alias != "TOTAL_AMOUNT" {
		t.Errorf("header form = %+v", rec)
	}
	okJSON(t, s, "GET", "/api/record?path="+url.QueryEscape(dataPath)+"&n=-1", nil, &rec)
	if rec.Part != "trailer" || rec.Line != 10 || len(rec.Fields) != 4 || rec.Fields[3].Raw != "A1B2C3D4" {
		t.Errorf("trailer form = %+v", rec)
	}

	refused(t, s, "GET", "/api/record?path="+url.QueryEscape(dataName)+"&n=9", nil, http.StatusBadRequest, "记录 #9 不存在")
	refused(t, s, "GET", "/api/record?path="+url.QueryEscape(dataName)+"&n=x", nil, http.StatusBadRequest, "记录序号无效")
	// Header and trailer need their sidecars.
	refused(t, s, "GET", "/api/record?path=plain.txt&n=0", nil, http.StatusBadRequest, "文件头不可用")
	refused(t, s, "GET", "/api/record?path=plain.txt&n=-1", nil, http.StatusBadRequest, "文件尾不可用")
}

func TestRecordFormDescribesFixedFields(t *testing.T) {
	s, _ := setupWeb(t)
	var rec recordDetail
	okJSON(t, s, "GET", "/api/record?path="+fixedName+"&n=1", nil, &rec)
	if len(rec.Fields) != 5 {
		t.Fatalf("fields = %+v", rec.Fields)
	}
	name, rate, st := rec.Fields[1], rec.Fields[2], rec.Fields[4]
	// The raw value keeps its padding; the hint counts the bytes in use.
	if *name.Offset != 8 || *name.Length != 12 || name.Raw != "货币基A  " ||
		!strings.Contains(name.Hint, "定长 12B，当前 10B") {
		t.Errorf("name field = %+v", name)
	}
	if *rate.Offset != 20 || rate.Raw != "0025000" || rate.Value != "0.25000" || !strings.Contains(rate.Hint, "scale=5") {
		t.Errorf("rate field = %+v", rate)
	}
	if *st.Offset != 35 || *st.Length != 1 || len(st.Options) != 2 {
		t.Errorf("status field = %+v", st)
	}

	var f fileOut
	okJSON(t, s, "GET", fileQuery(fixedName), nil, &f)
	if f.Format != "fixed" || f.FormatDesc != "定长" || f.TotalLines != 2 || f.HasHeader {
		t.Errorf("fixed file = %+v", f)
	}
	if strings.Join(f.Records[1].Values, ",") != "P0000002,债券基B,0.10000,2026-02-01,停售" {
		t.Errorf("record 2 = %+v", f.Records[1])
	}
}

// --- preview ---

func TestPreviewReturnsTheDiffWithoutWriting(t *testing.T) {
	s, dataPath := setupWeb(t)
	before := fixture(nil)
	v := currentVersion(t, s, dataPath)

	var res resultOut
	okJSON(t, s, "POST", "/api/preview", edits(dataName, v,
		assign("2", "交易金额", "100.00"),
		assign("0", "总笔数", "8"),
		assign("-1", "总金额", "999.99"),
	), &res)
	if res.Written || !res.Changed || res.ChangedLines != 3 || res.TotalLines != 10 || res.Targets != 3 || res.Truncated ||
		len(res.Changes) != 3 || len(res.NoOps) != 0 || len(res.Failures) != 0 || len(res.Lines) != 3 {
		t.Fatalf("preview = %+v", res)
	}
	want := []changeOut{
		{Part: "body", Record: 2, Line: 3, FieldNo: 3, Field: "交易金额", Alias: "TXN_AMT",
			OldRaw: "3150", NewRaw: "10000", Old: "31.50", New: "100.00", Token: "10000"},
		{Part: "header", Record: 0, Line: 1, FieldNo: 2, Field: "总笔数", Alias: "TOTAL_COUNT",
			OldRaw: "0001", NewRaw: "8", Old: "1", New: "8", Token: "8"},
		{Part: "trailer", Record: -1, Line: 10, FieldNo: 3, Field: "总金额", Alias: "TOTAL_AMT",
			OldRaw: "121.50", NewRaw: "999.99", Old: "121.50", New: "999.99", Token: "999.99"},
	}
	for i := range want {
		if res.Changes[i] != want[i] {
			t.Errorf("changes[%d] = %+v, want %+v", i, res.Changes[i], want[i])
		}
	}
	wantLines := []lineOut{
		{Line: 1, Old: "H|0001|142.00", New: "H|8|142.00"},
		{Line: 3, Old: bodyLines[1], New: "M00067890|20261002|10000|CNY|01"},
		{Line: 10, Old: "T|8|121.50|A1B2C3D4", New: "T|8|999.99|A1B2C3D4"},
	}
	for i := range wantLines {
		if res.Lines[i] != wantLines[i] {
			t.Errorf("line %d = %+v, want %+v", wantLines[i].Line, res.Lines[i], wantLines[i])
		}
	}
	if got := readFile(t, dataPath); got != before {
		t.Fatalf("preview changed the file:\n%q", got)
	}

	// The same value is not a change.
	okJSON(t, s, "POST", "/api/preview", edits(dataName, v, assign("2", "交易金额", "31.50")), &res)
	if res.Changed || res.ChangedLines != 0 || len(res.Changes) != 0 || len(res.NoOps) != 1 || len(res.Lines) != 0 {
		t.Errorf("unchanged preview = %+v", res)
	}

	// A value with the delimiter is written as a quoted cell.
	okJSON(t, s, "POST", "/api/preview", edits(dataName, v, assign("2", "商户号", "A|B")), &res)
	if len(res.Changes) != 1 || res.Changes[0].NewRaw != "A|B" || res.Changes[0].Token != `"A|B"` ||
		res.Lines[0].New != `"A|B"|20261002|3150|CNY|01` {
		t.Errorf("quoted preview = %+v", res)
	}
}

func TestPreviewReportsFieldErrors(t *testing.T) {
	s, dataPath := setupWeb(t)
	v := currentVersion(t, s, dataPath)
	before := readFile(t, dataPath)

	// A value the field cannot hold is reported against that field, so the
	// form can mark the input it came from.
	out := refused(t, s, "POST", "/api/preview", edits(dataName, v, assign("2", "状态", "未知")), http.StatusBadRequest,
		`"未知" 不是 状态 的可选值`)
	if want := (failureOut{Part: "body", Record: 2, Line: 3, FieldNo: 5, Field: "状态", Message: out.Error}); len(out.Failures) != 1 || out.Failures[0] != want {
		t.Errorf("failures = %+v, want %+v", out.Failures, want)
	}
	out = refused(t, s, "POST", "/api/preview", edits(dataName, v, assign("0", "总笔数", "x")), http.StatusBadRequest)
	if want := (failureOut{Part: "header", Record: 0, Line: 1, FieldNo: 2, Field: "总笔数"}); len(out.Failures) != 1 ||
		out.Failures[0].Part != want.Part || out.Failures[0].Record != want.Record || out.Failures[0].Line != want.Line ||
		out.Failures[0].FieldNo != want.FieldNo || out.Failures[0].Field != want.Field {
		t.Errorf("header failure = %+v, want %+v", out.Failures, want)
	}
	refused(t, s, "POST", "/api/preview", edits(dataName, v, assign("2", "交易金额", "abc")), http.StatusBadRequest, "无法解析为数值")
	refused(t, s, "POST", "/api/preview", edits(dataName, v, assign("2", "没有这个字段", "x")), http.StatusBadRequest,
		`字段 "没有这个字段" 不存在`)
	refused(t, s, "POST", "/api/preview", edits(dataName, v, assign("9", "状态", "00")), http.StatusBadRequest, "记录 #9 不存在")
	refused(t, s, "POST", "/api/preview", edits(dataName, v, assign("0", "状态", "00")), http.StatusBadRequest, "不存在")
	refused(t, s, "POST", "/api/preview", edits(dataName, v), http.StatusBadRequest)
	refused(t, s, "POST", "/api/preview", edits("nope.csv", v, assign("2", "状态", "00")), http.StatusNotFound, "文件不存在")
	// A fixed field cannot grow.
	refused(t, s, "POST", "/api/preview", edits(fixedName, "", assign("1", "PROD_NM", "这是一个名字太长的产品")), http.StatusBadRequest,
		"超过字段长度 12 字节")

	// A record that cannot take the value fails the whole set and is named.
	if got := readFile(t, dataPath); got != before {
		t.Fatalf("a refused preview changed the file:\n%q", got)
	}
	broken := fixture(map[int]string{3: "M00022222|20261004|2200|CNY"})
	writeFile(t, filepath.Dir(dataPath), dataName, broken)
	out = refused(t, s, "POST", "/api/preview", edits(dataName, "", assign("*", "状态", "00")), http.StatusBadRequest, "整次未修改")
	if len(out.Failures) != 1 || out.Failures[0] != (failureOut{
		Part: "body", Record: 4, Line: 5, FieldNo: 5, Field: "状态", Message: "该行只有 4 列，无法定位第 5 列",
	}) {
		t.Errorf("failures = %+v", out.Failures)
	}
	if got := readFile(t, dataPath); got != broken {
		t.Fatalf("a refused preview changed the file:\n%q", got)
	}
}

func TestPreviewDescribesFixedPadding(t *testing.T) {
	s, _ := setupWeb(t)
	v := currentVersion(t, s, fixedName)
	var res resultOut
	okJSON(t, s, "POST", "/api/preview", edits(fixedName, v,
		assign("1", "RATE", "0.5"), assign("2", "PROD_NM", "现金宝"), assign("2", "ST", "正常"),
	), &res)
	if len(res.Changes) != 3 || res.ChangedLines != 2 {
		t.Fatalf("preview = %+v", res)
	}
	if c := res.Changes[0]; c.NewRaw != "0050000" || c.Old != "0.25000" || c.New != "0.50000" || c.Pad != "左补 0 至 7B" || c.Token != "" {
		t.Errorf("rate = %+v", c)
	}
	if c := res.Changes[1]; c.OldRaw != "债券基B  " || c.NewRaw != "现金宝   " || c.Pad != "右补空格至 12B" {
		t.Errorf("name = %+v", c)
	}
	if c := res.Changes[2]; c.OldRaw != "0" || c.NewRaw != "1" || c.Old != "停售" || c.New != "正常" {
		t.Errorf("status = %+v", c)
	}
	// Spaces show as middle dots, and every line keeps its length.
	wantLines := []lineOut{
		{Line: 1, Old: "P0000001货币基A··0025000202601011", New: "P0000001货币基A··0050000202601011"},
		{Line: 2, Old: "P0000002债券基B··0010000202602010", New: "P0000002现金宝···0010000202602011"},
	}
	if len(res.Lines) != 2 {
		t.Fatalf("line previews = %+v", res.Lines)
	}
	for i := range wantLines {
		if res.Lines[i] != wantLines[i] {
			t.Errorf("line preview %d = %+v, want %+v", i, res.Lines[i], wantLines[i])
		}
	}
	if got := readFile(t, fixedName); got != fixedFile {
		t.Fatalf("preview changed the file:\n%q", got)
	}
}

// --- save ---

func TestSaveWritesAtomicallyAndSurvivesReload(t *testing.T) {
	s, dataPath := setupWeb(t)
	old := currentVersion(t, s, dataPath)

	var res resultOut
	okJSON(t, s, "POST", "/api/save", edits(dataName, old, assign("2", "交易金额", "100.00")), &res)
	want := fixture(map[int]string{1: "M00067890|20261002|10000|CNY|01"})
	if !res.Written || !res.Changed || res.ChangedLines != 1 || res.Version != version([]byte(want)) || res.Version == old {
		t.Fatalf("save = %+v", res)
	}
	// Only the target line changed; its CRLF and every other byte stayed.
	if got := readFile(t, dataPath); got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(dataPath), ".sv-edit-*")); len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}

	// Reloading shows the new content and the new version.
	var f fileOut
	okJSON(t, s, "GET", fileQuery(dataPath), nil, &f)
	if f.Version != res.Version || f.Records[1].Values[2] != "100.00" || f.Records[1].Raws[2] != "10000" {
		t.Errorf("after reload: version %q, record 2 = %+v", f.Version, f.Records[1])
	}

	// A page still holding the old version cannot overwrite what it never saw.
	refused(t, s, "POST", "/api/save", edits(dataName, old, assign("3", "交易金额", "1.00")), http.StatusConflict, "被修改")
	if got := readFile(t, dataPath); got != want {
		t.Fatalf("a stale save changed the file:\n%q", got)
	}
	refused(t, s, "POST", "/api/preview", edits(dataName, old, assign("3", "交易金额", "1.00")), http.StatusConflict)

	// Saving what is already there writes nothing.
	okJSON(t, s, "POST", "/api/save", edits(dataName, res.Version, assign("2", "交易金额", "100.00")), &res)
	if res.Written || res.Changed || res.Version != "" || len(res.NoOps) != 1 {
		t.Errorf("no-change save = %+v", res)
	}
	if got := readFile(t, dataPath); got != want {
		t.Fatalf("a no-change save changed the file:\n%q", got)
	}
}

func TestSaveRefusesWhatItCannotWrite(t *testing.T) {
	s, dataPath := setupWeb(t)
	v := currentVersion(t, s, dataPath)

	// Validation runs again on save, so nothing reaches the file.
	refused(t, s, "POST", "/api/save", edits(dataName, v, assign("2", "状态", "未知")), http.StatusBadRequest, "不是 状态 的可选值")
	if got := readFile(t, dataPath); got != fixture(nil) {
		t.Fatalf("a refused save changed the file:\n%q", got)
	}

	// A read-only file is reported, not replaced, and no temp file is left.
	if os.Geteuid() == 0 {
		t.Skip("root ignores the read-only permission bit")
	}
	if err := os.Chmod(dataPath, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dataPath, 0o644) })
	refused(t, s, "POST", "/api/save", edits(dataName, v, assign("2", "状态", "00")), http.StatusInternalServerError, "无法写入")
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(dataPath), ".sv-edit-*")); len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

// --- batch ---

func TestBatchPreviewCountsTheTargets(t *testing.T) {
	s, dataPath := setupWeb(t)
	before := readFile(t, dataPath)
	v := currentVersion(t, s, dataPath)
	cases := []struct {
		selector     string
		targets      int
		changedNoops [2]int
	}{
		{"*", 8, [2]int{6, 2}},
		{"1-3", 3, [2]int{2, 1}},
		{"2-4", 3, [2]int{3, 0}},
		{"1,6", 2, [2]int{0, 2}},
	}
	for _, c := range cases {
		var res resultOut
		okJSON(t, s, "POST", "/api/batch/preview", batch(dataName, v, c.selector, "状态", "00"), &res)
		if res.Targets != c.targets || res.ChangedLines != c.changedNoops[0] || len(res.Changes) != c.changedNoops[0] ||
			len(res.NoOps) != c.changedNoops[1] || len(res.Failures) != 0 || res.Written {
			t.Errorf("%s: %d targets, %d changes, %d no-ops, %d failures", c.selector,
				res.Targets, len(res.Changes), len(res.NoOps), len(res.Failures))
		}
		if res.Targets != len(res.Changes)+len(res.NoOps)+len(res.Failures) {
			t.Errorf("%s: %d targets do not add up", c.selector, res.Targets)
		}
	}
	if got := readFile(t, dataPath); got != before {
		t.Fatal("batch preview changed the file")
	}

	refused(t, s, "POST", "/api/batch/preview", batch(dataName, v, "9", "状态", "00"), http.StatusBadRequest, "记录 #9 不存在")
	refused(t, s, "POST", "/api/batch/preview", batch(dataName, v, "*", "状态", "未知"), http.StatusBadRequest, "不是 状态 的可选值")
	refused(t, s, "POST", "/api/batch/preview", batch(dataName, v, "*", "没有这个字段", "00"), http.StatusBadRequest, "不存在")
}

func TestBatchListsRecordsThatCannotTakeTheValue(t *testing.T) {
	s, dataPath := setupWeb(t)
	broken := fixture(map[int]string{3: "M00022222|20261004|2200|CNY"})
	writeFile(t, filepath.Dir(dataPath), dataName, broken)

	// Counting is the point of the preview, so failures are listed, not raised.
	var res resultOut
	okJSON(t, s, "POST", "/api/batch/preview", batch(dataName, "", "*", "状态", "00"), &res)
	if res.Targets != 8 || res.ChangedLines != 5 || len(res.Changes) != 5 || len(res.NoOps) != 2 {
		t.Fatalf("batch preview = %d targets, %d changed, %d no-ops", res.Targets, len(res.Changes), len(res.NoOps))
	}
	want := []failureOut{{Part: "body", Record: 4, Line: 5, FieldNo: 5, Field: "状态", Message: "该行只有 4 列，无法定位第 5 列"}}
	if len(res.Failures) != 1 || res.Failures[0] != want[0] {
		t.Errorf("failures = %+v, want %+v", res.Failures, want)
	}
	if res.Targets != len(res.Changes)+len(res.NoOps)+len(res.Failures) {
		t.Errorf("targets %d do not add up", res.Targets)
	}

	// Applying the batch is all or nothing.
	refused(t, s, "POST", "/api/save", edits(dataName, "", assign("*", "状态", "00")), http.StatusBadRequest, "整次未修改")
	if got := readFile(t, dataPath); got != broken {
		t.Fatalf("a failed batch changed the file:\n%q", got)
	}
}

func TestBatchSaveRewritesOnlyBodyRecords(t *testing.T) {
	s, dataPath := setupWeb(t)
	v := currentVersion(t, s, dataPath)
	var res resultOut
	okJSON(t, s, "POST", "/api/save", edits(dataName, v, assign("2-5", "状态", "成功")), &res)
	if !res.Written || res.ChangedLines != 4 || len(res.NoOps) != 0 {
		t.Fatalf("batch save = %+v", res)
	}
	// The header, the trailer, and the records outside the range keep their bytes.
	want := fixture(map[int]string{
		1: "M00067890|20261002|3150|CNY|00",
		2: "M00011111|20261003|1000|USD|00",
		3: "M00022222|20261004|2200|CNY|00",
		4: "M00033333|20261005|3300|CNY|00",
	})
	if got := readFile(t, dataPath); got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}

	// A range write of one value over every record; records already holding
	// it are reported but not rewritten.
	v = currentVersion(t, s, dataPath)
	okJSON(t, s, "POST", "/api/save", edits(dataName, v, assign("*", "状态", "00")), &res)
	if !res.Written || res.ChangedLines != 2 || len(res.NoOps) != 6 {
		t.Fatalf("batch save = %+v", res)
	}
	if got := readFile(t, dataPath); got != statusAll("00") {
		t.Fatalf("file = %q", got)
	}
}

func TestLongBatchesAreTruncatedNotDropped(t *testing.T) {
	s, dataPath := setupWeb(t)
	// Three hundred body records between the header and the trailer the T2
	// spec declares.
	const name = "T2.999.2026.csv"
	var b strings.Builder
	b.WriteString("H|0001|142.00\r\n")
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "M%08d|20261001|1000|CNY|01\r\n", i)
	}
	b.WriteString("T|8|121.50|A1B2C3D4\r\n")
	writeFile(t, filepath.Dir(dataPath), name, b.String())
	v := currentVersion(t, s, name)

	// The line pairs are capped and the answer says so; the change list is not.
	var res resultOut
	okJSON(t, s, "POST", "/api/batch/preview", batch(name, v, "*", "状态", "00"), &res)
	if res.Targets != 300 || res.ChangedLines != 300 || len(res.Changes) != 300 || !res.Truncated ||
		len(res.Lines) != maxLinePairs || res.Lines[0].Line != 2 {
		t.Fatalf("long batch = %d targets, %d changes, %d line pairs, truncated %v",
			res.Targets, len(res.Changes), len(res.Lines), res.Truncated)
	}
	okJSON(t, s, "POST", "/api/save", edits(name, v, assign("*", "状态", "00")), &res)
	if !res.Written || res.ChangedLines != 300 || len(res.Changes) != 300 || res.Version == "" {
		t.Fatalf("long save = written %v, %d changes", res.Written, len(res.Changes))
	}
	if got := readFile(t, filepath.Join(filepath.Dir(dataPath), name)); strings.Count(got, "|CNY|00\r\n") != 300 {
		t.Errorf("%d of 300 records were rewritten", strings.Count(got, "|CNY|00\r\n"))
	}
}

// TestPageScriptIsBalanced guards the embedded script against the mistakes a
// Go build cannot see. A real parse needs a JS engine, so this checks that
// brackets balance outside strings and comments; a stray parenthesis would
// otherwise only show up as a blank page.
func TestPageScriptIsBalanced(t *testing.T) {
	page, err := static.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	start := bytes.Index(page, []byte("<script>"))
	end := bytes.Index(page, []byte("</script>"))
	if start < 0 || end < start {
		t.Fatal("the page has no script block")
	}
	script := page[start+len("<script>") : end]
	if where := unbalancedScript(script); where >= 0 {
		t.Fatalf("brackets do not balance at offset %d:\n%s", where, script[max(where-120, 0):min(where+1, len(script))])
	}

	// The check is only worth having if it sees what a browser would reject,
	// and nothing else.
	for _, bad := range []string{"f(1));", "if (x { y(); }", "el('a', 'b'}", "s = 'open", "s = 'a\\'; f("} {
		if unbalancedScript([]byte(bad)) < 0 {
			t.Errorf("unbalancedScript(%q) did not notice the problem", bad)
		}
	}
	for _, good := range []string{
		"f(g(1), [2, {a: '}'}]); // ) comment\n/* ( */ h();",
		"const re = /^\\/record\\/(-?\\d+)$/; // it's fine\nlet t = `a ${x} ( b`;",
		"el('span', {text: '（含;分号|竖线）'});",
	} {
		if where := unbalancedScript([]byte(good)); where >= 0 {
			t.Errorf("unbalancedScript(%q) reported offset %d", good, where)
		}
	}
}

// unbalancedScript returns the offset of the first bracket that does not
// match, or of an unterminated string or comment, or -1 when all is well.
func unbalancedScript(script []byte) int {
	var stack []byte
	closing := map[byte]byte{')': '(', ']': '[', '}': '{'}
	for i := 0; i < len(script); i++ {
		switch c := script[i]; c {
		case '\x27', '"', '\x60': // ' " `
			for i++; i < len(script) && script[i] != c; i++ {
				if script[i] == '\\' {
					i++
				}
			}
			if i >= len(script) {
				return len(script) - 1
			}
		case '/':
			switch {
			case i+1 < len(script) && script[i+1] == '/':
				for i < len(script) && script[i] != '\n' {
					i++
				}
			case i+1 < len(script) && script[i+1] == '*':
				end := bytes.Index(script[i:], []byte("*/"))
				if end < 0 {
					return i
				}
				i += end + 1
			}
		case '(', '[', '{':
			stack = append(stack, c)
		case ')', ']', '}':
			if len(stack) == 0 || stack[len(stack)-1] != closing[c] {
				return i
			}
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) != 0 {
		return len(script)
	}
	return -1
}
