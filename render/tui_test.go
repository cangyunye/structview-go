package render

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/cangyunye/structview-go/model"
)

func tuiSampleRecords(n, cols int) *model.ParseResult {
	res := &model.ParseResult{Fmt: "delimited", Encoding: "utf-8", SpecName: "tui"}
	for i := 1; i <= n; i++ {
		fields := make([]model.Field, cols)
		for j := 0; j < cols; j++ {
			name := fmt.Sprintf("F%d", j+1)
			alias := fmt.Sprintf("字段%d", j+1)
			fields[j] = model.Field{Name: name, Alias: alias, Type: "str", Raw: "v", Value: "v"}
		}
		res.Records = append(res.Records, model.Record{Index: i, LineNo: i, Fields: fields})
	}
	return res
}

func tuiKeyMsg(code rune, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: text}
}

func TestTUIModelTableNavigation(t *testing.T) {
	p := &Printer{W: io.Discard, Color: false, Width: 80}
	perLine := 3
	m := newTUIModel(p, tuiSampleRecords(30, 6), Options{View: "table", PerLine: &perLine})
	m.width, m.height = 80, 20
	m.layout()

	if m.segments != 2 {
		t.Fatalf("segments = %d", m.segments)
	}
	if got := m.pageSize(); got != 14 {
		t.Fatalf("pageSize = %d", got)
	}
	view := m.View().Content
	if !m.View().AltScreen {
		t.Fatal("interactive view should use the alternate screen")
	}
	for _, want := range []string{"╭", "╯", "F1 · 字段1", "记录 1-14/30", "字段 1-3/6", "table"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q:\n%s", want, view)
		}
	}

	m, _ = m.handleKey(tuiKeyMsg(tea.KeyDown, ""))
	if m.top != 1 {
		t.Fatalf("after down top = %d", m.top)
	}
	m, _ = m.handleKey(tuiKeyMsg(tea.KeyPgDown, ""))
	if m.top != 15 {
		t.Fatalf("after pgdown top = %d", m.top)
	}
	m, _ = m.handleKey(tuiKeyMsg(tea.KeyEnd, ""))
	if m.top != m.maxTop() {
		t.Fatalf("after end top = %d want %d", m.top, m.maxTop())
	}
	m, _ = m.handleKey(tuiKeyMsg(tea.KeyRight, ""))
	if m.segment != 1 {
		t.Fatalf("after right segment = %d", m.segment)
	}
	if got := m.View().Content; !strings.Contains(got, "字段 4-6/6") {
		t.Fatalf("segment status not updated:\n%s", got)
	}

	m, _ = m.handleKey(tuiKeyMsg('d', "d"))
	if m.mode != "detail" {
		t.Fatalf("mode = %q", m.mode)
	}
	if got := m.View().Content; !strings.Contains(got, "detail") || !strings.Contains(got, "╭") {
		t.Fatalf("detail view missing frame/status:\n%s", got)
	}
	before := m.detail
	m, _ = m.handleKey(tuiKeyMsg('n', "n"))
	if m.detail != before+1 {
		t.Fatalf("detail index = %d want %d", m.detail, before+1)
	}
	m, _ = m.handleKey(tuiKeyMsg('t', "t"))
	if m.mode != "table" {
		t.Fatalf("mode after t = %q", m.mode)
	}

	if _, cmd := m.handleKey(tuiKeyMsg('q', "q")); cmd == nil {
		t.Fatal("q should return tea.Quit")
	}
}

func TestTUIModelResizeRecomputesPage(t *testing.T) {
	p := &Printer{W: io.Discard, Color: false, Width: 80}
	m := newTUIModel(p, tuiSampleRecords(30, 6), Options{View: "table"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	mm := next.(tuiModel)
	if got := mm.pageSize(); got != 6 {
		t.Fatalf("pageSize after resize = %d", got)
	}
	lines := strings.Split(mm.View().Content, "\n")
	if len(lines) > 12 {
		t.Fatalf("view has %d lines, want <= 12", len(lines))
	}
}

// TestTUIModelViewDefault pins the mode the viewer opens in: detail, unless
// the view is table.
func TestTUIModelViewDefault(t *testing.T) {
	p := &Printer{W: io.Discard, Color: false, Width: 80}
	for _, c := range []struct {
		view string
		want string
	}{{"", "detail"}, {"detail", "detail"}, {"table", "table"}} {
		m := newTUIModel(p, tuiSampleRecords(3, 3), Options{View: c.view})
		if m.mode != c.want {
			t.Errorf("view %q starts in %q, want %q", c.view, m.mode, c.want)
		}
	}
}

func TestTUIModelStartsInDetailView(t *testing.T) {
	p := &Printer{W: io.Discard, Color: false, Width: 100}
	m := newTUIModel(p, tuiSampleRecords(3, 3), Options{View: "detail"})
	m.width, m.height = 100, 20
	m.layout()
	if m.mode != "detail" {
		t.Fatalf("mode = %q, want detail", m.mode)
	}
	view := m.View().Content
	for _, want := range []string{"记录 1/3", "detail", "F1 · 字段1", "╭"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q:\n%s", want, view)
		}
	}
}

func TestCanRunTUIIgnoresBuffer(t *testing.T) {
	var buf bytes.Buffer
	if canRunTUI(&buf, tuiSampleRecords(1, 1), Options{View: "table"}) {
		t.Fatal("TUI must not start for a non-file writer")
	}
}
