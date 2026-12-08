package render

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/cangyunye/structview-go/model"
)

// FieldsTable renders the field declaration table used by `sv spec check`.
func FieldsTable(p *Printer, fields []model.FieldDef) error {
	headers := []string{"#", "name", "type", "len", "fmt", "scale", "map", "sample"}
	rows := make([][]string, 0, len(fields))
	styles := make([][]lipgloss.Style, 0, len(fields))
	for i, fd := range fields {
		length := "—"
		if fd.Length != nil {
			length = fmt.Sprint(*fd.Length)
		}
		fmtStr := fd.Fmt
		if fmtStr == "" {
			fmtStr = "—"
		}
		scale := "—"
		if fd.Scale != nil {
			scale = fmt.Sprint(*fd.Scale)
		}
		mapStr := formatEnumMap(fd)
		sample := "—"
		if len(fd.Sample) > 0 {
			sample = strings.Join(fd.Sample, ", ")
		}
		rows = append(rows, []string{
			fmt.Sprint(i + 1), fd.Name, fd.Type, length, fmtStr, scale, mapStr, sample,
		})
		styles = append(styles, []lipgloss.Style{
			lipgloss.NewStyle().Padding(0, 1).Faint(true).Align(lipgloss.Right),
			lipgloss.NewStyle().Padding(0, 1).Bold(true),
			baseCell,
			baseCell.Align(lipgloss.Right),
			baseCell,
			baseCell.Align(lipgloss.Right),
			baseCell,
			baseCell,
		})
	}
	headerStyles := sectionHeaderStyles(len(headers))
	headerStyles[0] = baseHeaderCell.Align(lipgloss.Right)
	headerStyles[3] = baseHeaderCell.Align(lipgloss.Right)
	headerStyles[5] = baseHeaderCell.Align(lipgloss.Right)
	return simpleTable(p, headers, rows, headerStyles, styles)
}

func formatEnumMap(fd model.FieldDef) string {
	if len(fd.Map) == 0 {
		return "—"
	}
	keys := fd.MapOrder
	if len(keys) == 0 {
		for k := range fd.Map {
			keys = append(keys, k)
		}
		sort.Strings(keys)
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"→"+fd.Map[k])
	}
	return strings.Join(parts, ", ")
}
