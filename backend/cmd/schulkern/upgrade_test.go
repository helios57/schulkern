package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Upgrade and rollback (slice K9, UJ-12.S2 and S3) on real binaries: N is the release that runs
// in production, N+1 the one that replaces it. Until a rolled-out tag (v*) exists, N is the
// previous commit (PLAN K9); from then on the newest rolled-out tag. N+1 is this tree plus one
// additive migration of its own (rehearsalMigration), so that every run has a migration that N
// does not know, also when the tree adds none. The two tests are the migration compatibility
// check: a migration of this tree that the previous binary cannot run with (a dropped or renamed
// column it reads, a new NOT NULL column without a default it does not fill) fails S3.

// previousRelease is the revision of N: the newest rolled-out tag that HEAD does not contain as its
// own commit, else HEAD's first parent. A repository without either fails the test: the check
// never passes by not running.
func previousRelease(t *testing.T) string {
	t.Helper()
	tags := strings.Fields(gitOut(t, "tag", "--list", "v[0-9]*", "--sort=-v:refname", "--no-contains", "HEAD"))
	if len(tags) > 0 {
		return tags[0]
	}
	return strings.TrimSpace(gitOut(t, "rev-parse", "--verify", "HEAD~1^{commit}"))
}

func gitOut(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = "../../.." // the repository root: from a subdirectory, git archive takes only that directory
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return string(out)
}

// buildRelease builds the release binary of a revision from its committed tree (git archive), as
// the image of that revision holds it.
func buildRelease(t *testing.T, rev string) string {
	t.Helper()
	src := t.TempDir()
	cmd := exec.Command("git", "archive", "--format=tar", rev+":backend")
	cmd.Dir = "../../.."
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	untar(t, out, src)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("git archive %s: %v\n%s", rev, err, stderr.String())
	}
	return buildIn(t, src)
}

func untar(t *testing.T, r io.Reader, dir string) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(h.Name, 0o755); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if err := root.MkdirAll(filepath.Dir(h.Name), 0o755); err != nil {
				t.Fatal(err)
			}
			f, err := root.Create(h.Name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.Copy(f, tr); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// buildIn compiles cmd/schulkern of the module in dir the way the image does.
func buildIn(t *testing.T, dir string) string {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("the go command is needed to build the release binary: %v", err)
	}
	bin := filepath.Join(t.TempDir(), "schulkern")
	cmd := exec.Command(goTool, "build", "-trimpath", "-o", bin, "./cmd/schulkern")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build in %s: %v\n%s", dir, err, out)
	}
	return bin
}

// rehearsalMigration is the additive change N+1 brings: a new table and a new nullable column on a
// table N writes. %s is the name of the column.
const rehearsalMigration = `-- The additive migration of the upgrade rehearsal (UJ-12.S2, S3): N does not know it.
CREATE TABLE upgrade_rehearsal (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, note text NOT NULL);
ALTER TABLE feedback_items ADD COLUMN %s text;
`

const rehearsalColumn = "rehearsal_note"

var migrationVersion = regexp.MustCompile(`^(\d{4})_.*\.sql$`)

// buildNext builds N+1: this tree with rehearsalMigration as its newest migration. It returns the
// binary and the migration's version.
func buildNext(t *testing.T) (bin string, version int) {
	t.Helper()
	backend, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "backend")
	// Only the module's sources: the frontend build in web/dist is replaced by its placeholder.
	src := os.DirFS(backend)
	if err := os.CopyFS(dir, filteredFS{src}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "web", "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "web", "dist", ".gitkeep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if m := migrationVersion.FindStringSubmatch(e.Name()); m != nil {
			v, _ := strconv.Atoi(m[1])
			version = max(version, v)
		}
	}
	if version == 0 {
		t.Fatal("this tree has no migrations")
	}
	version++
	name := fmt.Sprintf("%04d_infra_upgrade_rehearsal.sql", version)
	if err := os.WriteFile(filepath.Join(dir, "migrations", name), []byte(fmt.Sprintf(rehearsalMigration, rehearsalColumn)), 0o644); err != nil {
		t.Fatal(err)
	}
	return buildIn(t, dir), version
}

// filteredFS leaves out build output: web/dist and compiled tests.
type filteredFS struct{ fs.FS }

func (f filteredFS) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(f.FS, name)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(entries, func(e fs.DirEntry) bool {
		p := filepath.ToSlash(filepath.Join(name, e.Name()))
		return p == "web/dist" || strings.HasSuffix(e.Name(), ".test") || e.Type()&fs.ModeSymlink != 0
	}), nil
}

// subscribeFrom opens EventService.Subscribe as the browser resumes it, from the published_seq it
// has applied, and returns the stream and its first batch.
func subscribeFrom(t *testing.T, rpc *testfx.RPC, last int64) (uint32, *eventsv1.SubscribeResponse) {
	t.Helper()
	stream := rpc.Open("/schulkern.events.v1.EventService/Subscribe", &eventsv1.SubscribeRequest{LastSeenPubSeq: last})
	var first eventsv1.SubscribeResponse
	if r, ok := rpc.Recv(stream, &first); !ok {
		t.Fatalf("Subscribe ended at once: %+v", r)
	}
	return stream, &first
}

// ofType keeps the events of one type.
func ofType(events []*eventsv1.Event, typ string) []*eventsv1.Event {
	var out []*eventsv1.Event
	for _, e := range events {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

const rehearsalEvent = "schulkern.test.v1.Rehearsal" // the type appendEvents writes

// terminate sends SIGTERM (the kubelet's stop of the old pod) without waiting for the exit.
func (s *server) terminate() {
	s.t.Helper()
	s.client.HTTP.CloseIdleConnections()
	if err := s.cmd.Signal(syscall.SIGTERM); err != nil {
		s.t.Fatal(err)
	}
}

// exitedCleanly waits for the exit and fails the test unless the code is 0.
func (s *server) exitedCleanly() result {
	s.t.Helper()
	<-s.exited
	if s.result.code != 0 {
		s.t.Fatalf("serve exited with %d; output:\n%s", s.result.code, s.result.output())
	}
	return s.result
}

// endsUnavailable reads a stream until it ends and fails the test unless the server reset it with
// UNAVAILABLE, as wsgrpcSrv.Shutdown does to every stream when the pod stops.
func endsUnavailable(t *testing.T, rpc *testfx.RPC, stream uint32) {
	t.Helper()
	for {
		r := rpc.Next(stream)
		if !r.Done {
			continue // a heartbeat
		}
		if !r.Reset || r.RSTCode != testfx.RSTUnavailable {
			t.Fatalf("the stream ended with %+v at the shutdown; want a reset with UNAVAILABLE", r)
		}
		return
	}
}

// UJ-12.S2. "No table lock > 2 s" is enforced by the migration runner: every migration runs with
// lock_timeout 2s (internal/migrate) and fails instead of queueing behind live traffic.
//
// @UJ-12.S2
func TestUpgrade_NToNPlus1WithAConnectedClientThatResumes(t *testing.T) {
	t.Parallel()
	binN := buildRelease(t, previousRelease(t))
	binNext, version := buildNext(t)
	pool := testfx.NewPool(t)
	mine := tag(t)
	retag(t, pool, mine)
	env := devEnv(t, dsn(t, pool), tagged("betrieb@demo.schulkern.test", mine))

	// N runs; UP-01 is connected and listens for her live updates.
	n := runServer(t, binN, env)
	cookies := n.client.FullSession(tagged(seed.Mirjam.Email, mine))
	rpc := n.client.Socket(cookies)
	stream := testfx.Subscribe(t, rpc)
	sendRPC := n.client.Socket(cookies)
	sent := "Vor dem Update (" + mine + ")"
	if code, msg, _ := testfx.SendFeedback(t, sendRPC, sent); code != 0 {
		t.Fatalf("a note on N: %d %s", code, msg)
	}
	got := testfx.NextEvents(t, rpc, stream)
	if len(got) != 1 {
		t.Fatalf("live events on N: %+v", got)
	}
	lastSeen := got[0].PublishedSeq

	// The roll-out: the backup before the upgrade, then the old pod stops (SIGTERM). Her stream
	// ends with UNAVAILABLE, which the client answers by resuming.
	backup := schulkern(t, binN, env, "backup", "--tag", "pre-upgrade")
	if backup.code != 0 || !strings.Contains(backup.stdout, "-pre-upgrade: ") {
		t.Fatalf("backup before the upgrade: %d\n%s", backup.code, backup.output())
	}
	down := clock.SystemClock{}.Now()
	n.terminate()
	endsUnavailable(t, rpc, stream)
	stoppedN := n.exitedCleanly()

	// N+1 starts on the same database: its migration runs once, within the downtime.
	next := runServer(t, binNext, env)
	if downtime := (clock.SystemClock{}).Now().Sub(down); downtime >= 30*time.Second {
		t.Fatalf("downtime %s, want < 30 s", downtime)
	}
	if c := count(t, pool, `SELECT count(*) FROM schema_migrations WHERE version = $1`, version); c != 1 {
		t.Fatalf("the migration of N+1 is recorded %d times", c)
	}
	if c := count(t, pool, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'feedback_items' AND column_name = $1`, rehearsalColumn); c != 1 {
		t.Fatal("the migration of N+1 did not run")
	}

	// While she reconnects, others change things (school-wide events). Her other tab, connected
	// from scratch, sees them live: the hub of N+1 has published them.
	otherTab := next.client.Socket(cookies)
	otherStream := testfx.Subscribe(t, otherTab)
	appendEvents(t, pool, 3)
	var live []*eventsv1.Event
	for len(live) < 3 {
		live = append(live, ofType(testfx.NextEvents(t, otherTab, otherStream), rehearsalEvent)...)
	}

	// She resumes from what she has applied: the first batch replays exactly what she missed, and
	// her note from before the upgrade does not come again.
	rpc = next.client.Socket(cookies)
	stream, first := subscribeFrom(t, rpc, lastSeen)
	if first.SnapshotRequired != nil {
		t.Fatalf("resume from %d asks for a snapshot (head %d)", lastSeen, first.Head)
	}
	for _, e := range first.Events {
		if e.PublishedSeq <= lastSeen {
			t.Fatalf("the replay repeats event %d she has (last seen %d)", e.PublishedSeq, lastSeen)
		}
	}
	missed := ofType(first.Events, rehearsalEvent)
	if len(missed) != 3 || len(first.Events) != 3 {
		t.Fatalf("the replay holds %d events (%d missed ones); want the 3 she missed", len(first.Events), len(missed))
	}
	for i, e := range missed {
		if e.PublishedSeq != live[i].PublishedSeq || e.EntityId != live[i].EntityId {
			t.Fatalf("replayed event %d is %d/%s, the other tab saw %d/%s", i, e.PublishedSeq, e.EntityId, live[i].PublishedSeq, live[i].EntityId)
		}
	}

	// Her draft is sent now, once, and comes back live on the resumed stream.
	draft := "Nach dem Update (" + mine + ")"
	code, msg, item := testfx.SendFeedback(t, rpc, draft)
	if code != 0 {
		t.Fatalf("her draft on N+1: %d %s", code, msg)
	}
	if after := testfx.NextEvents(t, rpc, stream); len(after) != 1 || after[0].EntityId != item.Id {
		t.Fatalf("live events after the resume: %+v", after)
	}
	for _, note := range []string{sent, draft} {
		if c := count(t, pool, `SELECT count(*) FROM feedback_items WHERE note = $1`, note); c != 1 {
			t.Fatalf("%d feedback items for %q, want 1", c, note)
		}
	}
	// N+1 stops the same way at the next roll-out: the resumed stream ends with UNAVAILABLE too.
	next.terminate()
	endsUnavailable(t, rpc, stream)
	noPersonalData(t, backup, stoppedN, next.exitedCleanly())
}

// @UJ-12.S3
func TestRollback_NRunsOnTheSchemaOfNPlus1WithoutARestore(t *testing.T) {
	t.Parallel()
	binN := buildRelease(t, previousRelease(t))
	binNext, version := buildNext(t)
	pool := testfx.NewEmpty(t)
	mine := tag(t)
	admin := tagged("admin@demo.schulkern.test", mine)
	db := dsn(t, pool)
	env := devEnv(t, db, tagged("betrieb@demo.schulkern.test", mine))

	// N is installed and in use: its schema, its first admin.
	initRun := schulkern(t, binN, map[string]string{"SCHULKERN_DB_URL": db}, "init", "--school-name", "Spiel-Schule", "--admin-email", admin)
	if initRun.code != 0 {
		t.Fatalf("init with N: %d\n%s", initRun.code, initRun.output())
	}
	n := runServer(t, binN, env)
	var invitation []testfx.MailpitMessage
	testfx.EventuallyWithin(t, 30*time.Second, "the invitation is in Mailpit", func() bool {
		invitation = n.client.MailTo(admin)
		return len(invitation) == 1
	})
	cookies := n.client.Confirm(n.client.MailText(invitation[0].ID))
	n.client.SetUpSecondFactor(cookies)
	onN := "Mit N (" + mine + ")"
	if code, msg, _ := testfx.SendFeedback(t, n.client.Socket(cookies), onN); code != 0 {
		t.Fatalf("a note on N: %d %s", code, msg)
	}
	stoppedN := n.stop()
	applied := count(t, pool, `SELECT count(*) FROM schema_migrations`)

	// N+1 migrates the schema of N (its own migrations of this tree and the additive one) and is used.
	next := runServer(t, binNext, env)
	if c := count(t, pool, `SELECT count(*) FROM schema_migrations WHERE version = $1`, version); c != 1 {
		t.Fatalf("the migration of N+1 is recorded %d times", c)
	}
	upgraded := count(t, pool, `SELECT count(*) FROM schema_migrations`)
	if upgraded <= applied {
		t.Fatalf("N+1 applied no migration (%d before, %d after)", applied, upgraded)
	}
	onNext := "Mit N+1 (" + mine + ")"
	if code, msg, _ := testfx.SendFeedback(t, next.client.Socket(cookies), onNext); code != 0 {
		t.Fatalf("a note on N+1: %d %s", code, msg)
	}
	stoppedNext := next.stop()

	// Rollback: tag + digest back to N. N starts on the schema of N+1 and passes the smoke tests:
	// ready, the session of before still signs in, live updates and a command work.
	back := runServer(t, binN, env)
	if code := back.client.Status("/healthz"); code != 200 {
		t.Fatalf("/healthz on N after the rollback: %d", code)
	}
	if state := back.client.SessionState(cookies); state != "FULL" {
		t.Fatalf("the admin's session on N after the rollback: %q", state)
	}
	rpc := back.client.Socket(cookies)
	stream := testfx.Subscribe(t, rpc)
	onRollback := "Nach dem Rollback (" + mine + ")"
	code, msg, item := testfx.SendFeedback(t, rpc, onRollback)
	if code != 0 {
		t.Fatalf("a note on N after the rollback: %d %s", code, msg)
	}
	if got := testfx.NextEvents(t, rpc, stream); len(got) != 1 || got[0].EntityId != item.Id {
		t.Fatalf("live events on N after the rollback: %+v", got)
	}

	// No restore and no step back of the schema: everything N+1 wrote and migrated is still there.
	if c := count(t, pool, `SELECT count(*) FROM schema_migrations`); c != upgraded {
		t.Fatalf("schema_migrations has %d rows after the rollback, %d before", c, upgraded)
	}
	if c := count(t, pool, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'feedback_items' AND column_name = $1`, rehearsalColumn); c != 1 {
		t.Fatal("the column of N+1 is gone after the rollback")
	}
	for _, note := range []string{onN, onNext, onRollback} {
		if c := count(t, pool, `SELECT count(*) FROM feedback_items WHERE note = $1`, note); c != 1 {
			t.Fatalf("%d feedback items for %q after the rollback, want 1", c, note)
		}
	}
	noPersonalData(t, initRun, stoppedN, stoppedNext, back.stop())
}
