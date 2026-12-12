package classroomapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"eduoj.local/backend/internal/teaching"
)

// A separate course in the isolated Batch 2 fixture, with real logins and API calls.
func verifyVisibility(t *testing.T, db *sql.DB, tokens map[string]string, call func(string, string, string, any, int) json.RawMessage) {
	ctx := context.Background()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	id := func(raw json.RawMessage) int64 {
		var v struct{ ID int64 }
		must(json.Unmarshal(raw, &v))
		if v.ID == 0 {
			t.Fatal(string(raw))
		}
		return v.ID
	}
	denyFields := func(raw json.RawMessage, fields ...string) {
		t.Helper()
		for _, term := range fields {
			if strings.Contains(string(raw), term) {
				t.Fatalf("leaked %s: %s", term, raw)
			}
		}
	}
	teacher, ta, student := tokens["b2_t1"], tokens["b2_ta"], tokens["b2_stu1"]
	course := id(call("POST", "/courses", tokens["b2_admin"], map[string]string{"slug": "layers", "teacher": "b2_t1", "title": "Layers", "visibility": "public"}, 201))
	base := fmt.Sprintf("/courses/%d", course)
	call("PUT", base+"/members", teacher, map[string]string{"login": "b2_ta", "role": "ta"}, 200)
	call("POST", base+"/students", ta, map[string]string{"login": "b2_stu1"}, 201)
	chBody := map[string]any{"title": "private-chapter", "is_free_preview": true}
	chapter := id(call("POST", base+"/chapters", ta, chBody, 200))
	chPath := fmt.Sprintf("%s/chapters/%d", base, chapter)
	lBody := map[string]any{"title": "private-lesson", "content_md": "private-body", "is_visible": true, "asset_visible": true, "chapter_id": chapter}
	lesson := id(call("POST", base+"/lessons", ta, lBody, 201))
	lessonPath := fmt.Sprintf("%s/lessons/%d", base, lesson)
	choice := map[string]any{"lesson_id": lesson, "title": "private-choice", "prompt_md": "secret-question", "type": "single_choice", "max_score": 10, "options": []string{"secret-option", "no"}, "correct": []int{0}, "explanation_md": "secret-solution", "is_visible": true}
	qid := id(call("POST", base+"/exercises", ta, choice, 201))
	qpath := fmt.Sprintf("/exercises/%d", qid)
	var prog int64
	must(db.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_visible,purpose)
 VALUES($1,$2,'private-program','secret-prompt',100,true,'graded') RETURNING id`, course, lesson).Scan(&prog))
	_, err := db.ExecContext(ctx, `INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb) VALUES($1,1000,128)`, prog)
	must(err)
	_, err = db.ExecContext(ctx, `INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,is_public,note,input_bytes,output_bytes)
 VALUES($1,1,1,'in','out',true,'secret-note',1,1)`, prog)
	must(err)
	path := fmt.Sprintf("/exercises/%d", prog)
	answer := map[string]any{"answer": []int{0}, "revision": 1}
	code := map[string]string{"source_code": "print(123)", "language": "python3"}
	trial := id(call("POST", qpath+"/submissions", ta, answer, 201))
	call("POST", path+"/submissions", teacher, code, 201)
	var count int
	must(db.QueryRowContext(ctx, "SELECT count(*) FROM exercise_submissions WHERE course_id=$1 AND is_trial", course).Scan(&count))
	if trial == 0 || count != 2 {
		t.Fatal("missing trial markers")
	}
	call("POST", qpath+"/submissions", student, answer, 403)
	call("GET", path+"/testcases", student, nil, 403)
	call("PATCH", base+"/learning-access", teacher, map[string]any{"revision": 1, "learning_open": true}, 200)
	denyFields(call("GET", base, student, nil, 200), "private-", "secret-")
	preview := base + "?view=student"
	for _, denied := range []string{"", student, tokens["b2_t2"]} {
		call("GET", preview, denied, nil, 404)
	}
	denyFields(call("GET", preview, ta, nil, 200), "private-", "secret-")
	chBody["is_visible"] = true
	chBody["course_revision"] = 2
	var saved struct {
		Revision int64 `json:"course_revision"`
	}
	must(json.Unmarshal(call("PUT", chPath, ta, chBody, 200), &saved))
	if saved.Revision != 3 {
		t.Fatal("expected course revision 3")
	}
	call("PUT", chPath, ta, chBody, 409)
	guest := call("GET", base, "", nil, 200)
	if !strings.Contains(string(guest), "private-body") {
		t.Fatal("chapter preview missing")
	}
	denyFields(guest, "secret-question", "private-program")
	call("GET", path+"/testcases", student, nil, 200)
	lBody["asset_visible"] = false
	lBody["revision"] = 1
	lBody["course_revision"] = 3
	call("PUT", lessonPath, ta, lBody, 200)
	visible := call("GET", base, student, nil, 200)
	denyFields(visible, "private-body")
	for _, staff := range []string{teacher, ta, tokens["b2_admin"]} {
		projected := call("GET", preview, staff, nil, 200)
		if string(projected) != string(visible) {
			t.Fatalf("student projection differs: %s vs %s", projected, visible)
		}
		denyFields(projected, "secret-solution", "correct", "private-body")
	}
	if !strings.Contains(string(visible), "secret-question") {
		t.Fatal("material hiding blocked sibling exercise")
	}
	sid := id(call("POST", qpath+"/submissions", student, answer, 201))
	var submitted struct {
		ID  int64 `json:"submission_id"`
		Run int64 `json:"run_id"`
	}
	must(json.Unmarshal(call("POST", path+"/submissions", student, code, 201), &submitted))
	claim, ok, err := teaching.ClaimRun(ctx, db, submitted.Run, "qa")
	must(err)
	if !ok {
		t.Fatal("claim failed")
	}
	wrote, err := teaching.FinishRun(ctx, db, claim, []teaching.CaseResult{{Number: 1, Status: "AC"}})
	must(err)
	if !wrote {
		t.Fatal("finish failed")
	}
	detail := fmt.Sprintf("/submissions/%d", submitted.ID)
	if !strings.Contains(string(call("GET", detail, student, nil, 200)), "secret-note") {
		t.Fatal("missing visible note")
	}
	checkHistory := func() {
		for _, url := range []string{qpath + "/choice-attempts", fmt.Sprintf("/submissions/%d", sid), detail, detail + "/runs", base + "/my-submissions"} {
			raw := call("GET", url, student, nil, 200)
			denyFields(raw, "secret-", "private-", "compile_output", "case_no", "prompt_md", "explanation_md", "answer", "options", "judge_node")
			if strings.HasPrefix(url, detail) && (!strings.Contains(string(raw), "print(123)") || !strings.Contains(string(raw), `"cases":[]`)) {
				t.Fatalf("bad restricted history %s", raw)
			}
		}
	}
	chBody["course_revision"] = 4
	chBody["is_visible"] = false
	// An audit failure must roll back the entire visibility edit, including its revision.
	_, err = db.ExecContext(ctx, `ALTER TABLE audit_logs ADD CONSTRAINT qa_audit_failure CHECK(action<>'content.visibility') NOT VALID`)
	must(err)
	call("PUT", chPath, ta, chBody, 503)
	_, err = db.ExecContext(ctx, "ALTER TABLE audit_logs DROP CONSTRAINT qa_audit_failure")
	must(err)
	if !strings.Contains(string(call("GET", base, student, nil, 200)), "secret-question") {
		t.Fatal("failed audit left a partial visibility edit")
	}
	call("PUT", chPath, ta, chBody, 200)
	checkHistory()
	call("GET", path+"/testcases", student, nil, 403)
	call("POST", path+"/submissions", student, code, 403)
	call("GET", detail, tokens["b2_stu2"], nil, 404)
	call("PATCH", path+"/visibility", student, map[string]any{"is_visible": false, "course_revision": 5}, 403)
	chBody["course_revision"] = 5
	chBody["is_visible"] = true
	call("PUT", chPath, ta, chBody, 200)
	// Deterministically place a stale submission behind a course write.
	var studentID int64
	must(db.QueryRow("SELECT id FROM users WHERE username='b2_stu1'").Scan(&studentID))
	raceCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := db.BeginTx(raceCtx, nil)
	must(err)
	defer tx.Rollback()
	_, err = tx.ExecContext(raceCtx, "SELECT id FROM courses WHERE id=$1 FOR UPDATE", course)
	must(err)
	_, err = tx.ExecContext(raceCtx, "UPDATE chapters SET is_visible=false WHERE id=$1", chapter)
	must(err)
	result := make(chan error, 1)
	go func() { _, _, err := teaching.Submit(raceCtx, db, studentID, prog, "print(0)"); result <- err }()
	for {
		var waiting bool
		must(tx.QueryRowContext(raceCtx, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pg_backend_pid()=ANY(pg_blocking_pids(pid)))").Scan(&waiting))
		if waiting {
			break
		}
		select {
		case e := <-result:
			t.Fatalf("submission did not wait: %v", e)
		case <-raceCtx.Done():
			t.Fatal("submission did not block")
		case <-time.After(10 * time.Millisecond):
		}
		_, err = tx.ExecContext(raceCtx, "SELECT pg_stat_clear_snapshot()")
		must(err)
	}
	must(tx.Commit())
	if e := <-result; !errors.Is(e, teaching.ErrUnavailable) {
		t.Fatalf("stale submission: %v", e)
	}
	_, err = db.Exec("UPDATE chapters SET is_visible=true WHERE id=$1", chapter)
	must(err)
	must(db.QueryRow("SELECT count(*) FROM exercise_submissions WHERE course_id=$1 AND user_id=$2", course, studentID).Scan(&count))
	if count != 2 {
		t.Fatal("stale submission stored")
	}
	call("PATCH", path+"/visibility", ta, map[string]any{"is_visible": false, "course_revision": 6}, 200)
	call("PATCH", path+"/visibility", ta, map[string]any{"is_visible": true, "course_revision": 6}, 409)
	var recorded bool
	must(db.QueryRowContext(ctx, `SELECT (meta_json->'before'->$2::text->>'counted')='true' AND (meta_json->'after'->$2::text->>'counted')='false'
 FROM audit_logs WHERE course_id=$1 AND course_revision=5`, course, fmt.Sprint(prog)).Scan(&recorded))
	if !recorded {
		t.Fatal("expected grade audit")
	}
	call("PATCH", base+"/learning-access", teacher, map[string]any{"revision": 7, "learning_open": false}, 200)
	checkHistory()
	call("PATCH", path+"/visibility", ta, map[string]any{"is_visible": true, "course_revision": 8}, 200)
	checkHistory()
	denyFields(call("GET", preview, teacher, nil, 200), "private-", "secret-")
	review := call("GET", base+"/submissions", ta, nil, 200)
	for _, flag := range []string{`"is_trial":true`, `"is_trial":false`} {
		if !strings.Contains(string(review), flag) {
			t.Fatalf("missing trial metadata %s", review)
		}
	}
	grades := call("GET", base+"/gradebook", student, nil, 200)
	denyFields(grades, "private-")
	if !strings.Contains(string(grades), "已关闭的习题") {
		t.Fatalf("missing redacted grades %s", grades)
	}
	call("POST", base+"/archive", teacher, map[string]any{"revision": 9}, 200)
	call("POST", qpath+"/submissions", ta, answer, 403)
}
