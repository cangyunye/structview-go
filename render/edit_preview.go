package render

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/cangyunye/structview-go/edit"
	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/textenc"
)

// EditPreview is the value one field will hold after the staged edits.
type EditPreview struct {
	Index int    // 0-based field index
	Raw   string // protocol-raw value after the edit
	Value string // display value after the edit
}

// EditBatchRow is one row of the batch preview table: a record whose field
// changes.
type EditBatchRow struct {
	Record int
	LineNo int
	Field  string
	Old    string
	New    string
}

// EditView renders the plain, non-TUI tables of `sv edit`. Every table gives
// the field alias a column of its own, and never starts the interactive
// viewer: `sv edit` owns the terminal and reads its prompts from stdin.
type EditView struct {
	p   *Printer
	res *model.ParseResult
}

// NewEditView creates a view for one parse result.
func NewEditView(w io.Writer, res *model.ParseResult, noColor bool) *EditView {
	return NewEditViewWith(NewPrinter(w, noColor), res)
}

// NewEditViewWith is NewEditView for a printer the caller built itself. A
// caller that wraps its output afterwards has to build the printer from the
// file first: NewPrinter recognises a terminal, and with it colour and
// width, only through the *os.File it is given.
func NewEditViewWith(p *Printer, res *model.ParseResult) *EditView {
	return &EditView{p: p, res: res}
}

// LineEndingLabel names a line-ending code the way the summaries show it:
// "Unix(LF)", "DOS(CRLF)", "Mac(CR)", or "行尾混用".
func LineEndingLabel(code string) string {
	return lineEndingLabels[code]
}

// Printer exposes the styled writer so callers can print their own lines.
func (v *EditView) Printer() *Printer { return v.p }

// Intro prints the opening screen of the interactive mode: the file line, the
// notes, and the header section. The record the session is on is left to the
// caller, which renders it with Record in the same style.
func (v *EditView) Intro(filename string, notes []string) error {
	if err := showHeader(v.p, filename, v.res); err != nil {
		return err
	}
	if err := showNotes(v.p, notes); err != nil {
		return err
	}
	if err := v.p.Println(""); err != nil {
		return err
	}
	if v.res.Header == nil {
		return nil
	}
	title := v.res.Header.Title
	if title == "" {
		title = "文件头"
	}
	if err := v.Record(title, v.res.Header.Fields, nil, "解析值"); err != nil {
		return err
	}
	return v.p.Println("")
}

// Section renders the file header or trailer with the alias column.
func (v *EditView) Section(sec *model.Section) error {
	rows := make([][]string, 0, len(sec.Fields))
	styles := make([][]lipgloss.Style, 0, len(sec.Fields))
	for _, f := range sec.Fields {
		value := f.Value
		if f.Missing {
			value = "— 未提供"
		} else if f.Error != "" {
			value += "  ⚠ " + f.Error
		}
		rows = append(rows, []string{f.Name, aliasCell(f.Alias), value})
		styles = append(styles, []lipgloss.Style{
			lipgloss.NewStyle().Padding(0, 1).Bold(true),
			aliasStyle(f.Alias),
			valueStyle(f),
		})
	}
	return boxedTable(v.p, []string{"字段", "alias", "值"}, rows, sectionHeaderStyles(3), styles, true)
}

// Heading prints a section title followed by a rule to the output width.
func (v *EditView) Heading(title string) error {
	return v.p.Println(headingString(v.p, "── "+title))
}

func headingString(p *Printer, line string) string {
	if pad := p.Width - lipgloss.Width(line) - 1; pad > 0 {
		line += " " + strings.Repeat("─", pad)
	}
	return p.Styled(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan), line)
}

// Record renders the fields of one record as a framed table: number, name,
// alias, raw value, the value column, type, and the offset for fixed files.
// preview holds the values to show instead of the parsed ones; valueHeader
// names that column ("解析值" for the current state, "预览值" for a preview).
// title, when not empty, is printed as a heading above the table.
func (v *EditView) Record(title string, fields []model.Field, preview []EditPreview, valueHeader string) error {
	var head string
	if title != "" {
		head = headingString(v.p, "── "+title)
	}
	return v.p.PrintBlock(v.recordTableString(fields, preview, valueHeader, head))
}

func (v *EditView) recordTableString(fields []model.Field, preview []EditPreview, valueHeader, head string) string {
	fixed := false
	for _, f := range fields {
		if f.Offset != nil {
			fixed = true
			break
		}
	}
	staged := make(map[int]EditPreview, len(preview))
	for _, pv := range preview {
		staged[pv.Index] = pv
	}
	headers := []string{"#", "字段", "alias", "原始值", valueHeader, "类型"}
	if fixed {
		headers = append(headers, "偏移")
	}
	rows := make([][]string, 0, len(fields))
	styles := make([][]lipgloss.Style, 0, len(fields))
	for j, f := range fields {
		shown, n := f.Value, textenc.EncodeLen(strings.TrimSpace(f.Raw), v.res.Encoding)
		changed := false
		if pv, ok := staged[j]; ok {
			shown, n, changed = pv.Value, textenc.EncodeLen(strings.TrimSpace(pv.Raw), v.res.Encoding), true
		}
		value := fmt.Sprintf("%s(%d)", shown, n)
		if f.Missing {
			value = "— 未提供"
		} else if f.Error != "" && !changed {
			value += "  ⚠ " + f.Error
		}
		rawVisible := ""
		if f.Raw != "" && !f.Missing {
			rawVisible = field.Visible(f.Raw)
		}
		cells := []string{fmt.Sprint(j + 1), f.Name, aliasCell(f.Alias), rawVisible, value, typeDesc(f)}
		rowStyles := []lipgloss.Style{
			lipgloss.NewStyle().Padding(0, 1).Faint(true).Align(lipgloss.Right),
			lipgloss.NewStyle().Padding(0, 1).Bold(true),
			aliasStyle(f.Alias),
			lipgloss.NewStyle().Padding(0, 1).Faint(true),
			valueStyle(f),
			typeStyle(f.Type).Padding(0, 1),
		}
		if changed {
			// A staged value replaces the parsed one, so it must not inherit
			// the parse-error colour of the value it overwrites.
			rowStyles[4] = lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(lipgloss.BrightGreen)
		}
		if fixed {
			rng := ""
			if f.Offset != nil {
				length := 0
				if f.Length != nil {
					length = *f.Length
				}
				rng = fmt.Sprintf("[%d,%d)", *f.Offset, *f.Offset+length)
			}
			cells = append(cells, rng)
			rowStyles = append(rowStyles, lipgloss.NewStyle().Padding(0, 1).Faint(true))
		}
		rows = append(rows, cells)
		styles = append(styles, rowStyles)
	}
	headerStyles := sectionHeaderStyles(len(headers))
	headerStyles[0] = baseHeaderCell.Align(lipgloss.Right)
	body := boxedTableString(v.p, headers, rows, headerStyles, styles, true)
	if head == "" {
		return body
	}
	return head + "\n" + body
}

func aliasCell(alias string) string {
	if alias == "" {
		return "—"
	}
	return alias
}

func aliasStyle(alias string) lipgloss.Style {
	if alias == "" {
		return lipgloss.NewStyle().Padding(0, 1).Faint(true)
	}
	return baseCell
}

// FieldTypeDesc describes a declared field's type the way the tables show it:
// "str(8)", "dec(7,5)", "enum".
func FieldTypeDesc(fd model.FieldDef) string {
	return typeDesc(model.Field{Name: fd.Name, Type: fd.Type, Length: fd.Length, Scale: fd.Scale})
}

// ValueHint says what a field accepts, for the interactive value prompt:
// the options of an enum, the layout of a date, the scale of an amount, and
// the byte budget of a fixed-length field.
func (v *EditView) ValueHint(fd model.FieldDef, f model.Field) string {
	var hints []string
	switch field.NormalizeType(fd.Type) {
	case "enum":
		if len(fd.Map) > 0 {
			hints = append(hints, "可选 "+strings.Join(edit.EnumOptions(fd), "、")+"（写键或显示值均可）")
		}
	case "date":
		hints = append(hints, "格式 "+dateLayout(fd)+"，可写 YYYY-MM-DD 或文件原始形式")
	case "time":
		hints = append(hints, "格式 "+dateLayout(fd)+"，可写 HH:MM:SS 或文件原始形式")
	case "dec":
		if fd.Scale != nil {
			hints = append(hints, fmt.Sprintf("展示形式的小数，按 scale=%d 还原为原始值", *fd.Scale))
		}
	case "hex":
		hints = append(hints, "十六进制，空格可省略")
	case "int":
		hints = append(hints, "整数")
	}
	if fd.Length != nil {
		used := textenc.EncodeLen(strings.TrimSpace(f.Raw), v.res.Encoding)
		hints = append(hints, fmt.Sprintf("定长 %dB，当前 %dB", *fd.Length, used))
	}
	return strings.Join(hints, " · ")
}

// dateLayout is the strptime layout a date or time field is stored in.
func dateLayout(fd model.FieldDef) string {
	if fd.Fmt != "" {
		return fd.Fmt
	}
	if field.NormalizeType(fd.Type) == "time" {
		return "%H%M%S"
	}
	return "%Y%m%d"
}

// Batch renders the batch preview: one row per record whose field changes.
func (v *EditView) Batch(title string, rows []EditBatchRow) error {
	cells := make([][]string, 0, len(rows))
	styles := make([][]lipgloss.Style, 0, len(rows))
	for _, r := range rows {
		cells = append(cells, []string{fmt.Sprint(r.Record), fmt.Sprint(r.LineNo), r.Field, r.Old, r.New})
		styles = append(styles, []lipgloss.Style{
			lipgloss.NewStyle().Padding(0, 1).Faint(true).Align(lipgloss.Right),
			lipgloss.NewStyle().Padding(0, 1).Faint(true).Align(lipgloss.Right),
			lipgloss.NewStyle().Padding(0, 1).Bold(true),
			lipgloss.NewStyle().Padding(0, 1).Faint(true),
			lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(lipgloss.BrightGreen),
		})
	}
	headerStyles := sectionHeaderStyles(5)
	headerStyles[0] = baseHeaderCell.Align(lipgloss.Right)
	headerStyles[1] = baseHeaderCell.Align(lipgloss.Right)
	var out string
	if title != "" {
		out = headingString(v.p, "── "+title) + "\n"
	}
	if len(rows) == 0 {
		out += pDim(v.p, "（没有将修改的记录）")
		return v.p.PrintBlock(out)
	}
	return v.p.PrintBlock(out + boxedTableString(v.p, []string{"#", "行", "字段", "原值", "预览值"},
		cells, headerStyles, styles, true))
}

// List renders body records with the read command's table layout.
func (v *EditView) List(records []model.Record, perLine *int) error {
	if len(records) == 0 {
		return v.Note("（无记录）")
	}
	res := *v.res
	res.Records = records
	return showTable(v.p, &res, false, perLine)
}

// Note prints a dim informational line.
func (v *EditView) Note(text string) error {
	if text == "" {
		return v.p.Println("")
	}
	return v.p.Println(pDim(v.p, text))
}

// OK prints a green confirmation line.
func (v *EditView) OK(text string) error {
	return v.p.Println(v.p.Styled(lipgloss.NewStyle().Foreground(lipgloss.Green), text))
}

// Warn prints a yellow warning line.
func (v *EditView) Warn(text string) error {
	return v.p.Println(v.p.Styled(lipgloss.NewStyle().Foreground(lipgloss.Yellow), text))
}

// Fail prints a red error line, indenting any continuation lines.
func (v *EditView) Fail(text string) error {
	lines := strings.Split(text, "\n")
	for i := range lines {
		if i > 0 {
			lines[i] = "  " + lines[i]
		}
	}
	return v.p.Println(v.p.Styled(lipgloss.NewStyle().Foreground(lipgloss.Red), strings.Join(lines, "\n")))
}

// Prompt writes a prompt without a newline.
func (v *EditView) Prompt(text string) error {
	_, err := fmt.Fprint(v.p.W, v.p.Charset.Convert(v.p.Styled(lipgloss.NewStyle().Bold(true), text)))
	return err
}

func pDim(p *Printer, text string) string {
	return p.Styled(lipgloss.NewStyle().Faint(true), text)
}
