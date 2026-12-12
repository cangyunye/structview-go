package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/cangyunye/structview-go/config"
	"github.com/cangyunye/structview-go/decode"
	"github.com/cangyunye/structview-go/detect"
	"github.com/cangyunye/structview-go/edit"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/render"
	"github.com/cangyunye/structview-go/spec"
	"github.com/cangyunye/structview-go/textenc"
)

var errFlag = errors.New("flag error")

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }
func (e usageError) Unwrap() error { return errFlag }

var version = "0.3.0"

// Main is the sv entry point; it returns a process exit code.
func Main() int {
	signal.Ignore(syscall.SIGPIPE)
	root := newRoot()
	err := root.Execute()
	if err == nil {
		return 0
	}
	if errors.Is(err, errFlag) {
		fmt.Fprintf(os.Stderr, "✗ %v\n", err)
		return 2
	}
	if errors.Is(err, syscall.EPIPE) {
		return 0
	}
	fmt.Fprintf(os.Stderr, "✗ %v\n", err)
	return 1
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:           "sv",
		Short:         "终端协议文件美化打印工具（定长 / 变长分隔符）",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("sv {{.Version}}\n")
	root.Flags().BoolP("version", "V", false, "version for sv")
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usageError{msg: err.Error()}
	})
	root.AddCommand(newReadCmd(), newDetectCmd(), newSpecCmd())
	return root
}

type readOptions struct {
	proto     string
	format    string
	delimiter string
	encoding  string
	view      string
	raw       bool
	perLine   int
	noColor   bool
	noTUI     bool
	edits     []string
	dryRun    bool
}

func newReadCmd() *cobra.Command {
	var opts readOptions
	var records recordRange
	cmd := &cobra.Command{
		Use:   "read <file>",
		Short: "解析并美化打印协议文件",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRead(cmd, args[0], opts, &records)
		},
	}
	cmd.Flags().StringVarP(&opts.proto, "proto", "p", "", "强制指定协议 spec YAML")
	cmd.Flags().StringVarP(&opts.format, "format", "f", "auto", "强制解析器：auto/fixed/delimited/json")
	cmd.Flags().StringVarP(&opts.delimiter, "delimiter", "d", "", "强制分隔符（配合 delimited）")
	cmd.Flags().StringVarP(&opts.encoding, "encoding", "e", "", "强制编码，覆盖 spec 声明（如 gbk/utf-8/auto）")
	cmd.Flags().StringVarP(&opts.view, "view", "t", "table", "输出形态：table/detail/hex")
	cmd.Flags().BoolVar(&opts.raw, "raw", false, "显示原始值，不做类型格式化")
	cmd.Flags().IntVar(&opts.perLine, "per-line", 0, "table 视图每行字段数（缺省按终端宽度自动估算；0=不分段）")
	cmd.Flags().VarP(&records, "records", "r", "只看指定记录（如 1-5,8）")
	cmd.Flags().StringArrayVar(&opts.edits, "edit", nil,
		"修改指定记录的值：<序号>.<字段>=<值>，可重复（如 3.交易金额=20000）")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "配合 --edit：只预览修改，不写回文件")
	cmd.Flags().BoolVar(&opts.noColor, "no-color", false, "禁用彩色输出")
	cmd.Flags().BoolVar(&opts.noTUI, "no-tui", false, "禁用交互式 TUI（管道/重定向会自动禁用；环境变量 SV_NO_TUI 非空时同效）")
	return cmd
}

// SV_NO_TUI stands in for --no-tui. Any non-empty value disables the viewer,
// the same convention NO_COLOR follows.
const envNoTUI = "SV_NO_TUI"

// noTUI reports whether --no-tui or SV_NO_TUI disabled the interactive view.
func noTUI(flag bool) bool {
	return flag || os.Getenv(envNoTUI) != ""
}

func runRead(cmd *cobra.Command, path string, opts readOptions, records *recordRange) error {
	switch opts.format {
	case "auto", "fixed", "delimited", "json":
	default:
		return usageError{msg: fmt.Sprintf("无效的 --format: %s", opts.format)}
	}
	switch opts.view {
	case "table", "detail", "hex":
	default:
		return usageError{msg: fmt.Sprintf("无效的 --view: %s", opts.view)}
	}

	editReqs, err := parseEditFlags(opts.edits)
	if err != nil {
		return err
	}
	if opts.dryRun && len(editReqs) == 0 {
		return usageError{msg: "--dry-run 需配合 --edit 使用"}
	}
	if len(editReqs) > 0 && path == "-" {
		return usageError{msg: "--edit 需要文件路径，不能编辑 stdin"}
	}

	data, filename, matchName, err := readInput(path)
	if err != nil {
		return err
	}
	s, source, err := resolveSpec(matchName, opts.proto)
	if err != nil {
		return err
	}

	specEnc := ""
	if s != nil {
		specEnc = s.Encoding
	}
	enc, encNotes := textenc.Resolve(specEnc, opts.encoding, data)

	format := opts.format
	var det *detect.Detection
	if format == "auto" {
		if s != nil {
			format = s.Format
		} else {
			format = ""
		}
	}
	if format == "" {
		d := detect.Detect(data)
		det = &d
		format = d.Fmt
		if format == "generic" {
			format = "delimited"
		}
	}
	if format == "json" {
		return fmt.Errorf("Go 精简版未启用 JSON 解析（format: json）；本版只保留定长/分隔符配置驱动解析")
	}
	if format == "fixed" && s == nil {
		return fmt.Errorf("定长解析需要 spec：用 -p 指定，或将 spec 放入 specs/ 目录按文件名匹配")
	}
	generic := s == nil && format == "delimited"

	delimiter := opts.delimiter
	if delimiter == "" && s != nil {
		delimiter = s.Delimiter
	}
	if delimiter == "" && format == "delimited" && det != nil {
		delimiter = det.Delimiter
	}

	if len(editReqs) > 0 {
		er, err := edit.Apply(data, s, format, enc, delimiter, editReqs)
		if err != nil {
			return err
		}
		if err := printEditResult(path, er, opts.dryRun, opts.noColor); err != nil {
			return err
		}
		if opts.dryRun || len(er.Changes) == 0 {
			return nil
		}
		return writeFileAtomic(path, er.Data)
	}

	res, err := decode.Parse(data, s, format, enc, delimiter)
	if err != nil {
		return err
	}
	if generic {
		res.Fmt = "generic"
	}
	res.LineEnding, _ = detect.DetectLineEnding(data, res.Encoding)
	if res.LineEnding == "mixed" {
		res.Warnings = append(res.Warnings, "行尾混用 CRLF/LF/CR（对账文件通常要求统一行尾），已按各自行尾正常切分")
	}

	var extra []string
	if source != "" {
		extra = append(extra, "spec 来源: "+source)
	}
	extra = append(extra, encNotes...)
	if generic {
		extra = append(extra, "未匹配到 spec，使用兜底解析；可先运行 sv detect 查看识别详情")
	}

	if records.active {
		filtered := res.Records[:0]
		for _, r := range res.Records {
			if records.set[r.Index] {
				filtered = append(filtered, r)
			}
		}
		res.Records = filtered
	}

	var perLine *int
	if cmd.Flags().Changed("per-line") {
		v := opts.perLine
		perLine = &v
	}
	return render.Show(os.Stdout, res, render.Options{
		Filename:   filename,
		View:       opts.view,
		Raw:        opts.raw,
		PerLine:    perLine,
		NoColor:    opts.noColor,
		NoTUI:      noTUI(opts.noTUI),
		Data:       data,
		ExtraLines: extra,
	})
}

func newDetectCmd() *cobra.Command {
	var noColor bool
	cmd := &cobra.Command{
		Use:   "detect <file>",
		Short: "识别文件的协议/编码/分隔符",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDetect(args[0], noColor)
		},
	}
	cmd.Flags().BoolVar(&noColor, "no-color", false, "禁用彩色输出")
	return cmd
}

func runDetect(path string, noColor bool) error {
	data, filename, matchName, err := readInput(path)
	if err != nil {
		return err
	}
	det := detect.Detect(data)
	s, source, err := resolveSpec(matchName, "")
	if err != nil {
		return err
	}
	p := render.NewPrinter(os.Stdout, noColor)
	bold := lipgloss.NewStyle().Bold(true)
	dim := lipgloss.NewStyle().Faint(true)
	green := lipgloss.NewStyle().Foreground(lipgloss.Green)
	if err := p.Println(p.Styled(bold, filename) + p.Styled(dim, fmt.Sprintf("  （%d 字节）", len(data)))); err != nil {
		return err
	}
	line := func(label, value string, useDim bool) error {
		st := lipgloss.NewStyle()
		if useDim {
			st = dim
		}
		return p.Println(p.Styled(bold, fmt.Sprintf("  %-6s", label)) + p.Styled(st, value))
	}

	encDesc := det.Encoding
	if len(det.EncodingNotes) > 0 {
		encDesc += "；" + strings.Join(det.EncodingNotes, "；")
	}
	if err := line("编码", encDesc, false); err != nil {
		return err
	}
	if err := line("行尾", det.LineEndingDesc, det.LineEnding == "unix"); err != nil {
		return err
	}
	var lens []int
	for _, n := range det.LineLens {
		if n > 0 {
			lens = append(lens, n)
		}
	}
	if len(lens) > 0 {
		minLen, maxLen := lens[0], lens[0]
		for _, n := range lens {
			if n < minLen {
				minLen = n
			}
			if n > maxLen {
				maxLen = n
			}
		}
		desc := fmt.Sprintf("%d 个非空行，行长 %d–%d 字节", len(lens), minLen, maxLen)
		if minLen == maxLen {
			desc += "（完全一致 → 定长特征）"
		}
		if err := line("行长", desc, false); err != nil {
			return err
		}
	} else {
		if err := line("行长", "无内容", false); err != nil {
			return err
		}
	}
	delim := "未检出"
	if det.Delimiter != "" {
		delim = repr(det.Delimiter)
	}
	if err := line("分隔符", delim, false); err != nil {
		return err
	}
	fmtDesc := detectFmtDesc[det.Fmt]
	if fmtDesc == "" {
		fmtDesc = det.Fmt
	}
	if len(det.Notes) > 0 {
		fmtDesc += "；" + strings.Join(det.Notes, "；")
	}
	if err := line("格式", fmtDesc, false); err != nil {
		return err
	}
	if s != nil {
		if err := line("spec", s.Name+" ← "+source, false); err != nil {
			return err
		}
	} else {
		if err := line("spec", "未命中（可编写 spec 用 match 匹配，或用 --proto 强制）", true); err != nil {
			return err
		}
	}

	var suggestion string
	switch {
	case s != nil:
		suggestion = "sv read " + path
	case det.Fmt == "delimited":
		suggestion = "sv read " + path + " -f delimited -d " + det.Delimiter
	case det.Fmt == "fixed":
		suggestion = "sv read " + path + " -f fixed -p <spec.yaml>   # 先编写 spec 指定字段边界"
	case det.Fmt == "json":
		suggestion = "当前 Go 精简版未启用 JSON 解析"
	default:
		suggestion = "sv read " + path + "   # 兜底表格；或用 -f/-d/-e 强制解析"
	}
	return p.Println(p.Styled(green, "  建议: "+suggestion))
}

func newSpecCmd() *cobra.Command {
	specCmd := &cobra.Command{Use: "spec", Short: "spec 工具"}
	var noColor bool
	check := &cobra.Command{
		Use:   "check <spec>",
		Short: "校验 spec",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSpecCheck(args[0], noColor)
		},
	}
	check.Flags().BoolVar(&noColor, "no-color", false, "禁用彩色输出")
	specCmd.AddCommand(check)
	return specCmd
}

func runSpecCheck(path string, noColor bool) error {
	s, err := spec.LoadSpec(path)
	if err != nil {
		return err
	}
	p := render.NewPrinter(os.Stdout, noColor)
	green := lipgloss.NewStyle().Foreground(lipgloss.Green)
	yellow := lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	cyanBold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan)
	if err := p.Println(p.Styled(green, "✓ spec 合法："+s.Name)); err != nil {
		return err
	}
	info := fmt.Sprintf("  format=%s  encoding=%s  match=%s", s.Format, s.Encoding, matchList(s.Match))
	if s.Delimiter != "" {
		info += "  delimiter=" + repr(s.Delimiter)
	}
	if s.RecordLen > 0 {
		info += fmt.Sprintf("  record_len=%dB", s.RecordLen)
	}
	if s.AllowShort {
		info += "  allow_short=true"
	}
	if err := p.Println(info); err != nil {
		return err
	}
	if err := render.FieldsTable(p, s.Fields); err != nil {
		return err
	}
	for _, sec := range []struct {
		title  string
		name   string
		fields []model.FieldDef
	}{
		{"文件头", s.HeaderName, s.HeaderFields},
		{"文件尾", s.TailName, s.TailFields},
	} {
		if len(sec.fields) == 0 {
			continue
		}
		title := "── " + sec.title
		if sec.name != "" {
			title += " · " + sec.name
		}
		if err := p.Println(p.Styled(cyanBold, title)); err != nil {
			return err
		}
		if err := render.FieldsTable(p, sec.fields); err != nil {
			return err
		}
	}
	for _, w := range s.Warnings {
		if err := p.Println(p.Styled(yellow, "⚠ "+w)); err != nil {
			return err
		}
	}
	return nil
}

// recordRange is the pflag.Value for -r/--records.
type recordRange struct {
	active bool
	set    map[int]bool
}

func (r *recordRange) String() string { return "" }
func (r *recordRange) Type() string   { return "range" }
func (r *recordRange) Set(s string) error {
	set := make(map[int]bool)
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			bits := strings.SplitN(part, "-", 2)
			a, err1 := strconv.Atoi(strings.TrimSpace(bits[0]))
			b, err2 := strconv.Atoi(strings.TrimSpace(bits[1]))
			if err1 != nil || err2 != nil || b < a {
				return fmt.Errorf("无效的记录范围: %q", s)
			}
			for i := a; i <= b; i++ {
				set[i] = true
			}
		} else {
			n, err := strconv.Atoi(part)
			if err != nil {
				return fmt.Errorf("无效的记录范围: %q", s)
			}
			set[n] = true
		}
	}
	if len(set) == 0 {
		return fmt.Errorf("无效的记录范围: %q", s)
	}
	r.active = true
	r.set = set
	return nil
}

func readInput(path string) ([]byte, string, string, error) {
	if path == "-" {
		data, err := io.ReadAll(os.Stdin)
		return data, "stdin", "-", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", "", fmt.Errorf("文件不存在: %s", path)
		}
		return nil, "", "", err
	}
	return data, filepath.Base(path), path, nil
}

func resolveSpec(matchName, proto string) (*spec.Spec, string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, "", err
	}
	if proto != "" {
		// Explicit --proto paths stay relative to the caller's cwd.
		s, err := spec.LoadSpec(resolvePath(cwd, proto))
		if err != nil {
			return nil, "", err
		}
		return s, "CLI --proto " + proto, nil
	}
	exe, _ := os.Executable()
	base := config.FindBase(exe, cwd)
	cfg, err := config.Load(base)
	if err != nil {
		return nil, "", err
	}
	for _, ov := range cfg.Overrides {
		if spec.MatchGlob(ov.Glob, filepath.Base(matchName)) {
			s, err := spec.LoadSpec(resolvePath(base, ov.Spec))
			if err != nil {
				return nil, "", err
			}
			return s, fmt.Sprintf("项目配置 overrides['%s'] → %s", ov.Glob, ov.Spec), nil
		}
	}
	s, _ := spec.FindSpec(matchName, cfg.SearchDirs(base))
	if s != nil {
		return s, "spec match: " + s.Path, nil
	}
	return nil, "", nil
}

func resolvePath(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(base, p)
}

func repr(s string) string {
	if s == "\t" {
		return `'\t'`
	}
	return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
}

func matchList(m []string) string {
	if len(m) == 0 {
		return "—"
	}
	parts := make([]string, len(m))
	for i, s := range m {
		parts[i] = "'" + s + "'"
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

var detectFmtDesc = map[string]string{
	"fixed":     "定长",
	"delimited": "变长分隔符",
	"json":      "JSON",
	"generic":   "未识别（将走兜底表格）",
}
