package feedback_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/feedback"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

func note(text string, image []byte) *corev1.FeedbackServiceSendRequest {
	req := &corev1.FeedbackServiceSendRequest{Note: text, Route: "/", Locale: "de-CH", Viewport: "390 × 844"}
	if image != nil {
		req.Image = &corev1.FeedbackImage{Data: image, Name: "bildschirm.png"}
	}
	return req
}

// Every demo sign-in is a new session, so a script could pass the per-session limit by signing in
// again: all demo visitors together send at most 50 items an hour. The 51st is RESOURCE_EXHAUSTED
// with the same message, also from a fresh session; a tester still sends, and an hour later the
// visitors do too.
func TestSend_limitsAllDemoVisitorsTogether(t *testing.T) {
	s := newSite(t)
	for i := range feedback.DemoInstanceLimit / feedback.DemoLimit {
		visitor := s.asDemo(seed.Mirjam)
		for j := range feedback.DemoLimit {
			s.send(visitor, "Besucher "+strconv.Itoa(i)+" Punkt "+strconv.Itoa(j), nil)
		}
	}
	fresh := s.asDemo(seed.Mirjam)
	_, err := s.svc.Send(fresh, note("Einer zu viel", png))
	if status.Code(err) != codes.ResourceExhausted || status.Convert(err).Message() != "no more feedback can be stored right now; try again later" {
		t.Fatalf("the 51st demo item of the hour: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM feedback_items WHERE from_demo`); n != feedback.DemoInstanceLimit {
		t.Fatalf("%d demo items stored, want %d", n, feedback.DemoInstanceLimit)
	}
	s.send(s.as(seed.Karin), "Eine Testerin ist nicht betroffen.", nil)
	s.clock.Advance(feedback.LimitWindow)
	s.send(fresh, "Eine Stunde später", nil)
}

// The limits are counted and the item inserted under an advisory lock in one transaction: 30
// concurrent sends of one demo session store exactly 5, and 12 demo sessions sending 5 each at once
// store exactly 50. Every other send is RESOURCE_EXHAUSTED.
func TestSend_concurrentSendsNeverPassALimit(t *testing.T) {
	s := newSite(t)
	burst := func(callers []context.Context, each int) (stored, refused int) {
		t.Helper()
		var mu sync.Mutex
		var wg sync.WaitGroup
		for c, ctx := range callers {
			for i := range each {
				wg.Go(func() {
					_, err := s.svc.Send(ctx, note("Gleichzeitig "+strconv.Itoa(c)+"/"+strconv.Itoa(i), png))
					mu.Lock()
					defer mu.Unlock()
					switch status.Code(err) {
					case codes.OK:
						stored++
					case codes.ResourceExhausted:
						refused++
					default:
						t.Errorf("Send: %v", err)
					}
				})
			}
		}
		wg.Wait()
		return stored, refused
	}
	if stored, refused := burst([]context.Context{s.asDemo(seed.Mirjam)}, 30); stored != feedback.DemoLimit || refused != 30-feedback.DemoLimit {
		t.Fatalf("one session: %d stored, %d refused, want %d stored", stored, refused, feedback.DemoLimit)
	}
	s.clock.Advance(feedback.LimitWindow)
	var visitors []context.Context
	for range 12 {
		visitors = append(visitors, s.asDemo(seed.Mirjam))
	}
	if stored, refused := burst(visitors, feedback.DemoLimit); stored != feedback.DemoInstanceLimit || refused != 60-feedback.DemoInstanceLimit {
		t.Fatalf("12 sessions: %d stored, %d refused, want %d stored", stored, refused, feedback.DemoInstanceLimit)
	}
}

// demo-reset deletes the demo visitors' items older than 7 days and returns their images; after the
// commit RemoveImages deletes the files no remaining item shows. A file a kept item (here a
// tester's) also shows stays, and so does every item younger than 7 days with its file.
func TestDeleteOldDemoItems_andRemoveImages(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	visitor, tester := s.asDemo(seed.Mirjam), s.as(seed.Karin)
	onlyOld := append(append([]byte{}, png...), 1)
	shared := append(append([]byte{}, png...), 2)
	young := append(append([]byte{}, png...), 3)
	s.send(visitor, "Alt, eigenes Bild", onlyOld)
	s.send(visitor, "Alt, ohne Bild", nil)
	s.send(visitor, "Alt, geteiltes Bild", shared)
	s.send(tester, "Testerin, geteiltes Bild", shared)
	s.clock.Advance(feedback.DemoRetention + feedback.LimitWindow)
	s.send(visitor, "Jung", young)
	var deleted int64
	var images []string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		deleted, images, err = feedback.DeleteOldDemoItems(ctx, tx, s.clock.Now().Add(-feedback.DemoRetention))
		return err
	})
	if err != nil || deleted != 3 || len(images) != 2 || !(images[0] == sha256Hex(onlyOld) && images[1] == sha256Hex(shared) || images[0] == sha256Hex(shared) && images[1] == sha256Hex(onlyOld)) {
		t.Fatalf("DeleteOldDemoItems: %d, %v, %v", deleted, images, err)
	}
	if n := s.count(`SELECT count(*) FROM feedback_items`); n != 2 {
		t.Fatalf("%d items left, want the tester's and the young one", n)
	}
	removed, err := feedback.RemoveImages(ctx, s.pool, s.blobs, images)
	if err != nil || removed != 1 {
		t.Fatalf("RemoveImages: %d, %v", removed, err)
	}
	if _, err := s.blobs.Get(sha256Hex(onlyOld)); err != blob.ErrNotFound {
		t.Fatalf("the image only deleted items showed: %v", err)
	}
	for name, data := range map[string][]byte{"shared": shared, "young": young} {
		if _, err := s.blobs.Get(sha256Hex(data)); err != nil {
			t.Fatalf("the %s image: %v", name, err)
		}
	}
	// Nothing to remove is no work; a second run finds the files gone already.
	if n, err := feedback.RemoveImages(ctx, s.pool, s.blobs, nil); err != nil || n != 0 {
		t.Fatalf("RemoveImages without images: %d, %v", n, err)
	}
	if n, err := feedback.RemoveImages(ctx, s.pool, s.blobs, images); err != nil || n != 1 {
		t.Fatalf("RemoveImages again: %d, %v", n, err)
	}
	// A damaged blob volume fails the removal and says so.
	if err := s.blobs.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := feedback.RemoveImages(ctx, s.pool, s.blobs, images); err == nil || !strings.Contains(err.Error(), "removing images") {
		t.Fatalf("RemoveImages on a closed store: %v", err)
	}
}

// When the database or the blob store fails, Send and ListMine answer INTERNAL and say nothing more;
// the HTTP routes answer 500. A refused send leaves no item.
func TestService_failuresAreInternal(t *testing.T) {
	s := newSite(t)
	karin := s.as(seed.Karin)
	item := s.send(karin, "Mit Bild", png)
	ctx := context.Background()

	down, err := pgxpool.NewWithConfig(ctx, s.pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	down.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	broken := feedback.NewService(feedback.NewStore(down), s.blobs, s.clock, "3f2a91c", log)
	p, _ := session.PrincipalFrom(karin)
	demoID := session.WithPrincipal(ctx, session.Principal{UserID: p.UserID, SessionID: "0190a3c2-7b5e-7c3d-9f1a-2b3c4d5e6f70"})
	for name, call := range map[string]func() error{
		"send, reading the session": func() error { _, err := broken.Send(demoID, note("Notiz", nil)); return err },
		"send, storing the item":    func() error { _, err := broken.Send(karin, note("Notiz", nil)); return err },
		"list, reading the session": func() error {
			_, err := broken.ListMine(demoID, &corev1.FeedbackServiceListMineRequest{})
			return err
		},
		"list, reading the items": func() error {
			_, err := broken.ListMine(karin, &corev1.FeedbackServiceListMineRequest{})
			return err
		},
	} {
		if err := call(); status.Code(err) != codes.Internal || status.Convert(err).Message() != "internal" {
			t.Errorf("%s: %v", name, err)
		}
	}

	// The routes of an AI session on a database that is down.
	mux := http.NewServeMux()
	(&feedback.HTTP{Store: feedback.NewStore(down), Blobs: s.blobs, Clock: s.clock, Log: log, Token: token}).Register(mux)
	n := itoa(item.Number)
	for _, call := range [][2]string{{"GET", "/feedback/export"}, {"POST", "/feedback/" + n + "/close?ref=3f2a91c"}, {"GET", "/feedback/" + n + "/image"}} {
		req := httptest.NewRequest(call[0], call[1], nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "Mit Bild") {
			t.Errorf("%s %s: %d %q", call[0], call[1], rec.Code, rec.Body.String())
		}
	}
	// An item whose image file is lost: the image route answers 500, not someone else's file.
	var sha string
	if err := s.pool.QueryRow(ctx, `SELECT image_sha256 FROM feedback_items WHERE number = $1`, item.Number).Scan(&sha); err != nil {
		t.Fatal(err)
	}
	if err := s.blobs.Remove(sha); err != nil {
		t.Fatal(err)
	}
	if rec := s.do("GET", "/feedback/"+n+"/image", "Bearer "+token); rec.Code != http.StatusInternalServerError {
		t.Fatalf("an image whose file is lost: %d", rec.Code)
	}

	// A blob directory that cannot take the file: INTERNAL, and no item.
	dir := filepath.Join(t.TempDir(), "blobs")
	lost, err := blob.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lost.Close()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("kein Ordner"), 0o600); err != nil {
		t.Fatal(err)
	}
	noDisk := feedback.NewService(s.store, lost, s.clock, "3f2a91c", log)
	if _, err := noDisk.Send(karin, note("Bild ohne Platz", append(append([]byte{}, png...), 9))); status.Code(err) != codes.Internal {
		t.Fatalf("Send with a broken blob directory: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM feedback_items WHERE note = 'Bild ohne Platz'`); n != 0 {
		t.Fatalf("%d items stored without their image", n)
	}
}

// An export with only demo visitors' items says that no tester or staff member has an open item,
// and lists the visitors' items apart.
func TestExport_onlyDemoItems(t *testing.T) {
	s := newSite(t)
	s.send(s.asDemo(seed.Mirjam), "Nur ein Besucher", nil)
	text, err := feedback.Export(context.Background(), s.store, "https://test.example.ch")
	if err != nil {
		t.Fatal(err)
	}
	section := strings.Index(text, "\n## "+feedback.DemoSection+"\n")
	if section < 0 || !strings.Contains(text[:section], "No open items from testers or staff.") || !strings.Contains(text[section:], "> Nur ein Besucher") {
		t.Fatalf("export:\n%s", text)
	}
}
