package teaching

import (
	"context"
	"database/sql"
	"errors"
)

var ErrForbidden = errors.New("course role does not allow this action")

// Enrollment and access to learning materials are independent.
func Join(ctx context.Context, db *sql.DB, user, course int64) error {
	_, err := enroll(ctx, db, user, course, "")
	return err
}
func JoinByCode(ctx context.Context, db *sql.DB, user int64, code string) (int64, error) {
	if code == "" {
		return 0, ErrForbidden
	}
	return enroll(ctx, db, user, 0, code)
}
func enroll(ctx context.Context, db *sql.DB, user, course int64, code string) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var key int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM courses WHERE deleted_at IS NULL AND archived_at IS NULL
 AND (($1::bigint>0 AND id=$1 AND visibility='public' AND enrollment_mode='self')
 OR ($1=0 AND enrollment_mode='invite' AND join_code=$2)) FOR SHARE`, course, code).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrForbidden
	}
	if err != nil {
		return 0, err
	}
	var eligible bool
	err = tx.QueryRowContext(ctx, `WITH active AS (SELECT id FROM users WHERE id=$1 AND is_active),
 joined AS (INSERT INTO course_members(course_id,user_id,role) SELECT $2,id,'student' FROM active ON CONFLICT DO NOTHING RETURNING user_id,course_id),
 logged AS (INSERT INTO platform_events(actor_id,action,course_id,target_type,target_id)
 SELECT user_id,'course.join',course_id,'user',user_id FROM joined)
 SELECT EXISTS(SELECT 1 FROM active)`, user, key).Scan(&eligible)
	if err != nil {
		return 0, err
	}
	if !eligible {
		return 0, ErrForbidden
	}
	return key, tx.Commit()
}
