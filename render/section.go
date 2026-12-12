package render

import (
	"charm.land/lipgloss/v2"

	"github.com/cangyunye/structview-go/model"
)

func showSection(p *Printer, sec *model.Section) error {
	title := p.Styled(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan), "── "+sec.Title)
	if err := p.Println(title); err != nil {
		return err
	}
	rows := make([][]string, 0, len(sec.Fields))
	styles := make([][]lipgloss.Style, 0, len(sec.Fields))
	for _, f := range sec.Fields {
		value := f.Value
		if f.Missing {
			value = "— 未提供"
		} else if f.Error != "" {
			value += "  ⚠ " + f.Error
		}
		rows = append(rows, []string{fieldLabel(f.Name, f.Alias), value})
		nameStyle := lipgloss.NewStyle().Padding(0, 1).Bold(true)
		styles = append(styles, []lipgloss.Style{nameStyle, valueStyle(f)})
	}
	return boxedTable(p, []string{"字段", "值"}, rows, sectionHeaderStyles(2), styles, true)
}
