package cli

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/cangyunye/structview-go/edit"
	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/open"
	"github.com/cangyunye/structview-go/render"
	"github.com/cangyunye/structview-go/termenc"
)

// stdinIsTerminal reports whether stdin is an interactive terminal, and
// editStdin is where the interactive editor reads its input. Both are
// variables so tests can script the interactive mode.
var (
	stdinIsTerminal           = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	editStdin       io.Reader = os.Stdin
)

const (
	pageSize     = 20 // records one PgUp/PgDn moves in the browse view
	listPageSize = 50 // records one page of `l` shows
	previewLimit = 30 // rows the batch preview table shows
	warningLimit = 20 // parse warnings the opening screen prints
)

// --- the command language ---------------------------------------------------

type cmdKind int

const (
	cmdNone cmdKind = iota
	cmdNoop         // a command that produced its own message; nothing to redraw
	cmdNext
	cmdPrev
	cmdPageDown
	cmdPageUp
	cmdFirst
	cmdLast
	cmdJump
	cmdRange
	cmdEdit
	cmdList
	cmdSave
	cmdUndo
	cmdQuit
	cmdHelp
)

// command is one step of the interactive session. Both front ends, the typed
// command line and the single keys of a terminal, produce these.
type command struct {
	kind cmdKind
	arg  string
}

// parseCommand reads one line of the interactive command language. The line
// prompt and the ":" command line share it.
func parseCommand(line string) (command, error) {
	text := strings.TrimSpace(line)
	if text == "" {
		return command{kind: cmdNone}, nil
	}
	if strings.HasPrefix(text, ":") {
		cmdline := strings.TrimSpace(text[1:])
		if cmdline == "" {
			return command{kind: cmdNone}, nil
		}
		if cmd, ok := keywordCommand(strings.ToLower(cmdline)); ok {
			return cmd, nil
		}
		cmd, err := targetCommand(cmdline)
		if err != nil {
			return command{}, fmt.Errorf("未知命令 %q（? 查看帮助）", ":"+cmdline)
		}
		return cmd, nil
	}
	// G is last-record, g is first-record; the keyword table is lower case.
	if text == "G" || strings.EqualFold(text, "end") {
		return command{kind: cmdLast}, nil
	}
	if cmd, ok := keywordCommand(strings.ToLower(text)); ok {
		return cmd, nil
	}
	if cmd, ok := editCommand(text); ok {
		return cmd, nil
	}
	return targetCommand(text)
}

// keywordCommand maps the word commands. Words are compared in lower case.
func keywordCommand(word string) (command, bool) {
	switch word {
	case "n", "next", "j":
		return command{kind: cmdNext}, true
	case "b", "prev", "k":
		return command{kind: cmdPrev}, true
	case "pgdn", "pagedown", "]":
		return command{kind: cmdPageDown}, true
	case "pgup", "pageup", "[":
		return command{kind: cmdPageUp}, true
	case "g", "home":
		return command{kind: cmdFirst}, true
	case "q", "quit", "exit", "q!":
		return command{kind: cmdQuit}, true
	case "s", "save", "w", "write":
		return command{kind: cmdSave}, true
	case "d", "u", "undo":
		return command{kind: cmdUndo}, true
	case "l", "list":
		return command{kind: cmdList}, true
	case "?", "h", "help":
		return command{kind: cmdHelp}, true
	case "e", "edit":
		return command{kind: cmdEdit}, true
	}
	return command{}, false
}

// editCommand accepts "e 3", "e3", "e 交易金额", "edit 3".
func editCommand(text string) (command, bool) {
	lower := strings.ToLower(text)
	var arg string
	switch {
	case strings.HasPrefix(lower, "edit "):
		arg = strings.TrimSpace(text[len("edit "):])
	case strings.HasPrefix(lower, "e "):
		arg = strings.TrimSpace(text[len("e "):])
	case strings.HasPrefix(lower, "e") && len(text) > 1:
		arg = text[1:]
	default:
		return command{}, false
	}
	return command{kind: cmdEdit, arg: arg}, true
}

// targetCommand turns "3", "0", "-1", "1-3", "1,3", "*" into a jump or a range
// edit. Anything else is not a command.
func targetCommand(text string) (command, error) {
	if !selectorLike(text) {
		return command{}, fmt.Errorf("未知命令 %q（? 查看帮助）", text)
	}
	sel, err := edit.ParseSelector(text)
	if err != nil {
		return command{}, err
	}
	switch {
	case sel.All:
		return command{kind: cmdRange, arg: sel.Text}, nil
	case sel.Part != edit.Body:
		return command{kind: cmdJump, arg: sel.Text}, nil
	case len(sel.Items) == 1 && sel.Items[0].First == sel.Items[0].Last:
		return command{kind: cmdJump, arg: strconv.Itoa(sel.Items[0].First)}, nil
	}
	return command{kind: cmdRange, arg: sel.Text}, nil
}

func selectorLike(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if (r < '0' || r > '9') && r != '-' && r != ',' && r != '*' {
			return false
		}
	}
	return true
}

// --- the session ------------------------------------------------------------

// runEditInteractive drives the editor: the opening screen, a browse view with
// one record at a time, and the field/value prompts. Every change is staged in
// memory until the user saves or quits. ui receives the prompts and previews;
// it is stderr when --stdout reserves stdout for the edited content.
func runEditInteractive(ui io.Writer, in io.Reader, f *open.File, doc *edit.Document, opts editOptions) error {
	s := newEditSession(ui, in, f, doc, opts)
	if canUseKeys(ui, in) && s.startKeys() {
		defer s.stopKeys()
	}
	return s.run()
}

// newEditPrinter builds the printer of a session. It is a variable so a test
// can see which writer the session lets detect the terminal.
var newEditPrinter = render.NewPrinter

func newEditSession(ui io.Writer, in io.Reader, f *open.File, doc *edit.Document, opts editOptions) *editSession {
	s := &editSession{
		in:   bufio.NewReaderSize(in, 1<<20),
		f:    f,
		doc:  doc,
		opts: opts,
	}
	// The printer has to be built from the file itself: it recognises a
	// terminal, and with it colour and width, only through the *os.File it is
	// given. The output is wrapped afterwards, because MakeRaw switches off the
	// terminal's output processing and a bare "\n" no longer returns to column
	// 0 while the single-key mode is on.
	p := newEditPrinter(ui, opts.noColor)
	s.out = &crlfWriter{w: ui, raw: func() bool { return s.keys != nil && s.keys.raw }}
	p.W = s.out
	s.view = render.NewEditViewWith(p, f.Res)
	return s
}

// crlfWriter writes "\r\n" for "\n" while raw reports that the terminal is in
// raw mode. The typed-line mode leaves line ends alone, so pipes, tests, and
// --stdout see plain "\n".
type crlfWriter struct {
	w   io.Writer
	raw func() bool
}

func (c *crlfWriter) Write(p []byte) (int, error) {
	if !c.raw() || !bytes.ContainsRune(p, '\n') {
		return c.w.Write(p)
	}
	var b bytes.Buffer
	b.Grow(len(p) + bytes.Count(p, []byte{'\n'}))
	for _, ch := range p {
		if ch == '\n' {
			b.WriteByte('\r')
		}
		b.WriteByte(ch)
	}
	if _, err := c.w.Write(b.Bytes()); err != nil {
		return 0, err
	}
	return len(p), nil
}

type editSession struct {
	view *render.EditView
	out  io.Writer
	in   *bufio.Reader
	f    *open.File
	doc  *edit.Document
	opts editOptions

	staged    []edit.Assignment
	stagedRes *edit.Result // the latest preview of all staged edits

	cur       int       // 0 is the header, 1..N a body record, -1 the trailer
	keys      *keyMode  // single-key navigation; nil in the line-oriented mode
	bytes     chan byte // key bytes from the pump; nil without the single-key mode
	unread    byte      // the byte after a lone Esc, which belongs to the next key
	hasUnread bool
	flash     string // a message that must survive a full redraw
	saved     bool
	eof       bool
	err       error // first output or write error; it ends the session
}

func (s *editSession) run() error {
	s.intro()
	for s.err == nil && !s.eof {
		cmd, ok := s.nextCommand()
		if !ok {
			break
		}
		if s.execute(cmd) {
			return s.quit()
		}
	}
	return s.quit()
}

// nextCommand reads one command: a typed line, or a single key on a terminal.
func (s *editSession) nextCommand() (command, bool) {
	if s.keys == nil {
		if len(s.staged) > 0 {
			s.warn(stagedNote(s.staged))
		}
		line, ok := s.readLine("命令> ")
		if !ok {
			return command{}, false
		}
		cmd, err := parseCommand(line)
		if err != nil {
			s.fail(err.Error())
			return command{kind: cmdNoop}, true
		}
		return cmd, true
	}
	return s.nextKey()
}

// nextKey waits for a single key and turns it into a command.
func (s *editSession) nextKey() (command, bool) {
	for {
		key, err := s.readKey()
		if err != nil {
			s.eof = true
			return command{}, false
		}
		switch key {
		case "n", "down", "j":
			return command{kind: cmdNext}, true
		case "b", "up", "k":
			return command{kind: cmdPrev}, true
		case "pgdn", "space", "]":
			return command{kind: cmdPageDown}, true
		case "pgup", "[":
			return command{kind: cmdPageUp}, true
		case "g", "home":
			return command{kind: cmdFirst}, true
		case "G", "end":
			return command{kind: cmdLast}, true
		case "e":
			return command{kind: cmdEdit}, true
		case "*":
			return command{kind: cmdRange, arg: "*"}, true
		case "l":
			return command{kind: cmdList}, true
		case "s":
			return command{kind: cmdSave}, true
		case "d", "u":
			return command{kind: cmdUndo}, true
		case "q", "ctrl-c":
			return command{kind: cmdQuit}, true
		case "?":
			return command{kind: cmdHelp}, true
		case "esc":
			// Nothing to cancel while browsing: it clears the message line.
			s.flash = ""
			s.show()
		case ":":
			line, ok := s.readLine(":")
			if !ok {
				s.eof = true
				return command{}, false
			}
			cmd, err := parseCommand(line)
			if err != nil {
				s.fail(err.Error())
				continue
			}
			return cmd, true
		case "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "-", ",":
			line, ok := s.readTarget(key)
			if !ok {
				s.eof = true
				return command{}, false
			}
			cmd, err := parseCommand(line)
			if err != nil {
				s.fail(err.Error())
				continue
			}
			return cmd, true
		}
	}
}

// readTarget collects a record number, range, or list keyed in raw mode. The
// first key is already consumed; Enter applies, Backspace edits, and Esc or
// Ctrl-C cancels.
func (s *editSession) readTarget(first string) (string, bool) {
	s.check(s.view.Prompt("记录> "))
	fmt.Fprint(s.out, first)
	buf := []byte(first)
	for {
		key, err := s.readKey()
		if err != nil {
			fmt.Fprintln(s.out)
			return "", false
		}
		switch key {
		case "enter":
			fmt.Fprintln(s.out)
			return string(buf), true
		case "backspace":
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				fmt.Fprint(s.out, "\b \b")
			}
		case "ctrl-c", "esc":
			fmt.Fprintln(s.out)
			return "", true
		default:
			if len(key) == 1 && (key[0] >= '0' && key[0] <= '9' || key[0] == '-' || key[0] == ',') {
				buf = append(buf, key[0])
				fmt.Fprint(s.out, key)
			}
		}
	}
}

// execute runs one command and reports whether the session should end.
func (s *editSession) execute(c command) bool {
	switch c.kind {
	case cmdNext:
		s.step(1)
	case cmdPrev:
		s.step(-1)
	case cmdPageDown:
		s.step(pageSize)
	case cmdPageUp:
		s.step(-pageSize)
	case cmdFirst:
		s.goBody(1)
	case cmdLast:
		s.goBody(len(s.doc.Res.Records))
	case cmdJump:
		s.jump(c.arg)
	case cmdEdit:
		return s.pickCurrent(c.arg)
	case cmdRange:
		return s.pickSelector(c.arg)
	case cmdList:
		s.showList()
	case cmdSave:
		return s.save()
	case cmdUndo:
		s.undo()
		s.show()
	case cmdQuit:
		return true
	case cmdHelp:
		s.help()
	case cmdNone:
		s.show()
	case cmdNoop:
		// the command already printed its own message
	}
	return false
}

// --- browsing ---------------------------------------------------------------

// intro prints the opening screen: the file line, the notes, the header
// section, and the record the session starts on.
func (s *editSession) intro() {
	var notes []string
	if s.f.SpecSource != "" {
		notes = append(notes, "spec 来源: "+s.f.SpecSource)
	}
	notes = append(notes, s.f.EncNotes...)
	if s.f.Generic {
		notes = append(notes, "未匹配到 spec，按兜底解析编辑；可先运行 sv detect 查看识别详情")
	}
	s.redraw()
	s.check(s.view.Intro(s.f.Filename, notes))
	for i, w := range s.f.Res.Warnings {
		if i == warningLimit {
			s.warn(fmt.Sprintf("⚠ …共 %d 条警告", len(s.f.Res.Warnings)))
			break
		}
		s.warn("⚠ " + w)
	}
	s.cur = s.initialCursor()
	if s.cur == 0 && s.doc.HasHeader() && len(s.doc.Res.Records) == 0 {
		// The opening screen already shows the header section.
		s.statusLine()
		s.hintLine()
		return
	}
	s.show()
}

func (s *editSession) initialCursor() int {
	switch {
	case len(s.doc.Res.Records) > 0:
		return 1
	case s.doc.HasHeader():
		return 0
	case s.doc.HasTrailer():
		return -1
	}
	return 0
}

// redraw clears the screen in the single-key mode; the typed-line mode keeps
// its history so it can be read, copied, and asserted by tests.
func (s *editSession) redraw() {
	if s.keys == nil {
		return
	}
	fmt.Fprint(s.out, "\x1b[2J\x1b[H")
}

// show renders the record the session is on.
func (s *editSession) show() {
	s.redraw()
	s.statusLine()
	switch {
	case s.cur == 0:
		if !s.doc.HasHeader() {
			s.note("文件没有文件头（需要 .head.yaml 声明头字段）")
			break
		}
		s.showSection(s.f.Res.Header, "文件头", edit.Header, 0)
	case s.cur == -1:
		if !s.doc.HasTrailer() {
			s.note("文件没有文件尾（需要 .tail.yaml 声明尾字段）")
			break
		}
		s.showSection(s.f.Res.Trailer, "文件尾", edit.Trailer, -1)
	default:
		t, err := s.doc.TargetAt(edit.Body, s.cur)
		if err != nil {
			s.fail(err.Error())
			break
		}
		s.showFields(fmt.Sprintf("记录 #%d（行 %d）", t.Record, t.LineNo), t.Fields, t.Part, t.Record)
	}
	s.hintLine()
}

// showSection renders the header or trailer with the same detail table as a
// body record, so its fields have numbers to choose from.
func (s *editSession) showSection(sec *model.Section, label string, part edit.Part, record int) {
	if sec == nil {
		s.note("文件没有" + label)
		return
	}
	title := sec.Title
	if title == "" {
		title = label
	}
	s.showFields(title, sec.Fields, part, record)
}

func (s *editSession) showFields(title string, fields []model.Field, part edit.Part, record int) {
	header := "解析值"
	preview := s.previewsFor(part, record)
	if len(preview) > 0 {
		header = "预览值"
	}
	s.check(s.view.Record(title, fields, preview, header))
}

// statusLine names the file and the position, plus anything staged.
func (s *editSession) statusLine() {
	line := s.f.Filename + " · " + s.position()
	if len(s.staged) > 0 {
		line += fmt.Sprintf(" · 未保存 %d 处修改", len(s.staged))
	}
	if s.flash != "" {
		line += " · " + s.flash
		s.flash = ""
	}
	s.note(line)
}

func (s *editSession) position() string {
	n := len(s.doc.Res.Records)
	switch {
	case s.cur == 0:
		return fmt.Sprintf("文件头（行 %d）", s.doc.HeaderLineNo())
	case s.cur == -1:
		return fmt.Sprintf("文件尾（行 %d）", s.doc.TrailerLineNo())
	case s.cur >= 1 && s.cur <= n:
		return fmt.Sprintf("记录 %d/%d（行 %d）", s.cur, n, s.doc.Res.Records[s.cur-1].LineNo)
	default:
		return fmt.Sprintf("记录 -/%d", n)
	}
}

func (s *editSession) hintLine() {
	if s.keys != nil {
		s.note("n 下一条 · b 上一条 · PgUp/PgDn 翻页 · 3 跳转 · e 编辑 · * 批量 · l 列表 · s 保存 · d 撤销 · q 退出 · ? 帮助")
		return
	}
	s.note("n 下一条 · b 上一条 · pgup/pgdn 翻页 · 3 跳转 · e 编辑 · * 批量 · l 列表 · s 保存 · d 撤销 · q 退出 · ? 帮助")
}

// previewsFor returns the staged values of one record, so the browse view can
// show what that record will look like once the changes are written.
func (s *editSession) previewsFor(part edit.Part, record int) []render.EditPreview {
	if s.stagedRes == nil {
		return nil
	}
	var out []render.EditPreview
	for _, ch := range s.stagedRes.Changes {
		if ch.Part == part && ch.Record == record {
			out = append(out, render.EditPreview{Index: ch.FieldNo - 1, Raw: ch.NewRaw, Value: ch.NewValue})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

// step moves the cursor by delta body records.
func (s *editSession) step(delta int) {
	n := len(s.doc.Res.Records)
	if n == 0 {
		s.fail("文件没有体记录")
		return
	}
	target := s.cur
	switch {
	case s.cur == 0:
		target = 1
	case s.cur == -1:
		target = n
	default:
		target = s.cur + delta
	}
	switch {
	case target < 1:
		target = 1
		s.flash = "已是第一条"
	case target > n:
		target = n
		s.flash = "已是最后一条"
	}
	s.cur = target
	s.show()
}

func (s *editSession) goBody(target int) {
	n := len(s.doc.Res.Records)
	if n == 0 {
		s.fail("文件没有体记录")
		return
	}
	s.cur = min(max(target, 1), n)
	s.show()
}

func (s *editSession) jump(arg string) {
	switch arg {
	case "0":
		if !s.doc.HasHeader() {
			s.fail("文件头不可用：没有 .head.yaml 声明头字段，#0 仅在存在文件头时可用")
			return
		}
		s.cur = 0
	case "-1":
		if !s.doc.HasTrailer() {
			s.fail("文件尾不可用：没有 .tail.yaml 声明尾字段，#-1 仅在存在文件尾时可用")
			return
		}
		s.cur = -1
	default:
		n, err := strconv.Atoi(arg)
		if err != nil {
			s.fail(fmt.Sprintf("无效的记录号 %q", arg))
			return
		}
		count := len(s.doc.Res.Records)
		if n < 1 || n > count {
			s.fail(fmt.Sprintf("记录 #%d 不存在（共 %d 条）", n, count))
			return
		}
		s.cur = n
	}
	s.show()
}

// --- editing ----------------------------------------------------------------

// pickSelector edits one selector: a single record, a range, or "*".
func (s *editSession) pickSelector(text string) bool {
	sel, err := edit.ParseSelector(text)
	if err != nil {
		s.fail(err.Error())
		return false
	}
	targets, err := s.doc.Targets(sel)
	if err != nil {
		s.fail(err.Error())
		return false
	}
	if len(targets) == 1 && targets[0].Part == edit.Body {
		s.cur = targets[0].Record
	}
	return s.editTargets(sel.Text, targets)
}

// pickCurrent edits the record the browse view is on, optionally starting at
// the named field.
func (s *editSession) pickCurrent(fieldArg string) bool {
	text := s.selectorText()
	sel, err := edit.ParseSelector(text)
	if err != nil {
		s.fail(err.Error())
		return false
	}
	targets, err := s.doc.Targets(sel)
	if err != nil {
		s.fail(err.Error())
		return false
	}
	if fieldArg != "" {
		fi, ok := s.fieldIndex(targets[0], fieldArg)
		if !ok {
			s.show()
			return false
		}
		// Keep the record on screen while the value is typed.
		s.redraw()
		s.editStatus(targets)
		s.check(s.view.Record("", targets[0].Fields, nil, "解析值"))
		op, ok := s.chooseValue(sel.Text, targets, fi)
		if !ok {
			s.show()
			return false
		}
		return s.stage(op, targets)
	}
	return s.editTargets(sel.Text, targets)
}

// selectorText names the record the session is on as a selector.
func (s *editSession) selectorText() string {
	switch s.cur {
	case 0:
		return "0"
	case -1:
		return "-1"
	default:
		return strconv.Itoa(s.cur)
	}
}

// editTargets runs the field and value prompts for one selector.
func (s *editSession) editTargets(selText string, targets []edit.Target) bool {
	fi, ok := s.chooseField(targets)
	if !ok {
		s.show()
		return false
	}
	op, ok := s.chooseValue(selText, targets, fi)
	if !ok {
		s.show()
		return false
	}
	return s.stage(op, targets)
}

// stage records an assignment and shows what it will do.
func (s *editSession) stage(op edit.Assignment, targets []edit.Target) bool {
	s.staged = append(s.staged, op)
	s.stagedRes = nil
	return s.afterChange(op, targets)
}

// chooseField renders the record in the same detail view as the browse screen
// and asks which field to edit.
func (s *editSession) chooseField(targets []edit.Target) (int, bool) {
	first := targets[0]
	s.redraw()
	s.editStatus(targets)
	s.check(s.view.Record("", first.Fields, nil, "解析值"))
	for !s.eof {
		line, _ := s.readLine("字段> ")
		text := strings.TrimSpace(line)
		if text == "" {
			return 0, false
		}
		if fi, ok := s.fieldIndex(first, text); ok {
			return fi, true
		}
	}
	return 0, false
}

// editStatus is the status line while a field is being chosen.
func (s *editSession) editStatus(targets []edit.Target) {
	if len(targets) == 1 {
		s.note(s.f.Filename + " · " + s.position() + " · 编辑中")
		return
	}
	lo, hi := targets[0].LineNo, targets[len(targets)-1].LineNo
	if hi < lo {
		lo, hi = hi, lo
	}
	s.note(fmt.Sprintf("%s · 批量修改 %s 条记录（行 %d-%d）· 编辑中",
		s.f.Filename, thousands(len(targets)), lo, hi))
}

// fieldIndex resolves a field by number or by name.
func (s *editSession) fieldIndex(t edit.Target, text string) (int, bool) {
	defs := s.doc.Defs(t.Part)
	if n, err := strconv.Atoi(text); err == nil {
		if n < 1 || n > len(t.Fields) {
			s.fail(fmt.Sprintf("字段序号须在 1-%d 之间，直接回车返回", len(t.Fields)))
			return 0, false
		}
		if n-1 >= len(defs) {
			s.fail(fmt.Sprintf("字段 %s 不在 spec 声明内，无法修改", t.Fields[n-1].Name))
			return 0, false
		}
		return n - 1, true
	}
	for i, fd := range defs {
		if fd.Name == text {
			return i, true
		}
	}
	names := make([]string, len(defs))
	for i, fd := range defs {
		names[i] = fd.Name
	}
	s.fail(fmt.Sprintf("字段 %q 不存在（可用字段: %s）", text, strings.Join(names, ", ")))
	return 0, false
}

// chooseValue asks for the new value, validates it against the file, and
// reports what will be written.
func (s *editSession) chooseValue(selText string, targets []edit.Target, fi int) (edit.Assignment, bool) {
	first := targets[0]
	fd := s.doc.Defs(first.Part)[fi]
	var current model.Field
	if fi < len(first.Fields) {
		current = first.Fields[fi]
	}
	for !s.eof {
		s.note("")
		s.note("  " + s.view.ValueHint(fd, current))
		prompt := fmt.Sprintf("新值（当前 %s；直接回车保持不变）> ", current.Value)
		if len(targets) > 1 {
			prompt = fmt.Sprintf("新值（写入 %s 条记录；直接回车取消）> ", thousands(len(targets)))
		}
		line, _ := s.readLine(prompt)
		if strings.TrimSpace(line) == "" {
			return edit.Assignment{}, false
		}
		value, err := edit.ParseValue(line)
		if err != nil {
			s.fail(err.Error())
			continue
		}
		op := edit.Assignment{Selector: selText, Field: fd.Name, Value: value}
		candidate := append(append([]edit.Assignment{}, s.staged...), op)
		res, err := s.doc.Build(candidate, edit.Override)
		if err != nil {
			s.fail(err.Error() + "\n（本次输入未暂存，请重新输入，直接回车返回）")
			continue
		}
		s.report(fd, res)
		return op, true
	}
	return edit.Assignment{}, false
}

// report confirms that the staged value can be stored, the way the value
// prompt of the plan does: "✓ 校验通过：dec(2) 写为原始值 10000，预览 100.00".
func (s *editSession) report(fd model.FieldDef, res *edit.Result) {
	g := res.Groups[len(res.Groups)-1]
	if len(g.Changes) == 0 {
		s.ok(fmt.Sprintf("· 与当前值相同（%s），不会改动", g.NoOps[0].NewValue))
		return
	}
	ch := g.Changes[0]
	s.ok(fmt.Sprintf("✓ 校验通过：%s 写为原始值 %s，预览 %s",
		render.FieldTypeDesc(fd), ch.NewRaw, ch.NewValue))
	switch {
	case ch.Pad != "":
		s.note("  " + ch.Pad)
	case ch.Token != "" && ch.Token != ch.NewRaw:
		s.note("  写入单元格 " + ch.Token)
	}
}

// afterChange shows the preview of the staged edits. In the single-key mode it
// waits for a key so the preview can be read; it reports whether the session
// should end.
func (s *editSession) afterChange(op edit.Assignment, targets []edit.Target) bool {
	res, err := s.doc.Build(s.staged, edit.Override)
	if err != nil {
		s.fail(err.Error())
		return false
	}
	s.stagedRes = res
	s.redraw()
	s.showPreview(op, targets, res)
	if s.keys != nil {
		s.note("")
		s.note("[任意键] 继续浏览   [s] 保存写回   [d] 撤销本次   [q] 放弃退出")
		key, err := s.readKey()
		if err != nil {
			s.eof = true
			return false
		}
		switch key {
		case "s":
			return s.save()
		case "d":
			s.undo()
			s.show()
		case "q", "ctrl-c":
			return true
		default:
			s.show()
		}
		return false
	}
	s.note("")
	s.note("[回车] 继续浏览   [s] 保存写回   [d] 撤销本次   [q] 放弃退出")
	return false
}

func (s *editSession) showPreview(op edit.Assignment, targets []edit.Target, res *edit.Result) {
	s.note("")
	if len(targets) == 1 {
		t := targets[0]
		var changes []edit.Change
		var preview []render.EditPreview
		for _, ch := range res.Changes {
			if ch.Part == t.Part && ch.Record == t.Record {
				changes = append(changes, ch)
				preview = append(preview, render.EditPreview{Index: ch.FieldNo - 1, Raw: ch.NewRaw, Value: ch.NewValue})
			}
		}
		sort.Slice(changes, func(i, j int) bool { return changes[i].FieldNo < changes[j].FieldNo })
		title := fmt.Sprintf("修改预览 · %s（行 %d）", edit.RecordLabel(t.Part, t.Record), t.LineNo)
		s.check(s.view.Record(title, t.Fields, preview, "预览值"))
		for _, ch := range changes {
			detail := fmt.Sprintf("原始 %s -> %s", shown(field.Visible(ch.OldRaw)), shown(field.Visible(ch.NewRaw)))
			if ch.Pad != "" {
				detail += "，" + ch.Pad
			}
			// "#" is the row of the table above, the field's number.
			s.plain(fmt.Sprintf("变更行：#%d %s %s -> %s（%s）", ch.FieldNo, ch.FieldName,
				shown(ch.OldValue), shown(ch.NewValue), detail))
		}
		return
	}

	wanted := make(map[edit.Part]map[int]bool)
	for _, t := range targets {
		if wanted[t.Part] == nil {
			wanted[t.Part] = make(map[int]bool)
		}
		wanted[t.Part][t.Record] = true
	}
	var rows []render.EditBatchRow
	changed := 0
	for _, ch := range res.Changes {
		if ch.FieldName != op.Field || !wanted[ch.Part][ch.Record] {
			continue
		}
		changed++
		if len(rows) < previewLimit {
			rows = append(rows, render.EditBatchRow{
				Record: ch.Record, LineNo: ch.LineNo, Field: ch.FieldName, Old: ch.OldValue, New: ch.NewValue,
			})
		}
	}
	g := res.Groups[len(res.Groups)-1]
	title := fmt.Sprintf("批量预览 · 字段 %s -> %s", op.Field, rawWithDisplay(g.NewValue, g.NewRaw))
	s.check(s.view.Batch(title, rows))
	if changed > previewLimit {
		s.note(fmt.Sprintf("  … 其余 %s 条略", thousands(changed-previewLimit)))
	}
	s.plain(fmt.Sprintf("共 %s 条：%s 条将修改，%s 条无变化。",
		thousands(len(targets)), thousands(changed), thousands(len(targets)-changed)))
}

// --- the list ---------------------------------------------------------------

// showList pages through the records and lets the user jump to one. On a
// terminal the keys act at once; the typed-line mode reads a line per command.
func (s *editSession) showList() {
	records := s.doc.Res.Records
	if len(records) == 0 {
		s.fail("文件没有体记录")
		return
	}
	start := 0
	if s.cur >= 1 {
		start = (s.cur - 1) / listPageSize * listPageSize
	}
	notice := ""
	for {
		end := min(start+listPageSize, len(records))
		keys := "数字回车跳转，n 下一页，b 上一页，q 返回"
		if s.keys != nil {
			keys = "n 下一页，b 上一页，数字跳转，q 或 Esc 返回"
		}
		s.redraw()
		s.plain(fmt.Sprintf("记录列表 %d-%d / 共 %s 条（%s）",
			start+1, end, thousands(len(records)), keys))
		s.check(s.view.List(records[start:end], nil))
		// The message follows the list, so the redraw does not wipe it.
		if notice != "" {
			s.fail(notice)
			notice = ""
		}
		if s.keys != nil {
			closed, msg := s.listKey(&start)
			notice = msg
			if closed {
				return
			}
			continue
		}
		line, ok := s.readLine("列表> ")
		if !ok {
			return
		}
		text := strings.TrimSpace(line)
		switch {
		case text == "", strings.EqualFold(text, "n"), text == "]":
			if end < len(records) {
				start = end
			}
		case strings.EqualFold(text, "b"), text == "[":
			start = max(0, start-listPageSize)
		case strings.EqualFold(text, "q"):
			s.show()
			return
		default:
			if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(records) {
				s.cur = n
				s.show()
				return
			}
			notice = fmt.Sprintf("请输入 1-%d 的记录号，或回车/n 下一页、b 上一页、q 返回", len(records))
		}
	}
}

// listKey handles one key of the record list on a terminal. It moves start to
// another page and reports whether the list is closed, along with a message
// to show under the next page.
func (s *editSession) listKey(start *int) (closed bool, notice string) {
	records := s.doc.Res.Records
	last := (len(records) - 1) / listPageSize * listPageSize
	key, err := s.readKey()
	if err != nil {
		s.eof = true
		return true, ""
	}
	switch key {
	case "n", "space", "pgdn", "]":
		*start = min(*start+listPageSize, last)
	case "b", "pgup", "[":
		*start = max(0, *start-listPageSize)
	case "q", "esc", "ctrl-c":
		s.show()
		return true, ""
	default:
		if len(key) != 1 || key[0] < '0' || key[0] > '9' {
			return false, ""
		}
		text, ok := s.readTarget(key)
		if !ok {
			s.eof = true
			return true, ""
		}
		n, err := strconv.Atoi(strings.TrimSpace(text))
		switch {
		case err == nil && n >= 1 && n <= len(records):
			s.cur = n
			s.show()
			return true, ""
		case strings.TrimSpace(text) != "":
			return false, fmt.Sprintf("请输入 1-%d 的记录号", len(records))
		}
	}
	return false, ""
}

// --- saving and quitting ----------------------------------------------------

// save writes the staged edits. It reports whether the session is over.
func (s *editSession) save() bool {
	if len(s.staged) == 0 {
		if s.keys != nil {
			s.flash = "还没有修改"
		} else {
			s.note("还没有修改：先选择记录与字段，或按 q 退出")
		}
		return false
	}
	res, err := s.doc.Build(s.staged, edit.Override)
	if err != nil {
		s.fail(err.Error())
		return true
	}
	if err := finishEdit(s.f, res, s.opts); err != nil {
		s.err = err
	} else {
		s.saved = true
	}
	return true
}

func (s *editSession) undo() {
	if len(s.staged) == 0 {
		s.say("没有可撤销的修改")
		return
	}
	last := s.staged[len(s.staged)-1]
	s.staged = s.staged[:len(s.staged)-1]
	// Rebuild the preview so the browse view shows what is still staged.
	s.stagedRes = nil
	if len(s.staged) > 0 {
		if res, err := s.doc.Build(s.staged, edit.Override); err == nil {
			s.stagedRes = res
		}
	}
	s.say("↶ 已撤销 " + last.String())
}

func (s *editSession) quit() error {
	if len(s.staged) > 0 && s.err == nil && !s.saved {
		s.warn(fmt.Sprintf("已放弃 %d 处修改，文件未改动", len(s.staged)))
	}
	return s.err
}

// help prints the key table. On a terminal it waits for a key, so the table
// can be read before the screen is redrawn.
func (s *editSession) help() {
	s.redraw()
	s.check(s.view.Heading("帮助"))
	s.plain("浏览")
	s.plain("  n / j / ↓        下一条体记录       b / k / ↑        上一条")
	s.plain("  PgDn / Space / ] 下一页（20 条）     PgUp / [         上一页")
	s.plain("  g / Home         第 1 条             G / End          最后一条")
	s.plain("  N                跳到第 N 条         0 / -1           文件头 / 文件尾")
	s.plain("  :N               同上（命令形式）     l                记录列表（n/b 翻页，数字跳转，q 返回）")
	s.plain("编辑")
	s.plain("  e                编辑当前记录         e 3 / e3         直接编辑第 3 个字段")
	s.plain("  e 交易金额        按字段名编辑         *                批量编辑全部体记录")
	s.plain("  N-M / N,M        批量编辑这些记录     字段>            编号或字段名，空回车返回")
	s.plain("暂存与退出")
	s.plain("  s / :s           保存写回             d / u            撤销最后一条/批")
	s.plain("  q / :q           退出（有暂存会放弃） ?                本帮助")
	s.plain("")
	s.note("第一条命令前会显示当前记录；spec 里的 alias 只展示，字段选择用编号或字段名。")
	if s.keys != nil {
		s.note("（按任意键返回）")
		s.readKey()
		s.show()
	}
}

// --- input ------------------------------------------------------------------

// canUseKeys enables single-key navigation for a real terminal on both ends.
// Pipes, redirects, test buffers, TERM=dumb, and SV_NO_TUI keep the typed
// command prompt.
func canUseKeys(ui io.Writer, in io.Reader) bool {
	if in != os.Stdin || os.Getenv("SV_NO_TUI") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := ui.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) && term.IsTerminal(int(os.Stdin.Fd()))
}

// keyMode holds the terminal state to restore when the session ends.
type keyMode struct {
	fd    int
	saved *term.State
	raw   bool
}

func (s *editSession) startKeys() bool {
	fd := int(os.Stdin.Fd())
	saved, err := term.GetState(fd)
	if err != nil {
		return false
	}
	if _, err := term.MakeRaw(fd); err != nil {
		return false
	}
	s.keys = &keyMode{fd: fd, saved: saved, raw: true}
	s.startPump()
	return true
}

func (s *editSession) stopKeys() { s.keysOff() }

// keysOff restores the terminal for line input and output.
func (s *editSession) keysOff() {
	if s.keys == nil || !s.keys.raw {
		return
	}
	term.Restore(s.keys.fd, s.keys.saved)
	s.keys.raw = false
}

// keysOn goes back to single-key reading.
func (s *editSession) keysOn() {
	if s.keys == nil || s.keys.raw {
		return
	}
	term.MakeRaw(s.keys.fd)
	s.keys.raw = true
}

// readKey returns one key: a printable character, or one of "enter",
// "backspace", "space", "ctrl-c", "esc", "up", "down", "left", "right",
// "home", "end", "pgup", "pgdn", "unknown".
func (s *editSession) readKey() (string, error) {
	b, ok := s.readByte()
	if !ok {
		return "", io.EOF
	}
	switch b {
	case 0x03:
		return "ctrl-c", nil
	case '\r', '\n':
		return "enter", nil
	case 0x7f, 0x08:
		return "backspace", nil
	case ' ':
		return "space", nil
	case 0x1b:
		return s.readEscape()
	}
	return string(rune(b)), nil
}

// escWait is how long readEscape waits for the byte after an Esc. A terminal
// sends an escape sequence in one piece; the byte that follows a lone Esc
// belongs to the next key press and arrives later than this.
const escWait = 100 * time.Millisecond

// readEscape decodes what follows an Esc. Without a byte within escWait, or
// at the end of the input, the Esc is a key of its own. A byte that does not
// start a sequence belongs to the next key and is put back for it.
func (s *editSession) readEscape() (string, error) {
	next, ok := s.readAfterEsc()
	if !ok {
		return "esc", nil
	}
	if next != '[' && next != 'O' {
		s.unread, s.hasUnread = next, true
		return "esc", nil
	}
	third, ok := s.readByte()
	if !ok {
		return "esc", nil
	}
	switch third {
	case 'A':
		return "up", nil
	case 'B':
		return "down", nil
	case 'C':
		return "right", nil
	case 'D':
		return "left", nil
	case 'H':
		return "home", nil
	case 'F':
		return "end", nil
	}
	if third < '0' || third > '9' {
		return "unknown", nil
	}
	// ESC [ 5~ / 6~ / 1~ / 4~ / 7~ / 8~, possibly with a modifier like 1;5A.
	seq := []byte{third}
	for {
		c, ok := s.readByte()
		if !ok {
			return "esc", nil
		}
		if c == '~' || (c >= 'A' && c <= 'Z') {
			break
		}
		seq = append(seq, c)
	}
	switch string(seq) {
	case "1", "7":
		return "home", nil
	case "4", "8":
		return "end", nil
	case "5":
		return "pgup", nil
	case "6":
		return "pgdn", nil
	}
	return "unknown", nil
}

// readAfterEsc returns the byte after an Esc when one follows at once.
func (s *editSession) readAfterEsc() (byte, bool) {
	if s.bytes == nil {
		return s.readByte()
	}
	select {
	case b, ok := <-s.bytes:
		return b, ok
	case <-time.After(escWait):
		return 0, false
	}
}

// startPump moves the input onto a channel one byte at a time. Only then can
// a lone Esc be told from the start of an escape sequence: readEscape waits a
// short time for the byte that follows. From here on the pump is the only
// reader of s.in, and every read goes through readByte.
func (s *editSession) startPump() {
	s.bytes = make(chan byte, 256)
	go func() {
		for {
			b, err := s.in.ReadByte()
			if err != nil {
				close(s.bytes)
				return
			}
			s.bytes <- b
		}
	}()
}

// readByte returns the next byte of the input, or false at its end.
func (s *editSession) readByte() (byte, bool) {
	if s.hasUnread {
		s.hasUnread = false
		return s.unread, true
	}
	if s.bytes == nil {
		b, err := s.in.ReadByte()
		return b, err == nil
	}
	b, ok := <-s.bytes
	return b, ok
}

// readLine prints a prompt and returns the input without its line ending. On a
// terminal it restores the canonical mode so the user can edit with echo. At
// end of input it flags the session so the callers stop asking.
func (s *editSession) readLine(prompt string) (string, bool) {
	s.keysOff()
	defer s.keysOn()
	s.check(s.view.Prompt(prompt))
	line, ok := s.readTypedLine()
	if !ok {
		s.eof = true
		return "", false
	}
	return line, true
}

// readTypedLine returns one line as the user typed it, in UTF-8: a terminal
// under a locale that is not UTF-8 sends its own character set.
func (s *editSession) readTypedLine() (string, bool) {
	line, ok := s.rawTypedLine()
	return termenc.Locale().Decode(line), ok
}

// rawTypedLine returns one line typed in the canonical mode of a terminal or
// read from a pipe, byte for byte. With the key pump running the line arrives
// through it.
func (s *editSession) rawTypedLine() (string, bool) {
	if s.bytes == nil {
		line, err := s.in.ReadString('\n')
		if err != nil && line == "" {
			return "", false
		}
		return strings.TrimRight(line, "\r\n"), true
	}
	var line []byte
	for {
		b, ok := s.readByte()
		if !ok {
			if len(line) == 0 {
				return "", false
			}
			return string(line), true
		}
		if b == '\n' {
			return strings.TrimRight(string(line), "\r"), true
		}
		line = append(line, b)
	}
}

// --- output helpers ---------------------------------------------------------

func (s *editSession) check(err error) {
	if err != nil && s.err == nil {
		s.err = err
	}
}

func (s *editSession) plain(text string) { s.check(s.view.Printer().Println(text)) }
func (s *editSession) note(text string)  { s.check(s.view.Note(text)) }
func (s *editSession) ok(text string)    { s.check(s.view.OK(text)) }
func (s *editSession) warn(text string)  { s.check(s.view.Warn(text)) }
func (s *editSession) fail(text string)  { s.check(s.view.Fail("✗ " + text)) }

// say reports something that has to survive the full redraw of the
// single-key mode; the typed-line mode prints it in place.
func (s *editSession) say(text string) {
	if s.keys != nil {
		s.flash = text
		return
	}
	s.ok(text)
}

func stagedNote(staged []edit.Assignment) string {
	const shown = 4
	parts := make([]string, 0, shown+1)
	for i, a := range staged {
		if i == shown {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, a.String())
	}
	return fmt.Sprintf("［未保存 %d 处修改］ %s", len(staged), strings.Join(parts, "，"))
}
