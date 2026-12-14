package render

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/termenc"
)

// structuredDoc is what -t json and -t yaml print: the parse result as data,
// in one shape for both views. Values are the display values; raw is the text
// of the file as it stands (untrimmed).
type structuredDoc struct {
	File     string `json:"file" yaml:"file"`
	Spec     string `json:"spec,omitempty" yaml:"spec,omitempty"`
	Format   string `json:"format" yaml:"format"`
	Encoding string `json:"encoding" yaml:"encoding"`
	// LineEnding is dos, unix, mac, mixed or none.
	LineEnding string `json:"line_ending,omitempty" yaml:"line_ending,omitempty"`
	Delimiter  string `json:"delimiter,omitempty" yaml:"delimiter,omitempty"`
	// Header and Trailer are the sidecar sections, in file order.
	Header  *structuredSection `json:"header,omitempty" yaml:"header,omitempty"`
	Records []structuredRecord `json:"records" yaml:"records"`
	Trailer *structuredSection `json:"trailer,omitempty" yaml:"trailer,omitempty"`
	// Warnings are what the human views print with ⚠; Notes are the lines
	// above the body, such as where the spec came from.
	Warnings []string `json:"warnings,omitempty" yaml:"warnings,omitempty"`
	Notes    []string `json:"notes,omitempty" yaml:"notes,omitempty"`
}

type structuredSection struct {
	Name   string            `json:"name,omitempty" yaml:"name,omitempty"`
	Fields []structuredField `json:"fields" yaml:"fields"`
}

type structuredRecord struct {
	Index   int               `json:"index" yaml:"index"`
	Line    int               `json:"line,omitempty" yaml:"line,omitempty"`
	Warning string            `json:"warning,omitempty" yaml:"warning,omitempty"`
	Fields  []structuredField `json:"fields" yaml:"fields"`
}

type structuredField struct {
	Name    string `json:"name" yaml:"name"`
	Alias   string `json:"alias,omitempty" yaml:"alias,omitempty"`
	Type    string `json:"type" yaml:"type"`
	Raw     string `json:"raw" yaml:"raw"`
	Value   string `json:"value" yaml:"value"`
	Error   string `json:"error,omitempty" yaml:"error,omitempty"`
	Missing bool   `json:"missing,omitempty" yaml:"missing,omitempty"`
	// Offset, Length and Scale are fixed-length offsets, byte lengths and the
	// dec scale, where the spec or the parser has them.
	Offset *int `json:"offset,omitempty" yaml:"offset,omitempty"`
	Length *int `json:"length,omitempty" yaml:"length,omitempty"`
	Scale  *int `json:"scale,omitempty" yaml:"scale,omitempty"`
}

// showStructured writes the parse result as JSON or YAML. It is a document
// for another program, so it has no colours and no header lines, but it goes
// out in the terminal's character set like every other view; a rune the
// charset cannot hold is written as an escape, which keeps the document
// whole.
func showStructured(p *Printer, res *model.ParseResult, opts Options) error {
	doc := structuredDocOf(res, opts)
	if opts.View == "yaml" {
		text, err := yamlText(doc, p.Charset)
		if err != nil {
			return err
		}
		_, err = io.WriteString(p.W, p.Charset.ConvertYAML(text))
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	_, err := io.WriteString(p.W, p.Charset.ConvertJSON(buf.String()))
	return err
}

// yamlText renders doc, quoting the scalars that hold a rune the charset
// cannot hold: the conversion writes such a rune as an escape, and that is
// only an escape inside double quotes.
func yamlText(doc structuredDoc, c termenc.Charset) (string, error) {
	var node yaml.Node
	if err := node.Encode(doc); err != nil {
		return "", err
	}
	quoteUnencodable(&node, c)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&node); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func quoteUnencodable(n *yaml.Node, c termenc.Charset) {
	if n.Kind == yaml.ScalarNode {
		for _, r := range n.Value {
			if !c.CanEncode(r) {
				n.Style = yaml.DoubleQuotedStyle
				return
			}
		}
		return
	}
	for _, child := range n.Content {
		quoteUnencodable(child, c)
	}
}

func structuredDocOf(res *model.ParseResult, opts Options) structuredDoc {
	doc := structuredDoc{
		File:       opts.Filename,
		Spec:       res.SpecName,
		Format:     res.Fmt,
		Encoding:   res.Encoding,
		LineEnding: res.LineEnding,
		Delimiter:  res.Delimiter,
		Records:    make([]structuredRecord, 0, len(res.Records)),
		Warnings:   res.Warnings,
	}
	doc.Notes = append(append([]string{}, opts.ExtraLines...), res.Notes...)
	if res.Header != nil {
		doc.Header = structuredSectionOf(res.Header)
	}
	if res.Trailer != nil {
		doc.Trailer = structuredSectionOf(res.Trailer)
	}
	for _, r := range res.Records {
		doc.Records = append(doc.Records, structuredRecord{
			Index:   r.Index,
			Line:    r.LineNo,
			Warning: r.Warning,
			Fields:  structuredFieldsOf(r.Fields),
		})
	}
	return doc
}

func structuredSectionOf(s *model.Section) *structuredSection {
	return &structuredSection{Name: sectionName(s.Title), Fields: structuredFieldsOf(s.Fields)}
}

// sectionName is the spec's own name for a header or trailer: the title
// without the "文件头 · " prefix the human views print. A section the spec did
// not name has none.
func sectionName(title string) string {
	for _, prefix := range []string{"文件头 · ", "文件尾 · "} {
		if rest, ok := strings.CutPrefix(title, prefix); ok {
			return rest
		}
	}
	return ""
}

func structuredFieldsOf(fields []model.Field) []structuredField {
	out := make([]structuredField, 0, len(fields))
	for _, f := range fields {
		out = append(out, structuredField{
			Name:    f.Name,
			Alias:   f.Alias,
			Type:    f.Type,
			Raw:     f.Raw,
			Value:   f.Value,
			Error:   f.Error,
			Missing: f.Missing,
			Offset:  f.Offset,
			Length:  f.Length,
			Scale:   f.Scale,
		})
	}
	return out
}
