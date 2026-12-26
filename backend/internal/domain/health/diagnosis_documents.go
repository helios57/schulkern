package health

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// DocumentsPath takes a document: POST with ?student=<id>, the bytes as the body and the name of the file, percent-encoded, in the header NameHeader,
// so no name stands in an address or in the log of a proxy.
const (
	DocumentsPath = "/api/health/documents"
	NameHeader    = "X-File-Name"
)

// problem answers an HTTP request with a code the page knows: {"error":"type"}.
func problem(w http.ResponseWriter, code int, what string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": what})
}

// Upload takes a document about a child from her guardian or the office.
func (s *Diagnoses) Upload(w http.ResponseWriter, r *http.Request) {
	p, ok := s.person(r)
	if !ok {
		problem(w, http.StatusUnauthorized, "no_session")
		return
	}
	id, ok := canonical(r.URL.Query().Get("student"))
	name, err := url.PathUnescape(r.Header.Get(NameHeader))
	if !ok || err != nil {
		problem(w, http.StatusBadRequest, "request")
		return
	}
	if r.ContentLength > documents.MaxBytes {
		problem(w, http.StatusRequestEntityTooLarge, "size")
		return
	}
	if err := s.take(r.Context(), p, id, name, http.MaxBytesReader(w, r.Body, documents.MaxBytes+1)); err != nil {
		s.notTaken(r.Context(), w, p, id, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// take keeps a file as a document of the child. The rights come before the first byte, and once more when the file is there.
func (s *Diagnoses) take(ctx context.Context, p session.Principal, id, name string, body io.Reader) error {
	rights := func(tx pgx.Tx, now time.Time) (sight, pupil, error) {
		if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionDiagnosisSend) {
			return sight{}, pupil{}, errDenied
		}
		st, child, err := s.sightOf(ctx, tx, now, p, id)
		if err == nil && !st.change && !st.family {
			err = errDenied
		}
		if err == nil {
			err = confirmed(ctx, tx, now, p, st)
		}
		return st, child, err
	}
	if err := s.access(ctx, func(tx pgx.Tx) error { _, _, err := rights(tx, s.clock.Now()); return err }); err != nil {
		return err
	}
	file, err := documents.Children.Take(ctx, s.pool, s.clock.Now(), s.blobs, s.keys, id, name, body)
	if err != nil {
		return err
	}
	defer file.Discard()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
			return err
		}
		now := s.clock.Now()
		st, child, err := rights(tx, now)
		if err != nil {
			return err
		}
		if _, err := file.Save(ctx, tx, now, ShelfDiagnoses, p.UserID, st.family); err != nil {
			return err
		}
		if st.family {
			office, err := officeFor(ctx, tx, now, id, authz.Office)
			if err != nil {
				return err
			}
			if _, err := tellImportant(ctx, tx, now, p.UserID, id, KindDocumentSent, office...); err != nil {
				return err
			}
		}
		if err := diagnosisChanged(ctx, tx, now, child); err != nil {
			return err
		}
		_, err = accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: accesslog.Create, Student: id, Fields: []string{fieldDocuments}, Purpose: purposeSent})
		return err
	})
}

// notTaken answers an upload that became no document.
func (s *Diagnoses) notTaken(ctx context.Context, w http.ResponseWriter, p session.Principal, studentID string, err error) {
	var long *http.MaxBytesError
	switch {
	case errors.Is(err, errDenied):
		_ = s.refused(ctx, p, studentID, fieldDocuments, err)
		problem(w, http.StatusForbidden, "student")
	case errors.Is(err, auth.ErrStepUpRequired):
		problem(w, http.StatusForbidden, "step_up_required")
	case errors.Is(err, auth.ErrNoSession):
		problem(w, http.StatusUnauthorized, "no_session")
	case errors.Is(err, documents.ErrType):
		problem(w, http.StatusUnsupportedMediaType, "type")
	case errors.Is(err, documents.ErrTooLarge), errors.As(err, &long):
		problem(w, http.StatusRequestEntityTooLarge, "size")
	case errors.Is(err, documents.ErrTooMany):
		problem(w, http.StatusConflict, "too_many")
	case errors.Is(err, blob.ErrFull):
		problem(w, http.StatusInsufficientStorage, "full")
	case ctx.Err() != nil: // she closed the page while the file was on its way
	default:
		dbfail.Log(s.log, "health", "taking a document", err)
		problem(w, http.StatusInternalServerError, "internal")
	}
}

// officeFor are the active accounts with one of the roles of the office, without whoever reads about the child only as a guardian does or is kept from her.
func officeFor(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, roles authz.Role) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(roles), now)
	if err != nil {
		return nil, err
	}
	who, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	return notKept(ctx, tx, now, studentID, who)
}

var errNoDocument = status.Error(codes.NotFound, "document")

// document finds a document of a child; NOT_FOUND for none.
func (s *Diagnoses) document(ctx context.Context, tx pgx.Tx, studentID, id string) (documents.Document, error) {
	d, err := documents.Children.Of(ctx, tx, s.keys, ShelfDiagnoses, studentID, id)
	if errors.Is(err, documents.ErrGone) {
		return d, errNoDocument
	}
	return d, err
}

// CheckDiagnosisDocument notes that the office has looked at a document. See the contract in diagnoses.proto.
func (s *Diagnoses) CheckDiagnosisDocument(ctx context.Context, req *healthv1.CheckDiagnosisDocumentRequest) (*healthv1.CheckDiagnosisDocumentResponse, error) {
	id, ok := canonical(req.GetDocumentId())
	if !ok {
		return nil, invalid("document_id")
	}
	out := &healthv1.CheckDiagnosisDocumentResponse{}
	return out, s.keepDiagnosis(ctx, req.GetIdempotencyKey(), "CheckDiagnosisDocument", req.GetStudentId(), out, func(st sight) bool { return st.change },
		func(tx pgx.Tx, now time.Time, p session.Principal, st sight, child pupil) error {
			d, err := s.document(ctx, tx, child.ID, id)
			if err != nil {
				return err
			}
			if first, err := documents.Children.Check(ctx, tx, now, d, p.UserID); err != nil || !first {
				return err
			}
			if err := diagnosisChanged(ctx, tx, now, child); err != nil {
				return err
			}
			_, err = accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: accesslog.Update, Student: child.ID, Fields: []string{fieldDocuments}, Purpose: purposeChecked})
			return err
		})
}

// DeleteDiagnosisDocument deletes a document for good. See the contract in diagnoses.proto.
func (s *Diagnoses) DeleteDiagnosisDocument(ctx context.Context, req *healthv1.DeleteDiagnosisDocumentRequest) (*healthv1.DeleteDiagnosisDocumentResponse, error) {
	id, ok := canonical(req.GetDocumentId())
	if !ok {
		return nil, invalid("document_id")
	}
	out := &healthv1.DeleteDiagnosisDocumentResponse{}
	return out, s.keepDiagnosis(ctx, req.GetIdempotencyKey(), "DeleteDiagnosisDocument", req.GetStudentId(), out, func(st sight) bool { return st.change || st.family },
		func(tx pgx.Tx, now time.Time, p session.Principal, st sight, child pupil) error {
			d, err := s.document(ctx, tx, child.ID, id)
			if err != nil {
				return err
			}
			if st.family && !st.takesBack(d, p.UserID) {
				if d.UploadedByID == p.UserID && d.ByFamily {
					return status.Error(codes.FailedPrecondition, "checked")
				}
				return errNoDocument
			}
			if err := documents.Children.Remove(ctx, tx, now, d); err != nil {
				return err
			}
			// The guardian who sent it hears that it is gone, while she still reads about the child.
			if st.change && d.ByFamily && child.left.IsZero() {
				custodians, err := people.CustodiansOf(ctx, tx, duty.DayOf(now), child.ID)
				if err != nil {
					return err
				}
				if slices.ContainsFunc(custodians, func(c people.Custodian) bool { return c.UserID == d.UploadedByID }) {
					if _, err := tellImportant(ctx, tx, now, p.UserID, child.ID, KindDocumentRemoved, d.UploadedByID); err != nil {
						return err
					}
				}
			}
			if err := diagnosisChanged(ctx, tx, now, child); err != nil {
				return err
			}
			_, err = accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: accesslog.Delete, Student: child.ID, Fields: []string{fieldDocuments}, Purpose: purposeRemoved})
			return err
		})
}

// Kept says how many documents lie with the diagnoses of a child, for whoever reads there which ones there are (childdata.Files). It names none, so the access
// log hears of it only when she opens the page of the diagnosis.
func (s *Diagnoses) Kept(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (childdata.Kept, error) {
	out := childdata.Kept{About: "DIAGNOSES"}
	st, _, err := s.sightOf(ctx, tx, now, p, student)
	if errors.Is(err, errDenied) || err == nil && !st.documents {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	all, err := documents.Children.OfEach(ctx, tx, s.keys, ShelfDiagnoses, []string{student})
	for _, d := range all[student] {
		out.Count++
		if d.Waiting() {
			out.Waiting++
		}
		out.Newest = duty.DayOf(d.UploadedAt)
	}
	return out, err
}

// OpenDiagnosisDocument opens a document for the office and the coach. See the contract in diagnoses.proto.
func (s *Diagnoses) OpenDiagnosisDocument(req *healthv1.OpenDiagnosisDocumentRequest, stream grpc.ServerStreamingServer[healthv1.OpenDiagnosisDocumentResponse]) error {
	ctx := stream.Context()
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	student, ok := canonical(req.GetStudentId())
	if !ok {
		return invalid("student_id")
	}
	id, ok := canonical(req.GetDocumentId())
	if !ok {
		return invalid("document_id")
	}
	now := s.clock.Now()
	var d documents.Document
	err = s.access(ctx, func(tx pgx.Tx) error {
		st, _, err := s.sightOf(ctx, tx, now, p, student)
		if err != nil {
			return err
		}
		if !st.open {
			return errDenied
		}
		if err := confirmed(ctx, tx, now, p, st); err != nil {
			return err
		}
		if d, err = s.document(ctx, tx, student, id); err != nil {
			return err
		}
		e := accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: accesslog.Read, Purpose: purposeOpened}
		return importantinfo.Record(ctx, tx, s.log, e, fieldDocuments, map[string]importantinfo.Text{student: named([]documents.Document{d})})
	})
	if err = s.refused(ctx, p, student, fieldDocuments, err); err != nil {
		return s.done("opening a document", err)
	}
	if err := send(s.blobs, d, stream); err != nil {
		if _, ok := status.FromError(err); ok || ctx.Err() != nil {
			return err
		}
		if d.Failure == nil {
			s.log.Error("health: a stored document does not open", "class", "blob")
		}
		return status.Error(codes.FailedPrecondition, "unreadable")
	}
	return nil
}

// send streams the opened file; an error without a status is one of the file.
func send(blobs *blob.Store, d documents.Document, stream grpc.ServerStreamingServer[healthv1.OpenDiagnosisDocumentResponse]) error {
	file, err := documents.Open(blobs, d)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	piece := &healthv1.OpenDiagnosisDocumentResponse{FileName: d.Name, ContentType: d.ContentType}
	for {
		data := make([]byte, bytesPerPiece)
		n, err := io.ReadFull(file, data)
		last := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if err != nil && !last {
			return err
		}
		if piece.Data = data[:n]; n > 0 {
			if err := stream.Send(piece); err != nil {
				return status.FromContextError(stream.Context().Err()).Err()
			}
		}
		if last {
			return nil
		}
		piece = &healthv1.OpenDiagnosisDocumentResponse{}
	}
}
