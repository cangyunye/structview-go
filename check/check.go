// Package check evaluates expected-value expressions against one parsed
// protocol file. Comparisons are always on raw field text; explicit helper
// functions provide semantic conversion. Strict mode only adds declared-type
// validation for fields the expression references.
package check

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
)

// Input is the parsed document to check plus the strict-mode switch.
type Input struct {
	Filename   string
	SpecName   string
	Format     string
	Encoding   string
	LineEnding string
	Delimiter  string
	Res        *model.ParseResult
	Spec       *spec.Spec
	Strict     bool
}

// Result is the outcome of all checks in one expectation argument.
type Result struct {
	Checks []CheckResult
	Passed int
	Failed int
}

// CheckResult is the outcome of one comparison. Actual and Expected are
// display-only strings; they never participate in comparisons.
type CheckResult struct {
	Text        string
	OK          bool
	Actual      string
	Expected    string
	Reason      string
	TypeError   bool
	HasActual   bool
	HasExpected bool
}

// Run parses and evaluates one expectation expression. A syntax error is
// returned as *ParseError (usage error, exit 2); failed checks are reported
// in the Result (exit 1).
func Run(in Input, expression string) (*Result, error) {
	prog, err := Parse(expression)
	if err != nil {
		return nil, err
	}
	ev := &evaluator{in: in}
	res := &Result{Checks: make([]CheckResult, 0, len(prog.Checks))}
	for _, c := range prog.Checks {
		cr := ev.runCheck(c)
		if cr.OK {
			res.Passed++
		} else {
			res.Failed++
		}
		res.Checks = append(res.Checks, cr)
	}
	return res, nil
}

type valueKind int

const (
	kindString valueKind = iota
	kindNumber
	kindFields
	kindRecord
	kindRecords
)

func (k valueKind) label() string {
	switch k {
	case kindString:
		return "字符串"
	case kindNumber:
		return "数字"
	case kindFields:
		return "字段序列"
	case kindRecord:
		return "记录"
	case kindRecords:
		return "记录序列"
	}
	return "未知"
}

type fieldVal struct {
	section string
	record  int // 1-based record index within section
	index   int // 0-based field index
	name    string
	alias   string
	typ     string
	raw     string
	missing bool
	err     string
	def     *model.FieldDef
}

type recordVal struct {
	section string
	index   int // 1-based
	fields  []fieldVal
}

type value struct {
	kind    valueKind
	str     string
	num     *big.Int
	fields  []fieldVal
	records []recordVal
	// field and def are set when a scalar string originates from a protocol
	// field (directly, or through trim()/dec()/date()/time()).
	field *fieldVal
	def   *model.FieldDef
}

type evalError struct {
	reason      string
	actual      string
	expected    string
	hasActual   bool
	hasExpected bool
	typeError   bool
}

func (e *evalError) Error() string { return e.reason }

type evaluator struct {
	in Input
}

func (ev *evaluator) runCheck(c *Check) CheckResult {
	cr := CheckResult{Text: c.Text}
	left, lerr := ev.evalNode(c.Left)
	if lerr != nil {
		return failWith(cr, lerr)
	}
	right, rerr := ev.evalNode(c.Right)
	if rerr != nil {
		return failWith(cr, rerr)
	}
	switch c.Op {
	case "==", "!=":
		equal, actual, expected, reason, cerr := ev.compare(left, right)
		if cerr != nil {
			return failWith(cr, cerr)
		}
		ok := equal
		if c.Op == "!=" {
			ok = !equal
		}
		cr.OK = ok
		cr.Actual, cr.Expected = actual, expected
		cr.HasActual, cr.HasExpected = actual != "", expected != ""
		if !ok {
			cr.Reason = reason
			if cr.Reason == "" {
				cr.Reason = "值不匹配"
			}
			if c.Op == "!=" && equal {
				cr.Reason = "两侧相等"
			}
		}
		return cr
	case "=~", "!~":
		if e := ev.validate(left); e != nil {
			return failWith(cr, e)
		}
		if e := ev.validate(right); e != nil {
			return failWith(cr, e)
		}
		if left.kind != kindString || right.kind != kindString {
			return failWith(cr, &evalError{
				reason:      "正则匹配只支持单个字符串操作数",
				actual:      valueSummary(left),
				expected:    valueSummary(right),
				hasActual:   true,
				hasExpected: true,
			})
		}
		re, err := regexp.Compile(right.str)
		if err != nil {
			return failWith(cr, &evalError{
				reason:      "正则表达式无效：" + err.Error(),
				actual:      displayValue(left),
				expected:    right.str,
				hasActual:   true,
				hasExpected: true,
			})
		}
		matched := re.MatchString(left.str)
		ok := matched
		if c.Op == "!~" {
			ok = !matched
		}
		cr.OK = ok
		cr.Actual = displayValue(left)
		cr.Expected = right.str
		cr.HasActual = true
		cr.HasExpected = true
		if !ok {
			cr.Reason = "不匹配正则表达式"
			if c.Op == "!~" {
				cr.Reason = "匹配了不应匹配的正则表达式"
			}
		}
		return cr
	}
	return failWith(cr, &evalError{reason: "未知运算符 " + c.Op})
}

func failWith(cr CheckResult, e *evalError) CheckResult {
	cr.OK = false
	cr.Reason = e.reason
	cr.Actual = e.actual
	cr.Expected = e.expected
	cr.HasActual = e.hasActual
	cr.HasExpected = e.hasExpected
	cr.TypeError = e.typeError
	return cr
}

func (ev *evaluator) evalNode(n Node) (value, *evalError) {
	switch x := n.(type) {
	case *Literal:
		if x.IsNumber {
			return value{kind: kindNumber, num: new(big.Int).Set(x.Num)}, nil
		}
		return value{kind: kindString, str: x.Str}, nil
	case *Selector:
		return ev.evalSelector(x)
	case *Call:
		return ev.evalCall(x)
	}
	return value{}, &evalError{reason: "未知表达式节点"}
}

func (ev *evaluator) sectionLabel(section string) string {
	switch section {
	case "head":
		return "文件头"
	case "body":
		return "体"
	case "tail":
		return "文件尾"
	}
	return section
}

func (ev *evaluator) defFor(section string, index int) *model.FieldDef {
	if ev.in.Spec == nil {
		return nil
	}
	var defs []model.FieldDef
	switch section {
	case "head":
		defs = ev.in.Spec.HeaderFields
	case "tail":
		defs = ev.in.Spec.TailFields
	default:
		defs = ev.in.Spec.Fields
	}
	if index < 0 || index >= len(defs) {
		return nil
	}
	return &defs[index]
}

func (ev *evaluator) makeFieldVal(section string, recordIndex, index int, f model.Field) fieldVal {
	typ := field.NormalizeType(f.Type)
	return fieldVal{
		section: section,
		record:  recordIndex,
		index:   index,
		name:    f.Name,
		alias:   f.Alias,
		typ:     typ,
		raw:     f.Raw,
		missing: f.Missing,
		err:     f.Error,
		def:     ev.defFor(section, index),
	}
}

func (ev *evaluator) makeRecordVal(section string, index int, fields []model.Field) recordVal {
	rv := recordVal{section: section, index: index, fields: make([]fieldVal, 0, len(fields))}
	for j, f := range fields {
		rv.fields = append(rv.fields, ev.makeFieldVal(section, index, j, f))
	}
	return rv
}

func (ev *evaluator) sectionRecords(section string) []recordVal {
	res := ev.in.Res
	if res == nil {
		return nil
	}
	switch section {
	case "head":
		if res.Header == nil {
			return nil
		}
		return []recordVal{ev.makeRecordVal("head", 1, res.Header.Fields)}
	case "tail":
		if res.Trailer == nil {
			return nil
		}
		return []recordVal{ev.makeRecordVal("tail", 1, res.Trailer.Fields)}
	case "body":
		out := make([]recordVal, 0, len(res.Records))
		for i := range res.Records {
			idx := res.Records[i].Index
			if idx <= 0 {
				idx = i + 1
			}
			out = append(out, ev.makeRecordVal("body", idx, res.Records[i].Fields))
		}
		return out
	}
	return nil
}

func (ev *evaluator) evalSelector(sel *Selector) (value, *evalError) {
	all := ev.sectionRecords(sel.Section)
	label := ev.sectionLabel(sel.Section)
	pick := func(recs []recordVal) (value, *evalError) {
		if sel.Field == nil {
			if len(recs) == 1 && (sel.Rec.mode == recOne || sel.Rec.mode == recLast) {
				return value{kind: kindRecord, records: recs}, nil
			}
			return value{kind: kindRecords, records: recs}, nil
		}
		if sel.Rec.mode == recOne || sel.Rec.mode == recLast {
			if len(recs) != 1 {
				return value{}, &evalError{reason: "内部错误：单记录选择器未得到一条记录"}
			}
			fv, err := ev.recordField(recs[0], sel.Field)
			if err != nil {
				return value{}, err
			}
			return value{kind: kindString, str: fv.raw, field: &fv, def: fv.def}, nil
		}
		out := make([]fieldVal, 0, len(recs))
		for _, rec := range recs {
			fv, err := ev.recordField(rec, sel.Field)
			if err != nil {
				return value{}, err
			}
			out = append(out, fv)
		}
		return value{kind: kindFields, fields: out}, nil
	}

	switch sel.Rec.mode {
	case recOne:
		n := sel.Rec.n
		if n < 1 || n > len(all) {
			return value{}, &evalError{reason: fmt.Sprintf("%s第 %d 条记录不存在（共 %d 条）", label, n, len(all))}
		}
		return pick([]recordVal{all[n-1]})
	case recLast:
		if len(all) == 0 {
			return value{}, &evalError{reason: label + "没有任何记录"}
		}
		return pick([]recordVal{all[len(all)-1]})
	case recRange:
		f, t := sel.Rec.from, sel.Rec.to
		if f < 1 || t > len(all) {
			return value{}, &evalError{reason: fmt.Sprintf("%s记录区间 [%d-%d] 超出范围（共 %d 条）", label, f, t, len(all))}
		}
		return pick(all[f-1 : t])
	case recAll:
		return pick(all)
	}
	return value{}, &evalError{reason: "未知记录选择器"}
}

func (ev *evaluator) recordField(rec recordVal, fs *fieldSpec) (fieldVal, *evalError) {
	if fs.byIndex {
		if fs.index < 1 || fs.index > len(rec.fields) {
			return fieldVal{}, &evalError{reason: fmt.Sprintf("%s第 %d 条记录没有第 %d 个字段（共 %d 个字段）", ev.sectionLabel(rec.section), rec.index, fs.index, len(rec.fields))}
		}
		return rec.fields[fs.index-1], nil
	}
	hit := -1
	for i := range rec.fields {
		if rec.fields[i].name != fs.name {
			continue
		}
		if hit >= 0 {
			return fieldVal{}, &evalError{reason: fmt.Sprintf("字段名 %q 重复，请改用字段序号", fs.name)}
		}
		hit = i
	}
	if hit < 0 {
		return fieldVal{}, &evalError{reason: fmt.Sprintf("%s第 %d 条记录没有字段 %q（alias 不作为选择器）", ev.sectionLabel(rec.section), rec.index, fs.name)}
	}
	return rec.fields[hit], nil
}

func (ev *evaluator) evalCall(c *Call) (value, *evalError) {
	arg, err := ev.evalNode(c.Arg)
	if err != nil {
		return value{}, err
	}
	if c.Name == "count" {
		switch arg.kind {
		case kindRecord:
			return value{kind: kindNumber, num: big.NewInt(int64(len(arg.records[0].fields)))}, nil
		case kindRecords:
			return value{kind: kindNumber, num: big.NewInt(int64(len(arg.records)))}, nil
		case kindFields:
			return value{kind: kindNumber, num: big.NewInt(int64(len(arg.fields)))}, nil
		}
		return value{}, &evalError{
			reason:    "count() 需要记录、记录序列或字段序列",
			actual:    valueSummary(arg),
			hasActual: true,
		}
	}
	if e := ev.validate(arg); e != nil {
		return value{}, e
	}
	if arg.kind != kindString {
		return value{}, &evalError{
			reason:    fmt.Sprintf("%s() 需要字符串字段或字符串", c.Name),
			actual:    valueSummary(arg),
			hasActual: true,
		}
	}
	switch c.Name {
	case "trim":
		arg.str = strings.TrimSpace(arg.str)
		return arg, nil
	case "int":
		s := strings.TrimSpace(arg.str)
		n, ok := new(big.Int).SetString(s, 10)
		if !ok {
			return value{}, functionError(c.Name, arg, "无法解析为十进制整数")
		}
		return value{kind: kindNumber, num: n}, nil
	case "dec", "date", "time":
		if arg.def == nil || arg.field == nil {
			return value{}, functionError(c.Name, arg, "需要直接引用协议字段以取得声明")
		}
		typ := field.NormalizeType(arg.def.Type)
		if typ != c.Name {
			return value{}, functionError(c.Name, arg, fmt.Sprintf("字段声明为 %s，只能对 %s 字段使用", typ, c.Name))
		}
		formatted, ferr := field.FormatValue(*arg.def, arg.str)
		if ferr != "" {
			return value{}, functionError(c.Name, arg, ferr)
		}
		arg.str = formatted
		return arg, nil
	}
	return value{}, &evalError{reason: "未知函数 " + c.Name}
}

func functionError(fn string, arg value, why string) *evalError {
	return &evalError{
		reason:    fmt.Sprintf("%s() 解析失败：%s", fn, why),
		actual:    displayValue(arg),
		hasActual: true,
	}
}

func (ev *evaluator) validate(v value) *evalError {
	if !ev.in.Strict {
		return nil
	}
	switch v.kind {
	case kindString:
		if v.field != nil {
			return ev.validateField(*v.field)
		}
	case kindFields:
		for i := range v.fields {
			if e := ev.validateField(v.fields[i]); e != nil {
				return e
			}
		}
	case kindRecord, kindRecords:
		for i := range v.records {
			for j := range v.records[i].fields {
				if e := ev.validateField(v.records[i].fields[j]); e != nil {
					return e
				}
			}
		}
	}
	return nil
}

func (ev *evaluator) validateField(f fieldVal) *evalError {
	if !ev.in.Strict || f.missing {
		return nil
	}
	rawDisplay := rawDisplayString(f.raw)
	typ := f.typ
	if typ == "" {
		typ = "str"
	}
	if typ == "enum" && f.def != nil && len(f.def.Map) > 0 {
		key := strings.TrimSpace(f.raw)
		if _, ok := f.def.Map[key]; !ok {
			return &evalError{
				reason:    fmt.Sprintf("类型校验失败：字段声明为 enum，原始值 %s 不在枚举集合中", rawDisplay),
				actual:    rawDisplay,
				hasActual: true,
				typeError: true,
			}
		}
	}
	if f.err != "" && typ != "str" {
		return &evalError{
			reason:    fmt.Sprintf("类型校验失败：字段声明为 %s，原始值 %s %s", typ, rawDisplay, f.err),
			actual:    rawDisplay,
			hasActual: true,
			typeError: true,
		}
	}
	return nil
}

// compare returns equality, display strings for the first difference, a
// reason and a fatal evaluation error (type mismatch, strict type failure).
func (ev *evaluator) compare(left, right value) (bool, string, string, string, *evalError) {
	if e := ev.validate(left); e != nil {
		return false, "", "", "", e
	}
	if e := ev.validate(right); e != nil {
		return false, "", "", "", e
	}
	if left.kind != right.kind {
		return false, valueSummary(left), valueSummary(right), "", &evalError{
			reason:      fmt.Sprintf("无法比较：左侧是%s，右侧是%s", left.kind.label(), right.kind.label()),
			actual:      valueSummary(left),
			expected:    valueSummary(right),
			hasActual:   true,
			hasExpected: true,
		}
	}
	switch left.kind {
	case kindString:
		return left.str == right.str, displayValue(left), displayValue(right), "", nil
	case kindNumber:
		cmp := left.num.Cmp(right.num)
		return cmp == 0, left.num.String(), right.num.String(), "", nil
	case kindFields:
		return compareFieldLists(left.fields, right.fields)
	case kindRecord:
		if len(left.records) != 1 || len(right.records) != 1 {
			return false, "", "", "", &evalError{reason: "内部错误：单记录值数量异常"}
		}
		eq, a, e, reason := compareRecordVals(left.records[0], right.records[0])
		return eq, a, e, reason, nil
	case kindRecords:
		if len(left.records) != len(right.records) {
			return false,
				fmt.Sprintf("%d 条记录", len(left.records)),
				fmt.Sprintf("%d 条记录", len(right.records)),
				fmt.Sprintf("记录数不同（左 %d，右 %d）", len(left.records), len(right.records)), nil
		}
		bad := 0
		first := -1
		var fa, fe, freason string
		for i := range left.records {
			eq, a, e, reason := compareRecordVals(left.records[i], right.records[i])
			if eq {
				continue
			}
			if first < 0 {
				first = i
				fa, fe, freason = a, e, reason
			}
			bad++
		}
		if bad == 0 {
			return true, fmt.Sprintf("%d 条记录一致", len(left.records)), "", "", nil
		}
		prefix := fmt.Sprintf("第 %d 条记录：", first+1)
		if bad > 1 {
			prefix += fmt.Sprintf("（共 %d 条，%d 条不同）", len(left.records), bad)
		}
		return false, fa, fe, prefix + freason, nil
	}
	return false, "", "", "", &evalError{reason: "内部错误：未知值类型"}
}

func compareFieldLists(left, right []fieldVal) (bool, string, string, string, *evalError) {
	if len(left) != len(right) {
		return false,
			fmt.Sprintf("%d 个字段", len(left)),
			fmt.Sprintf("%d 个字段", len(right)),
			fmt.Sprintf("字段数量不同（左 %d，右 %d）", len(left), len(right)), nil
	}
	bad, first := 0, -1
	for i := range left {
		if left[i].raw != right[i].raw || left[i].missing != right[i].missing {
			if first < 0 {
				first = i
			}
			bad++
		}
	}
	if bad == 0 {
		return true, fmt.Sprintf("%d 个字段一致", len(left)), "", "", nil
	}
	reason := ""
	if bad > 1 {
		reason = fmt.Sprintf("第 %d 项字段不同（共 %d 项，%d 项不同）", first+1, len(left), bad)
	}
	return false, fieldActual(left[first]), fieldActual(right[first]), reason, nil
}

func compareRecordVals(left, right recordVal) (bool, string, string, string) {
	if len(left.fields) != len(right.fields) {
		return false,
			fmt.Sprintf("%d 个字段", len(left.fields)),
			fmt.Sprintf("%d 个字段", len(right.fields)),
			fmt.Sprintf("字段数不同（左 %d，右 %d）", len(left.fields), len(right.fields))
	}
	bad, first := 0, -1
	for i := range left.fields {
		if left.fields[i].raw != right.fields[i].raw || left.fields[i].missing != right.fields[i].missing {
			if first < 0 {
				first = i
			}
			bad++
		}
	}
	if bad == 0 {
		return true, "", "", ""
	}
	f := left.fields[first]
	reason := fmt.Sprintf("第 %d 个字段「%s」不同", first+1, f.name)
	if bad > 1 {
		reason += fmt.Sprintf("（共 %d 个字段，%d 个不同）", len(left.fields), bad)
	}
	return false, fieldActual(left.fields[first]), fieldActual(right.fields[first]), reason
}

func displayValue(v value) string {
	switch v.kind {
	case kindString:
		if v.field != nil {
			s := field.Visible(v.str)
			if s == "" {
				return "（空）"
			}
			return clip(s)
		}
		return strconv.Quote(v.str)
	case kindNumber:
		if v.num == nil {
			return "0"
		}
		return v.num.String()
	case kindFields:
		parts := make([]string, 0, len(v.fields))
		for _, f := range v.fields {
			parts = append(parts, fieldActual(f))
		}
		return clip("[" + strings.Join(parts, " | ") + "]")
	case kindRecord:
		if len(v.records) == 1 {
			return fmt.Sprintf("记录（%d 个字段）", len(v.records[0].fields))
		}
		return "记录"
	case kindRecords:
		return fmt.Sprintf("%d 条记录", len(v.records))
	}
	return ""
}

func valueSummary(v value) string {
	if v.kind == kindString || v.kind == kindNumber {
		return displayValue(v)
	}
	return v.kind.label()
}

func fieldActual(f fieldVal) string {
	if f.missing {
		return "— 未提供"
	}
	s := field.Visible(f.raw)
	if s == "" {
		return "（空）"
	}
	return clip(s)
}

func rawDisplayString(raw string) string {
	s := field.Visible(raw)
	if s == "" {
		return "（空）"
	}
	return clip(s)
}

func clip(s string) string {
	const maxRunes = 160
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
