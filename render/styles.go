package render

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

var baseCell = lipgloss.NewStyle().Padding(0, 1)

func mainBorder() lipgloss.Border {
	return lipgloss.Border{
		Top:         "─",
		Bottom:      " ",
		Left:        "",
		Right:       "",
		TopLeft:     "",
		TopRight:    "",
		BottomLeft:  "",
		BottomRight: "",
		MiddleLeft:  "",
		MiddleRight: "",
		Middle:      "│",
	}
}

func simpleBorder() lipgloss.Border {
	return lipgloss.Border{
		Top:         "─",
		Bottom:      "",
		Left:        "",
		Right:       "",
		TopLeft:     "",
		TopRight:    "",
		BottomLeft:  "",
		BottomRight: "",
		MiddleLeft:  "",
		MiddleRight: "",
		Middle:      "",
	}
}

func typeColor(t string) (color.Color, bool) {
	switch t {
	case "int":
		return lipgloss.Blue, true
	case "dec":
		return lipgloss.Magenta, true
	case "date", "time":
		return lipgloss.Green, true
	case "hex":
		return lipgloss.Cyan, true
	case "enum":
		return lipgloss.Yellow, true
	default:
		return nil, false
	}
}

func typeStyle(t string) lipgloss.Style {
	if c, ok := typeColor(t); ok {
		return lipgloss.NewStyle().Foreground(c)
	}
	return lipgloss.NewStyle()
}

func reprDelim(s string) string {
	if s == "\t" {
		return `'\t'`
	}
	return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
}
