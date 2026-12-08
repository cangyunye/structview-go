package field

import (
	"testing"

	"github.com/cangyunye/structview-go/model"
)

func ptr(n int) *int { return &n }

func TestFormatDec(t *testing.T) {
	cases := []struct {
		raw   string
		scale int
		want  string
	}{
		{"10050", 2, "100.50"},
		{"0025000", 5, "0.25000"},
		{"1.5", 2, "1.50"},
		{"5", 0, "5"},
		{"1.5", 0, "1.5"},
		{"-10050", 2, "-100.50"},
	}
	for _, tc := range cases {
		got, errMsg := FormatValue(model.FieldDef{Type: "dec", Scale: ptr(tc.scale)}, tc.raw)
		if errMsg != "" || got != tc.want {
			t.Fatalf("dec %q scale %d = %q err %q, want %q", tc.raw, tc.scale, got, errMsg, tc.want)
		}
	}
}

func TestFormatInt(t *testing.T) {
	for raw, want := range map[string]string{"0012": "12", "-5": "-5", "+7": "7"} {
		got, errMsg := FormatValue(model.FieldDef{Type: "int"}, raw)
		if errMsg != "" || got != want {
			t.Fatalf("int %q = %q err %q, want %q", raw, got, errMsg, want)
		}
	}
}

func TestFormatDateAndTime(t *testing.T) {
	got, errMsg := FormatValue(model.FieldDef{Type: "date"}, "20260101")
	if errMsg != "" || got != "2026-01-01" {
		t.Fatalf("date = %q err %q", got, errMsg)
	}
	got, errMsg = FormatValue(model.FieldDef{Type: "date", Fmt: "%Y-%m-%d"}, "2026-01-01")
	if errMsg != "" || got != "2026-01-01" {
		t.Fatalf("date custom = %q err %q", got, errMsg)
	}
	got, errMsg = FormatValue(model.FieldDef{Type: "time"}, "132455")
	if errMsg != "" || got != "13:24:55" {
		t.Fatalf("time = %q err %q", got, errMsg)
	}
	if _, errMsg = FormatValue(model.FieldDef{Type: "date"}, "20260230"); errMsg == "" {
		t.Fatal("invalid date should produce an error")
	}
}

func TestFormatHexEnumAndVisible(t *testing.T) {
	got, errMsg := FormatValue(model.FieldDef{Type: "hex"}, "4d 30")
	if errMsg != "" || got != "4D 30" {
		t.Fatalf("hex = %q err %q", got, errMsg)
	}
	if _, errMsg = FormatValue(model.FieldDef{Type: "hex"}, "zz"); errMsg != "内容不是十六进制" {
		t.Fatalf("hex error = %q", errMsg)
	}
	fd := model.FieldDef{Type: "enum", Map: map[string]string{"00": "成功"}}
	got, errMsg = FormatValue(fd, "00")
	if errMsg != "" || got != "成功" {
		t.Fatalf("enum = %q err %q", got, errMsg)
	}
	got, errMsg = FormatValue(fd, "99")
	if errMsg != "" || got != "99" {
		t.Fatalf("unknown enum = %q err %q", got, errMsg)
	}
	if got := Visible("ab  \t"); got != "ab··→" {
		t.Fatalf("visible = %q", got)
	}
}

func TestFormatErrors(t *testing.T) {
	if _, errMsg := FormatValue(model.FieldDef{Type: "int"}, "abc"); errMsg != "无法解析为整数" {
		t.Fatalf("int error = %q", errMsg)
	}
	if _, errMsg := FormatValue(model.FieldDef{Type: "dec", Scale: ptr(2)}, "abc"); errMsg != "无法解析为数值" {
		t.Fatalf("dec error = %q", errMsg)
	}
}

func TestParseStrptime(t *testing.T) {
	tm, err := ParseStrptime("20260101132455", "%Y%m%d%H%M%S")
	if err != nil {
		t.Fatal(err)
	}
	if tm.Format("2006-01-02 15:04:05") != "2026-01-01 13:24:55" {
		t.Fatalf("unexpected time: %v", tm)
	}
	if _, err := ParseStrptime("20260230", "%Y%m%d"); err == nil {
		t.Fatal("expected invalid date error")
	}
	if _, err := ParseStrptime("2026-01-01", "%Y%m%d"); err == nil {
		t.Fatal("expected literal mismatch")
	}
}
