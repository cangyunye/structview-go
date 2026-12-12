package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/model"
)

// ValidFormats are the spec formats supported by this Go build.
var ValidFormats = []string{"fixed", "delimited"}

// SpecError marks a malformed spec or project config.
type SpecError struct{ Msg string }

func (e *SpecError) Error() string { return e.Msg }

func specErrorf(format string, args ...any) error {
	return &SpecError{Msg: fmt.Sprintf(format, args...)}
}

// Spec mirrors the Python dataclass plus sidecar fields.
type Spec struct {
	Path         string
	Name         string
	Format       string
	Encoding     string
	Delimiter    string
	Quote        *string
	Escape       *string
	RecordLen    int
	AllowShort   bool
	Match        []string
	Fields       []model.FieldDef
	HeaderFields []model.FieldDef
	TailFields   []model.FieldDef
	HeaderName   string
	TailName     string
	KeyField     any
	Layouts      any
	Warnings     []string
}

// LoadSpec reads and validates one YAML spec.
func LoadSpec(path string) (*Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, specErrorf("spec 文件不存在: %s", path)
		}
		return nil, specErrorf("%s: %v", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, specErrorf("%s: YAML 解析失败: %v", path, err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, specErrorf("%s: 顶层必须是键值映射", path)
	}
	root := doc.Content[0]
	m := nodeMap(root)

	s := &Spec{Path: path, Encoding: "auto"}
	q := `"`
	s.Quote = &q

	if n := m["name"]; n != nil && truthy(n) {
		s.Name = pyString(n)
	} else {
		s.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}

	fmtNode := m["format"]
	if fmtNode == nil || !truthy(fmtNode) {
		return nil, specErrorf("%s: format 必须是 fixed/delimited 之一，当前为 %v", path, nodePreview(fmtNode))
	}
	s.Format = pyString(fmtNode)
	if s.Format == "json" {
		return nil, specErrorf("%s: Go 精简版未启用 JSON 解析（format: json）", path)
	}
	if s.Format != "fixed" && s.Format != "delimited" {
		return nil, specErrorf("%s: format 必须是 fixed/delimited 之一，当前为 %q", path, s.Format)
	}

	if n := m["encoding"]; n != nil && truthy(n) {
		s.Encoding = pyString(n)
	}

	if n := m["match"]; n != nil && truthy(n) {
		switch n.Kind {
		case yaml.ScalarNode:
			s.Match = []string{pyString(n)}
		case yaml.SequenceNode:
			for _, item := range n.Content {
				s.Match = append(s.Match, pyString(item))
			}
		}
	}

	if n := m["record_len"]; n != nil && !isNull(n) {
		v, ok := nodeInt(n)
		if !ok || v <= 0 {
			return nil, specErrorf("%s: record_len 必须是正整数（字节）", path)
		}
		s.RecordLen = v
	}

	if n := m["allow_short"]; n != nil && !isNull(n) {
		var b bool
		if n.Kind != yaml.ScalarNode || n.Decode(&b) != nil {
			return nil, specErrorf("%s: allow_short 必须是 true/false", path)
		}
		s.AllowShort = b
	}

	if n := m["delimiter"]; n != nil && !isNull(n) {
		s.Delimiter = pyString(n)
	}

	if n, ok := m["quote"]; ok {
		if !truthy(n) {
			s.Quote = nil
		} else {
			v := pyString(n)
			s.Quote = &v
		}
	}
	if n, ok := m["escape"]; ok {
		if !truthy(n) {
			s.Escape = nil
		} else {
			v := pyString(n)
			s.Escape = &v
		}
	}

	fieldsNode := m["fields"]
	if fieldsNode != nil && truthy(fieldsNode) {
		fields, err := parseFieldList(fieldsNode, s.Format, path, "fields", &s.Warnings)
		if err != nil {
			return nil, err
		}
		s.Fields = fields
	}
	if s.Format != "json" && len(s.Fields) == 0 {
		return nil, specErrorf("%s: fields 不能为空", path)
	}

	s.HeaderFields, s.HeaderName = loadSidecar(path, "head", s.Format, &s.Warnings)
	s.TailFields, s.TailName = loadSidecar(path, "tail", s.Format, &s.Warnings)

	if s.Format == "delimited" && s.Delimiter == "" {
		return nil, specErrorf("%s: delimited 格式必须声明 delimiter", path)
	}
	if s.Format == "delimited" && s.Delimiter != "" && s.Quote != nil && len([]rune(s.Delimiter)) != 1 {
		s.Warnings = append(s.Warnings, fmt.Sprintf("多字符分隔符 %q 不走引号规则，将按普通 split 处理", s.Delimiter))
	}
	if s.Format == "fixed" {
		total := 0
		for _, f := range s.Fields {
			if f.Length != nil {
				total += *f.Length
			}
		}
		if s.RecordLen > 0 && s.RecordLen != total {
			s.Warnings = append(s.Warnings, fmt.Sprintf("record_len(%d) ≠ 字段 len 合计(%d)，解析以字段切分为准", s.RecordLen, total))
		}
	}
	if s.AllowShort && s.Format != "fixed" {
		s.Warnings = append(s.Warnings, "allow_short 仅对 fixed 生效，当前格式将忽略该开关")
	}
	if n := m["key_field"]; n != nil && truthy(n) {
		s.KeyField = pyString(n)
	}
	if n := m["layouts"]; n != nil && truthy(n) {
		s.Layouts = pyString(n)
	}
	if s.KeyField != nil || s.Layouts != nil {
		s.Warnings = append(s.Warnings, "key_field/layouts（多记录类型分叉）为预留功能，本期按主布局解析")
	}
	return s, nil
}

func loadSidecar(mainPath, kind, format string, warnings *[]string) ([]model.FieldDef, string) {
	ext := filepath.Ext(mainPath)
	stem := strings.TrimSuffix(mainPath, ext)
	sp := stem + "." + kind + ext
	data, err := os.ReadFile(sp)
	if err != nil {
		return nil, ""
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		*warnings = append(*warnings, fmt.Sprintf("%s: YAML 解析失败，忽略该段: %v", filepath.Base(sp), err))
		return nil, ""
	}
	if len(doc.Content) == 0 {
		*warnings = append(*warnings, fmt.Sprintf("%s: 未声明字段，忽略该段", filepath.Base(sp)))
		return nil, ""
	}
	root := doc.Content[0]
	var fieldsNode *yaml.Node
	var name string
	switch root.Kind {
	case yaml.SequenceNode:
		fieldsNode = root
	case yaml.MappingNode:
		m := nodeMap(root)
		fieldsNode = m["fields"]
		if n := m["name"]; n != nil && truthy(n) {
			name = pyString(n)
		}
	default:
		*warnings = append(*warnings, fmt.Sprintf("%s: 内容需为字段列表或 fields 键值映射，忽略该段", filepath.Base(sp)))
		return nil, ""
	}
	if fieldsNode == nil || !truthy(fieldsNode) {
		*warnings = append(*warnings, fmt.Sprintf("%s: 未声明字段，忽略该段", filepath.Base(sp)))
		return nil, ""
	}
	fields, err := parseFieldList(fieldsNode, format, sp, kind+" fields", warnings)
	if err != nil {
		*warnings = append(*warnings, fmt.Sprintf("%v（忽略该段）", err))
		return nil, ""
	}
	if len(fields) == 0 {
		*warnings = append(*warnings, fmt.Sprintf("%s: 未声明字段，忽略该段", filepath.Base(sp)))
		return nil, ""
	}
	return fields, name
}

func parseFieldList(node *yaml.Node, format, path, what string, warnings *[]string) ([]model.FieldDef, error) {
	if node.Kind != yaml.SequenceNode {
		return nil, specErrorf("%s: %s 必须是列表", path, what)
	}
	fields := make([]model.FieldDef, 0, len(node.Content))
	for i, item := range node.Content {
		if item.Kind != yaml.MappingNode {
			return nil, specErrorf("%s: %s 第 %d 项缺少 name", path, what, i+1)
		}
		m := nodeMap(item)
		nameNode := m["name"]
		if nameNode == nil || !truthy(nameNode) {
			return nil, specErrorf("%s: %s 第 %d 项缺少 name", path, what, i+1)
		}
		name := pyString(nameNode)

		var typeRaw string
		typeNode := m["type"]
		typeVal := "str"
		if typeNode != nil && truthy(typeNode) {
			typeRaw = pyString(typeNode)
			typeVal = typeRaw
		}
		typ := field.NormalizeType(typeVal)
		if typeRaw != "" {
			lower := strings.ToLower(strings.TrimSpace(typeRaw))
			known := false
			for _, k := range field.KnownTypes {
				if lower == k {
					known = true
					break
				}
			}
			if !known {
				*warnings = append(*warnings, fmt.Sprintf("字段 %s: 未知类型 %q，按 str 兜底", name, typeRaw))
			}
		}

		fd := model.FieldDef{Name: name, Type: typ}
		if n := m["alias"]; n != nil && !isNull(n) {
			if n.Kind != yaml.ScalarNode {
				return nil, specErrorf("%s: 字段 %s 的 alias 必须是字符串", path, name)
			}
			fd.Alias = strings.TrimSpace(pyString(n))
		}
		if format == "fixed" {
			lenNode, ok := m["len"]
			if !ok {
				lenNode, ok = m["length"]
			}
			if !ok {
				return nil, specErrorf("%s: 定长字段 %s 缺少正整数 len（按字节）", path, name)
			}
			v, ok := nodeInt(lenNode)
			if !ok || v <= 0 {
				return nil, specErrorf("%s: 定长字段 %s 缺少正整数 len（按字节）", path, name)
			}
			fd.Length = &v
		}

		if n := m["scale"]; n != nil && !isNull(n) {
			v, ok := nodeScale(n)
			if !ok {
				return nil, specErrorf("%s: 字段 %s 的 scale 必须是整数", path, name)
			}
			fd.Scale = &v
		}

		if typ == "enum" {
			if n := m["map"]; n != nil && truthy(n) {
				if n.Kind != yaml.MappingNode {
					return nil, specErrorf("%s: 字段 %s 的 map 必须是键值映射", path, name)
				}
				fd.Map = make(map[string]string, len(n.Content)/2)
				for j := 0; j+1 < len(n.Content); j += 2 {
					key := n.Content[j]
					val := n.Content[j+1]
					fd.Map[key.Value] = pyString(val)
					fd.MapOrder = append(fd.MapOrder, key.Value)
				}
			}
		}

		if n := m["fmt"]; n != nil && truthy(n) {
			fd.Fmt = pyString(n)
		}
		if n := m["encoding"]; n != nil && !isNull(n) {
			fd.Encoding = pyString(n)
		}
		if n := m["sample"]; n != nil && !isNull(n) {
			if n.Kind != yaml.SequenceNode {
				return nil, specErrorf("%s: 字段 %s 的 sample 必须是列表", path, name)
			}
			for _, item := range n.Content {
				fd.Sample = append(fd.Sample, pyString(item))
			}
		}
		fields = append(fields, fd)
	}
	return fields, nil
}

// SpecFiles lists candidate spec files in the same order as the Python
// implementation: directory order, then filename sort within each directory.
func SpecFiles(dirs []string) []string {
	var files []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var inDir []string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			ext := strings.ToLower(filepath.Ext(name))
			if ext != ".yaml" && ext != ".yml" {
				continue
			}
			stem := strings.TrimSuffix(name, filepath.Ext(name))
			if strings.HasSuffix(stem, ".head") || strings.HasSuffix(stem, ".tail") {
				continue
			}
			inDir = append(inDir, filepath.Join(dir, name))
		}
		sort.Strings(inDir)
		files = append(files, inDir...)
	}
	return files
}

// FindSpec scans spec directories and returns the first match by basename.
// Invalid specs are reported as notes and skipped.
func FindSpec(filename string, dirs []string) (*Spec, []string) {
	name := filepath.Base(filename)
	var notes []string
	for _, path := range SpecFiles(dirs) {
		s, err := LoadSpec(path)
		if err != nil {
			notes = append(notes, err.Error())
			continue
		}
		for _, pat := range s.Match {
			if MatchGlob(pat, name) {
				notes = append(notes, fmt.Sprintf("文件名命中 %s 的 match 模式 %q", path, pat))
				return s, notes
			}
		}
	}
	return nil, notes
}

// --- yaml.Node helpers ---

func nodeMap(n *yaml.Node) map[string]*yaml.Node {
	m := make(map[string]*yaml.Node, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		m[n.Content[i].Value] = n.Content[i+1]
	}
	return m
}

func isNull(n *yaml.Node) bool {
	return n == nil || n.Tag == "!!null" || (n.Kind == yaml.ScalarNode && n.Value == "" && n.Tag == "")
}

func truthy(n *yaml.Node) bool {
	if n == nil || isNull(n) {
		return false
	}
	switch n.Kind {
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!bool":
			return strings.EqualFold(n.Value, "true")
		case "!!int", "!!float":
			return n.Value != "0" && n.Value != "0.0"
		default:
			return n.Value != ""
		}
	case yaml.SequenceNode, yaml.MappingNode:
		return len(n.Content) > 0
	}
	return false
}

func pyString(n *yaml.Node) string {
	if n == nil || isNull(n) {
		return "None"
	}
	switch n.Tag {
	case "!!bool":
		if strings.EqualFold(n.Value, "true") {
			return "True"
		}
		return "False"
	}
	return n.Value
}

func nodePreview(n *yaml.Node) string {
	if n == nil {
		return "None"
	}
	return pyString(n)
}

func nodeInt(n *yaml.Node) (int, bool) {
	if n == nil || n.Kind != yaml.ScalarNode || n.Tag != "!!int" {
		return 0, false
	}
	v, err := strconv.Atoi(n.Value)
	if err != nil {
		return 0, false
	}
	return v, true
}

func nodeScale(n *yaml.Node) (int, bool) {
	if n == nil || n.Kind != yaml.ScalarNode {
		return 0, false
	}
	switch n.Tag {
	case "!!int":
		v, err := strconv.Atoi(n.Value)
		return v, err == nil
	case "!!float":
		f, err := strconv.ParseFloat(n.Value, 64)
		if err != nil {
			return 0, false
		}
		return int(f), true
	case "!!str":
		v, err := strconv.Atoi(n.Value)
		return v, err == nil
	default:
		return 0, false
	}
}
