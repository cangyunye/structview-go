package render

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// stubConsole makes consoleWidth report exactly the given files as terminals
// of the given width, so redirected output can be simulated without a pty.
func stubConsole(t *testing.T, terminals map[*os.File]int) {
	t.Helper()
	old := consoleWidth
	t.Cleanup(func() { consoleWidth = old })
	consoleWidth = func(f *os.File) (int, bool) {
		width, ok := terminals[f]
		return width, ok
	}
}

func TestTerminalWidth(t *testing.T) {
	cases := []struct {
		name    string
		columns string
		ttys    map[*os.File]int
		want    int
	}{
		{name: "COLUMNS wins", columns: "100", ttys: map[*os.File]int{os.Stdout: 118, os.Stderr: 200}, want: 100},
		{name: "writer is a terminal", ttys: map[*os.File]int{os.Stdout: 118, os.Stderr: 200}, want: 118},
		{name: "writer redirected, stderr is a terminal", ttys: map[*os.File]int{os.Stderr: 118, os.Stdin: 132}, want: 118},
		{name: "writer redirected, only stdin is a terminal", ttys: map[*os.File]int{os.Stdin: 132}, want: 132},
		{name: "no terminal at all", want: 80},
		{name: "invalid COLUMNS is ignored", columns: "wide", ttys: map[*os.File]int{os.Stderr: 118}, want: 118},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stubConsole(t, c.ttys)
			t.Setenv("COLUMNS", c.columns)
			if got := terminalWidth(os.Stdout); got != c.want {
				t.Fatalf("terminalWidth = %d, want %d", got, c.want)
			}
		})
	}
}

func TestShowWidthFollowsTerminalBehindStderr(t *testing.T) {
	t.Setenv("COLUMNS", "")
	show := func() string {
		var buf bytes.Buffer
		if err := Show(&buf, sampleWide(), Options{Filename: "demo.csv", View: "table", NoColor: true}); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}

	// 80 columns would give 10+2; only a 40-column terminal explains 4+4+4.
	stubConsole(t, map[*os.File]int{os.Stderr: 40})
	if out := show(); !strings.Contains(out, "接上 · 字段 5-8/12") {
		t.Fatalf("expected the layout to follow the stderr terminal:\n%s", out)
	}

	stubConsole(t, map[*os.File]int{os.Stderr: 100})
	if out := show(); strings.Contains(out, "接上") {
		t.Fatalf("unexpected segmentation:\n%s", out)
	}
}
