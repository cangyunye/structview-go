package render

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/cangyunye/structview-go/diff"
	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/textenc"
)

// DiffOptions controls how sv diff renders a comparison.
type DiffOptions struct {
	View    string // diff / detail / json
	NoColor bool
}

// ShowDiff renders a two-file comparison in the requested view. The detail
// view is always static (no TUI).
func ShowDiff(w io.Writer, res *diff.Result, opts DiffOptions) error {
	p := NewPrinter(w, opts.NoColor)
	switch opts.View {
	case "json":
		return showDiffJSON(p, res)
	case "detail":
		return showDiffDetail(p, res)
	default:
		return showDiffOnly(p, res)
	}
}

func diffFileLine(in diff.Input) string {
	var parts []string
	if in.SpecName != "" {
		parts = append(parts, in.SpecName)
	} else {
		parts = append(parts, "兜底解析")
	}
	parts = append(parts, diff.FormatLabel(in.Format))
	if in.Encoding != "" {
		parts = append(parts, in.Encoding)
	}
	if label := diff.LineEndingLabel(in.LineEnding); label != "" {
		parts = append(parts, label)
	}
	parts = append(parts, fmt.Sprintf("%d 条体记录", len(in.Res.Records)))
	return strings.Join(parts, " · ")
}

func printDiffFiles(p *Printer, res *diff.Result) error {
	bold := lipgloss.NewStyle().Bold(true)
	faint := lipgloss.NewStyle().Faint(true)
	if err := p.Println(p.Styled(bold, "L  "+res.Left.Filename) + p.Styled(faint, "  "+diffFileLine(res.Left))); err != nil {
		return err
	}
	return p.Println(p.Styled(bold, "R  "+res.Right.Filename) + p.Styled(faint, "  "+diffFileLine(res.Right)))
}

func printDiffWarnings(p *Printer, res *diff.Result) error {
	seen := map[string]bool{}
	var list []string
	for _, ws := range [][]string{res.Left.Res.Warnings, res.Right.Res.Warnings} {
		for _, w := range ws {
			if seen[w] {
				continue
			}
			seen[w] = true
			list = append(list, w)
		}
	}
	return showWarnings(p, list)
}

func diffHeading(p *Printer, title string) error {
	return p.Println(headingString(p, "── "+title))
}

func printFileDiffs(p *Printer, res *diff.Result) error {
	if len(res.File) == 0 {
		return nil
	}
	yellow := lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	for _, fd := range res.File {
		l, r := diff.FileDiffValues(fd)
		line := fmt.Sprintf("  ⚠ %s：%s → %s", diff.FileFieldLabel(fd.Field), l, r)
		if err := p.Println(p.Styled(yellow, line)); err != nil {
			return err
		}
	}
	return nil
}

func rawVisible(raw string) string {
	if raw == "" {
		return "（空）"
	}
	return field.Visible(raw)
}

func showDiffOnly(p *Printer, res *diff.Result) error {
	if err := printDiffFiles(p, res); err != nil {
		return err
	}
	if err := printDiffWarnings(p, res); err != nil {
		return err
	}
	if len(res.File) > 0 {
		if err := p.Println(""); err != nil {
			return err
		}
		if err := diffHeading(p, "文件级"); err != nil {
			return err
		}
		if err := printFileDiffs(p, res); err != nil {
			return err
		}
	}
	yellowBold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Yellow)
	bold := lipgloss.NewStyle().Bold(true)
	for _, sec := range []*diff.SectionDiff{&res.Header, &res.Body, &res.Tail} {
		printedSection := false
		for i := range sec.All {
			rec := &sec.All[i]
			if rec.Kind == diff.Same {
				continue
			}
			if !printedSection {
				if err := p.Println(""); err != nil {
					return err
				}
				printedSection = true
			}
			title := fmt.Sprintf("%s #%d", sec.Name, rec.Index)
			switch rec.Kind {
			case diff.LeftOnly:
				if err := p.Println(p.Styled(bold, title) + "  " + p.Styled(yellowBold, "仅左侧存在")); err != nil {
					return err
				}
				continue
			case diff.RightOnly:
				if err := p.Println(p.Styled(bold, title) + "  " + p.Styled(yellowBold, "仅右侧存在")); err != nil {
					return err
				}
				continue
			}
			if err := p.Println(p.Styled(bold, title)); err != nil {
				return err
			}
			for _, fd := range rec.Fields {
				leftRaw, rightRaw := "（缺失）", "（缺失）"
				if fd.Left != nil {
					leftRaw = rawVisible(fd.Left.Raw)
				}
				if fd.Right != nil {
					rightRaw = rawVisible(fd.Right.Raw)
				}
				line := fmt.Sprintf("  #%d %s：%s → %s", fd.Index, diff.FieldDescription(fd.Name, fd.Alias), leftRaw, rightRaw)
				if err := p.Println(p.Styled(yellowBold, line)); err != nil {
					return err
				}
			}
		}
	}
	if err := p.Println(""); err != nil {
		return err
	}
	return printDiffSummary(p, res)
}

func printDiffSummary(p *Printer, res *diff.Result) error {
	s := res.Summary()
	green := lipgloss.NewStyle().Foreground(lipgloss.Green)
	yellow := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Yellow)
	if s.Total == 0 {
		return p.Println(p.Styled(green, "✓ 无差异"))
	}
	line := fmt.Sprintf("差异：%d 处（文件级 %d，头部 %d，体 %d，尾部 %d）", s.Total, s.File, s.Header, s.Body, s.Tail)
	return p.Println(p.Styled(yellow, line))
}

func showDiffDetail(p *Printer, res *diff.Result) error {
	if err := printDiffFiles(p, res); err != nil {
		return err
	}
	if err := printDiffWarnings(p, res); err != nil {
		return err
	}
	if len(res.File) > 0 {
		if err := p.Println(""); err != nil {
			return err
		}
		if err := diffHeading(p, "文件级"); err != nil {
			return err
		}
		if err := printFileDiffs(p, res); err != nil {
			return err
		}
	}
	for _, item := range []struct {
		sec   *diff.SectionDiff
		title string
	}{
		{&res.Header, sectionDiffTitle(&res.Header, "文件头")},
		{&res.Body, "体"},
		{&res.Tail, sectionDiffTitle(&res.Tail, "文件尾")},
	} {
		sec := item.sec
		if sec.Key != "body" && len(sec.All) == 0 {
			continue
		}
		if err := p.Println(""); err != nil {
			return err
		}
		if err := diffHeading(p, item.title); err != nil {
			return err
		}
		if sec.Key == "body" && len(sec.All) == 0 {
			if err := p.Println(p.Styled(lipgloss.NewStyle().Faint(true), "（无记录）")); err != nil {
				return err
			}
			continue
		}
		for i := range sec.All {
			rec := &sec.All[i]
			if sec.Key == "body" {
				head := fmt.Sprintf("记录 %d/%d", rec.Index, len(sec.All))
				lineNo := 0
				if rec.Left != nil && rec.Left.LineNo > 0 {
					lineNo = rec.Left.LineNo
				} else if rec.Right != nil && rec.Right.LineNo > 0 {
					lineNo = rec.Right.LineNo
				}
				if lineNo > 0 {
					head += fmt.Sprintf("  (行 %d)", lineNo)
				}
				marker := recordSideMarker(rec.Kind)
				line := p.Styled(lipgloss.NewStyle().Bold(true), head)
				if marker != "" {
					line += p.Styled(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Yellow), "  "+marker)
				}
				if err := p.Println(line); err != nil {
					return err
				}
			} else if marker := recordSideMarker(rec.Kind); marker != "" {
				if err := p.Println(p.Styled(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Yellow), marker)); err != nil {
					return err
				}
			}
			if err := p.PrintBlock(diffRecordTableString(p, res, rec)); err != nil {
				return err
			}
		}
	}
	if err := p.Println(""); err != nil {
		return err
	}
	return printDiffSummary(p, res)
}

func sectionDiffTitle(sec *diff.SectionDiff, fallback string) string {
	if sec.Title != "" {
		return sec.Title
	}
	return fallback
}

func recordSideMarker(k diff.Kind) string {
	switch k {
	case diff.LeftOnly:
		return "仅左侧存在"
	case diff.RightOnly:
		return "仅右侧存在"
	}
	return ""
}

func diffRecordTableString(p *Printer, res *diff.Result, rec *diff.RecordDiff) string {
	var leftFields, rightFields []model.Field
	if rec.Left != nil {
		leftFields = rec.Left.Fields
	}
	if rec.Right != nil {
		rightFields = rec.Right.Fields
	}
	maxFields := len(leftFields)
	if len(rightFields) > maxFields {
		maxFields = len(rightFields)
	}
	fixed := false
	for j := 0; j < maxFields; j++ {
		base := baseFieldAt(leftFields, rightFields, j)
		if base != nil && base.Offset != nil {
			fixed = true
			break
		}
	}
	headers := []string{"#", "字段", "alias", "原始值", "解析值", "差异", "类型"}
	if fixed {
		headers = append(headers, "偏移")
	}
	fieldDiffs := make(map[int]diff.FieldDiff, len(rec.Fields))
	for _, fd := range rec.Fields {
		fieldDiffs[fd.Index] = fd
	}
	rows := make([][]string, 0, maxFields)
	styles := make([][]lipgloss.Style, 0, maxFields)
	for j := 0; j < maxFields; j++ {
		base := baseFieldAt(leftFields, rightFields, j)
		if base == nil {
			continue
		}
		var left, right *model.Field
		if j < len(leftFields) {
			left = &leftFields[j]
		}
		if j < len(rightFields) {
			right = &rightFields[j]
		}
		index := j + 1
		enc := res.Left.Res.Encoding
		if rec.Left == nil {
			enc = res.Right.Res.Encoding
		}
		rawVisibleCell := ""
		parsed := ""
		if base.Missing {
			parsed = "— 未提供"
		} else {
			if base.Raw != "" {
				rawVisibleCell = field.Visible(base.Raw)
			}
			shown := base.Value
			n := textenc.EncodeLen(strings.TrimSpace(base.Raw), enc)
			parsed = fmt.Sprintf("%s(%d)", shown, n)
			if base.Error != "" {
				parsed += "  ⚠ " + base.Error
			}
		}
		diffCell := diffCellText(rec, index, fieldDiffs, left, right)
		cells := []string{
			strconv.Itoa(index),
			base.Name,
			aliasCell(base.Alias),
			rawVisibleCell,
			parsed,
			diffCell,
			typeDesc(*base),
		}
		rowStyles := []lipgloss.Style{
			lipgloss.NewStyle().Padding(0, 1).Faint(true).Align(lipgloss.Right),
			lipgloss.NewStyle().Padding(0, 1).Bold(true),
			aliasStyle(base.Alias),
			lipgloss.NewStyle().Padding(0, 1).Faint(true),
			valueStyle(*base),
			lipgloss.NewStyle().Padding(0, 1),
			typeStyle(base.Type).Padding(0, 1),
		}
		if diffCell != "" {
			rowStyles[5] = lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(lipgloss.Yellow)
		}
		if fixed {
			rng := ""
			if base.Offset != nil {
				length := 0
				if base.Length != nil {
					length = *base.Length
				}
				rng = fmt.Sprintf("[%d,%d)", *base.Offset, *base.Offset+length)
			}
			cells = append(cells, rng)
			rowStyles = append(rowStyles, lipgloss.NewStyle().Padding(0, 1).Faint(true))
		}
		rows = append(rows, cells)
		styles = append(styles, rowStyles)
	}
	headerStyles := sectionHeaderStyles(len(headers))
	headerStyles[0] = baseHeaderCell.Align(lipgloss.Right)
	return boxedTableString(p, headers, rows, headerStyles, styles, true)
}

func baseFieldAt(left, right []model.Field, j int) *model.Field {
	if j < len(left) && !left[j].Missing {
		return &left[j]
	}
	if j < len(right) {
		return &right[j]
	}
	if j < len(left) {
		return &left[j]
	}
	return nil
}

func diffCellText(rec *diff.RecordDiff, index int, fieldDiffs map[int]diff.FieldDiff, left, right *model.Field) string {
	if rec.Kind == diff.LeftOnly {
		return "仅左侧"
	}
	if rec.Kind == diff.RightOnly {
		return "仅右侧"
	}
	fd, ok := fieldDiffs[index]
	if !ok {
		return ""
	}
	switch fd.Kind {
	case diff.Changed:
		if right == nil || right.Missing {
			return "仅左侧"
		}
		return rawVisible(right.Raw)
	case diff.LeftOnly:
		return "仅左侧"
	case diff.RightOnly:
		return "仅右侧"
	}
	return ""
}

type diffJSONDoc struct {
	Left            diffJSONFile       `json:"left"`
	Right           diffJSONFile       `json:"right"`
	FileDifferences []diffJSONFileDiff `json:"file_differences"`
	Header          diffJSONSection    `json:"header"`
	Body            diffJSONSection    `json:"body"`
	Tail            diffJSONSection    `json:"tail"`
	Summary         diffJSONSummary    `json:"summary"`
}

type diffJSONFile struct {
	File       string `json:"file"`
	Protocol   string `json:"protocol,omitempty"`
	Format     string `json:"format"`
	Encoding   string `json:"encoding"`
	LineEnding string `json:"line_ending,omitempty"`
	Delimiter  string `json:"delimiter,omitempty"`
	Generic    bool   `json:"generic,omitempty"`
	Records    int    `json:"records"`
	HasHeader  bool   `json:"has_header"`
	HasTrailer bool   `json:"has_trailer"`
}

type diffJSONFileDiff struct {
	Field string `json:"field"`
	Label string `json:"label"`
	Left  string `json:"left"`
	Right string `json:"right"`
}

type diffJSONSection struct {
	Section        string           `json:"section"`
	Title          string           `json:"title,omitempty"`
	ExistsLeft     bool             `json:"exists_left"`
	ExistsRight    bool             `json:"exists_right"`
	LeftRecords    int              `json:"left_records"`
	RightRecords   int              `json:"right_records"`
	HasDifferences bool             `json:"has_differences"`
	Records        []diffJSONRecord `json:"records"`
}

type diffJSONRecord struct {
	Index       int             `json:"index"`
	Status      string          `json:"status"`
	LeftFields  int             `json:"left_fields"`
	RightFields int             `json:"right_fields"`
	Differences []diffJSONField `json:"field_differences"`
}

type diffJSONField struct {
	Index  int     `json:"index"`
	Name   string  `json:"name"`
	Alias  string  `json:"alias,omitempty"`
	Type   string  `json:"type,omitempty"`
	Status string  `json:"status"`
	Left   *string `json:"left"`
	Right  *string `json:"right"`
}

type diffJSONSummary struct {
	Different bool `json:"different"`
	File      int  `json:"file"`
	Header    int  `json:"header"`
	Body      int  `json:"body"`
	Tail      int  `json:"tail"`
	Total     int  `json:"total"`
}

func showDiffJSON(p *Printer, res *diff.Result) error {
	doc := diffJSONDocOf(res)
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

func diffJSONDocOf(res *diff.Result) diffJSONDoc {
	s := res.Summary()
	doc := diffJSONDoc{
		Left:            diffJSONFileOf(res.Left),
		Right:           diffJSONFileOf(res.Right),
		FileDifferences: make([]diffJSONFileDiff, 0, len(res.File)),
		Header:          diffJSONSectionOf(&res.Header),
		Body:            diffJSONSectionOf(&res.Body),
		Tail:            diffJSONSectionOf(&res.Tail),
		Summary: diffJSONSummary{
			Different: s.Total > 0,
			File:      s.File, Header: s.Header, Body: s.Body, Tail: s.Tail, Total: s.Total,
		},
	}
	for _, fd := range res.File {
		doc.FileDifferences = append(doc.FileDifferences, diffJSONFileDiff{
			Field: fd.Field, Label: diff.FileFieldLabel(fd.Field), Left: fd.Left, Right: fd.Right,
		})
	}
	return doc
}

func diffJSONFileOf(in diff.Input) diffJSONFile {
	return diffJSONFile{
		File: in.Filename, Protocol: in.SpecName, Format: in.Format, Encoding: in.Encoding,
		LineEnding: in.LineEnding, Delimiter: in.Delimiter, Generic: in.Generic,
		Records: len(in.Res.Records), HasHeader: in.Res.Header != nil, HasTrailer: in.Res.Trailer != nil,
	}
}

func diffJSONSectionOf(sec *diff.SectionDiff) diffJSONSection {
	out := diffJSONSection{
		Section: sec.Key, Title: sec.Title,
		ExistsLeft: sec.PresentLeft, ExistsRight: sec.PresentRight,
		LeftRecords: sec.LeftCount, RightRecords: sec.RightCount,
		HasDifferences: sec.HasDifferences,
		Records:        make([]diffJSONRecord, 0, len(sec.All)),
	}
	for i := range sec.All {
		rec := &sec.All[i]
		jr := diffJSONRecord{
			Index:       rec.Index,
			Status:      string(rec.Kind),
			Differences: make([]diffJSONField, 0, len(rec.Fields)),
		}
		if rec.Left != nil {
			jr.LeftFields = len(rec.Left.Fields)
		}
		if rec.Right != nil {
			jr.RightFields = len(rec.Right.Fields)
		}
		for _, fd := range rec.Fields {
			jf := diffJSONField{
				Index: fd.Index, Name: fd.Name, Alias: fd.Alias, Type: fd.Type, Status: string(fd.Kind),
			}
			if fd.Left != nil {
				v := fd.Left.Raw
				jf.Left = &v
			}
			if fd.Right != nil {
				v := fd.Right.Raw
				jf.Right = &v
			}
			jr.Differences = append(jr.Differences, jf)
		}
		out.Records = append(out.Records, jr)
	}
	return out
}
