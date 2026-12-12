package classroomapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"eduoj.local/backend/internal/accounts"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/storage"
	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

func TestCoursewareRoles(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_roles_test?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 3})
	defer cache.Close()
	ctx := context.Background()
	if err = teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	app := classroomapi.Server{DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("x"), 32), Files: storage.Courseware{Directory: t.TempDir()}}
	h := app.Handler()
	const pass = "temporary-integration-only"
	raw := func(method, path, token, mime string, body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://classroom.test/api/v1"+path, body)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if mime != "" {
			req.Header.Set("Content-Type", mime)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	call := func(method, path, token string, body any, want int) json.RawMessage {
		t.Helper()
		input, _ := json.Marshal(body)
		w := raw(method, path, token, "application/json", bytes.NewReader(input))
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		var result struct{ Data json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	id := func(b json.RawMessage) string {
		t.Helper()
		var data struct{ ID int64 }
		if err := json.Unmarshal(b, &data); err != nil || data.ID == 0 {
			t.Fatalf("expected id: %s", b)
		}
		return fmt.Sprint(data.ID)
	}
	_, err = accounts.EnsureAdmin(ctx, db, func() (string, error) { return pass, nil })
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	ids := map[string]string{}
	for _, name := range []string{"eduoj_admin", "teacher", "assistant", "student", "outside"} {
		if name != "eduoj_admin" {
			ids[name] = id(call("POST", "/auth/register", "", map[string]string{"username": name, "email": name + "@example.invalid", "password": pass}, 201))
		}
		data := call("POST", "/auth/login", "", map[string]string{"login": name, "password": pass}, 200)
		var login struct {
			Token string `json:"access_token"`
		}
		if err = json.Unmarshal(data, &login); err != nil {
			t.Fatal(err)
		}
		tokens[name] = login.Token
	}
	admin, teacher, ta, student, other := tokens["eduoj_admin"], tokens["teacher"], tokens["assistant"], tokens["student"], tokens["outside"]
	makeCourse := map[string]string{"slug": "roles-lab", "title": "权限练习", "teacher": "teacher"}
	call("POST", "/courses", teacher, makeCourse, 403)
	course := id(call("POST", "/courses", admin, makeCourse, 201))
	base := "/courses/" + course
	call("GET", base, "", nil, 404)
	call("PUT", base+"/members", teacher, map[string]string{"login": "assistant@example.invalid", "role": "ta"}, 200)
	call("POST", base+"/publish", teacher, nil, 410)
	call("PATCH", base+"/learning-access", ta, map[string]any{"learning_open": true, "revision": 1}, 403)
	call("PATCH", base, teacher, map[string]any{"title": "权限练习", "visibility": "public", "enrollment_mode": "self", "revision": 1}, 200)
	call("PATCH", base+"/learning-access", teacher, map[string]any{"learning_open": true, "revision": 2}, 200)
	call("GET", base+"/members", ta, nil, 200)
	call("POST", base+"/join", student, nil, 200)
	for _, actor := range []string{student, other} {
		call("GET", base+"/members", actor, nil, 403)
	}
	call("GET", base+"/members", "", nil, 401)
	call("GET", base+"/members", admin, nil, 200)
	call("DELETE", base+"/members/"+ids["teacher"], admin, nil, 409)
	call("PUT", base+"/members", teacher, map[string]string{"login": "teacher", "role": "ta"}, 409)
	chapter := id(call("POST", base+"/chapters", ta, map[string]any{"title": "第 1 章", "sort_order": 1, "is_visible": true}, 200))
	var ch int64
	fmt.Sscan(chapter, &ch)
	pdf := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
	upload := func(actor, name, mime string, data []byte, want int) string {
		t.Helper()
		w := raw("POST", base+"/assets?name="+url.QueryEscape(name), actor, mime, bytes.NewReader(data))
		if w.Code != want {
			t.Fatalf("upload %s: %d %s", name, w.Code, w.Body.String())
		}
		if want != 201 {
			return ""
		}
		var v struct{ Data json.RawMessage }
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return id(v.Data)
	}
	upload(student, "slides.pdf", "application/pdf", pdf, 403)
	upload(ta, "slides.pdf", "application/pdf", []byte("wrong"), 415)
	upload(teacher, "../slides.pdf", "application/pdf", pdf, 400)
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	entry, _ := z.Create("[Content_Types].xml")
	_, _ = io.WriteString(entry, `<Types><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`)
	entry, _ = z.Create("word/document.xml")
	_, _ = io.WriteString(entry, "<document/>")
	z.Close()
	upload(ta, "notes.docx", storage.AssetMIME("docx"), archive.Bytes(), 201)
	upload(ta, "notes.pptx", storage.AssetMIME("slide_pptx"), archive.Bytes(), 415)
	asset := upload(ta, "讲义.pdf", "application/pdf", pdf, 201)
	legacyPath := "/assets/" + asset + "/content"
	var aid int64
	fmt.Sscan(asset, &aid)
	lesson := map[string]any{"title": "讲义", "content_type": "slide_pdf", "asset_id": aid, "chapter_id": ch, "is_visible": true, "asset_visible": true}
	lid := id(call("POST", base+"/lessons", ta, lesson, 201))
	path := "/lessons/" + lid + "/asset?asset_id=" + asset
	if raw("GET", legacyPath, student, "", nil).Code != 403 {
		t.Fatal("bare asset accepted for student")
	}
	content := func(token string, want int) {
		t.Helper()
		w := raw("GET", path, token, "", nil)
		if w.Code != want || (want == 200 && !bytes.Equal(w.Body.Bytes(), pdf)) {
			t.Fatalf("read content: got %d want %d", w.Code, want)
		}
	}
	for _, actor := range []string{student, ta, teacher, admin} {
		content(actor, 200)
	}
	content("", 403)
	content(other, 403)
	lesson["is_free_preview"] = true
	lesson["revision"] = 1
	lesson["course_revision"] = 3
	call("PUT", base+"/lessons/"+lid, teacher, lesson, 200)
	content("", 200)
	content(other, 200)
	lesson["is_free_preview"] = false
	lesson["revision"] = 2
	lesson["course_revision"] = 4
	call("PUT", base+"/lessons/"+lid, ta, lesson, 200)
	content("", 403)
	// The same file may have different visibility in two lessons.
	otherLid := id(call("POST", base+"/lessons", ta, map[string]any{"title": "hide copy", "content_type": "slide_pdf", "asset_id": aid, "is_visible": true, "asset_visible": false}, 201))
	for _, mode := range []string{"direct", "x-accel"} {
		app.FileServeMode = mode
		for _, bad := range []string{"/lessons/" + otherLid + "/asset?asset_id=" + asset, legacyPath, "/lessons/" + lid + "/asset?asset_id=99999"} {
			w := raw("GET", bad, student, "", nil)
			if w.Code != 403 || w.Header().Get("X-Accel-Redirect") != "" {
				t.Fatal("denied attachment was served", bad)
			}
		}
		if raw("GET", path, student, "", nil).Code != 200 {
			t.Fatal("visible sibling denied")
		}
	}
	app.FileServeMode = "x-accel"
	redirect := raw("GET", path, student, "", nil)
	if redirect.Code != 200 || redirect.Body.Len() != 0 || !strings.HasPrefix(redirect.Header().Get("X-Accel-Redirect"), "/internal_uploads/courseware/") {
		t.Fatal("missing authorized redirect")
	}
	call("DELETE", base+"/members/"+ids["student"], teacher, nil, 200)
	denied := raw("GET", path, student, "", nil)
	if denied.Code != 403 || denied.Header().Get("X-Accel-Redirect") != "" {
		t.Fatal("revocation failed")
	}
	app.FileServeMode = "direct"
	// A teacher of another course cannot attach this asset there.
	makeCourse["slug"] = "other-course"
	otherCourse := id(call("POST", "/courses", admin, makeCourse, 201))
	delete(lesson, "chapter_id")
	call("POST", "/courses/"+otherCourse+"/lessons", teacher, lesson, 400)
	settings := map[string]any{"title": "私有课", "visibility": "private", "enrollment_mode": "invite", "rotate_code": true, "revision": 5}
	var invite struct {
		Code string `json:"join_code"`
	}
	_ = json.Unmarshal(call("PATCH", base, teacher, settings, 200), &invite)
	call("GET", base, other, nil, 404)
	call("POST", base+"/join", other, nil, 403)
	old := invite.Code
	settings["revision"] = 6
	_ = json.Unmarshal(call("PATCH", base, teacher, settings, 200), &invite)
	call("POST", "/courses/join-by-code", other, map[string]string{"code": old}, 403)
	call("POST", "/courses/join-by-code", other, map[string]string{"code": invite.Code}, 200)
	content(other, 200)
	call("PUT", base+"/members", teacher, map[string]string{"login": "assistant", "role": "teacher"}, 200)
	status := make(chan int, 2)
	var wg sync.WaitGroup
	for _, key := range []string{ids["teacher"], ids["assistant"]} {
		wg.Add(1)
		go func(key string) { defer wg.Done(); status <- raw("DELETE", base+"/members/"+key, admin, "", nil).Code }(key)
	}
	wg.Wait()
	close(status)
	results := map[int]int{}
	for code := range status {
		results[code]++
	}
	if results[200] != 1 || results[409] != 1 {
		t.Fatalf("last teacher race: %v", results)
	}
	call("GET", "/admin/users", teacher, nil, 403)
	call("GET", "/admin/users?q=teacher", admin, nil, 200)
	call("PATCH", "/admin/users/"+ids["outside"], admin, map[string]bool{"is_active": false}, 200)
	call("GET", "/me", other, nil, 401)
	call("PATCH", "/admin/users/"+ids["outside"], admin, map[string]bool{"is_active": true}, 200)
	call("GET", "/me", other, nil, 401)
	call("PATCH", "/admin/users/"+ids["teacher"], admin, map[string]bool{"is_active": false}, 409)
	call("DELETE", "/courses/"+otherCourse, student, nil, 403)
	call("DELETE", "/courses/"+otherCourse, admin, nil, 200)
	call("GET", "/courses/"+otherCourse, teacher, nil, 404)
	call("POST", base+"/archive", admin, map[string]int{"revision": 7}, 200)
	content("", 403)
}
