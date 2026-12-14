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
	"golang.org/x/crypto/bcrypt"
)

func TestDirectoryPagesAndResetHistory(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("local-fixture-only"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users(username,email,display_name,global_role,password_hash)
 VALUES('chief','chief@example.edu','站点管理员','admin',$1)`, string(hash))
	must(`INSERT INTO users(username,email,display_name,password_hash)
 SELECT 'learner_'||n,'m'||n||'@lab.invalid', CASE WHEN n=105 THEN '陈一百零五' ELSE '同学'||n END,$1
 FROM generate_series(1,105) AS n ORDER BY n`, string(hash))
	must(`INSERT INTO account_password_resets(user_id,actor_id,created_at,ended_at)
 SELECT 2,1,now()-interval '1 day',now() FROM generate_series(1,11)`)
	must(`INSERT INTO account_password_resets(user_id,actor_id,expires_at) VALUES(2,1,now()+interval '1 hour'),(3,1,now()-interval '1 minute')`)
	srv := (&classroomapi.Server{DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("x"), 32)}).Handler()
	call := func(token, method, path, body string, want int) json.RawMessage {
		t.Helper()
		r := httptest.NewRequest(method, "https://lab.invalid/api/v1/"+path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s returned %d, want %d", path, w.Code, want)
		}
		var envelope struct{ Data json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(path, "admin/") {
			for _, key := range []string{"password_hash", "temporary_password", string(hash), "@lab.invalid"} {
				if strings.Contains(w.Body.String(), key) {
					t.Fatal("unexpected private data")
				}
			}
		}
		return envelope.Data
	}
	login := func(username string) string {
		t.Helper()
		var d struct {
			Token string `json:"access_token"`
		}
		raw := call("", "POST", "auth/login", fmt.Sprintf(`{"login":%q,"password":"local-fixture-only"}`, username), 200)
		if json.Unmarshal(raw, &d) != nil || d.Token == "" {
			t.Fatal("missing token")
		}
		return d.Token
	}
	admin, student := login("chief"), login("learner_4")
	for _, path := range []string{"admin/users?page=1", "admin/users/2/password-resets"} {
		call("", "GET", path, "", 401)
		call(student, "GET", path, "", 403)
	}
	for _, query := range []string{"page=0", "page_size=51", "page=1&page=2", "status=invalid", "reset=other", "page=-2", "page=abc"} {
		call(admin, "GET", "admin/users?"+query, "", 400)
	}
	type item struct {
		ID     int
		Reset  string `json:"reset_status"`
		Actor  string
		Status string
	}
	type result struct {
		Total, Page int
		Items       []item
	}
	get := func(query string, total, page, count int) result {
		t.Helper()
		var v result
		raw := call(admin, "GET", "admin/users?"+query, "", 200)
		if json.Unmarshal(raw, &v) != nil || v.Total != total || v.Page != page || len(v.Items) != count {
			t.Fatalf("unexpected page %s: total %d, page %d, length %d", query, v.Total, v.Page, len(v.Items))
		}
		return v
	}
	last := get("q=LEARNER_&status=active&page=9&page_size=13", 105, 9, 1)
	if last.Items[0].ID != 106 {
		t.Fatal("unstable ordering")
	}
	call(admin, "PATCH", "admin/users/106", `{"is_active":false}`, 200)
	get("q=learner_&status=active&page=9&page_size=13", 104, 8, 13)
	get("q="+url.QueryEscape("陈一百零五")+"&page=1&status=disabled", 1, 1, 1)
	get("q=M105%40LAB.INVALID&page=1", 1, 1, 1)
	get("q=missing&page=42", 0, 1, 0)
	get("reset=none&page_size=50", 104, 1, 50)
	if get("reset=pending", 1, 1, 1).Items[0].Reset != "pending" {
		t.Fatal("missing pending state")
	}
	if get("reset=expired", 1, 1, 1).Items[0].ID != 3 {
		t.Fatal("missing expired state")
	}
	call(admin, "PATCH", "admin/users/2", `{"is_active":false}`, 200)
	get("status=disabled&reset=pending", 1, 1, 1)
	var history result
	for page, n := range []int{10, 2} {
		raw := call(admin, "GET", fmt.Sprintf("admin/users/2/password-resets?page=%d", page+1), "", 200)
		if json.Unmarshal(raw, &history) != nil || history.Total != 12 || len(history.Items) != n || history.Items[0].Actor != "chief" || history.Items[1].Status != "ended" {
			t.Fatal("invalid history")
		}
	}
	call(admin, "GET", "admin/users/999/password-resets", "", 404)
	var old []item
	if json.Unmarshal(call(admin, "GET", "admin/users?q=learner_", "", 200), &old) != nil || len(old) != 100 {
		t.Fatal("legacy compatibility")
	}
}
