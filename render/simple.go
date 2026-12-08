package render

import (
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

var baseHeaderCell = lipgloss.NewStyle().Padding(0, 1)

func simpleTable(p *Printer, headers []string, rows [][]string, headerStyles []lipgloss.Style, bodyStyles [][]lipgloss.Style) error {
	styleFunc := func(row, col int) lipgloss.Style {
		if row == table.HeaderRow {
			if col < len(headerStyles) {
				return headerStyles[col]
			}
			return baseHeaderCell
		}
		if row >= 0 && row < len(bodyStyles) && col < len(bodyStyles[row]) {
			return bodyStyles[row][col]
		}
		return baseCell
	}
	tbl := table.New().
		Border(simpleBorder()).
		BorderTop(false).
		BorderBottom(false).
		BorderLeft(false).
		BorderRight(false).
		BorderHeader(true).
		BorderColumn(false).
		BorderRow(false).
		FitContent().
		Wrap(false).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(styleFunc)
	return p.PrintBlock(tbl.Render())
}

func sectionHeaderStyles(n int) []lipgloss.Style {
	out := make([]lipgloss.Style, n)
	for i := range out {
		out[i] = baseHeaderCell
	}
	return out
}
