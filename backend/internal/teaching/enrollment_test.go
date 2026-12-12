package teaching_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"eduoj.local/backend/internal/teaching"
)

// Wait for a real row-lock conflict instead of depending on goroutine order.
func TestEnrollmentRechecksAfterSettingsChange(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_enrollment?host="+dir+"&user=eduoj_test")
	must(err)
	defer db.Close()
	must(teaching.Migrate(ctx, db))
	_, err = db.ExecContext(ctx, `INSERT INTO users(username,email,display_name,password_hash) VALUES
 ('teacher','t@example.invalid','t','disabled'),('student','s@example.invalid','s','disabled');
 INSERT INTO courses(slug,title,created_by,visibility,enrollment_mode) VALUES ('race','race',1,'public','self');
 INSERT INTO course_members VALUES (1,1,'teacher')`)
	must(err)
	race := func(change string, join func() error) {
		t.Helper()
		tx, e := db.BeginTx(ctx, nil)
		must(e)
		defer tx.Rollback()
		_, e = tx.ExecContext(ctx, change)
		must(e)
		reply := make(chan error, 1)
		go func() { reply <- join() }()
		for {
			var blocked bool
			must(tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pg_backend_pid()=ANY(pg_blocking_pids(pid)))").Scan(&blocked))
			if blocked {
				break
			}
			select {
			case err := <-reply:
				t.Fatalf("join did not wait for the settings transaction: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(10 * time.Millisecond):
			}
			_, e = tx.ExecContext(ctx, "SELECT pg_stat_clear_snapshot()")
			must(e)
		}
		must(tx.Commit())
		if err := <-reply; !errors.Is(err, teaching.ErrForbidden) {
			t.Fatalf("stale join not denied: %v", err)
		}
		var count int
		must(db.QueryRowContext(ctx, "SELECT count(*) FROM course_members WHERE user_id=2").Scan(&count))
		if count != 0 {
			t.Fatal("stale enrollment persisted")
		}
	}
	race("UPDATE courses SET enrollment_mode='manual' WHERE id=1", func() error { return teaching.Join(ctx, db, 2, 1) })
	_, err = db.ExecContext(ctx, "UPDATE courses SET enrollment_mode='invite',join_code='ABCDEFGH' WHERE id=1")
	must(err)
	race("UPDATE courses SET join_code='WXYZ2345' WHERE id=1", func() error {
		_, err := teaching.JoinByCode(ctx, db, 2, "ABCDEFGH")
		return err
	})
	_, err = teaching.JoinByCode(ctx, db, 2, "WXYZ2345")
	must(err)
	var student bool
	must(db.QueryRowContext(ctx, "SELECT role='student' FROM course_members WHERE user_id=2 AND course_id=1").Scan(&student))
	if !student {
		t.Fatal("new invite must admit a student before learning opens")
	}
}
