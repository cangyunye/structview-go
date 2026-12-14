package render

import (
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cangyunye/structview-go/model"
)

const (
	tuiDefaultWidth  = 80
	tuiDefaultHeight = 24
	tuiChromeLines   = 2 // status + footer
	tuiFrameLines    = 4 // top border + header + header rule + bottom border
)

type tuiKeyMap struct {
	Quit       key.Binding
	Up         key.Binding
	Down       key.Binding
	PageUp     key.Binding
	PageDown   key.Binding
	Home       key.Binding
	End        key.Binding
	PrevField  key.Binding
	NextField  key.Binding
	Detail     key.Binding
	Table      key.Binding
	NextRecord key.Binding
	PrevRecord key.Binding
}

func defaultTUIKeys() tuiKeyMap {
	return tuiKeyMap{
		Quit: key.NewBinding(
			key.WithKeys("q", "Q", "esc", "ctrl+c"),
			key.WithHelp("q", "退出"),
		),
		Up: key.NewBinding(
			key.WithKeys("up", "k"),
			key.WithHelp("↑/k", "上滚"),
		),
		Down: key.NewBinding(
			key.WithKeys("down", "j"),
			key.WithHelp("↓/j", "下滚"),
		),
		PageUp: key.NewBinding(
			key.WithKeys("pgup", "b"),
			key.WithHelp("PgUp/b", "上一页"),
		),
		PageDown: key.NewBinding(
			key.WithKeys("pgdown", "space", "f"),
			key.WithHelp("PgDn/space", "下一页"),
		),
		Home: key.NewBinding(
			key.WithKeys("home", "g"),
			key.WithHelp("Home/g", "首条"),
		),
		End: key.NewBinding(
			key.WithKeys("end", "G"),
			key.WithHelp("End/G", "末条"),
		),
		PrevField: key.NewBinding(
			key.WithKeys("left", "h"),
			key.WithHelp("←/h", "上一字段段"),
		),
		NextField: key.NewBinding(
			key.WithKeys("right", "l"),
			key.WithHelp("→/l", "下一字段段"),
		),
		Detail: key.NewBinding(
			key.WithKeys("d"),
			key.WithHelp("d", "详情"),
		),
		Table: key.NewBinding(
			key.WithKeys("t"),
			key.WithHelp("t", "表格"),
		),
		NextRecord: key.NewBinding(
			key.WithKeys("n"),
			key.WithHelp("n", "下一条记录"),
		),
		PrevRecord: key.NewBinding(
			key.WithKeys("p"),
			key.WithHelp("p", "上一条记录"),
		),
	}
}

// tuiModel is the interactive table/detail viewer. It renders only the
// visible page of records so opening a large file stays instant.
type tuiModel struct {
	res      *model.ParseResult
	raw      bool
	color    bool
	filename string
	keys     tuiKeyMap

	width  int
	height int
	mode   string // table / detail

	perLine  int
	autoPer  bool
	segment  int
	segments int
	top      int
	detail   int
	vp       viewport.Model
}

func newTUIModel(p *Printer, res *model.ParseResult, opts Options) tuiModel {
	mode := "table"
	if opts.View == "detail" {
		mode = "detail"
	}
	m := tuiModel{
		res:      res,
		raw:      opts.Raw,
		color:    p.Color,
		filename: opts.Filename,
		keys:     defaultTUIKeys(),
		width:    p.Width,
		height:   tuiDefaultHeight,
		mode:     mode,
	}
	if m.width <= 0 {
		m.width = tuiDefaultWidth
	}
	switch {
	case opts.PerLine != nil && *opts.PerLine > 0:
		m.perLine = *opts.PerLine
	case opts.PerLine != nil && *opts.PerLine <= 0:
		m.perLine = 0 // all fields in one segment
	default:
		m.autoPer = true
	}
	m.layout()
	return m
}

func (m *tuiModel) layout() {
	if m.width < 20 {
		m.width = 20
	}
	if m.height < 8 {
		m.height = 8
	}
	if len(m.res.Records) == 0 {
		m.segments = 1
		m.segment = 0
		m.top = 0
		m.detail = 0
		return
	}
	n := len(m.res.Records[0].Fields)
	if m.autoPer {
		m.perLine = autoPerLine(m.printer(), m.res, m.raw)
	}
	if m.perLine <= 0 || m.perLine > n {
		m.perLine = n
	}
	m.segments = 1
	if n > 0 && m.perLine > 0 {
		m.segments = (n + m.perLine - 1) / m.perLine
	}
	if m.segment >= m.segments {
		m.segment = m.segments - 1
	}
	if m.segment < 0 {
		m.segment = 0
	}
	m.top = m.clampTop(m.top)
	if m.detail >= len(m.res.Records) {
		m.detail = len(m.res.Records) - 1
	}
	if m.detail < 0 {
		m.detail = 0
	}
	if m.mode == "detail" {
		m.resetViewport()
	}
}

func (m tuiModel) printer() *Printer {
	return &Printer{W: io.Discard, Color: m.color, Width: m.width}
}

func (m tuiModel) pageSize() int {
	n := m.height - tuiChromeLines - tuiFrameLines
	if n < 1 {
		n = 1
	}
	return n
}

func (m tuiModel) maxTop() int {
	n := len(m.res.Records) - m.pageSize()
	if n < 0 {
		n = 0
	}
	return n
}

func (m tuiModel) clampTop(v int) int {
	if v > m.maxTop() {
		v = m.maxTop()
	}
	if v < 0 {
		v = 0
	}
	return v
}

func (m tuiModel) segmentRange() (int, int) {
	if len(m.res.Records) == 0 {
		return 0, 0
	}
	n := len(m.res.Records[0].Fields)
	if m.perLine <= 0 || m.perLine > n {
		return 0, n
	}
	s := m.segment * m.perLine
	e := s + m.perLine
	if e > n {
		e = n
	}
	return s, e
}

func (m tuiModel) pageRecords() []model.Record {
	if len(m.res.Records) == 0 {
		return nil
	}
	top := m.clampTop(m.top)
	end := top + m.pageSize()
	if end > len(m.res.Records) {
		end = len(m.res.Records)
	}
	return m.res.Records[top:end]
}

func (m tuiModel) detailRecord() model.Record {
	idx := m.detail
	if idx < 0 {
		idx = 0
	}
	if idx >= len(m.res.Records) {
		idx = len(m.res.Records) - 1
	}
	return m.res.Records[idx]
}

func (m *tuiModel) resetViewport() {
	if len(m.res.Records) == 0 {
		return
	}
	h := m.height - tuiChromeLines
	if h < 1 {
		h = 1
	}
	vp := viewport.New(viewport.WithWidth(m.width), viewport.WithHeight(h))
	vp.SoftWrap = false
	vp.SetContent(detailTableString(m.printer(), m.res, m.detailRecord(), m.raw))
	m.vp = vp
}

func (m tuiModel) Init() tea.Cmd {
	return nil
}

func (m tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		return m, nil
	case tea.KeyPressMsg:
		next, cmd := m.handleKey(msg)
		return next, cmd
	}
	if m.mode == "detail" {
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m tuiModel) handleKey(msg tea.KeyPressMsg) (tuiModel, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case m.mode == "detail":
		switch {
		case key.Matches(msg, m.keys.NextRecord):
			if m.detail < len(m.res.Records)-1 {
				m.detail++
				m.resetViewport()
			}
		case key.Matches(msg, m.keys.PrevRecord):
			if m.detail > 0 {
				m.detail--
				m.resetViewport()
			}
		case key.Matches(msg, m.keys.Table):
			m.mode = "table"
			m.top = m.clampTop(m.detail)
		default:
			var cmd tea.Cmd
			m.vp, cmd = m.vp.Update(msg)
			return m, cmd
		}
		return m, nil
	default:
		switch {
		case key.Matches(msg, m.keys.Down):
			m.top = m.clampTop(m.top + 1)
		case key.Matches(msg, m.keys.Up):
			m.top = m.clampTop(m.top - 1)
		case key.Matches(msg, m.keys.PageDown):
			m.top = m.clampTop(m.top + m.pageSize())
		case key.Matches(msg, m.keys.PageUp):
			m.top = m.clampTop(m.top - m.pageSize())
		case key.Matches(msg, m.keys.Home):
			m.top = 0
		case key.Matches(msg, m.keys.End):
			m.top = m.maxTop()
		case key.Matches(msg, m.keys.NextField):
			if m.segment < m.segments-1 {
				m.segment++
			}
		case key.Matches(msg, m.keys.PrevField):
			if m.segment > 0 {
				m.segment--
			}
		case key.Matches(msg, m.keys.Detail):
			m.mode = "detail"
			m.detail = m.top
			m.resetViewport()
		}
		return m, nil
	}
}

func (m tuiModel) View() tea.View {
	body := m.tableView()
	if m.mode == "detail" {
		body = m.vp.View()
	}
	v := tea.NewView(m.statusLine() + "\n" + body + "\n" + m.footer())
	v.AltScreen = true
	return v
}

func (m tuiModel) tableView() string {
	if len(m.res.Records) == 0 {
		return ""
	}
	start, end := m.segmentRange()
	return tableBlockString(m.printer(), m.res, m.raw, start, end, m.pageRecords())
}

func (m tuiModel) statusLine() string {
	p := m.printer()
	bold := lipgloss.NewStyle().Bold(true)
	dim := lipgloss.NewStyle().Faint(true)
	cyan := lipgloss.NewStyle().Foreground(lipgloss.Cyan)

	total := len(m.res.Records)
	if total == 0 {
		return p.Styled(dim, "（无记录）")
	}
	if m.mode == "detail" {
		rec := m.detailRecord()
		head := p.Styled(bold, fmt.Sprintf("记录 %d/%d", rec.Index, total))
		if rec.LineNo > 0 {
			head += p.Styled(dim, fmt.Sprintf(" (行 %d)", rec.LineNo))
		}
		return head + p.Styled(dim, " · ") + p.Styled(cyan, "detail")
	}
	top := m.clampTop(m.top)
	end := top + m.pageSize()
	if end > total {
		end = total
	}
	line := p.Styled(bold, fmt.Sprintf("记录 %d-%d/%d", top+1, end, total))
	if n := len(m.res.Records[0].Fields); n > 0 {
		s, e := m.segmentRange()
		line += p.Styled(dim, " · ") + p.Styled(cyan, fmt.Sprintf("字段 %d-%d/%d", s+1, e, n))
	}
	return line + p.Styled(dim, " · table")
}

func (m tuiModel) footer() string {
	p := m.printer()
	dim := lipgloss.NewStyle().Faint(true)
	help := "↑/↓ 滚动 · PgUp/PgDn 翻页 · ←/→ 字段 · d 详情 · q 退出"
	if m.mode == "detail" {
		help = "↑/↓ 滚动 · n/p 记录 · t 表格 · q 退出"
	}
	line := p.Styled(dim, help) + "  " + typeLegend(p)
	return ansi.Truncate(line, m.width, "…")
}

func typeLegend(p *Printer) string {
	types := []string{"int", "dec", "date", "time", "enum", "hex", "str"}
	parts := make([]string, 0, len(types))
	for _, t := range types {
		style := typeStyle(t)
		if t == "str" {
			style = lipgloss.NewStyle()
		}
		parts = append(parts, p.Styled(style, t))
	}
	return p.Styled(lipgloss.NewStyle().Faint(true), "类型 ") + strings.Join(parts, " ")
}

// runTUI starts the interactive viewer. It uses the alternate screen so the
// surrounding header/trailer stay untouched, then returns the final frame so
// Show can echo it back into normal scrollback after the TUI exits.
func runTUI(p *Printer, res *model.ParseResult, opts Options) (string, error) {
	m := newTUIModel(p, res, opts)
	prog := tea.NewProgram(m, tea.WithInput(os.Stdin), tea.WithOutput(p.terminal()))
	final, err := prog.Run()
	if err != nil {
		return "", err
	}
	if fm, ok := final.(tuiModel); ok {
		return fm.View().Content, nil
	}
	return "", nil
}
