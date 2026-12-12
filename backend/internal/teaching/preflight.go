package teaching

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
)

//go:embed preflight.sql
var preflightSQL string

// CheckUpgrade emits one JSON object per finding on schema 010 or later.
// It never runs migrations, creates tables or prints the submission contents.
func CheckUpgrade(ctx context.Context, db *sql.DB, out io.Writer) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = scanSnapshots(ctx, tx, out); err != nil {
		return err
	}
	return tx.Commit()
}

// ReviewUpgrade lists non-sensitive identifiers and reasons. A nonempty
// report blocks cutover but does not discard any historical submission.
func ReviewUpgrade(ctx context.Context, db *sql.DB, out io.Writer) error {
	rows, err := db.QueryContext(ctx, `SELECT row_to_json(q) FROM upgrade_review_v14 q ORDER BY course_id,exercise_id,submission_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(out, data); err != nil {
			return err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%d unresolved upgrade decisions; do not switch traffic", n)
	}
	return nil
}

func scanSnapshots(ctx context.Context, tx *sql.Tx, out io.Writer) error {
	rows, err := tx.QueryContext(ctx, preflightSQL)
	if err != nil {
		return fmt.Errorf("check grade snapshots (requires schema 010 or later): %w", err)
	}
	defer rows.Close()
	count := 0
	encoder := json.NewEncoder(out)
	for rows.Next() {
		var f struct {
			Course     int64  `json:"course_id"`
			Exercise   int64  `json:"exercise_id"`
			User       int64  `json:"user_id"`
			Submission int64  `json:"submission_id"`
			Run        *int64 `json:"run_id,omitempty"`
			Reason     string `json:"reason"`
		}
		if err = rows.Scan(&f.Course, &f.Exercise, &f.User, &f.Submission, &f.Run, &f.Reason); err != nil {
			return err
		}
		if err = encoder.Encode(f); err != nil {
			return err
		}
		count++
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("upgrade blocked by %d invalid grade snapshots; run eduoj-migrate --check for IDs", count)
	}
	return nil
}
