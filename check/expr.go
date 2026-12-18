package check

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParseError is a syntax error in an expectation expression. It maps to exit
// code 2 (usage error), unlike a failed check, which maps to exit code 1.
type ParseError struct {
	Pos int // 1-based character column
	Msg string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("表达式第 %d 列：%s", e.Pos, e.Msg)
}

// Program is one parsed expectation argument: one or more comparisons
// separated by semicolons. An empty program has no checks and passes.
type Program struct {
	Checks []*Check
}

// Check is one comparison: Left Op Right.
type Check struct {
	Left  Node
	Op    string
	Right Node
	Text  string // the source of this comparison
}

// Node is one operand.
type Node interface{ isNode() }

// Literal is a quoted string or a decimal integer literal.
type Literal struct {
	IsNumber bool
	Str      string
	Num      *big.Int
}

func (*Literal) isNode() {}

// Selector selects a section, record(s), or field(s) from the checked file.
type Selector struct {
	Section string // head / body / tail
	Rec     recSpec
	Field   *fieldSpec
}

func (*Selector) isNode() {}

// Call is one built-in function call with a single operand.
type Call struct {
	Name string
	Arg  Node
}

func (*Call) isNode() {}

type recMode int

const (
	recOne recMode = iota
	recLast
	recRange
	recAll
)

type recSpec struct {
	mode     recMode
	n        int
	from, to int
}

type fieldSpec struct {
	byIndex bool
	index   int
	name    string
}

var knownFuncs = map[string]bool{
	"count": true,
	"int":   true,
	"dec":   true,
	"date":  true,
	"time":  true,
	"trim":  true,
}

// Parse parses one expectation expression. Empty input (or only whitespace
// and semicolons) is valid and yields zero checks.
func Parse(src string) (*Program, error) {
	p := &parser{src: src}
	prog := &Program{}
	for {
		p.skipSeparators()
		if p.eof() {
			return prog, nil
		}
		start := p.pos
		left, err := p.parseOperand()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		op, err := p.parseOp()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		right, err := p.parseOperand()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		end := p.pos
		if !p.eof() && p.peek() != ';' {
			return nil, p.errAt(p.pos, "比较结束后应为 ; 或表达式结尾")
		}
		prog.Checks = append(prog.Checks, &Check{
			Left: left, Op: op, Right: right,
			Text: strings.TrimSpace(src[start:end]),
		})
		if p.peek() == ';' {
			p.pos++
		}
	}
}

type parser struct {
	src string
	pos int
}

func (p *parser) eof() bool { return p.pos >= len(p.src) }

func (p *parser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *parser) col() int {
	return utf8.RuneCountInString(p.src[:p.pos]) + 1
}

func (p *parser) errAt(pos int, msg string) error {
	col := utf8.RuneCountInString(p.src[:pos]) + 1
	return &ParseError{Pos: col, Msg: msg}
}

func (p *parser) skipSpace() {
	for !p.eof() {
		switch p.src[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.pos++
		default:
			return
		}
	}
}

func (p *parser) skipSeparators() {
	for !p.eof() {
		switch p.src[p.pos] {
		case ' ', '\t', '\r', '\n', ';':
			p.pos++
		default:
			return
		}
	}
}

func (p *parser) parseOp() (string, error) {
	for _, op := range []string{"==", "!=", "=~", "!~"} {
		if strings.HasPrefix(p.src[p.pos:], op) {
			p.pos += len(op)
			return op, nil
		}
	}
	return "", p.errAt(p.pos, "应为运算符 ==、!=、=~ 或 !~")
}

func (p *parser) parseOperand() (Node, error) {
	p.skipSpace()
	if p.eof() {
		return nil, p.errAt(p.pos, "应为操作数")
	}
	c := p.peek()
	if c == '"' {
		return p.parseString()
	}
	if (c >= '0' && c <= '9') || ((c == '-' || c == '+') && p.pos+1 < len(p.src) && p.src[p.pos+1] >= '0' && p.src[p.pos+1] <= '9') {
		return p.parseNumber()
	}
	if isASCIIIdentStart(c) {
		start := p.pos
		for !p.eof() && isASCIIIdentPart(p.src[p.pos]) {
			p.pos++
		}
		name := p.src[start:p.pos]
		if p.peek() == '(' {
			return p.parseCall(name)
		}
		switch name {
		case "head", "body", "tail":
			return p.parseSelector(name)
		}
		return nil, p.errAt(start, fmt.Sprintf("未知标识符 %q（字符串请用双引号；选择器以 head/body/tail 开头）", name))
	}
	return nil, p.errAt(p.pos, "应为操作数")
}

func isASCIIIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isASCIIIdentPart(c byte) bool {
	return isASCIIIdentStart(c) || (c >= '0' && c <= '9')
}

func (p *parser) parseString() (*Literal, error) {
	start := p.pos
	p.pos++ // opening quote
	for !p.eof() {
		c := p.src[p.pos]
		if c == '\\' {
			p.pos += 2
			if p.pos > len(p.src) {
				break
			}
			continue
		}
		p.pos++
		if c == '"' {
			raw := p.src[start:p.pos]
			s, err := strconv.Unquote(raw)
			if err != nil {
				return nil, p.errAt(start, "字符串字面量无效："+err.Error())
			}
			return &Literal{Str: s}, nil
		}
	}
	return nil, p.errAt(start, "字符串缺少结束双引号")
}

func (p *parser) parseNumber() (*Literal, error) {
	start := p.pos
	if p.peek() == '+' || p.peek() == '-' {
		p.pos++
	}
	dstart := p.pos
	for !p.eof() && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		p.pos++
	}
	if p.pos == dstart {
		return nil, p.errAt(start, "应为整数")
	}
	n, ok := new(big.Int).SetString(p.src[start:p.pos], 10)
	if !ok {
		return nil, p.errAt(start, "整数无效")
	}
	return &Literal{IsNumber: true, Num: n}, nil
}

func (p *parser) parseCall(name string) (Node, error) {
	start := p.pos
	if !knownFuncs[name] {
		return nil, p.errAt(start-len(name), fmt.Sprintf("未知函数 %s()", name))
	}
	p.pos++ // '('
	arg, err := p.parseOperand()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.peek() != ')' {
		return nil, p.errAt(p.pos, fmt.Sprintf("%s() 只接受一个参数，并以 ) 结束", name))
	}
	p.pos++
	return &Call{Name: name, Arg: arg}, nil
}

func (p *parser) parseSelector(section string) (Node, error) {
	sel := &Selector{Section: section}
	if p.peek() == '[' {
		rec, err := p.parseRecordSpec()
		if err != nil {
			return nil, err
		}
		sel.Rec = rec
	} else if section == "body" && p.peek() == '.' {
		return nil, p.errAt(p.pos, "body 后必须有记录选择器，如 body[1]、body[2-4]、body[last] 或 body[*]")
	} else if p.peek() == '.' {
		sel.Rec = recSpec{mode: recOne, n: 1}
	} else {
		sel.Rec = recSpec{mode: recAll}
		return sel, nil
	}
	if p.peek() == '.' {
		f, err := p.parseDotField()
		if err != nil {
			return nil, err
		}
		sel.Field = f
	} else if p.peek() == '[' {
		f, err := p.parseBracketField()
		if err != nil {
			return nil, err
		}
		sel.Field = f
	}
	return sel, nil
}

func (p *parser) parseRecordSpec() (recSpec, error) {
	open := p.pos
	p.pos++ // '['
	p.skipSpace()
	if p.eof() {
		return recSpec{}, p.errAt(open, "记录选择器缺少 ]")
	}
	if p.peek() == '*' {
		p.pos++
		p.skipSpace()
		if p.peek() != ']' {
			return recSpec{}, p.errAt(p.pos, "记录选择器应为 [n]、[a-b]、[last] 或 [*]")
		}
		p.pos++
		return recSpec{mode: recAll}, nil
	}
	if strings.HasPrefix(p.src[p.pos:], "last") && (p.pos+4 >= len(p.src) || !isASCIIIdentPart(p.src[p.pos+4])) {
		p.pos += 4
		p.skipSpace()
		if p.peek() != ']' {
			return recSpec{}, p.errAt(p.pos, "last 后应为 ]")
		}
		p.pos++
		return recSpec{mode: recLast}, nil
	}
	n, err := p.parseUint("记录序号")
	if err != nil {
		return recSpec{}, err
	}
	if n < 1 {
		return recSpec{}, p.errAt(open, "记录序号须从 1 开始")
	}
	p.skipSpace()
	if p.peek() == '-' {
		p.pos++
		p.skipSpace()
		m, err := p.parseUint("记录区间结束序号")
		if err != nil {
			return recSpec{}, err
		}
		if m < n {
			return recSpec{}, p.errAt(open, "记录区间结束序号不能小于起始序号")
		}
		p.skipSpace()
		if p.peek() != ']' {
			return recSpec{}, p.errAt(p.pos, "记录区间缺少 ]")
		}
		p.pos++
		return recSpec{mode: recRange, from: n, to: m}, nil
	}
	if p.peek() != ']' {
		return recSpec{}, p.errAt(p.pos, "记录选择器应为 [n]、[a-b]、[last] 或 [*]")
	}
	p.pos++
	return recSpec{mode: recOne, n: n}, nil
}

func (p *parser) parseUint(what string) (int, error) {
	start := p.pos
	for !p.eof() && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		p.pos++
	}
	if p.pos == start {
		return 0, p.errAt(start, "应为"+what)
	}
	n, err := strconv.Atoi(p.src[start:p.pos])
	if err != nil {
		return 0, p.errAt(start, what+"过大")
	}
	return n, nil
}

func (p *parser) parseDotField() (*fieldSpec, error) {
	dot := p.pos
	p.pos++ // '.'
	if p.eof() {
		return nil, p.errAt(dot, "点号后应为字段序号或字段名")
	}
	start := p.pos
	if p.peek() >= '0' && p.peek() <= '9' {
		n, err := p.parseUint("字段序号")
		if err != nil {
			return nil, err
		}
		if n < 1 {
			return nil, p.errAt(start, "字段序号须从 1 开始")
		}
		if !p.eof() && isFieldNameRuneByte(p.peek()) {
			return nil, p.errAt(start, "数字字段序号后不能紧跟字段名字符；字段名请用 [\"名称\"] 或换行")
		}
		return &fieldSpec{byIndex: true, index: n}, nil
	}
	for !p.eof() && isDotFieldRune(p.src[p.pos:]) {
		_, size := utf8.DecodeRuneInString(p.src[p.pos:])
		p.pos += size
	}
	if p.pos == start {
		return nil, p.errAt(start, "点号后应为字段序号或字段名")
	}
	return &fieldSpec{name: p.src[start:p.pos]}, nil
}

func isFieldNameRuneByte(c byte) bool {
	return c != 0 && (isASCIIIdentPart(c) || c >= 0x80)
}

func isDotFieldRune(rest string) bool {
	r, _ := utf8.DecodeRuneInString(rest)
	if r == utf8.RuneError {
		return false
	}
	switch r {
	case ' ', '\t', '\r', '\n', '.', '[', ']', '(', ')', '=', '!', '~', ';', ',', '<', '>', '"', '\'', '+', '-', '*', '/':
		return false
	}
	return true
}

func (p *parser) parseBracketField() (*fieldSpec, error) {
	open := p.pos
	p.pos++ // '['
	p.skipSpace()
	if p.peek() != '"' {
		return nil, p.errAt(p.pos, "字段选择器应为 [\"字段名\"]")
	}
	lit, err := p.parseString()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.peek() != ']' {
		return nil, p.errAt(open, "字段选择器缺少 ]")
	}
	p.pos++
	if lit.Str == "" {
		return nil, p.errAt(open, "字段名不能为空")
	}
	return &fieldSpec{name: lit.Str}, nil
}
