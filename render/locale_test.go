package render

import (
	"bytes"
	"io"
	"os"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/cangyunye/structview-go/termenc"
)

func TestPrinterTakesTheLocaleOfAFileOnly(t *testing.T) {
	t.Setenv("SV_IOENCODING", "")
	t.Setenv("LC_ALL", "zh_CN.GBK")

	var buf bytes.Buffer
	p := NewPrinter(&buf, true)
	if !p.Charset.IsUTF8() {
		t.Fatalf("a buffer inside the process got the locale's charset: %s", p.Charset.Name())
	}
	if err := p.Println("✓ 已修改"); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "✓ 已修改\n" {
		t.Errorf("buffer got %q, want the text as it is", got)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p = NewPrinter(w, true)
	if p.Charset.Name() != "gbk" {
		t.Fatalf("a pipe carried a %s printer, want gbk", p.Charset.Name())
	}
	if err := p.Println("✓ 已修改"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	text, err := simplifiedchinese.GBK.NewDecoder().String(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if text != "√ 已修改\n" {
		t.Errorf("the pipe received %q, want GBK for \"√ 已修改\\n\"", text)
	}
}

func TestPrinterCharsetConvertsEveryWrite(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{W: &buf, Charset: termenc.GBK}
	if err := p.Print("✗"); err != nil {
		t.Fatal(err)
	}
	if err := p.Println("⚠ 警告"); err != nil {
		t.Fatal(err)
	}
	if err := p.PrintBlock("╭─╮\n✓\n\n"); err != nil {
		t.Fatal(err)
	}
	got, err := simplifiedchinese.GBK.NewDecoder().String(buf.String())
	if err != nil {
		t.Fatal(err)
	}
	if want := "×▲ 警告\n╭─╮\n√\n"; got != want {
		t.Errorf("Print and PrintBlock wrote %q, want %q", got, want)
	}
}

func TestPrinterTerminalKeepsTheFile(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p := &Printer{W: w, Charset: termenc.GBK}
	out := p.terminal()
	if out == io.Writer(w) {
		t.Fatal("a GBK printer handed bubbletea the bare file; it would write UTF-8")
	}
	if _, err := io.WriteString(out, "✓"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := simplifiedchinese.GBK.NewDecoder().String(string(data)); err != nil || got != "√" {
		t.Errorf("the terminal received %q, %v; want √", got, err)
	}

	p = &Printer{W: w}
	if p.terminal() != io.Writer(w) {
		t.Error("a UTF-8 printer wrapped a file it should hand over as it is")
	}
}
