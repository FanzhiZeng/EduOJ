package classroomapi_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

func deskFixture(t *testing.T) (*sql.DB, string, func(string, string, string, any, int) *httptest.ResponseRecorder, func(string) string) {
	t.Helper()
	db, cache := openIsolatedResetLab(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("test-cover-demo"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO users(username,email,display_name,password_hash)
 SELECT n,n||'@test.invalid',n,$1 FROM unnest(ARRAY['teacher','tutor','student','other']) n`, string(hash)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO courses(slug,title,created_by,visibility,enrollment_mode) VALUES('python','Python',1,'private','manual');
 INSERT INTO course_members VALUES(1,1,'teacher'),(1,2,'ta'),(1,3,'student')`); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := (&classroomapi.Server{DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("x"), 32), Files: storage.Courseware{Directory: dir}}).Handler()
	call := func(method, path, token string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "https://example.test/api/v1/"+path, bytes.NewReader(raw))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s: wanted %d got %d", method, path, want, rr.Code)
		}
		return rr
	}
	login := func(name string) string {
		rr := call("POST", "auth/login", "", map[string]string{"login": name, "password": "test-cover-demo"}, 200)
		var v struct {
			Data struct {
				Token string `json:"access_token"`
			}
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil || v.Data.Token == "" {
			t.Fatal("login failed")
		}
		return v.Data.Token
	}
	return db, dir, call, login
}
func TestTeachingDeskCover(t *testing.T) {
	db, dir, call, login := deskFixture(t)
	ta, teacher, student, other := login("tutor"), login("teacher"), login("student"), login("other")
	const url = "courses/1/cover"
	b := map[string]any{"title": "Python", "visibility": "private", "enrollment_mode": "manual", "revision": 1}
	enc := func(width int) []byte {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 80)), nil); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	call("GET", url, student, nil, 404)
	for _, bad := range [][]byte{[]byte("<svg/>"), enc(1001), bytes.Repeat([]byte{1}, 321<<10)} {
		b["cover_jpeg"] = bad
		call("PATCH", "courses/1", ta, b, 400)
	}
	b["cover_jpeg"] = append(enc(200), []byte("SECRET_TRAILER")...)
	call("PATCH", "courses/1", student, b, 403)
	call("PATCH", "courses/1", ta, b, 200)
	call("PATCH", "courses/1", teacher, b, 409)
	call("GET", url, "", nil, 404)
	call("GET", url, other, nil, 404)
	rr := call("GET", url, student, nil, 200)
	if rr.Header().Get("Content-Type") != "image/jpeg" || rr.Header().Get("X-Content-Type-Options") != "nosniff" || rr.Header().Get("Cache-Control") != "private, no-store" || bytes.Contains(rr.Body.Bytes(), []byte("SECRET_TRAILER")) {
		t.Fatal("unsafe response")
	}
	if _, err := jpeg.Decode(rr.Body); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"courses/1", "courses"} {
		data := call("GET", path, student, nil, 200).Body.Bytes()
		if !bytes.Contains(data, []byte("has_cover")) || bytes.Contains(data, []byte("cover_key")) {
			t.Fatal("bad cover projection")
		}
	}
	b["revision"] = 2
	b["visibility"] = "public"
	delete(b, "cover_jpeg")
	call("PATCH", "courses/1", teacher, b, 200)
	call("GET", url, "", nil, 200)
	b["revision"] = 3
	b["cover_jpeg"] = enc(201)
	call("PATCH", "courses/1", teacher, b, 200)
	names, err := os.ReadDir(filepath.Join(dir, "covers"))
	if err != nil || len(names) != 1 {
		t.Fatal("obsolete cover not cleaned", err)
	}
	b["revision"] = 4
	b["cover_jpeg"] = ""
	if _, err = db.Exec("UPDATE courses SET archived_at=now() WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	call("PATCH", "courses/1", teacher, b, 403)
	call("GET", url, "", nil, 404)
	if _, err = db.Exec("UPDATE courses SET archived_at=NULL WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	call("PATCH", "courses/1", teacher, b, 200)
	call("GET", url, teacher, nil, 404)
	names, err = os.ReadDir(filepath.Join(dir, "covers"))
	if err != nil || len(names) != 0 {
		t.Fatal("reset left a cover", err)
	}
}

func TestDefaultChapterTransaction(t *testing.T) {
	db, _, call, login := deskFixture(t)
	var err error
	ta, student := login("tutor"), login("student")

	const path = "courses/1/lessons"
	b := map[string]any{"title": "第一课", "content_md": "入门", "course_revision": 1, "create_default_chapter": true, "sort_order": 10}
	call("POST", path, student, b, 403)
	b["course_revision"] = 2
	call("POST", path, ta, b, 409)
	b["course_revision"] = 1
	if _, err = db.Exec("ALTER TABLE lessons ADD CONSTRAINT force_rollback CHECK(title<>'第一课')"); err != nil {
		t.Fatal(err)
	}
	call("POST", path, ta, b, 503)
	var count int
	if err = db.QueryRow("SELECT count(*) FROM chapters").Scan(&count); err != nil || count != 0 {
		t.Fatalf("orphan chapter %d %v", count, err)
	}
	if _, err = db.Exec("ALTER TABLE lessons DROP CONSTRAINT force_rollback"); err != nil {
		t.Fatal(err)
	}
	call("POST", path, ta, b, 201)
	b["course_revision"] = 2
	call("POST", path, ta, b, 409)
	if err = db.QueryRow(`SELECT count(*) FROM chapters c JOIN lessons l ON l.chapter_id=c.id
 JOIN courses k ON k.id=c.course_id WHERE k.revision=2 AND c.title='默认章节' AND NOT c.is_visible AND NOT c.is_free_preview AND NOT l.is_visible`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("invalid default chapter %d %v", count, err)
	}
}
