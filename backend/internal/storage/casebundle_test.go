package storage_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"eduoj.local/backend/internal/storage"
)

func makeCaseZip(t *testing.T, entries []struct {
	name string
	body []byte
	mode fs.FileMode
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		var hdr zip.FileHeader
		hdr.Name = entry.name
		hdr.Method = zip.Deflate
		if entry.mode != 0 {
			hdr.SetMode(entry.mode)
		}
		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			t.Fatalf("create zip header %s: %v", entry.name, err)
		}
		if _, err := w.Write(entry.body); err != nil {
			t.Fatalf("write zip entry %s: %v", entry.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func makeSimpleZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	entries := make([]struct {
		name string
		body []byte
		mode fs.FileMode
	}, 0, len(files))
	for name, body := range files {
		entries = append(entries, struct {
			name string
			body []byte
			mode fs.FileMode
		}{name: name, body: body})
	}
	return makeCaseZip(t, entries)
}

func assertImportDirCount(t *testing.T, root string, want int) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "imports"))
	if err != nil {
		t.Fatalf("readdir imports: %v", err)
	}
	if len(entries) != want {
		t.Fatalf("imports dir count = %d, want %d", len(entries), want)
	}
}

func TestReadCaseBundle_ValidMultiPairAndDiscard(t *testing.T) {
	root := t.TempDir()
	in1 := []byte("1 2\n")
	out1 := []byte("3\n")
	in2 := []byte("你好 🙂\n")
	out2 := []byte("世界\n")
	archive := makeSimpleZip(t, map[string][]byte{
		"1.in":  in1,
		"1.out": out1,
		"2.in":  in2,
		"2.out": out2,
	})

	bundle, err := storage.ReadCaseBundle(root, bytes.NewReader(archive))
	if err != nil {
		t.Fatalf("ReadCaseBundle error = %v", err)
	}
	if bundle.Count != 2 {
		t.Fatalf("Count = %d, want 2", bundle.Count)
	}
	if bundle.Sizes["1.in"] != int64(len(in1)) || bundle.Sizes["2.in"] != int64(len(in2)) {
		t.Fatalf("unexpected Sizes: %+v", bundle.Sizes)
	}
	assertImportDirCount(t, root, 1)

	got2, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(bundle.Relative), "2.in"))
	if err != nil {
		t.Fatalf("read extracted 2.in: %v", err)
	}
	if !bytes.Equal(got2, in2) {
		t.Fatalf("extracted 2.in = %q, want %q", got2, in2)
	}

	if err := bundle.Discard(); err != nil {
		t.Fatalf("Discard error = %v", err)
	}
	assertImportDirCount(t, root, 0)
}

func TestReadCaseBundle_RejectsInvalidArchivesWithoutLeakingDirs(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "imports"), 0750); err != nil {
		t.Fatal(err)
	}

	tooManyPairs := make(map[string][]byte, 257*2)
	for i := 1; i <= 257; i++ {
		tooManyPairs[fmt.Sprintf("%d.in", i)] = []byte("1\n")
		tooManyPairs[fmt.Sprintf("%d.out", i)] = []byte("1\n")
	}

	overSingleFile := bytes.Repeat([]byte("a"), (32<<20)+1)
	chunk28MiB := bytes.Repeat([]byte("b"), 28<<20)

	cases := []struct {
		name    string
		archive []byte
	}{
		{"not_a_zip", []byte("plain text")},
		{"empty_zip", makeSimpleZip(t, map[string][]byte{})},
		{"unpaired_odd_count", makeSimpleZip(t, map[string][]byte{"1.in": []byte("1\n")})},
		{"non_contiguous_numbers", makeSimpleZip(t, map[string][]byte{
			"1.in": []byte("1\n"), "1.out": []byte("1\n"),
			"3.in": []byte("3\n"), "3.out": []byte("3\n"),
		})},
		{"leading_zero_filename", makeSimpleZip(t, map[string][]byte{"01.in": []byte("1\n"), "01.out": []byte("1\n")})},
		{"nested_subdirectory", makeSimpleZip(t, map[string][]byte{"sub/1.in": []byte("1\n"), "sub/1.out": []byte("1\n")})},
		{"traversal_filename", makeSimpleZip(t, map[string][]byte{"../1.in": []byte("1\n"), "../1.out": []byte("1\n")})},
		{"duplicate_entry", makeCaseZip(t, []struct {
			name string
			body []byte
			mode fs.FileMode
		}{
			{"1.in", []byte("1\n"), 0},
			{"1.in", []byte("1\n"), 0},
			{"1.out", []byte("1\n"), 0},
			{"2.out", []byte("2\n"), 0},
		})},
		{"symlink_entry", makeCaseZip(t, []struct {
			name string
			body []byte
			mode fs.FileMode
		}{
			{"1.in", []byte("/etc/passwd"), fs.ModeSymlink | 0777},
			{"1.out", []byte("1\n"), 0},
		})},
		{"invalid_utf8_content", makeSimpleZip(t, map[string][]byte{
			"1.in":  {0xff, 0xfe, 0xfd},
			"1.out": []byte("ok\n"),
		})},
		{"over_256_pairs", makeSimpleZip(t, tooManyPairs)},
		{"single_file_over_32_mib", makeSimpleZip(t, map[string][]byte{
			"1.in":  overSingleFile,
			"1.out": []byte("ok\n"),
		})},
		{"expanded_total_over_128_mib", makeSimpleZip(t, map[string][]byte{
			"1.in": chunk28MiB, "1.out": chunk28MiB,
			"2.in": chunk28MiB, "2.out": chunk28MiB,
			"3.in": chunk28MiB, "3.out": []byte("ok\n"),
		})},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := storage.ReadCaseBundle(root, bytes.NewReader(tc.archive))
			if !errors.Is(err, storage.ErrCaseBundle) {
				t.Fatalf("ReadCaseBundle(%s) err = %v, want ErrCaseBundle", tc.name, err)
			}
			assertImportDirCount(t, root, 0)
		})
	}

	t.Run("archive_over_50_mib", func(t *testing.T) {
		oversize := bytes.NewReader(make([]byte, storage.MaxCaseArchive+1))
		_, err := storage.ReadCaseBundle(root, oversize)
		if !errors.Is(err, storage.ErrCaseBundle) {
			t.Fatalf("oversize archive err = %v, want ErrCaseBundle", err)
		}
		assertImportDirCount(t, root, 0)
	})

	t.Run("unconfigured_root", func(t *testing.T) {
		archive := makeSimpleZip(t, map[string][]byte{"1.in": []byte("1\n"), "1.out": []byte("1\n")})
		if _, err := storage.ReadCaseBundle("", bytes.NewReader(archive)); err == nil {
			t.Fatal("expected error for empty root")
		}
	})
}
