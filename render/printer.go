package render

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

// Options controls one render pass.
type Options struct {
	Filename   string
	View       string
	Raw        bool
	PerLine    *int
	NoColor    bool
	NoTUI      bool
	Data       []byte
	ExtraLines []string
}

// Printer knows the output width and whether ANSI styling is allowed.
type Printer struct {
	W     io.Writer
	Color bool
	Width int
}

// NewPrinter applies the same colour priority as the Python version:
// --no-color > non-empty NO_COLOR > TTY auto-detection; FORCE_COLOR forces
// colour on even when piped.
func NewPrinter(w io.Writer, noColor bool) *Printer {
	color := true
	switch {
	case noColor:
		color = false
	case os.Getenv("NO_COLOR") != "":
		color = false
	case os.Getenv("FORCE_COLOR") != "":
		color = true
	case os.Getenv("TERM") == "dumb":
		color = false
	default:
		color = isTerminal(w)
	}
	return &Printer{W: w, Color: color, Width: terminalWidth(w)}
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func terminalWidth(w io.Writer) int {
	if s := os.Getenv("COLUMNS"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			return n
		}
	}
	if f, ok := w.(*os.File); ok {
		if width, _, err := term.GetSize(int(f.Fd())); err == nil && width > 0 {
			return width
		}
	}
	return 80
}

// Styled renders text with a lipgloss style, stripping ANSI when disabled.
func (p *Printer) Styled(style lipgloss.Style, text string) string {
	out := style.Render(text)
	if !p.Color {
		out = ansi.Strip(out)
	}
	return out
}

// Render strips ANSI from an already-rendered string when colour is disabled.
func (p *Printer) Render(s string) string {
	if p.Color {
		return s
	}
	return ansi.Strip(s)
}

// Println writes one line.
func (p *Printer) Println(s string) error {
	_, err := fmt.Fprintln(p.W, p.Render(s))
	return err
}

// PrintBlock writes a multi-line block, trimming trailing spaces and outer
// empty lines.
func (p *Printer) PrintBlock(s string) error {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	_, err := fmt.Fprintln(p.W, p.Render(strings.Join(lines, "\n")))
	return err
}
