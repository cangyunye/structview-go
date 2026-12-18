package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/cangyunye/structview-go/check"
	"github.com/cangyunye/structview-go/open"
	"github.com/cangyunye/structview-go/render"
)

type checkOptions struct {
	proto     string
	format    string
	delimiter string
	encoding  string
	strict    bool
	noColor   bool
}

func newCheckCmd() *cobra.Command {
	var opts checkOptions
	cmd := &cobra.Command{
		Use:   "check [flags] <file> '<预期表达式>'",
		Short: "按预期表达式检查单个协议文件",
		Long: `按预期表达式检查单个协议文件。表达式是必需的位置参数，可以是空字符串 ""（检查 0 项，直接通过）。

表达式用 ; 分隔多项检查，例如：
  head[1].1 == "H"; body[3].7 == "13502406455"; tail[1].2 == "3"

默认非严格：只比较原始值，不校验声明类型。
--strict 或 SV_CHECK_STRICT 开启后，只额外校验表达式引用字段的声明类型，比较值仍是原始值；
预期值不会转成日期/数字/枚举显示值。--strict=false 可覆盖环境变量。

退出码：0 全部通过或空表达式，1 有检查失败，2 用法/读取/表达式语法错误。`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 2 {
				return usageError{msg: "check 需要文件路径和预期表达式：sv check [--strict] <file> '<表达式>'（表达式可为空字符串）"}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCheck(cmd, args[0], args[1], opts)
		},
	}
	cmd.Flags().StringVarP(&opts.proto, "proto", "p", "", "强制指定协议 spec YAML")
	cmd.Flags().StringVarP(&opts.format, "format", "f", "auto", "强制解析器：auto/fixed/delimited")
	cmd.Flags().StringVarP(&opts.delimiter, "delimiter", "d", "", "强制分隔符（配合 delimited）")
	cmd.Flags().StringVarP(&opts.encoding, "encoding", "e", "", "强制编码，覆盖 spec 声明")
	cmd.Flags().BoolVar(&opts.strict, "strict", false, "额外校验表达式引用字段的声明类型（默认关闭，SV_CHECK_STRICT 可改）")
	cmd.Flags().BoolVar(&opts.noColor, "no-color", false, "禁用彩色输出")
	return cmd
}

func checkStrict(cmd *cobra.Command, flagValue bool) (bool, error) {
	if cmd.Flags().Changed("strict") {
		return flagValue, nil
	}
	raw, ok := os.LookupEnv("SV_CHECK_STRICT")
	if !ok {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "0", "false", "off":
		return false, nil
	case "1", "true", "on":
		return true, nil
	}
	return false, usageError{msg: fmt.Sprintf("无效的 SV_CHECK_STRICT: %s（可用 1/0、true/false、on/off）", raw)}
}

func runCheck(cmd *cobra.Command, path, expr string, opts checkOptions) error {
	strict, err := checkStrict(cmd, opts.strict)
	if err != nil {
		return err
	}
	switch opts.format {
	case "auto", "fixed", "delimited":
	default:
		return usageError{msg: fmt.Sprintf("无效的 --format: %s", opts.format)}
	}
	f, err := open.Open(path, open.Options{
		Proto:     opts.proto,
		Format:    opts.format,
		Delimiter: opts.delimiter,
		Encoding:  opts.encoding,
	})
	if err != nil {
		return usageError{msg: err.Error()}
	}
	res, err := check.Run(check.Input{
		Filename:   f.Filename,
		SpecName:   f.Res.SpecName,
		Format:     f.Res.Fmt,
		Encoding:   f.Res.Encoding,
		LineEnding: f.Res.LineEnding,
		Delimiter:  f.Res.Delimiter,
		Res:        f.Res,
		Spec:       f.Spec,
		Strict:     strict,
	}, expr)
	if err != nil {
		return usageError{msg: err.Error()}
	}
	if err := render.ShowCheck(os.Stdout, render.CheckOptions{
		Filename: f.Filename,
		Res:      f.Res,
		Result:   res,
		Strict:   strict,
		NoColor:  opts.noColor,
	}); err != nil {
		return err
	}
	if res.Failed > 0 {
		return exitStatus(1)
	}
	return nil
}
