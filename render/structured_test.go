package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/cangyunye/structview-go/model"
)

func structuredSample() *model.ParseResult {
	offset, length, scale := 0, 8, 2
	return &model.ParseResult{
		Fmt: "fixed", Encoding: "gbk", LineEnding: "dos", SpecName: "产品表",
		Header: &model.Section{Title: "文件头 · 清算头", Fields: []model.Field{
			{Name: "总笔数", Type: "int", Raw: "2", Value: "2"},
		}},
		Trailer: &model.Section{Title: "文件尾", Fields: []model.Field{
			{Name: "校验码", Type: "hex", Raw: "A1B2", Value: "A1B2"},
		}},
		Records: []model.Record{{
			Index: 1, LineNo: 2,
			Fields: []model.Field{
				{Name: "CODE", Alias: "产品代码", Type: "str", Raw: "P1      ", Value: "P1", Offset: &offset, Length: &length},
				{Name: "AMT", Type: "dec", Raw: "12345", Value: "123.45", Scale: &scale},
				{Name: "NOTE", Type: "str", Missing: true},
			},
		}},
		Warnings: []string{"行长与协议不一致"},
		Notes:    []string{"使用 spec 声明编码 gbk"},
	}
}

func TestJSONView(t *testing.T) {
	var buf bytes.Buffer
	opts := Options{Filename: "p.txt", View: "json", ExtraLines: []string{"spec 来源: spec match: p.yaml"}}
	if err := Show(&buf, structuredSample(), opts); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "记录 1/1") || strings.Contains(out, "── ") || strings.Contains(out, "\x1b[") {
		t.Fatalf("the json view carries human output:\n%s", out)
	}

	var doc structuredDoc
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if doc.File != "p.txt" || doc.Spec != "产品表" || doc.Format != "fixed" || doc.Encoding != "gbk" || doc.LineEnding != "dos" {
		t.Errorf("header fields = %+v", doc)
	}
	if doc.Header == nil || doc.Header.Name != "清算头" || len(doc.Header.Fields) != 1 || doc.Header.Fields[0].Value != "2" {
		t.Errorf("header = %+v", doc.Header)
	}
	if doc.Trailer == nil || doc.Trailer.Name != "" || len(doc.Trailer.Fields) != 1 {
		t.Errorf("trailer = %+v", doc.Trailer)
	}
	if len(doc.Records) != 1 {
		t.Fatalf("records = %+v", doc.Records)
	}
	fields := doc.Records[0].Fields
	if fields[0].Name != "CODE" || fields[0].Alias != "产品代码" || fields[0].Raw != "P1      " || fields[0].Value != "P1" {
		t.Errorf("field 0 = %+v", fields[0])
	}
	if fields[0].Offset == nil || *fields[0].Offset != 0 || fields[0].Length == nil || *fields[0].Length != 8 {
		t.Errorf("field 0 offsets = %+v", fields[0])
	}
	if fields[1].Value != "123.45" || fields[1].Scale == nil || *fields[1].Scale != 2 {
		t.Errorf("field 1 = %+v", fields[1])
	}
	if !fields[2].Missing {
		t.Errorf("field 2 = %+v", fields[2])
	}
	if len(doc.Warnings) != 1 || len(doc.Notes) != 2 {
		t.Errorf("warnings = %v, notes = %v", doc.Warnings, doc.Notes)
	}
}

func TestYAMLView(t *testing.T) {
	var buf bytes.Buffer
	if err := Show(&buf, structuredSample(), Options{Filename: "p.txt", View: "yaml"}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "记录 1/1") || strings.Contains(out, "── ") {
		t.Fatalf("the yaml view carries human output:\n%s", out)
	}
	var doc structuredDoc
	if err := yaml.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("not YAML: %v\n%s", err, out)
	}
	if doc.File != "p.txt" || doc.Spec != "产品表" || len(doc.Records) != 1 {
		t.Fatalf("doc = %+v", doc)
	}
	if got := doc.Records[0].Fields[1].Value; got != "123.45" {
		t.Errorf("record value = %q", got)
	}
	if doc.Header == nil || doc.Header.Name != "清算头" {
		t.Errorf("header = %+v", doc.Header)
	}
	// Two-space indentation, like the json view.
	if !strings.Contains(out, "\nspec: 产品表\n") || !strings.Contains(out, "\nheader:\n  name: 清算头\n") {
		t.Errorf("unexpected indentation:\n%s", out)
	}
}

func TestStructuredViewsKeepEmptyRecordsAnArray(t *testing.T) {
	for _, view := range []string{"json", "yaml"} {
		var buf bytes.Buffer
		if err := Show(&buf, &model.ParseResult{Fmt: "delimited", Encoding: "utf-8"}, Options{Filename: "empty.csv", View: view}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), "records: []") && !strings.Contains(buf.String(), `"records": []`) {
			t.Errorf("%s view: %s", view, buf.String())
		}
	}
}
