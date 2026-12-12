// Package demo installs the two optional teaching courses in an operator-selected database.
package demo

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
)

//go:embed content/*.md testcases/python-add/v1/*
var Content embed.FS

// Install creates private, closed courses for an existing teacher. Re-running keeps existing
// lessons, membership and submissions. Later curriculum updates use new revisions.
func Install(ctx context.Context, db *sql.DB, username string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(10837292)"); err != nil {
		return err
	}
	var teacher int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE username=$1 AND is_active", username).Scan(&teacher); err != nil {
		return fmt.Errorf("select course owner: %w", err)
	}
	courses := []struct{ slug, title, lesson, file string }{
		{"eduoj-guide", "EduOJ 使用教学", "从选课到看成绩", "platform-01.md"},
		{"python-intro", "Python 语言入门", "读取两个整数", "python-01.md"},
	}
	for _, c := range courses {
		var course, lesson int64
		err = tx.QueryRowContext(ctx, "SELECT course_id FROM demo_course_revisions WHERE slug=$1 AND revision=1", c.slug).Scan(&course)
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return err
		}
		body, err := Content.ReadFile("content/" + c.file)
		if err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, "INSERT INTO courses(slug,title,created_by) VALUES ($1,$2,$3) RETURNING id", c.slug, c.title, teacher).Scan(&course); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO course_members(course_id,user_id,role) VALUES ($1,$2,'teacher')", course, teacher); err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, "INSERT INTO lessons(course_id,title,content_md) VALUES ($1,$2,$3) RETURNING id", course, c.lesson, string(body)).Scan(&lesson); err != nil {
			return err
		}
		if c.slug == "python-intro" {
			var exercise int64
			if err = tx.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score)
              VALUES ($1,$2,'两数之和','读取两行整数，每行一个。输出它们的和，末尾可以有一个换行。',100) RETURNING id`, course, lesson).Scan(&exercise); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb,samples_json)
              VALUES ($1,1000,64,$2)`, exercise, `[{"input":"1\n4\n","output":"5\n"}]`); err != nil {
				return err
			}
			for n := 1; n <= 4; n++ {
				path := fmt.Sprintf("python-add/v1/%d", n)
				if _, err = tx.ExecContext(ctx, `INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path)
                  VALUES ($1,1,$2,$3,$4)`, exercise, n, path+".in", path+".out"); err != nil {
					return err
				}
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO demo_course_revisions(slug,revision,course_id) VALUES ($1,1,$2)", c.slug, course); err != nil {
			return err
		}
	}
	// Revision two extends the guide once and preserves subsequent teacher edits.
	_, err = tx.ExecContext(ctx, `WITH guide AS (
	  SELECT c.id,(SELECT min(l.id) FROM lessons l WHERE l.course_id=c.id) AS lesson
	  FROM courses c JOIN demo_course_revisions d ON d.course_id=c.id AND d.revision=1
	  WHERE d.slug='eduoj-guide' AND c.deleted_at IS NULL AND c.status<>'archived' AND c.archived_at IS NULL
	), installed AS (
	  INSERT INTO demo_course_revisions(slug,revision,course_id)
	  SELECT 'eduoj-guide',2,id FROM guide WHERE lesson IS NOT NULL ON CONFLICT DO NOTHING RETURNING course_id
	)
	INSERT INTO exercises(course_id,lesson_id,title,type,prompt_md,max_score,choice_config,is_published)
	SELECT g.id,g.lesson,v.title,v.kind,v.prompt,10,v.config::jsonb,false
	FROM guide g JOIN installed i ON i.course_id=g.id CROSS JOIN (VALUES
	  ('在哪里查看本题最高分？','single_choice','同一道题作答两次后，在哪里可以看到自己的历史最高分？',
	  '{"options":["课程成绩簿","课程邀请码","集群状态页"],"correct":[0],"partial_credit":false,"explanation_md":"进入课程的**成绩簿**，找到自己的姓名和题目即可查看最高分。"}'),
	  ('公开测试点能怎样使用？','multiple_choice','教师公开一个测试点后，已选课学生可以执行哪些操作？',
	  '{"options":["按需查看限量预览","下载完整输入文件","直接修改预期输出"],"correct":[0,1],"partial_credit":true,"explanation_md":"展开编程题的**测试点**可以预览或下载。教师与助教负责维护原始数据。"}')
	) AS v(title,kind,prompt,config)`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
