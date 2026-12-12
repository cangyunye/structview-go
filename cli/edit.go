package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/cangyunye/structview-go/edit"
	"github.com/cangyunye/structview-go/field"
	"github.com/cangyunye/structview-go/render"
)

// parseEditFlags parses repeated --edit values in the form
//
//	<record>.<field>=<value>    or    <record>:<field>=<value>
//
// The record number is 1-based and matches the "#" column. The value may
// contain "=" and may be empty; only the first "=" splits the argument.
func parseEditFlags(flags []string) ([]edit.Request, error) {
	reqs := make([]edit.Request, 0, len(flags))
	for _, raw := range flags {
		eq := strings.Index(raw, "=")
		if eq <= 0 {
			return nil, usageError{msg: fmt.Sprintf(
				"无效的 --edit %q：格式为 <序号>.<字段>=<值>", raw)}
		}
		target, value := raw[:eq], raw[eq+1:]
		sep := strings.IndexAny(target, ".:")
		if sep <= 0 || sep == len(target)-1 {
			return nil, usageError{msg: fmt.Sprintf(
				"无效的 --edit %q：缺少记录序号或字段名（如 3.交易金额=20000）", raw)}
		}
		rec, err := strconv.Atoi(strings.TrimSpace(target[:sep]))
		if err != nil || rec < 1 {
			return nil, usageError{msg: fmt.Sprintf(
				"无效的 --edit %q：记录序号必须是 ≥1 的整数", raw)}
		}
		name := strings.TrimSpace(target[sep+1:])
		if name == "" {
			return nil, usageError{msg: fmt.Sprintf(
				"无效的 --edit %q：字段名不能为空", raw)}
		}
		reqs = append(reqs, edit.Request{Record: rec, Field: name, Value: value})
	}
	return reqs, nil
}

// printEditResult prints the change summary. Dry runs additionally show the
// old and new physical line so the user can inspect the exact rewrite.
func printEditResult(path string, er *edit.Result, dryRun, noColor bool) error {
	p := render.NewPrinter(os.Stdout, noColor)
	dim := lipgloss.NewStyle().Faint(true)
	green := lipgloss.NewStyle().Foreground(lipgloss.Green)
	yellow := lipgloss.NewStyle().Foreground(lipgloss.Yellow)

	if len(er.Changes) == 0 {
		if err := p.Println(p.Styled(yellow,
			"· 目标字段已是相同值，文件未改动: ") + path); err != nil {
			return err
		}
		return printNoOps(p, er.NoOps)
	}

	label, style := "✓ 已修改 ", green
	if dryRun {
		label, style = "预演（未写入） ", yellow
	}
	meta := er.Encoding
	if er.LineEndingDesc != "" {
		meta += " · " + er.LineEndingDesc
	}
	if err := p.Println(p.Styled(style, label) + path + p.Styled(dim, " · "+meta)); err != nil {
		return err
	}
	for _, ch := range er.Changes {
		line := fmt.Sprintf("  记录 #%d（行%d）%s：%s → %s",
			ch.Record, ch.LineNo, ch.FieldName, ch.OldValue, ch.NewValue)
		if ch.OldRaw != ch.OldValue || ch.NewRaw != ch.NewValue {
			line += fmt.Sprintf("  [原始 %s → %s]", field.Visible(ch.OldRaw), field.Visible(ch.NewRaw))
		}
		if err := p.Println(line); err != nil {
			return err
		}
	}
	if err := printNoOps(p, er.NoOps); err != nil {
		return err
	}
	if dryRun {
		for _, lc := range er.Lines {
			if err := p.Println(p.Styled(dim,
				fmt.Sprintf("  行%d 旧: %s", lc.LineNo, lc.Old))); err != nil {
				return err
			}
			if err := p.Println(p.Styled(dim,
				fmt.Sprintf("  行%d 新: %s", lc.LineNo, lc.New))); err != nil {
				return err
			}
		}
	}
	rest := er.TotalLines - len(er.Lines)
	if rest < 0 {
		rest = 0
	}
	return p.Println(p.Styled(dim,
		fmt.Sprintf("  仅改写 %d 行，其余 %d 行保持原样", len(er.Lines), rest)))
}

func printNoOps(p *render.Printer, noOps []edit.Change) error {
	dim := lipgloss.NewStyle().Faint(true)
	for _, ch := range noOps {
		line := fmt.Sprintf("  记录 #%d（行%d）%s：已是 %s，未改动",
			ch.Record, ch.LineNo, ch.FieldName, ch.OldValue)
		if err := p.Println(p.Styled(dim, line)); err != nil {
			return err
		}
	}
	return nil
}

// writeFileAtomic writes data to a temp file in the same directory, fsyncs it,
// and renames it over the target. Symlinks are resolved first so the link
// itself is preserved. The original permission bits are kept.
func writeFileAtomic(path string, data []byte) error {
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".sv-edit-*")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %v", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("写回失败: %v", err)
	}
	return nil
}
