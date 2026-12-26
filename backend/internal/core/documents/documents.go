// Package documents is the sealed store for the documents of a person (REQ-CUST-GOV-073, REQ-TECH-SEC-005; ADR-24): a report somebody hands in as a
// PDF or a photo. It lies in core, so whoever keeps such documents has them here, each on a shelf of its own (Shelf); it knows nothing of
// what they are about. There is a store for the documents of a child (Children) and one for those of a member of the team (Team). Who may send, read, check and
// delete one is for the feature to decide, which also appends the entry of the access log and tells the people concerned.
//
// The file lies in the blob store sealed under a key of its own (crypto.SealFile). That key and the name of the file are one sealed value of the
// row, bound to the person and the document: the rotation of the field keys seals this value anew, and with the row the file is lost for good,
// also where a backup still holds it.
package documents

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/pictures"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// Shelf is where a feature keeps its documents.
type Shelf string

const (
	// MaxBytes is the largest file: a scan of some pages, or a photo.
	MaxBytes = 20 << 20
	// MaxPerShelf is how many documents a person has on a shelf, on the shelf of the school's kinds of each kind.
	MaxPerShelf = 30
	// MaxName is the longest name, in characters.
	MaxName = 120
)

// Store holds the documents of one sort of people. Sealed is the column of the keys and the names (`schulkern rotate-keys`).
type Store struct{ Sealed sealed.Column }

// Children is the store for the documents of the children.
var Children = Store{sealed.Column{Table: "student_documents", ID: "student_id", Column: "info_sealed", FieldColumn: "document_id", Label: "student_document", Health: true}}

// Team is the store for the documents of the members of the team.
var Team = Store{sealed.Column{Table: "staff_documents", ID: "user_id", Column: "info_sealed", FieldColumn: "document_id", Label: "staff_document"}}

var (
	// ErrType is a file that is neither a PDF nor a JPEG or PNG picture.
	ErrType = errors.New("documents: not of an allowed type")
	// ErrTooLarge is a file of more than MaxBytes.
	ErrTooLarge = errors.New("documents: too large")
	// ErrTooMany is a person with MaxPerShelf documents.
	ErrTooMany = errors.New("documents: the shelf is full")
	// ErrGone is a document that is not there (any more).
	ErrGone = errors.New("documents: no such document")
)

// Filed is what a document of the school's kinds has beside its file (package papers); a feature leaves it empty.
type Filed struct {
	KindID string
	// Day is the day it is dated, Until the last day it holds, zero for none.
	Day, Until time.Time
}

// Document is a document of the person Owner.
type Document struct {
	ID, Owner string
	Filed
	// RemovedAt is when it went to the bin, zero for one that is not there; Blocked: it was filed wrongly, and only the school leadership sees it.
	RemovedAt time.Time
	Blocked   bool
	// Name is the name of the file, "" when it does not open now; Failure says why, as crypto.Keys.Open does.
	Name        string
	Failure     error
	ContentType string
	Size        int64
	// ByFamily: a guardian sent it, or the person herself.
	ByFamily bool
	// UploadedBy is the name of whoever sent it, UploadedByID her account; both "" for one that is gone.
	UploadedAt               time.Time
	UploadedBy, UploadedByID string
	// CheckedAt is when the office checked it, zero while it waits.
	CheckedAt time.Time
	CheckedBy string

	key  crypto.FileKey
	file string
}

// Waiting: the office has not checked it yet.
func (d Document) Waiting() bool { return d.CheckedAt.IsZero() }

// extensions are the endings of the allowed types; the first one is written behind a name that has another.
var extensions = map[string][]string{"application/pdf": {".pdf"}, "image/jpeg": {".jpg", ".jpeg"}, "image/png": {".png"}}

// typeOf reads the type from the first bytes, never from the name; "" for any other.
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

// clean makes one line without a path of a name, with the ending of what the file is.
func clean(name, kind string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' {
			return ' '
		}
		return r
	}, name)), " ")
	ending := path.Ext(name)
	if !slices.Contains(extensions[kind], strings.ToLower(ending)) {
		ending = extensions[kind][0]
	} else {
		name = strings.TrimSuffix(name, ending)
	}
	if name = strings.Trim(name, ". "); name == "" {
		name = "Dokument"
	}
	if r := []rune(name); len(r) > MaxName-len(ending) {
		name = string(r[:MaxName-len(ending)])
	}
	return name + ending
}

// Named is the name as a document has it and the type of a file by its first bytes; ErrType for one that no document may be.
func Named(name string, head []byte) (clear, contentType string, err error) {
	if contentType = typeOf(head); contentType == "" {
		return "", "", ErrType
	}
	return clean(name, contentType), contentType, nil
}

// Upload is a file that has arrived sealed and belongs to nobody yet: Save makes it a document, Discard drops it and does nothing after Save.
type Upload struct {
	store Store
	doc   Document
	keys  *crypto.Keys
	file  *blob.Received
}

// counter counts what passes and ends with ErrTooLarge.
type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if c.n += int64(n); c.n > MaxBytes {
		return n, ErrTooLarge
	}
	return n, err
}

// Take seals a file for a person while it arrives: neither the memory nor the disk ever holds it whole and open.
func (s Store) Take(ctx context.Context, db blob.Beginner, now time.Time, blobs *blob.Store, keys *crypto.Keys, owner, name string, r io.Reader) (*Upload, error) {
	in := bufio.NewReader(r)
	head, err := in.Peek(8)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("documents: reading the file: %w", err)
	}
	kind := typeOf(head)
	if kind == "" {
		return nil, ErrType
	}
	u := &Upload{store: s, keys: keys, doc: Document{ID: uuid.New().String(), Owner: owner, Name: clean(name, kind), ContentType: kind, key: crypto.NewFileKey()}}
	// What the camera wrote into a photo, like the place, stays outside.
	plain := &counter{r: pictures.Clean(kind, &counter{r: in})}
	stream, err := crypto.SealFile(u.doc.key, crypto.AAD(owner, u.doc.ID), plain)
	if err != nil {
		return nil, err
	}
	if u.file, err = blobs.Receive(stream, 2*MaxBytes, func([]byte) error { return nil }); err != nil {
		if errors.Is(err, pictures.ErrPicture) {
			err = ErrType
		}
		return nil, err
	}
	// The file is marked as unused before it gets its name: whatever becomes of the transaction that keeps it, also when the call or the server ends in the
	// middle, the clean-up takes it, unless a document names it by then.
	if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return blob.MarkUnused(ctx, tx, now, []string{u.file.Key}) }); err != nil {
		u.Discard()
		return nil, fmt.Errorf("documents: noting the file: %w", err)
	}
	u.doc.Size, u.doc.file = plain.n, u.file.Key
	return u, nil
}

// Discard drops a file that became no document.
func (u *Upload) Discard() { u.file.Discard() }

// Save puts the file on a shelf of the person. What a guardian or the person herself sends waits for the office (Check). The caller holds the
// person's row.
func (u *Upload) Save(ctx context.Context, tx pgx.Tx, now time.Time, shelf Shelf, userID string, byFamily bool) (Document, error) {
	return u.File(ctx, tx, now, shelf, userID, byFamily, Filed{})
}

// File is Save for a document of the school's kinds.
func (u *Upload) File(ctx context.Context, tx pgx.Tx, now time.Time, shelf Shelf, userID string, byFamily bool, filed Filed) (Document, error) {
	d := u.doc
	table, owner := u.store.Sealed.Table, u.store.Sealed.ID
	d.Filed = filed
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE `+owner+` = $1::uuid AND shelf = $2 AND kind_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND removed_at IS NULL`,
		d.Owner, string(shelf), filed.KindID).Scan(&n); err != nil {
		return d, fmt.Errorf("documents: counting: %w", err)
	}
	if n >= MaxPerShelf {
		return d, ErrTooMany
	}
	info, err := u.keys.Seal(append(d.key[:], d.Name...), crypto.AAD(d.Owner, d.ID))
	if err != nil {
		return d, err
	}
	// The file gets its name in the transaction that refers to it, so the clean-up never takes it in between.
	if err := blob.LockWrite(ctx, tx); err != nil {
		return d, fmt.Errorf("documents: writing: %w", err)
	}
	if err := u.file.Store(); err != nil {
		return d, err
	}
	d.UploadedAt, d.UploadedByID, d.ByFamily = now, userID, byFamily
	checkedBy := ""
	if !byFamily {
		d.CheckedAt, checkedBy = now, userID
	}
	// Each table is spelled out with the column that names the file: the clean-up keeps what stands there, and a test of the migrations reads it here.
	into := `INSERT INTO student_documents (file_sha256, student_id, `
	if table == Team.Sealed.Table {
		into = `INSERT INTO staff_documents (file_sha256, user_id, `
	}
	if _, err := tx.Exec(ctx, into+`document_id, shelf, info_sealed, content_type, size_bytes, by_family, uploaded_by, uploaded_at, checked_by, checked_at,
		                       kind_id, dated_on, valid_until)
		VALUES ($5, $2::uuid, $1::uuid, $3, $4, $6, $7, $8, NULLIF($9, '')::uuid, $10, NULLIF($11, '')::uuid, $12, NULLIF($13, '')::uuid, $14, $15)`,
		d.ID, d.Owner, string(shelf), info, d.file, d.ContentType, d.Size, byFamily, userID, now, checkedBy, stamp(d.CheckedAt), filed.KindID, stamp(filed.Day), stamp(filed.Until)); err != nil {
		return d, fmt.Errorf("documents: writing: %w", err)
	}
	return d, nil
}

// Refile is File for a document that was filed for the wrong person: it keeps who sent it and when, and whether it was checked, so one that waits goes on waiting. The caller
// removes the old one afterwards.
func (u *Upload) Refile(ctx context.Context, tx pgx.Tx, now time.Time, shelf Shelf, was Document) error {
	d, err := u.File(ctx, tx, now, shelf, "", true, was.Filed)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE `+u.store.Sealed.Table+` n SET by_family = o.by_family, uploaded_by = o.uploaded_by, uploaded_at = o.uploaded_at, checked_by = o.checked_by, checked_at = o.checked_at
		FROM `+u.store.Sealed.Table+` o WHERE n.document_id = $1::uuid AND o.document_id = $2::uuid`, d.ID, was.ID); err != nil {
		return fmt.Errorf("documents: moving: %w", err)
	}
	return nil
}

func stamp(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// OfEach returns the documents of the people on a shelf, by person, the oldest first; one that does not open stands there with its Failure.
func (s Store) OfEach(ctx context.Context, db people.Querier, keys *crypto.Keys, shelf Shelf, owners []string) (map[string][]Document, error) {
	rows, err := db.Query(ctx, `
		SELECT d.document_id::text, d.`+s.Sealed.ID+`::text, d.info_sealed, d.file_sha256, d.content_type, d.size_bytes, d.by_family, d.uploaded_at,
		       coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(u.user_id::text, ''), d.checked_at, coalesce(c.first_name || ' ' || c.last_name, ''),
		       coalesce(d.kind_id::text, ''), d.dated_on, d.valid_until, d.removed_at, d.blocked_at IS NOT NULL
		FROM `+s.Sealed.Table+` d LEFT JOIN users u ON u.user_id = d.uploaded_by LEFT JOIN users c ON c.user_id = d.checked_by
		WHERE d.shelf = $1 AND d.`+s.Sealed.ID+` = ANY($2::uuid[]) ORDER BY d.uploaded_at, d.document_id`, string(shelf), owners)
	if err != nil {
		return nil, fmt.Errorf("documents: reading: %w", err)
	}
	out := map[string][]Document{}
	for rows.Next() {
		var d Document
		var info []byte
		var checked, day, until, removed *time.Time
		if err := rows.Scan(&d.ID, &d.Owner, &info, &d.file, &d.ContentType, &d.Size, &d.ByFamily, &d.UploadedAt, &d.UploadedBy, &d.UploadedByID, &checked, &d.CheckedBy,
			&d.KindID, &day, &until, &removed, &d.Blocked); err != nil {
			rows.Close()
			return nil, fmt.Errorf("documents: reading: %w", err)
		}
		for at, into := range map[*time.Time]*time.Time{checked: &d.CheckedAt, day: &d.Day, until: &d.Until, removed: &d.RemovedAt} {
			if at != nil {
				*into = *at
			}
		}
		plain, err := keys.Open(info, crypto.AAD(d.Owner, d.ID))
		if err == nil && len(plain) < len(d.key) {
			err = crypto.ErrOpen
		}
		if d.Failure = err; err == nil {
			d.Name = string(plain[copy(d.key[:], plain):])
		}
		out[d.Owner] = append(out[d.Owner], d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("documents: reading: %w", err)
	}
	return out, nil
}

// Of returns a document of a person on a shelf; ErrGone for none.
func (s Store) Of(ctx context.Context, db people.Querier, keys *crypto.Keys, shelf Shelf, owner, id string) (Document, error) {
	all, err := s.OfEach(ctx, db, keys, shelf, []string{owner})
	if err != nil {
		return Document{}, err
	}
	for _, d := range all[owner] {
		if d.ID == id {
			return d, nil
		}
	}
	return Document{}, ErrGone
}

// file is an opened document.
type file struct {
	io.Reader
	io.Closer
}

// Open opens the file of a document that Of or OfEach returned. The caller closes it.
func Open(blobs *blob.Store, d Document) (io.ReadCloser, error) {
	if d.Failure != nil {
		return nil, d.Failure
	}
	f, err := blobs.OpenChecked(d.file)
	if err != nil {
		return nil, err
	}
	r, err := crypto.OpenFile(d.key, crypto.AAD(d.Owner, d.ID), f)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return file{Reader: r, Closer: f}, nil
}

// Check notes that the office has looked at a document; false for one that was checked before.
func (s Store) Check(ctx context.Context, tx pgx.Tx, now time.Time, d Document, userID string) (bool, error) {
	tag, err := tx.Exec(ctx, `UPDATE `+s.Sealed.Table+` SET checked_by = $2::uuid, checked_at = greatest($3, uploaded_at) WHERE document_id = $1::uuid AND checked_at IS NULL`, d.ID, userID, now)
	if err != nil {
		return false, fmt.Errorf("documents: checking: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// Remove deletes documents. Without the row nobody opens the file any more; the sealed file goes some days later (blob.RemoveUnused).
func (s Store) Remove(ctx context.Context, tx pgx.Tx, now time.Time, list ...Document) error {
	ids := make([]string, len(list))
	for i, d := range list {
		ids[i] = d.ID
	}
	return s.remove(ctx, tx, now, `document_id = ANY($1::uuid[])`, ids)
}

// Clear deletes every document of a person on a shelf.
func (s Store) Clear(ctx context.Context, tx pgx.Tx, now time.Time, shelf Shelf, owner string) error {
	return s.remove(ctx, tx, now, s.Sealed.ID+` = $1::uuid AND shelf = $2`, owner, string(shelf))
}

// ClearAll deletes every document there is, for the seed of a demo.
func (s Store) ClearAll(ctx context.Context, tx pgx.Tx, now time.Time) error {
	return s.remove(ctx, tx, now, `true`)
}

// Empty deletes what went to the bin on the day or before it, but nothing of a kind that archives by now.
func (s Store) Empty(ctx context.Context, tx pgx.Tx, now, day time.Time) error {
	return s.remove(ctx, tx, now, `(removed_at AT TIME ZONE 'Europe/Zurich')::date <= $1::date AND NOT EXISTS (SELECT 1 FROM document_kinds k WHERE k.kind_id = `+s.Sealed.Table+`.kind_id AND k.archive)`, day)
}

// ClearKind deletes every document of a kind of the people, also those in the bin.
func (s Store) ClearKind(ctx context.Context, tx pgx.Tx, now time.Time, kindID string, owners []string) error {
	return s.remove(ctx, tx, now, `kind_id = $1::uuid AND `+s.Sealed.ID+` = ANY($2::uuid[])`, kindID, owners)
}

// PutAside puts a document into the bin, out of which Restore takes it again.
func (s Store) PutAside(ctx context.Context, tx pgx.Tx, now time.Time, d Document, userID string) error {
	return s.set(ctx, tx, d, `removed_at = $2, removed_by = $3::uuid`, now, userID)
}

// Restore takes a document out of the bin, or one that is blocked back.
func (s Store) Restore(ctx context.Context, tx pgx.Tx, d Document) error {
	return s.set(ctx, tx, d, `removed_at = NULL, removed_by = NULL, blocked_at = CASE WHEN removed_at IS NULL THEN NULL ELSE blocked_at END`)
}

// Block keeps a document that was filed wrongly from everybody but the school leadership; it stays, and so does its file.
func (s Store) Block(ctx context.Context, tx pgx.Tx, now time.Time, d Document) error {
	return s.set(ctx, tx, d, `blocked_at = $2`, now)
}

func (s Store) set(ctx context.Context, tx pgx.Tx, d Document, what string, args ...any) error {
	if _, err := tx.Exec(ctx, `UPDATE `+s.Sealed.Table+` SET `+what+` WHERE document_id = $1::uuid`, append([]any{d.ID}, args...)...); err != nil {
		return fmt.Errorf("documents: changing: %w", err)
	}
	return nil
}

func (s Store) remove(ctx context.Context, tx pgx.Tx, now time.Time, where string, args ...any) error {
	rows, err := tx.Query(ctx, `DELETE FROM `+s.Sealed.Table+` WHERE `+where+` RETURNING file_sha256`, args...)
	if err != nil {
		return fmt.Errorf("documents: deleting: %w", err)
	}
	files, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("documents: deleting: %w", err)
	}
	if err := blob.MarkUnused(ctx, tx, now, files); err != nil {
		return fmt.Errorf("documents: deleting: %w", err)
	}
	return nil
}
