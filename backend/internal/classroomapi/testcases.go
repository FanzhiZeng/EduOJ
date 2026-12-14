package classroomapi

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"eduoj.local/backend/internal/storage"
)

// The same visibility rule guards listing, preview and both download modes.
const exerciseAccess = ` FROM exercises b LEFT JOIN exercise_access_v14 e ON e.id=b.id
 LEFT JOIN courses c ON c.id=e.course_id
 LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
 WHERE (b.bank_owner_id=$1 OR (c.id IS NOT NULL AND c.deleted_at IS NULL AND ($2='admin' OR m.role IN ('teacher','ta')
 OR (m.role='student' AND c.learning_open AND e.effective_visible)))) `

const visibleExercises = "WITH visible AS (SELECT b.id, (b.bank_owner_id=$1 OR $2='admin' OR m.role IN ('teacher','ta')) AS staff" + exerciseAccess + ") "
const caseAccess = ` FROM oj_testcases t
 JOIN oj_problems p ON p.exercise_id=t.exercise_id AND p.testcase_version=t.testcase_version
 JOIN visible ON visible.id=t.exercise_id
 WHERE (visible.staff OR t.is_public) `

type caseMetadata struct {
	ID          int64  `json:"id"`
	Number      int    `json:"case_no"`
	Public      bool   `json:"is_public"`
	Note        string `json:"note,omitempty"`
	InputBytes  int64  `json:"input_bytes"`
	OutputBytes int64  `json:"output_bytes"`
}

func caseError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 403, "当前账号无法访问该测试点")
		return
	}
	managementError(w, err)
}
func (s *Server) listCases(w http.ResponseWriter, r *http.Request, u user) {
	if u.ID == 0 {
		fail(w, 403, "请先选课")
		return
	}
	rows, err := s.DB.QueryContext(r.Context(), visibleExercises+`SELECT t.id,t.case_no,t.is_public,
 CASE WHEN visible.staff THEN t.note ELSE '' END,
 t.input_rel_path,t.output_rel_path,t.input_bytes,t.output_bytes`+caseAccess+" AND t.exercise_id=$3 ORDER BY t.case_no", u.ID, u.GlobalRole, id(r))
	if err != nil {
		caseError(w, err)
		return
	}
	defer rows.Close()
	cases := []caseMetadata{}
	for rows.Next() {
		var v caseMetadata
		var in, out string
		var inputSize, outputSize sql.NullInt64
		if err = rows.Scan(&v.ID, &v.Number, &v.Public, &v.Note, &in, &out, &inputSize, &outputSize); err != nil {
			caseError(w, err)
			return
		}
		if v.InputBytes, err = s.caseSize(in, inputSize); err != nil {
			caseError(w, err)
			return
		}
		if v.OutputBytes, err = s.caseSize(out, outputSize); err != nil {
			caseError(w, err)
			return
		}
		cases = append(cases, v)
	}
	if err = rows.Err(); err != nil {
		caseError(w, err)
		return
	}
	if len(cases) == 0 {
		var allowed bool
		err = s.DB.QueryRowContext(r.Context(), "SELECT EXISTS (SELECT 1"+exerciseAccess+" AND b.id=$3)", u.ID, u.GlobalRole, id(r)).Scan(&allowed)
		if err != nil {
			caseError(w, err)
			return
		}
		if !allowed {
			caseError(w, sql.ErrNoRows)
			return
		}
	}
	reply(w, 200, cases)
}

func (s *Server) caseFile(name string) (*os.File, error) {
	if s.CaseDirectory == "" || !fs.ValidPath(name) || name == "." {
		return nil, fs.ErrInvalid
	}
	rel, err := filepath.Localize(name)
	if err != nil {
		return nil, err
	}
	return os.OpenInRoot(s.CaseDirectory, rel)
}
func (s *Server) caseSize(name string, size sql.NullInt64) (int64, error) {
	if size.Valid {
		return size.Int64, nil
	} // Legacy demo metadata predates stored sizes.
	f, err := s.caseFile(name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return stat.Size(), nil
}

type previewPart struct {
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
	Bytes     int64  `json:"bytes"`
}

func (s *Server) previewPart(name string) (previewPart, error) {
	var v previewPart
	f, err := s.caseFile(name)
	if err != nil {
		return v, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return v, err
	}
	v.Bytes = stat.Size()
	const limit = 4000
	b, err := io.ReadAll(io.LimitReader(f, limit*utf8.UTFMax))
	if err != nil {
		return v, err
	}
	end := 0
	for n := 0; n < limit && end < len(b); n++ {
		r, size := utf8.DecodeRune(b[end:])
		if r == utf8.RuneError && size == 1 {
			return v, fs.ErrInvalid
		}
		end += size
	}
	v.Text = string(b[:end])
	v.Truncated = int64(end) < v.Bytes
	return v, nil
}
func (s *Server) caseContent(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	var n int
	var in, out string
	err := s.DB.QueryRowContext(r.Context(), visibleExercises+"SELECT t.case_no,t.input_rel_path,t.output_rel_path"+caseAccess+" AND t.id=$3", u.ID, u.GlobalRole, id(r)).Scan(&n, &in, &out)
	if err != nil {
		caseError(w, err)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/preview") {
		input, err := s.previewPart(in)
		if err != nil {
			caseError(w, err)
			return
		}
		output, err := s.previewPart(out)
		if err != nil {
			caseError(w, err)
			return
		}
		reply(w, 200, map[string]previewPart{"input": input, "output": output})
		return
	}
	part := r.URL.Query().Get("part")
	name := in
	switch part {
	case "out":
		name = out
	case "in":
	default:
		fail(w, 400, "请选择输入或输出文件")
		return
	}
	// Only canonical paths created by the demo seeder or the importer enter the internal redirect.
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\%?#\r\n") || name == "." {
		caseError(w, fs.ErrInvalid)
		return
	}
	filename := fmt.Sprintf("case_%d.%s", n, part)
	if s.FileServeMode == "x-accel" {
		w.Header().Del("Cache-Control") // supplied by the internal Nginx location
		w.Header().Set("Content-Disposition", "attachment; filename="+filename)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Accel-Redirect", "/internal_testcases/"+name)
		w.WriteHeader(200)
		return
	}
	f, err := s.caseFile(name)
	if err != nil {
		caseError(w, err)
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		caseError(w, err)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, filename, stat.ModTime(), f)
}
func (s *Server) editCase(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Public *bool   `json:"is_public"`
		Note   *string `json:"note"`
	}
	if !read(w, r, &b) {
		return
	}
	if b.Public == nil && b.Note == nil || b.Note != nil && (strings.ContainsRune(*b.Note, 0) || utf8.RuneCountInString(*b.Note) > 2000) {
		fail(w, 400, "请提供有效的公开状态或备注（最多 2000 字）")
		return
	}
	ctx := r.Context()
	var course, exercise int64
	err := s.DB.QueryRowContext(ctx, `SELECT coalesce(e.course_id,0),e.id FROM oj_testcases t JOIN exercises e ON e.id=t.exercise_id WHERE t.id=$1`, id(r)).Scan(&course, &exercise)
	if err != nil {
		caseError(w, err)
		return
	}
	tx, err := problemTx(ctx, s.DB, u, course, exercise)
	if err != nil {
		caseError(w, err)
		return
	}
	defer tx.Rollback()
	var previous bool
	var previousNote string
	err = tx.QueryRowContext(ctx, `SELECT t.is_public,t.note FROM oj_testcases t JOIN oj_problems p ON p.exercise_id=t.exercise_id AND p.testcase_version=t.testcase_version WHERE t.id=$1 FOR UPDATE OF t`, id(r)).Scan(&previous, &previousNote)
	visibilityChanged := b.Public != nil && previous != *b.Public
	noteChanged := b.Note != nil && previousNote != *b.Note
	if err == nil && (visibilityChanged || noteChanged) {
		_, err = tx.ExecContext(ctx, `UPDATE oj_testcases SET is_public=COALESCE($2,is_public),note=COALESCE($3,note) WHERE id=$1`, id(r), b.Public, b.Note)
	}
	if err == nil && visibilityChanged {
		_, err = tx.ExecContext(ctx, "INSERT INTO testcase_visibility_changes(testcase_id,actor_id,is_public) VALUES($1,$2,$3)", id(r), u.ID, *b.Public)
	}
	if err == nil && noteChanged {
		err = recordEvent(ctx, tx, u.ID, "testcase.note", course, "testcase", id(r))
	}
	if err == nil && course == 0 && (visibilityChanged || noteChanged) {
		err = touchBank(ctx, tx, exercise)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		caseError(w, err)
		return
	}
	reply(w, 200, nil)
}

func (s *Server) importCases(w http.ResponseWriter, r *http.Request, u user) {
	ctx := r.Context()
	exercise := id(r)
	var course int64
	var version int
	err := s.DB.QueryRowContext(ctx, `SELECT coalesce(e.course_id,0),p.testcase_version FROM exercises e JOIN oj_problems p ON p.exercise_id=e.id WHERE e.id=$1 AND e.bank_version_id IS NULL`, exercise).Scan(&course, &version)
	if err != nil {
		caseError(w, err)
		return
	}
	tx, err := problemTx(ctx, s.DB, u, course, exercise)
	if err != nil {
		caseError(w, err)
		return
	}
	tx.Rollback()
	if r.URL.Query().Has("version") {
		expected, valid := pageNumber(r.URL.Query(), "version", 0, 2147483647)
		if !valid || expected != version {
			fail(w, 409, "测试集已更新，请先刷新查看新版本")
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, storage.MaxCaseArchive)
	bundle, err := storage.ReadCaseBundle(s.CaseDirectory, r.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			fail(w, 413, "测试集 ZIP 最大 50 MiB")
		case errors.Is(err, storage.ErrCaseBundle):
			fail(w, 400, err.Error())
		default:
			caseError(w, err)
		}
		return
	}
	keep := false
	defer func() {
		if !keep {
			bundle.Discard()
		}
	}()
	tx, err = problemTx(ctx, s.DB, u, course, exercise)
	if err != nil {
		caseError(w, err)
		return
	}
	defer tx.Rollback()
	var next int
	err = tx.QueryRowContext(ctx, `UPDATE oj_problems SET testcase_version=testcase_version+1 WHERE exercise_id=$1 AND testcase_version=$2 RETURNING testcase_version`, exercise, version).Scan(&next)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "测试集已更新，请先刷新查看新版本")
		return
	}
	if err == nil {
		inputs, outputs := make([]int64, bundle.Count), make([]int64, bundle.Count)
		for i := range inputs {
			inputs[i] = bundle.Sizes[fmt.Sprintf("%d.in", i+1)]
			outputs[i] = bundle.Sizes[fmt.Sprintf("%d.out", i+1)]
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes)
   SELECT $1,$2,n,$3::text||'/'||n||'.in',$3::text||'/'||n||'.out',ins,outs FROM unnest($4::bigint[],$5::bigint[]) WITH ORDINALITY AS files(ins,outs,n)`, exercise, next, bundle.Relative, inputs, outputs)
	}
	if err != nil {
		caseError(w, err)
		return
	}
	if course == 0 {
		if err = touchBank(ctx, tx, exercise); err != nil {
			caseError(w, err)
			return
		}
	}
	if err = recordEvent(ctx, tx, u.ID, "testcase.import", course, "exercise", exercise); err != nil {
		caseError(w, err)
		return
	}
	// A lost commit acknowledgment cannot distinguish a rollback from a published version.
	err = tx.Commit()
	keep = !confirmedRollback(err)
	if err != nil {
		caseError(w, err)
		return
	}
	reply(w, 201, map[string]int{"version": next, "count": bundle.Count})
}
