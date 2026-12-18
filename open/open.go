// Package open resolves a protocol file the same way for every front end:
// spec lookup, encoding detection, format and delimiter selection, and
// parsing. `sv read`, `sv edit`, and `sv-web` all go through Open so they
// cannot disagree about how a file is interpreted.
package open

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/cangyunye/structview-go/config"
	"github.com/cangyunye/structview-go/decode"
	"github.com/cangyunye/structview-go/detect"
	"github.com/cangyunye/structview-go/model"
	"github.com/cangyunye/structview-go/spec"
	"github.com/cangyunye/structview-go/termenc"
	"github.com/cangyunye/structview-go/textenc"
)

// Options selects how a file is interpreted. The zero value resolves
// everything the way a bare `sv read` does.
type Options struct {
	Proto     string // explicit spec path, relative to the working directory
	Format    string // auto | fixed | delimited | json
	Delimiter string // forces the delimited parser's delimiter
	Encoding  string // overrides the spec encoding (gbk / utf-8 / auto)
}

// File is a protocol file after resolution and parsing.
type File struct {
	Path       string
	Filename   string // base name, or "stdin"
	Data       []byte
	Spec       *spec.Spec // nil when no spec matched
	SpecSource string     // how the spec was found
	Format     string     // fixed | delimited
	Encoding   string
	EncNotes   []string
	Delimiter  string
	Generic    bool // delimited fallback without a spec
	Res        *model.ParseResult
}

// Open reads path and resolves it: spec, encoding, format, and delimiter
// follow the same priority as the read command, then the file is parsed.
func Open(path string, opts Options) (*File, error) {
	data, filename, matchName, err := ReadInput(path)
	if err != nil {
		return nil, err
	}
	s, specSource, err := ResolveSpec(matchName, opts.Proto)
	if err != nil {
		return nil, err
	}
	return parseResolved(path, filename, data, s, specSource, opts)
}

// OpenShared opens two files with one shared protocol. An explicit Proto in
// opts wins for both. Without it the files are resolved independently: the
// same spec is shared, a single matched spec is used for both sides, no spec
// falls back for both, and two different specs are an error instead of a
// guess.
func OpenShared(leftPath, rightPath string, opts Options) (*File, *File, error) {
	if leftPath == "-" && rightPath == "-" {
		return nil, nil, fmt.Errorf("两个输入不能同时是标准输入")
	}
	if opts.Proto != "" {
		left, err := Open(leftPath, opts)
		if err != nil {
			return nil, nil, err
		}
		right, err := Open(rightPath, opts)
		if err != nil {
			return nil, nil, err
		}
		return left, right, nil
	}
	ldata, lname, lmatch, err := ReadInput(leftPath)
	if err != nil {
		return nil, nil, err
	}
	rdata, rname, rmatch, err := ReadInput(rightPath)
	if err != nil {
		return nil, nil, err
	}
	ls, lsrc, err := ResolveSpec(lmatch, "")
	if err != nil {
		return nil, nil, err
	}
	rs, rsrc, err := ResolveSpec(rmatch, "")
	if err != nil {
		return nil, nil, err
	}
	var s *spec.Spec
	var source string
	switch {
	case ls != nil && rs != nil:
		if !sameSpecPath(ls.Path, rs.Path) {
			return nil, nil, fmt.Errorf("两侧自动识别协议不同（左：%s，右：%s）；sv diff 要求共用协议，请用 -p/--proto 指定", specLabel(ls, lsrc), specLabel(rs, rsrc))
		}
		s, source = ls, lsrc
	case ls != nil:
		s, source = ls, lsrc
	case rs != nil:
		s, source = rs, rsrc
	}
	left, err := parseResolved(leftPath, lname, ldata, s, source, opts)
	if err != nil {
		return nil, nil, err
	}
	right, err := parseResolved(rightPath, rname, rdata, s, source, opts)
	if err != nil {
		return nil, nil, err
	}
	if s == nil {
		note := "未匹配到 spec，两侧均使用兜底解析"
		left.Res.Warnings = append(left.Res.Warnings, note)
		right.Res.Warnings = append(right.Res.Warnings, note)
	}
	return left, right, nil
}

func sameSpecPath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return filepath.Clean(aa) == filepath.Clean(bb)
}

func specLabel(s *spec.Spec, source string) string {
	if s.Name != "" {
		return s.Name + "（" + source + "）"
	}
	return source
}

func parseResolved(path, filename string, data []byte, s *spec.Spec, specSource string, opts Options) (*File, error) {
	specEnc := ""
	if s != nil {
		specEnc = s.Encoding
	}
	enc, encNotes := textenc.Resolve(specEnc, opts.Encoding, data)

	format := opts.Format
	var det *detect.Detection
	// "" and "auto" both follow the spec, and fall back to detection only
	// when no spec applies.
	if format == "" || format == "auto" {
		if s != nil {
			format = s.Format
		} else {
			format = ""
		}
	}
	if format == "" {
		d := detect.Detect(data)
		det = &d
		format = d.Fmt
		if format == "generic" {
			format = "delimited"
		}
	}
	if format == "json" {
		return nil, fmt.Errorf("Go 精简版未启用 JSON 解析（format: json）；本版只保留定长/分隔符配置驱动解析")
	}
	if format == "fixed" && s == nil {
		return nil, fmt.Errorf("定长解析需要 spec：用 -p 指定，或将 spec 放入 specs/ 目录按文件名匹配")
	}
	generic := s == nil && format == "delimited"

	delimiter := opts.Delimiter
	if delimiter == "" && s != nil {
		delimiter = s.Delimiter
	}
	if delimiter == "" && format == "delimited" && det != nil {
		delimiter = det.Delimiter
	}

	res, err := decode.Parse(data, s, format, enc, delimiter)
	if err != nil {
		return nil, err
	}
	if generic {
		res.Fmt = "generic"
	}
	res.LineEnding, _ = detect.DetectLineEnding(data, res.Encoding)
	return &File{
		Path:       path,
		Filename:   filename,
		Data:       data,
		Spec:       s,
		SpecSource: specSource,
		Format:     format,
		Encoding:   enc,
		EncNotes:   encNotes,
		Delimiter:  delimiter,
		Generic:    generic,
		Res:        res,
	}, nil
}

// ReadInput returns the file's bytes, its base name, and the name used for
// spec matching. "-" reads stdin.
func ReadInput(path string) ([]byte, string, string, error) {
	if path == "-" {
		data, err := io.ReadAll(os.Stdin)
		return data, "stdin", "-", err
	}
	data, err := os.ReadFile(termenc.Path(path))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", "", &NotFoundError{Path: path}
		}
		return nil, "", "", err
	}
	return data, filepath.Base(path), path, nil
}

// NotFoundError reports a missing file. It matches fs.ErrNotExist so callers
// can tell it from a file that exists but cannot be parsed.
type NotFoundError struct {
	Path string
}

func (e *NotFoundError) Error() string { return "文件不存在: " + e.Path }

func (e *NotFoundError) Is(target error) bool { return target == fs.ErrNotExist }

// ResolveSpec finds the spec for a file: an explicit --proto path wins, then
// project-config overrides, then spec match patterns. It returns nil when no
// spec applies.
func ResolveSpec(matchName, proto string) (*spec.Spec, string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, "", err
	}
	if proto != "" {
		// Explicit --proto paths stay relative to the caller's cwd.
		s, err := spec.LoadSpec(resolvePath(cwd, termenc.Path(proto)))
		if err != nil {
			return nil, "", err
		}
		return s, "CLI --proto " + proto, nil
	}
	exe, _ := os.Executable()
	base := config.FindBase(exe, cwd)
	cfg, err := config.Load(base)
	if err != nil {
		return nil, "", err
	}
	for _, ov := range cfg.Overrides {
		if spec.MatchGlob(ov.Glob, filepath.Base(matchName)) {
			s, err := spec.LoadSpec(resolvePath(base, ov.Spec))
			if err != nil {
				return nil, "", err
			}
			return s, fmt.Sprintf("项目配置 overrides['%s'] → %s", ov.Glob, ov.Spec), nil
		}
	}
	s, _ := spec.FindSpec(matchName, cfg.SearchDirs(base))
	if s != nil {
		return s, "spec match: " + s.Path, nil
	}
	return nil, "", nil
}

func resolvePath(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(base, p)
}
