package render

import (
	"io"
	"os"

	"golang.org/x/term"

	"github.com/cangyunye/structview-go/model"
)

// Show renders one parse result: header, notes, head/trailer sections, body
// view, warnings. The json and yaml views are a single document for another
// program, so they carry the header, notes and warnings inside it instead.
func Show(w io.Writer, res *model.ParseResult, opts Options) error {
	p := NewPrinter(w, opts.NoColor)
	if opts.View == "json" || opts.View == "yaml" {
		return showStructured(p, res, opts)
	}
	if err := showHeader(p, opts.Filename, res); err != nil {
		return err
	}
	if err := showNotes(p, opts.ExtraLines); err != nil {
		return err
	}
	if err := showNotes(p, res.Notes); err != nil {
		return err
	}
	if res.Header != nil {
		if err := showSection(p, res.Header); err != nil {
			return err
		}
	}
	switch {
	case opts.View == "hex" && opts.Data != nil:
		if err := showHexdump(p, opts.Data); err != nil {
			return err
		}
	case opts.View == "detail" || opts.View == "":
		if canRunTUI(w, res, opts) {
			if body, err := runTUI(p, res, opts); err == nil {
				if body != "" {
					if err := p.PrintBlock(body); err != nil {
						return err
					}
				}
				break
			}
		}
		if err := showDetail(p, res, opts.Raw); err != nil {
			return err
		}
	default:
		if canRunTUI(w, res, opts) {
			if body, err := runTUI(p, res, opts); err == nil {
				if body != "" {
					if err := p.PrintBlock(body); err != nil {
						return err
					}
				}
				break
			}
		}
		if err := showTable(p, res, opts.Raw, opts.PerLine); err != nil {
			return err
		}
	}
	if res.Trailer != nil {
		if err := showSection(p, res.Trailer); err != nil {
			return err
		}
	}
	return showWarnings(p, res.Warnings)
}

// canRunTUI enables the interactive viewer only for a real terminal on both
// ends. Pipes, redirects, test buffers, TERM=dumb, and --no-tui keep the
// existing static output.
func canRunTUI(w io.Writer, res *model.ParseResult, opts Options) bool {
	if opts.NoTUI || len(res.Records) == 0 {
		return false
	}
	// The zero view is detail, the same as for sv read.
	view := opts.View
	if view == "" {
		view = "detail"
	}
	if view != "table" && view != "detail" {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return false
	}
	return term.IsTerminal(int(os.Stdin.Fd()))
}
