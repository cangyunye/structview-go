package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Override is one config-file glob -> spec mapping.
type Override struct {
	Glob string
	Spec string
}

// Config is the project config read from .structview/config.yaml.
type Config struct {
	SpecsDir  []string
	Overrides []Override
}

// DefaultSpecsDirs mirrors the Python defaults.
var DefaultSpecsDirs = []string{"specs", ".structview/specs"}

// FindBase returns the directory used to resolve .structview/config.yaml and
// relative specs_dir/overrides paths.
//
// The executable's directory (and its ancestors) is checked first so a
// portable layout — sv plus .structview/ and specs/ in the same tree — works
// no matter which working directory the command is started from. When no such
// layout exists (for example `go install` puts sv in GOBIN), it falls back to
// cwd, preserving the historical behaviour. Symlinks are resolved so an sv
// symlinked into PATH still finds its real installation directory.
func FindBase(exePath, cwd string) string {
	if exePath != "" {
		if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
			exePath = resolved
		}
		dir := filepath.Dir(exePath)
		for {
			if hasProjectLayout(dir) {
				return dir
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return cwd
}

// hasProjectLayout reports whether dir looks like a structview app/project
// root: a config file, a specs directory, or the default .structview/specs.
func hasProjectLayout(dir string) bool {
	for _, rel := range []string{".structview/config.yaml", "specs", ".structview/specs"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err == nil {
			return true
		}
	}
	return false
}

// Load reads <base>/.structview/config.yaml. A missing file is an empty
// config; malformed YAML is an error; a non-mapping document is ignored.
//
// This intentionally uses yaml.v3 directly instead of Viper: Viper's afero
// dependency pulls net/http, crypto/tls and crypto/x509 into the binary,
// adding roughly 2.8 MB for a 10-line config file.
func Load(base string) (*Config, error) {
	cfg := &Config{SpecsDir: append([]string(nil), DefaultSpecsDirs...)}
	path := filepath.Join(base, ".structview/config.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("%s: 项目配置解析失败: %w", path, err)
	}
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: 项目配置解析失败: %w", path, err)
	}
	doc, ok := raw.(map[string]any)
	if !ok || doc == nil {
		return cfg, nil
	}
	if v := doc["specs_dir"]; v != nil {
		if dirs, ok := toStringSlice(v); ok && len(dirs) > 0 {
			cfg.SpecsDir = dirs
		}
	}
	if v := doc["overrides"]; v != nil {
		cfg.Overrides = toOverrides(v)
	}
	return cfg, nil
}

// SearchDirs resolves configured spec directories against base. Absolute
// entries are used as-is, matching Python's pathlib behaviour.
func (c *Config) SearchDirs(base string) []string {
	dirs := c.SpecsDir
	if len(dirs) == 0 {
		dirs = DefaultSpecsDirs
	}
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		if filepath.IsAbs(d) {
			out = append(out, filepath.Clean(d))
		} else {
			out = append(out, filepath.Join(base, d))
		}
	}
	return out
}

func toStringSlice(raw any) ([]string, bool) {
	switch v := raw.(type) {
	case string:
		if v == "" {
			// Python treats an empty string as falsey and falls back to defaults.
			return nil, false
		}
		return []string{v}, true
	case []string:
		return v, true
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			out = append(out, fmt.Sprint(item))
		}
		return out, true
	default:
		return nil, false
	}
}

func toOverrides(raw any) []Override {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]Override, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		glob, globOK := m["glob"]
		spec, specOK := m["spec"]
		if !globOK || !specOK || glob == nil || spec == nil {
			continue
		}
		out = append(out, Override{Glob: fmt.Sprint(glob), Spec: fmt.Sprint(spec)})
	}
	return out
}
