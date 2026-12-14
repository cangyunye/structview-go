package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/cangyunye/structview-go/edit"
	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/open"
	"github.com/cangyunye/structview-go/render"
	"github.com/cangyunye/structview-go/termenc"
)

// errFileChanged is returned when another program modified the file between
// the moment it was read and the moment it would have been written back.
var errFileChanged = errors.New("文件在编辑期间被其他程序修改，未写入；请重新运行 sv edit")

type editOptions struct {
	proto     string
	format    string
	delimiter string
	encoding  string
	dryRun    bool
	out       string
	stdout    bool
	verbose   bool
	json      bool
	noColor   bool
}

func newEditCmd() *cobra.Command {
	var opts editOptions
	cmd := &cobra.Command{
		Use:   "edit <file> ['#<记录>.<字段>=<值>' ...]",
		Short: "修改协议文件中的字段值并写回",
		Long: `按 jq 风格的表达式修改协议文件里的字段值，默认原子写回原文件。

表达式：  #<记录>.<字段>=<值>
  记录    #3 第 3 条体记录    #1-5 闭区间    #1,3,7 列表    #* 全部体记录
          #0 文件头（需 .head.yaml）         #-1 文件尾（需 .tail.yaml）
  字段    .交易金额 按字段名    ["含.或空格的字段"]    [3] 第 3 列
  值      裸值自动去掉首尾空格；含 ; 或首尾空格时用双引号："含;分号"
  多个赋值写成多个参数，或在一个参数里用 ; 分隔。

示例:
  sv edit T1.111.2020.csv '#3.交易金额 = 200.00'
  sv edit T1.111.2020.csv '#*.状态 = "00"'
  sv edit T1.111.2020.csv '#1-5.状态 = "01"' '#9.备注 = "人工核对"'
  sv edit T1.111.2020.csv --dry-run '#*.状态 = "00"'

不带表达式且 stdin 是终端时进入交互模式。退出码：0 成功，1 数据/校验错误，2 用法错误。`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 {
				return usageError{msg: "edit 需要一个文件路径：sv edit <file> '#N.字段=值'"}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEdit(args, opts)
		},
	}
	cmd.Flags().StringVarP(&opts.proto, "proto", "p", "", "强制指定协议 spec YAML")
	cmd.Flags().StringVarP(&opts.format, "format", "f", "auto", "强制解析器：auto/fixed/delimited")
	cmd.Flags().StringVarP(&opts.delimiter, "delimiter", "d", "", "强制分隔符（配合 delimited）")
	cmd.Flags().StringVarP(&opts.encoding, "encoding", "e", "", "强制编码，覆盖 spec 声明（如 gbk/utf-8/auto）")
	cmd.Flags().BoolVarP(&opts.dryRun, "dry-run", "n", false, "只预览修改，不写文件")
	cmd.Flags().StringVarP(&opts.out, "out", "o", "", "写到副本，原文件不动")
	cmd.Flags().BoolVar(&opts.stdout, "stdout", false, "把修改后的完整内容输出到 stdout，摘要走 stderr")
	cmd.Flags().BoolVar(&opts.verbose, "verbose", false, "逐条列出批量修改")
	cmd.Flags().BoolVar(&opts.json, "json", false, "输出机器可读的 JSON 摘要")
	cmd.Flags().BoolVar(&opts.noColor, "no-color", false, "禁用彩色输出")
	return cmd
}

// editMode names where the edited bytes go.
type editMode string

const (
	modeWrite  editMode = "write"
	modeCopy   editMode = "copy"
	modeStdout editMode = "stdout"
	modeDryRun editMode = "dry-run"
)

func (o editOptions) mode() editMode {
	switch {
	case o.dryRun:
		return modeDryRun
	case o.stdout:
		return modeStdout
	case o.out != "":
		return modeCopy
	}
	return modeWrite
}

// summaryWriter is where the summary goes: stderr once the edited content
// takes over stdout.
func (o editOptions) summaryWriter() io.Writer {
	if o.stdout {
		return os.Stderr
	}
	return os.Stdout
}

func runEdit(args []string, opts editOptions) error {
	switch opts.format {
	case "auto", "fixed", "delimited":
	default:
		return usageError{msg: fmt.Sprintf("无效的 --format: %s", opts.format)}
	}
	path := args[0]
	if path == "-" {
		return usageError{msg: "不能编辑 stdin（-）：请给出文件路径"}
	}
	switch {
	case opts.dryRun && opts.out != "":
		return usageError{msg: "--dry-run 不写文件，不能与 -o 同时使用"}
	case opts.dryRun && opts.stdout:
		return usageError{msg: "--dry-run 只预览，不能与 --stdout 同时使用"}
	case opts.out != "" && opts.stdout:
		return usageError{msg: "-o 与 --stdout 只能选一个"}
	}
	assigns, err := edit.ParseAssignments(args[1:])
	if err != nil {
		return usageError{msg: err.Error()}
	}
	if len(assigns) == 0 && !stdinIsTerminal() {
		return usageError{msg: "没有给出修改表达式，且 stdin 不是终端：请用 '#N.字段=值' 表达式，或加 --stdout"}
	}

	f, err := open.Open(path, open.Options{
		Proto:     opts.proto,
		Format:    opts.format,
		Delimiter: opts.delimiter,
		Encoding:  opts.encoding,
	})
	if err != nil {
		return err
	}
	doc, err := edit.Open(f.Data, f.Spec, f.Format, f.Encoding, f.Delimiter)
	if err != nil {
		return err
	}
	if len(assigns) == 0 {
		ui := io.Writer(os.Stdout)
		if opts.stdout {
			ui = os.Stderr
		}
		return runEditInteractive(ui, editStdin, f, doc, opts)
	}
	res, err := doc.Build(assigns, edit.Strict)
	if err != nil {
		if opts.json {
			writeJSON(opts.summaryWriter(), jsonError(err))
		}
		return err
	}
	return finishEdit(f, res, opts)
}

// finishEdit stores the edited bytes where the options say and prints the
// summary. A dry run, and an in-place edit that changes nothing, write
// nothing; a copy or --stdout always produces the complete file so scripts
// get the same result whether or not anything changed.
func finishEdit(f *open.File, res *edit.Result, opts editOptions) error {
	mode := opts.mode()
	stored := false
	if mode != modeDryRun && (len(res.Changes) > 0 || mode != modeWrite) {
		if err := store(f, res, opts); err != nil {
			if opts.json {
				writeJSON(opts.summaryWriter(), jsonError(err))
			}
			return err
		}
		stored = true
	}
	if opts.json {
		return writeJSON(opts.summaryWriter(), editJSONSummary(f, res, opts, stored))
	}
	return printEditSummary(opts.summaryWriter(), f, res, opts)
}

func store(f *open.File, res *edit.Result, opts editOptions) error {
	switch opts.mode() {
	case modeStdout:
		_, err := os.Stdout.Write(res.Data)
		return err
	case modeCopy:
		return edit.WriteFileAtomic(termenc.Path(opts.out), res.Data)
	}
	// In place: never overwrite changes another program made meanwhile.
	if current, err := os.ReadFile(termenc.Path(f.Path)); err == nil && !bytes.Equal(current, f.Data) {
		return errFileChanged
	}
	return edit.WriteFileAtomic(termenc.Path(f.Path), res.Data)
}

// maxValues is how many distinct old values a batch summary lists.
const maxValues = 5

// listLimit is how many changes a group may have and still be listed record
// by record; larger groups are aggregated into one line.
const listLimit = 5

func printEditSummary(w io.Writer, f *open.File, res *edit.Result, opts editOptions) error {
	p := render.NewPrinter(w, opts.noColor)
	dim := lipgloss.NewStyle().Faint(true)
	yellow := lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	green := lipgloss.NewStyle().Foreground(lipgloss.Green)

	if len(res.Changes) == 0 {
		if err := p.Println(p.Styled(yellow, "· 目标字段已是相同值，文件未改动")); err != nil {
			return err
		}
		for _, g := range res.Groups {
			if err := p.Println(p.Styled(dim, noOpLine(g))); err != nil {
				return err
			}
		}
		return nil
	}

	label, style := "✓ 已修改", green
	target := f.Path
	switch opts.mode() {
	case modeDryRun:
		label, style = "预演（未写入）", yellow
	case modeCopy:
		label, target = "✓ 已写入副本", opts.out
	case modeStdout:
		label = "✓ 已输出到 stdout"
	}
	meta := res.Encoding
	if le := render.LineEndingLabel(res.LineEnding); le != "" {
		meta += " · " + le
	}
	if err := p.Println(p.Styled(style, label) + " " + target +
		p.Styled(dim, "（"+meta+"）")); err != nil {
		return err
	}

	for _, g := range res.Groups {
		if len(g.Changes) == 0 {
			if err := p.Println(p.Styled(dim, noOpLine(g))); err != nil {
				return err
			}
			continue
		}
		if opts.verbose || len(g.Changes) <= listLimit {
			for _, ch := range g.Changes {
				if err := p.Println(changeLine(ch)); err != nil {
					return err
				}
			}
		} else {
			if err := p.Println(groupLine(g)); err != nil {
				return err
			}
			if err := p.Println(p.Styled(dim, "  样例："+sampleLine(g.Changes))); err != nil {
				return err
			}
		}
		if len(g.NoOps) > 0 {
			if opts.verbose {
				for _, ch := range g.NoOps {
					if err := p.Println(p.Styled(dim, "  "+noOpChange(ch))); err != nil {
						return err
					}
				}
			}
			line := fmt.Sprintf("  其中 %s 条已是 %s，未改动", thousands(len(g.NoOps)), rawWithDisplay(g.NewValue, g.NewRaw))
			if err := p.Println(p.Styled(dim, line)); err != nil {
				return err
			}
		}
	}

	if opts.dryRun {
		const capLines = 20
		for i, lc := range res.Lines {
			if !opts.verbose && i == capLines {
				rest := fmt.Sprintf("  … 其余 %s 行略，加 --verbose 查看", thousands(len(res.Lines)-capLines))
				if err := p.Println(p.Styled(dim, rest)); err != nil {
					return err
				}
				break
			}
			if err := p.Println(p.Styled(dim, fmt.Sprintf("  行%d 旧: %s", lc.LineNo, lc.Old))); err != nil {
				return err
			}
			if err := p.Println(p.Styled(dim, fmt.Sprintf("  行%d 新: %s", lc.LineNo, lc.New))); err != nil {
				return err
			}
		}
	}

	verb := "改写"
	if len(res.Lines) <= listLimit {
		verb = "仅改写"
	}
	rest := res.TotalLines - len(res.Lines)
	return p.Println(p.Styled(dim, fmt.Sprintf("  %s %s 行，其余 %s 行保持原样",
		verb, thousands(len(res.Lines)), thousands(rest))))
}

// changeLine describes one changed field:
//
//	记录 #2（行3）交易金额：25000.00 → 300.00  [原始 2500000 → 30000]
func changeLine(ch edit.Change) string {
	line := fmt.Sprintf("  %s（行%d）%s：%s → %s",
		edit.RecordLabel(ch.Part, ch.Record), ch.LineNo, ch.FieldName, shown(ch.OldValue), shown(ch.NewValue))
	if ch.OldRaw != ch.OldValue || ch.NewRaw != ch.NewValue {
		line += fmt.Sprintf("  [原始 %s → %s]", shown(field.Visible(ch.OldRaw)), shown(field.Visible(ch.NewRaw)))
	}
	if ch.Pad != "" {
		line += "（" + ch.Pad + "）"
	}
	if ch.Token != "" && ch.Token != ch.NewRaw {
		line += fmt.Sprintf("  [写入 %s]", ch.Token)
	}
	return line
}

// shown is a value as a summary prints it. An empty one is written "" so an
// arrow never ends in nothing.
func shown(value string) string {
	if value == "" {
		return `""`
	}
	return value
}

// groupLine aggregates one batch assignment:
//
//	#*.状态 → 00（成功）：修改 1,000 条（旧值 01×900、02×100）
func groupLine(g edit.Group) string {
	sel := "#" + strings.TrimPrefix(g.Assignment.Selector, "#")
	line := fmt.Sprintf("  %s.%s → %s：修改 %s 条",
		sel, g.FieldName, rawWithDisplay(g.NewValue, g.NewRaw), thousands(len(g.Changes)))
	if olds := oldValueSummary(g.Changes); olds != "" {
		line += "（旧值 " + olds + "）"
	}
	return line
}

// oldValueSummary counts the old raw values of a batch, most frequent first:
// "01×900、02×100".
func oldValueSummary(changes []edit.Change) string {
	counts := make(map[string]int)
	var order []string
	for _, ch := range changes {
		if counts[ch.OldRaw] == 0 {
			order = append(order, ch.OldRaw)
		}
		counts[ch.OldRaw]++
	}
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
	if len(order) > maxValues {
		order = order[:maxValues]
	}
	parts := make([]string, len(order))
	for i, k := range order {
		parts[i] = fmt.Sprintf("%s×%d", k, counts[k])
	}
	return strings.Join(parts, "、")
}

// sampleLine names the first few records of a batch: "#2（行3）、#17（行18）".
func sampleLine(changes []edit.Change) string {
	const samples = 3
	var parts []string
	for i, ch := range changes {
		if i == samples {
			break
		}
		name := fmt.Sprintf("#%d", ch.Record)
		if ch.Part != edit.Body {
			name = edit.RecordLabel(ch.Part, ch.Record)
		}
		parts = append(parts, fmt.Sprintf("%s（行%d）", name, ch.LineNo))
	}
	return strings.Join(parts, "、") + "..."
}

func noOpLine(g edit.Group) string {
	value := rawWithDisplay(g.NewValue, g.NewRaw)
	if g.TargetCount == 1 {
		ch := g.NoOps[0]
		return fmt.Sprintf("  %s（行%d）%s：已是 %s，未改动",
			edit.RecordLabel(ch.Part, ch.Record), ch.LineNo, ch.FieldName, value)
	}
	sel := "#" + strings.TrimPrefix(g.Assignment.Selector, "#")
	return fmt.Sprintf("  %s.%s：%s 条已是 %s，未改动", sel, g.FieldName, thousands(g.TargetCount), value)
}

func noOpChange(ch edit.Change) string {
	return fmt.Sprintf("%s（行%d）%s：已是 %s，未改动",
		edit.RecordLabel(ch.Part, ch.Record), ch.LineNo, ch.FieldName, rawWithDisplay(ch.NewValue, ch.NewRaw))
}

// rawWithDisplay shows the protocol value first and the display value in
// parentheses when they differ: "00（成功）".
func rawWithDisplay(value, raw string) string {
	if value == raw {
		return shown(raw)
	}
	return shown(raw) + "（" + value + "）"
}

// thousands formats n with comma group separators: 1000 -> "1,000".
func thousands(n int) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// --- JSON summary ---

type editJSONChange struct {
	Part    string `json:"part"`
	Record  int    `json:"record"`
	Line    int    `json:"line"`
	FieldNo int    `json:"field_no"`
	Field   string `json:"field"`
	Alias   string `json:"alias,omitempty"`
	OldRaw  string `json:"old_raw"`
	NewRaw  string `json:"new_raw"`
	Old     string `json:"old"`
	New     string `json:"new"`
	Token   string `json:"token,omitempty"`
	Pad     string `json:"pad,omitempty"`
}

type editJSON struct {
	File         string           `json:"file"`
	Out          string           `json:"out"`
	Mode         string           `json:"mode"`
	Written      bool             `json:"written"`
	Changed      bool             `json:"changed"`
	Encoding     string           `json:"encoding"`
	LineEnding   string           `json:"line_ending"`
	TotalLines   int              `json:"total_lines"`
	ChangedLines int              `json:"changed_lines"`
	Changes      []editJSONChange `json:"changes"`
	NoOps        []editJSONChange `json:"noop"`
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

func jsonChanges(changes []edit.Change) []editJSONChange {
	out := make([]editJSONChange, 0, len(changes))
	for _, ch := range changes {
		out = append(out, editJSONChange{
			Part: partName(ch.Part), Record: ch.Record, Line: ch.LineNo, FieldNo: ch.FieldNo,
			Field: ch.FieldName, Alias: ch.FieldAlias,
			OldRaw: ch.OldRaw, NewRaw: ch.NewRaw, Old: ch.OldValue, New: ch.NewValue,
			Token: ch.Token, Pad: ch.Pad,
		})
	}
	return out
}

func editJSONSummary(f *open.File, res *edit.Result, opts editOptions, stored bool) editJSON {
	out := ""
	switch opts.mode() {
	case modeCopy:
		out = opts.out
	case modeStdout:
		out = "stdout"
	}
	return editJSON{
		File:         f.Path,
		Out:          out,
		Mode:         string(opts.mode()),
		Written:      stored,
		Changed:      len(res.Changes) > 0,
		Encoding:     res.Encoding,
		LineEnding:   res.LineEnding,
		TotalLines:   res.TotalLines,
		ChangedLines: len(res.Lines),
		Changes:      jsonChanges(res.Changes),
		NoOps:        jsonChanges(res.NoOps),
	}
}

// jsonFailure is one record that could not take its assignment.
type jsonFailure struct {
	Part    string `json:"part"`
	Record  int    `json:"record"`
	Line    int    `json:"line"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

func jsonError(err error) any {
	var plan *edit.PlanError
	if errors.As(err, &plan) {
		failures := make([]jsonFailure, 0, len(plan.Failures))
		for _, f := range plan.Failures {
			failures = append(failures, jsonFailure{
				Part: partName(f.Part), Record: f.Record, Line: f.LineNo,
				Field: f.FieldName, Message: f.Message,
			})
		}
		return struct {
			Error    string        `json:"error"`
			Failures []jsonFailure `json:"failures"`
		}{err.Error(), failures}
	}
	return struct {
		Error string `json:"error"`
	}{err.Error()}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
