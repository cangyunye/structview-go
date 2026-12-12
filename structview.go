// Package structview exposes the reusable core: load a YAML spec, parse a
// protocol file, and render a ParseResult.
package structview

import (
	"io"

	"github.com/cangyunye/structview-go/decode"
	"github.com/cangyunye/structview-go/edit"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/render"
	"github.com/cangyunye/structview-go/spec"
)

// LoadSpec loads and validates a spec file.
func LoadSpec(path string) (*spec.Spec, error) {
	return spec.LoadSpec(path)
}

// Parse decodes data with the given spec. format may be empty to use the
// spec's format (delimited for a nil spec).
func Parse(data []byte, s *spec.Spec, format, encoding, delimiter string) (*model.ParseResult, error) {
	return decode.Parse(data, s, format, encoding, delimiter)
}

// Render writes a table, detail, or hex view.
func Render(w io.Writer, res *model.ParseResult, opts render.Options) error {
	return render.Show(w, res, opts)
}

// Edit rewrites body record values while preserving every byte outside the
// targeted lines. The caller decides whether and where to write Result.Data.
func Edit(data []byte, s *spec.Spec, format, encoding, delimiter string,
	reqs []edit.Request) (*edit.Result, error) {
	return edit.Apply(data, s, format, encoding, delimiter, reqs)
}
