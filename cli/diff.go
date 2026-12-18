package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/cangyunye/structview-go/diff"
	"github.com/cangyunye/structview-go/open"
	"github.com/cangyunye/structview-go/render"
)

type diffOptions struct {
	proto     string
	format    string
	delimiter string
	encoding  string
	view      string
	noColor   bool
}

func newDiffCmd() *cobra.Command {
	var opts diffOptions
	cmd := &cobra.Command{
		Use:   "diff <left> <right>",
		Short: "比较两个协议文件的差异",
		Long: `按共用协议解析两个文件，按原始序号位置比较头部、体、尾部，不做排序。
比较基于字段原始值，不使用格式化后的显示值。

输出形态由 -t/--view 或 SV_DIFF_VIEW 控制（参数优先，缺省 diff）：
  diff    只输出差异
  detail  输出完整文档，并多一列“差异”（静态输出，不进入 TUI）
  json    结构化结果；编码跟随终端 locale，需要 UTF-8 时设 SV_IOENCODING=utf-8

退出码：0 无差异，1 有差异，2 用法/读取/协议错误。`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 2 {
				return usageError{msg: "diff 需要两个文件：sv diff [flags] <left> <right>"}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDiff(cmd, args[0], args[1], opts)
		},
	}
	cmd.Flags().StringVarP(&opts.proto, "proto", "p", "", "两侧共用协议 spec YAML")
	cmd.Flags().StringVarP(&opts.format, "format", "f", "auto", "强制解析器：auto/fixed/delimited")
	cmd.Flags().StringVarP(&opts.delimiter, "delimiter", "d", "", "强制分隔符（配合 delimited）")
	cmd.Flags().StringVarP(&opts.encoding, "encoding", "e", "", "强制编码，覆盖 spec 声明")
	cmd.Flags().StringVarP(&opts.view, "view", "t", "", "输出形态：diff/detail/json（缺省 diff，SV_DIFF_VIEW 可改）")
	cmd.Flags().BoolVar(&opts.noColor, "no-color", false, "禁用彩色输出")
	return cmd
}

func diffView(cmd *cobra.Command, flagValue string) (string, error) {
	view, source := flagValue, "--view"
	if !cmd.Flags().Changed("view") {
		if v := os.Getenv("SV_DIFF_VIEW"); v != "" {
			view, source = v, "SV_DIFF_VIEW"
		}
	}
	if view == "" {
		view = "diff"
	}
	switch view {
	case "diff", "detail", "json":
		return view, nil
	}
	return "", usageError{msg: fmt.Sprintf("无效的 %s: %s", source, view)}
}

func runDiff(cmd *cobra.Command, leftPath, rightPath string, opts diffOptions) error {
	view, err := diffView(cmd, opts.view)
	if err != nil {
		return err
	}
	switch opts.format {
	case "auto", "fixed", "delimited":
	default:
		return usageError{msg: fmt.Sprintf("无效的 --format: %s", opts.format)}
	}
	left, right, err := open.OpenShared(leftPath, rightPath, open.Options{
		Proto:     opts.proto,
		Format:    opts.format,
		Delimiter: opts.delimiter,
		Encoding:  opts.encoding,
	})
	if err != nil {
		return usageError{msg: err.Error()}
	}
	res := diff.Compare(diffInputOf(left), diffInputOf(right))
	if err := render.ShowDiff(os.Stdout, res, render.DiffOptions{View: view, NoColor: opts.noColor}); err != nil {
		return err
	}
	if res.HasDifferences() {
		return exitStatus(1)
	}
	return nil
}

func diffInputOf(f *open.File) diff.Input {
	return diff.Input{
		Filename:   f.Filename,
		SpecName:   f.Res.SpecName,
		Format:     f.Res.Fmt,
		Encoding:   f.Res.Encoding,
		LineEnding: f.Res.LineEnding,
		Delimiter:  f.Res.Delimiter,
		Generic:    f.Generic,
		Res:        f.Res,
	}
}
