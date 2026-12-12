package model

// FieldDef is one field declaration from a YAML spec or head/tail sidecar.
type FieldDef struct {
	Name     string
	Alias    string // optional display alias / translated name; never used for parsing
	Type     string
	Length   *int
	Fmt      string
	Scale    *int
	Map      map[string]string
	MapOrder []string
	Encoding string
	Sample   []string
}

// Field is one parsed field inside a record, section, or table row.
type Field struct {
	Name    string
	Alias   string // optional display alias / translated name
	Type    string
	Raw     string // decoded, untrimmed original chunk/cell
	Value   string // formatted display value
	Error   string // non-fatal parse error
	Offset  *int   // fixed mode: starting byte offset
	Length  *int   // fixed mode: declared/observed byte length
	Scale   *int   // dec: implied decimal places
	Missing bool   // fixed: record ended before this field (allow_short)
}

// Record is one body record.
type Record struct {
	Index   int // 1-based record index
	LineNo  int // original file line number
	Fields  []Field
	Warning string
}

// Section is the file-header or file-trailer section.
type Section struct {
	Title  string
	Fields []Field
}

// ParseResult is the decoder output consumed by any renderer.
type ParseResult struct {
	Fmt        string // fixed / delimited / json / generic
	Encoding   string
	LineEnding string // dos / unix / mac / mixed / none
	SpecName   string
	Delimiter  string
	Records    []Record
	Header     *Section
	Trailer    *Section
	Warnings   []string
	Notes      []string // informational lines (e.g. allow_short summary)
}
