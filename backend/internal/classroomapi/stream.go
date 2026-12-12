package classroomapi

import (
	"context"
	"database/sql"
	"eduoj.local/backend/internal/teaching"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

type sessionKey struct{}

func (s *Server) stream(w http.ResponseWriter, r *http.Request, u user) {
	sid, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || sid <= 0 {
		fail(w, 400, "提交编号无效")
		return
	}
	ctx := r.Context()
	session := ctx.Value(sessionKey{}).(string)
	var run int64
	var status string
	snapshot := func() error {
		query, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		return s.DB.QueryRowContext(query, `SELECT j.id,j.status FROM submission_judge_runs j WHERE j.submission_id=(
  SELECT s.id`+visibleProgram+`) ORDER BY j.id DESC LIMIT 1`, u.ID, sid, u.GlobalRole).Scan(&run, &status)
	}
	if err = snapshot(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 404, "提交不存在或不可访问")
		} else {
			fail(w, 503, "查询暂不可用")
		}
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	if r.Method == http.MethodHead {
		return
	}
	ctl := http.NewResponseController(w)
	sendStatus := func() bool {
		_ = ctl.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := fmt.Fprintf(w, "data: {\"id\":%d,\"run_id\":%d,\"status\":%q}\n\n", sid, run, status)
		return err == nil && ctl.Flush() == nil && (status == "Pending" || status == "Judging")
	}
	if !sendStatus() {
		return
	}
	subscribed := run
	sub := s.Cache.Subscribe(ctx, teaching.RunChannel(run))
	defer sub.Close()
	// Subscribe before re-reading, covering a finish between the first read and subscribe.
	if _, err = sub.Receive(ctx); err != nil {
		return
	}
	messages := sub.Channel()
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for {
		previous := status
		actor, e := s.session(ctx, session)
		if e != nil || actor.ID != u.ID {
			return
		}
		u = actor
		if snapshot() != nil {
			return
		}
		if status != previous || run != subscribed {
			if !sendStatus() || run != subscribed {
				return
			}
		} else {
			_ = ctl.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err = fmt.Fprint(w, ": heartbeat\n\n"); err != nil || ctl.Flush() != nil {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case _, ok := <-messages:
			if !ok {
				return
			}
		case <-ticker.C:
		}
	}
}
