package render

import (
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

var baseHeaderCell = lipgloss.NewStyle().Padding(0, 1)

// boxedTable renders a fully framed table (rounded outer border, header rule,
// column separators, no row rules) capped at the terminal width. wrap controls
// whether oversized cells wrap (detail/spec check) or truncate (main table).
func boxedTable(p *Printer, headers []string, rows [][]string, headerStyles []lipgloss.Style, bodyStyles [][]lipgloss.Style, wrap bool) error {
	return p.PrintBlock(boxedTableString(p, headers, rows, headerStyles, bodyStyles, wrap))
}

func boxedTableString(p *Printer, headers []string, rows [][]string, headerStyles []lipgloss.Style, bodyStyles [][]lipgloss.Style, wrap bool) string {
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
		Border(boxBorder()).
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
		Wrap(wrap).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(styleFunc)
	return tbl.Render()
}

// simpleTable is kept for compatibility; all current call sites use
// boxedTable so detail, sections, and spec check share the same frame.
func simpleTable(p *Printer, headers []string, rows [][]string, headerStyles []lipgloss.Style, bodyStyles [][]lipgloss.Style) error {
	return boxedTable(p, headers, rows, headerStyles, bodyStyles, false)
}

func sectionHeaderStyles(n int) []lipgloss.Style {
	out := make([]lipgloss.Style, n)
	for i := range out {
		out[i] = baseHeaderCell
	}
	return out
}
