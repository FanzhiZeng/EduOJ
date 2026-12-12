package classroomapi_test

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
)

// Reuse the post-rejudge fixture: 100/100 programming, 2.5/5 partial choice,
// a second student with a real zero, a staff trial and one hidden draft.
func verifyGrading(t *testing.T, db *sql.DB, call func(string, string, string, string, int) string) {
	t.Helper()
	const matrix = "/courses/1/gradebook/matrix"
	const plan = "/exercises/2/grading"
	const preview = plan + "/preview"
	const export = "/courses/1/gradebook.csv"
	check := func(body string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(body, part) {
				t.Fatalf("missing %s in %s", part, body)
			}
		}
	}
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	body := map[string]any{"revision": 1, "course_revision": 1, "purpose": "graded", "max_score": 11}
	request := func() string {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	show := func(url, who string) string {
		t.Helper()
		raw := call("POST", url+"/preview", who, request(), 200)
		var got struct {
			Data struct {
				Token string `json:"preview_token"`
			}
		}
		if err := json.Unmarshal([]byte(raw), &got); err != nil || got.Data.Token == "" {
			t.Fatal(raw)
		}
		body["preview_token"] = got.Data.Token
		return raw
	}
	for _, name := range []string{"assistant", "student", "outsider"} {
		call("POST", preview, name, request(), 403)
		call("PATCH", plan, name, request(), 403)
	}
	call("PATCH", plan, "teacher", request(), 409)
	check(show(plan, "teacher"), `"affected_students":2`, `"old_max_total":105`, `"new_max_total":111`, `"after":5.5`)
	call("PATCH", plan, "teacher", request(), 400)
	body["reason"] = "重设题目权重"
	body["max_score"] = 12
	call("PATCH", plan, "teacher", request(), 409)
	body["max_score"] = 11
	exec(`INSERT INTO exercise_submissions(course_id,exercise_id,user_id,choice_result,is_trial)
 VALUES(1,2,4,'{"score":0,"max_score":5,"status":"incorrect"}',false)`)
	call("PATCH", plan, "teacher", request(), 409)
	show(plan, "teacher")
	exec("ALTER TABLE audit_logs ADD CONSTRAINT reject_grading CHECK(action<>'exercise.grading') NOT VALID")
	call("PATCH", plan, "teacher", request(), 503)
	exec("ALTER TABLE audit_logs DROP CONSTRAINT reject_grading")
	check(call("GET", matrix, "student", "", 200), `"max_total":105`, `"total":102.5`)
	check(call("PATCH", plan, "teacher", request(), 200), `"course_revision":2`, `"revision":2`)
	call("PATCH", plan, "teacher", request(), 409)
	check(call("GET", matrix, "assistant", "", 200), `"average":52.75`, `"total":105.5`)
	check(call("GET", export, "assistant", "", 200), "student,student,100,5.5,105.5", "outsider,outsider,,0,0")
	check(call("GET", "/courses/1/gradebook", "student", "", 200), `"score":5.5`)
	var recorded bool
	if err := db.QueryRow(`SELECT actor_id=1 AND course_revision=2 AND meta_json->>'reason'='重设题目权重'
 AND meta_json->'before'->>'max_score'='5' AND meta_json->'after'->>'max_score'='11'
 FROM audit_logs WHERE action='exercise.grading' AND target_id=2`).Scan(&recorded); err != nil || !recorded {
		t.Fatal("audit", err)
	}
	body["revision"], body["course_revision"], body["purpose"] = 2, 2, "practice"
	call("PATCH", plan, "assistant", request(), 403)
	show(plan, "teacher")
	call("PATCH", plan, "teacher", request(), 200)
	check(call("GET", matrix, "teacher", "", 200), `"max_total":100`, `"average":50`, `"excluded_reason":"practice"`)
	check(call("GET", export, "assistant", "", 200), "练习，不计入总分", "student,student,100,5.5,100")
	body["revision"], body["course_revision"], body["max_score"] = 3, 3, 20
	call("PUT", "/exercises/2", "assistant", `{"title":"choice","prompt_md":"test","max_score":20,"lesson_id":1,"type":"single_choice","options":["a","b"],"correct":[0],"revision":3,"is_visible":true}`, 409)
	show(plan, "assistant")
	call("PATCH", plan, "assistant", request(), 200)
	body["revision"], body["course_revision"], body["purpose"] = 4, 4, "graded"
	call("POST", preview, "assistant", request(), 403)
	show(plan, "teacher")
	call("PATCH", plan, "teacher", request(), 200)
	check(call("GET", matrix, "student", "", 200), `"max_total":120`, `"total":110`)
	check(call("GET", matrix+"?scope=mine", "teacher", "", 200), `"total":20`, `"trial_view":true`)
	// A stale TA edit cannot change the maximum after promotion.
	call("PUT", "/exercises/2", "assistant", `{"title":"choice","prompt_md":"test","max_score":30,"lesson_id":1,"type":"single_choice","options":["a","b"],"correct":[0],"revision":4,"is_visible":true}`, 403)
	const prog = "/exercises/1/grading"
	body["revision"], body["course_revision"], body["max_score"] = 2, 5, 60
	check(show(prog, "teacher"), `"after":60`)
	call("PATCH", prog, "teacher", request(), 200)
	check(call("GET", matrix, "student", "", 200), `"max_total":80`, `"total":70`)
	check(call("GET", export, "teacher", "", 200), "student,student,60,10,70")
	check(call("GET", "/submissions/1/runs", "student", "", 200), `"score":100`)
	var original int
	if err := db.QueryRow("SELECT count(*) FROM exercise_submissions WHERE exercise_id=2 AND choice_result->>'max_score'='5'").Scan(&original); err != nil || original != 5 {
		t.Fatal("historical snapshots changed", original, err)
	}
	call("PATCH", "/exercises/2/visibility", "assistant", `{"course_revision":6,"is_visible":false}`, 200)
	check(call("GET", matrix, "student", "", 200), `"max_total":60`, `"total":60`)
	if strings.Contains(call("GET", export, "teacher", "", 200), "choice") {
		t.Fatal("hidden title in export")
	}
	call("PATCH", "/exercises/2/visibility", "assistant", `{"course_revision":7,"is_visible":true}`, 200)
	check(call("GET", export, "teacher", "", 200), "student,student,60,10,70")
	call("PATCH", "/courses/1/learning-access", "teacher", `{"revision":8,"learning_open":false}`, 200)
	check(call("GET", matrix, "student", "", 200), "已关闭的习题", `"max_total":80`, `"total":70`)
	check(call("GET", export, "teacher", "", 200), "student,student,60,10,70")
}
