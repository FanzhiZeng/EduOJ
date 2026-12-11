package storage

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const MaxCourseware = 30 << 20

var ErrCourseware = errors.New("invalid courseware file")
var ErrTooLarge = errors.New("courseware exceeds 30 MiB")

type Courseware struct{ Directory string }
type AssetFile struct {
	Key, Kind, MIME, SHA string
	Size                 int64
}

func AssetMIME(kind string) string {
	switch kind {
	case "docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case "slide_pdf":
		return "application/pdf"
	case "slide_pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	}
	return ""
}
func (s Courseware) Save(filename, declared string, body io.Reader) (AssetFile, error) {
	var a AssetFile
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".docx":
		a.Kind = "docx"
	case ".pdf":
		a.Kind = "slide_pdf"
	case ".pptx":
		a.Kind = "slide_pptx"
	default:
		return a, ErrCourseware
	}
	a.MIME = AssetMIME(a.Kind)
	if declared != "" && declared != "application/octet-stream" && declared != a.MIME {
		return a, ErrCourseware
	}
	if s.Directory == "" {
		return a, errors.New("courseware storage is not configured")
	}
	if err := os.MkdirAll(s.Directory, 0750); err != nil {
		return a, err
	}
	f, err := os.CreateTemp(s.Directory, ".upload-")
	if err != nil {
		return a, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	sum := sha256.New()
	a.Size, err = io.Copy(io.MultiWriter(f, sum), io.LimitReader(body, MaxCourseware+1))
	if err != nil {
		return a, err
	}
	if a.Size > MaxCourseware {
		return a, ErrTooLarge
	}
	if err = validateCourseware(f, a); err != nil {
		return a, err
	}
	var entropy [16]byte
	if _, err = rand.Read(entropy[:]); err != nil {
		return a, err
	}
	a.Key = hex.EncodeToString(entropy[:]) + ext
	a.SHA = hex.EncodeToString(sum.Sum(nil))
	if err = f.Chmod(0640); err != nil {
		return a, err
	}
	if err = f.Sync(); err != nil {
		return a, err
	}
	if err = f.Close(); err != nil {
		return a, err
	}
	return a, os.Rename(f.Name(), filepath.Join(s.Directory, a.Key))
}

func validateCourseware(f *os.File, a AssetFile) error {
	var prefix [5]byte
	if _, err := f.ReadAt(prefix[:], 0); err != nil {
		return ErrCourseware
	}
	if a.Kind == "slide_pdf" {
		if string(prefix[:]) != "%PDF-" {
			return ErrCourseware
		}
		tail := make([]byte, min(a.Size, 1024))
		if _, err := f.ReadAt(tail, a.Size-int64(len(tail))); err != nil || !bytes.Contains(tail, []byte("%%EOF")) {
			return ErrCourseware
		}
		return nil
	}
	if string(prefix[:4]) != "PK\x03\x04" {
		return ErrCourseware
	}
	archive, err := zip.NewReader(f, a.Size)
	if err != nil || len(archive.File) > 4096 {
		return ErrCourseware
	}
	part, mime := "word/document.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"
	if a.Kind == "slide_pptx" {
		part, mime = "ppt/presentation.xml", "application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"
	}
	const expanded = 128 << 20
	var total int64
	var mainPart, typed bool
	names := map[string]bool{}
	for _, z := range archive.File {
		if names[z.Name] || z.UncompressedSize64 > uint64(expanded-total) {
			return ErrCourseware
		}
		names[z.Name] = true
		if strings.EqualFold(filepath.Base(z.Name), "vbaProject.bin") {
			return ErrCourseware
		}
		r, e := z.Open()
		if e != nil {
			return ErrCourseware
		}
		var n int64
		if z.Name == "[Content_Types].xml" {
			data, e := io.ReadAll(io.LimitReader(r, 2<<20))
			r.Close()
			if e != nil || uint64(len(data)) != z.UncompressedSize64 {
				return ErrCourseware
			}
			var types struct {
				Overrides []struct {
					Name string `xml:"PartName,attr"`
					MIME string `xml:"ContentType,attr"`
				} `xml:"Override"`
			}
			if xml.Unmarshal(data, &types) != nil {
				return ErrCourseware
			}
			for _, v := range types.Overrides {
				if v.Name == "/"+part && v.MIME == mime {
					typed = true
				}
			}
			n = int64(len(data))
		} else {
			n, e = io.Copy(io.Discard, io.LimitReader(r, expanded-total+1))
			r.Close()
			if e != nil || uint64(n) != z.UncompressedSize64 {
				return ErrCourseware
			}
		}
		total += n
		if z.Name == part && n > 0 {
			mainPart = true
		}
	}
	if !mainPart || !typed {
		return ErrCourseware
	}
	return nil
}

func (s Courseware) Open(key string) (*os.File, error) {
	if s.Directory == "" || key == "." || !filepath.IsLocal(key) || filepath.Base(key) != key {
		return nil, ErrCourseware
	}
	return os.Open(filepath.Join(s.Directory, key))
}
func (s Courseware) Discard(key string) error {
	if s.Directory == "" || key == "." || !filepath.IsLocal(key) || filepath.Base(key) != key {
		return ErrCourseware
	}
	return os.Remove(filepath.Join(s.Directory, key))
}
