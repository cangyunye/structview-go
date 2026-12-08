package render

import (
	"io"

	"github.com/cangyunye/structview-go/model"
)

// Show renders one parse result: header, notes, head/trailer sections, body
// view, warnings.
func Show(w io.Writer, res *model.ParseResult, opts Options) error {
	p := NewPrinter(w, opts.NoColor)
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
	case opts.View == "detail":
		if err := showDetail(p, res, opts.Raw); err != nil {
			return err
		}
	default:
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
