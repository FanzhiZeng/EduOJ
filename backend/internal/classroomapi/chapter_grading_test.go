package classroomapi_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

func verifyChapterGrading(t *testing.T, db *sql.DB, call func(string, string, string, string, int) string) {
	var course, chapter int64
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.QueryRow("INSERT INTO courses(slug,title,created_by,learning_open) VALUES('grades','grades',1,true) RETURNING id").Scan(&course))
	_, err := db.Exec("INSERT INTO course_members VALUES($1,1,'teacher'),($1,2,'student'),($1,3,'ta'),($1,4,'student')", course)
	must(err)
	problem := func(title string, max int) int64 {
		var lesson, exercise int64
		must(db.QueryRow("INSERT INTO chapters(course_id,title,is_visible) VALUES($1,$2,true) RETURNING id", course, title).Scan(&chapter))
		must(db.QueryRow("INSERT INTO lessons(course_id,chapter_id,title,content_md,is_visible) VALUES($1,$2,'lesson','',true) RETURNING id", course, chapter).Scan(&lesson))
		must(db.QueryRow("INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_visible,purpose) VALUES($1,$2,$3,'', $4,true,'graded') RETURNING id", course, lesson, title, max).Scan(&exercise))
		_, err := db.Exec("INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb) VALUES($1,1000,128)", exercise)
		must(err)
		return exercise
	}
	attempt := func(exercise int64, passed, total, originalMax int) {
		var sid, rid int64
		must(db.QueryRow(`INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code,is_trial)
 VALUES($1,$2,2,'python3','print(1)',false) RETURNING id`, course, exercise).Scan(&sid))
		must(db.QueryRow(`INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,score,case_results_json,finished_at)
 SELECT $1,1,1,1000,128,$3,$4,'WA',round($4::int::numeric*$2::int/$3::int,2),
 jsonb_agg(jsonb_build_object('case_no',n,'status',CASE WHEN n<=$2 THEN 'AC' ELSE 'WA' END) ORDER BY n),now()
 FROM generate_series(1,$3::int) n RETURNING id`, sid, passed, total, originalMax).Scan(&rid))
		_, err := db.Exec("UPDATE exercise_submissions SET current_run_id=$2 WHERE id=$1", sid, rid)
		must(err)
	}
	first := problem("first", 60)
	attempt(first, 5, 6, 60)
	second := problem("second", 40)
	attempt(second, 3, 4, 40)
	base := fmt.Sprintf("/courses/%d", course)
	ch := fmt.Sprintf("%s/chapters/%d", base, chapter)
	check := func(body string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(body, part) {
				t.Fatalf("missing %s in %s", part, body)
			}
		}
	}
	verify := func(max, total int, columns string) {
		t.Helper()
		for _, who := range []string{"student", "assistant"} {
			raw := call("GET", base+"/gradebook/matrix", who, "", 200)
			check(raw, fmt.Sprintf(`"max_total":%d`, max), fmt.Sprintf(`"total":%d`, total))
			if who == "assistant" {
				check(raw, fmt.Sprintf(`"average":%d`, total/2))
			}
		}
		check(call("GET", base+"/gradebook.csv", "assistant", "", 200), "student,student,"+columns, fmt.Sprintf("总分（满分 %d）", max))
	}
	verify(100, 80, "50,30,80")
	call("PUT", ch, "assistant", `{"title":"second","is_visible":false,"course_revision":1}`, 200)
	verify(60, 50, "50,50")
	if strings.Contains(call("GET", base+"/gradebook", "student", "", 200), "second") {
		t.Fatal("hidden chapter in details")
	}
	call("PUT", ch, "assistant", `{"title":"second","is_visible":true,"course_revision":2}`, 200)
	verify(100, 80, "50,30,80")
	call("PATCH", base+"/learning-access", "teacher", `{"revision":3,"learning_open":false}`, 200)
	verify(100, 80, "50,30,80")
	// Historical 80/100 and 45/50: use the stronger ratio, even for a closed course.
	third := problem("old", 50)
	attempt(third, 8, 10, 100)
	attempt(third, 9, 10, 50)
	check(call("GET", base+"/gradebook.csv", "teacher", "", 200), "student,student,50,30,45,125")
	req := `{"purpose":"graded","max_score":200,"revision":1,"course_revision":4}`
	check(call("POST", fmt.Sprintf("/exercises/%d/grading/preview", third), "teacher", req, 200), `"after":180`, `"before":45`, `"new_max_total":300`)
}
