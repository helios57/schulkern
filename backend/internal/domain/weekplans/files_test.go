package weekplans_test

import (
	"bytes"
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/pictures"
	"github.com/helios57/schulkern/backend/internal/domain/weekplans"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// Two children of a class who read the same have their whole names on paper, together and each alone, filled, empty and in the file; the others keep theirs.
func TestPaper_twoChildrenWithTheSameShortName(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	s.exec(`UPDATE students SET first_name = 'Leo', last_name = 'Kunz' WHERE student_id = $1::uuid`, s.mael)
	plans := map[string]string{}
	for _, student := range []string{s.leo, s.mael, s.norah} {
		plan, err := s.write(lukas, student, "2027-01-11", "2027-01-15", true, area("Lesen", "Buch"))
		s.ok(err)
		plans[student] = plan.PlanId
	}
	titles := func(req *weekplansv1.PrintWeekPlansRequest) string {
		file, _, err := s.print(lukas, req)
		s.ok(err)
		var out []string
		for _, line := range strings.Split(words(file), "|") {
			if name, ok := strings.CutPrefix(line, "Wochenplan von "); ok {
				out = append(out, name)
			}
		}
		return strings.Join(out, "; ")
	}
	for _, paper := range []weekplansv1.WeekPlanPaper{large, compact} {
		same(t, "together", titles(&weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plans[s.leo], plans[s.mael]}, Paper: paper}), "Leo Keller, 3./4. Klasse; Leo Kunz, 3./4. Klasse")
		same(t, "one alone", titles(&weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plans[s.leo]}, Paper: paper}), "Leo Keller, 3./4. Klasse")
		same(t, "a form", titles(&weekplansv1.PrintWeekPlansRequest{StudentIds: []string{s.mael}, Paper: paper}), "Leo Kunz, 3./4. Klasse")
		same(t, "nobody else", titles(&weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plans[s.norah]}, Paper: paper}), "Norah K., OS 7/8")
	}
	file, err := s.export(lukas, s.leo)
	s.ok(err)
	has(t, "the file", words(file), "Wochenplan von Leo Keller, 3./4. Klasse")
	same(t, "her page", s.read(lukas, s.mael, "").Name, "Leo Kunz")
	// In two classes both are still told apart, on paper alone and together, and each page of a long plan says whose it is.
	s.exec(`UPDATE student_enrollments e SET class_id = n.class_id FROM classes c, classes n WHERE e.student_id = $1::uuid AND c.class_id = e.class_id AND n.academic_year_id = c.academic_year_id AND n.name = 'Basisstufe'`, s.mael)
	same(t, "his page", s.read(lukas, s.mael, "").Name, "Leo K.")
	same(t, "two classes", titles(&weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plans[s.leo], plans[s.mael]}, Paper: large}), "Leo Keller, 3./4. Klasse; Leo Kunz, Basisstufe")
	same(t, "one of them", titles(&weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plans[s.mael]}, Paper: large}), "Leo Kunz, Basisstufe")
	long := make([]string, 40)
	for i := range long {
		long[i] = fmt.Sprint("Aufgabe ", i)
	}
	plan, err := s.write(lukas, s.leo, "2027-01-18", "2027-01-22", true, area("Lesen", long...), area("Rechnen", long...))
	s.ok(err)
	file, _, err = s.print(lukas, &weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plan.PlanId}, Paper: large})
	s.ok(err)
	if n := strings.Count(words(file), "Wochenplan von Leo Keller, 3./4. Klasse"); n != pages(file) || n < 2 {
		t.Errorf("%d of %d pages say whose they are", n, pages(file))
	}
	// Both have left.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-16') WHERE student_id = ANY($1::uuid[])`, []string{s.leo, s.mael})
	s.clock.Set(time.Date(2027, 1, 20, 8, 0, 0, 0, clock.Zurich))
	same(t, "after they have left", s.read(s.as("Karin Tobler"), s.leo, "").Name, "Leo Keller")
}

// The collection of the school: who added and took out what stands in the audit trail, and the open pages hear of it, by ids alone. A picture of a coach does neither.
func TestPictures_aChangeOfTheCollectionIsKeptAndTold(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	const trail = `SELECT coalesce(string_agg(coalesce(before_value, '') || '>' || coalesce(after_value, ''), ', ' ORDER BY entry_id), '') FROM admin_audit_log WHERE field = $1`
	told := func() string {
		return s.text(`SELECT (SELECT count(*) FROM domain_events WHERE type = $1) || ' ' || coalesce((SELECT scopes::text FROM domain_events WHERE type = $1 ORDER BY event_id DESC LIMIT 1), '')`, weekplans.EventChanged)
	}
	before := told()
	s.picture(s.as("Lukas Meier"), "", false)
	same(t, "a picture of a coach", s.text(trail, weekplans.PictureField)+told(), before)
	id := s.picture(karin, "Buch", true)
	if told() == before || !strings.Contains(told(), "school") {
		t.Errorf("nobody hears of the new picture: %s", told())
	}
	after := told()
	_, err := s.admin.RemoveWeekPlanPicture(karin, &weekplansv1.RemoveWeekPlanPictureRequest{IdempotencyKey: key(), PictureId: id})
	s.ok(err)
	if told() == after {
		t.Error("nobody hears that it is gone")
	}
	same(t, "the trail", s.text(trail, weekplans.PictureField), ">Buch, Buch>")
}

// Who may not add a picture makes the server open none, and one in the colours of a printing house is refused by name.
func TestPictures_theRightComesFirst(t *testing.T) {
	s := newSite(t)
	_, err := s.svc.AddWeekPlanPicture(s.as("Claudia Schmid"), &weekplansv1.AddWeekPlanPictureRequest{IdempotencyKey: key(), Data: []byte("x")})
	s.want("who makes no plans", err, codes.PermissionDenied, "student")
	// The head of a JPEG with four colours.
	cmyk := append([]byte{0xFF, 0xD8, 0xFF, 0xC0, 0, 20, 8, 0, 8, 0, 8, 4}, make([]byte, 12)...)
	_, err = s.svc.AddWeekPlanPicture(s.as("Lukas Meier"), &weekplansv1.AddWeekPlanPictureRequest{IdempotencyKey: key(), Data: append(cmyk, 0xFF, 0xD9)})
	s.want("four colours", err, codes.InvalidArgument, "colours")
}

// A file of 200 plans with a picture each, about 100 MB, never stands in the memory: it is written while it is sent.
func TestExport_aLargeFileIsNeverInTheMemory(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	const plans, size = 200, 500 << 10
	s.ok(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		first := time.Date(2020, 1, 6, 0, 0, 0, 0, time.UTC)
		for i := range plans {
			file := bytes.Repeat([]byte(fmt.Sprintf("%08d", i)), size/8)
			id, err := weekplans.StorePicture(ctx, tx, s.blobs, s.clock.Now(), "", "", false, pictures.Drawn{JPEG: file, Width: 800, Height: 600})
			if err != nil {
				return err
			}
			day := first.AddDate(0, 0, 7*i)
			if err := weekplans.Write(ctx, tx, nil, s.clock.Now(), weekplans.Fixture{StudentID: s.leo, CoachID: s.person("Lukas Meier"), First: day, Last: day.AddDate(0, 0, 4),
				Areas: []weekplans.FixtureArea{{Name: "Lesen", Tasks: []weekplans.FixtureTask{{Text: "Buch", PictureID: id}}}}}); err != nil {
				return err
			}
		}
		return nil
	}))
	var m runtime.MemStats
	live := func() uint64 {
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before, peak, sent, n := live(), uint64(0), 0, 0
	s.ok(s.svc.ExportWeekPlans(&weekplansv1.ExportWeekPlansRequest{StudentId: s.leo}, sink[weekplansv1.ExportWeekPlansResponse]{ctx: s.as("Mirjam Keller"), got: func(x *weekplansv1.ExportWeekPlansResponse) {
		sent += len(x.File.Data)
		if n++; n%20 == 0 {
			peak = max(peak, live())
		}
	}}))
	t.Logf("%d bytes sent, at most %d bytes more in the memory", sent, int64(peak)-int64(before))
	if sent < plans*size || peak > before+16<<20 {
		t.Errorf("%d bytes sent, %d bytes in the memory before, %d at most", sent, before, peak)
	}
}

// One file at a time: whoever takes hers too slowly loses it, and the next one gets hers; one that has gone meanwhile stops waiting.
func TestExport_oneAtATimeAndNobodyBlocksIt(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	_, err := s.write(lukas, s.leo, "2027-01-11", "2027-01-15", true, area("Lesen", "Buch"))
	s.ok(err)
	s.svc.SendWithin(200 * time.Millisecond)
	stuck, free := make(chan struct{}), make(chan struct{})
	defer close(free)
	slow := make(chan error, 1)
	go func() {
		slow <- s.svc.ExportWeekPlans(&weekplansv1.ExportWeekPlansRequest{StudentId: s.leo}, sink[weekplansv1.ExportWeekPlansResponse]{ctx: lukas, got: func(*weekplansv1.ExportWeekPlansResponse) {
			close(stuck)
			<-free
		}})
	}()
	<-stuck
	gone, leave := context.WithCancel(lukas)
	leave()
	if _, err := s.export(gone, s.leo); err == nil {
		t.Error("somebody who has gone still waits")
	}
	if file, err := s.export(lukas, s.leo); err != nil || pages(file) != 1 {
		t.Errorf("the next one: %v", err)
	}
	s.want("the slow one", <-slow, codes.DeadlineExceeded, "the file was not taken in time")
}

// The time runs for each piece anew: a slow reader who goes on taking gets the whole file, one who stops does not, and nobody holds the others for ever.
func TestExport_aSlowReaderWhoGoesOnTaking(t *testing.T) {
	for _, x := range []struct {
		what   string
		pieces int
		each   time.Duration
		want   codes.Code
	}{{"slow, but on it", 6, 90 * time.Second, codes.OK}, {"stops taking", 6, 3 * time.Minute, codes.DeadlineExceeded}, {"takes for ever", 30, 90 * time.Second, codes.DeadlineExceeded}} {
		synctest.Test(t, func(t *testing.T) {
			got := 0
			err := weekplans.SendFile(t.Context(), x.pieces, func([]byte) error {
				time.Sleep(x.each)
				got++
				return nil
			})
			time.Sleep(x.each) // the sender of a file that was given up ends too
			if status.Code(err) != x.want || x.want == codes.OK && got != x.pieces {
				t.Errorf("%s: %v after %d of %d pieces", x.what, err, got, x.pieces)
			}
		})
	}
}
