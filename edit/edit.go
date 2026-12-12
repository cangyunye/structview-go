// Package edit rewrites field values in a protocol file while preserving
// every byte outside the targeted fields.
//
// A Document is opened with the same spec, format, encoding, and delimiter as
// read. Assignments such as "#3.金额=200", "#*.状态=00", or "#0.总笔数=4" are
// resolved and validated as a whole before anything is spliced: delimited
// files replace exactly the target cell's byte range inside its line,
// fixed-length files replace [offset, offset+len). Other lines are copied
// verbatim, including their original encoding, BOM, and line terminators, and
// the rebuilt file is parsed again to prove it.
package edit

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/cangyunye/structview-go/decode"
	"github.com/cangyunye/structview-go/detect"
	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
	"github.com/cangyunye/structview-go/textenc"
)

// Request is one value change in the original single-record API: the 1-based
// body record number, a field name (or 1-based column number), and the new
// value.
type Request struct {
	Record int
	Field  string
	Value  string
}

// Part identifies the section of a file a record belongs to.
type Part int

const (
	Body    Part = iota // body records, numbered 1..N
	Header              // the file header, record 0
	Trailer             // the file trailer, record -1
)

// Change is one applied field edit, with both protocol-raw and display values.
type Change struct {
	Part       Part
	Record     int // 1-based body record; 0 = file header; -1 = file trailer
	LineNo     int
	FieldNo    int // 1-based within the record
	FieldName  string
	FieldAlias string
	OldRaw     string
	NewRaw     string
	OldValue   string
	NewValue   string
	Token      string // delimited: the cell token written, quotes included
	Pad        string // fixed: how the value was padded, "" when it already fit
}

// LineChange previews one rewritten physical line. Fixed-length lines are
// rendered with padding made visible ("·"); delimited lines are shown as-is.
type LineChange struct {
	LineNo int
	Old    string
	New    string
}

// Group summarises one assignment: every record its selector matched, split
// into the ones that change and the ones that already hold the value.
type Group struct {
	Assignment  Assignment
	FieldName   string
	FieldAlias  string
	NewRaw      string
	NewValue    string
	TargetCount int
	Changes     []Change
	NoOps       []Change
}

// Result is the rebuilt file plus a summary of what changed.
type Result struct {
	Data           []byte
	Changes        []Change
	NoOps          []Change // requested fields that already held the target value
	Groups         []Group  // one per effective assignment, in the order given
	Lines          []LineChange
	Targets        int  // fields the assignments name, whatever became of them
	Partial        bool // Probe only: some target records failed, Data is nil
	Encoding       string
	LineEnding     string
	LineEndingDesc string
	TotalLines     int
}

// Failure is one target record that could not take its assignment.
type Failure struct {
	Part      Part
	Record    int
	LineNo    int
	FieldNo   int // 1-based column of the field
	FieldName string
	Message   string
}

func (f Failure) String() string {
	return fmt.Sprintf("%s（行%d）字段 %s：%s", RecordLabel(f.Part, f.Record), f.LineNo, f.FieldName, f.Message)
}

// RecordLabel names a record the way summaries do: "记录 #2", "文件头", or
// "文件尾".
func RecordLabel(part Part, record int) string {
	switch part {
	case Header:
		return "文件头"
	case Trailer:
		return "文件尾"
	default:
		return "记录 #" + strconv.Itoa(record)
	}
}

// PlanError reports the target records that could not be edited. Nothing is
// written when it is returned.
type PlanError struct {
	Failures []Failure
}

func (e *PlanError) Error() string {
	const listed = 20
	if len(e.Failures) == 1 {
		return e.Failures[0].String() + "，整次未修改"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d 条目标记录无法修改，整次未修改：", len(e.Failures))
	for i, f := range e.Failures {
		if i == listed {
			fmt.Fprintf(&b, "\n  … 其余 %d 条略", len(e.Failures)-listed)
			break
		}
		fmt.Fprintf(&b, "\n  %s", f)
	}
	return b.String()
}

// Mode decides what happens when two assignments name the same record and
// field.
type Mode int

const (
	Strict   Mode = iota // reject the second assignment
	Override             // the later assignment replaces the earlier one
)

// Target is one editable record with its parsed fields and physical line.
type Target struct {
	Part   Part
	Record int
	LineNo int
	Fields []model.Field
}

// Document is a protocol file opened for editing. Build never modifies the
// document; the edited bytes live in the Result it returns.
type Document struct {
	Data           []byte
	Spec           *spec.Spec
	Format         string // fixed | delimited
	Encoding       string // file encoding, as reported to the user
	Delimiter      string
	Quote          string
	Escape         string
	LineEnding     string
	LineEndingDesc string
	Res            *model.ParseResult
	TotalLines     int

	bom        []byte
	lineEnc    string // encoding of the line table
	parseEnc   string // encoding the file is parsed with
	orig       []tableLine
	bodyDefs   []model.FieldDef
	headerLine int // 0-based; -1 when the file has no header record
	tailLine   int
}

// Open parses data for editing with the same spec, format, encoding, and
// delimiter as read.
func Open(data []byte, s *spec.Spec, format, encoding, delimiter string) (*Document, error) {
	if format == "" {
		if s != nil {
			format = s.Format
		} else {
			format = "delimited"
		}
	}
	if format == "generic" {
		format = "delimited"
	}
	if format != "fixed" && format != "delimited" {
		return nil, fmt.Errorf("当前格式 %s 不支持编辑（仅支持定长/分隔符）", format)
	}
	if encoding == "" {
		return nil, fmt.Errorf("缺少文件编码，无法安全编辑")
	}
	if textenc.Normalize(encoding) == "auto" {
		encoding, _ = textenc.Detect(data)
	}

	parseEnc := encoding
	if wide := detect.ResolveWideEncoding(encoding, data); wide != "" {
		parseEnc = wide
	}
	// The BOM is file metadata, not field content. Stripping it here keeps the
	// parsed value identical to the line table (which preserves and re-attaches
	// the BOM) and fixes UTF-16/32 BOM being decoded as a leading U+FEFF.
	parseData := textenc.StripBOM(data)
	res, err := decode.Parse(parseData, s, format, parseEnc, delimiter)
	if err != nil {
		return nil, err
	}
	delim := delimiter
	if delim == "" {
		delim = res.Delimiter
	}
	if format == "delimited" && delim == "" {
		return nil, fmt.Errorf("未确定分隔符，无法定位字段")
	}

	bom, lines, lineEnc, _, err := buildLineTable(data, parseEnc)
	if err != nil {
		return nil, err
	}
	quote, escape := quoteEscape(s)
	lineEnding, lineEndingDesc := detect.DetectLineEnding(data, encoding)
	d := &Document{
		Data:           data,
		Spec:           s,
		Format:         format,
		Encoding:       encoding,
		Delimiter:      delim,
		Quote:          quote,
		Escape:         escape,
		LineEnding:     lineEnding,
		LineEndingDesc: lineEndingDesc,
		Res:            res,
		TotalLines:     len(lines),
		bom:            bom,
		lineEnc:        lineEnc,
		parseEnc:       parseEnc,
		orig:           lines,
		bodyDefs:       fieldDefs(s, res),
		headerLine:     -1,
		tailLine:       -1,
	}
	if res.Header != nil {
		d.headerLine = d.contentLine(true)
	}
	if res.Trailer != nil {
		d.tailLine = d.contentLine(false)
	}
	return d, nil
}

// contentLine returns the 0-based index of the first (or last) line the
// decoder treats as a header/trailer candidate. Fixed files count every line;
// delimited files skip blank lines, exactly as ParseDelimited does.
func (d *Document) contentLine(first bool) int {
	if d.Format == "fixed" {
		if d.TotalLines == 0 {
			return -1
		}
		if first {
			return 0
		}
		return d.TotalLines - 1
	}
	for i := 0; i < d.TotalLines; i++ {
		j := i
		if !first {
			j = d.TotalLines - 1 - i
		}
		if strings.TrimSpace(decodedLine(d.orig[j].Text, d.lineEnc)) != "" {
			return j
		}
	}
	return -1
}

// Defs returns the field definitions of one part of the file.
func (d *Document) Defs(part Part) []model.FieldDef {
	if d.Spec == nil {
		if part == Body {
			return d.bodyDefs
		}
		return nil
	}
	switch part {
	case Header:
		return d.Spec.HeaderFields
	case Trailer:
		return d.Spec.TailFields
	default:
		return d.bodyDefs
	}
}

// HasHeader reports whether the file has a header record that can be edited.
func (d *Document) HasHeader() bool { return d.headerLine >= 0 }

// HasTrailer reports whether the file has a trailer record that can be edited.
func (d *Document) HasTrailer() bool { return d.tailLine >= 0 }

// HeaderLineNo returns the 1-based physical line of the header, or 0.
func (d *Document) HeaderLineNo() int {
	if d.headerLine < 0 {
		return 0
	}
	return d.headerLine + 1
}

// TrailerLineNo returns the 1-based physical line of the trailer, or 0.
func (d *Document) TrailerLineNo() int {
	if d.tailLine < 0 {
		return 0
	}
	return d.tailLine + 1
}

// TargetAt returns one record: a body record by number, the header (0), or
// the trailer (-1).
func (d *Document) TargetAt(part Part, record int) (Target, error) {
	switch part {
	case Header:
		if d.headerLine < 0 {
			return Target{}, fmt.Errorf("文件头不可用：没有 .head.yaml 声明头字段，#0 仅在存在文件头时可用")
		}
		return Target{Part: Header, LineNo: d.headerLine + 1, Fields: d.Res.Header.Fields}, nil
	case Trailer:
		if d.tailLine < 0 {
			return Target{}, fmt.Errorf("文件尾不可用：没有 .tail.yaml 声明尾字段，#-1 仅在存在文件尾时可用")
		}
		return Target{Part: Trailer, Record: -1, LineNo: d.tailLine + 1, Fields: d.Res.Trailer.Fields}, nil
	default:
		return d.bodyTarget(record)
	}
}

// Targets expands a selector into the records it names. Out-of-range record
// numbers and repeated records inside one selector are errors.
func (d *Document) Targets(sel Selector) ([]Target, error) {
	switch {
	case sel.All:
		targets := make([]Target, 0, len(d.Res.Records))
		for r := 1; r <= len(d.Res.Records); r++ {
			t, err := d.bodyTarget(r)
			if err != nil {
				return nil, err
			}
			targets = append(targets, t)
		}
		if len(targets) == 0 {
			return nil, fmt.Errorf("文件没有体记录，#* 无可修改的对象")
		}
		return targets, nil
	case sel.Part != Body:
		t, err := d.TargetAt(sel.Part, 0)
		if err != nil {
			return nil, err
		}
		return []Target{t}, nil
	}
	total := len(d.Res.Records)
	var targets []Target
	seen := make(map[int]bool)
	for _, item := range sel.Items {
		if item.Last > total {
			missing := item.Last
			if item.First > total {
				missing = item.First
			}
			return nil, fmt.Errorf("记录 #%d 不存在（共 %d 条）", missing, total)
		}
		for r := item.First; r <= item.Last; r++ {
			if seen[r] {
				return nil, fmt.Errorf("选择器 #%s 中记录 #%d 重复", sel.Text, r)
			}
			seen[r] = true
			rec := recordAt(d.Res.Records, r)
			if rec == nil || rec.LineNo < 1 || rec.LineNo > d.TotalLines {
				return nil, fmt.Errorf("记录 #%d 的行号超出文件范围", r)
			}
			targets = append(targets, Target{Part: Body, Record: r, LineNo: rec.LineNo, Fields: rec.Fields})
		}
	}
	return targets, nil
}

func (d *Document) bodyTarget(record int) (Target, error) {
	if record < 1 || record > len(d.Res.Records) {
		return Target{}, fmt.Errorf("记录 #%d 不存在（共 %d 条）", record, len(d.Res.Records))
	}
	rec := recordAt(d.Res.Records, record)
	if rec == nil || rec.LineNo < 1 || rec.LineNo > d.TotalLines {
		return Target{}, fmt.Errorf("记录 #%d 的行号超出文件范围", record)
	}
	return Target{Part: Body, Record: record, LineNo: rec.LineNo, Fields: rec.Fields}, nil
}

// recordAt finds the record with the given 1-based index. Records come back in
// index order, so that is checked first.
func recordAt(records []model.Record, index int) *model.Record {
	if index >= 1 && index <= len(records) && records[index-1].Index == index {
		return &records[index-1]
	}
	for i := range records {
		if records[i].Index == index {
			return &records[i]
		}
	}
	return nil
}

// resolved is one assignment after validation: the records it names, the
// field, and the value to store in each of them.
type resolved struct {
	targets []Target
	field   int
	def     model.FieldDef
	raw     string // protocol-raw value to store
	typed   string // the value as typed
	decimal bool   // raw was shifted from a typed decimal such as "100.50"
}

// Build validates the assignments as a whole and returns the edited bytes with
// a change summary. Either every assignment is applied or an error is
// returned; nothing is written to disk.
func (d *Document) Build(assigns []Assignment, mode Mode) (*Result, error) {
	if len(assigns) == 0 {
		return nil, fmt.Errorf("没有要修改的字段")
	}
	res, lines, targetLines, failures, err := d.plan(assigns, mode)
	if err != nil {
		return nil, err
	}
	if len(failures) > 0 {
		return nil, &PlanError{Failures: failures}
	}
	if len(res.Changes) == 0 {
		res.Data = d.Data
		return res, nil
	}
	newData := joinLineTable(d.bom, lines)
	if err := d.verify(newData, res.Changes, targetLines); err != nil {
		return nil, err
	}
	res.Data = newData
	return res, nil
}

// Probe validates the assignments the way Build does but reports instead of
// failing: the result covers the records that can take their values, and the
// failures list the records that cannot. Data is always nil: only Build
// produces bytes that can be written.
func (d *Document) Probe(assigns []Assignment, mode Mode) (*Result, []Failure, error) {
	if len(assigns) == 0 {
		return nil, nil, fmt.Errorf("没有要修改的字段")
	}
	res, _, _, failures, err := d.plan(assigns, mode)
	if err != nil {
		return nil, nil, err
	}
	res.Partial = len(failures) > 0
	return res, failures, nil
}

// plan resolves the assignments and splices them into a copy of the line
// table. Record-dependent failures do not stop it: they come back alongside
// the result so Build can reject the whole set and Probe can report it.
func (d *Document) plan(assigns []Assignment, mode Mode) (
	res *Result, lines []tableLine, targetLines map[int]bool, failures []Failure, err error) {

	type op struct {
		target Target
		resolved
		group int
		live  bool
	}
	type opKey struct {
		part   Part
		record int
		field  int
	}

	groups := make([]Group, len(assigns))
	var ops []*op
	claimed := make(map[opKey]*op)
	for gi, a := range assigns {
		r, err := d.resolve(a)
		if err != nil {
			return nil, nil, nil, nil, assignmentError(a, len(assigns), err)
		}
		value, _ := field.FormatValue(r.def, r.raw)
		groups[gi] = Group{
			Assignment: a, FieldName: r.def.Name, FieldAlias: r.def.Alias,
			NewRaw: r.raw, NewValue: value, TargetCount: len(r.targets),
		}
		for _, t := range r.targets {
			key := opKey{t.Part, t.Record, r.field}
			if prev, dup := claimed[key]; dup {
				if mode == Strict {
					return nil, nil, nil, nil, fmt.Errorf("%s 字段 %s 在本次编辑中重复指定",
						RecordLabel(t.Part, t.Record), r.def.Name)
				}
				prev.live = false
			}
			o := &op{target: t, resolved: r, group: gi, live: true}
			claimed[key] = o
			ops = append(ops, o)
		}
	}

	lines = make([]tableLine, len(d.orig))
	copy(lines, d.orig)
	targetLines = make(map[int]bool)
	for _, o := range ops {
		if !o.live {
			continue
		}
		li := o.target.LineNo - 1
		// A dec field whose current value is written with a decimal point
		// stores explicit decimals ("142.00"), so the typed value is already
		// its raw form; shifting it by scale would silently change the way
		// the file writes that field.
		want := func(oldRaw string) string {
			if o.decimal && strings.Contains(oldRaw, ".") {
				return o.typed
			}
			return o.raw
		}
		oldRaw, newRaw, token, pad, newLine, err := d.splice(lines[li], o.target.Part, o.field, o.def, want)
		if err != nil {
			failures = append(failures, Failure{
				Part: o.target.Part, Record: o.target.Record, LineNo: o.target.LineNo,
				FieldNo: o.field + 1, FieldName: o.def.Name, Message: err.Error(),
			})
			continue
		}
		ch := Change{
			Part: o.target.Part, Record: o.target.Record, LineNo: o.target.LineNo,
			FieldNo: o.field + 1, FieldName: o.def.Name, FieldAlias: o.def.Alias,
			OldRaw: oldRaw, NewRaw: newRaw, Token: token, Pad: pad,
		}
		ch.OldValue, _ = field.FormatValue(o.def, oldRaw)
		ch.NewValue, _ = field.FormatValue(o.def, newRaw)
		g := &groups[o.group]
		if newRaw == oldRaw {
			g.NoOps = append(g.NoOps, ch)
		} else {
			g.Changes = append(g.Changes, ch)
			lines[li].Text = newLine
			targetLines[li] = true
		}
		if len(g.Changes)+len(g.NoOps) == 1 {
			// The stored form follows the record; report the first one seen.
			g.NewRaw, g.NewValue = newRaw, ch.NewValue
		}
	}

	res = &Result{
		Encoding: d.Encoding, LineEnding: d.LineEnding, LineEndingDesc: d.LineEndingDesc,
		TotalLines: d.TotalLines, Targets: len(ops),
	}
	for _, g := range groups {
		if len(g.Changes)+len(g.NoOps) == 0 {
			continue
		}
		res.Groups = append(res.Groups, g)
		res.Changes = append(res.Changes, g.Changes...)
		res.NoOps = append(res.NoOps, g.NoOps...)
	}
	fixed := d.Format == "fixed"
	for li := range targetLines {
		res.Lines = append(res.Lines, LineChange{
			LineNo: li + 1,
			Old:    previewLine(d.orig[li], d.lineEnc, fixed),
			New:    previewLine(lines[li], d.lineEnc, fixed),
		})
	}
	sort.Slice(res.Lines, func(i, j int) bool { return res.Lines[i].LineNo < res.Lines[j].LineNo })
	return res, lines, targetLines, failures, nil
}

// resolve turns one assignment into its target records, field, and the
// protocol-raw value to store. The value is converted once per assignment;
// only record-dependent problems (a short line, a missing column) are left
// for the splice step.
func (d *Document) resolve(a Assignment) (resolved, error) {
	var r resolved
	sel, err := ParseSelector(a.Selector)
	if err != nil {
		return r, err
	}
	r.targets, err = d.Targets(sel)
	if err != nil {
		return r, err
	}
	defs := d.Defs(r.targets[0].Part)
	if len(defs) == 0 {
		return r, fmt.Errorf("%s没有可编辑的字段", RecordLabel(r.targets[0].Part, r.targets[0].Record))
	}
	r.field, r.def, err = resolveField(defs, a.Field, a.Column)
	if err != nil {
		return r, err
	}
	r.raw, err = protocolRaw(r.def, a.Value)
	if err != nil {
		return r, err
	}
	r.typed = a.Value
	r.decimal = field.NormalizeType(r.def.Type) == "dec" && strings.Contains(a.Value, ".")
	if strings.ContainsAny(r.raw, "\r\n") {
		return r, fmt.Errorf("值不能包含换行")
	}
	if err = d.checkValue(r.targets[0].Part, r.def, r.raw); err != nil {
		return r, err
	}
	return r, nil
}

// AssignmentError is an assignment that could not be carried out at all: a
// value its field cannot hold, or a selector or field that does not exist. It
// names the assignment so a front end can report the problem next to it.
// Problems tied to one record are the Failures of a PlanError instead.
type AssignmentError struct {
	Assignment Assignment
	Err        error
	others     bool // several assignments were given, so this one is named
}

func (e *AssignmentError) Error() string {
	if e.others {
		return e.Assignment.display() + ": " + e.Err.Error()
	}
	return e.Err.Error()
}
func (e *AssignmentError) Unwrap() error { return e.Err }

// assignmentError names the offending expression when several were given.
func assignmentError(a Assignment, count int, err error) error {
	return &AssignmentError{Assignment: a, Err: err, others: count > 1}
}

// Location is where an assignment lands, as far as it can be resolved.
type Location struct {
	Part   Part
	Record int // first target record; 0 is the header, -1 the trailer
	Line   int // physical line of the first target
	Column int // 1-based column, 0 when the field could not be resolved
	Field  string
}

// Locate says where an assignment would write, so a value the field cannot
// hold can be reported next to that field. What cannot be resolved is zero.
func (d *Document) Locate(a Assignment) Location {
	var loc Location
	sel, err := ParseSelector(a.Selector)
	if err != nil {
		return loc
	}
	targets, err := d.Targets(sel)
	if err != nil || len(targets) == 0 {
		return loc
	}
	t := targets[0]
	if col, def, err := resolveField(d.Defs(t.Part), a.Field, a.Column); err == nil {
		loc.Column, loc.Field = col+1, def.Name
	}
	loc.Part, loc.Record, loc.Line = t.Part, t.Record, t.LineNo
	return loc
}

// checkValue rejects values that cannot be stored in the field at all, so the
// error is reported once instead of once per record.
func (d *Document) checkValue(part Part, fd model.FieldDef, raw string) error {
	if d.Format != "fixed" {
		if _, err := encodeStrict(raw, d.lineEnc); err != nil {
			return err
		}
		_, err := renderCSVCell(raw, false, d.Delimiter, d.Quote)
		return err
	}
	if fd.Length == nil {
		return fmt.Errorf("字段 %s 缺少 len", fd.Name)
	}
	b, err := encodeStrict(raw, d.fieldEnc(fd))
	if err != nil {
		return err
	}
	if len(b) > *fd.Length {
		return fmt.Errorf("值 %q 编码后 %d 字节，超过字段长度 %d 字节", raw, len(b), *fd.Length)
	}
	return nil
}

func (d *Document) fieldEnc(fd model.FieldDef) string {
	if fd.Encoding != "" {
		return textenc.Normalize(fd.Encoding)
	}
	return d.lineEnc
}

// Apply is the single-record form kept for callers of the original API: each
// Request names one body record ("#N.field=value") and duplicates are rejected.
func Apply(data []byte, s *spec.Spec, format, encoding, delimiter string,
	reqs []Request) (*Result, error) {
	d, err := Open(data, s, format, encoding, delimiter)
	if err != nil {
		return nil, err
	}
	if len(reqs) == 0 {
		return nil, fmt.Errorf("没有要修改的字段")
	}
	assigns := make([]Assignment, len(reqs))
	for i, r := range reqs {
		assigns[i] = Assignment{
			Selector: strconv.Itoa(r.Record), Field: r.Field, Value: r.Value,
			Expr: fmt.Sprintf("#%d.%s=%s", r.Record, r.Field, r.Value),
		}
	}
	return d.Build(assigns, Strict)
}

func fieldDefs(s *spec.Spec, res *model.ParseResult) []model.FieldDef {
	if s != nil && len(s.Fields) > 0 {
		return s.Fields
	}
	if len(res.Records) == 0 {
		return nil
	}
	first := res.Records[0].Fields
	defs := make([]model.FieldDef, len(first))
	for i, f := range first {
		defs[i] = model.FieldDef{Name: f.Name, Type: f.Type}
	}
	return defs
}

func quoteEscape(s *spec.Spec) (string, string) {
	quote := `"`
	escape := ""
	if s != nil {
		if s.Quote != nil {
			quote = *s.Quote
		} else {
			quote = ""
		}
		if s.Escape != nil {
			escape = *s.Escape
		}
	}
	return quote, escape
}

func fixedOffset(defs []model.FieldDef, fi int) (int, error) {
	off := 0
	for i := 0; i < fi; i++ {
		if i >= len(defs) {
			return 0, fmt.Errorf("字段序号 %d 超出范围", fi+1)
		}
		if defs[i].Length == nil {
			return 0, fmt.Errorf("字段 %s 缺少 len", defs[i].Name)
		}
		off += *defs[i].Length
	}
	return off, nil
}

// resolveField finds a field by name, falling back to a 1-based column number
// when no field has that name. An explicit column always means a column.
func resolveField(defs []model.FieldDef, name string, column int) (int, model.FieldDef, error) {
	if column > 0 {
		if column > len(defs) {
			return 0, model.FieldDef{}, fmt.Errorf("列序号 %d 超出范围（1-%d）", column, len(defs))
		}
		return column - 1, defs[column-1], nil
	}
	hit := -1
	for i, fd := range defs {
		if fd.Name != name {
			continue
		}
		if hit >= 0 {
			return 0, model.FieldDef{}, fmt.Errorf("字段名 %q 重复，请改用列序号选择", name)
		}
		hit = i
	}
	if hit >= 0 {
		return hit, defs[hit], nil
	}
	if n, err := strconv.Atoi(name); err == nil {
		if n < 1 || n > len(defs) {
			return 0, model.FieldDef{}, fmt.Errorf("字段序号 %d 超出范围（1-%d）", n, len(defs))
		}
		return n - 1, defs[n-1], nil
	}
	return 0, model.FieldDef{}, fmt.Errorf("字段 %q 不存在（可用字段: %s）", name, fieldNames(defs))
}

func fieldNames(defs []model.FieldDef) string {
	if len(defs) == 0 {
		return "无"
	}
	names := make([]string, len(defs))
	for i, fd := range defs {
		names[i] = fd.Name
	}
	return strings.Join(names, ", ")
}

type tableLine struct {
	Text []byte
	EOL  []byte
}

// buildLineTable splits the file into physical lines while preserving the BOM
// and each line's exact terminator. Wide encodings are decoded to text first so
// 0x0A/0x0D bytes inside code units are not mistaken for line breaks.
func buildLineTable(data []byte, encoding string) (bom []byte, lines []tableLine, lineEnc string, wide bool, err error) {
	payload := textenc.StripBOM(data)
	bom = data[:len(data)-len(payload)]
	lineEnc = textenc.Normalize(encoding)
	if lineEnc == "utf-8-sig" {
		lineEnc = "utf-8"
	}
	if w := detect.ResolveWideEncoding(lineEnc, data); w != "" {
		wide = true
		lineEnc = w
		text, derr := textenc.DecodeStrict(payload, w)
		if derr != nil {
			return nil, nil, "", false,
				fmt.Errorf("文件无法按 %s 严格解码，无法安全编辑: %v", w, derr)
		}
		for _, tl := range splitTextLinesWithEOL(text) {
			textBytes, e1 := encodeStrict(tl.Text, w)
			eolBytes, e2 := encodeStrict(tl.EOL, w)
			if e1 != nil || e2 != nil {
				return nil, nil, "", false, fmt.Errorf("按 %s 重新编码失败", w)
			}
			lines = append(lines, tableLine{Text: textBytes, EOL: eolBytes})
		}
		return bom, lines, lineEnc, wide, nil
	}
	return bom, splitBytesWithEOL(payload), lineEnc, false, nil
}

type textLine struct {
	Text string
	EOL  string
}

func splitTextLinesWithEOL(text string) []textLine {
	var out []textLine
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] != '\r' && text[i] != '\n' {
			continue
		}
		end, eolEnd := i, i+1
		if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
			eolEnd = i + 2
		}
		out = append(out, textLine{Text: text[start:end], EOL: text[end:eolEnd]})
		start = eolEnd
		i = eolEnd - 1
	}
	if start < len(text) {
		out = append(out, textLine{Text: text[start:]})
	}
	return out
}

func splitBytesWithEOL(data []byte) []tableLine {
	var out []tableLine
	start := 0
	for i := 0; i < len(data); i++ {
		if data[i] != '\r' && data[i] != '\n' {
			continue
		}
		end, eolEnd := i, i+1
		if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
			eolEnd = i + 2
		}
		out = append(out, tableLine{
			Text: append([]byte(nil), data[start:end]...),
			EOL:  append([]byte(nil), data[end:eolEnd]...),
		})
		start = eolEnd
		i = eolEnd - 1
	}
	if start < len(data) {
		out = append(out, tableLine{Text: append([]byte(nil), data[start:]...)})
	}
	return out
}

func joinLineTable(bom []byte, lines []tableLine) []byte {
	size := len(bom)
	for _, ln := range lines {
		size += len(ln.Text) + len(ln.EOL)
	}
	out := make([]byte, 0, size)
	out = append(out, bom...)
	for _, ln := range lines {
		out = append(out, ln.Text...)
		out = append(out, ln.EOL...)
	}
	return out
}

func previewLine(line tableLine, enc string, fixed bool) string {
	text, err := decodeStrict(line.Text, enc)
	if err != nil {
		return fmt.Sprintf("<%d 字节，无法解码>", len(line.Text))
	}
	if fixed {
		text = field.Visible(text)
	}
	return text
}

// verify parses the rebuilt file again and proves that every changed field
// reads back as intended, that the record count is unchanged, and that no line
// other than the targeted ones differs by a single byte.
func (d *Document) verify(newData []byte, changes []Change, targetLines map[int]bool) error {
	newRes, err := decode.Parse(textenc.StripBOM(newData), d.Spec, d.Format, d.parseEnc, d.Delimiter)
	if err != nil {
		return fmt.Errorf("编辑结果回读失败: %v", err)
	}
	if len(newRes.Records) != len(d.Res.Records) {
		return fmt.Errorf("编辑结果记录数 %d ≠ 原记录数 %d", len(newRes.Records), len(d.Res.Records))
	}
	if (newRes.Header != nil) != (d.Res.Header != nil) || (newRes.Trailer != nil) != (d.Res.Trailer != nil) {
		return fmt.Errorf("编辑结果改变了文件头/文件尾的存在性")
	}
	for _, ch := range changes {
		var fields []model.Field
		switch ch.Part {
		case Header:
			fields = newRes.Header.Fields
		case Trailer:
			fields = newRes.Trailer.Fields
		default:
			if ch.Record < 1 || ch.Record > len(newRes.Records) ||
				newRes.Records[ch.Record-1].Index != ch.Record {
				return fmt.Errorf("编辑结果缺少%s", RecordLabel(ch.Part, ch.Record))
			}
			fields = newRes.Records[ch.Record-1].Fields
		}
		if ch.FieldNo-1 >= len(fields) {
			return fmt.Errorf("编辑结果%s缺少字段 %s", RecordLabel(ch.Part, ch.Record), ch.FieldName)
		}
		f := fields[ch.FieldNo-1]
		if f.Raw != ch.NewRaw {
			return fmt.Errorf("编辑结果校验失败: %s字段 %s 原始值 %q ≠ %q",
				RecordLabel(ch.Part, ch.Record), ch.FieldName, f.Raw, ch.NewRaw)
		}
		if f.Value != ch.NewValue {
			return fmt.Errorf("编辑结果校验失败: %s字段 %s 显示值 %q ≠ %q",
				RecordLabel(ch.Part, ch.Record), ch.FieldName, f.Value, ch.NewValue)
		}
	}

	// Prove the "only the target lines changed" invariant on the encoded bytes.
	_, newLines, _, _, err := buildLineTable(newData, d.parseEnc)
	if err != nil {
		return err
	}
	if len(newLines) != d.TotalLines {
		return fmt.Errorf("编辑结果行数 %d ≠ 原行数 %d", len(newLines), d.TotalLines)
	}
	for i := range newLines {
		if targetLines[i] {
			if d.Format == "fixed" && len(newLines[i].Text) != len(d.orig[i].Text) {
				return fmt.Errorf("编辑结果改动了定长记录行长 第 %d 行", i+1)
			}
			if !bytes.Equal(newLines[i].EOL, d.orig[i].EOL) {
				return fmt.Errorf("编辑结果改动了目标行行尾 第 %d 行", i+1)
			}
			continue
		}
		if !bytes.Equal(newLines[i].Text, d.orig[i].Text) || !bytes.Equal(newLines[i].EOL, d.orig[i].EOL) {
			return fmt.Errorf("编辑结果改动了非目标行 第 %d 行", i+1)
		}
	}
	return nil
}
