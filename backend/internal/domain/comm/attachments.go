package comm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/pictures"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The files of the announcements and the messages (REQ-CUST-COMM-014, REQ-TECH-SYS-005): POST /api/comm/attachments?name=… takes one file as
// the body and streams it into the blob store after its magic bytes were checked; GET /api/comm/attachments/{id} streams it to whoever reads
// the announcement. /api/comm/message-files does the same for the messages. Everything under /api/ is not found while the feature is off.

// FilesPath and MessageFilesPath are where files are uploaded and served.
const (
	FilesPath        = "/api/comm/attachments"
	MessageFilesPath = "/api/comm/message-files"
)

// shelf is a table of files that belong to one kind of record.
type shelf struct {
	// table holds the files; owner is its column with the record they belong to, empty between the upload and the save.
	table, owner string
	// write is the action of whoever may upload.
	write authz.Action
}

var (
	letterFiles  = shelf{table: "announcement_attachments", owner: "announcement_id", write: authz.ActionAnnouncementsWrite}
	messageFiles = shelf{table: "message_attachments", owner: "message_id", write: authz.ActionMessages}
)

// maxPending is how many uploaded files a person may have that no record holds yet.
const maxPending = 30

// pendingFor is how long an uploaded file waits for its record to be saved.
const pendingFor = 24 * time.Hour

// extensions are the file name endings of the allowed media types.
var extensions = map[string]string{".pdf": "application/pdf", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png"}

// typeOf reads the media type from the magic bytes; "" for anything but the three types.
func typeOf(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return "application/pdf"
	case bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	}
	return ""
}

// file is a stored file.
type file struct {
	id, announcement, name, kind, sha, uploader string
	size                                        int64
	hidden                                      bool // a photo of a child whose consent was revoked
}

func (f file) wire() *commv1.Attachment {
	return &commv1.Attachment{Id: f.id, Name: f.name, ContentType: f.kind, Size: f.size}
}

// selectFile reads files; a photo is hidden on the day while a child on it has no consent.
func selectFile(today time.Time) string {
	return `SELECT attachment_id::text, coalesce(announcement_id::text, ''), file_name, content_type, sha256, coalesce(uploaded_by::text, ''), size_bytes, photo AND photo_hidden(attachment_id, DATE '` + iso(today) + `') FROM announcement_attachments`
}

func scanFile(r pgx.CollectableRow) (f file, err error) {
	err = r.Scan(&f.id, &f.announcement, &f.name, &f.kind, &f.sha, &f.uploader, &f.size, &f.hidden)
	return f, err
}

func attachments(ctx context.Context, tx pgx.Tx, today time.Time, announcement string) ([]file, error) {
	rows, err := tx.Query(ctx, selectFile(today)+` WHERE announcement_id = $1::uuid AND NOT photo ORDER BY position, attachment_id`, announcement)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanFile)
}

// attach makes the files, in their order, those of the announcement: ones it has already, or ones the caller uploaded for it. A file
// left out is removed.
func attach(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, announcement string, ids []string) error {
	if err := letterFiles.forget(ctx, tx, now, ` WHERE announcement_id = $1::uuid AND NOT (attachment_id = ANY($2::uuid[]))`, announcement, append([]string{}, ids...)); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE announcement_attachments f SET announcement_id = $1::uuid, position = x.n
		FROM unnest($2::uuid[]) WITH ORDINALITY x(id, n)
		WHERE f.attachment_id = x.id AND (f.announcement_id = $1::uuid OR (f.announcement_id IS NULL AND f.uploaded_by = $3::uuid))`, announcement, append([]string{}, ids...), p.UserID)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(ids) {
		return invalid("attachments")
	}
	return nil
}

// of reads what a page shows of the files of records, by record.
func (h shelf) of(ctx context.Context, tx pgx.Tx, records []string) (map[string][]file, error) {
	rows, err := tx.Query(ctx, `SELECT attachment_id::text, `+h.owner+`::text, file_name, content_type, size_bytes FROM `+h.table+`
		WHERE `+h.owner+` = ANY($1::uuid[]) ORDER BY position, attachment_id`, records)
	if err != nil {
		return nil, err
	}
	out := map[string][]file{}
	var f file
	var record string
	_, err = pgx.ForEachRow(rows, []any{&f.id, &record, &f.name, &f.kind, &f.size}, func() error { out[record] = append(out[record], f); return nil })
	return out, err
}

// give makes files the caller uploaded those of a new record, in their order.
func (h shelf) give(ctx context.Context, tx pgx.Tx, p session.Principal, record string, ids []string) error {
	if len(ids) > filesPerMessage || slices.ContainsFunc(ids, func(id string) bool { return !isUUID(id) }) {
		return invalid("attachments")
	}
	tag, err := tx.Exec(ctx, `
		UPDATE `+h.table+` f SET `+h.owner+` = $1::uuid, position = x.n FROM unnest($2::uuid[]) WITH ORDINALITY x(id, n)
		WHERE f.attachment_id = x.id AND f.`+h.owner+` IS NULL AND f.uploaded_by = $3::uuid`, record, append([]string{}, ids...), p.UserID)
	if err == nil && int(tag.RowsAffected()) != len(ids) {
		err = invalid("attachments")
	}
	return err
}

// messageFile finds a file of a message that has reached the caller, or one she has not sent yet.
func (s *Service) messageFile(ctx context.Context, p session.Principal, id string) (f file, err error) {
	if !isUUID(id) || !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionMessages) {
		return f, missing("file")
	}
	err = pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		b, err := s.inboxOf(ctx, tx, p, s.Clock.Now())
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			SELECT f.file_name, f.content_type, f.size_bytes, f.sha256 FROM message_attachments f
			WHERE f.attachment_id = $13::uuid AND ((f.message_id IS NULL AND f.uploaded_by = $1::uuid)
			   OR EXISTS (SELECT 1 FROM threads t CROSS JOIN LATERAL `+arrived+` x WHERE x.message_id = f.message_id AND `+readable+`))`, append(b.args(), id)...).
			Scan(&f.name, &f.kind, &f.size, &f.sha)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing("file")
		}
		return err
	})
	return f, err
}

// JobFile cleans the store up once the files of a removed attachment have waited their time (blob.Grace).
const JobFile = "comm.file"

// forget removes attachments and marks their files for the clean-up, which leaves alone what something else shows.
func (h shelf) forget(ctx context.Context, tx pgx.Tx, now time.Time, where string, args ...any) error {
	shas, err := column(ctx, tx, `DELETE FROM `+h.table+where+` RETURNING sha256`, args...)
	if err != nil || len(shas) == 0 {
		return err
	}
	if err := blob.MarkUnused(ctx, tx, now, shas); err != nil {
		return err
	}
	due := now.Add(blob.Grace)
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobFile, RunAt: due, IdempotencyKey: JobFile + ":" + due.UTC().Format(time.RFC3339Nano)})
}

func (s *Service) fileJob(ctx context.Context, _ jobs.Job) error {
	if s.Blobs == nil {
		return nil
	}
	if _, err := s.Blobs.RemoveUnused(ctx, s.Pool, s.Clock.Now()); err != nil {
		return jobs.Classify("blob", err)
	}
	return nil
}

// problem answers an HTTP request with a code the page knows: {"error":"type"}.
func problem(w http.ResponseWriter, code int, what string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": what})
}

// fail logs a failure without detail and answers 500.
// fail answers a request whose query failed, or which its person has left meanwhile (dbfail); lost one whose file the store does not give.
func (s *Service) fail(w http.ResponseWriter, what string, err error) {
	dbfail.Log(s.Log, "comm", what, err)
	problem(w, http.StatusInternalServerError, "internal")
}

func (s *Service) lost(w http.ResponseWriter, what string) {
	s.Log.Error("comm: "+what+" failed", "class", "blob")
	problem(w, http.StatusInternalServerError, "internal")
}

var errType = errors.New("comm: the file is not of an allowed type")

// upload takes one file of a person who writes what the shelf belongs to.
func (s *Service) upload(h shelf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.take(h, w, r) }
}

func (s *Service) take(h shelf, w http.ResponseWriter, r *http.Request) {
	p, ok := s.Person(r)
	if !ok {
		problem(w, http.StatusUnauthorized, "no_session")
		return
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, h.write) {
		problem(w, http.StatusForbidden, "forbidden")
		return
	}
	ctx, now := r.Context(), s.Clock.Now()
	limits, err := readRules(ctx, s.Pool, "")
	if err != nil {
		s.fail(w, "reading the settings", err)
		return
	}
	// The name as the families read it: one line, no path. Its ending has to say what the file is.
	name := line(path.Base(strings.ReplaceAll(r.URL.Query().Get("name"), `\`, "/")))
	want := extensions[strings.ToLower(path.Ext(name))]
	if tooLong(name, 120) || want == "" || !slices.Contains(limits.types, want) {
		problem(w, http.StatusUnsupportedMediaType, "type")
		return
	}
	most := int64(limits.maxMB) << 20
	if r.ContentLength > most {
		problem(w, http.StatusRequestEntityTooLarge, "size")
		return
	}
	// Files that no record took are forgotten after a day, and a person has only so many waiting.
	var waiting int
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := h.forget(ctx, tx, now, ` WHERE `+h.owner+` IS NULL AND uploaded_at < $1`, now.Add(-pendingFor)); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM `+h.table+` WHERE `+h.owner+` IS NULL AND uploaded_by = $1::uuid`, p.UserID).Scan(&waiting)
	}); err != nil {
		s.fail(w, "counting the files", err)
		return
	}
	if waiting >= maxPending {
		problem(w, http.StatusTooManyRequests, "too_many")
		return
	}
	// What the camera wrote into a picture stays outside (clean).
	received, err := s.Blobs.Receive(pictures.Clean(want, http.MaxBytesReader(w, r.Body, most+1)), most, func(head []byte) error {
		if typeOf(head) != want {
			return errType
		}
		return nil
	})
	var cut *http.MaxBytesError
	switch {
	case errors.Is(err, errType) || errors.Is(err, pictures.ErrPicture):
		problem(w, http.StatusUnsupportedMediaType, "type")
		return
	case errors.Is(err, blob.ErrTooLarge) || errors.As(err, &cut):
		problem(w, http.StatusRequestEntityTooLarge, "size")
		return
	case errors.Is(err, blob.ErrFull):
		problem(w, http.StatusInsufficientStorage, "full")
		return
	case err != nil:
		if ctx.Err() == nil {
			s.lost(w, "storing a file")
		}
		return
	}
	defer received.Discard()
	f := file{name: name, kind: want, size: received.Size}
	// The file gets its name in the transaction that refers to it, so the clean-up never takes it in between.
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := blob.LockWrite(ctx, tx); err != nil {
			return err
		}
		if err := received.Store(); err != nil {
			return err
		}
		add := `INSERT INTO announcement_attachments (file_name, content_type, size_bytes, sha256, uploaded_by, uploaded_at) VALUES ($1, $2, $3, $4, $5::uuid, $6) RETURNING attachment_id::text`
		if h == messageFiles {
			add = `INSERT INTO message_attachments (file_name, content_type, size_bytes, sha256, uploaded_by, uploaded_at) VALUES ($1, $2, $3, $4, $5::uuid, $6) RETURNING attachment_id::text`
		}
		return tx.QueryRow(ctx, add, name, want, received.Size, received.Key, p.UserID, now).Scan(&f.id)
	}); err != nil {
		s.fail(w, "storing a file", err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"id": f.id, "name": f.name, "content_type": f.kind, "size": f.size})
}

// finder finds a file the caller may read; NOT_FOUND for any other.
type finder func(ctx context.Context, p session.Principal, id string) (file, error)

// download serves a file to whoever may read its record; a file that is not saved yet only to whoever uploaded it. Any other
// request answers 404, so no ID can be probed.
func (s *Service) download(find finder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.serve(find, w, r) }
}

func (s *Service) serve(find finder, w http.ResponseWriter, r *http.Request) {
	p, ok := s.Person(r)
	if !ok {
		problem(w, http.StatusUnauthorized, "no_session")
		return
	}
	f, err := find(r.Context(), p, r.PathValue("id"))
	if status.Code(err) == codes.NotFound || status.Code(err) == codes.InvalidArgument {
		problem(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		s.fail(w, "reading a file", err)
		return
	}
	data, err := s.Blobs.OpenChecked(f.sha)
	if err != nil {
		s.lost(w, "opening a file")
		return
	}
	defer func() { _ = data.Close() }()
	h := w.Header()
	h.Set("Content-Type", f.kind)
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.name}))
	http.ServeContent(w, r, "", time.Time{}, data)
}

func (s *Service) readableFile(ctx context.Context, p session.Principal, id string) (f file, err error) {
	if !isUUID(id) || !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionAnnouncementsRead) {
		return f, missing("file")
	}
	err = pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, selectFile(dayOf(s.Clock.Now()))+` WHERE attachment_id = $1::uuid`, id)
		if err != nil {
			return err
		}
		if f, err = pgx.CollectOneRow(rows, scanFile); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return missing("file")
			}
			return err
		}
		if f.announcement == "" {
			if f.uploader != p.UserID {
				return missing("file")
			}
			return nil
		}
		r, err := s.readerOf(ctx, tx, p, s.Clock.Now())
		if err != nil {
			return err
		}
		if _, err = r.readable(ctx, tx, f.announcement, ""); err == nil && f.hidden {
			// A revoked consent hides the photo from everyone, also at its direct address.
			err = missing("file")
		}
		return err
	})
	return f, err
}
