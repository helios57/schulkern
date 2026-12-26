package papers

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// records reads what the school has of the people; a note that does not open stands there as unreadable.
func (s *Service) records(ctx context.Context, tx pgx.Tx, sd *side, ids []string) (map[string]record, error) {
	files, err := sd.store.OfEach(ctx, tx, s.keys, Shelf, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]record{}
	for id, list := range files {
		out[id] = record{files: list}
	}
	rows, err := tx.Query(ctx, `
		SELECT `+sd.id()+`::text, mark_id::text, kind_id::text, mark, note_sealed, dated_on, valid_until, set_at FROM `+sd.marks+`
		WHERE `+sd.id()+` = ANY($1::uuid[]) ORDER BY set_at DESC, mark_id`, ids)
	if err != nil {
		return nil, err
	}
	var owner string
	var m mark
	var note []byte
	var until *time.Time
	_, err = pgx.ForEachRow(rows, []any{&owner, &m.id, &m.kind, &m.what, &note, &m.day, &until, &m.at}, func() error {
		x := m
		if x.until = day(until); note != nil {
			plain, err := s.keys.Open(note, crypto.AAD(owner, m.id))
			x.note, x.unreadable = string(plain), err != nil
		}
		r := out[owner]
		r.marks = append(r.marks, x)
		out[owner] = r
		return nil
	})
	return out, err
}

// note writes a mark in the place of the one of the same sort, but for paper, of which there is one for each time.
func (s *Service) note(ctx context.Context, tx pgx.Tx, now time.Time, userID string, w who, k kind, what, note string, on, until time.Time) error {
	if what != onPaper {
		if err := unmark(ctx, tx, w, k.id, what); err != nil {
			return err
		}
	}
	id := uuid.New().String()
	var sealed []byte
	if what != onPaper {
		if s.keys == nil {
			return people.ErrNoFieldKeys
		}
		var err error
		if sealed, err = s.keys.Seal([]byte(note), crypto.AAD(w.id, id)); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO `+w.side.marks+` (mark_id, `+w.side.id()+`, kind_id, mark, note_sealed, dated_on, valid_until, set_by, set_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $8::uuid, $9)`, id, w.id, k.id, what, sealed, on, none(until), userID, now)
	return err
}

func unmark(ctx context.Context, tx pgx.Tx, w who, kindID string, what ...string) error {
	_, err := tx.Exec(ctx, `DELETE FROM `+w.side.marks+` WHERE `+w.side.id()+` = $1::uuid AND kind_id = $2::uuid AND mark = ANY($3::text[])`, w.id, kindID, what)
	return err
}

// proto is the person as the caller sees her.
func (v view) proto(p session.Principal) *corev1.PersonDocuments {
	out := &corev1.PersonDocuments{Name: v.person.FirstName + " " + v.person.LastName, MayCorrect: v.sight.admin(), Left: v.person.left()}
	if v.side == team {
		out.UserId = v.person.ID
	} else {
		out.StudentId = v.person.ID
	}
	for _, k := range v.kinds {
		if !v.sight.reads(k) {
			continue
		}
		st := v.stands(k, v.person, v.record)
		x := &corev1.DocumentState{KindId: k.id, Name: k.name, Status: st.status, EndsOn: command.WireDay(st.ends), RunningOut: st.runningOut, PaperOk: k.paper, NeedsUntil: k.frequency == untilDay,
			Internal: k.internal, Archive: k.archive, Bin: k.bin, Required: k.required, MayMark: v.sight.checks(k), MaySend: v.maySend(k)}
		for _, d := range v.record.files {
			if d.KindID == k.id && (v.sight.admin() || d.RemovedAt.IsZero() && !d.Blocked) {
				x.Documents = append(x.Documents, v.document1(p, k, d))
			}
		}
		slices.Reverse(x.Documents)
		if m, ok := v.record.mark(k.id, notNeeded); ok && (v.sight.desk() || v.sight.own()) {
			x.Reason = m.note
		}
		if m, ok := v.record.mark(k.id, onPaper); ok {
			x.PaperOn = command.WireDay(m.day)
		}
		// She reads the remark until another one is sent, whatever else is there; it is for her and the office, as the reason is.
		if m, ok := v.record.mark(k.id, returned); ok && (v.sight.desk() || v.sight.own()) {
			x.Remark = m.note
		}
		fits := k.fits(v.person)
		if !k.letter.sentAt.IsZero() && fits && !k.stopped {
			x.LetterText, x.LetterFile, x.DueOn = k.letter.text, k.letter.name, command.WireDay(k.letter.dueOn)
		}
		// A kind that is not for her, or not any more, stands there only while something of it does.
		if fits && !k.stopped || len(x.Documents) > 0 || x.Reason != "" || x.Remark != "" || x.PaperOn != nil {
			out.States = append(out.States, x)
		}
	}
	return out
}

// maySend: a family and a member of the team for a kind that is for her, the office any.
func (v view) maySend(k kind) bool {
	return v.sight.own() && v.sight.reads(k) && !k.stopped && k.fits(v.person) || v.sight.checks(k)
}

// takesBack: whoever sent it, until it is checked.
func (v view) takesBack(p session.Principal, d documents.Document) bool {
	return v.sight.own() && d.ByFamily && d.Waiting() && d.UploadedByID == p.UserID
}

func (v view) document1(p session.Principal, k kind, d documents.Document) *corev1.SchoolDocument {
	kept := d.RemovedAt.IsZero() && !d.Blocked
	current, _ := v.holds(k, d.Day, d.Until)
	x := &corev1.SchoolDocument{DocumentId: d.ID, FileName: d.Name, SizeBytes: d.Size, DatedOn: command.WireDay(d.Day), ValidUntil: command.WireDay(d.Until), UploadedAt: stampOf(d.UploadedAt),
		CheckedAt: stampOf(d.CheckedAt), Unreadable: d.Failure != nil, Current: current && kept, Blocked: d.Blocked, MayOpen: d.Failure == nil,
		MayDelete: kept && (v.sight.checks(k) && !k.archive || v.takesBack(p, d)), MayCheck: kept && v.sight.checks(k) && d.Waiting()}
	if !v.sight.own() || d.UploadedByID == p.UserID {
		x.UploadedBy = d.UploadedBy
	}
	if !d.RemovedAt.IsZero() {
		x.InBinUntil = command.WireDay(command.Today(d.RemovedAt).AddDate(0, 0, BinDays))
	}
	return x
}

// GetDocuments reads the documents of one person. See the contract in documents.proto.
func (s *Service) GetDocuments(ctx context.Context, req *corev1.GetDocumentsRequest) (*corev1.GetDocumentsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	w, err := whose(req)
	if err != nil {
		return nil, err
	}
	out := &corev1.GetDocumentsResponse{}
	err = s.logged(ctx, "reading the documents", func(tx pgx.Tx, now time.Time) error {
		v, err := s.of(ctx, tx, now, p, w)
		if err != nil {
			return err
		}
		out.Documents, err = s.shown(ctx, tx, now, p, v)
		return err
	})
	if req.GetCard() && status.Code(err) == codes.PermissionDenied {
		// Whoever opens the page of a person asked for no document; she learns no more than that there is no card.
		return &corev1.GetDocumentsResponse{}, nil
	}
	return out, s.noted(ctx, p, w, purposeSeen, err, false)
}

// logged runs a read that the access log hears of, so its transaction writes and commits.
func (s *Service) logged(ctx context.Context, what string, do func(tx pgx.Tx, now time.Time) error) error {
	return s.run.Done(what, pgx.BeginFunc(ctx, s.pool, people.Asking(ctx, func(tx pgx.Tx) error { return do(tx, s.clock.Now()) })))
}

// shown is what the caller sees of a person, with the entry of the access log when a document, a reason or a remark is among it.
func (s *Service) shown(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, v view) (*corev1.PersonDocuments, error) {
	out := v.proto(p)
	var kept []childdata.Kept
	if v.side == children {
		var err error
		if kept, err = s.data.FilesOf(ctx, tx, now, p, v.person.ID); err != nil {
			return nil, err
		}
	}
	for _, k := range kept {
		out.Elsewhere = append(out.Elsewhere, &corev1.DocumentsElsewhere{About: k.About, Count: int32(k.Count), Waiting: int32(k.Waiting), NewestOn: command.WireDay(k.Newest)})
	}
	if !slices.ContainsFunc(out.States, func(x *corev1.DocumentState) bool { return len(x.Documents) > 0 || x.Reason != "" || x.Remark != "" }) {
		return out, nil
	}
	return out, logs(ctx, tx, now, p, v.sight, v.who(), accesslog.Read, purposeSeen, "")
}

// ListMyDocuments reads the documents of the caller's children, and her own when she works at the school. See the contract in documents.proto.
func (s *Service) ListMyDocuments(ctx context.Context, _ *corev1.ListMyDocumentsRequest) (*corev1.ListMyDocumentsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListMyDocumentsResponse{}
	return out, s.logged(ctx, "reading her documents", func(tx pgx.Tx, now time.Time) error {
		relations, err := people.GuardianRelations(ctx, tx, command.Today(now), p.UserID)
		if err != nil {
			return err
		}
		ids := []string{}
		for id := range relations.Guardian {
			ids = append(ids, id)
		}
		c, err := s.read(ctx, tx, now, children, ids)
		if err != nil {
			return err
		}
		sights, err := s.sights(ctx, tx, p, c)
		if err != nil {
			return err
		}
		records, err := s.records(ctx, tx, children, ids)
		if err != nil {
			return err
		}
		slices.SortFunc(ids, func(a, b string) int {
			return people.Naturally(c.people[a].FirstName+c.people[a].LastName, c.people[b].FirstName+c.people[b].LastName)
		})
		for _, id := range ids {
			if !sights[id].own() {
				continue
			}
			x, err := s.shown(ctx, tx, now, p, view{school: c, person: c.people[id], sight: sights[id], record: records[id]})
			if err != nil {
				return err
			}
			out.People = append(out.People, x)
		}
		if !p.Roles.Staff() {
			return nil
		}
		v, err := s.of(ctx, tx, now, p, who{team, p.UserID})
		if status.Code(err) == codes.PermissionDenied { // no member of the team today
			return nil
		} else if err != nil {
			return err
		}
		out.Own, err = s.shown(ctx, tx, now, p, v)
		return err
	})
}

const bytesPerPiece = 64 << 10

// send streams a file.
func send(ctx context.Context, answer func(*corev1.DocumentPiece) error, name, contentType string, file io.Reader) error {
	piece := &corev1.DocumentPiece{FileName: name, ContentType: contentType}
	for {
		data := make([]byte, bytesPerPiece)
		n, err := io.ReadFull(file, data)
		last := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if err != nil && !last {
			return err
		}
		if piece.Data = data[:n]; n > 0 {
			if err := answer(piece); err != nil {
				return status.FromContextError(ctx.Err()).Err()
			}
		}
		if last {
			return nil
		}
		piece = &corev1.DocumentPiece{}
	}
}

// opened answers with the file, or with "unreadable" when it does not open.
func (s *Service) opened(ctx context.Context, answer func(*corev1.DocumentPiece) error, name, contentType string, open func() (io.ReadCloser, error)) error {
	file, err := open()
	if err == nil {
		err = send(ctx, answer, name, contentType, file)
		_ = file.Close()
	}
	if err == nil || ctx.Err() != nil {
		return err
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	s.log.Error("papers: a stored file does not open", "class", "blob")
	return command.Refused("unreadable")
}

// OpenDocument opens a document. See the contract in documents.proto.
func (s *Service) OpenDocument(req *corev1.OpenDocumentRequest, stream grpc.ServerStreamingServer[corev1.OpenDocumentResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	w, err := whose(req)
	if err != nil {
		return err
	}
	id, err := canonical(req.GetDocumentId(), "document_id")
	if err != nil {
		return err
	}
	var d documents.Document
	unseen := false
	if err := s.logged(ctx, "opening a document", func(tx pgx.Tx, now time.Time) error {
		v, err := s.of(ctx, tx, now, p, w)
		if err != nil {
			return err
		}
		if err := fresh(ctx, tx, now, p, v.sight); err != nil {
			return err
		}
		if d, _, err = v.document(id); err != nil {
			unseen = errors.Is(err, hidden{})
			return err
		}
		action := accesslog.Read
		if d.Failure != nil {
			action = accesslog.Failed
		}
		return logs(ctx, tx, now, p, v.sight, w, action, purposeOpened, "")
	}); err != nil {
		return s.noted(ctx, p, w, purposeOpened, err, unseen)
	}
	return s.opened(ctx, func(p *corev1.DocumentPiece) error { return stream.Send(&corev1.OpenDocumentResponse{Piece: p}) },
		d.Name, d.ContentType, func() (io.ReadCloser, error) { return documents.Open(s.blobs, d) })
}

// OpenDocumentLetter opens the file of a letter: for the office, and for whoever got it. See the contract in documents.proto.
func (s *Service) OpenDocumentLetter(req *corev1.OpenDocumentLetterRequest, stream grpc.ServerStreamingServer[corev1.OpenDocumentLetterResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	id, err := canonical(req.GetKindId(), "kind_id")
	if err != nil {
		return err
	}
	var k kind
	if err := s.run.Read(ctx, "reading a letter", func(tx pgx.Tx, now time.Time) error {
		relations, err := people.GuardianRelations(ctx, tx, command.Today(now), p.UserID)
		if err != nil {
			return err
		}
		ids := []string{}
		for id := range relations.Guardian {
			ids = append(ids, id)
		}
		mine := false
		for _, sd := range sides {
			if sd == team {
				ids = []string{p.UserID}
			}
			c, err := s.read(ctx, tx, now, sd, ids)
			if err != nil {
				return err
			}
			x, ok := c.kind(id)
			if !ok {
				continue
			}
			k, mine = x, sight{role: deskRole(p)}.reads(x)
			sights, err := s.sights(ctx, tx, p, c)
			if err != nil {
				return err
			}
			for id, x := range c.people {
				mine = mine || sights[id].own() && sights[id].reads(k) && k.fits(x) && !k.letter.sentAt.IsZero()
			}
		}
		if !mine || k.letter.file == "" {
			return command.Missing("kind")
		}
		return people.AskAgain(ctx, tx)
	}); err != nil {
		return err
	}
	return s.opened(ctx, func(p *corev1.DocumentPiece) error { return stream.Send(&corev1.OpenDocumentLetterResponse{Piece: p}) },
		k.letter.name, k.letter.kind, func() (io.ReadCloser, error) { return s.blobs.OpenChecked(k.letter.file) })
}

// CheckDocument notes that the office has checked a document. See the contract in documents.proto.
func (s *Service) CheckDocument(ctx context.Context, req *corev1.CheckDocumentRequest) (*corev1.CheckDocumentResponse, error) {
	id, err := canonical(req.GetDocumentId(), "document_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.CheckDocumentResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "CheckDocument", req, out, func(tx pgx.Tx, p session.Principal, v view) error {
		d, k, err := v.document(id)
		if err != nil {
			return err
		}
		if !v.sight.checks(k) {
			return v.who().denied()
		}
		if first, err := v.side.store.Check(ctx, tx, v.now, d, p.UserID); err != nil || !first {
			return err
		}
		if err := unmark(ctx, tx, v.who(), k.id, notNeeded); err != nil {
			return err
		}
		return v.changed(ctx, tx, p, k, accesslog.Update, purposeChecked, "")
	})
}

// changed tells the open pages and the access log.
func (v view) changed(ctx context.Context, tx pgx.Tx, p session.Principal, k kind, action accesslog.Action, purpose, reason string) error {
	if err := v.announce(ctx, tx, k); err != nil {
		return err
	}
	return logs(ctx, tx, v.now, p, v.sight, v.who(), action, purpose, reason)
}

const maxNote = 300

// ReturnDocument sends a document back. See the contract in documents.proto.
func (s *Service) ReturnDocument(ctx context.Context, req *corev1.ReturnDocumentRequest) (*corev1.ReturnDocumentResponse, error) {
	id, err := canonical(req.GetDocumentId(), "document_id")
	if err != nil {
		return nil, err
	}
	remark, err := command.Name("remark", req.GetRemark(), maxNote)
	if err != nil {
		return nil, err
	}
	out := &corev1.ReturnDocumentResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "ReturnDocument", req, out, func(tx pgx.Tx, p session.Principal, v view) error {
		d, k, err := v.document(id)
		if err != nil {
			return err
		}
		if !v.sight.checks(k) {
			return v.who().denied()
		}
		if !d.RemovedAt.IsZero() || d.Blocked { // it would be gone for good, also from an archive
			return errNoDocument
		}
		if !d.Waiting() {
			return command.Refused("checked")
		}
		if err := v.side.store.Remove(ctx, tx, v.now, d); err != nil {
			return err
		}
		if err := s.note(ctx, tx, v.now, p.UserID, v.who(), k, returned, remark, v.today, time.Time{}); err != nil {
			return err
		}
		if !k.internal && v.person.reads() {
			if err := tellOwn(ctx, tx, v.now, p.UserID, v.who(), KindReturned); err != nil {
				return err
			}
		}
		return v.changed(ctx, tx, p, k, accesslog.Delete, purposeReturned, "")
	})
}

// DeleteDocument deletes a document. See the contract in documents.proto.
func (s *Service) DeleteDocument(ctx context.Context, req *corev1.DeleteDocumentRequest) (*corev1.DeleteDocumentResponse, error) {
	id, err := canonical(req.GetDocumentId(), "document_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.DeleteDocumentResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "DeleteDocument", req, out, func(tx pgx.Tx, p session.Principal, v view) error {
		d, k, err := v.document(id)
		if err != nil {
			return err
		}
		own := v.takesBack(p, d)
		switch {
		case !d.RemovedAt.IsZero():
			return errNoDocument
		case v.sight.own() && !own:
			if d.UploadedByID == p.UserID {
				return command.Refused("checked")
			}
			return v.who().denied()
		case !own && !v.sight.checks(k):
			return v.who().denied()
		case !own && k.archive:
			return command.Refused("archived")
		case own || !k.bin:
			err = v.side.store.Remove(ctx, tx, v.now, d)
		default:
			err = v.side.store.PutAside(ctx, tx, v.now, d, p.UserID)
		}
		if err != nil {
			return err
		}
		if !own && d.ByFamily && !k.internal && v.person.reads() {
			if err := tellOwn(ctx, tx, v.now, p.UserID, v.who(), KindRemoved, d.UploadedByID); err != nil {
				return err
			}
		}
		return v.changed(ctx, tx, p, k, accesslog.Delete, purposeRemoved, "")
	})
}

// SettleDeletedDocument restores a document or deletes it for good. See the contract in documents.proto.
func (s *Service) SettleDeletedDocument(ctx context.Context, req *corev1.SettleDeletedDocumentRequest) (*corev1.SettleDeletedDocumentResponse, error) {
	id, err := canonical(req.GetDocumentId(), "document_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.SettleDeletedDocumentResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SettleDeletedDocument", req, out, func(tx pgx.Tx, p session.Principal, v view) error {
		if !v.sight.admin() {
			return v.who().denied()
		}
		// What is in the bin or blocked is the work of the office page, also when it is her own.
		if err := fresh(ctx, tx, v.now, p, sight{role: asAdmin}); err != nil {
			return err
		}
		d, k, err := v.document(id)
		if err != nil {
			return err
		}
		if d.RemovedAt.IsZero() && !(d.Blocked && req.GetRestore()) {
			return errNoDocument
		}
		if k.archive && !req.GetRestore() {
			return command.Refused("archived")
		}
		if req.GetRestore() {
			if err := v.side.store.Restore(ctx, tx, d); err != nil {
				return err
			}
			return v.changed(ctx, tx, p, k, accesslog.Update, purposeRestored, "")
		}
		if err := v.side.store.Remove(ctx, tx, v.now, d); err != nil {
			return err
		}
		return v.changed(ctx, tx, p, k, accesslog.Delete, purposeRemoved, "")
	})
}

// CorrectDocument moves a document that was filed wrongly to the child or the member of the team it belongs to, or blocks it. See the contract in documents.proto.
func (s *Service) CorrectDocument(ctx context.Context, req *corev1.CorrectDocumentRequest) (*corev1.CorrectDocumentResponse, error) {
	id, err := canonical(req.GetDocumentId(), "document_id")
	if err != nil {
		return nil, err
	}
	reason, err := command.Name("reason", req.GetReason(), maxNote)
	if err != nil {
		return nil, err
	}
	to := req.GetTo()
	if to != "" {
		if to, err = canonical(to, "to"); err != nil {
			return nil, err
		}
	}
	from, err := whose(req)
	if err != nil {
		return nil, err
	}
	if to == from.id {
		return nil, command.Invalid("to")
	}
	var up *documents.Upload
	var unread error
	if to != "" {
		if up, unread = s.sealedFor(ctx, from, id, to); up != nil {
			defer up.Discard()
		}
	}
	out := &corev1.CorrectDocumentResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "CorrectDocument", req, out, func(tx pgx.Tx, p session.Principal, v view) error {
		if !v.sight.admin() {
			return v.who().denied()
		}
		if err := fresh(ctx, tx, v.now, p, sight{role: asAdmin}); err != nil {
			return err
		}
		d, k, err := v.document(id)
		if err != nil {
			return err
		}
		if !d.RemovedAt.IsZero() {
			return errNoDocument
		}
		if to == "" {
			if err := v.side.store.Block(ctx, tx, v.now, d); err != nil {
				return err
			}
			return v.changed(ctx, tx, p, k, accesslog.Update, purposeCorrected, reason)
		}
		if err := v.side.lock(ctx, tx, to); err != nil {
			return err
		}
		right, err := s.of(ctx, tx, v.now, p, who{v.side, to})
		if err != nil {
			return err
		}
		if !right.sight.admin() {
			return v.who().denied()
		}
		if up == nil {
			return unread
		}
		if err := up.Refile(ctx, tx, v.now, Shelf, d); errors.Is(err, documents.ErrTooMany) {
			return command.Refused("too_many")
		} else if err != nil {
			return err
		}
		if err := v.side.store.Remove(ctx, tx, v.now, d); err != nil {
			return err
		}
		if !d.Waiting() {
			if err := unmark(ctx, tx, right.who(), k.id, notNeeded); err != nil {
				return err
			}
		}
		if err := v.changed(ctx, tx, p, k, accesslog.Update, purposeCorrected, reason); err != nil {
			return err
		}
		return right.changed(ctx, tx, p, k, accesslog.Create, purposeCorrected, reason)
	})
}

// sealedFor seals the file of a document anew for the person it belongs to, because the seal of a file names whose it is. It runs before the command, so the file is noted as
// unused before anything can go wrong (documents.Take), and asks for no right: the command does, and without it the file is dropped. For a document that is not there, or
// not any more, the command has its own answer.
func (s *Service) sealedFor(ctx context.Context, from who, id, to string) (up *documents.Upload, err error) {
	var d documents.Document
	err = s.run.Read(ctx, "reading a document to move", func(tx pgx.Tx, _ time.Time) error {
		var err error
		if d, err = from.side.store.Of(ctx, tx, s.keys, Shelf, from.id, id); errors.Is(err, documents.ErrGone) {
			return errNoDocument
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	file, err := documents.Open(s.blobs, d)
	if err != nil {
		return nil, command.Refused("unreadable")
	}
	defer func() { _ = file.Close() }()
	if up, err = from.side.store.Take(ctx, s.pool, s.clock.Now(), s.blobs, s.keys, to, d.Name, file); err != nil {
		return nil, s.run.Done("sealing a document anew", err)
	}
	return up, nil
}

// SetDocumentMark notes that a kind is not needed or that the school has it on paper. See the contract in documents.proto.
func (s *Service) SetDocumentMark(ctx context.Context, req *corev1.SetDocumentMarkRequest) (*corev1.SetDocumentMarkResponse, error) {
	kindID, err := canonical(req.GetKindId(), "kind_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.SetDocumentMarkResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SetDocumentMark", req, out, func(tx pgx.Tx, p session.Principal, v view) error {
		k, ok := v.kind(kindID)
		if !ok {
			return command.Missing("kind")
		}
		if !v.sight.checks(k) {
			return v.who().denied()
		}
		switch req.GetMark() {
		case corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED:
			reason, err := command.Name("reason", req.GetReason(), maxNote)
			if err != nil {
				return err
			}
			if err := s.note(ctx, tx, v.now, p.UserID, v.who(), k, notNeeded, reason, v.today, time.Time{}); err != nil {
				return err
			}
			if err := unmark(ctx, tx, v.who(), k.id, returned); err != nil {
				return err
			}
		case corev1.DocumentMark_DOCUMENT_MARK_PAPER:
			on, until, err := v.dated(k, req)
			if err != nil {
				return err
			}
			if err := s.note(ctx, tx, v.now, p.UserID, v.who(), k, onPaper, "", on, until); err != nil {
				return err
			}
			if err := unmark(ctx, tx, v.who(), k.id, returned, notNeeded); err != nil {
				return err
			}
		default:
			// The note that is not needed, else the newest paper: what came on paper in earlier years stays.
			if _, err := tx.Exec(ctx, `
				DELETE FROM `+v.side.marks+` WHERE mark_id = (SELECT mark_id FROM `+v.side.marks+`
				    WHERE `+v.side.id()+` = $1::uuid AND kind_id = $2::uuid AND mark <> 'RETURNED' ORDER BY mark = 'NOT_NEEDED' DESC, dated_on DESC, mark_id DESC LIMIT 1)`, v.person.ID, k.id); err != nil {
				return err
			}
		}
		return v.changed(ctx, tx, p, k, accesslog.Update, purposeNoted, "")
	})
}

func (v view) dated(k kind, req *corev1.SetDocumentMarkRequest) (on, until time.Time, err error) {
	if !k.paper {
		return on, until, command.Refused("no_paper")
	}
	on, ok := command.Day(req.GetDay())
	if !ok || on.After(v.today) {
		return on, until, command.Invalid("day")
	}
	if k.frequency == untilDay {
		if until, ok = command.Day(req.GetValidUntil()); !ok || until.Before(on) {
			return on, until, command.Invalid("valid_until")
		}
	}
	return on, until, nil
}

// Excuse notes for the example data that a kind is not needed from a child.
func Excuse(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, now time.Time, userID, studentID, kindID, reason string) error {
	return (&Service{keys: keys}).note(ctx, tx, now, userID, who{children, studentID}, kind{id: kindID}, notNeeded, reason, command.Today(now), time.Time{})
}
