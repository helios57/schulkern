package documents_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	shelf  documents.Shelf = "REPORTS"
	secret                 = "Abklärung vom Mai"
)

var report = append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(secret+"\n"), 9000)...) // more than one chunk

// place is a school with a blob directory.
type place struct {
	t                 *testing.T
	pool              *pgxpool.Pool
	dir               string
	blobs             *blob.Store
	keys              *crypto.Keys
	leo, nora, mirjam string
}

func newPlace(t *testing.T) *place {
	t.Helper()
	p := &place{t: t, pool: testfx.NewPool(t), dir: t.TempDir()}
	var err error
	if p.blobs, err = blob.Open(p.dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.blobs.Close() })
	if p.keys, err = crypto.ParseKeys(crypto.NewKeySpec()); err != nil {
		t.Fatal(err)
	}
	if err := p.pool.QueryRow(context.Background(), `SELECT (SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'),
		(SELECT student_id::text FROM students WHERE first_name = 'Norah'), (SELECT user_id::text FROM users WHERE first_name = 'Mirjam')`).Scan(&p.leo, &p.nora, &p.mirjam); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *place) in(do func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(context.Background(), p.pool, do)
}

func (p *place) add(student, name string, data []byte, byFamily bool) (documents.Document, error) {
	u, err := documents.Children.Take(context.Background(), p.pool, testfx.FixtureStart(), p.blobs, p.keys, student, name, bytes.NewReader(data))
	if err != nil {
		return documents.Document{}, err
	}
	defer u.Discard()
	var d documents.Document
	err = p.in(func(tx pgx.Tx) (err error) {
		d, err = u.Save(context.Background(), tx, testfx.FixtureStart(), shelf, p.mirjam, byFamily)
		return err
	})
	return d, err
}

func (p *place) of(student string) []documents.Document {
	p.t.Helper()
	all, err := documents.Children.OfEach(context.Background(), p.pool, p.keys, shelf, []string{student})
	if err != nil {
		p.t.Fatal(err)
	}
	return all[student]
}

func (p *place) read(d documents.Document) ([]byte, error) {
	r, err := documents.Open(p.blobs, d)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(r)
}

// files are the files in the store.
func (p *place) files() []string {
	p.t.Helper()
	var out []string
	if err := filepath.WalkDir(p.dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, path)
		}
		return err
	}); err != nil {
		p.t.Fatal(err)
	}
	return out
}

// REQ-CUST-GOV-073 (UJ-06.E85): a document lies sealed on the disk and in the database, opens only for its child, and is gone with its row.
func TestDocuments_sealedAndRead(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	ctx, now := context.Background(), testfx.FixtureStart()
	d, err := p.add(p.leo, `C:\Eltern\Bericht  Leo.PDF`, report, true)
	if err != nil || d.Name != "Bericht Leo.PDF" || d.ContentType != "application/pdf" || d.Size != int64(len(report)) || !d.Waiting() {
		t.Fatalf("added: %+v, %v", d, err)
	}
	files := p.files()
	if len(files) != 1 {
		t.Fatalf("the store holds %v", files)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil || bytes.Contains(raw, []byte(secret)) || bytes.HasPrefix(raw, []byte("%PDF")) {
		t.Errorf("the file lies open on the disk, %v", err)
	}
	var row string
	if err := p.pool.QueryRow(ctx, `SELECT d::text FROM student_documents d`).Scan(&row); err != nil || strings.Contains(row, "Bericht") || strings.Contains(row, "42657269636874") {
		t.Errorf("the row holds the name of the file: %s, %v", row, err)
	}
	got := p.of(p.leo)
	if len(got) != 1 || got[0].ID != d.ID || got[0].Name != d.Name || got[0].UploadedBy != "Mirjam Keller" || got[0].UploadedByID != p.mirjam || !got[0].ByFamily || !got[0].Waiting() {
		t.Fatalf("read: %+v", got)
	}
	if data, err := p.read(got[0]); err != nil || !bytes.Equal(data, report) {
		t.Errorf("opens to %d bytes, %v", len(data), err)
	}
	if one, err := documents.Children.Of(ctx, p.pool, p.keys, shelf, p.leo, d.ID); err != nil || one.Name != d.Name {
		t.Errorf("one: %+v, %v", one, err)
	}
	for name, x := range map[string][2]string{"another child": {string(shelf), p.nora}, "another shelf": {"OTHERS", p.leo}} {
		if _, err := documents.Children.Of(ctx, p.pool, p.keys, documents.Shelf(x[0]), x[1], d.ID); !errors.Is(err, documents.ErrGone) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Checked once, by whom and when.
	for _, first := range []bool{true, false} {
		if err := p.in(func(tx pgx.Tx) error {
			ok, err := documents.Children.Check(ctx, tx, now.Add(time.Hour), d, p.mirjam)
			if ok != first {
				t.Errorf("checked: %t, want %t", ok, first)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got = p.of(p.leo); got[0].Waiting() || got[0].CheckedBy != "Mirjam Keller" || !got[0].CheckedAt.Equal(now.Add(time.Hour)) {
		t.Errorf("checked: %+v", got[0])
	}
	// A row copied to another child does not open there.
	if _, err := p.pool.Exec(ctx, `UPDATE student_documents SET student_id = $1::uuid`, p.nora); err != nil {
		t.Fatal(err)
	}
	moved := p.of(p.nora)
	if len(moved) != 1 || !errors.Is(moved[0].Failure, crypto.ErrOpen) || moved[0].Name != "" {
		t.Fatalf("moved to another child: %+v", moved)
	}
	if _, err := p.read(moved[0]); !errors.Is(err, crypto.ErrOpen) {
		t.Errorf("a file whose key does not open: %v", err)
	}
	// Deleted: the file waits its days and goes, although nothing else remembers it.
	if err := p.in(func(tx pgx.Tx) error { return documents.Children.Remove(ctx, tx, now, moved[0]) }); err != nil {
		t.Fatal(err)
	}
	if n, err := p.blobs.RemoveUnused(ctx, p.pool, now.Add(blob.Grace-time.Hour)); err != nil || n != 0 || len(p.files()) != 1 {
		t.Errorf("too early: %d, %v", n, err)
	}
	if n, err := p.blobs.RemoveUnused(ctx, p.pool, now.Add(blob.Grace)); err != nil || n != 1 || len(p.files()) != 0 {
		t.Errorf("after its days: %d, %v", n, err)
	}
}

// What is no document, or too large, leaves nothing behind; a shelf has an end, and an office that files something checks it at once.
func TestDocuments_refused(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	ctx, now := context.Background(), testfx.FixtureStart()
	broken := errors.New("the network is gone")
	for name, x := range map[string]struct {
		body io.Reader
		want error
	}{
		"a text":            {strings.NewReader("Bericht"), documents.ErrType},
		"nothing":           {strings.NewReader(""), documents.ErrType},
		"a program":         {strings.NewReader("MZ" + strings.Repeat("x", 600)), documents.ErrType},
		"half a photo":      {strings.NewReader(photo(t, false)[:200]), documents.ErrType},
		"too large":         {io.MultiReader(strings.NewReader("%PDF-"), io.LimitReader(zeros{}, documents.MaxBytes)), documents.ErrTooLarge},
		"broken":            {iotest.ErrReader(broken), broken},
		"broken on its way": {io.MultiReader(bytes.NewReader(report), iotest.ErrReader(broken)), broken},
	} {
		if _, err := documents.Children.Take(context.Background(), p.pool, testfx.FixtureStart(), p.blobs, p.keys, p.leo, "x.pdf", x.body); !errors.Is(err, x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, x := range map[string][2]string{
		"Foto.JPEG": {photo(t, false), "Foto.JPEG"}, "scan": {drawing(t), "scan.png"}, "bericht.pdf": {photo(t, false), "bericht.pdf.jpg"},
		"../..": {"%PDF-1", "Dokument.pdf"}, "a\nb\x00.pdf": {"%PDF-", "a b.pdf"}, strings.Repeat("ä", 300): {"%PDF-", strings.Repeat("ä", 116) + ".pdf"},
	} {
		d, err := p.add(p.leo, name, []byte(x[0]), false)
		if err != nil || d.Name != x[1] || d.Waiting() {
			t.Errorf("%q: %q, waiting %t, %v", name, d.Name, d.Waiting(), err)
		}
	}
	for range documents.MaxPerShelf - 6 {
		if _, err := p.add(p.leo, "x.pdf", report[:100], true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.add(p.leo, "x.pdf", report[:100], true); !errors.Is(err, documents.ErrTooMany) {
		t.Errorf("one too many: %v", err)
	}
	if got := len(p.files()); got != documents.MaxPerShelf {
		t.Errorf("%d files for %d documents", got, documents.MaxPerShelf)
	}
	if err := p.in(func(tx pgx.Tx) error {
		return errors.Join(documents.Children.Clear(ctx, tx, now, "OTHERS", p.leo), documents.Children.Clear(ctx, tx, now, shelf, p.nora))
	}); err != nil || len(p.of(p.leo)) != documents.MaxPerShelf {
		t.Errorf("another shelf and another child took them along: %v", err)
	}
	if err := p.in(func(tx pgx.Tx) error { return documents.Children.Clear(ctx, tx, now, shelf, p.leo) }); err != nil || len(p.of(p.leo)) != 0 {
		t.Errorf("cleared: %v", err)
	}
	if _, err := p.add(p.nora, "x.pdf", report, true); err != nil {
		t.Fatal(err)
	}
	if err := p.in(func(tx pgx.Tx) error { return documents.Children.ClearAll(ctx, tx, now) }); err != nil || len(p.of(p.nora)) != 0 {
		t.Errorf("all cleared: %v", err)
	}
	// One more than the documents: the one too many was marked when it arrived.
	if n, err := p.blobs.RemoveUnused(ctx, p.pool, now.Add(blob.Grace)); err != nil || n != documents.MaxPerShelf+2 || len(p.files()) != 0 {
		t.Errorf("the files: %d, %v, %v", n, err, p.files())
	}
	// A file that is not on the disk any more, and one that is another.
	d, err := p.add(p.leo, "x.pdf", report, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.files()[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := p.read(p.of(p.leo)[0]); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a lost file of %s: %v", d.ID, err)
	}
	// Without a key nothing is kept.
	u, err := documents.Children.Take(context.Background(), p.pool, testfx.FixtureStart(), p.blobs, &crypto.Keys{}, p.leo, "x.pdf", bytes.NewReader(report))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.in(func(tx pgx.Tx) error { _, err := u.Save(ctx, tx, now, shelf, p.mirjam, true); return err }); err == nil {
		t.Error("kept without a key")
	}
	u.Discard()
	// A transaction that is over: every call says so.
	if u, err = documents.Children.Take(context.Background(), p.pool, testfx.FixtureStart(), p.blobs, p.keys, p.leo, "x.pdf", bytes.NewReader(report)); err != nil {
		t.Fatal(err)
	}
	defer u.Discard()
	over, err := p.pool.Begin(ctx)
	if err != nil || over.Rollback(ctx) != nil {
		t.Fatal(err)
	}
	for name, do := range map[string]func() error{
		"Save":  func() error { _, err := u.Save(ctx, over, now, shelf, p.mirjam, true); return err },
		"Check": func() error { _, err := documents.Children.Check(ctx, over, now, d, p.mirjam); return err },
		"Clear": func() error { return documents.Children.Clear(ctx, over, now, shelf, p.leo) },
	} {
		if err := do(); !errors.Is(err, pgx.ErrTxClosed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A child who is not there (any more), and a file that was dropped before it was kept.
	if _, err := p.add(uuid.New().String(), "x.pdf", report, true); err == nil {
		t.Error("kept for nobody")
	}
	u.Discard()
	if err := p.in(func(tx pgx.Tx) error { _, err := u.Save(ctx, tx, now, shelf, p.mirjam, true); return err }); err == nil {
		t.Error("kept without its file")
	}
	p.pool.Close()
	if _, err := documents.Children.OfEach(ctx, p.pool, p.keys, shelf, []string{p.leo}); err == nil {
		t.Error("read without a database")
	}
	if _, err := documents.Children.Of(ctx, p.pool, p.keys, shelf, p.leo, d.ID); err == nil || errors.Is(err, documents.ErrGone) {
		t.Errorf("one without a database: %v", err)
	}
}

// photo is a small photo, with or without the place where the camera took it.
func photo(t *testing.T, placed bool) string {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 32, 32)), nil); err != nil {
		t.Fatal(err)
	}
	if !placed {
		return b.String()
	}
	note := "Exif\x00\x00" + where
	return b.String()[:2] + "\xff\xe1" + string([]byte{0, byte(len(note) + 2)}) + note + b.String()[2:]
}

func drawing(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

const where = "MM Fundort 46.8065 N 7.1620 E"

// What the camera wrote into a photo, like the place, is not in the document (REQ-CUST-GOV-073).
func TestDocuments_withoutThePlaceOfAPhoto(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	d, err := p.add(p.leo, "Foto.jpg", []byte(photo(t, true)), true)
	if err != nil {
		t.Fatal(err)
	}
	data, err := p.read(d)
	if err != nil || bytes.Contains(data, []byte("Fundort")) || string(data) != photo(t, false) || d.Size != int64(len(data)) {
		t.Errorf("%d bytes of %d, with the place %t, %v", len(data), d.Size, bytes.Contains(data, []byte("Fundort")), err)
	}
}

// A file whose transaction fails, or whose call ends in the middle, is taken by the clean-up; one that a document names is not.
func TestDocuments_nothingStaysOfAnUploadThatFailed(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	now := testfx.FixtureStart()
	if _, err := p.add(p.leo, "bleibt.pdf", report, true); err != nil {
		t.Fatal(err)
	}
	ctx, left := context.WithCancel(context.Background())
	u, err := documents.Children.Take(ctx, p.pool, now, p.blobs, p.keys, p.leo, "x.pdf", bytes.NewReader(report))
	if err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		_, err := u.Save(ctx, tx, now, shelf, p.mirjam, true)
		left() // she closes the page after the file has got its name
		return err
	}); err == nil {
		t.Fatal("kept although the call was over")
	}
	u.Discard()
	if len(p.files()) != 2 {
		t.Fatalf("the test left %v", p.files())
	}
	if n, err := p.blobs.RemoveUnused(context.Background(), p.pool, now.Add(blob.Grace)); err != nil || n != 1 || len(p.files()) != 1 {
		t.Errorf("%d files went, %v are there, %v", n, p.files(), err)
	}
	if _, err := p.read(p.of(p.leo)[0]); err != nil {
		t.Errorf("the document that was kept: %v", err)
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

// Step UJ-06.E85: the rotation seals the keys of the files anew; afterwards the files open without the old key, and the access log names no document.
//
// @UJ-06.E85
func TestDocuments_rotation(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	ctx, now := context.Background(), testfx.FixtureStart()
	old := crypto.NewKeySpec()
	next := strings.Replace(crypto.NewKeySpec(), "v1:", "v2:", 1)
	var err error
	if p.keys, err = crypto.ParseKeys(old); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{p.leo, p.nora} {
		if _, err := p.add(id, "Bericht.pdf", report, true); err != nil {
			t.Fatal(err)
		}
	}
	both, err := crypto.ParseKeys(next + "," + old)
	if err != nil {
		t.Fatal(err)
	}
	before := p.files()
	res, err := sealed.Rotate(ctx, p.pool, both, now, []sealed.Column{documents.Children.Sealed}, sealed.GiveUp{})
	if err != nil || len(res) != 1 || res[0].Rotated != 2 {
		t.Fatalf("rotated: %+v, %v", res, err)
	}
	if p.keys, err = crypto.ParseKeys(next); err != nil {
		t.Fatal(err)
	}
	if data, err := p.read(p.of(p.leo)[0]); err != nil || !bytes.Equal(data, report) {
		t.Errorf("with the new key alone: %d bytes, %v", len(data), err)
	}
	if after := p.files(); !slices.Equal(before, after) {
		t.Errorf("the files changed: %v, %v", before, after)
	}
	// A value that is damaged is given up under one name, whichever document it is.
	if _, err := p.pool.Exec(ctx, `UPDATE student_documents SET info_sealed = substr(info_sealed, 1, 40) WHERE student_id = $1::uuid`, p.leo); err != nil {
		t.Fatal(err)
	}
	if _, err := sealed.Rotate(ctx, p.pool, p.keys, now, []sealed.Column{documents.Children.Sealed}, sealed.GiveUp{}); err == nil || !strings.Contains(err.Error(), "1 of student_documents.info_sealed;") {
		t.Errorf("a damaged value: %v", err)
	}
	res, err = sealed.Rotate(ctx, p.pool, p.keys, now, []sealed.Column{documents.Children.Sealed}, sealed.GiveUp{Damaged: true})
	if err != nil || res[0].GivenUp["student_documents.info_sealed"] != 1 {
		t.Errorf("given up: %+v, %v", res, err)
	}
	if got := p.of(p.leo)[0]; !errors.Is(got.Failure, crypto.ErrGivenUp) {
		t.Errorf("the document given up: %+v", got)
	}
	var list []accesslog.Logged
	if err := p.in(func(tx pgx.Tx) (err error) {
		list, err = accesslog.ReadForDPO(ctx, tx, now, uuid.New().String(), accesslog.Query{Limit: 50})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range list {
		if e.Purpose == "KEY_ROTATION" {
			n++
			if !slices.Equal(e.Fields, []string{"student_document"}) {
				t.Errorf("the log names %v", e.Fields)
			}
		}
	}
	if n < 3 {
		t.Errorf("%d entries of the rotation", n)
	}
}

// REQ-CUST-GOV-087 (UJ-17.E203): what lies in the bin counts for no limit and comes back, what is blocked is set free, and what waited long enough, or a kind of somebody
// who has left, goes with its file.
func TestDocuments_binAndKinds(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	ctx, now := context.Background(), testfx.FixtureStart()
	var kind string
	if err := p.pool.QueryRow(ctx, `SELECT kind_id::text FROM document_kinds WHERE NOT archive ORDER BY name LIMIT 1`).Scan(&kind); err != nil {
		t.Fatal(err)
	}
	must := func(do func(tx pgx.Tx) error) {
		t.Helper()
		if err := p.in(do); err != nil {
			t.Fatal(err)
		}
	}
	file := func(student string) documents.Document {
		t.Helper()
		u, err := documents.Children.Take(ctx, p.pool, now, p.blobs, p.keys, student, "Vertrag.pdf", bytes.NewReader(report))
		if err != nil {
			t.Fatal(err)
		}
		defer u.Discard()
		var d documents.Document
		must(func(tx pgx.Tx) (err error) {
			d, err = u.File(ctx, tx, now, shelf, p.mirjam, false, documents.Filed{KindID: kind, Day: now})
			return err
		})
		return d
	}
	d := file(p.leo)
	must(func(tx pgx.Tx) error { return documents.Children.Block(ctx, tx, now, d) })
	if got := p.of(p.leo); len(got) != 1 || !got[0].Blocked || got[0].KindID != kind {
		t.Errorf("blocked: %+v", got)
	}
	must(func(tx pgx.Tx) error { return documents.Children.PutAside(ctx, tx, now, d, p.mirjam) })
	d = p.of(p.leo)[0]
	if d.RemovedAt.IsZero() {
		t.Error("it is not in the bin")
	}
	must(func(tx pgx.Tx) error { return documents.Children.Restore(ctx, tx, d) })
	if d = p.of(p.leo)[0]; !d.RemovedAt.IsZero() || !d.Blocked {
		t.Errorf("out of the bin: %+v", d)
	}
	must(func(tx pgx.Tx) error { return documents.Children.Restore(ctx, tx, d) })
	if d = p.of(p.leo)[0]; d.Blocked {
		t.Error("it is still blocked")
	}
	must(func(tx pgx.Tx) error { return documents.Children.PutAside(ctx, tx, now, d, p.mirjam) })
	must(func(tx pgx.Tx) error { return documents.Children.Empty(ctx, tx, now, now.AddDate(0, 0, -1)) })
	if len(p.of(p.leo)) != 1 {
		t.Error("the bin was emptied a day too early")
	}
	must(func(tx pgx.Tx) error { return documents.Children.Empty(ctx, tx, now, now) })
	if len(p.of(p.leo)) != 0 {
		t.Error("the bin was not emptied")
	}
	file(p.leo)
	file(p.nora)
	must(func(tx pgx.Tx) error { return documents.Children.ClearKind(ctx, tx, now, kind, []string{p.leo}) })
	if len(p.of(p.leo)) != 0 || len(p.of(p.nora)) != 1 {
		t.Error("a kind of one child was not cleared, or that of another was")
	}
	var unused int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM unused_files`).Scan(&unused); err != nil || unused < 2 {
		t.Errorf("%d files wait for the clean-up, %v", unused, err)
	}
}

// REQ-CUST-GOV-087 (UJ-17.E203): a document moved to the right child keeps who sent it and when, and waits there if it waited; a full shelf takes none.
func TestDocuments_movedKeepsItsSender(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	ctx, later := context.Background(), testfx.FixtureStart().Add(time.Hour)
	move := func(was documents.Document) error {
		t.Helper()
		u, err := documents.Children.Take(ctx, p.pool, later, p.blobs, p.keys, p.nora, was.Name, bytes.NewReader(report))
		if err != nil {
			t.Fatal(err)
		}
		defer u.Discard()
		return p.in(func(tx pgx.Tx) error { return u.Refile(ctx, tx, later, shelf, was) })
	}
	for _, waits := range []bool{true, false} {
		if _, err := p.add(p.leo, "Vertrag.pdf", report, waits); err != nil {
			t.Fatal(err)
		}
		was := p.of(p.leo)[0]
		if err := move(was); err != nil {
			t.Fatal(err)
		}
		got := p.of(p.nora)
		if len(got) != 1 || got[0].Waiting() != waits || got[0].ByFamily != waits || got[0].UploadedByID != p.mirjam || !got[0].UploadedAt.Equal(was.UploadedAt) || !got[0].CheckedAt.Equal(was.CheckedAt) {
			t.Errorf("moved, waiting %t: %+v", waits, got)
		}
		if err := p.in(func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM student_documents`)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	d, err := p.add(p.nora, "Vertrag.pdf", report, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.pool.Exec(ctx, `INSERT INTO student_documents (document_id, student_id, shelf, info_sealed, file_sha256, content_type, size_bytes, by_family, uploaded_by, uploaded_at)
		SELECT uuidv7(), student_id, shelf, info_sealed, file_sha256, content_type, size_bytes, by_family, uploaded_by, uploaded_at FROM student_documents, generate_series(2, $1)`, documents.MaxPerShelf); err != nil {
		t.Fatal(err)
	}
	if err := move(d); !errors.Is(err, documents.ErrTooMany) {
		t.Errorf("a full shelf: %v", err)
	}
}

func TestNamed(t *testing.T) {
	t.Parallel()
	if name, kind, err := documents.Named(`C:\Brief.txt`, report[:8]); err != nil || name != "Brief.txt.pdf" || kind != "application/pdf" {
		t.Errorf("%q %q %v", name, kind, err)
	}
	if _, _, err := documents.Named("Brief.docx", []byte("PK\x03\x04")); !errors.Is(err, documents.ErrType) {
		t.Errorf("a Word file: %v", err)
	}
}
