package render

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/cangyunye/structview-go/model"
)

func showTable(p *Printer, res *model.ParseResult, raw bool, perLine *int) error {
	if len(res.Records) == 0 {
		return p.Println(p.Styled(lipgloss.NewStyle().Faint(true), "（无记录）"))
	}
	first := res.Records[0]
	n := len(first.Fields)
	if perLine != nil && *perLine <= 0 {
		return showBlock(p, res, raw, 0, n)
	}
	limit := 0
	if perLine != nil {
		limit = *perLine
	} else {
		limit = autoPerLine(p, res, raw)
	}
	if limit <= 0 {
		limit = n
	}
	for s := 0; s < n; s += limit {
		e := s + limit
		if e > n {
			e = n
		}
		if s > 0 {
			if err := p.Println(""); err != nil {
				return err
			}
			heading := fmt.Sprintf("── 接上 · 字段 %d-%d/%d（# 同上，同一批记录）", s+1, e, n)
			if err := p.Println(p.Styled(lipgloss.NewStyle().Foreground(lipgloss.Cyan), heading)); err != nil {
				return err
			}
		}
		if err := showBlock(p, res, raw, s, e); err != nil {
			return err
		}
	}
	return nil
}

func autoPerLine(p *Printer, res *model.ParseResult, raw bool) int {
	first := res.Records[0]
	widths := make([]int, len(first.Fields))
	for j, f := range first.Fields {
		w := lipgloss.Width(fieldLabel(f.Name, f.Alias))
		for _, r := range res.Records {
			if j >= len(r.Fields) {
				continue
			}
			v := r.Fields[j].Value
			if r.Fields[j].Missing {
				v = "—"
			} else if raw {
				v = strings.TrimSpace(r.Fields[j].Raw)
			}
			if vw := lipgloss.Width(v); vw > w {
				w = vw
			}
		}
		widths[j] = w
	}
	maxIndex := 1
	for _, r := range res.Records {
		if n := len(strconv.Itoa(r.Index)); n > maxIndex {
			maxIndex = n
		}
	}
	wHash := maxIndex + 3
	// Two columns are used by the left and right frame.
	budget := p.Width - 3
	count, total := 0, wHash
	for _, w := range widths {
		if total+w+3 > budget && count > 0 {
			break
		}
		total += w + 3
		count++
	}
	if count < 1 {
		count = 1
	}
	return count
}

func showBlock(p *Printer, res *model.ParseResult, raw bool, start, end int) error {
	return p.PrintBlock(tableBlockString(p, res, raw, start, end, res.Records))
}

// tableBlockString renders one segment of fields for the given records. The
// interactive viewer calls it with a single page so large files never render
// all rows at once.
func tableBlockString(p *Printer, res *model.ParseResult, raw bool, start, end int, records []model.Record) string {
	first := res.Records[0]
	headers := []string{"#"}
	for _, f := range first.Fields[start:end] {
		headers = append(headers, fieldLabel(f.Name, f.Alias))
	}
	var rows [][]string
	var displayed []model.Record
	for _, r := range records {
		if start >= len(r.Fields) {
			continue
		}
		cells := []string{strconv.Itoa(r.Index)}
		for j := start; j < end; j++ {
			value := ""
			if j < len(r.Fields) {
				f := r.Fields[j]
				if f.Missing {
					value = "—"
				} else if raw {
					value = strings.TrimSpace(f.Raw)
				} else {
					value = f.Value
				}
			}
			cells = append(cells, value)
		}
		rows = append(rows, cells)
		displayed = append(displayed, r)
	}

	styleFunc := func(row, col int) lipgloss.Style {
		if row == table.HeaderRow {
			return headerCellStyle(first, start, raw, col)
		}
		if row < 0 || row >= len(displayed) {
			return baseCell
		}
		rec := displayed[row]
		if col == 0 {
			st := lipgloss.NewStyle().Padding(0, 1).Faint(true).Align(lipgloss.Right)
			if rec.Warning != "" {
				st = st.Foreground(lipgloss.Yellow)
			}
			return st
		}
		idx := start + col - 1
		if idx >= len(rec.Fields) {
			return baseCell
		}
		return bodyCellStyle(rec.Fields[idx], raw, rec.Warning != "")
	}

	tbl := table.New().
		Border(mainBorder()).
		BorderStyle(borderStyle()).
		BorderTop(true).
		BorderBottom(true).
		BorderLeft(true).
		BorderRight(true).
		BorderHeader(true).
		BorderColumn(true).
		BorderRow(false).
		Width(p.Width).
		FitContent().
		Wrap(false).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(styleFunc)
	return tbl.Render()
}

func headerCellStyle(first model.Record, start int, raw bool, col int) lipgloss.Style {
	st := lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(lipgloss.Cyan)
	if col == 0 {
		return st.Align(lipgloss.Right)
	}
	idx := start + col - 1
	if idx < len(first.Fields) {
		st = st.Align(columnAlign(first.Fields[idx].Type, raw))
	}
	return st
}

func bodyCellStyle(f model.Field, raw bool, warning bool) lipgloss.Style {
	st := lipgloss.NewStyle().Padding(0, 1)
	if warning {
		st = st.Foreground(lipgloss.Yellow)
	}
	if f.Missing {
		return st.Faint(true)
	}
	if f.Error != "" {
		st = st.Foreground(lipgloss.Red).Bold(true)
	} else if c, ok := typeColor(f.Type); ok {
		st = st.Foreground(c)
		if f.Type == "int" || f.Type == "dec" || f.Type == "enum" {
			st = st.Bold(true)
		}
	}
	return st.Align(columnAlign(f.Type, raw))
}
