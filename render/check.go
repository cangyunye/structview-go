package render

import (
	"io"
	"strconv"

	"charm.land/lipgloss/v2"

	"github.com/cangyunye/structview-go/check"
	"github.com/cangyunye/structview-go/model"
)

// CheckOptions controls sv check's result output.
type CheckOptions struct {
	Filename string
	Res      *model.ParseResult
	Result   *check.Result
	Strict   bool
	NoColor  bool
}

// ShowCheck renders the file header, every expectation result and the final
// pass/fail summary. It is always static.
func ShowCheck(w io.Writer, opts CheckOptions) error {
	p := NewPrinter(w, opts.NoColor)
	if err := showHeader(p, opts.Filename, opts.Res); err != nil {
		return err
	}
	dim := lipgloss.NewStyle().Faint(true)
	green := lipgloss.NewStyle().Foreground(lipgloss.Green)
	red := lipgloss.NewStyle().Foreground(lipgloss.Red).Bold(true)
	cyan := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan)
	yellow := lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	if opts.Strict {
		if err := p.Println(p.Styled(dim, "检查模式：严格（额外校验引用字段的声明类型，比较仍用原始值）")); err != nil {
			return err
		}
	} else {
		if err := p.Println(p.Styled(dim, "检查模式：非严格（只比较原始值，不校验声明类型）")); err != nil {
			return err
		}
	}
	if err := p.Println(p.Styled(cyan, "── 预期检查")); err != nil {
		return err
	}
	if len(opts.Result.Checks) == 0 {
		if err := p.Println(p.Styled(dim, "  （没有检查项）")); err != nil {
			return err
		}
		if err := p.Println(p.Styled(green, "结果：通过（空表达式）")); err != nil {
			return err
		}
		return showWarnings(p, opts.Res.Warnings)
	}
	for _, cr := range opts.Result.Checks {
		if cr.OK {
			line := "  ✓ " + cr.Text
			if cr.HasActual {
				line += "    实际: " + cr.Actual
			}
			if err := p.Println(p.Styled(green, line)); err != nil {
				return err
			}
			continue
		}
		if err := p.Println(p.Styled(red, "  ✗ "+cr.Text)); err != nil {
			return err
		}
		if cr.HasActual {
			if err := p.Println("      实际: " + cr.Actual); err != nil {
				return err
			}
		}
		if cr.HasExpected {
			if err := p.Println("      预期: " + cr.Expected); err != nil {
				return err
			}
		}
		if cr.Reason != "" {
			style := yellow
			if cr.TypeError {
				style = red
			}
			if err := p.Println(p.Styled(style, "      原因: "+cr.Reason)); err != nil {
				return err
			}
		}
	}
	if opts.Result.Failed > 0 {
		line := "结果：失败，共 " + strconv.Itoa(len(opts.Result.Checks)) + " 项，" + strconv.Itoa(opts.Result.Failed) + " 项未通过"
		if err := p.Println(p.Styled(red, line)); err != nil {
			return err
		}
	} else {
		line := "结果：通过，共 " + strconv.Itoa(len(opts.Result.Checks)) + " 项全部通过"
		if err := p.Println(p.Styled(green, line)); err != nil {
			return err
		}
	}
	return showWarnings(p, opts.Res.Warnings)
}
