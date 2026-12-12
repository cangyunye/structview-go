package edit

import (
	"strings"
	"testing"
)

func TestParseAssignment(t *testing.T) {
	cases := []struct {
		expr     string
		selector string
		field    string
		column   int
		value    string
	}{
		{"#3.交易金额=200.00", "3", "交易金额", 0, "200.00"},
		{"#3.交易金额 = 200.00", "3", "交易金额", 0, "200.00"},
		{`#*.状态 = "00"`, "*", "状态", 0, "00"},
		{`#1-5.状态="01"`, "1-5", "状态", 0, "01"},
		{`#1,3,7.备注 = "人工核对"`, "1,3,7", "备注", 0, "人工核对"},
		{"#1 - 3 , 7 .备注=1", "1 - 3 , 7", "备注", 0, "1"},
		{`#3 | .备注 = "含;分号|竖线"`, "3", "备注", 0, "含;分号|竖线"},
		{"#2[3] = 123", "2", "", 3, "123"},
		{"#0.总笔数 = 4", "0", "总笔数", 0, "4"},
		{"#-1.总金额 = 142.00", "-1", "总金额", 0, "142.00"},
		{`#2["含.或空格的字段"] = x`, "2", "含.或空格的字段", 0, "x"},
		{`#2['单引号'] = x`, "2", "单引号", 0, "x"},
		{`#2["a\"b"] = x`, "2", `a"b`, 0, "x"},
		{`#2["a""b"] = x`, "2", `a"b`, 0, "x"},
		{`#2.备注 = "  带首尾空格  "`, "2", "备注", 0, "  带首尾空格  "},
		{`#2.备注=""`, "2", "备注", 0, ""},
		{"#2.备注=", "2", "备注", 0, ""},
		{"#2.备注=a=b", "2", "备注", 0, "a=b"},
		{"#2.备注=a|b", "2", "备注", 0, "a|b"},
		{"#2.备注='it''s'", "2", "备注", 0, "it's"},
		{`#2.备注="C:\x\\"`, "2", "备注", 0, `C:\x\`},
		{`#2.备注="a\"b"`, "2", "备注", 0, `a"b`},
	}
	for _, c := range cases {
		a, err := ParseAssignment(c.expr)
		if err != nil {
			t.Errorf("ParseAssignment(%q): %v", c.expr, err)
			continue
		}
		if a.Selector != c.selector || a.Field != c.field || a.Column != c.column || a.Value != c.value {
			t.Errorf("ParseAssignment(%q) = %#v", c.expr, a)
		}
	}
}

func TestParseAssignmentRoundTrip(t *testing.T) {
	for _, expr := range []string{"#3.交易金额=200.00", `#*.状态 = "00"`, "#2[3] = 123", `#2["a.b"] = "x;y"`, "#2.备注="} {
		a, err := ParseAssignment(expr)
		if err != nil {
			t.Fatal(err)
		}
		again, err := ParseAssignment(a.String())
		if err != nil {
			t.Fatalf("re-parse %q: %v", a.String(), err)
		}
		if again.Selector != a.Selector || again.Field != a.Field || again.Column != a.Column || again.Value != a.Value {
			t.Errorf("round trip of %q gave %#v", expr, again)
		}
	}
}

func TestParseAssignmentErrors(t *testing.T) {
	for _, expr := range []string{
		"", "3.金额=1", "3", "#", "#.金额=1", "#x.金额=1", "#*2.金额=1",
		"#0,1.金额=1", "#1,-1.金额=1", "#5-1.金额=1", "#0-2.金额=1", "#1,,2.金额=1", "#1-.金额=1", "#-5.金额=1",
		"#2金额=1", "#2.金额", "#2.=1", "#2.=1", "#2[=1", "#2[x]=1", "#2[] = 1", `#2["a]=1`, `#2["a" x]=1`,
		`#2.金额="abc`, `#2.备注="a" x`, `#2.备注="a"; x`,
	} {
		if _, err := ParseAssignment(expr); err == nil {
			t.Errorf("ParseAssignment(%q) succeeded, want error", expr)
		} else if !strings.Contains(err.Error(), "无效的表达式") {
			t.Errorf("ParseAssignment(%q) error = %q, want it to name the expression", expr, err)
		}
	}
}

func TestParseAssignmentsSemicolons(t *testing.T) {
	got, err := ParseAssignments([]string{`#1.a=1; #2.b="x;y" ;`, `#3.c='x;y'`, "", "  "})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d assignments: %#v", len(got), got)
	}
	want := []Assignment{
		{Selector: "1", Field: "a", Value: "1"},
		{Selector: "2", Field: "b", Value: "x;y"},
		{Selector: "3", Field: "c", Value: "x;y"},
	}
	for i := range want {
		got[i].Expr = ""
		if got[i] != want[i] {
			t.Errorf("assignment %d = %#v, want %#v", i, got[i], want[i])
		}
	}
	if _, err := ParseAssignments([]string{"#1.a=1", "#2.b"}); err == nil {
		t.Fatal("expected the second argument to fail")
	}
}

func TestParseSelector(t *testing.T) {
	sel, err := ParseSelector("#1,3,7-9")
	if err != nil {
		t.Fatal(err)
	}
	if sel.Text != "1,3,7-9" || sel.All || sel.Part != Body ||
		len(sel.Items) != 3 || sel.Items[0] != (RecordRange{1, 1}) || sel.Items[2] != (RecordRange{7, 9}) {
		t.Fatalf("selector = %#v", sel)
	}
	for text, part := range map[string]Part{"*": Body, "0": Header, "-1": Trailer} {
		sel, err := ParseSelector(text)
		if err != nil {
			t.Fatalf("ParseSelector(%q): %v", text, err)
		}
		if sel.Part != part || sel.All != (text == "*") {
			t.Errorf("ParseSelector(%q) = %#v", text, sel)
		}
	}
	for _, bad := range []string{"", "#", "x", "#1,", "#,1", "#1--2", "#1-", "#01a", "#99999999999999999999"} {
		if _, err := ParseSelector(bad); err == nil {
			t.Errorf("ParseSelector(%q) succeeded, want error", bad)
		}
	}
}

func TestParseValue(t *testing.T) {
	cases := map[string]string{
		"":          "",
		"   ":       "",
		"  abc  ":   "abc",
		`"  abc  "`: "  abc  ",
		`"a;b|c=d"`: "a;b|c=d",
		`'a"b'`:     `a"b`,
		`"a\"b\\"`:  `a"b\`,
		"1":         "1",
		"\t1\t":     "1",
		`"含 空格 的"`:  "含 空格 的",
	}
	for in, want := range cases {
		got, err := ParseValue(in)
		if err != nil || got != want {
			t.Errorf("ParseValue(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{`"abc`, "'abc", `"a" b`, `"a" "b"`} {
		if _, err := ParseValue(bad); err == nil {
			t.Errorf("ParseValue(%q) succeeded, want error", bad)
		}
	}
}
