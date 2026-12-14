// Package web serves sv-web, a personal single-file editor in the browser.
// It reuses the edit engine for validation, previews, and the atomic
// write-back, so the page can never write something `sv edit` would refuse.
// The sv binary does not import this package and stays free of net/http.
//
// This is a local testing tool, not a hardened service: there is no login, no
// path restriction, and no audit log. It binds to 127.0.0.1 by default so it
// is not exposed by accident.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cangyunye/structview-go/edit"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/open"
	"github.com/cangyunye/structview-go/render"
	"github.com/cangyunye/structview-go/spec"
	"github.com/cangyunye/structview-go/termenc"
)

//go:embed static/index.html
var static embed.FS

const defaultAddr = "127.0.0.1:8765"

const (
	defaultLimit = 200  // records per page of the list
	maxLimit     = 1000 // largest page a client may ask for
	maxRows      = 1000 // changes or failures returned by one request
	maxLinePairs = 200  // old/new line pairs returned by one preview
	maxBody      = 4 << 20
)

// maxListEntries is the largest number of entries one directory listing
// returns. It is a variable so the tests can exercise the cut-off.
var maxListEntries = 2000

// listen binds addr for srv. sv-web never stops its server by itself, so the
// tests replace it to capture the http.Server and close it when done.
func netListen(_ *http.Server, addr string) (net.Listener, error) {
	return net.Listen("tcp", addr)
}

var listen = netListen

// openInBrowser is openBrowser; the tests replace it so they can run --open
// without starting a real browser.
var openInBrowser = openBrowser

// launch is the command line after every check that can fail before a socket
// is opened.
type launch struct {
	server   *Server
	addr     string
	specLine string // banner line naming the spec of the start file
	openPage bool
}

// Main runs sv-web and returns the process exit code: 2 for a usage error, 1
// for a file or address that cannot be opened, 0 when the server was stopped.
func Main(args []string, stdout, stderr io.Writer) int {
	l, code := prepare(args, stderr)
	if code != 0 {
		return code
	}
	srv := &http.Server{Handler: l.server.Handler(), ReadHeaderTimeout: 10 * time.Second}
	listener, err := listen(srv, l.addr)
	if err != nil {
		fmt.Fprintln(stderr, "✗ 监听失败:", err)
		return 1
	}
	page := "http://" + listener.Addr().String()
	fmt.Fprintln(stdout, "sv-web · 个人测试编辑器")
	fmt.Fprintln(stdout, "  打开", page)
	if l.server.startPath != "" {
		fmt.Fprintln(stdout, "  文件", l.server.startPath)
		fmt.Fprintln(stdout, l.specLine)
	}
	fmt.Fprintln(stdout, "  Ctrl-C 退出")
	if l.openPage {
		openInBrowser(page, stderr)
	}
	if err = srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(stderr, "✗", err)
		return 1
	}
	return 0
}

// prepare parses the command line into a server and checks what can be
// checked without a socket, so a bad --root or a file that cannot be opened
// is reported on the command line. The code is 0 on success.
func prepare(args []string, stderr io.Writer) (launch, int) {
	var l launch
	fs := flag.NewFlagSet("sv-web", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", defaultAddr, "监听地址")
	root := fs.String("root", "", "相对文件路径的基准目录（默认当前目录）")
	openPage := fs.Bool("open", false, "启动后自动打开浏览器")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "用法: sv-web [--addr 127.0.0.1:8765] [--root DIR] [--open] [file]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return l, 2
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(stderr, "✗ sv-web 一次只打开一个文件")
		return l, 2
	}
	rootDir, err := filepath.Abs(termenc.Path(*root))
	if err != nil {
		fmt.Fprintln(stderr, "✗", err)
		return l, 1
	}
	// Specs are looked up from the working directory, exactly as in sv read,
	// so the server runs inside its root: --root and relative spec paths agree.
	if info, statErr := os.Stat(rootDir); statErr != nil || !info.IsDir() {
		fmt.Fprintln(stderr, "✗ --root 不是可用目录:", rootDir)
		return l, 1
	}
	if err = os.Chdir(rootDir); err != nil {
		fmt.Fprintln(stderr, "✗", err)
		return l, 1
	}
	l.addr, l.openPage = *addr, *openPage
	l.server = New(rootDir)
	if fs.NArg() == 1 {
		l.server.startPath = termenc.Show(l.server.resolvePath(fs.Arg(0)))

		// Refuse to start when the file cannot be opened at all.
		f, openErr := open.Open(l.server.startPath, open.Options{})
		if openErr != nil {
			fmt.Fprintln(stderr, "✗", openErr)
			return l, 1
		}
		l.specLine = "  spec 未匹配（按兜底解析）"
		if f.Spec != nil {
			l.specLine = "  spec " + f.Spec.Name + "（自动匹配）"
		}
	}
	return l, 0
}

// openBrowser opens url in the default browser of the desktop the user is
// looking at. Failing to do so is not worth stopping the server for.
func openBrowser(u string, stderr io.Writer) {
	for _, argv := range browserCommands(u) {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		if err := cmd.Start(); err != nil {
			continue
		}
		go cmd.Wait()
		return
	}
	fmt.Fprintln(stderr, "  无法自动打开浏览器，请手动访问:", u)
}

// browserCommands lists the commands that may open url in a browser, in the
// order to try them.
func browserCommands(u string) [][]string {
	switch runtime.GOOS {
	case "windows":
		return [][]string{{"rundll32", "url.dll,FileProtocolHandler", u}}
	case "darwin":
		return [][]string{{"open", u}}
	}
	// WSL has no desktop of its own: the browser the user is looking at is
	// the one on the Windows side.
	if isWSL() {
		return [][]string{{"cmd.exe", "/c", "start", "", u}, {"xdg-open", u}}
	}
	return [][]string{{"xdg-open", u}}
}

// osRelease reads the name the running kernel reports. It is a variable so
// the tests can pretend to run under WSL.
var osRelease = func() string {
	data, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return string(data)
}

func isWSL() bool {
	release := strings.ToLower(osRelease())
	return strings.Contains(release, "microsoft") || strings.Contains(release, "wsl")
}

// Server serves the editor page and its JSON API for files on this machine.
type Server struct {
	root      string // directory relative paths are resolved against
	startPath string // file given on the command line, "" when none
	saveMu    sync.Mutex
}

// New creates a server that resolves relative paths against root.
func New(root string) *Server {
	return &Server{root: root}
}

// resolvePath is the path the OS knows a file by for the path p names: it
// makes p absolute against the root and writes it in the bytes p was typed or
// reported as — under a locale that is not UTF-8 a name is not UTF-8 on disk.
func (s *Server) resolvePath(p string) string {
	if p == "" {
		return ""
	}
	p = termenc.Path(p)
	if !filepath.IsAbs(p) && s.root != "" {
		p = filepath.Join(s.root, p)
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return filepath.Clean(p)
}

// Handler returns the routes of sv-web.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page)
	mux.HandleFunc("GET /file", s.page)
	mux.HandleFunc("GET /record/", s.page)
	mux.HandleFunc("GET /api/startup", s.startup)
	mux.HandleFunc("GET /api/list", s.list)
	mux.HandleFunc("GET /api/file", s.file)
	mux.HandleFunc("GET /api/record", s.record)
	mux.HandleFunc("POST /api/preview", s.preview)
	mux.HandleFunc("POST /api/save", s.save)
	mux.HandleFunc("POST /api/batch/preview", s.batchPreview)
	return s.guard(mux)
}

// guard keeps casual cross-site requests out of the API: a request must come
// from this origin, and the API accepts JSON bodies only, so a form on some
// other site cannot post here through the user's browser. It is hygiene for
// a tool that binds to localhost, not an access-control system.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		if origin := r.Header.Get("Origin"); origin != "" {
			if u, err := url.Parse(origin); err != nil || u.Host != r.Host {
				writeJSON(w, http.StatusForbidden, errorOut{Error: "cross-origin request refused"})
				return
			}
		}
		if r.Method == http.MethodPost && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeJSON(w, http.StatusUnsupportedMediaType, errorOut{Error: "Content-Type must be application/json"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	page, err := static.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(page)
}

func (s *Server) startup(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, startupOut{Path: s.startPath, Root: termenc.Show(s.root)})
}

// list returns the entries of a directory on the machine sv-web runs on. The
// browser may sit somewhere else, Windows in front of WSL for one, so its own
// file dialog cannot reach these files; the page navigates with this instead
// of making the user type a server-side path. Like opening a file, it is not
// limited to the root: this is a local tool. Entries named with a leading dot
// are left out.
func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	dir := strings.TrimSpace(r.URL.Query().Get("path"))
	if dir == "" {
		// No path names the root.
		dir = s.root
	} else {
		dir = s.resolvePath(dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if info, statErr := os.Stat(dir); statErr == nil && !info.IsDir() {
			s.fail(w, &requestError{http.StatusBadRequest, "不是目录: " + termenc.Show(dir)})
			return
		}
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, fs.ErrNotExist):
			status = http.StatusNotFound
		case errors.Is(err, fs.ErrPermission):
			status = http.StatusForbidden
		}
		s.fail(w, &requestError{status, err.Error()})
		return
	}
	out := listingOut{Path: termenc.Show(dir), Root: termenc.Show(s.root), Entries: []entryOut{}}
	out.Rel, out.InRoot = s.relativeToRoot(dir)
	if out.Rel != "" {
		out.Rel = termenc.Show(out.Rel)
	}
	if parent := filepath.Dir(dir); parent != dir {
		out.Parent = termenc.Show(s.listingPath(parent))
	}
	type row struct {
		entry fs.DirEntry
		dir   bool
	}
	var rows []row
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		isDir := e.IsDir()
		// A link is listed by what it points to.
		if e.Type()&fs.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(dir, e.Name())); err == nil {
				isDir = info.IsDir()
			}
		}
		rows = append(rows, row{e, isDir})
	}
	out.Total = len(rows)
	// os.ReadDir sorts by name; the directories go first and keep that order,
	// so a cut-off listing still shows the way down. Only what is listed is
	// looked at in detail, which keeps a huge directory cheap.
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].dir && !rows[j].dir })
	if out.Truncated = len(rows) > maxListEntries; out.Truncated {
		rows = rows[:maxListEntries]
	}
	for _, r := range rows {
		out.Entries = append(out.Entries, s.entryOf(dir, r.entry, r.dir))
	}
	writeJSON(w, http.StatusOK, out)
}

// entryOf describes one directory entry for a listing. isDir is what the
// entry is, a link included; the size and time come from a stat of the entry.
func (s *Server) entryOf(dir string, e fs.DirEntry, isDir bool) entryOut {
	path := filepath.Join(dir, e.Name())
	// The page shows a name as text and sends the path back as text, so both
	// are UTF-8 here whatever the bytes on disk.
	out := entryOut{Name: termenc.Locale().Decode(e.Name()), Path: termenc.Show(s.listingPath(path)), Dir: isDir}
	info, err := e.Info()
	if e.Type()&fs.ModeSymlink != 0 {
		info, err = os.Stat(path)
	}
	if err != nil {
		// A dangling link, or a name that went away: listed by name only.
		return out
	}
	if !isDir {
		out.Size = info.Size()
	}
	out.Modified = info.ModTime().Format(time.RFC3339)
	return out
}

// relativeToRoot gives p relative to the root, and reports whether it is
// inside the root at all.
func (s *Server) relativeToRoot(p string) (string, bool) {
	rel, err := filepath.Rel(s.root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	if rel == "." {
		rel = ""
	}
	return rel, true
}

// listingPath is how a path is handed back to the server by the page:
// relative to the root while inside it, absolute elsewhere.
func (s *Server) listingPath(p string) string {
	if rel, ok := s.relativeToRoot(p); ok {
		return rel
	}
	return p
}

// load opens a file for editing the way `sv edit` does.
func (s *Server) load(path string) (*open.File, *edit.Document, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil, &requestError{http.StatusBadRequest, "缺少文件路径"}
	}
	f, err := open.Open(s.resolvePath(path), open.Options{})
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, fs.ErrNotExist) {
			status = http.StatusNotFound
		}
		return nil, nil, &requestError{status, err.Error()}
	}
	doc, err := edit.Open(f.Data, f.Spec, f.Format, f.Encoding, f.Delimiter)
	if err != nil {
		return nil, nil, &requestError{http.StatusBadRequest, err.Error()}
	}
	return f, doc, nil
}

func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	f, doc, err := s.load(r.URL.Query().Get("path"))
	if err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	offset, limit := 0, defaultLimit
	if v := q.Get("offset"); v != "" {
		if offset, err = strconv.Atoi(v); err != nil || offset < 0 {
			s.fail(w, &requestError{http.StatusBadRequest, "offset 无效"})
			return
		}
	}
	if v := q.Get("limit"); v != "" {
		if limit, err = strconv.Atoi(v); err != nil || limit < 1 || limit > maxLimit {
			s.fail(w, &requestError{http.StatusBadRequest, fmt.Sprintf("limit 须在 1-%d 之间", maxLimit)})
			return
		}
	}

	out := fileOut{
		Path: termenc.Show(f.Path), Filename: termenc.Locale().Decode(f.Filename), Version: version(f.Data),
		Spec: specName(f.Spec), SpecSource: termenc.Locale().Decode(f.SpecSource),
		Format: f.Format, FormatDesc: formatDesc(f), Delimiter: f.Delimiter,
		Encoding: f.Encoding, LineEnding: f.Res.LineEnding, LineEndingLabel: render.LineEndingLabel(f.Res.LineEnding),
		RecordCount: len(f.Res.Records), TotalLines: doc.TotalLines,
		Offset: offset, Limit: limit, Warnings: nonNil(f.Res.Warnings),
	}
	for _, fd := range doc.Defs(edit.Body) {
		out.Fields = append(out.Fields, fieldOut{
			Name: fd.Name, Alias: fd.Alias, Type: fd.Type,
			TypeDesc: render.FieldTypeDesc(fd), Options: optionsOf(fd),
		})
	}
	if doc.HasHeader() {
		out.HasHeader, out.HeaderLine = true, doc.HeaderLineNo()
		out.Header = sectionOf(f.Res.Header, doc.HeaderLineNo())
	}
	if doc.HasTrailer() {
		out.HasTrailer, out.TrailerLine = true, doc.TrailerLineNo()
		out.Trailer = sectionOf(f.Res.Trailer, doc.TrailerLineNo())
	}
	records := f.Res.Records
	if offset > len(records) {
		offset = len(records)
	}
	end := offset + limit
	if end > len(records) {
		end = len(records)
	}
	for _, rec := range records[offset:end] {
		row := recordRow{Record: rec.Index, Line: rec.LineNo, Warning: rec.Warning}
		for _, fld := range rec.Fields {
			row.Values = append(row.Values, fld.Value)
			row.Raws = append(row.Raws, fld.Raw)
		}
		out.Records = append(out.Records, row)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) record(w http.ResponseWriter, r *http.Request) {
	f, doc, err := s.load(r.URL.Query().Get("path"))
	if err != nil {
		s.fail(w, err)
		return
	}
	n, err := strconv.Atoi(r.URL.Query().Get("n"))
	if err != nil {
		s.fail(w, &requestError{http.StatusBadRequest, "记录序号无效"})
		return
	}
	part := edit.Body
	switch n {
	case 0:
		part = edit.Header
	case -1:
		part = edit.Trailer
	}
	target, err := doc.TargetAt(part, n)
	if err != nil {
		s.fail(w, &requestError{http.StatusBadRequest, err.Error()})
		return
	}
	defs := doc.Defs(part)
	view := render.NewEditView(io.Discard, f.Res, true)
	out := recordDetail{Part: partName(part), Record: n, Line: target.LineNo, Label: edit.RecordLabel(part, n)}
	for j, fld := range target.Fields {
		// Fields beyond the spec (the trailing material of a fixed record)
		// are shown but cannot be edited.
		fd := model.FieldDef{Name: fld.Name, Type: fld.Type, Length: fld.Length, Scale: fld.Scale}
		editable := j < len(defs)
		if editable {
			fd = defs[j]
		}
		out.Fields = append(out.Fields, fieldDetailOut{
			No: j + 1, Name: fld.Name, Alias: fld.Alias, Type: fld.Type,
			TypeDesc: render.FieldTypeDesc(fd), Raw: fld.Raw, Value: fld.Value,
			Error: fld.Error, Missing: fld.Missing, Length: fd.Length, Offset: fld.Offset,
			Editable: editable, Hint: view.ValueHint(fd, fld), Options: optionsOf(fd),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// assignmentIn is one assignment as the page sends it.
type assignmentIn struct {
	Selector string `json:"selector"`
	Field    string `json:"field"`
	Column   int    `json:"column"`
	Value    string `json:"value"`
}

func (a assignmentIn) assignment() edit.Assignment {
	return edit.Assignment{Selector: a.Selector, Field: a.Field, Column: a.Column, Value: a.Value}
}

type assignmentsIn struct {
	Path        string         `json:"path"`
	Version     string         `json:"version"`
	Assignments []assignmentIn `json:"assignments"`
}

func (in assignmentsIn) assignments() []edit.Assignment {
	out := make([]edit.Assignment, len(in.Assignments))
	for i, a := range in.Assignments {
		out[i] = a.assignment()
	}
	return out
}

func (s *Server) readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		s.fail(w, &requestError{http.StatusBadRequest, "请求体不是合法的 JSON: " + err.Error()})
		return false
	}
	return true
}

// preview validates the assignments and returns the diff without writing.
func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	var in assignmentsIn
	if !s.readBody(w, r, &in) {
		return
	}
	_, doc, ok := s.openChecked(w, in.Path, in.Version)
	if !ok {
		return
	}
	res, err := doc.Build(in.assignments(), edit.Strict)
	if err != nil {
		s.buildFailed(w, doc, err)
		return
	}
	writeJSON(w, http.StatusOK, resultOf(res))
}

// batchPreview validates one batch assignment and reports how many records it
// touches. Records that cannot take the value are listed instead of failing
// the request, because counting them is the point of the call.
func (s *Server) batchPreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		assignmentIn
		Path    string `json:"path"`
		Version string `json:"version"`
	}
	if !s.readBody(w, r, &in) {
		return
	}
	_, doc, ok := s.openChecked(w, in.Path, in.Version)
	if !ok {
		return
	}
	res, failures, err := doc.Probe([]edit.Assignment{in.assignment()}, edit.Strict)
	if err != nil {
		s.fail(w, &requestError{http.StatusBadRequest, err.Error()})
		return
	}
	out := resultOf(res)
	out.Failures = failuresOf(failures)
	writeJSON(w, http.StatusOK, out)
}

// save validates the assignments again and writes the file atomically. A
// stale version is refused so a preview can never overwrite a change made in
// between, by another tab or another program.
func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	var in assignmentsIn
	if !s.readBody(w, r, &in) {
		return
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	f, doc, ok := s.openChecked(w, in.Path, in.Version)
	if !ok {
		return
	}
	res, err := doc.Build(in.assignments(), edit.Strict)
	if err != nil {
		s.buildFailed(w, doc, err)
		return
	}
	out := resultOf(res)
	if len(res.Changes) > 0 {
		if err := edit.WriteFileAtomic(f.Path, res.Data); err != nil {
			s.fail(w, &requestError{http.StatusInternalServerError, err.Error()})
			return
		}
		out.Written = true
		out.Version = version(res.Data)
	}
	writeJSON(w, http.StatusOK, out)
}

// openChecked loads the file for a preview or save and refuses a version the
// page is no longer looking at.
func (s *Server) openChecked(w http.ResponseWriter, path, got string) (*open.File, *edit.Document, bool) {
	f, doc, err := s.load(path)
	if err != nil {
		s.fail(w, err)
		return nil, nil, false
	}
	if got != "" && got != version(f.Data) {
		s.fail(w, &requestError{http.StatusConflict, "文件在页面打开之后被修改，请重新加载后再试"})
		return nil, nil, false
	}
	return f, doc, true
}

// buildFailed reports a failed Build. A PlanError lists every record that
// could not take its value; an AssignmentError is about the value itself, and
// is reported against the field it was meant for so the form can mark it.
func (s *Server) buildFailed(w http.ResponseWriter, doc *edit.Document, err error) {
	var plan *edit.PlanError
	if errors.As(err, &plan) {
		writeJSON(w, http.StatusBadRequest, errorOut{Error: err.Error(), Failures: failuresOf(plan.Failures)})
		return
	}
	var ae *edit.AssignmentError
	if errors.As(err, &ae) {
		loc := doc.Locate(ae.Assignment)
		writeJSON(w, http.StatusBadRequest, errorOut{Error: err.Error(), Failures: []failureOut{{
			Part: partName(loc.Part), Record: loc.Record, Line: loc.Line, FieldNo: loc.Column,
			Field: loc.Field, Message: ae.Err.Error(),
		}}})
		return
	}
	s.fail(w, &requestError{http.StatusBadRequest, err.Error()})
}

// requestError is an error with the HTTP status it should be reported with.
type requestError struct {
	status int
	msg    string
}

func (e *requestError) Error() string { return e.msg }

func (s *Server) fail(w http.ResponseWriter, err error) {
	status, msg := http.StatusInternalServerError, err.Error()
	var re *requestError
	if errors.As(err, &re) {
		status, msg = re.status, re.msg
	}
	// A message that quotes a file name carries it as the OS reported it.
	writeJSON(w, status, errorOut{Error: termenc.Locale().Decode(msg)})
}

// version identifies the content of a file: it changes whenever a byte does.
func version(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

// --- JSON shapes ---

type startupOut struct {
	Path string `json:"path"`
	Root string `json:"root"`
}

// listingOut is the answer of the list endpoint: one directory.
type listingOut struct {
	Path      string     `json:"path"` // the directory, absolute on the server
	Rel       string     `json:"rel"`  // relative to the root; empty for the root itself
	Root      string     `json:"root"`
	InRoot    bool       `json:"in_root"` // false once the user navigated above the root
	Parent    string     `json:"parent"`  // the directory above; empty at the top of the file system
	Entries   []entryOut `json:"entries"`
	Total     int        `json:"total"`
	Truncated bool       `json:"truncated"`
}

// entryOut is one line of a directory listing.
type entryOut struct {
	Name     string `json:"name"`
	Path     string `json:"path"` // what to send back for this entry
	Dir      bool   `json:"dir"`
	Size     int64  `json:"size,omitempty"`
	Modified string `json:"modified,omitempty"`
}

type optionOut struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type fieldOut struct {
	Name     string      `json:"name"`
	Alias    string      `json:"alias"`
	Type     string      `json:"type"`
	TypeDesc string      `json:"type_desc"`
	Options  []optionOut `json:"options"`
}

type cellOut struct {
	Name  string `json:"name"`
	Alias string `json:"alias"`
	Value string `json:"value"`
	Raw   string `json:"raw"`
}

type sectionOut struct {
	Title  string    `json:"title"`
	Line   int       `json:"line"`
	Fields []cellOut `json:"fields"`
}

// recordRow is one line of the record list.
type recordRow struct {
	Record  int      `json:"record"`
	Line    int      `json:"line"`
	Values  []string `json:"values"`
	Raws    []string `json:"raws"`
	Warning string   `json:"warning,omitempty"`
}

type fieldDetailOut struct {
	No       int         `json:"no"`
	Name     string      `json:"name"`
	Alias    string      `json:"alias"`
	Type     string      `json:"type"`
	TypeDesc string      `json:"type_desc"`
	Raw      string      `json:"raw"`
	Value    string      `json:"value"`
	Error    string      `json:"error,omitempty"`
	Missing  bool        `json:"missing,omitempty"`
	Length   *int        `json:"length,omitempty"`
	Offset   *int        `json:"offset,omitempty"`
	Editable bool        `json:"editable"`
	Hint     string      `json:"hint,omitempty"`
	Options  []optionOut `json:"options"`
}

// recordDetail is one record for the edit form.
type recordDetail struct {
	Part   string           `json:"part"`
	Record int              `json:"record"`
	Line   int              `json:"line"`
	Label  string           `json:"label"`
	Fields []fieldDetailOut `json:"fields"`
}

type fileOut struct {
	Path            string      `json:"path"`
	Filename        string      `json:"filename"`
	Version         string      `json:"version"`
	Spec            string      `json:"spec"`
	SpecSource      string      `json:"spec_source"`
	Format          string      `json:"format"`
	FormatDesc      string      `json:"format_desc"`
	Delimiter       string      `json:"delimiter"`
	Encoding        string      `json:"encoding"`
	LineEnding      string      `json:"line_ending"`
	LineEndingLabel string      `json:"line_ending_label"`
	RecordCount     int         `json:"record_count"`
	TotalLines      int         `json:"total_lines"`
	Fields          []fieldOut  `json:"fields"`
	HasHeader       bool        `json:"has_header"`
	HeaderLine      int         `json:"header_line"`
	Header          *sectionOut `json:"header"`
	HasTrailer      bool        `json:"has_trailer"`
	TrailerLine     int         `json:"trailer_line"`
	Trailer         *sectionOut `json:"trailer"`
	Records         []recordRow `json:"records"`
	Offset          int         `json:"offset"`
	Limit           int         `json:"limit"`
	Warnings        []string    `json:"warnings"`
}

type changeOut struct {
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
	Token   string `json:"token,omitempty"`
	Pad     string `json:"pad,omitempty"`
}

type failureOut struct {
	Part    string `json:"part"`
	Record  int    `json:"record"`
	Line    int    `json:"line"`
	FieldNo int    `json:"field_no,omitempty"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type lineOut struct {
	Line int    `json:"line"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

// resultOut is the answer of the preview, save, and batch endpoints.
type resultOut struct {
	Changed      bool         `json:"changed"`
	Written      bool         `json:"written"`
	ChangedLines int          `json:"changed_lines"`
	TotalLines   int          `json:"total_lines"`
	Targets      int          `json:"targets"`
	Changes      []changeOut  `json:"changes"`
	NoOps        []changeOut  `json:"noop"`
	Lines        []lineOut    `json:"line_previews"`
	Failures     []failureOut `json:"failures"`
	Truncated    bool         `json:"truncated"`
	Version      string       `json:"version,omitempty"`
}

type errorOut struct {
	Error    string       `json:"error"`
	Failures []failureOut `json:"failures"`
}

func resultOf(res *edit.Result) resultOut {
	out := resultOut{
		Changed: len(res.Changes) > 0, ChangedLines: len(res.Lines), TotalLines: res.TotalLines,
		Targets: res.Targets,
		Changes: changesOf(res.Changes), NoOps: changesOf(res.NoOps),
		Lines: []lineOut{}, Failures: []failureOut{},
	}
	if len(res.Changes) > maxRows {
		out.Changes, out.Truncated = out.Changes[:maxRows], true
	}
	if len(res.NoOps) > maxRows {
		out.NoOps, out.Truncated = out.NoOps[:maxRows], true
	}
	for i, lc := range res.Lines {
		if i == maxLinePairs {
			out.Truncated = true
			break
		}
		out.Lines = append(out.Lines, lineOut{Line: lc.LineNo, Old: lc.Old, New: lc.New})
	}
	return out
}

func changesOf(changes []edit.Change) []changeOut {
	out := make([]changeOut, 0, len(changes))
	for _, ch := range changes {
		out = append(out, changeOut{
			Part: partName(ch.Part), Record: ch.Record, Line: ch.LineNo, FieldNo: ch.FieldNo,
			Field: ch.FieldName, Alias: ch.FieldAlias,
			OldRaw: ch.OldRaw, NewRaw: ch.NewRaw, Old: ch.OldValue, New: ch.NewValue,
			Token: ch.Token, Pad: ch.Pad,
		})
	}
	return out
}

func failuresOf(failures []edit.Failure) []failureOut {
	out := make([]failureOut, 0, len(failures))
	for i, f := range failures {
		if i == maxRows {
			break
		}
		out = append(out, failureOut{
			Part: partName(f.Part), Record: f.Record, Line: f.LineNo, FieldNo: f.FieldNo,
			Field: f.FieldName, Message: f.Message,
		})
	}
	return out
}

func partName(part edit.Part) string {
	switch part {
	case edit.Header:
		return "header"
	case edit.Trailer:
		return "trailer"
	default:
		return "body"
	}
}

func specName(s *spec.Spec) string {
	if s == nil {
		return ""
	}
	return s.Name
}

func formatDesc(f *open.File) string {
	if f.Format == "fixed" {
		return "定长"
	}
	return "变长分隔符 '" + f.Delimiter + "'"
}

func optionsOf(fd model.FieldDef) []optionOut {
	if len(fd.Map) == 0 {
		return nil
	}
	keys := edit.EnumKeys(fd)
	out := make([]optionOut, 0, len(keys))
	for _, k := range keys {
		out = append(out, optionOut{Key: k, Label: fd.Map[k]})
	}
	return out
}

func sectionOf(sec *model.Section, line int) *sectionOut {
	out := &sectionOut{Title: sec.Title, Line: line, Fields: make([]cellOut, 0, len(sec.Fields))}
	for _, fld := range sec.Fields {
		cell := cellOut{Name: fld.Name, Alias: fld.Alias, Value: fld.Value, Raw: fld.Raw}
		if fld.Missing {
			cell.Value = "— 未提供"
		}
		out.Fields = append(out.Fields, cell)
	}
	return out
}

// nonNil keeps JSON arrays flat where an empty slice would decode as null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
