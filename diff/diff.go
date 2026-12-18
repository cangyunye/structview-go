// Package diff compares two parsed protocol files. It is purely positional:
// header, body and trailer are compared separately and records are never
// sorted or renumbered. All comparisons use the decoded raw field text.
package diff

import (
	"fmt"

	"github.com/cangyunye/structview-go/model"
)

// Kind describes how one field or record differs between the two sides.
type Kind string

const (
	Same      Kind = "same"
	Changed   Kind = "changed"
	LeftOnly  Kind = "left_only"
	RightOnly Kind = "right_only"
)

// Input is one parsed side plus the file-level metadata shown by the diff.
type Input struct {
	Filename   string
	SpecName   string
	Format     string
	Encoding   string
	LineEnding string
	Delimiter  string
	Generic    bool
	Res        *model.ParseResult
}

// FileDiff is one file-level metadata difference.
type FileDiff struct {
	Field string // encoding / line_ending / format / delimiter
	Left  string
	Right string
}

// FieldDiff describes one field position that differs inside a record that
// exists on both sides. Index is 1-based.
type FieldDiff struct {
	Index int
	Kind  Kind
	Name  string
	Alias string
	Type  string
	Left  *model.Field
	Right *model.Field
}

// RecordDiff pairs one record position of the two sides. Left and Right are
// nil when the record exists on only one side. For a record pair that exists
// on both sides, Fields holds only the differing field positions.
type RecordDiff struct {
	Section string // head / body / tail
	Index   int    // 1-based positional index within the section
	Kind    Kind
	Left    *model.Record
	Right   *model.Record
	Fields  []FieldDiff
}

// SectionDiff is one of the three file sections. All holds every positional
// record pair, including unchanged records, so the detail view can render the
// whole document without recomputing the alignment.
type SectionDiff struct {
	Key            string // head / body / tail
	Name           string // 头部 / 体 / 尾部
	Title          string
	PresentLeft    bool
	PresentRight   bool
	LeftCount      int
	RightCount     int
	All            []RecordDiff
	HasDifferences bool
}

// Result is the complete two-file comparison.
type Result struct {
	Left   Input
	Right  Input
	File   []FileDiff
	Header SectionDiff
	Body   SectionDiff
	Tail   SectionDiff
}

// Summary counts difference entries: file-level entries, plus per record one
// entry for a one-sided record or one entry per differing field.
type Summary struct {
	File   int
	Header int
	Body   int
	Tail   int
	Total  int
}

// Compare compares the two inputs positionally by raw field text.
func Compare(left, right Input) *Result {
	res := &Result{Left: left, Right: right}
	res.File = compareFileMeta(left, right)
	res.Header = compareSection("head", "头部", left.Res.Header, right.Res.Header)
	res.Body = compareBody(left.Res.Records, right.Res.Records)
	res.Tail = compareSection("tail", "尾部", left.Res.Trailer, right.Res.Trailer)
	return res
}

// Summary returns the difference counts of the result.
func (r *Result) Summary() Summary {
	s := Summary{File: len(r.File)}
	s.Header = SectionCount(&r.Header)
	s.Body = SectionCount(&r.Body)
	s.Tail = SectionCount(&r.Tail)
	s.Total = s.File + s.Header + s.Body + s.Tail
	return s
}

// SectionCount counts difference entries in one section.
func SectionCount(sec *SectionDiff) int {
	n := 0
	for i := range sec.All {
		rec := &sec.All[i]
		switch rec.Kind {
		case Changed:
			n += len(rec.Fields)
		case LeftOnly, RightOnly:
			n++
		}
	}
	return n
}

// HasDifferences reports whether the two files differ in any way.
func (r *Result) HasDifferences() bool { return r.Summary().Total > 0 }

func compareFileMeta(left, right Input) []FileDiff {
	var out []FileDiff
	add := func(field, l, r string) {
		if l != r {
			out = append(out, FileDiff{Field: field, Left: l, Right: r})
		}
	}
	add("format", left.Format, right.Format)
	add("encoding", left.Encoding, right.Encoding)
	add("line_ending", left.LineEnding, right.LineEnding)
	add("delimiter", left.Delimiter, right.Delimiter)
	return out
}

func compareSection(key, name string, left, right *model.Section) SectionDiff {
	sec := SectionDiff{
		Key:          key,
		Name:         name,
		PresentLeft:  left != nil,
		PresentRight: right != nil,
	}
	if left != nil {
		sec.Title = left.Title
		sec.LeftCount = 1
	}
	if right != nil {
		if sec.Title == "" {
			sec.Title = right.Title
		}
		sec.RightCount = 1
	}
	if left != nil || right != nil {
		rec := compareRecord(key, 1, sectionRecord(left), sectionRecord(right))
		sec.All = []RecordDiff{rec}
	}
	sec.HasDifferences = SectionCount(&sec) > 0
	return sec
}

func sectionRecord(sec *model.Section) *model.Record {
	if sec == nil {
		return nil
	}
	return &model.Record{Index: 1, Fields: sec.Fields}
}

func compareBody(left, right []model.Record) SectionDiff {
	sec := SectionDiff{
		Key:          "body",
		Name:         "体",
		PresentLeft:  true,
		PresentRight: true,
		LeftCount:    len(left),
		RightCount:   len(right),
	}
	n := len(left)
	if len(right) > n {
		n = len(right)
	}
	sec.All = make([]RecordDiff, 0, n)
	for i := 0; i < n; i++ {
		var lr, rr *model.Record
		if i < len(left) {
			lr = &left[i]
		}
		if i < len(right) {
			rr = &right[i]
		}
		sec.All = append(sec.All, compareRecord("body", i+1, lr, rr))
	}
	sec.HasDifferences = SectionCount(&sec) > 0
	return sec
}

func compareRecord(section string, index int, left, right *model.Record) RecordDiff {
	rd := RecordDiff{Section: section, Index: index, Left: left, Right: right}
	switch {
	case left == nil && right == nil:
		rd.Kind = Same
		return rd
	case left == nil:
		rd.Kind = RightOnly
		return rd
	case right == nil:
		rd.Kind = LeftOnly
		return rd
	}
	maxFields := len(left.Fields)
	if len(right.Fields) > maxFields {
		maxFields = len(right.Fields)
	}
	for j := 0; j < maxFields; j++ {
		var lf, rf *model.Field
		if j < len(left.Fields) {
			lf = &left.Fields[j]
		}
		if j < len(right.Fields) {
			rf = &right.Fields[j]
		}
		fd, differs := compareFields(j+1, lf, rf)
		if differs {
			rd.Fields = append(rd.Fields, fd)
		}
	}
	rd.Kind = Same
	if len(rd.Fields) > 0 {
		rd.Kind = Changed
	}
	return rd
}

func compareFields(index int, left, right *model.Field) (FieldDiff, bool) {
	fd := FieldDiff{Index: index}
	lp := fieldPresent(left)
	rp := fieldPresent(right)
	meta := left
	if meta == nil {
		meta = right
	}
	if meta != nil {
		fd.Name, fd.Alias, fd.Type = meta.Name, meta.Alias, meta.Type
	}
	switch {
	case lp && rp:
		if left.Raw == right.Raw {
			return fd, false
		}
		fd.Kind = Changed
		fd.Left, fd.Right = left, right
	case lp:
		fd.Kind = LeftOnly
		fd.Left = left
	case rp:
		fd.Kind = RightOnly
		fd.Right = right
	default:
		return fd, false
	}
	if fd.Name == "" && meta != nil {
		fd.Name = meta.Name
	}
	return fd, true
}

func fieldPresent(f *model.Field) bool { return f != nil && !f.Missing }

// FileFieldLabel returns the human label of a file-level difference field.
func FileFieldLabel(field string) string {
	switch field {
	case "format":
		return "格式"
	case "encoding":
		return "编码"
	case "line_ending":
		return "行尾"
	case "delimiter":
		return "分隔符"
	}
	return field
}

// LineEndingLabel names a line-ending code for display.
func LineEndingLabel(code string) string {
	switch code {
	case "dos":
		return "DOS(CRLF)"
	case "unix":
		return "Unix(LF)"
	case "mac":
		return "Mac(CR)"
	case "mixed":
		return "行尾混用"
	case "none":
		return "无行尾"
	case "":
		return "（未知）"
	}
	return code
}

// FormatLabel names a parser format for display.
func FormatLabel(code string) string {
	switch code {
	case "fixed":
		return "定长"
	case "delimited":
		return "变长分隔符"
	case "generic":
		return "兜底解析"
	case "json":
		return "JSON"
	case "":
		return "（未知）"
	}
	return code
}

// FileDiffLeft and FileDiffRight format the two values of a file-level
// difference for human output.
func FileDiffValues(fd FileDiff) (string, string) {
	l, r := fd.Left, fd.Right
	switch fd.Field {
	case "line_ending":
		l, r = LineEndingLabel(l), LineEndingLabel(r)
	case "format":
		l, r = FormatLabel(l), FormatLabel(r)
	case "delimiter":
		if l == "" {
			l = "（无）"
		}
		if r == "" {
			r = "（无）"
		}
	}
	return l, r
}

// FieldDescription formats "name · alias" for messages and JSON.
func FieldDescription(name, alias string) string {
	if alias == "" {
		return name
	}
	return fmt.Sprintf("%s · %s", name, alias)
}
