package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// FileStore supplies versioned problem files to the grader. The source can be a
// local directory or an NFS mount; only completed local snapshots become visible.
type FileStore struct {
	Source   fs.FS
	CacheDir string
}

func (s FileStore) Version(ctx context.Context, exercise, version int64, names []string) (fs.FS, error) {
	if s.CacheDir == "" {
		return s.Source, nil
	}
	parent := filepath.Join(s.CacheDir, fmt.Sprint(exercise))
	target := filepath.Join(parent, fmt.Sprintf("v%d", version))
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		return os.DirFS(target), nil
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(parent, ".stage-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := copyCase(s.Source, tmp, name); err != nil {
			return nil, err
		}
	}
	if err = os.Rename(tmp, target); err != nil {
		if info, ok := os.Stat(target); ok != nil || !info.IsDir() {
			return nil, err
		}
	}
	return os.DirFS(target), nil
}
func copyCase(src fs.FS, dir, name string) error {
	if !fs.ValidPath(name) || name == "." {
		return errors.New("invalid testcase path")
	}
	rel, err := filepath.Localize(name)
	if err != nil {
		return err
	}
	in, err := src.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	const limit = maxCaseFile
	if !info.Mode().IsRegular() || info.Size() > limit {
		return errors.New("invalid testcase size or type")
	}
	dest := filepath.Join(dir, rel)
	if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	size, copyErr := io.Copy(out, io.LimitReader(in, limit+1))
	if err = errors.Join(copyErr, out.Close()); err != nil {
		return err
	}
	if size != info.Size() {
		return errors.New("testcase changed during snapshot")
	}
	return nil
}
