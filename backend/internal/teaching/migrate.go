package teaching

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"fmt"
	"io"
	"io/fs"
)

//go:embed migrations/*.sql
var scripts embed.FS

// Migrate serializes concurrent deployers and commits schema changes with their checksum.
func Migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(10837291)"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS eduoj_migrations (name text PRIMARY KEY, sha256 text NOT NULL)"); err != nil {
		return err
	}
	names, err := fs.Glob(scripts, "migrations/*.sql")
	if err != nil {
		return err
	}
	checked := false
	for _, name := range names {
		data, err := scripts.ReadFile(name)
		if err != nil {
			return err
		}
		checksum := fmt.Sprintf("%x", sha256.Sum256(data))
		var old string
		err = tx.QueryRowContext(ctx, "SELECT sha256 FROM eduoj_migrations WHERE name=$1", name).Scan(&old)
		if err == nil {
			if old != checksum {
				return fmt.Errorf("applied migration %s has changed", name)
			}
			continue
		}
		if err != sql.ErrNoRows {
			return err
		}
		if !checked && (name == "migrations/011_course_access.sql" || name == "migrations/012_grade_integrity.sql" || name == "migrations/013_review_gates.sql") {
			checked = true
			// Freeze data used for both the preflight and backfill. The application
			// must be drained during this one-time upgrade.
			if _, err = tx.ExecContext(ctx, `LOCK TABLE courses,course_members,users,chapters,lessons,exercises,exercise_submissions,submission_judge_runs,courseware_assets,oj_testcases,testcase_visibility_changes IN SHARE ROW EXCLUSIVE MODE`); err != nil {
				return err
			}
			if err = scanSnapshots(ctx, tx, io.Discard); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, string(data)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO eduoj_migrations VALUES ($1,$2)", name, checksum); err != nil {
			return err
		}
	}
	return tx.Commit()
}
