package classroomapi

import (
	"bytes"
	"database/sql"
	"errors"
	"image/jpeg"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
)

// The browser crops PNG, JPEG and WebP to a bounded JPEG. Never trust the
// supplied filename, MIME type, pixel count, or bytes following the image.
const coverLimit = 320 << 10

var coverKey = regexp.MustCompile("^[0-9a-f]{64}[.]jpg$")

func cleanCover(data []byte) ([]byte, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || len(data) > coverLimit || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1000 || cfg.Height > 452 {
		return nil, errors.New("invalid cover")
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (s *Server) storeCover(body []byte) (string, error) {
	if s.Files.Directory == "" {
		return "", errors.New("missing courseware storage")
	}
	dir := filepath.Join(s.Files.Directory, "covers")
	if err := os.MkdirAll(dir, 0750); err != nil {
		return "", err
	}
	key, err := randomKey()
	if err != nil {
		return "", err
	}
	key += ".jpg"
	path := filepath.Join(dir, key)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
	if err != nil {
		return "", err
	}
	_, err = file.Write(body)
	err = errors.Join(err, file.Sync(), file.Close())
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return key, nil
}

func (s *Server) discardCover(key string) {
	if s.Files.Directory == "" || !coverKey.MatchString(key) {
		return
	}
	if err := os.Remove(filepath.Join(s.Files.Directory, "covers", key)); err != nil && !os.IsNotExist(err) {
		log.Print("failed to remove obsolete course cover")
	}
}

func (s *Server) courseCover(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	var key string
	err := s.DB.QueryRowContext(r.Context(), `SELECT c.cover_key FROM courses c
 LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
 WHERE c.id=$2 AND c.deleted_at IS NULL AND c.cover_key IS NOT NULL AND
 ((c.archived_at IS NULL AND c.visibility='public') OR m.role IS NOT NULL OR $3='admin')`,
		u.ID, id(r), u.GlobalRole).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "封面不存在或不可访问")
		return
	}
	if err != nil || !coverKey.MatchString(key) || s.Files.Directory == "" {
		fail(w, 503, "封面读取失败")
		return
	}
	f, err := os.Open(filepath.Join(s.Files.Directory, "covers", key))
	if err != nil {
		fail(w, 503, "封面读取失败")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		fail(w, 503, "封面读取失败")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "cover.jpg", st.ModTime(), f)
}
