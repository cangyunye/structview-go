package render

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/textenc"
)

func showDetail(p *Printer, res *model.ParseResult, raw bool) error {
	if len(res.Records) == 0 {
		return p.Println(p.Styled(lipgloss.NewStyle().Faint(true), "（无记录）"))
	}
	total := len(res.Records)
	fixed := false
	for _, f := range res.Records[0].Fields {
		if f.Offset != nil {
			fixed = true
			break
		}
	}
	for _, r := range res.Records {
		head := p.Styled(lipgloss.NewStyle().Bold(true), fmt.Sprintf("记录 %d/%d", r.Index, total))
		if r.LineNo > 0 {
			head += p.Styled(lipgloss.NewStyle().Faint(true), fmt.Sprintf("  (行 %d)", r.LineNo))
		}
		if err := p.Println(head); err != nil {
			return err
		}
		if r.Warning != "" {
			if err := p.Println(p.Styled(lipgloss.NewStyle().Foreground(lipgloss.Yellow), "⚠ "+r.Warning)); err != nil {
				return err
			}
		}
		headers := []string{"#", "字段", "原始值", "解析值", "类型"}
		if fixed {
			headers = append(headers, "偏移")
		}
		rows := make([][]string, 0, len(r.Fields))
		styles := make([][]lipgloss.Style, 0, len(r.Fields))
		for j, f := range r.Fields {
			shown := f.Value
			if raw {
				shown = strings.TrimSpace(f.Raw)
			}
			n := textenc.EncodeLen(strings.TrimSpace(f.Raw), res.Encoding)
			parsed := fmt.Sprintf("%s(%d)", shown, n)
			if f.Missing {
				parsed = "— 未提供"
			} else if f.Error != "" && !raw {
				parsed += "  ⚠ " + f.Error
			}
			rawVisible := ""
			if f.Raw != "" && !f.Missing {
				rawVisible = field.Visible(f.Raw)
			}
			cells := []string{
				strconv.Itoa(j + 1),
				f.Name,
				rawVisible,
				parsed,
				typeDesc(f),
			}
			rowStyles := []lipgloss.Style{
				lipgloss.NewStyle().Padding(0, 1).Faint(true).Align(lipgloss.Right),
				lipgloss.NewStyle().Padding(0, 1).Bold(true),
				lipgloss.NewStyle().Padding(0, 1).Faint(true),
				valueStyle(f),
				typeStyle(f.Type).Padding(0, 1),
			}
			if fixed {
				rng := ""
				if f.Offset != nil {
					length := 0
					if f.Length != nil {
						length = *f.Length
					}
					rng = fmt.Sprintf("[%d,%d)", *f.Offset, *f.Offset+length)
				}
				cells = append(cells, rng)
				rowStyles = append(rowStyles, lipgloss.NewStyle().Padding(0, 1).Faint(true))
			}
			rows = append(rows, cells)
			styles = append(styles, rowStyles)
		}
		headerStyles := sectionHeaderStyles(len(headers))
		headerStyles[0] = baseHeaderCell.Align(lipgloss.Right)
		if err := simpleTable(p, headers, rows, headerStyles, styles); err != nil {
			return err
		}
	}
	return nil
}

func valueStyle(f model.Field) lipgloss.Style {
	st := lipgloss.NewStyle().Padding(0, 1)
	if f.Missing {
		return st.Faint(true)
	}
	if f.Error != "" {
		return st.Foreground(lipgloss.Red)
	}
	if c, ok := typeColor(f.Type); ok {
		return st.Foreground(c)
	}
	return st
}

func typeDesc(f model.Field) string {
	t := f.Type
	if t == "" {
		t = "str"
	}
	if f.Name == "…尾料" {
		return t
	}
	if f.Length != nil {
		if t == "dec" && f.Scale != nil {
			return fmt.Sprintf("%s(%d,%d)", t, *f.Length, *f.Scale)
		}
		return fmt.Sprintf("%s(%d)", t, *f.Length)
	}
	if t == "dec" && f.Scale != nil {
		return fmt.Sprintf("%s(%d)", t, *f.Scale)
	}
	return t
}
