package edit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// WriteFileAtomic writes data to a temp file in the same directory, fsyncs it,
// and renames it over path. Symlinks are resolved first so the link itself is
// preserved. The original permission bits are kept; when anything fails the
// target is left untouched and the temp file is removed. A path that does not
// exist yet is created.
//
// An existing target that cannot be opened for writing is refused up front.
// Renaming only needs write access to the directory, so without that check a
// read-only file would be replaced silently on Unix.
func WriteFileAtomic(path string, data []byte) error {
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	}
	// A file that does not exist yet (-o to a new copy) is simply created.
	info, err := os.Stat(target)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	perm := os.FileMode(0)
	if info != nil {
		perm = info.Mode().Perm()
		if f, err := os.OpenFile(target, os.O_WRONLY, perm); err != nil {
			return fmt.Errorf("无法写入 %s（只读、被其他程序占用或没有权限）: %v", path, err)
		} else if err := f.Close(); err != nil {
			return err
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(target), ".sv-edit-*")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %v", err)
	}
	tmpName := tmp.Name()
	defer removeTemp(tmpName)
	if perm != 0 {
		if err := tmp.Chmod(perm); err != nil {
			tmp.Close()
			return err
		}
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("写入临时文件失败: %v", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("写回失败（文件可能被其他程序占用，或为只读）: %v", err)
	}
	return nil
}

// removeTemp deletes a leftover temp file, clearing a read-only bit first
// since Windows refuses to delete such files.
func removeTemp(name string) {
	if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		os.Chmod(name, 0o666)
		os.Remove(name)
	}
}
