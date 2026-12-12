package teaching

import (
	"context"
	"database/sql"
	"errors"
)

var ErrForbidden = errors.New("course role does not allow this action")

// Publish makes the course, its lessons and exercises visible atomically.
// A course teacher or global administrator can publish a draft.
func Publish(ctx context.Context, db *sql.DB, user, course int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Wait for any concurrent role change before evaluating staff membership.
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM courses WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", course).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `UPDATE courses c SET status='published',learning_open=true
      WHERE c.id=$2 AND c.status IN ('draft','published') AND EXISTS
      (SELECT 1 FROM users u WHERE u.id=$1 AND u.is_active AND
       (u.global_role='admin' OR EXISTS
        (SELECT 1 FROM course_members m WHERE m.course_id=c.id AND m.user_id=u.id AND m.role='teacher')))
      RETURNING c.id`, user, course).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE lessons SET is_published=true,is_visible=true,asset_visible=true,revision=revision+1 WHERE course_id=$1 AND NOT is_published", id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE exercises SET is_published=true,is_visible=true WHERE course_id=$1", id); err != nil {
		return err
	}
	return tx.Commit()
}

// The two M2a demo courses use open enrollment. An existing teacher/TA role is preserved.
func Join(ctx context.Context, db *sql.DB, user, course int64) error {
	var available bool
	err := db.QueryRowContext(ctx, `WITH eligible AS (
      SELECT c.id AS course_id,u.id AS user_id FROM courses c,users u
      WHERE c.id=$2 AND c.status='published' AND c.visibility='public' AND c.join_code IS NULL AND u.id=$1 AND u.is_active
    ), enrollment AS (
      INSERT INTO course_members(course_id,user_id,role)
      SELECT course_id,user_id,'student' FROM eligible ON CONFLICT DO NOTHING
    ) SELECT EXISTS(SELECT 1 FROM eligible)`, user, course).Scan(&available)
	if err != nil {
		return err
	}
	if !available {
		return ErrForbidden
	}
	return nil
}
