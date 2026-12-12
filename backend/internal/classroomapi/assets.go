package classroomapi

import (
	"database/sql"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"eduoj.local/backend/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func confirmedRollback(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, pgx.ErrTxCommitRollback) || (errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "23"))
}

// An upload is staged outside the database transaction. Recheck the course
// role under lock before registering the file, in case membership changed.
func (s *Server) upload(w http.ResponseWriter, r *http.Request, u user) {
	ctx, course := r.Context(), id(r)
	authorize := func() (*sql.Tx, error) { return staffTransaction(ctx, s.DB, u, course, true) }
	tx, err := authorize()
	if err != nil {
		managementError(w, err)
		return
	}
	tx.Rollback()
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" || !utf8.ValidString(name) || len(name) > 240 || path.Base(name) != name || strings.Contains(name, "\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		fail(w, 400, "原始文件名无效")
		return
	}
	if r.ContentLength > storage.MaxCourseware {
		fail(w, 413, "课件上限为 30 MiB")
		return
	}
	raw := r.Header.Get("Content-Type")
	declared := ""
	if raw != "" {
		declared, _, err = mime.ParseMediaType(raw)
		if err != nil {
			fail(w, 415, "课件类型无效")
			return
		}
	}
	a, err := s.Files.Save(name, declared, r.Body)
	if errors.Is(err, storage.ErrTooLarge) {
		fail(w, 413, "课件上限为 30 MiB")
		return
	}
	if errors.Is(err, storage.ErrCourseware) {
		fail(w, 415, "请上传有效的 DOCX、PDF 或 PPTX 文件")
		return
	}
	if err != nil {
		fail(w, 503, "课件存储暂不可用")
		return
	}
	tx, err = authorize()
	if err != nil {
		_ = s.Files.Discard(a.Key)
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var asset int64
	err = tx.QueryRowContext(ctx, `INSERT INTO courseware_assets(course_id,uploader_id,original_filename,storage_key,content_type,size_bytes,sha256)
      VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, course, u.ID, name, a.Key, a.Kind, a.Size, a.SHA).Scan(&asset)
	if err != nil {
		_ = s.Files.Discard(a.Key)
		managementError(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		// A lost connection can also mean the commit succeeded. Keep its file
		// unless PostgreSQL confirmed it rejected the transaction.
		if confirmedRollback(err) {
			_ = s.Files.Discard(a.Key)
		}
		managementError(w, err)
		return
	}
	reply(w, 201, map[string]any{"id": asset, "content_type": a.Kind, "filename": name, "size": a.Size})
}
func (s *Server) assetContent(w http.ResponseWriter, r *http.Request, u user) {
	var key, kind, name string
	ctx := r.Context()
	var err error
	if raw := r.PathValue("lesson"); raw != "" {
		lid, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || lid <= 0 {
			fail(w, 400, "课时编号无效")
			return
		}
		var pinned int64
		if r.URL.Query().Has("asset_id") {
			pinned, parseErr = strconv.ParseInt(r.URL.Query().Get("asset_id"), 10, 64)
			if parseErr != nil || pinned <= 0 {
				fail(w, 400, "附件编号无效")
				return
			}
		}
		err = s.DB.QueryRowContext(ctx, `SELECT a.storage_key,a.content_type,a.original_filename
 FROM lesson_access_v14 l JOIN courseware_assets a ON a.id=l.primary_asset_id AND a.course_id=l.course_id
 JOIN courses c ON c.id=l.course_id LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$2
 WHERE l.id=$1 AND c.deleted_at IS NULL AND ($4::bigint=0 OR a.id=$4)
 AND ($3='admin' OR m.role IN ('teacher','ta') OR (c.learning_open AND l.effective_visible AND l.asset_visible
 AND (m.role='student' OR (c.visibility='public' AND c.archived_at IS NULL AND l.preview_enabled))))`,
			lid, u.ID, u.GlobalRole, pinned).Scan(&key, &kind, &name)
	} else {
		err = s.DB.QueryRowContext(ctx, `SELECT a.storage_key,a.content_type,a.original_filename FROM courseware_assets a
 JOIN courses c ON c.id=a.course_id LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$2
 WHERE c.deleted_at IS NULL AND a.id=$1 AND ($3='admin' OR m.role IN ('teacher','ta'))`, id(r), u.ID, u.GlobalRole).Scan(&key, &kind, &name)
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 403, "当前账号无法读取该课件")
		return
	}
	if err != nil {
		managementError(w, err)
		return
	}
	w.Header().Set("Content-Type", storage.AssetMIME(kind))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	if s.FileServeMode == "x-accel" {
		w.Header().Del("Cache-Control") // Nginx supplies private, no-store on the internal location.
		w.Header().Set("X-Accel-Redirect", "/internal_uploads/courseware/"+url.PathEscape(key))
		w.WriteHeader(200)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	f, err := s.Files.Open(key)
	if err != nil {
		fail(w, 503, "文件暂不可用")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		fail(w, 503, "文件暂不可用")
		return
	}
	http.ServeContent(w, r, name, info.ModTime(), f)
}
