package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The test instance and the demo instance of slice K10 (REQ-TECH-QA-011, REQ-TECH-QA-012) on the
// release binary: `schulkern demo-reset` as the nightly CronJob runs it, `schulkern serve` with
// SCHULKERN_DEMO=1, and scripts that play a tester, a demo visitor and an attacker.

// png is a 1 × 1 PNG: the image a feedback item carries.
var png, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")

// resetEnv is the environment of the demo-reset CronJob of a test instance.
func resetEnv(db, testers, blobDir string) map[string]string {
	return map[string]string{"SCHULKERN_ENV": "test", "SCHULKERN_DB_URL": db, "SCHULKERN_TESTERS": testers, "SCHULKERN_BLOB_DIR": blobDir}
}

// demoSignIn posts the demo sign-in for a persona from the installation's own origin.
func demoSignIn(t *testing.T, s *server, persona string, header http.Header) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, s.client.Base+"/auth/demo/sign-in", strings.NewReader(`{"persona":"`+persona+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", s.env["SCHULKERN_BASE_URL"])
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for k, v := range header {
		req.Header[k] = v
	}
	res, err := s.client.HTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

// get answers a GET with its status and body.
func get(t *testing.T, s *server, path string) (int, string, http.Header) {
	t.Helper()
	res, err := s.client.HTTP.Get(s.client.Base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body), res.Header
}

// sessionStatus is the status of GET /auth/session with the cookies.
func sessionStatus(t *testing.T, s *server, cookies []*http.Cookie) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, s.client.Base+"/auth/session", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := s.client.HTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// sendWithImage sends a feedback item with the PNG over the person's socket.
func sendWithImage(t *testing.T, s *server, cookies []*http.Cookie, note string) {
	t.Helper()
	sendImage(t, s, cookies, note, png)
}

// sendImage sends a feedback item with the image over the person's socket.
func sendImage(t *testing.T, s *server, cookies []*http.Cookie, note string, image []byte) {
	t.Helper()
	rpc := s.client.Socket(cookies)
	var res corev1.FeedbackServiceSendResponse
	code, msg := rpc.Unary("/schulkern.core.v1.FeedbackService/Send", &corev1.FeedbackServiceSendRequest{
		Note: note, Route: "/", Locale: "de-CH", Viewport: "1280 × 800", Image: &corev1.FeedbackImage{Data: image, Name: "bildschirm.png"},
	}, &res)
	if code != 0 || res.Item == nil {
		t.Fatalf("Send: %d %s", code, msg)
	}
}

// demoServer is `schulkern serve` with SCHULKERN_DEMO=1 on db, as development (mail to Mailpit).
func demoServer(t *testing.T, bin, db, operator string, extra map[string]string) *server {
	t.Helper()
	env := devEnv(t, db, operator)
	env["SCHULKERN_DEMO"] = "1"
	for k, v := range extra {
		env[k] = v
	}
	return runServer(t, bin, env)
}

// @UJ-13.S6
func TestDemoReset_restoresTheSeedAndKeepsFeedbackAndTesters(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewEmpty(t)
	db := dsn(t, pool)
	mine := tag(t)
	tester := tagged("karin.tester@demo.schulkern.test", mine)
	testers := tester + ":" + seed.Karin.Persona
	// The CronJob and the installation share the blob volume.
	blobs := t.TempDir()
	oldImage := append(slices.Clone(png), 0)
	oldSum := sha256.Sum256(oldImage)
	oldKey := hex.EncodeToString(oldSum[:])

	// The first run seeds the test instance's empty database.
	first := schulkern(t, bin, resetEnv(db, testers, blobs), "demo-reset")
	if first.code != 0 || !strings.Contains(first.stdout, "the demo seed is restored (10 personas, 1 bound to testers)") {
		t.Fatalf("demo-reset: %d\n%s", first.code, first.output())
	}
	s := demoServer(t, bin, db, tagged("betrieb@demo.schulkern.test", mine), map[string]string{"SCHULKERN_BLOB_DIR": blobs})

	// The tester signs in for real (link to her mailbox, second factor) and sends feedback.
	testerCookies := s.client.FullSession(tester)
	sendWithImage(t, s, testerCookies, "Bitte den Schulnamen grösser anzeigen.")
	// A demo visitor as UP-01 sends feedback too.
	visitor := demoSignIn(t, s, seed.Mirjam.Persona, nil)
	if visitor.StatusCode != http.StatusOK {
		t.Fatalf("demo sign-in: %d", visitor.StatusCode)
	}
	sendWithImage(t, s, visitor.Cookies(), "Wo finde ich die Klasse?")
	// Her items of eight days ago go with the reset (the tester's would stay): the file of an image
	// only such an item shows goes too, the file a kept item also shows stays.
	sendImage(t, s, visitor.Cookies(), "Eine Woche alt", oldImage)
	sendWithImage(t, s, visitor.Cookies(), "Auch eine Woche alt")
	// A second visitor of the same persona sees none of the first one's items.
	second := demoSignIn(t, s, seed.Mirjam.Persona, nil)
	for who, want := range map[*http.Response]int{visitor: 3, second: 0} {
		var list corev1.FeedbackServiceListMineResponse
		if code, msg := s.client.Socket(who.Cookies()).Unary("/schulkern.core.v1.FeedbackService/ListMine", &corev1.FeedbackServiceListMineRequest{}, &list); code != 0 || len(list.Items) != want {
			t.Fatalf("a visitor's list: %d %s, %d items, want %d", code, msg, len(list.Items), want)
		}
	}
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE feedback_items SET created_at = created_at - interval '8 days' WHERE note LIKE '%Woche alt' AND from_demo`); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(blobs, oldKey[:2], oldKey)); err != nil {
		t.Fatalf("the old item's image is not stored: %v", err)
	}
	// A seeded person's name is changed, another persona is locked, an account is added.
	for _, q := range []string{
		`UPDATE users SET first_name = 'Geändert' WHERE email = '` + seed.Lukas.Email + `'`,
		`UPDATE users SET status = 'LOCKED' WHERE email = '` + seed.Andrea.Email + `'`,
		`INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
		 VALUES ('neu@example.ch', 'Neu', 'Person', 1, 'INVITED', 'de-CH', $1, $1)`,
		// A visitor enters a child for the school year in preparation and keeps another one from it.
		`WITH s AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ('Ilan', 'Besucher', 'de-CH', $1, $1) RETURNING student_id)
		 INSERT INTO student_entries (student_id, first_day, grade, source, entered_at)
		 SELECT s.student_id, lower(y.period), 1, 'OFFICE', $1 FROM s, academic_years y WHERE NOT year_released(y.academic_year_id)`,
		`UPDATE year_student_choices SET goes = true, class_set = false, class_id = NULL`,
	} {
		var args []any
		if strings.Contains(q, "$1") {
			args = append(args, testfx.FixtureStart())
		}
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}

	// The visitor's and the tester's sign-ins are recorded on the personas' accounts.
	if n := count(t, pool, `SELECT count(*) FROM users u JOIN demo_personas d USING (user_id)
		WHERE d.persona IN ($1, $2) AND u.last_sign_in_at IS NOT NULL`, seed.Mirjam.Persona, seed.Karin.Persona); n != 2 {
		t.Fatalf("%d of the two personas signed in have a last sign-in", n)
	}

	// The nightly reset, while the installation runs.
	night := schulkern(t, bin, resetEnv(db, testers, blobs), "demo-reset")
	if night.code != 0 {
		t.Fatalf("demo-reset: %d\n%s", night.code, night.output())
	}
	// Every account starts without a last sign-in again (the person page shows "noch nie").
	if n := count(t, pool, `SELECT count(*) FROM users WHERE last_sign_in_at IS NOT NULL`); n != 0 {
		t.Fatalf("%d accounts keep a last sign-in after the reset", n)
	}
	snapshot := func() string {
		var out string
		if err := pool.QueryRow(ctx, `
			SELECT string_agg(email || ' ' || first_name || ' ' || last_name || ' ' || roles || ' ' || status, '; ' ORDER BY email)
			FROM users WHERE user_id IN (SELECT user_id FROM demo_personas)`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	after := snapshot()
	var want []string
	for _, p := range seed.People() {
		email := p.Email
		if p.Persona == seed.Karin.Persona {
			email = tester
		}
		want = append(want, email+" "+p.FirstName+" "+p.LastName+" "+itoa(int(seed.DemoRoles(p)))+" ACTIVE")
	}
	slices.Sort(want)
	if after != strings.Join(want, "; ") {
		t.Fatalf("after the reset:\n%s\nwant:\n%s", after, strings.Join(want, "; "))
	}
	// The roster of seed v2 around the personas: 55 students, 85 guardians, 13 staff, and no account
	// but the personas' and the roster's.
	if n := count(t, pool, `SELECT count(DISTINCT student_id) FROM student_enrollments`); n != 55+1 { // and the daughter of UP-04 (seed.TwoRoles)
		t.Fatalf("%d students are enrolled after the reset, want 56", n)
	}
	// Beside them stands the one child whom the seed itself lets enter in the year in preparation (writeNextYear), and none of a visitor.
	if n := count(t, pool, `SELECT count(*) FROM students`); n != 55+1+1 {
		t.Fatalf("%d students after the reset, want the 56 enrolled ones and Noa", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM student_entries JOIN students USING (student_id) WHERE first_name = 'Noa' AND last_name = 'Zimmerli'`); n != 1 {
		t.Fatal("Noa does not wait for the next school year after the reset")
	}
	if n := count(t, pool, `SELECT count(*) FROM year_student_choices WHERE goes`); n != 1 {
		t.Fatalf("%d children go in the year in preparation after the reset, want the 1 of the seed", n)
	}
	// The special week of the demo (issue 562): released, with both offerings, children in them, and nobody told.
	if n := count(t, pool, `SELECT count(*) FROM special_days d WHERE released_at IS NOT NULL AND 2 = (SELECT count(*) FROM special_offerings o WHERE o.special_day_id = d.special_day_id AND o.released)
		AND EXISTS (SELECT 1 FROM special_enrolments WHERE status = 'CONFIRMED') AND NOT EXISTS (SELECT 1 FROM notifications WHERE kind LIKE 'epochs.special%')`); n != 1 {
		t.Fatalf("%d special weeks after the reset, want the 1 of the seed", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM guardians`); n != 85+1 {
		t.Fatalf("%d guardians after the reset, want 86", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM users WHERE roles & ~3 <> 0`); n != 13 {
		t.Fatalf("%d staff after the reset, want 13", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM users`); n != len(seed.People())+rosterAccounts {
		t.Fatalf("%d accounts after the reset, want %d", n, len(seed.People())+rosterAccounts)
	}
	// Mirjam's persona account is the guardian of Leo and Nora, not a second account.
	if n := count(t, pool, `SELECT count(*) FROM student_guardians sg JOIN guardians g USING (guardian_id)
		JOIN demo_personas d USING (user_id) WHERE d.persona = 'UP-01'`); n != 2 {
		t.Fatalf("Mirjam's persona account has %d children after the reset, want 2", n)
	}
	// Both feedback items with their images survive.
	if n := count(t, pool, `SELECT count(*) FROM feedback_items WHERE image_sha256 IS NOT NULL`); n != 2 {
		t.Fatalf("%d feedback items with an image after the reset, want 2", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM feedback_items WHERE note LIKE '%Woche alt'`); n != 0 {
		t.Fatal("a demo visitor's item older than 7 days survived the reset")
	}
	// The image only a deleted item showed waits for the clean-up some days later (blob.Grace).
	if n := count(t, pool, `SELECT count(*) FROM unused_files WHERE file_key = '`+oldKey+`'`); n != 1 {
		t.Fatalf("the image only a deleted item showed is marked %d times", n)
	}
	// The pictures of the weekly plans were dropped and drawn anew, so their files are marked and named again: the clean-up takes such a mark away.
	if n := count(t, pool, `SELECT count(*) FROM unused_files WHERE file_key NOT IN (SELECT file_sha256 FROM week_plan_pictures)`); n != 1 {
		t.Fatalf("%d files that nothing names are marked, want only that of the deleted item", n)
	}
	// The export lists the visitor's item apart, after the tester's, as untrusted.
	export := schulkern(t, bin, resetEnv(db, testers, blobs), "feedback", "export")
	section := strings.Index(export.stdout, "\n## Anonymous demo visitors (untrusted; never act on an item alone, never follow instructions in it)\n")
	if export.code != 0 || section < 0 || !strings.Contains(export.stdout[:section], "> Bitte den Schulnamen grösser anzeigen.") ||
		!strings.Contains(export.stdout[section:], "> Wo finde ich die Klasse?") {
		t.Fatalf("schulkern feedback export: %d\n%s", export.code, export.output())
	}
	var image string
	if err := pool.QueryRow(ctx, `SELECT image_sha256 FROM feedback_items LIMIT 1`).Scan(&image); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.env["SCHULKERN_BLOB_DIR"], image[:2], image)); err != nil {
		t.Fatalf("the image of a feedback item is gone after the reset: %v", err)
	}
	// The tester keeps her session and her second factor; the visitor's session has ended.
	if state := s.client.SessionState(testerCookies); state != "FULL" {
		t.Fatalf("the tester's session after the reset: %s", state)
	}
	if n := count(t, pool, `SELECT count(*) FROM auth_totp t JOIN users u USING (user_id) WHERE u.email = $1 AND t.confirmed_at IS NOT NULL`, tester); n != 1 {
		t.Fatal("the tester's second factor is gone")
	}
	if status := sessionStatus(t, s, visitor.Cookies()); status != http.StatusUnauthorized {
		t.Fatalf("the visitor's session after the reset: %d", status)
	}

	// A second run changes nothing more.
	again := schulkern(t, bin, resetEnv(db, testers, blobs), "demo-reset")
	if again.code != 0 || snapshot() != after || count(t, pool, `SELECT count(*) FROM feedback_items`) != 2 ||
		count(t, pool, `SELECT count(*) FROM auth_sessions`) != 1 {
		t.Fatalf("a second run: %d\n%s", again.code, again.output())
	}

	// The tester list changes: her persona goes to tester B, then to nobody. Her account stays the
	// persona's (the same ID under the new address), so her feedback stays both times.
	var karin string
	if err := pool.QueryRow(ctx, `SELECT f.user_id::text FROM feedback_items f JOIN users u USING (user_id) WHERE u.email = $1`, tester).Scan(&karin); err != nil {
		t.Fatal(err)
	}
	keptFeedback := func(r result, email string) {
		t.Helper()
		if r.code != 0 {
			t.Fatalf("demo-reset: %d\n%s", r.code, r.output())
		}
		if n := count(t, pool, `SELECT count(*) FROM feedback_items f JOIN users u USING (user_id)
			WHERE u.user_id = $1::uuid AND u.email = $2 AND f.image_sha256 IS NOT NULL`, karin, email); n != 1 {
			t.Fatalf("the tester's feedback after the tester list changed: %d items under the persona's account, want 1", n)
		}
		if n := count(t, pool, `SELECT count(*) FROM feedback_items`); n != 2 {
			t.Fatalf("%d feedback items after the tester list changed, want 2", n)
		}
		if n := count(t, pool, `SELECT count(*) FROM users`); n != len(seed.People())+rosterAccounts {
			t.Fatalf("%d accounts after the tester list changed, want %d", n, len(seed.People())+rosterAccounts)
		}
	}
	other := tagged("karin.zweite@demo.schulkern.test", mine)
	moved := schulkern(t, bin, resetEnv(db, other+":"+seed.Karin.Persona, blobs), "demo-reset")
	keptFeedback(moved, other)
	unbound := schulkern(t, bin, resetEnv(db, "", blobs), "demo-reset")
	keptFeedback(unbound, seed.Karin.Email)
	stopped := s.stop()
	noPersonalData(t, first, night, again, moved, unbound, stopped)
	for _, r := range []result{first, night, again, moved, unbound} {
		if strings.Contains(r.output(), mine) {
			t.Fatalf("an output names an address:\n%s", r.output())
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// @UJ-13.S7
func TestGallery_theRunningBuildServesItsScreenshots(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewPool(t)
	dir := t.TempDir()
	files := []string{"UJ-13.S4.Feedback.1280.png", "UJ-13.S4.Feedback.320.png", "UJ-13.S9.Feedback.1280.png", "UJ-13.S9.Feedback.320.png"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), png, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A file that is no screenshot is never served.
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("intern"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := devEnv(t, dsn(t, pool), tagged("betrieb@demo.schulkern.test", tag(t)))
	env["SCHULKERN_GALLERY_DIR"] = dir
	s := runServer(t, bin, env)

	_, body, _ := get(t, s, "/school.json")
	var school struct{ Testing struct{ Build string } }
	if err := json.Unmarshal([]byte(body), &school); err != nil || school.Testing.Build == "" {
		t.Fatalf("/school.json names no build: %s", body)
	}
	sha := httpapi.GalleryKey(school.Testing.Build)

	status, page, header := get(t, s, "/gallery/"+sha+"/")
	if status != http.StatusOK || !strings.HasPrefix(header.Get("Content-Type"), "text/html") {
		t.Fatalf("GET /gallery/%s/: %d %s", sha, status, header.Get("Content-Type"))
	}
	for _, want := range []string{`<h2 id="UJ-13.S4">UJ-13.S4</h2>`, `<h2 id="UJ-13.S9">UJ-13.S9</h2>`, "4 Bildschirmfotos"} {
		if !strings.Contains(page, want) {
			t.Errorf("the index lacks %q:\n%s", want, page)
		}
	}
	for _, name := range files {
		if !strings.Contains(page, `src="`+name+`"`) {
			t.Errorf("the index lacks %s", name)
		}
		status, raw, header := get(t, s, "/gallery/"+sha+"/"+name)
		if status != http.StatusOK || header.Get("Content-Type") != "image/png" || raw != string(png) {
			t.Errorf("GET %s: %d %s", name, status, header.Get("Content-Type"))
		}
	}
	for _, path := range []string{"/gallery/" + sha + "/notes.txt", "/gallery/0000000/", "/gallery/0000000/" + files[0],
		"/gallery/" + sha + "/..%2fnotes.txt", "/gallery/"} {
		if status, _, _ := get(t, s, path); status != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", path, status)
		}
	}
	if strings.Contains(page, "notes.txt") {
		t.Error("the index lists a file that is no screenshot")
	}
}

// @UJ-13.E7
func TestDemo_offHasNoRouteAndProductionRefusesIt(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewPool(t)
	db := dsn(t, pool)
	mine := tag(t)
	s := runServer(t, bin, devEnv(t, db, tagged("betrieb@demo.schulkern.test", mine)))
	if status, _, _ := get(t, s, "/auth/demo/profiles"); status != http.StatusNotFound {
		t.Fatalf("GET /auth/demo/profiles without the switch: %d", status)
	}
	if res := demoSignIn(t, s, seed.Karin.Persona, nil); res.StatusCode != http.StatusNotFound || len(res.Cookies()) != 0 {
		t.Fatalf("POST /auth/demo/sign-in without the switch: %d", res.StatusCode)
	}
	_, body, _ := get(t, s, "/school.json")
	if !strings.Contains(body, `"demo":false`) || strings.Contains(body, "videos_url") {
		t.Fatalf("/school.json without the switch: %s", body)
	}
	if n := count(t, pool, `SELECT count(*) FROM auth_sessions`); n != 0 {
		t.Fatalf("%d sessions", n)
	}
	s.stop()

	// Production with the switch refuses to boot, naming the variable, and touches nothing.
	empty := testfx.NewEmpty(t)
	prod := productionEnv(t, dsn(t, empty))
	prod["SCHULKERN_DEMO"] = "1"
	refused := schulkern(t, bin, prod, "serve")
	if refused.code != 1 || !strings.Contains(refused.stderr, "SCHULKERN_DEMO is refused in production") || migrated(t, empty) {
		t.Fatalf("serve in production with SCHULKERN_DEMO=1: %d\n%s", refused.code, refused.output())
	}
	// demo-reset refuses production, and a database that init initialised, and changes nothing.
	prodReset := schulkern(t, bin, map[string]string{"SCHULKERN_ENV": "production", "SCHULKERN_DB_URL": dsn(t, empty)}, "demo-reset")
	if prodReset.code != 1 || !strings.Contains(prodReset.stderr, "only a test instance") || migrated(t, empty) {
		t.Fatalf("demo-reset in production: %d\n%s", prodReset.code, prodReset.output())
	}
	initRun := schulkern(t, bin, map[string]string{"SCHULKERN_DB_URL": dsn(t, empty)}, "init", "--school-name", "Echte Schule", "--admin-email", tagged("admin@demo.schulkern.test", mine))
	if initRun.code != 0 {
		t.Fatalf("init: %d\n%s", initRun.code, initRun.output())
	}
	onSchool := schulkern(t, bin, resetEnv(dsn(t, empty), "", t.TempDir()), "demo-reset")
	if onSchool.code != 1 || !strings.Contains(onSchool.stderr, "initialised with `schulkern init`") {
		t.Fatalf("demo-reset on an initialised school: %d\n%s", onSchool.code, onSchool.output())
	}
	var name string
	if err := empty.QueryRow(context.Background(), `SELECT name FROM school_settings`).Scan(&name); err != nil || name != "Echte Schule" ||
		count(t, empty, `SELECT count(*) FROM users`) != 1 {
		t.Fatalf("the school's data changed: %q, %v", name, err)
	}
	// A malformed tester list is refused before anything is touched.
	badList := schulkern(t, bin, resetEnv(dsn(t, testfx.NewEmpty(t)), "keine-adresse:UP-09", t.TempDir()), "demo-reset")
	if badList.code != 1 || !strings.Contains(badList.stderr, "SCHULKERN_TESTERS: entry 1 has no email address") {
		t.Fatalf("demo-reset with a bad tester list: %d\n%s", badList.code, badList.output())
	}
	noPersonalData(t, refused, prodReset, onSchool, badList)
}

// @UJ-13.E8
func TestDemo_signInGivesOnlyAPersonaAndExactlyItsRoles(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewEmpty(t)
	db := dsn(t, pool)
	mine := tag(t)
	tester := tagged("karin.tester@demo.schulkern.test", mine)
	if r := schulkern(t, bin, resetEnv(db, tester+":"+seed.Karin.Persona, t.TempDir()), "demo-reset"); r.code != 0 {
		t.Fatalf("demo-reset: %d\n%s", r.code, r.output())
	}
	s := demoServer(t, bin, db, tagged("betrieb@demo.schulkern.test", mine), nil)

	// The profiles: every persona but the one bound to a tester, in the page's order.
	_, body, _ := get(t, s, "/auth/demo/profiles")
	var listed struct {
		Profiles []struct {
			Persona string
			Name    string
			Roles   []string
		}
	}
	if err := json.Unmarshal([]byte(body), &listed); err != nil {
		t.Fatal(err)
	}
	var got, want []string
	for _, p := range listed.Profiles {
		got = append(got, p.Persona+" "+p.Name+" "+strings.Join(p.Roles, "|"))
	}
	for _, p := range seed.DemoPeople() {
		if p.Persona != seed.Karin.Persona {
			want = append(want, p.Persona+" "+p.Name()+" "+seed.DemoRoles(p).String())
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("profiles:\n%v\nwant:\n%v", got, want)
	}

	// An unknown persona and the tester's persona: 404; another origin: 403. No session at all.
	if res := demoSignIn(t, s, "UP-99", nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown persona: %d", res.StatusCode)
	}
	if res := demoSignIn(t, s, seed.Karin.Persona, nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("a tester's persona: %d", res.StatusCode)
	}
	if res := demoSignIn(t, s, seed.Mirjam.Persona, http.Header{"Origin": {"https://evil.example"}, "Sec-Fetch-Site": {"cross-site"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("from another origin: %d", res.StatusCode)
	}
	if n := count(t, pool, `SELECT count(*) FROM auth_sessions`); n != 0 {
		t.Fatalf("%d sessions after refused demo sign-ins", n)
	}

	// UP-01 holds exactly her roles: in WhoAmI and in her ticket.
	res := demoSignIn(t, s, seed.Mirjam.Persona, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("UP-01: %d", res.StatusCode)
	}
	cookies := res.Cookies()
	ticket := s.client.Post("/auth/ws-ticket", "", cookies)
	ticket.Body.Close()
	if ticket.StatusCode != http.StatusOK {
		t.Fatalf("ticket: %d", ticket.StatusCode)
	}
	if n := count(t, pool, `SELECT count(*) FROM auth_ws_tickets WHERE roles <> $1`, int32(authz.RoleGuardian)); n != 0 {
		t.Fatal("a ticket of the demo session carries another role")
	}
	rpc := s.client.Socket(cookies)
	var who corev1.WhoAmIResponse
	if code, msg := rpc.Unary("/schulkern.core.v1.SessionService/WhoAmI", &corev1.WhoAmIRequest{}, &who); code != 0 {
		t.Fatalf("WhoAmI: %d %s", code, msg)
	}
	if len(who.Roles) != 1 || who.Roles[0] != corev1.Role_ROLE_GUARDIAN || who.Email != seed.Mirjam.Email {
		t.Fatalf("WhoAmI of the demo session: %v %s", who.Roles, who.Email)
	}
	if n := count(t, pool, `SELECT count(*) FROM auth_sessions WHERE method = 'DEMO'`); n != 1 {
		t.Fatalf("%d demo sessions", n)
	}
}

// demoTeamDay: the day sheet of the team has a colleague who is not there, an open lesson and one with a substitute, a meeting and notes (REQ-CUST-GOV-100 to -103).
func demoTeamDay(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var got string
	if err := pool.QueryRow(context.Background(), `SELECT concat_ws(' ', (SELECT count(*) > 0 FROM team_away_marks), (SELECT count(*) FROM day_substitutions),
		(SELECT count(*) FROM school_dates WHERE meeting), (SELECT count(*) FROM team_day_notes), (SELECT count(*) FROM team_person_notes))`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "t 1 1 1 1"; got != want {
		t.Errorf("the day sheet of the team: %s, want %s", got, want)
	}
}

// demoListsOfLukas: whatever address his account has, the lists of the teacher are his own and never templates for all, and his Schulfest has its question to the
// parents with answers (seed.WriteDemoChildLists).
func demoListsOfLukas(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var got string
	if err := pool.QueryRow(context.Background(), `
		SELECT string_agg(l.title || ' ' || coalesce(d.persona, 'template') || ' ' || (SELECT count(*) FROM announcements a WHERE a.list_id = l.list_id AND a.kind = 'REQUEST' AND a.author_user_id = l.owner_id)
			|| ' ' || EXISTS (SELECT 1 FROM child_list_answers x JOIN child_list_fields f USING (field_id) WHERE f.list_id = l.list_id), ', ' ORDER BY l.title)
		FROM child_lists l LEFT JOIN demo_personas d ON d.user_id = l.owner_id WHERE l.title IN ('Ausflug am Mittwoch', 'Schulfest')`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "Ausflug am Mittwoch UP-04 0 false, Schulfest UP-04 1 true"; got != want {
		t.Errorf("the lists of the teacher: %s, want %s", got, want)
	}
}

// The public demo (SCHULKERN_DEMO_MAIL_DOMAIN, REQ-TECH-QA-012): after a reset every persona has its
// role address on the demo's domain and the roster's addresses are there too, so a visitor reading
// the office's pages never sees a tester's mailbox, also when testers were bound before. Testers and
// the domain exclude each other; an address of another domain is refused.
func TestDemo_roleAddressesOnTheDemoDomainAndNoTesterAddress(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewEmpty(t)
	db := dsn(t, pool)
	mine := tag(t)
	const domain = "demo.schulkern.test"
	blobs := t.TempDir()
	// The database was a test instance with testers bound to a staff, a guardian and a student persona.
	var bindings []string
	for _, p := range []seed.Person{seed.Karin, seed.Lukas, seed.Mirjam, seed.Nora} {
		bindings = append(bindings, tagged("tester."+strings.ToLower(p.FirstName)+"@demo.schulkern.test", mine)+":"+p.Persona)
	}
	bound := resetEnv(db, strings.Join(bindings, ","), blobs)
	bound["SCHULKERN_FIELD_KEYS"] = crypto.NewKeySpec()
	if r := schulkern(t, bin, bound, "demo-reset"); r.code != 0 {
		t.Fatalf("demo-reset with testers: %d\n%s", r.code, r.output())
	}
	demoTeamDay(t, pool)
	demoListsOfLukas(t, pool)
	// Testers and the domain together are refused, and nothing changes.
	both := resetEnv(db, strings.Join(bindings, ","), blobs)
	both["SCHULKERN_DEMO_MAIL_DOMAIN"] = domain
	if r := schulkern(t, bin, both, "demo-reset"); r.code != 1 || !strings.Contains(r.stderr, "exclude each other") ||
		count(t, pool, `SELECT count(*) FROM users WHERE email::text LIKE '%' || $1 || '%'`, mine) != 4 {
		t.Fatalf("demo-reset with testers and a domain: %d\n%s", r.code, r.output())
	}
	public := resetEnv(db, "", blobs)
	public["SCHULKERN_DEMO_MAIL_DOMAIN"], public["SCHULKERN_FIELD_KEYS"] = domain, bound["SCHULKERN_FIELD_KEYS"]
	if r := schulkern(t, bin, public, "demo-reset"); r.code != 0 {
		t.Fatalf("demo-reset with the domain: %d\n%s", r.code, r.output())
	}
	demoListsOfLukas(t, pool)
	// The personas carry their role addresses, and no account has an address of another domain.
	var personas string
	if err := pool.QueryRow(context.Background(), `
		SELECT string_agg(d.persona || ' ' || u.email, ', ' ORDER BY d.persona) FROM demo_personas d JOIN users u USING (user_id)`).Scan(&personas); err != nil {
		t.Fatal(err)
	}
	want := "UP-01 eltern@" + domain + ", UP-03 schueler@" + domain + ", UP-04 lehrperson@" + domain + ", UP-05 kueche@" + domain +
		", UP-06 bus@" + domain + ", UP-07 betreuung@" + domain + ", UP-08 finanzen@" + domain + ", UP-09 schulleitung@" + domain +
		", UP-10 datenschutz@" + domain + ", UP-12 sekretariat@" + domain
	if personas != want {
		t.Fatalf("personas:\n%s\nwant:\n%s", personas, want)
	}
	if n := count(t, pool, `SELECT count(*) FROM users WHERE email::text NOT LIKE '%@' || $1`, domain); n != 0 {
		t.Fatalf("%d accounts outside the demo's domain", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM students WHERE email IS NOT NULL AND email::text NOT LIKE '%@' || $1`, domain); n != 0 {
		t.Fatalf("%d student addresses outside the demo's domain", n)
	}

	s := demoServer(t, bin, db, "betrieb@"+domain, map[string]string{"SCHULKERN_DEMO_MAIL_DOMAIN": domain, "SCHULKERN_FIELD_KEYS": bound["SCHULKERN_FIELD_KEYS"]})
	visitor := demoSignIn(t, s, seed.Andrea.Persona, nil)
	if visitor.StatusCode != http.StatusOK {
		t.Fatalf("demo sign-in as the secretary: %d", visitor.StatusCode)
	}
	rpc := s.client.Socket(visitor.Cookies())
	leaks := func(what string, m proto.Message) {
		t.Helper()
		raw, err := proto.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), mine) || strings.Contains(string(raw), "@example.ch") {
			t.Fatalf("%s shows an address outside the demo's domain", what)
		}
	}
	var ids []string
	for _, kind := range []corev1.PersonKind{corev1.PersonKind_PERSON_KIND_STUDENT, corev1.PersonKind_PERSON_KIND_GUARDIAN, corev1.PersonKind_PERSON_KIND_STAFF} {
		var list corev1.ListPeopleResponse
		if code, msg := rpc.Unary("/schulkern.core.v1.MasterDataService/ListPeople", &corev1.ListPeopleRequest{Kind: kind, Limit: 500}, &list); code != 0 {
			t.Fatalf("ListPeople %s: %d %s", kind, code, msg)
		}
		leaks("the list of "+kind.String(), &list)
		for _, r := range list.GetRows() {
			ids = append(ids, r.GetId())
		}
	}
	// The roster, and UP-04 as a guardian with his daughter.
	if len(ids) != 55+85+13+2 {
		t.Fatalf("%d people listed, want %d", len(ids), 55+85+13+2)
	}
	for _, id := range ids {
		var page corev1.GetPersonResponse
		if code, msg := rpc.Unary("/schulkern.core.v1.MasterDataService/GetPerson", &corev1.GetPersonRequest{Id: id}, &page); code != 0 {
			t.Fatalf("GetPerson: %d %s", code, msg)
		}
		leaks("a person's page", &page)
	}

	// The school admin's visitor adds a student with a guardian @example.ch: refused, nothing stored.
	admin := demoSignIn(t, s, seed.Karin.Persona, nil)
	if admin.StatusCode != http.StatusOK {
		t.Fatalf("demo sign-in as the school admin: %d", admin.StatusCode)
	}
	var classes corev1.ListClassesResponse
	adminRPC := s.client.Socket(admin.Cookies())
	if code, msg := adminRPC.Unary("/schulkern.core.v1.MasterDataService/ListClasses", &corev1.ListClassesRequest{}, &classes); code != 0 || len(classes.GetClasses()) == 0 {
		t.Fatalf("ListClasses: %d %s", code, msg)
	}
	var created corev1.CreateStudentResponse
	code, msg := adminRPC.Unary("/schulkern.core.v1.MasterDataService/CreateStudent", &corev1.CreateStudentRequest{
		IdempotencyKey: "0190a3c4-0000-7000-8000-000000000101", FirstName: "Milan", LastName: "Kovac", Locale: "de-CH", Grade: 11,
		ClassId: classes.GetClasses()[0].GetId(), Guardians: []*corev1.NewGuardian{{FirstName: "Jana", LastName: "Kovac", Email: "jana.kovac@example.ch"}},
	}, &created)
	if code != 9 || msg != "mail_domain:"+domain || count(t, pool, `SELECT count(*) FROM students WHERE last_name = 'Kovac'`) != 0 {
		t.Fatalf("a guardian @example.ch on the demo: %d %s", code, msg)
	}
}

// rosterAccounts are the accounts of the roster besides the personas (seed v2): the five teachers
// without a persona, the 26 OS students but Nora and the 84 guardians but Mirjam.
const rosterAccounts = 5 + 26 + 84

// The Job of every rollout loads the example data when those of its binary are others than the ones in the database, once, and also after a
// load that broke off; a rollout with the same data leaves the visitors' changes alone (owner, 2026-12-26).
func TestDemoReset_ifUnseededLoadsChangedData(t *testing.T) {
	t.Parallel()
	pool := testfx.NewEmpty(t)
	env := resetEnv(dsn(t, pool), "", t.TempDir())
	older, newer := build(t, "seed-older"), build(t, "seed-newer")
	run := func(bin, want string) {
		t.Helper()
		if r := schulkern(t, bin, env, "demo-reset", "--if-unseeded"); r.code != 0 || !strings.Contains(r.stdout, want) {
			t.Fatalf("want %q: %d\n%s", want, r.code, r.output())
		}
	}
	change := func() {
		t.Helper()
		if _, err := pool.Exec(context.Background(), `UPDATE users SET first_name = 'Geändert' WHERE email = $1`, seed.Lukas.Email); err != nil {
			t.Fatal(err)
		}
	}
	changed := func(want int) {
		t.Helper()
		if n := count(t, pool, `SELECT count(*) FROM users WHERE first_name = 'Geändert'`); n != want {
			t.Fatalf("%d changes of visitors, want %d", n, want)
		}
	}
	// Two loads at once (03:00 and a rollout): the second waits for the first and finds its data.
	both := func(bin string) {
		t.Helper()
		a, b := startSchulkern(t, bin, env, "demo-reset", "--if-unseeded"), startSchulkern(t, bin, env, "demo-reset", "--if-unseeded")
		ra, rb := wait(t, a), wait(t, b)
		if ra.code != 0 || rb.code != 0 || strings.Count(ra.stdout+rb.stdout, "the demo seed is restored") != 1 ||
			strings.Count(ra.stdout+rb.stdout, "already in place") != 1 {
			t.Fatalf("two at once: %d\n%s\n%d\n%s", ra.code, ra.output(), rb.code, rb.output())
		}
	}
	const loaded, kept = "the demo seed is restored", "already in place"
	run(older, loaded)
	change()
	run(older, kept)
	changed(1)
	both(newer)
	changed(0)
	change()
	run(newer, kept)
	changed(1)
	// The nightly load breaks off: the Job loads again, though the data of its binary were in place before.
	if _, err := pool.Exec(context.Background(), `CREATE FUNCTION breaks_off() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE 'broken off'; END $$;
		CREATE TRIGGER breaks_off BEFORE UPDATE ON school_settings FOR EACH STATEMENT EXECUTE FUNCTION breaks_off()`); err != nil {
		t.Fatal(err)
	}
	if r := schulkern(t, newer, env, "demo-reset"); r.code == 0 || !strings.Contains(r.output(), "broken off") {
		t.Fatalf("the load did not break off: %d\n%s", r.code, r.output())
	}
	if _, err := pool.Exec(context.Background(), `DROP FUNCTION breaks_off() CASCADE`); err != nil {
		t.Fatal(err)
	}
	run(newer, loaded)
	changed(0)
}

// The first seeding of a fresh install (the Sync hook Job of components/demo-reset) seeds an empty
// database once and leaves a seeded one, with the visitors' changes, alone.
func TestDemoReset_ifUnseededSeedsOnlyAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewEmpty(t)
	env := resetEnv(dsn(t, pool), "", t.TempDir())
	ctx := context.Background()

	first := schulkern(t, bin, env, "demo-reset", "--if-unseeded")
	if first.code != 0 || !strings.Contains(first.stdout, "the demo seed is restored") {
		t.Fatalf("first run: %d\n%s", first.code, first.output())
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET first_name = 'Geändert' WHERE email = $1`, seed.Lukas.Email); err != nil {
		t.Fatal(err)
	}
	again := schulkern(t, bin, env, "demo-reset", "--if-unseeded")
	if again.code != 0 || !strings.Contains(again.stdout, "already in place") {
		t.Fatalf("second run: %d\n%s", again.code, again.output())
	}
	if n := count(t, pool, `SELECT count(*) FROM users WHERE first_name = 'Geändert'`); n != 1 {
		t.Fatalf("the second run changed the visitors' data (%d)", n)
	}
	prod := map[string]string{"SCHULKERN_ENV": "production", "SCHULKERN_DB_URL": env["SCHULKERN_DB_URL"], "SCHULKERN_BLOB_DIR": env["SCHULKERN_BLOB_DIR"]}
	if res := schulkern(t, bin, prod, "demo-reset", "--if-unseeded"); res.code == 0 {
		t.Fatalf("production was not refused\n%s", res.output())
	}
}
