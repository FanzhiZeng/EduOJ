package classroomapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/teaching"
	"eduoj.local/backend/internal/teaching/demo"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func TestM3ChoicesAccessConcurrencyAndDemoIdempotency(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_choices_qa?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 6})
	defer cache.Close()
	ctx := context.Background()
	if err = teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	app := classroomapi.Server{
		DB:         db,
		Cache:      cache,
		SigningKey: bytes.Repeat([]byte("c"), 32),
	}
	h := app.Handler()

	const pass = "qa-m3-choice-password"
	var ipSeq atomic.Int64
	raw := func(method, path, token string, body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://classroom.test/api/v1"+path, body)
		n := ipSeq.Add(1)
		req.RemoteAddr = fmt.Sprintf("198.18.0.%d:44321", (n%250)+1)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	call := func(method, path, token string, body any, want int) json.RawMessage {
		t.Helper()
		var reader io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(b)
		}
		w := raw(method, path, token, reader)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		var res struct{ Data json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("%s %s invalid json: %v", method, path, err)
		}
		return res.Data
	}
	mustID := func(b json.RawMessage) int64 {
		t.Helper()
		var v struct{ ID int64 }
		if err := json.Unmarshal(b, &v); err != nil || v.ID == 0 {
			t.Fatalf("expected non-zero id, got %s", b)
		}
		return v.ID
	}

	adminHash, err := bcrypt.GenerateFromPassword([]byte(pass), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO users(username,email,display_name,password_hash,global_role)
		VALUES ('ch_admin','ch_admin@example.invalid','Choice Admin',$1,'admin') ON CONFLICT(username) DO NOTHING`, string(adminHash)); err != nil {
		t.Fatal(err)
	}

	tokens := map[string]string{}
	userIDs := map[string]int64{}
	for _, name := range []string{"ch_admin", "ch_teacher", "ch_teacher_other", "ch_ta", "ch_stu", "ch_demo_owner"} {
		if name != "ch_admin" {
			userIDs[name] = mustID(call("POST", "/auth/register", "", map[string]string{
				"username": name,
				"email":    name + "@example.invalid",
				"password": pass,
			}, 201))
		}
		data := call("POST", "/auth/login", "", map[string]string{"login": name, "password": pass}, 200)
		var login struct {
			Token string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &login); err != nil {
			t.Fatal(err)
		}
		tokens[name] = login.Token
	}

	courseA := mustID(call("POST", "/courses", tokens["ch_admin"], map[string]string{"visibility": "public", "enrollment_mode": "self", "slug": "ch-course-a", "title": "选择题课程 A", "teacher": "ch_teacher"}, 201))
	courseB := mustID(call("POST", "/courses", tokens["ch_admin"], map[string]string{"visibility": "public", "enrollment_mode": "self", "slug": "ch-course-b", "title": "选择题课程 B", "teacher": "ch_teacher"}, 201))
	baseA := fmt.Sprintf("/courses/%d", courseA)
	baseB := fmt.Sprintf("/courses/%d", courseB)

	call("PUT", baseA+"/members", tokens["ch_teacher"], map[string]string{"login": "ch_ta", "role": "ta"}, 200)
	lessonA := mustID(call("POST", baseA+"/lessons", tokens["ch_teacher"], map[string]any{
		"title":        "A 课时",
		"content_type": "markdown",
		"content_md":   "# A",
		"is_visible":   true,
	}, 201))
	lessonB := mustID(call("POST", baseB+"/lessons", tokens["ch_teacher"], map[string]any{
		"title":        "B 课时",
		"content_type": "markdown",
		"content_md":   "# B",
		"is_visible":   true,
	}, 201))
	call("PATCH", baseA+"/learning-access", tokens["ch_teacher"], map[string]any{"learning_open": true, "revision": 1}, 200)
	call("PATCH", baseB+"/learning-access", tokens["ch_teacher"], map[string]any{"learning_open": true, "revision": 1}, 200)
	call("POST", baseA+"/join", tokens["ch_stu"], nil, 200)

	draftBody := map[string]any{
		"type":           "single_choice",
		"title":          "草稿选择题",
		"prompt_md":      "选 A",
		"options":        []string{"正确项", "干扰项"},
		"correct":        []int{0},
		"explanation_md": "机密解析原文",
		"partial_credit": false,
		"max_score":      10,
		"lesson_id":      lessonA,
		"is_visible":     false,
	}

	// 1. Cross-course lesson binding rejected on POST.
	crossBody := map[string]any{}
	for k, v := range draftBody {
		crossBody[k] = v
	}
	crossBody["lesson_id"] = lessonB
	call("POST", baseA+"/exercises", tokens["ch_teacher"], crossBody, 400)

	// 2. Draft isolation: TA creates draft choice; student cannot see it or submit it.
	choiceID := mustID(call("POST", baseA+"/exercises", tokens["ch_ta"], draftBody, 201))
	choicePath := fmt.Sprintf("/exercises/%d", choiceID)

	stuCourse := call("GET", baseA, tokens["ch_stu"], nil, 200)
	if bytes.Contains(stuCourse, []byte("草稿选择题")) || bytes.Contains(stuCourse, []byte("机密解析原文")) {
		t.Fatalf("draft choice leaked to student: %s", stuCourse)
	}
	taCourse := call("GET", baseA, tokens["ch_ta"], nil, 200)
	if !bytes.Contains(taCourse, []byte("机密解析原文")) || !bytes.Contains(taCourse, []byte(`"correct"`)) {
		t.Fatalf("staff should receive correct answer and explanation: %s", taCourse)
	}
	call("POST", choicePath+"/submissions", tokens["ch_stu"], map[string]any{"answer": []int{0}, "revision": 1}, 403)

	// 3. Cross-course PUT rejection (moving lesson to Course B, or editing from unauthorized teacher).
	crossEdit := map[string]any{}
	for k, v := range draftBody {
		crossEdit[k] = v
	}
	crossEdit["lesson_id"] = lessonB
	crossEdit["revision"] = 1
	call("PUT", choicePath, tokens["ch_teacher"], crossEdit, 400)
	call("PUT", choicePath, tokens["ch_teacher_other"], map[string]any{
		"type": "single_choice", "title": "越权", "prompt_md": "x", "options": []string{"a", "b"},
		"correct": []int{0}, "max_score": 10, "lesson_id": lessonA, "is_visible": true, "revision": 1,
	}, 403)

	// Publish choice (rev 2): student sees prompt/options WITHOUT explanation/correct, guest sees no choices.
	pubBody := map[string]any{}
	for k, v := range draftBody {
		pubBody[k] = v
	}
	pubBody["is_visible"] = true
	pubBody["course_revision"] = 2
	pubBody["revision"] = 1
	call("PUT", choicePath, tokens["ch_ta"], pubBody, 200)

	guestCourse := call("GET", baseA, "", nil, 200)
	if bytes.Contains(guestCourse, []byte("草稿选择题")) || bytes.Contains(guestCourse, []byte("机密解析原文")) {
		t.Fatalf("choice leaked to anonymous guest: %s", guestCourse)
	}
	stuCourse = call("GET", baseA, tokens["ch_stu"], nil, 200)
	if !bytes.Contains(stuCourse, []byte("草稿选择题")) || bytes.Contains(stuCourse, []byte("机密解析原文")) || bytes.Contains(stuCourse, []byte(`"correct"`)) {
		t.Fatalf("published choice isolation mismatch: %s", stuCourse)
	}

	// 4. Unpublishing parent lesson immediately blocks choice submission; republishing restores it.
	call("PUT", fmt.Sprintf("%s/lessons/%d", baseA, lessonA), tokens["ch_ta"], map[string]any{
		"title": "A 课时", "content_type": "markdown", "content_md": "# A", "revision": 1, "is_visible": false, "course_revision": 3,
	}, 200)
	call("POST", choicePath+"/submissions", tokens["ch_stu"], map[string]any{"answer": []int{0}, "revision": 2}, 403)
	call("PUT", fmt.Sprintf("%s/lessons/%d", baseA, lessonA), tokens["ch_ta"], map[string]any{
		"title": "A 课时", "content_type": "markdown", "content_md": "# A", "revision": 2, "is_visible": true, "course_revision": 4,
	}, 200)

	// 5. Concurrent edit (rev 2 -> rev 3) vs student submit (rev 2):
	// submit must either succeed cleanly against rev 2 snapshot OR get 409 conflict.
	editV3 := map[string]any{}
	for k, v := range pubBody {
		editV3[k] = v
	}
	editV3["revision"] = 2
	editV3["correct"] = []int{1}
	editV3["explanation_md"] = "第三版解析"

	start := make(chan struct{})
	var wg sync.WaitGroup
	var editResp, submitResp *httptest.ResponseRecorder
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		b, _ := json.Marshal(editV3)
		editResp = raw("PUT", choicePath, tokens["ch_teacher"], bytes.NewReader(b))
	}()
	go func() {
		defer wg.Done()
		<-start
		b, _ := json.Marshal(map[string]any{"answer": []int{0}, "revision": 2})
		submitResp = raw("POST", choicePath+"/submissions", tokens["ch_stu"], bytes.NewReader(b))
	}()
	close(start)
	wg.Wait()

	if editResp.Code != 200 {
		t.Fatalf("concurrent edit failed: %d %s", editResp.Code, editResp.Body.String())
	}
	switch submitResp.Code {
	case 409:
		// Edit committed before submit -> stale version rejected cleanly.
	case 201:
		// Submit acquired FOR SHARE before edit -> must carry v2 score (10) and v2 explanation, never v3!
		var res struct {
			Data struct {
				Revision    int     `json:"revision"`
				Score       float64 `json:"score"`
				Explanation string  `json:"explanation_md"`
			}
		}
		if err := json.Unmarshal(submitResp.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if res.Data.Revision != 2 || res.Data.Score != 10 || res.Data.Explanation != "机密解析原文" {
			t.Fatalf("mixed version snapshot during concurrent edit/submit: %+v", res.Data)
		}
	default:
		t.Fatalf("unexpected concurrent submit status %d: %s", submitResp.Code, submitResp.Body.String())
	}

	// Submit two v3 attempts and verify cursor pagination (?before=) and invalid cursor 400.
	firstID := mustID(call("POST", choicePath+"/submissions", tokens["ch_stu"], map[string]any{"answer": []int{0}, "revision": 3}, 201))
	secondID := mustID(call("POST", choicePath+"/submissions", tokens["ch_stu"], map[string]any{"answer": []int{1}, "revision": 3}, 201))
	call("GET", choicePath+"/choice-attempts?before=0", tokens["ch_stu"], nil, 400)
	call("GET", choicePath+"/choice-attempts?before=abc", tokens["ch_stu"], nil, 400)
	var older []struct{ ID int64 }
	if err := json.Unmarshal(call("GET", fmt.Sprintf("%s/choice-attempts?before=%d", choicePath, secondID), tokens["ch_stu"], nil, 200), &older); err != nil {
		t.Fatal(err)
	}
	if len(older) == 0 || older[0].ID != firstID {
		t.Fatalf("expected cursor before=%d to start at %d, got %+v", secondID, firstID, older)
	}

	// A teacher's practice attempts share the same per-account budget across requests.
	answer := map[string]any{"answer": []int{1}, "revision": 3}
	for range 30 {
		call("POST", choicePath+"/submissions", tokens["ch_teacher"], answer, 201)
	}
	call("POST", choicePath+"/submissions", tokens["ch_teacher"], answer, 429)
	call("POST", choicePath+"/submissions", tokens["ch_stu"], answer, 201)

	var trialCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM exercise_submissions WHERE user_id=$1 AND choice_result IS NOT NULL AND is_trial`, userIDs["ch_teacher"]).Scan(&trialCount); err != nil || trialCount < 30 {
		t.Fatalf("teacher submissions marked as trials: %d, %v", trialCount, err)
	}
	// 6. Member revocation immediately blocks both new submissions and previous answers.
	call("DELETE", fmt.Sprintf("%s/members/%d", baseA, userIDs["ch_stu"]), tokens["ch_teacher"], nil, 200)
	call("POST", choicePath+"/submissions", tokens["ch_stu"], map[string]any{"answer": []int{1}, "revision": 3}, 403)

	call("GET", choicePath+"/choice-attempts", tokens["ch_stu"], nil, 404)
	call("GET", fmt.Sprintf("%s/choice-attempts?before=%d", choicePath, secondID), tokens["ch_stu"], nil, 404)

	// 7. Demo revision 2 idempotency: repeated demo.Install preserves teacher edits and avoids duplicates.
	if err := demo.Install(ctx, db, "ch_demo_owner"); err != nil {
		t.Fatalf("first demo.Install: %v", err)
	}
	var demoCount int
	var demoChoiceID int64
	if err := db.QueryRowContext(ctx, `SELECT count(*), min(e.id) FROM exercises e JOIN courses c ON c.id=e.course_id
		WHERE c.slug='eduoj-guide' AND e.type<>'programming'`).Scan(&demoCount, &demoChoiceID); err != nil {
		t.Fatal(err)
	}
	if demoCount != 2 {
		t.Fatalf("expected 2 demo choices after first install, got %d", demoCount)
	}
	if _, err := db.ExecContext(ctx, `UPDATE exercises SET title='教师自定义标题' WHERE id=$1`, demoChoiceID); err != nil {
		t.Fatal(err)
	}
	if err := demo.Install(ctx, db, "ch_demo_owner"); err != nil {
		t.Fatalf("second demo.Install: %v", err)
	}
	var afterCount int
	var keptTitle string
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM exercises e JOIN courses c ON c.id=e.course_id
		WHERE c.slug='eduoj-guide' AND e.type<>'programming'`).Scan(&afterCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT title FROM exercises WHERE id=$1`, demoChoiceID).Scan(&keptTitle); err != nil {
		t.Fatal(err)
	}
	if afterCount != 2 || keptTitle != "教师自定义标题" {
		t.Fatalf("demo idempotency failed: count=%d title=%q", afterCount, keptTitle)
	}
}
