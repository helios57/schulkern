// Package documents is the sealed store for the documents of a child (REQ-CUST-GOV-073, REQ-TECH-SEC-005; ADR-24): a report somebody hands in as a
// PDF or a photo. It lies in core, so every feature that keeps such documents has them here, each on a shelf of its own (Shelf); it knows nothing of
// what they are about. Who may send, read, check and delete one is for the feature to decide, which also appends the entry of the access log and
// tells the people concerned.
//
// The file lies in the blob store sealed under a key of its own (crypto.SealFile). That key and the name of the file are one sealed value of the
// row, bound to the child and the document: the rotation of the field keys seals this value anew, and with the row the file is lost for good,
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
	// MaxPerShelf is how many documents a child has on a shelf.
	MaxPerShelf = 30
	// MaxName is the longest name, in characters.
	MaxName = 120
)

// Sealed is the column of the keys and the names (`schulkern rotate-keys`).
var Sealed = sealed.Column{Table: "student_documents", ID: "student_id", Column: "info_sealed", FieldColumn: "document_id", Label: "student_document", Health: true}

var (
	// ErrType is a file that is neither a PDF nor a JPEG or PNG picture.
	ErrType = errors.New("documents: not of an allowed type")
	// ErrTooLarge is a file of more than MaxBytes.
	ErrTooLarge = errors.New("documents: too large")
	// ErrTooMany is a child with MaxPerShelf documents.
	ErrTooMany = errors.New("documents: the shelf is full")
	// ErrGone is a document that is not there (any more).
	ErrGone = errors.New("documents: no such document")
)

// Document is a document of a child.
type Document struct {
	ID, StudentID string
	// Name is the name of the file, "" when it does not open now; Failure says why, as crypto.Keys.Open does.
	Name        string
	Failure     error
	ContentType string
	Size        int64
	// ByFamily: a guardian sent it.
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

// Upload is a file that has arrived sealed and belongs to nobody yet: Save makes it a document, Discard drops it and does nothing after Save.
type Upload struct {
	doc  Document
	keys *crypto.Keys
	file *blob.Received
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

// Take seals a file for a child while it arrives: neither the memory nor the disk ever holds it whole and open.
func Take(ctx context.Context, db blob.Beginner, now time.Time, blobs *blob.Store, keys *crypto.Keys, studentID, name string, r io.Reader) (*Upload, error) {
	in := bufio.NewReader(r)
	head, err := in.Peek(8)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("documents: reading the file: %w", err)
	}
	kind := typeOf(head)
	if kind == "" {
		return nil, ErrType
	}
	u := &Upload{keys: keys, doc: Document{ID: uuid.New().String(), StudentID: studentID, Name: clean(name, kind), ContentType: kind, key: crypto.NewFileKey()}}
	// What the camera wrote into a photo, like the place, stays outside.
	plain := &counter{r: pictures.Clean(kind, &counter{r: in})}
	stream, err := crypto.SealFile(u.doc.key, crypto.AAD(studentID, u.doc.ID), plain)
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

// Save puts the file on a shelf of the child. What a guardian sends waits for the office (Check). The caller holds the student's row
// (people.LockStudents).
func (u *Upload) Save(ctx context.Context, tx pgx.Tx, now time.Time, shelf Shelf, userID string, byFamily bool) (Document, error) {
	d := u.doc
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM student_documents WHERE student_id = $1::uuid AND shelf = $2`, d.StudentID, string(shelf)).Scan(&n); err != nil {
		return d, fmt.Errorf("documents: counting: %w", err)
	}
	if n >= MaxPerShelf {
		return d, ErrTooMany
	}
	info, err := u.keys.Seal(append(d.key[:], d.Name...), crypto.AAD(d.StudentID, d.ID))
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
	if _, err := tx.Exec(ctx, `
		INSERT INTO student_documents (document_id, student_id, shelf, info_sealed, file_sha256, content_type, size_bytes, by_family, uploaded_by, uploaded_at, checked_by, checked_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, NULLIF($9, '')::uuid, $10, NULLIF($11, '')::uuid, $12)`,
		d.ID, d.StudentID, string(shelf), info, d.file, d.ContentType, d.Size, byFamily, userID, now, checkedBy, stamp(d.CheckedAt)); err != nil {
		return d, fmt.Errorf("documents: writing: %w", err)
	}
	return d, nil
}

func stamp(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// OfEach returns the documents of the children on a shelf, by child, the oldest first; one that does not open stands there with its Failure.
func OfEach(ctx context.Context, db people.Querier, keys *crypto.Keys, shelf Shelf, studentIDs []string) (map[string][]Document, error) {
	rows, err := db.Query(ctx, `
		SELECT d.document_id::text, d.student_id::text, d.info_sealed, d.file_sha256, d.content_type, d.size_bytes, d.by_family, d.uploaded_at,
		       coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(u.user_id::text, ''), d.checked_at, coalesce(c.first_name || ' ' || c.last_name, '')
		FROM student_documents d LEFT JOIN users u ON u.user_id = d.uploaded_by LEFT JOIN users c ON c.user_id = d.checked_by
		WHERE d.shelf = $1 AND d.student_id = ANY($2::uuid[]) ORDER BY d.uploaded_at, d.document_id`, string(shelf), studentIDs)
	if err != nil {
		return nil, fmt.Errorf("documents: reading: %w", err)
	}
	out := map[string][]Document{}
	for rows.Next() {
		var d Document
		var info []byte
		var checked *time.Time
		if err := rows.Scan(&d.ID, &d.StudentID, &info, &d.file, &d.ContentType, &d.Size, &d.ByFamily, &d.UploadedAt, &d.UploadedBy, &d.UploadedByID, &checked, &d.CheckedBy); err != nil {
			rows.Close()
			return nil, fmt.Errorf("documents: reading: %w", err)
		}
		if checked != nil {
			d.CheckedAt = *checked
		}
		plain, err := keys.Open(info, crypto.AAD(d.StudentID, d.ID))
		if err == nil && len(plain) < len(d.key) {
			err = crypto.ErrOpen
		}
		if d.Failure = err; err == nil {
			d.Name = string(plain[copy(d.key[:], plain):])
		}
		out[d.StudentID] = append(out[d.StudentID], d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("documents: reading: %w", err)
	}
	return out, nil
}

// Of returns a document of a child on a shelf; ErrGone for none.
func Of(ctx context.Context, db people.Querier, keys *crypto.Keys, shelf Shelf, studentID, id string) (Document, error) {
	all, err := OfEach(ctx, db, keys, shelf, []string{studentID})
	if err != nil {
		return Document{}, err
	}
	for _, d := range all[studentID] {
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
	r, err := crypto.OpenFile(d.key, crypto.AAD(d.StudentID, d.ID), f)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return file{Reader: r, Closer: f}, nil
}

// Check notes that the office has looked at a document; false for one that was checked before.
func Check(ctx context.Context, tx pgx.Tx, now time.Time, d Document, userID string) (bool, error) {
	tag, err := tx.Exec(ctx, `UPDATE student_documents SET checked_by = $2::uuid, checked_at = greatest($3, uploaded_at) WHERE document_id = $1::uuid AND checked_at IS NULL`, d.ID, userID, now)
	if err != nil {
		return false, fmt.Errorf("documents: checking: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// Remove deletes documents. Without the row nobody opens the file any more; the sealed file goes some days later (blob.RemoveUnused).
func Remove(ctx context.Context, tx pgx.Tx, now time.Time, list ...Document) error {
	ids := make([]string, len(list))
	for i, d := range list {
		ids[i] = d.ID
	}
	return remove(ctx, tx, now, `document_id = ANY($1::uuid[])`, ids)
}

// Clear deletes every document of a child on a shelf.
func Clear(ctx context.Context, tx pgx.Tx, now time.Time, shelf Shelf, studentID string) error {
	return remove(ctx, tx, now, `student_id = $1::uuid AND shelf = $2`, studentID, string(shelf))
}

// ClearAll deletes every document there is, for the seed of a demo.
func ClearAll(ctx context.Context, tx pgx.Tx, now time.Time) error {
	return remove(ctx, tx, now, `true`)
}

func remove(ctx context.Context, tx pgx.Tx, now time.Time, where string, args ...any) error {
	rows, err := tx.Query(ctx, `DELETE FROM student_documents WHERE `+where+` RETURNING file_sha256`, args...)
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
