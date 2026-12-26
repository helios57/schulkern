package papers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// Path takes a document: POST with ?student=<id> or, for a member of the team, ?user=<id>, and &kind=<id>, for a kind that holds until a day &until=YYYY-MM-DD, from the office also &day=YYYY-MM-DD, the bytes as the
// body and the name of the file, percent-encoded, in the header NameHeader, so no name stands in an address or in the log of a proxy. LetterPath takes the
// file of the letter of a kind: POST with ?kind=<id>.
const (
	Path       = "/api/documents"
	LetterPath = "/api/documents/letter"
	NameHeader = "X-File-Name"
)

// Routes mounts the uploads.
func (s *Service) Routes(handle func(pattern string, h http.Handler)) {
	own := http.NewCrossOriginProtection()
	handle("POST "+Path, own.Handler(s.upload(func(r *http.Request, p session.Principal, name string, body io.Reader) (who, error) {
		q := r.URL.Query()
		id, err := named(q.Get("student"), q.Get("user"))
		if err != nil {
			return who{}, err
		}
		f := sent{who: id, name: name}
		if f.kind, err = canonical(q.Get("kind"), "kind"); err != nil {
			return id, err
		}
		for key, to := range map[string]*time.Time{"until": &f.until, "day": &f.day} {
			if q.Get(key) == "" {
				continue
			}
			if *to, err = time.Parse(time.DateOnly, q.Get(key)); err != nil {
				return id, errDay
			}
		}
		return id, s.take(r.Context(), p, f, body)
	})))
	handle("POST "+LetterPath, own.Handler(s.upload(func(r *http.Request, p session.Principal, name string, body io.Reader) (who, error) {
		id, err := canonical(r.URL.Query().Get("kind"), "kind")
		if err != nil {
			return who{}, err
		}
		return who{}, s.takeLetter(r.Context(), p, id, name, body)
	})))
}

// problem answers with a code the page knows: {"error":"type"}.
func problem(w http.ResponseWriter, code int, what string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": what})
}

// errDay is a day that is missing or cannot be.
var errDay = errors.New("papers: the day")

// upload reads the request; take returns whom it named.
func (s *Service) upload(take func(r *http.Request, p session.Principal, name string, body io.Reader) (who, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.person(r)
		if !ok {
			problem(w, http.StatusUnauthorized, "no_session")
			return
		}
		name, err := url.PathUnescape(r.Header.Get(NameHeader))
		if err != nil {
			problem(w, http.StatusBadRequest, "request")
			return
		}
		if r.ContentLength > documents.MaxBytes {
			problem(w, http.StatusRequestEntityTooLarge, "size")
			return
		}
		of, err := take(r, p, name, http.MaxBytesReader(w, r.Body, documents.MaxBytes+1))
		if err != nil {
			s.notTaken(r.Context(), w, p, of, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

// sent is an upload as it was asked for.
type sent struct {
	who
	kind, name string
	day, until time.Time
}

// take keeps a file as a document of a person. The rights come before the first byte, and once more when the file is there.
func (s *Service) take(ctx context.Context, p session.Principal, f sent, body io.Reader) error {
	rights := func(tx pgx.Tx, now time.Time) (v view, k kind, filed documents.Filed, err error) {
		if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionDocuments) {
			return v, k, filed, f.denied()
		}
		if v, err = s.of(ctx, tx, now, p, f.who); err != nil {
			return v, k, filed, err
		}
		var known bool
		if k, known = v.kind(f.kind); !known || !v.maySend(k) {
			return v, k, filed, f.denied()
		}
		if err = fresh(ctx, tx, now, p, v.sight); err != nil {
			return v, k, filed, err
		}
		filed = documents.Filed{KindID: k.id, Day: v.today}
		if !f.day.IsZero() && v.sight.desk() {
			filed.Day = f.day
		}
		if k.frequency == untilDay {
			filed.Until = f.until
		}
		if filed.Day.After(v.today) || k.frequency == untilDay && filed.Until.Before(filed.Day) {
			return v, k, filed, errDay
		}
		return v, k, filed, nil
	}
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { _, _, _, err := rights(tx, s.clock.Now()); return err }); err != nil {
		return err
	}
	file, err := f.side.store.Take(ctx, s.pool, s.clock.Now(), s.blobs, s.keys, f.id, f.name, body)
	if err != nil {
		return err
	}
	defer file.Discard()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := f.side.lock(ctx, tx, f.id); err != nil {
			return err
		}
		now := s.clock.Now()
		v, k, filed, err := rights(tx, now)
		if err != nil {
			return err
		}
		if _, err := file.File(ctx, tx, now, Shelf, p.UserID, v.sight.own(), filed); err != nil {
			return err
		}
		// What the office files counts at once, so nobody is excused from it any more.
		over := []string{returned}
		if !v.sight.own() {
			over = append(over, notNeeded)
		}
		if err := unmark(ctx, tx, f.who, k.id, over...); err != nil {
			return err
		}
		if v.sight.own() {
			if err := tellDesk(ctx, tx, now, p.UserID, f.who, k, KindSent); err != nil {
				return err
			}
		}
		return v.changed(ctx, tx, p, k, accesslog.Create, purposeSent, "")
	})
	if err == nil {
		s.run.Woken()
	}
	return err
}

// takeLetter keeps the file of the letter of a kind. It is a paper of the school without personal data, so it lies as it came.
func (s *Service) takeLetter(ctx context.Context, p session.Principal, id, name string, body io.Reader) error {
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		return errDenied
	}
	in := bufio.NewReader(body)
	head, err := in.Peek(8)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	name, contentType, err := documents.Named(name, head)
	if err != nil {
		return err
	}
	file, err := s.blobs.Receive(in, documents.MaxBytes, func([]byte) error { return nil })
	if err != nil {
		return err
	}
	defer file.Discard()
	// As in documents.Take: whatever becomes of the transaction, the clean-up finds the file.
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return blob.MarkUnused(ctx, tx, s.clock.Now(), []string{file.Key}) }); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		now := s.clock.Now()
		if err := fresh(ctx, tx, now, p, sight{role: asAdmin}); err != nil {
			return err
		}
		k, err := hold(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := blob.LockWrite(ctx, tx); err != nil {
			return err
		}
		if err := file.Store(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE document_kinds SET notice_name = $2, notice_type = $3, notice_sha256 = $4, row_version = row_version + 1 WHERE kind_id = $1::uuid`,
			k.id, name, contentType, file.Key); err != nil {
			return err
		}
		if err := k.fileUnused(ctx, tx, now); err != nil {
			return err
		}
		return announce(ctx, tx, now)
	})
}

// notTaken answers an upload that became no document.
func (s *Service) notTaken(ctx context.Context, w http.ResponseWriter, p session.Principal, of who, err error) {
	var long *http.MaxBytesError
	st, _ := status.FromError(err)
	switch {
	case st.Code() == codes.PermissionDenied:
		_ = s.noted(ctx, p, of, purposeSent, err, false)
		problem(w, http.StatusForbidden, status.Convert(of.denied()).Message())
	case st.Code() == codes.InvalidArgument, st.Code() == codes.NotFound:
		problem(w, http.StatusBadRequest, "request")
	case errors.Is(err, errDay):
		problem(w, http.StatusBadRequest, "day")
	case st.Code() == codes.FailedPrecondition, errors.Is(err, auth.ErrStepUpRequired):
		problem(w, http.StatusForbidden, "step_up_required")
	case errors.Is(err, auth.ErrNoSession):
		problem(w, http.StatusUnauthorized, "no_session")
	case errors.Is(err, documents.ErrType):
		problem(w, http.StatusUnsupportedMediaType, "type")
	case errors.Is(err, documents.ErrTooLarge), errors.Is(err, blob.ErrTooLarge), errors.As(err, &long):
		problem(w, http.StatusRequestEntityTooLarge, "size")
	case errors.Is(err, documents.ErrTooMany):
		problem(w, http.StatusConflict, "too_many")
	case errors.Is(err, blob.ErrFull):
		problem(w, http.StatusInsufficientStorage, "full")
	case ctx.Err() != nil: // she closed the page while the file was on its way
	default:
		dbfail.Log(s.log, "papers", "taking a document", err)
		problem(w, http.StatusInternalServerError, "internal")
	}
}
