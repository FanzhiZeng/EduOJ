package classroomapi

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

// One statement fixes the roster, publication state and effective grades to
// one PostgreSQL snapshot. Missing grades stay absent in the sparse score map.
const gradeReportSQL = `WITH access AS (
 SELECT c.id,c.revision,c.learning_open, COALESCE($3='admin' OR m.role IN ('teacher','ta'),false) AS staff
 FROM courses c LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
 WHERE c.id=$2 AND c.deleted_at IS NULL AND ($3='admin' OR m.role IN ('teacher','ta')
 OR m.role='student')
), roster AS (
 SELECT u.id,u.username,u.display_name FROM access a
 JOIN course_members m ON m.course_id=a.id AND m.role='student'
 JOIN users u ON u.id=m.user_id
 WHERE a.staff AND NOT $4::boolean AND u.global_role<>'admin'
 UNION ALL
 SELECT u.id,u.username,u.display_name FROM access a JOIN users u ON u.id=$1
 WHERE NOT a.staff OR $4
), tasks AS (
 SELECT e.id,CASE WHEN NOT a.staff AND NOT a.learning_open THEN '已关闭的习题' ELSE e.title END AS title,e.max_score,e.purpose,e.effective_visible, ch.sort_order AS chapter_order,ch.id AS chapter_id,l.sort_order AS lesson_order,l.id AS lesson_id
 FROM access a JOIN exercise_access_v14 e ON e.course_id=a.id JOIN lessons l ON l.id=e.lesson_id
 LEFT JOIN chapters ch ON ch.id=l.chapter_id
 WHERE e.effective_visible
), marks AS (
 SELECT g.user_id,jsonb_object_agg(g.exercise_id,jsonb_build_object('cents',g.score_cents,'passed',g.passed)) AS marks
 FROM exercise_grades_v14 g JOIN tasks t ON t.id=g.exercise_id JOIN roster r ON r.id=g.user_id CROSS JOIN access a
 WHERE g.course_id=$2 AND g.is_trial=(a.staff AND $4) GROUP BY g.user_id
)
SELECT a.staff AND NOT $4,a.staff AND $4,a.revision,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id,'title',title,'max_score',max_score,'purpose',purpose,
 'effective_visible',effective_visible,'included',purpose='graded' AND effective_visible,
 'excluded_reason',CASE WHEN purpose='practice' THEN 'practice' ELSE '' END)
 ORDER BY chapter_order NULLS FIRST,chapter_id,lesson_order,lesson_id,id) FROM tasks),'[]'),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('user_id',r.id,'username',r.username,'display_name',r.display_name,
 'marks',COALESCE(m.marks,'{}')) ORDER BY r.username,r.id) FROM roster r LEFT JOIN marks m ON m.user_id=r.id),'[]')
 FROM access a`

type gradeColumn struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Max      int64  `json:"max_score"`
	Purpose  string `json:"purpose"`
	Visible  bool   `json:"effective_visible"`
	Included bool   `json:"included"`
	Excluded string `json:"excluded_reason,omitempty"`
}

type gradeMark struct {
	Cents  int64 `json:"cents"`
	Passed bool  `json:"passed"`
}
type gradeRow struct {
	ID       int64             `json:"user_id"`
	Username string            `json:"username"`
	Display  string            `json:"display_name"`
	Scores   map[int64]float64 `json:"scores"`
	Total    float64           `json:"total"`
}
type gradeInput struct {
	gradeRow
	Marks map[int64]gradeMark `json:"marks"`
}
type gradeReport struct {
	Trial     bool              `json:"trial_view"`
	Revision  int64             `json:"course_revision"`
	Class     bool              `json:"class_view"`
	Exercises []gradeColumn     `json:"exercises"`
	Students  []gradeRow        `json:"rows"`
	Maximum   int64             `json:"max_total"`
	Average   *float64          `json:"average,omitempty"`
	Rates     map[int64]float64 `json:"pass_rates,omitempty"`
}

func (g *gradeReport) summarize(rows []gradeInput) {
	full := make(map[int64]int64)
	for _, col := range g.Exercises {
		if col.Included {
			g.Maximum += col.Max
		}
	}
	g.Students = make([]gradeRow, 0, len(rows))
	var sum int64
	for _, input := range rows {
		row := input.gradeRow
		row.Scores = make(map[int64]float64, len(input.Marks))
		var cents int64
		for _, col := range g.Exercises {
			mark, ok := input.Marks[col.ID]
			if !ok {
				continue
			}
			row.Scores[col.ID] = float64(mark.Cents) / 100
			if col.Included {
				cents += mark.Cents
			}
			if mark.Passed {
				full[col.ID]++
			}
		}
		row.Total = float64(cents) / 100
		sum += cents
		g.Students = append(g.Students, row)
	}
	n := int64(len(rows))
	if !g.Class || n == 0 || len(g.Exercises) == 0 {
		return
	}
	if g.Maximum > 0 {
		avg := float64((sum+n/2)/n) / 100
		g.Average = &avg
	}
	g.Rates = make(map[int64]float64)
	for _, col := range g.Exercises {
		g.Rates[col.ID] = float64((full[col.ID]*10000+n/2)/n) / 100
	}
}

func (s *Server) gradeMatrix(w http.ResponseWriter, r *http.Request, u user) {
	s.gradeReport(w, r, u, "matrix")
}
func (s *Server) gradeCSV(w http.ResponseWriter, r *http.Request, u user) {
	s.gradeReport(w, r, u, "csv")
}
func (s *Server) gradebook(w http.ResponseWriter, r *http.Request, u user) {
	s.gradeReport(w, r, u, "detail")
}
func (s *Server) gradeReport(w http.ResponseWriter, r *http.Request, u user, format string) {
	export := format == "csv"
	var inputs []gradeInput
	var report gradeReport
	var tasks, roster []byte
	err := s.DB.QueryRowContext(r.Context(), gradeReportSQL, u.ID, id(r), u.GlobalRole, !export && r.URL.Query().Get("scope") == "mine").Scan(&report.Class, &report.Trial, &report.Revision, &tasks, &roster)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "课程不存在或不可访问")
		return
	}
	if err != nil {
		fail(w, 503, "无法读取成绩簿")
		return
	}
	if export && !report.Class {
		fail(w, 403, "没有导出全班成绩的权限")
		return
	}
	if json.Unmarshal(tasks, &report.Exercises) != nil || json.Unmarshal(roster, &inputs) != nil {
		fail(w, 503, "成绩数据无效")
		return
	}
	report.summarize(inputs)
	if format == "detail" {
		entries := make([]map[string]any, 0)
		for _, row := range report.Students {
			for _, col := range report.Exercises {
				if score, ok := row.Scores[col.ID]; ok {
					entries = append(entries, map[string]any{"user_id": row.ID, "student": row.Display, "exercise_id": col.ID, "title": col.Title, "score": score, "max_score": col.Max, "purpose": col.Purpose, "included": col.Included, "effective_visible": col.Visible, "excluded_reason": col.Excluded})
				}
			}
		}
		reply(w, 200, entries)
		return
	}
	if !export {
		reply(w, 200, report)
		return
	}
	data, err := report.csv()
	if err != nil {
		fail(w, 503, "导出失败")
		return
	}
	if recordEvent(r.Context(), s.DB, u.ID, "grades.export", id(r), "course", id(r)) != nil {
		fail(w, 503, "导出暂不可用")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="eduoj-course-%d-grades.csv"`, id(r)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func csvLabel(v string) string {
	// CSV quoting alone does not prevent spreadsheet formula interpretation.
	v = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, v)
	if strings.IndexAny(strings.TrimSpace(v), "=+-@＝＋－＠") == 0 {
		return "'" + v
	}
	return v
}
func (g gradeReport) csv() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\uFEFF")
	out := csv.NewWriter(&buf)
	out.UseCRLF = true
	number := func(score float64) string { return strconv.FormatFloat(score, 'f', -1, 64) }
	header := []string{"用户名", "姓名"}
	for _, col := range g.Exercises {
		kind := "练习，不计入总分"
		if col.Included {
			kind = "计分作业"
		}
		header = append(header, fmt.Sprintf("#%d %s（%s，满分 %d）", col.ID, csvLabel(col.Title), kind, col.Max))
	}
	header = append(header, fmt.Sprintf("总分（满分 %d）", g.Maximum))
	if err := out.Write(header); err != nil {
		return nil, err
	}
	for _, row := range g.Students {
		line := []string{csvLabel(row.Username), csvLabel(row.Display)}
		for _, col := range g.Exercises {
			value := ""
			if score, ok := row.Scores[col.ID]; ok {
				value = number(score)
			}
			line = append(line, value)
		}
		if err := out.Write(append(line, number(row.Total))); err != nil {
			return nil, err
		}
	}
	if len(g.Rates) > 0 {
		avg, label := "", "尚无计分作业"
		if g.Average != nil {
			avg = number(*g.Average)
			label = "班级平均分见总分列"
		}
		summary := []string{"通过率（全部正确人数 / 全班在籍学生人数）", label}
		for _, col := range g.Exercises {
			summary = append(summary, number(g.Rates[col.ID])+"%")
		}
		if err := out.Write(append(summary, avg)); err != nil {
			return nil, err
		}
	}
	out.Flush()
	return buf.Bytes(), out.Error()
}
