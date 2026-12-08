package render

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/cangyunye/structview-go/model"
)

var fmtDesc = map[string]string{
	"fixed":     "定长",
	"delimited": "变长分隔符",
	"json":      "JSON",
	"generic":   "兜底解析",
}

var lineEndingLabels = map[string]string{
	"dos":   "DOS(CRLF)",
	"unix":  "Unix(LF)",
	"mac":   "Mac(CR)",
	"mixed": "行尾混用",
}

func showHeader(p *Printer, filename string, res *model.ParseResult) error {
	var b strings.Builder
	b.WriteString(p.Styled(lipgloss.NewStyle().Bold(true), filename))
	if res.SpecName != "" {
		b.WriteString(" · " + res.SpecName)
	}
	desc := fmtDesc[res.Fmt]
	if desc == "" {
		desc = res.Fmt
	}
	if res.Delimiter != "" {
		desc += " " + reprDelim(res.Delimiter)
	}
	b.WriteString(" · " + desc)
	b.WriteString(" · " + res.Encoding)
	if label := lineEndingLabels[res.LineEnding]; label != "" {
		b.WriteString(p.Styled(lipgloss.NewStyle().Faint(true), " · "+label))
	}
	b.WriteString(fmt.Sprintf(" · %d 条记录", len(res.Records)))
	return p.Println(b.String())
}

func showNotes(p *Printer, lines []string) error {
	for _, line := range lines {
		if err := p.Println(p.Styled(lipgloss.NewStyle().Faint(true), line)); err != nil {
			return err
		}
	}
	return nil
}

func showWarnings(p *Printer, warnings []string) error {
	if len(warnings) == 0 {
		return nil
	}
	const capWarnings = 30
	limit := len(warnings)
	if limit > capWarnings {
		limit = capWarnings
	}
	for _, w := range warnings[:limit] {
		if err := p.Println(p.Styled(lipgloss.NewStyle().Foreground(lipgloss.Yellow), "⚠ "+w)); err != nil {
			return err
		}
	}
	if len(warnings) > capWarnings {
		line := fmt.Sprintf("⚠ …共 %d 条警告", len(warnings))
		if err := p.Println(p.Styled(lipgloss.NewStyle().Foreground(lipgloss.Yellow), line)); err != nil {
			return err
		}
	}
	return nil
}
