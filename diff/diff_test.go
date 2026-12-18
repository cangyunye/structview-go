package diff

import (
	"testing"

	"github.com/cangyunye/structview-go/model"
)

func fld(name, raw string) model.Field {
	return model.Field{Name: name, Raw: raw, Value: raw, Type: "str"}
}

func rec(index int, raws ...string) model.Record {
	r := model.Record{Index: index}
	for i, raw := range raws {
		r.Fields = append(r.Fields, fld(string(rune('A'+i)), raw))
	}
	return r
}

func input(records ...model.Record) Input {
	res := &model.ParseResult{Records: records}
	return Input{Filename: "f", Format: "delimited", Encoding: "utf-8", LineEnding: "unix", Res: res}
}

func TestComparePositionalNoSorting(t *testing.T) {
	left := input(rec(1, "a", "1"), rec(2, "b", "2"), rec(3, "c", "3"))
	right := input(rec(1, "b", "2"), rec(2, "a", "1"), rec(3, "c", "3"))
	res := Compare(left, right)
	if !res.HasDifferences() {
		t.Fatal("swapped records must differ: comparison must stay positional")
	}
	// Sort-like matching would find only two records different in positions.
	for i := 0; i < 2; i++ {
		if res.Body.All[i].Kind != Changed || len(res.Body.All[i].Fields) != 2 {
			t.Fatalf("record %d = %#v, want changed with 2 fields", i+1, res.Body.All[i])
		}
	}
	if res.Body.All[2].Kind != Same {
		t.Fatalf("record 3 = %v, want same", res.Body.All[2].Kind)
	}
}

func TestCompareRawNotDisplayValue(t *testing.T) {
	res := &model.ParseResult{Records: []model.Record{
		{Index: 1, Fields: []model.Field{{Name: "金额", Type: "dec", Raw: "10050", Value: "100.50"}}},
	}}
	res2 := &model.ParseResult{Records: []model.Record{
		{Index: 1, Fields: []model.Field{{Name: "金额", Type: "dec", Raw: "1005", Value: "10.05"}}},
	}}
	out := Compare(Input{Res: res}, Input{Res: res2})
	fd := out.Body.All[0].Fields[0]
	if fd.Left.Raw != "10050" || fd.Right.Raw != "1005" {
		t.Fatalf("diff not on raw: %#v", fd)
	}

	// Same display value but different raw text must still be a difference.
	la := &model.ParseResult{Records: []model.Record{{Index: 1, Fields: []model.Field{{Name: "整数", Type: "int", Raw: "001", Value: "1"}}}}}
	ra := &model.ParseResult{Records: []model.Record{{Index: 1, Fields: []model.Field{{Name: "整数", Type: "int", Raw: "01", Value: "1"}}}}}
	out = Compare(Input{Res: la}, Input{Res: ra})
	if !out.HasDifferences() || out.Body.All[0].Fields[0].Left.Raw != "001" || out.Body.All[0].Fields[0].Right.Raw != "01" {
		t.Fatalf("raw-only difference lost: %#v", out.Body.All)
	}
}

func TestCompareSectionsAndCounts(t *testing.T) {
	leftRes := &model.ParseResult{
		Header:  &model.Section{Title: "文件头 · H", Fields: []model.Field{fld("标识", "H"), fld("机构", "001")}},
		Records: []model.Record{rec(1, "M1", "a"), rec(2, "M2", "b")},
		Trailer: &model.Section{Title: "文件尾 · T", Fields: []model.Field{fld("标识", "T"), fld("笔数", "2")}},
	}
	rightRes := &model.ParseResult{
		Header:  &model.Section{Title: "文件头 · H", Fields: []model.Field{fld("标识", "H"), fld("机构", "002")}},
		Records: []model.Record{rec(1, "M1", "a"), rec(2, "M2", "c"), rec(3, "M3", "d")},
		Trailer: nil,
	}
	res := Compare(
		Input{Filename: "l", Res: leftRes},
		Input{Filename: "r", Res: rightRes},
	)
	s := res.Summary()
	if s.File != 0 || s.Header != 1 || s.Body != 2 || s.Tail != 1 || s.Total != 4 {
		t.Fatalf("summary = %+v, want file 0 header 1 body 2 tail 1 total 4", s)
	}
	if res.Header.All[0].Fields[0].Index != 2 || res.Header.All[0].Fields[0].Kind != Changed {
		t.Fatalf("header diff = %#v", res.Header.All[0].Fields)
	}
	if res.Body.All[1].Fields[0].Index != 2 {
		t.Fatalf("body #2 diff = %#v", res.Body.All[1].Fields)
	}
	if res.Body.All[2].Kind != RightOnly {
		t.Fatalf("body #3 = %v, want right_only", res.Body.All[2].Kind)
	}
	if !res.Tail.PresentLeft || res.Tail.PresentRight || res.Tail.All[0].Kind != LeftOnly {
		t.Fatalf("tail = %#v", res.Tail)
	}
}

func TestCompareFieldCountAndFileMeta(t *testing.T) {
	l := input(rec(1, "a", "b"))
	l.Encoding = "gbk"
	l.LineEnding = "dos"
	r := input(rec(1, "a"))
	r.Encoding = "utf-8"
	r.LineEnding = "unix"
	res := Compare(l, r)
	if len(res.File) != 2 {
		t.Fatalf("file diffs = %#v", res.File)
	}
	if res.File[0].Field != "encoding" || res.File[1].Field != "line_ending" {
		t.Fatalf("file diff order = %#v", res.File)
	}
	fd := res.Body.All[0].Fields
	if len(fd) != 1 || fd[0].Index != 2 || fd[0].Kind != LeftOnly {
		t.Fatalf("field count diff = %#v", fd)
	}
	if got := res.Summary().Total; got != 3 {
		t.Fatalf("total = %d, want 3", got)
	}
}
