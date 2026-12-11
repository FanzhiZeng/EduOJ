package storage

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const MaxCaseArchive = 50 << 20
const maxCaseFile = 32 << 20
const maxExpandedBundle = 128 << 20
const maxCases = 256

var ErrCaseBundle = errors.New("测试集无效")

type CaseBundle struct {
	Relative  string
	Count     int
	Sizes     map[string]int64
	directory string
}

func (b CaseBundle) Discard() error { return os.RemoveAll(b.directory) }

// Only immutable directories referenced by a committed database version are served.
func ReadCaseBundle(root string, body io.Reader) (CaseBundle, error) {
	var bundle CaseBundle
	if root == "" {
		return bundle, errors.New("testcase storage is not configured")
	}
	archive, err := os.CreateTemp("", "eduoj-cases-*.zip")
	if err != nil {
		return bundle, err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	size, err := io.Copy(archive, io.LimitReader(body, MaxCaseArchive+1))
	if err != nil {
		return bundle, err
	}
	if size > MaxCaseArchive {
		return bundle, fmt.Errorf("%w：ZIP 超过 50 MiB", ErrCaseBundle)
	}
	z, err := zip.NewReader(archive, size)
	if err != nil || len(z.File) == 0 || len(z.File) > 2*maxCases || len(z.File)%2 != 0 {
		return bundle, fmt.Errorf("%w：请提供 1 至 256 对输入输出文件", ErrCaseBundle)
	}
	pairs := len(z.File) / 2
	sizes := make(map[string]int64, len(z.File))
	var total uint64
	for _, item := range z.File {
		number, ext, _ := strings.Cut(item.Name, ".")
		n, err := strconv.Atoi(number)
		_, duplicate := sizes[item.Name]
		if err != nil || n < 1 || n > pairs || strconv.Itoa(n) != number || (ext != "in" && ext != "out") || !item.Mode().IsRegular() || duplicate {
			return bundle, fmt.Errorf("%w：文件须从 1.in、1.out 起连续配对并位于 ZIP 根目录", ErrCaseBundle)
		}
		if item.UncompressedSize64 > maxCaseFile || total+item.UncompressedSize64 > maxExpandedBundle {
			return bundle, fmt.Errorf("%w：单文件上限 32 MiB，解压总上限 128 MiB", ErrCaseBundle)
		}
		total += item.UncompressedSize64
		sizes[item.Name] = int64(item.UncompressedSize64)
	}
	imports := filepath.Join(root, "imports")
	if err := os.MkdirAll(imports, 0750); err != nil {
		return bundle, err
	}
	dir, err := os.MkdirTemp(imports, "set-")
	if err != nil {
		return bundle, err
	}
	bundle = CaseBundle{directory: dir, Relative: "imports/" + filepath.Base(dir), Count: pairs, Sizes: sizes}
	finished := false
	defer func() {
		if !finished {
			bundle.Discard()
		}
	}()
	for _, item := range z.File {
		if err = extractCase(dir, item); err != nil {
			return CaseBundle{}, err
		}
	}
	// The setgid parent supplies the shared group for the API, judge and Nginx.
	if err = os.Chmod(dir, 0750|os.ModeSetgid); err != nil {
		return CaseBundle{}, err
	}
	finished = true
	return bundle, nil
}
func extractCase(dir string, item *zip.File) error {
	src, err := item.Open()
	if err != nil {
		return ErrCaseBundle
	}
	defer src.Close()
	data, err := io.ReadAll(io.LimitReader(src, int64(item.UncompressedSize64)+1))
	if err != nil || len(data) != int(item.UncompressedSize64) || !utf8.Valid(data) {
		return fmt.Errorf("%w：测试文件应为完整的 UTF-8 文本", ErrCaseBundle)
	}
	name := filepath.Join(dir, item.Name)
	if err = os.WriteFile(name, data, 0640); err != nil {
		return err
	}
	return os.Chmod(name, 0640)
}
