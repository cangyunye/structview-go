package render

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

var baseCell = lipgloss.NewStyle().Padding(0, 1)

// boxBorder is the full rounded frame used by every table view. Header and
// column separators stay enabled; row separators stay off to keep dense data
// readable.
func boxBorder() lipgloss.Border {
	return lipgloss.RoundedBorder()
}

// borderStyle keeps frame glyphs subdued so values and type colors dominate.
func borderStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.BrightBlack)
}

// mainBorder is kept as the table-view border entry point.
func mainBorder() lipgloss.Border {
	return boxBorder()
}

// simpleBorder is retained for callers that explicitly want a header rule
// without a frame. New call sites should prefer boxedTable.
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

// typeStyle renders a type keyword or typed value. Numeric/enum types get
// extra weight so they stand out from plain strings.
func typeStyle(t string) lipgloss.Style {
	st := lipgloss.NewStyle()
	c, ok := typeColor(t)
	if !ok {
		return st
	}
	st = st.Foreground(c)
	switch t {
	case "int", "dec", "enum":
		st = st.Bold(true)
	}
	return st
}

// columnAlign is the single source of truth for header/body alignment:
// numeric columns right-align, text columns left-align, and --raw disables
// numeric right-alignment.
func columnAlign(fieldType string, raw bool) lipgloss.Position {
	if !raw && (fieldType == "int" || fieldType == "dec") {
		return lipgloss.Right
	}
	return lipgloss.Left
}

// fieldLabel joins the protocol name with its optional alias. The alias is a
// display-only translation (like a DB column comment); parsing always uses
// the canonical name.
func fieldLabel(name, alias string) string {
	if alias == "" || alias == name {
		return name
	}
	return name + " · " + alias
}

func reprDelim(s string) string {
	if s == "\t" {
		return `'\t'`
	}
	return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
}
