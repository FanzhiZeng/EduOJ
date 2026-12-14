package classroomapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/monitor"
	"golang.org/x/crypto/bcrypt"
)

func TestAdminCourseDirectory(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("local-fixture-only"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO users(username,email,display_name,password_hash,global_role,is_active) VALUES
 ('operator','operator@example.edu','建课人',$1,'admin',true),
 ('li_edu','li@example.edu','李老师',$1,'user',true),
 ('tom','tom@example.edu','Tom',$1,'user',true),
 ('former','former@example.edu','离职教师',$1,'user',false),
 ('student','s@example.edu','学生',$1,'user',true),
 ('inactive','inactive@example.edu','在籍学生',$1,'user',false)`, string(hash))
	must(`INSERT INTO courses(slug,title,created_by,visibility,enrollment_mode,join_code,learning_open,archived_at,deleted_at)
 VALUES('algo','算法设计',1,'private','invite','SECRETX1',true,NULL,NULL),
 ('solo','独立授课',1,'public','manual',NULL,false,NULL,NULL),
 ('arch','旧课程',1,'private','manual',NULL,true,now(),NULL),
 ('gone','已删除',1,'private','manual',NULL,false,NULL,now())`)
	must(`INSERT INTO course_members(course_id,user_id,role) VALUES
 (1,2,'teacher'),(1,3,'teacher'),(1,4,'teacher'),(1,5,'student'),(1,6,'student'),(1,1,'student'),
 (2,2,'teacher'),(2,4,'teacher'),(2,3,'ta'),(3,2,'teacher'),(4,2,'teacher')`)
	srv := (&classroomapi.Server{Monitor: monitor.New(db, cache, "vm2", "vm2,vm3"), DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("x"), 32)}).Handler()
	call := func(token, method, path, body string, want int) json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, "https://example.test/api/v1/"+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s got HTTP %d want %d", path, rec.Code, want)
		}
		var env struct{ Data json.RawMessage }
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(path, "admin/") {
			for _, value := range []string{"join_code", "SECRETX1", "@example.edu", "password", "离职教师", "已删除", "建课人"} {
				if bytes.Contains(env.Data, []byte(value)) {
					t.Fatal("unsafe directory projection")
				}
			}
		}
		return env.Data
	}
	login := func(name string) string {
		d := call("", "POST", "auth/login", fmt.Sprintf(`{"login":%q,"password":"local-fixture-only"}`, name), 200)
		var result struct {
			Token string `json:"access_token"`
		}
		if json.Unmarshal(d, &result) != nil || result.Token == "" {
			t.Fatal("missing token")
		}
		return result.Token
	}
	admin := login("operator")
	call("", "GET", "admin/status", "", 401)
	call(login("student"), "GET", "admin/status", "", 403)
	raw := call(admin, "GET", "admin/status", "", 200)
	if !bytes.Contains(raw, []byte("vm3")) {
		t.Fatal("missing cluster node")
	}
	call("", "GET", "admin/courses", "", 401)
	for _, name := range []string{"li_edu", "tom", "student"} {
		call(login(name), "GET", "admin/courses", "", 403)
	}
	type row struct {
		Slug     string
		Status   string
		Count    int `json:"student_count"`
		Teachers []struct{ Username string }
	}
	check := func(query string, total, page int, slugs string) []row {
		t.Helper()
		raw := call(admin, "GET", "admin/courses?"+query, "", 200)
		var resp struct {
			Total, Page int
			Items       []row
		}
		if json.Unmarshal(raw, &resp) != nil || resp.Total != total || resp.Page != page || resp.Items == nil {
			t.Fatalf("invalid response %s %s", query, raw)
		}
		var names []string
		for _, v := range resp.Items {
			names = append(names, v.Slug)
		}
		if strings.Join(names, ",") != slugs {
			t.Fatalf("query %s got %v", query, names)
		}
		return resp.Items
	}
	check("", 3, 1, "arch,solo,algo")
	check("page=25&page_size=2", 3, 2, "algo")
	check("status=archived", 1, 1, "arch")
	check("visibility=public&status=closed", 1, 1, "solo")
	check("visibility=public&status=open", 0, 1, "")
	check("q=LI_EDU", 3, 1, "arch,solo,algo")
	check("q="+url.QueryEscape("李老师"), 3, 1, "arch,solo,algo")
	check("q="+url.QueryEscape("算法"), 1, 1, "algo")
	check("q=former", 0, 1, "")
	check("q=operator", 0, 1, "")
	check("q=ALGO", 1, 1, "algo")
	check("q=tom", 1, 1, "algo")
	check("sole_teacher_id=2", 1, 1, "solo")
	check("sole_teacher_id=4", 0, 1, "")
	lesson := check("status=open&q=li_edu", 1, 1, "algo")[0]
	if lesson.Count != 2 || len(lesson.Teachers) != 2 || lesson.Teachers[1].Username != "tom" {
		t.Fatal("incorrect roster or teacher list")
	}
	for _, bad := range []string{"sole_teacher_id=-1", "status=all", "visibility=deleted", "page_size=51", "status=open&status=closed", "q=%00", "page=0"} {
		call(admin, "GET", "admin/courses?"+bad, "", 400)
	}
	for _, bad := range []string{"reset=pending&reset=none", "status=active&status=disabled"} {
		call(admin, "GET", "admin/users?"+bad, "", 400)
	}
	must("INSERT INTO account_password_resets(user_id) VALUES(1)")
	call(admin, "GET", "admin/courses", "", 403)
	call(admin, "GET", "admin/status", "", 403)
}
