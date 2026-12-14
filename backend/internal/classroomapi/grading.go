package classroomapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

type gradingRequest struct {
	Purpose        string `json:"purpose"`
	Max            int64  `json:"max_score"`
	Revision       int64  `json:"revision"`
	CourseRevision int64  `json:"course_revision"`
	Reason         string `json:"reason"`
	Token          string `json:"preview_token"`
}

type rule struct {
	Purpose  string `json:"purpose"`
	Max      int64  `json:"max_score"`
	Included bool   `json:"included"`
}

type gradingImpact struct {
	Before         rule            `json:"before"`
	After          rule            `json:"after"`
	OldTotal       int64           `json:"old_max_total"`
	NewTotal       int64           `json:"new_max_total"`
	Visible        bool            `json:"effective_visible"`
	HasSubmissions bool            `json:"has_submissions"`
	Students       int             `json:"affected_students"`
	Examples       json.RawMessage `json:"examples"`
}

// Count enrolled formal respondents with an effective grade. Never return
// names, source code or trial records. Include every result in the preview
// fingerprint, even when it doesn't appear among the first three examples.
func (s *Server) gradingPreview(ctx context.Context, tx *sql.Tx, actor, course, key int64, b gradingRequest, impact *gradingImpact) (string, error) {
	var rest, impactCount int64
	var fingerprint string
	err := tx.QueryRowContext(ctx, `WITH marks AS (
 SELECT s.user_id,max(s.score_cents) AS old_score,
 max(eduoj_score_cents(s.earned,s.possible,$3)) AS new_score
 FROM submission_scores_v14 s
 JOIN course_members m ON m.course_id=s.course_id AND m.user_id=s.user_id AND m.role='student'
 JOIN users u ON u.id=m.user_id AND u.global_role<>'admin'
 WHERE s.course_id=$1 AND s.exercise_id=$2 AND s.is_trial=false GROUP BY s.user_id
 ), examples AS (SELECT * FROM marks ORDER BY user_id LIMIT 3)
 SELECT coalesce((SELECT sum(max_score) FROM exercise_access_v14 WHERE course_id=$1 AND id<>$2 AND effective_visible AND purpose='graded'),0),
 (SELECT count(*) FROM exercise_submissions WHERE exercise_id=$2),
 count(*),coalesce((SELECT jsonb_agg(jsonb_build_object('before',trim_scale(old_score/100.0),'after',trim_scale(new_score/100.0)) ORDER BY user_id) FROM examples),'[]'),
 coalesce(string_agg(user_id||':'||old_score||':'||new_score,',' ORDER BY user_id),'') FROM marks`, course, key, b.Max).Scan(&rest, &impactCount, &impact.Students, &impact.Examples, &fingerprint)
	if err != nil {
		return "", err
	}
	impact.HasSubmissions = impactCount > 0
	impact.OldTotal, impact.NewTotal = rest, rest
	if impact.Before.Included {
		impact.OldTotal += impact.Before.Max
	}
	if impact.After.Included {
		impact.NewTotal += impact.After.Max
	}
	mac := hmac.New(sha256.New, s.SigningKey)
	fmt.Fprintf(mac, "grading:%d:%d:%d:%d:%d:%d:%s:", actor, course, key, b.CourseRevision, b.Revision, impactCount, fingerprint)
	if err = json.NewEncoder(mac).Encode(impact); err != nil {
		return "", err
	}
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func (s *Server) grading(w http.ResponseWriter, r *http.Request, u user) {
	var b gradingRequest
	if !read(w, r, &b) {
		return
	}
	b.Reason = strings.TrimSpace(b.Reason)
	if (b.Purpose != "practice" && b.Purpose != "graded") || b.Max < 1 || b.Max > 100000 || b.Revision < 1 || b.CourseRevision < 1 || utf8.RuneCountInString(b.Reason) > 500 || strings.ContainsRune(b.Reason, 0) {
		fail(w, 400, "请检查用途、满分（1 至 100000）、版本和修改原因（最多 500 字）")
		return
	}
	ctx, key := r.Context(), id(r)
	var course int64
	if err := s.DB.QueryRowContext(ctx, "SELECT course_id FROM exercises WHERE id=$1 AND course_id IS NOT NULL", key).Scan(&course); err != nil {
		managementError(w, err)
		return
	}
	tx, err := staffTransaction(ctx, s.DB, u, course, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var impact gradingImpact
	var courseRev, rev int64
	var teacher bool
	err = tx.QueryRowContext(ctx, `SELECT c.revision,e.grading_rule_version,e.purpose,e.max_score,e.effective_visible,
 u.global_role='admin' OR EXISTS(SELECT 1 FROM course_members WHERE course_id=c.id AND user_id=$3 AND role='teacher')
 FROM exercise_access_v14 e JOIN courses c ON c.id=e.course_id JOIN users u ON u.id=$3
 WHERE c.id=$1 AND e.id=$2`, course, key, u.ID).Scan(&courseRev, &rev, &impact.Before.Purpose, &impact.Before.Max, &impact.Visible, &teacher)
	if err != nil {
		managementError(w, err)
		return
	}
	if !teacher && (impact.Before.Purpose != "practice" || b.Purpose != "practice") {
		fail(w, 403, "只有本课教师和管理员能切换用途或修改计分作业满分")
		return
	}
	if courseRev != b.CourseRevision || rev != b.Revision {
		fail(w, 409, "课程或题目已更新，请刷新课程后重新预览")
		return
	}
	if b.Purpose == impact.Before.Purpose && b.Max == impact.Before.Max {
		fail(w, 400, "用途和满分均未改变")
		return
	}
	impact.Before.Included = impact.Visible && impact.Before.Purpose == "graded"
	impact.After = rule{b.Purpose, b.Max, impact.Visible && b.Purpose == "graded"}
	if r.Method == http.MethodPatch {
		// New submissions and rejudges take course locks. Workers update the run
		// first, and the initial run already owns current_run_id. Wait for any
		// in-flight result before taking the next READ COMMITTED snapshot.
		if _, err = tx.ExecContext(ctx, `SELECT r.id FROM submission_judge_runs r
 JOIN exercise_submissions s ON s.id=r.submission_id
 WHERE s.exercise_id=$1 AND r.status IN ('Pending','Judging')
 ORDER BY r.id FOR UPDATE OF r`, key); err != nil {
			managementError(w, err)
			return
		}
	}
	token, err := s.gradingPreview(ctx, tx, u.ID, course, key, b, &impact)
	if err != nil {
		managementError(w, err)
		return
	}
	if r.Method == http.MethodPost {
		reply(w, 200, map[string]any{"impact": impact, "preview_token": token})
		return
	}
	if (impact.HasSubmissions || b.Token != "") && !hmac.Equal([]byte(token), []byte(b.Token)) {
		fail(w, 409, "预览缺失或成绩已变化，请重新预览")
		return
	}
	if impact.HasSubmissions && b.Reason == "" {
		fail(w, 400, "已有提交，请填写修改原因")
		return
	}
	meta, err := json.Marshal(impact)
	if err == nil {
		err = tx.QueryRowContext(ctx, `UPDATE exercises SET purpose=$2,max_score=$3,grading_rule_version=grading_rule_version+1
 WHERE id=$1 RETURNING grading_rule_version`, key, b.Purpose, b.Max).Scan(&rev)
	}
	if err == nil {
		err = tx.QueryRowContext(ctx, `WITH bumped AS (UPDATE courses SET revision=revision+1 WHERE id=$1 RETURNING id,revision)
 INSERT INTO audit_logs(actor_id,course_id,course_revision,action,target_type,target_id,meta_json)
 SELECT $2,id,revision,'exercise.grading','exercise',$3,$4::jsonb || jsonb_build_object('reason',$5::text,'revision',$6::bigint)
 FROM bumped RETURNING course_revision`, course, u.ID, key, json.RawMessage(meta), b.Reason, rev).Scan(&courseRev)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 200, map[string]any{"course_revision": courseRev, "revision": rev, "impact": impact})
}
