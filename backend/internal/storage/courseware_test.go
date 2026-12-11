package storage_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"eduoj.local/backend/internal/storage"
)

func buildZip(t *testing.T, entries []struct {
	name string
	body string
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", entry.name, err)
		}
		if _, err := io.WriteString(w, entry.body); err != nil {
			t.Fatalf("write zip entry %s: %v", entry.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func validDocx(t *testing.T) []byte {
	return buildZip(t, []struct{ name, body string }{
		{
			name: "[Content_Types].xml",
			body: `<Types><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		},
		{name: "word/document.xml", body: `<w:document><w:body><w:p/></w:body></w:document>`},
	})
}

func validPptx(t *testing.T) []byte {
	return buildZip(t, []struct{ name, body string }{
		{
			name: "[Content_Types].xml",
			body: `<Types><Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/></Types>`,
		},
		{name: "ppt/presentation.xml", body: `<p:presentation/>`},
	})
}

func validPDF() []byte {
	return []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
}

func assertNoTempUploads(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".upload-") {
			t.Fatalf("leaked temp upload file: %s", e.Name())
		}
	}
}

func TestCourseware_SaveOpenDiscardRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := storage.Courseware{Directory: dir}

	cases := []struct {
		name     string
		filename string
		declared string
		payload  []byte
		wantKind string
		wantExt  string
	}{
		{"pdf_exact_mime", "lecture.pdf", "application/pdf", validPDF(), "slide_pdf", ".pdf"},
		{"pdf_octet_stream", "LECTURE.PDF", "application/octet-stream", validPDF(), "slide_pdf", ".pdf"},
		{"docx_valid", "notes.docx", storage.AssetMIME("docx"), validDocx(t), "docx", ".docx"},
		{"pptx_empty_declared", "slides.pptx", "", validPptx(t), "slide_pptx", ".pptx"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asset, err := store.Save(tc.filename, tc.declared, bytes.NewReader(tc.payload))
			if err != nil {
				t.Fatalf("Save(%s) error = %v", tc.filename, err)
			}
			if asset.Kind != tc.wantKind {
				t.Fatalf("Kind = %q, want %q", asset.Kind, tc.wantKind)
			}
			if !strings.HasSuffix(asset.Key, tc.wantExt) || len(asset.Key) != 32+len(tc.wantExt) {
				t.Fatalf("unexpected storage key %q", asset.Key)
			}
			wantSum := sha256.Sum256(tc.payload)
			if asset.SHA != hex.EncodeToString(wantSum[:]) {
				t.Fatalf("SHA = %q, want %q", asset.SHA, hex.EncodeToString(wantSum[:]))
			}
			if asset.Size != int64(len(tc.payload)) {
				t.Fatalf("Size = %d, want %d", asset.Size, len(tc.payload))
			}

			f, err := store.Open(asset.Key)
			if err != nil {
				t.Fatalf("Open(%s) error = %v", asset.Key, err)
			}
			got, err := io.ReadAll(f)
			f.Close()
			if err != nil {
				t.Fatalf("ReadAll error = %v", err)
			}
			if !bytes.Equal(got, tc.payload) {
				t.Fatalf("stored bytes mismatch")
			}

			if err := store.Discard(asset.Key); err != nil {
				t.Fatalf("Discard(%s) error = %v", asset.Key, err)
			}
			if _, err := os.Stat(filepath.Join(dir, asset.Key)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expected discarded file to be removed, stat err = %v", err)
			}
		})
	}
	assertNoTempUploads(t, dir)
}

func TestCourseware_RejectsInvalidAndMaliciousFiles(t *testing.T) {
	dir := t.TempDir()
	store := storage.Courseware{Directory: dir}

	macroDocx := buildZip(t, []struct{ name, body string }{
		{
			name: "[Content_Types].xml",
			body: `<Types><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		},
		{name: "word/document.xml", body: `<document/>`},
		{name: "word/VBAPROJECT.BIN", body: "macro-payload"},
	})
	dupEntryDocx := buildZip(t, []struct{ name, body string }{
		{
			name: "[Content_Types].xml",
			body: `<Types><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		},
		{name: "word/document.xml", body: `<document/>`},
		{name: "word/document.xml", body: `<document/>`},
	})
	missingMainDocx := buildZip(t, []struct{ name, body string }{
		{
			name: "[Content_Types].xml",
			body: `<Types><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		},
	})
	emptyMainDocx := buildZip(t, []struct{ name, body string }{
		{
			name: "[Content_Types].xml",
			body: `<Types><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		},
		{name: "word/document.xml", body: ""},
	})

	cases := []struct {
		name     string
		filename string
		declared string
		payload  []byte
		wantErr  error
	}{
		{"unsupported_ext", "notes.html", "text/html", []byte("<h1>hi</h1>"), storage.ErrCourseware},
		{"mismatched_declared_mime", "slides.pdf", "text/html", validPDF(), storage.ErrCourseware},
		{"pdf_bad_magic", "slides.pdf", "application/pdf", []byte("NOTPDF\n%%EOF\n"), storage.ErrCourseware},
		{"pdf_missing_eof", "slides.pdf", "application/pdf", []byte("%PDF-1.7\nno trailer here"), storage.ErrCourseware},
		{"docx_not_zip", "notes.docx", "", []byte("plain text not a zip"), storage.ErrCourseware},
		{"docx_spoofed_as_pptx", "fake.pptx", storage.AssetMIME("slide_pptx"), validDocx(t), storage.ErrCourseware},
		{"pptx_spoofed_as_docx", "fake.docx", storage.AssetMIME("docx"), validPptx(t), storage.ErrCourseware},
		{"docx_with_vba_macro", "macro.docx", storage.AssetMIME("docx"), macroDocx, storage.ErrCourseware},
		{"docx_duplicate_zip_entry", "dup.docx", storage.AssetMIME("docx"), dupEntryDocx, storage.ErrCourseware},
		{"docx_missing_main_part", "nomain.docx", storage.AssetMIME("docx"), missingMainDocx, storage.ErrCourseware},
		{"docx_empty_main_part", "emptymain.docx", storage.AssetMIME("docx"), emptyMainDocx, storage.ErrCourseware},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.Save(tc.filename, tc.declared, bytes.NewReader(tc.payload))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Save(%s) err = %v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}

	t.Run("rejects_over_30_mib", func(t *testing.T) {
		oversize := io.LimitReader(zeroReader{}, storage.MaxCourseware+1)
		_, err := store.Save("huge.pdf", "application/pdf", oversize)
		if !errors.Is(err, storage.ErrTooLarge) {
			t.Fatalf("oversize err = %v, want ErrTooLarge", err)
		}
	})

	t.Run("rejects_unconfigured_directory", func(t *testing.T) {
		var empty storage.Courseware
		if err := empty.Discard("unused.pdf"); !errors.Is(err, storage.ErrCourseware) {
			t.Fatalf("Discard without a directory: %v", err)
		}
		if _, err := empty.Save("a.pdf", "application/pdf", bytes.NewReader(validPDF())); err == nil {
			t.Fatal("expected error when Directory is empty")
		}
	})

	assertNoTempUploads(t, dir)
}

func TestCourseware_RejectsPathTraversalOnOpenAndDiscard(t *testing.T) {
	store := storage.Courseware{Directory: t.TempDir()}
	badKeys := []string{
		".",
		"",
		"..",
		"../secret.pdf",
		"sub/file.pdf",
		"/etc/passwd",
	}
	for _, key := range badKeys {
		if f, err := store.Open(key); !errors.Is(err, storage.ErrCourseware) {
			if f != nil {
				f.Close()
			}
			t.Fatalf("Open(%q) err = %v, want ErrCourseware", key, err)
		}
		if err := store.Discard(key); !errors.Is(err, storage.ErrCourseware) {
			t.Fatalf("Discard(%q) err = %v, want ErrCourseware", key, err)
		}
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
