package comm_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

const (
	inSchool = "SCHOOL"
	inPublic = "PUBLIC"
	marco    = "marco.aeschlimann@example.ch"
)

// authority gives every guardian but an information-only one the right to consent, as the office does after the import.
func (s *site) authority() {
	s.exec(`UPDATE student_guardians SET consent_authority = true WHERE NOT info_only`)
}

// photoAnswer is an answer to the question about photos (SCHOOL or PUBLIC), to the text that holds now.
func (s *site) photoAnswer(student, reach string, yes bool) *corev1.AnswerPermissionRequest {
	version := get[int32](s, `SELECT text_version FROM permission_topics WHERE reach = $1`, reach)
	return &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: student, TopicId: s.question(reach), Choice: map[bool]int32{true: 1}[yes], TextVersion: version}
}

func (s *site) question(reach string) string {
	return get[string](s, `SELECT topic_id::text FROM permission_topics WHERE reach = $1`, reach)
}

// takeOver is the office, which takes over everything that waits for it.
func (s *site) takeOver() {
	s.t.Helper()
	list, err := s.permissions.ListAllowed(s.as(andrea), &corev1.ListAllowedRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	var ids []string
	for _, r := range list.Requests {
		ids = append(ids, r.Id)
	}
	if len(ids) == 0 {
		return
	}
	if _, err := s.permissions.TakeOverPermissions(s.as(andrea), &corev1.TakeOverPermissionsRequest{IdempotencyKey: key(), RequestIds: ids}); err != nil {
		s.t.Fatal(err)
	}
}

// allows is an answer about photos that the office has taken over.
func (s *site) allows(email, student, reach string, yes bool) {
	s.t.Helper()
	if _, err := s.permissions.AnswerPermission(s.as(email), s.photoAnswer(student, reach, yes)); err != nil {
		s.t.Fatal(err)
	}
	s.takeOver()
}

// given are the forms of a child as the office reads them: "Theaterbesuch in Thun REGISTERED Sandra Wyss yes", an old answer with "old".
func (s *site) given(student string) string {
	s.t.Helper()
	out, err := s.consents.ListConsents(s.as(andrea), &commv1.ListConsentsRequest{StudentId: student})
	if err != nil {
		s.t.Fatal(err)
	}
	var rows []string
	for _, f := range out.Child.Forms {
		row := f.Title + " " + strings.TrimPrefix(f.State.String(), "REGISTRATION_STATE_")
		for _, d := range f.Decisions {
			row += " " + d.Name + map[bool]string{true: " yes", false: " no"}[d.Agrees]
			if !d.Holds {
				row += " old"
			}
			if d.EnteredBy != "" {
				row += " by " + d.EnteredBy + " «" + d.Note + "»"
			}
		}
		rows = append(rows, row)
	}
	return strings.Join(rows, " | ")
}

// taken is a photo with the children on it, or the word that there are none, uploaded by the person.
func (s *site) taken(email string, students ...string) *commv1.Photo {
	s.t.Helper()
	return &commv1.Photo{AttachmentId: s.uploaded(email, "Foto.png", anyPNG()), StudentIds: students, Nobody: len(students) == 0}
}

// fetch asks for a file at its direct address.
func (s *site) fetch(email, id string) int {
	s.t.Helper()
	s.person = s.principal(email)
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, comm.FilesPath+"/"+id, nil))
	return w.Code
}

// try publishes and returns the children on photos without the permission.
func (s *site) try(email, id string, version int64, c *commv1.AnnouncementContent) (*commv1.Announcement, []string) {
	s.t.Helper()
	out, err := s.announcements.SaveAnnouncement(s.as(email), &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: id, Version: version, Content: c, Publish: true})
	if err != nil {
		s.t.Fatal(err)
	}
	var missing []string
	for _, m := range out.Missing {
		missing = append(missing, m.StudentName+" "+string(rune('0'+m.Position)))
	}
	if (out.Announcement == nil) != (len(missing) > 0) {
		s.t.Errorf("published %v, missing %v", out.Announcement != nil, missing)
	}
	return out.Announcement, missing
}

// UJ-04.S5 and E10: publishing stops for a child without consent, and a revoked consent hides the photo from everyone at once.
func TestPhotos_consent(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	third := get[string](s, `SELECT e.student_id::text FROM student_enrollments e WHERE e.class_id = $1::uuid AND NOT (e.student_id = ANY($2::uuid[])) ORDER BY 1 LIMIT 1`, s.class("3./4. Klasse"), []string{leo, mael})
	name := get[string](s, `SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, third)
	s.allows(mirjam, leo, inSchool, true)
	s.allows(sandra, mael, inSchool, true)

	c := letter("Fotos vom Klassenfest", s.klasse("3./4. Klasse"))
	c.Photos = []*commv1.Photo{s.taken(lukas, leo), s.taken(lukas, leo, mael), s.taken(lukas, mael, third)}
	if _, missing := s.try(lukas, "", 0, c); !slices.Equal(missing, []string{name + " 3"}) {
		t.Fatalf("missing: %v", missing)
	}
	s.run()
	if n := get[int](s, `SELECT count(*)::int FROM announcements`); n != 0 || len(s.told(mirjam)) != 1 { // that her answer holds
		t.Fatalf("something was stored or sent: %d", n)
	}
	// A draft keeps what she has done; it needs no consent, and its photos are hers alone.
	draft, err := s.save(s.as(lukas), "", 0, c, false, "")
	if err != nil || len(draft.Content.Photos) != 3 || !slices.Equal(draft.Content.Photos[1].StudentNames, []string{"Leo Keller", "Mael Wyss"}) {
		t.Fatalf("the draft: %v %v", draft, err)
	}
	if s.fetch(lukas, c.Photos[2].AttachmentId) != http.StatusOK || s.fetch(mirjam, c.Photos[0].AttachmentId) != http.StatusNotFound {
		t.Error("who reads the photos of a draft")
	}
	c.Photos = c.Photos[:2]
	a, missing := s.try(lukas, draft.Id, draft.Version, c)
	if a == nil || get[int](s, `SELECT count(*)::int FROM announcement_attachments`) != 2 {
		t.Fatalf("after removing it: %v %v", a, missing)
	}
	got, err := s.read(mirjam, a.Id)
	if err != nil || len(got.Content.Photos) != 2 || len(got.Attachments) != 0 {
		t.Fatalf("the family: %v %v", got, err)
	}
	if p := got.Content.Photos[1]; len(p.StudentIds)+len(p.StudentNames) != 0 || p.Nobody {
		t.Errorf("a family reads who is on a photo: %v", p)
	}
	if s.fetch(sandra, c.Photos[0].AttachmentId) != http.StatusOK {
		t.Error("the photo of the class")
	}

	// Mirjam revokes: both photos show Leo, the first one alone.
	s.allows(mirjam, leo, inSchool, false)
	for _, who := range []string{sandra, lukas, karin, mirjam} {
		if s.fetch(who, c.Photos[0].AttachmentId) != http.StatusNotFound || s.fetch(who, c.Photos[1].AttachmentId) != http.StatusNotFound {
			t.Errorf("%s still gets a photo of Leo", who)
		}
	}
	if got, _ = s.read(sandra, a.Id); len(got.Content.Photos) != 0 {
		t.Errorf("Sandra still sees %v", got.Content.Photos)
	}
	if got, _ = s.read(lukas, a.Id); len(got.Content.Photos) != 2 || !got.Content.Photos[0].Hidden || got.Content.Photos[0].HiddenSince == nil {
		t.Errorf("the author: %v", got.Content.Photos)
	}
	s.last(mirjam, "Die Antwort für Leo Keller zu «Fotos und Videos: Schulintern» gilt jetzt: nicht erlaubt.")
	s.wantTold(lukas, "Für Leo Keller gilt bei «Fotos und Videos: Schulintern» jetzt: erlaubt.", "Für Mael Wyss gilt bei «Fotos und Videos: Schulintern» jetzt: erlaubt.",
		"Für Leo Keller gilt bei «Fotos und Videos: Schulintern» jetzt: nicht erlaubt. Bitte nehmt schon veröffentlichte Fotos und Videos mit dem Kind weg.")
	// A typo is corrected without a word about the hidden photos; Leo on another photo stops it.
	c.Title = "Fotos vom Klassenfest im September"
	if a, missing = s.try(lukas, a.Id, a.Version, c); a == nil || !a.Content.Photos[0].Hidden {
		t.Fatalf("a typo: %v", missing)
	}
	more := letter(c.Title, c.Audience)
	more.Photos = append(slices.Clone(c.Photos), s.taken(lukas, leo))
	if _, missing = s.try(lukas, a.Id, a.Version, more); !slices.Equal(missing, []string{"Leo Keller 3"}) {
		t.Errorf("another photo of Leo: %v", missing)
	}
	s.allows(mirjam, leo, inSchool, true)
	if got, _ = s.read(sandra, a.Id); len(got.Content.Photos) != 2 || s.fetch(sandra, c.Photos[0].AttachmentId) != http.StatusOK {
		t.Error("agreed again")
	}
	if text := get[string](s, `SELECT string_agg(field || ' ' || coalesce(before_value, '') || '>' || after_value, ', ' ORDER BY entry_id) FROM admin_audit_log WHERE action = 'CONSENT_CHANGED' AND subject_id = $1::uuid`, leo); text !=
		"Schulintern >given, Schulintern given>refused, Schulintern refused>given" {
		t.Errorf("the audit trail: %s", text)
	}
}

// Every photo needs the permission inside the school, whoever reads the announcement.
func TestPhotos_reach(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo, ben := s.student("Leo", "Keller"), s.student("Ben", "Aeschlimann")
	s.allows(mirjam, leo, inPublic, true) // the one is not the other
	to := map[string]*commv1.Audience{"her class": s.klasse("3./4. Klasse"), "the school": {Kind: school}, "a group": groupOf(leo)}
	publish := func(want string) {
		t.Helper()
		for what, audience := range to {
			c := letter("Fotos", audience)
			c.Photos = []*commv1.Photo{s.taken(karin, leo)}
			if _, missing := s.try(karin, "", 0, c); strings.Join(missing, ", ") != want {
				t.Errorf("%s: %v, want %q", what, missing, want)
			}
		}
	}
	publish("Leo Keller 1")
	s.allows(mirjam, leo, inSchool, true)
	publish("")

	// What does not go: a child she does not write to, a PDF, the same file twice, a photo without a word about who is on it, and a picture
	// among the files.
	other := letter("Fotos", s.klasse("3./4. Klasse"))
	photo := s.taken(lukas, ben)
	picture := s.uploaded(lukas, "Bild.png", anyPNG())
	pdf := s.uploaded(lukas, "Liste.pdf", "%PDF-1.4 Liste")
	for what, x := range map[string]struct {
		change  func(*commv1.AnnouncementContent)
		code    codes.Code
		message string
	}{
		"a child of another teacher": {func(c *commv1.AnnouncementContent) { c.Photos = []*commv1.Photo{photo} }, codes.PermissionDenied, "photos"},
		"an unknown child": {func(c *commv1.AnnouncementContent) {
			c.Photos = []*commv1.Photo{{AttachmentId: photo.AttachmentId, StudentIds: []string{key()}}}
		}, codes.PermissionDenied, "photos"},
		"a PDF": {func(c *commv1.AnnouncementContent) { c.Photos = []*commv1.Photo{{AttachmentId: pdf, Nobody: true}} }, codes.InvalidArgument, "photos"},
		"no ID": {func(c *commv1.AnnouncementContent) { c.Photos = []*commv1.Photo{{AttachmentId: "x"}} }, codes.InvalidArgument, "photos"},
		"nobody and Leo": {func(c *commv1.AnnouncementContent) {
			c.Photos = []*commv1.Photo{{AttachmentId: picture, Nobody: true, StudentIds: []string{leo}}}
		}, codes.InvalidArgument, "photos"},
		"no word":             {func(c *commv1.AnnouncementContent) { c.Photos = []*commv1.Photo{{AttachmentId: picture}} }, codes.InvalidArgument, "photo_children"},
		"a picture as a file": {func(c *commv1.AnnouncementContent) { c.AttachmentIds = []string{pdf, picture} }, codes.InvalidArgument, "pictures"},
		"a file and a photo": {func(c *commv1.AnnouncementContent) {
			c.AttachmentIds, c.Photos = []string{pdf}, []*commv1.Photo{{AttachmentId: pdf}}
		}, codes.InvalidArgument, "photos"},
		"too many": {func(c *commv1.AnnouncementContent) {
			for range 21 {
				c.Photos = append(c.Photos, &commv1.Photo{AttachmentId: key()})
			}
		}, codes.InvalidArgument, "photos"},
	} {
		c := letter(other.Title, other.Audience)
		x.change(c)
		_, err := s.save(s.as(lukas), "", 0, c, true, "")
		s.want(what, err, x.code, x.message)
	}
	c := letter("Fotos", &commv1.Audience{Kind: school})
	c.Photos = []*commv1.Photo{s.taken(karin, key())}
	_, err := s.save(s.as(karin), "", 0, c, true, "")
	s.want("an unknown child at the office", err, codes.InvalidArgument, "photos")
	// An event has photos too, and one on which nobody is recognised needs no consent.
	e := s.excursion()
	e.Photos = []*commv1.Photo{s.taken(lukas)}
	if a, missing := s.try(lukas, "", 0, e); a == nil || !a.Content.Photos[0].Nobody || s.fetch(sandra, e.Photos[0].AttachmentId) != http.StatusOK {
		t.Errorf("a photo of the forest: %v %v", a, missing)
	}
	// A picture that stood among the files of a letter from before stays there.
	b := s.publish(lukas, letter("Plan", s.klasse("3./4. Klasse")))
	s.exec(`UPDATE announcement_attachments SET announcement_id = $1::uuid, position = 1 WHERE attachment_id = $2::uuid`, b.Id, picture)
	old := letter("Plan der Woche", s.klasse("3./4. Klasse"))
	old.AttachmentIds = []string{picture}
	if _, err := s.save(s.as(lukas), b.Id, b.Version, old, true, ""); err != nil {
		t.Errorf("a letter with an old picture: %v", err)
	}
}

// A picture never stops being a photo: its ID among the files is refused, so nobody is asked about in vain.
func TestPhotos_neverBecomeFiles(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo := s.student("Leo", "Keller")
	s.allows(mirjam, leo, inSchool, true)
	c := letter("Fotos", s.klasse("3./4. Klasse"))
	c.Photos = []*commv1.Photo{s.taken(lukas, leo)}
	a, _ := s.try(lukas, "", 0, c)
	s.allows(mirjam, leo, inSchool, false)
	c.AttachmentIds, c.Photos = []string{c.Photos[0].AttachmentId}, nil
	_, err := s.save(s.as(lukas), a.Id, a.Version, c, true, "")
	s.want("a hidden photo as a file", err, codes.InvalidArgument, "pictures")
	if s.fetch(sandra, c.AttachmentIds[0]) != http.StatusNotFound {
		t.Error("it is out")
	}
}

// A photo that is hidden because a consent is missing stays hidden: its author cannot unmark the child or say that one recognises nobody, but
// she can take the photo out, change the text, and unmark a child whose family agreed.
func TestPhotos_aHiddenOneIsNotUnmarked(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.allows(mirjam, leo, inSchool, true)
	s.allows(sandra, mael, inSchool, true)
	c := letter("Fotos", s.klasse("3./4. Klasse"))
	c.Photos = []*commv1.Photo{s.taken(lukas, leo, mael), s.taken(lukas, mael)}
	a, _ := s.try(lukas, "", 0, c)
	s.allows(mirjam, leo, inSchool, false)
	first := c.Photos[0].AttachmentId
	for what, change := range map[string]*commv1.Photo{
		"without Leo's mark": {AttachmentId: first, StudentIds: []string{mael}},
		"with nobody on it":  {AttachmentId: first, Nobody: true},
	} {
		next := letter("Fotos", c.Audience)
		next.Photos = []*commv1.Photo{change, c.Photos[1]}
		_, err := s.save(s.as(lukas), a.Id, a.Version, next, true, "")
		s.want(what, err, codes.FailedPrecondition, "photo_hidden")
		if s.fetch(sandra, first) != http.StatusNotFound {
			t.Errorf("%s: the photo is out", what)
		}
	}
	// Mael's family agreed: his mark may go, and Leo's hides the photo as before.
	c.Photos[0].StudentIds = []string{leo}
	if a, _ = s.try(lukas, a.Id, a.Version, c); a == nil || !a.Content.Photos[0].Hidden {
		t.Fatalf("without Mael's mark: %v", a)
	}
	c.Photos = c.Photos[1:]
	if a, _ = s.try(lukas, a.Id, a.Version, c); a == nil || len(a.Content.Photos) != 1 || s.fetch(lukas, first) != http.StatusNotFound {
		t.Fatalf("the photo is taken out: %v", a)
	}
}

// A child who is deleted takes no photo with her into the open: a hidden one never comes back, also after a change of the letter.
func TestPhotos_deletedChild(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.allows(mirjam, leo, inSchool, true)
	s.allows(sandra, mael, inSchool, true)
	c := letter("Fotos", s.klasse("3./4. Klasse"))
	c.Photos = []*commv1.Photo{s.taken(lukas, leo, mael), s.taken(lukas, mael)}
	a, _ := s.try(lukas, "", 0, c)
	s.allows(mirjam, leo, inSchool, false)
	s.exec(`UPDATE photo_tags SET student_id = NULL WHERE student_id = $1::uuid`, leo) // what ON DELETE SET NULL leaves of her
	if rule := get[string](s, `SELECT confdeltype::text FROM pg_constraint WHERE conrelid = 'photo_tags'::regclass AND confrelid = 'students'::regclass`); rule != "n" {
		t.Errorf("a tag goes with its student: %s", rule)
	}
	c.Title = "Fotos vom Fest"
	c.Photos[0].StudentIds = []string{mael}
	if a, _ = s.try(lukas, a.Id, a.Version, c); a == nil || !a.Content.Photos[0].Hidden || a.Content.Photos[1].Hidden {
		t.Fatalf("after a change: %v", a)
	}
	if s.fetch(sandra, c.Photos[0].AttachmentId) != http.StatusNotFound || s.fetch(sandra, c.Photos[1].AttachmentId) != http.StatusOK {
		t.Error("the photo of a deleted child came back")
	}
}

// The consents of a child and the photos to take down are the office's (PROFILES §3).
func TestConsents_who(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	s.graf(mael)
	s.authority()
	list := func(email, student string) (*commv1.ListConsentsResponse, error) {
		return s.consents.ListConsents(s.as(email), &commv1.ListConsentsRequest{StudentId: student})
	}
	got, err := list(andrea, mael)
	if err != nil || got.Child.Name != "Mael Wyss" || len(got.Child.Guardians) != 2 {
		t.Errorf("the office: %v %v", got, err)
	}
	for _, id := range []string{"x", "", key()} {
		_, err = list(andrea, id)
		s.want("no child "+id, err, codes.InvalidArgument, "student_id")
	}
	for _, who := range []string{sandra, lukas, nora} {
		_, err = list(who, mael)
		s.want(who+" lists the consents", err, codes.PermissionDenied, "student")
	}
	for _, who := range []string{sandra, lukas, nora} {
		_, err = s.consents.ListTakedowns(s.as(who), &commv1.ListTakedownsRequest{})
		s.want(who+" lists the public photos", err, codes.PermissionDenied, "takedowns")
		_, err = s.consents.SettleTakedown(s.as(who), &commv1.SettleTakedownRequest{IdempotencyKey: key(), TakedownId: key()})
		s.want(who+" ticks one off", err, codes.PermissionDenied, "takedowns")
	}
}

// A guardian who loses the right to consent decides nothing any more, at once and also on the author's list.
func TestConsentForm_followsTheRight(t *testing.T) {
	s := newSite(t)
	s.authority()
	mael := s.student("Mael", "Wyss")
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	s.mustAnswer(sandra, a.Id, mael, true)
	flags := func(consent bool) {
		t.Helper()
		if _, err := s.people.SetGuardianFlags(s.as(karin), &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(), StudentId: mael, GuardianId: s.guardian(sandra), RowVersion: s.linkVersion(mael, sandra),
			Flags: &corev1.GuardianFlags{Custody: true, AcademicView: true, ConsentAuthority: consent}}); err != nil {
			t.Fatal(err)
		}
	}
	state := func() commv1.RegistrationState {
		t.Helper()
		rows, err := s.announcements.ListRegistrations(s.as(karin), &commv1.ListRegistrationsRequest{AnnouncementId: a.Id})
		if err != nil {
			t.Fatal(err)
		}
		return rows.Rows[slices.IndexFunc(rows.Rows, func(r *commv1.RegistrationRow) bool { return r.StudentId == mael })].State
	}
	flags(false)
	if got := state(); got != open {
		t.Errorf("without the right: %v", got)
	}
	flags(true)
	if got := state(); got != registered {
		t.Errorf("the right is back: %v", got)
	}
}

// What a no changes, in true words, and the list of the office for what is outside Schulkern (UJ-04.S55).
func TestConsents_revoked(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo := s.student("Leo", "Keller")
	s.allows(mirjam, leo, inSchool, true)
	s.allows(mirjam, leo, inPublic, true)
	s.allows(mirjam, leo, inSchool, false)
	s.last(mirjam, "Die Antwort für Leo Keller zu «Fotos und Videos: Schulintern» gilt jetzt: nicht erlaubt.")
	takedowns := func() []*commv1.PhotoTakedown {
		t.Helper()
		out, err := s.consents.ListTakedowns(s.as(andrea), &commv1.ListTakedownsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out.Takedowns
	}
	if n := len(takedowns()); n != 0 {
		t.Fatalf("%d before a no for the public", n)
	}
	s.allows(mirjam, leo, inPublic, false)
	s.last(mirjam, "Die Antwort für Leo Keller zu «Fotos und Videos: Öffentlich» gilt jetzt: nicht erlaubt.")
	for _, who := range []string{andrea, karin} {
		s.last(who, "Leo Keller: «Öffentlich» widerrufen. Bitte prüfe Website, Flyer und Zeitung.")
	}
	list := takedowns()
	if len(list) != 1 || list[0].StudentName != "Leo Keller" || list[0].ClassName != "3./4. Klasse" || list[0].DoneAt != nil {
		t.Fatalf("the list: %v", list)
	}
	settle := func(id string) error {
		_, err := s.consents.SettleTakedown(s.as(andrea), &commv1.SettleTakedownRequest{IdempotencyKey: key(), TakedownId: id})
		return err
	}
	if err := settle(list[0].TakedownId); err != nil {
		t.Fatal(err)
	}
	if list = takedowns(); list[0].DoneAt == nil || list[0].DoneByName != "Andrea Brunner" {
		t.Errorf("who did it: %v", list)
	}
	s.want("a colleague was faster", settle(list[0].TakedownId), codes.FailedPrecondition, "done")
	s.want("no ID", settle("x"), codes.InvalidArgument, "takedown_id")
	if n := get[int](s, `SELECT count(*)::int FROM admin_audit_log WHERE action = 'PHOTOS_TAKEN_DOWN' AND subject_id = $1::uuid`, leo); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	// A no without a yes since asks nobody to look again.
	s.allows(mirjam, leo, inPublic, true)
	s.allows(mirjam, leo, inPublic, false)
	if err := settle(takedowns()[0].TakedownId); err != nil {
		t.Fatal(err)
	}
	s.exec(`DELETE FROM permission_answers`)
	s.allows(mirjam, leo, inPublic, false)
	if list = takedowns(); len(list) != 2 || list[0].DoneAt == nil {
		t.Fatalf("nothing was public since: %v", list)
	}
	// Given and revoked again: a new entry; given again before anybody looked: none.
	s.allows(mirjam, leo, inPublic, true)
	s.allows(mirjam, leo, inPublic, false)
	if list = takedowns(); len(list) != 3 || list[0].DoneAt != nil {
		t.Errorf("again: %v", list)
	}
	s.allows(mirjam, leo, inPublic, true)
	if list = takedowns(); len(list) != 2 {
		t.Errorf("it holds again: %v", list)
	}
}

// UJ-17.E192: after a child has left, the photo consent can still be revoked; it holds at once, and the office looks outside Schulkern. A no that waited when she left
// does the same in the night.
func TestConsents_revokedAfterLeaving(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	for _, reach := range []string{inSchool, inPublic} {
		s.allows(mirjam, leo, reach, true)
		s.allows(sandra, mael, reach, true)
	}
	if _, err := s.permissions.AnswerPermission(s.as(sandra), s.photoAnswer(mael, inPublic, false)); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = ANY($1::uuid[])`, []string{leo, mael}, s.clock.Now().Format(time.DateOnly))
	today := s.clock.Now().Format(time.DateOnly)
	outside := func() string {
		return get[string](s, `SELECT coalesce(string_agg(first_name, ',' ORDER BY first_name), '') FROM photo_takedowns JOIN students USING (student_id) WHERE asked_at IS NOT NULL`)
	}
	holds := func(id, reach string) bool {
		return get[bool](s, `SELECT photo_consent($1::uuid, $2, $3::date)`, id, reach, today)
	}
	for _, reach := range []string{inSchool, inPublic} {
		if _, err := s.permissions.AnswerPermission(s.as(mirjam), s.photoAnswer(leo, reach, false)); err != nil {
			t.Fatal(err)
		}
	}
	if holds(leo, inSchool) || holds(leo, inPublic) {
		t.Error("her no does not hold")
	}
	s.eq("the office looks", outside(), "Leo")
	if !holds(mael, inPublic) {
		t.Error("what waits holds before the night")
	}
	if err := s.permissions.Maintain(context.Background(), s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if holds(mael, inPublic) || !holds(mael, inSchool) {
		t.Error("the no that waited does not hold alone")
	}
	s.eq("and for him", outside(), "Leo,Mael")
	s.last(andrea, "Mael Wyss: «Öffentlich» widerrufen. Bitte prüfe Website, Flyer und Zeitung.")
}

// The consent for the public ends without a no as well: with another text of the audience and with the right of whoever gave it. The office
// looks each time, once per child, also when the no follows later.
func TestConsents_publicEndsWithoutANo(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.allows(mirjam, leo, inPublic, true)
	s.allows(sandra, mael, inPublic, true)
	entries := func() string {
		t.Helper()
		out, err := s.consents.ListTakedowns(s.as(andrea), &commv1.ListTakedownsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, x := range out.Takedowns {
			names = append(names, x.StudentName)
		}
		slices.Sort(names)
		return strings.Join(names, ", ")
	}
	if _, err := s.people.SetGuardianFlags(s.as(karin), &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(), StudentId: mael, GuardianId: s.guardian(sandra), RowVersion: s.linkVersion(mael, sandra),
		Flags: &corev1.GuardianFlags{Custody: true, AcademicView: true}}); err != nil {
		t.Fatal(err)
	}
	s.eq("the right is gone", entries(), "Mael Wyss")
	settings, err := s.permissions.GetPermissionSettings(s.as(karin), &corev1.GetPermissionSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	question := settings.Topics[slices.IndexFunc(settings.Topics, func(x *corev1.PermissionTopic) bool { return x.Id == s.question(inPublic) })]
	question.Description = "Website und Instagram"
	if _, err := s.permissions.SavePermissionTopic(s.as(karin), &corev1.SavePermissionTopicRequest{IdempotencyKey: key(), Topic: question, AskAgain: true}); err != nil {
		t.Fatal(err)
	}
	s.eq("another text", entries(), "Leo Keller, Mael Wyss")
	s.allows(mirjam, leo, inPublic, false)
	s.eq("and a no after it", entries(), "Leo Keller, Mael Wyss")
	if n := len(slices.DeleteFunc(s.told(andrea), func(text string) bool { return !strings.Contains(text, "«Öffentlich»") })); n != 2 {
		t.Errorf("the office was told %d times", n)
	}
}

// UJ-04.S55: the office enters what a guardian signed on paper, for her alone, with a note, and everybody concerned is told.
func TestConsents_paper(t *testing.T) {
	s := newSite(t)
	s.authority()
	mael := s.student("Mael", "Wyss")
	s.graf(mael)
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	enter := func(email, guardian, note string, agrees bool) error {
		_, err := s.consents.AnswerConsent(s.as(email), &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael, Agrees: agrees, Version: 1, GuardianUserId: guardian, Note: note})
		return err
	}
	s.want("a guardian for the other", enter(sandra, s.user(reto), "Papier", true), codes.PermissionDenied, "guardian_user_id")
	s.want("a teacher", enter(lukas, s.user(reto), "Papier", true), codes.PermissionDenied, "guardian_user_id")
	s.want("the office for itself", enter(andrea, "", "", true), codes.PermissionDenied, "student")
	s.want("without a note", enter(andrea, s.user(reto), " ", true), codes.InvalidArgument, "note")
	s.want("for the information-only one", enter(andrea, s.user(daniel), "Papier", true), codes.InvalidArgument, "guardian_user_id")
	s.want("for nobody", enter(andrea, "x", "Papier", true), codes.InvalidArgument, "guardian_user_id")
	if err := enter(andrea, s.user(reto), "Ordner 3, 18.09.2026", true); err != nil {
		t.Fatal(err)
	}
	s.eq("the office reads its note", s.given(mael), "Theaterbesuch in Thun REGISTERED Reto Wyss yes by Andrea Brunner «Ordner 3, 18.09.2026»")
	theirs, err := s.read(sandra, a.Id)
	if err != nil || theirs.Children[0].Decisions[0].EnteredBy != "Andrea Brunner" || theirs.Children[0].Decisions[0].Note != "" {
		t.Errorf("the families read who entered it, not the note: %v %v", theirs, err)
	}
	s.last(sandra, "Reto Wyss hat für Mael eingewilligt: «Theaterbesuch in Thun».")
	if text := get[string](s, `SELECT actor_user_id::text || ' ' || after_value || ' ' || reason FROM admin_audit_log WHERE action = 'CONSENT_CHANGED'`); text != s.user(andrea)+" given Ordner 3, 18.09.2026" {
		t.Errorf("the audit trail: %s", text)
	}
	if n := get[int](s, `SELECT count(*)::int FROM processed_commands WHERE position(convert_to('Ordner', 'UTF8') in response) > 0`); n != 0 {
		t.Error("the note is kept for a retry")
	}
	// Never for a child of her own, whoever signed it.
	link := get[string](s, `WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($2::uuid, $3, $3) RETURNING guardian_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, false, false, true, false, '[2026-08-01,)' FROM g RETURNING guardian_id::text`, mael, s.user(andrea), s.clock.Now())
	for _, up := range []func(string) string{strings.ToLower, strings.ToUpper} {
		_, err := s.consents.AnswerConsent(s.as(andrea), &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: up(a.Id), StudentId: up(mael), Agrees: true, Version: 1, GuardianUserId: up(s.user(sandra)), Note: "Telefon"})
		s.want("a form of her own child", err, codes.PermissionDenied, "student")
	}
	s.exec(`DELETE FROM student_guardians WHERE guardian_id = $1::uuid`, link)
	if err := enter(andrea, s.user(sandra), "Telefon", false); err != nil {
		t.Fatal(err)
	}
	s.eq("one no is enough", s.given(mael), "Theaterbesuch in Thun NOT_COMING Reto Wyss yes by Andrea Brunner «Ordner 3, 18.09.2026» Sandra Wyss no by Andrea Brunner «Telefon»")
}

// theatre is the consent form of UJ-04.E3.
func (s *site) theatre() *commv1.AnnouncementContent { return s.theatreFor("Basisstufe") }

func (s *site) theatreFor(class string) *commv1.AnnouncementContent {
	c := letter("Theaterbesuch in Thun", s.klasse(class))
	c.Kind = commv1.AnnouncementKind_ANNOUNCEMENT_KIND_CONSENT
	c.Consent = &commv1.ConsentDetails{Question: "Mein Kind darf direkt am Bahnhof Thun abgeholt werden.", AnswerUntil: day(2026, 9, 30)}
	return c
}

// answer answers a form in the version that holds now.
func (s *site) answer(email, id, student string, agrees bool) (*commv1.ChildRegistration, error) {
	version := get[int32](s, `SELECT coalesce((SELECT consent_version FROM announcements WHERE announcement_id = $1::uuid), 1)`, id)
	out, err := s.consents.AnswerConsent(s.as(email), &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: id, StudentId: student, Agrees: agrees, Version: version})
	return out.GetChild(), err
}

func (s *site) mustAnswer(email, id, student string, agrees bool) {
	s.t.Helper()
	if _, err := s.answer(email, id, student, agrees); err != nil {
		s.t.Fatal(err)
	}
}

// UJ-04.E3: a consent form is answered by the guardians with consent authority; the others read it.
func TestConsentForm(t *testing.T) {
	s := newSite(t)
	ben := s.student("Ben", "Aeschlimann")
	s.graf(ben)
	s.authority()
	a := s.publish(hofer, s.theatre())
	s.run()
	s.wantTold(marco, "Einwilligung nötig: «Theaterbesuch in Thun», Antwort bis 30.09.2026.")
	todo := func(email string) int {
		t.Helper()
		out, err := s.announcements.ListAnnouncements(s.as(email), &commv1.ListAnnouncementsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return len(out.ToDo)
	}
	if got, err := s.read(daniel, a.Id); err != nil || got.Children[0].MayAnswer || got.Content.Consent.Question == "" || todo(daniel) != 0 {
		t.Errorf("the information-only father: %v %v", got, err)
	}
	_, err := s.answer(daniel, a.Id, ben, true)
	s.want("he answers", err, codes.PermissionDenied, "student")
	_, err = s.answer(mirjam, a.Id, ben, true)
	s.want("who never got it", err, codes.NotFound, "announcement")
	_, err = s.answer(marco, a.Id, s.student("Leo", "Keller"), true)
	s.want("a child of somebody else", err, codes.PermissionDenied, "student")
	if todo(marco) != 1 {
		t.Error("it is on his list")
	}
	child, err := s.answer(marco, a.Id, ben, true)
	if err != nil || child.State != registered || !child.MayAnswer || len(child.Decisions) != 1 || !child.Decisions[0].Own || todo(marco) != 0 {
		t.Fatalf("he agrees: %v %v", child, err)
	}
	if child, err = s.answer(marco, a.Id, ben, false); err != nil || child.State != notComing {
		t.Fatalf("he revokes: %v %v", child, err)
	}
	if child, err = s.answer(marco, a.Id, ben, false); err != nil || child.State != notComing {
		t.Fatalf("the same again: %v %v", child, err)
	}
	if text := get[string](s, `SELECT string_agg(field || ':' || coalesce(before_value, '') || '>' || after_value, ', ' ORDER BY entry_id) FROM admin_audit_log WHERE action = 'CONSENT_CHANGED'`); text !=
		"Theaterbesuch in Thun:>given, Theaterbesuch in Thun:given>refused" {
		t.Errorf("the audit trail: %s", text)
	}
	// Whatever he reads of it: what holds, and nothing of who decided it or when.
	theirs, err := s.read(daniel, a.Id)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := s.announcements.ListAnnouncements(s.as(daniel), &commv1.ListAnnouncementsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for what, x := range map[string]proto.Message{"the item": theirs, "the list": listed} {
		if text := prototext.Format(x); !strings.Contains(text, "NOT_COMING") || strings.Contains(text, "Marco") {
			t.Errorf("%s: %s", what, text)
		}
	}
	if theirs.Children[0].At != nil || listed.Received[0].Children[0].At != nil {
		t.Error("he reads when it was answered")
	}
	rows, err := s.announcements.ListRegistrations(s.as(hofer), &commv1.ListRegistrationsRequest{AnnouncementId: a.Id})
	if err != nil || rows.Registered != 0 || !slices.ContainsFunc(rows.Rows, func(r *commv1.RegistrationRow) bool { return r.StudentId == ben && r.State == notComing }) {
		t.Errorf("the author's list: %v %v", rows, err)
	}
	s.wantTold(hofer)

	c := s.theatre()
	c.Consent.AnswerUntil = day(2026, 9, 1)
	_, err = s.save(s.as(hofer), a.Id, a.Version, c, false, "")
	s.want("a past deadline", err, codes.InvalidArgument, "answer_until")
	_, err = s.save(s.as(hofer), "", 0, c, true, "")
	s.want("a new one with a past deadline", err, codes.InvalidArgument, "answer_until")
	c.Consent = &commv1.ConsentDetails{Question: "Ja?"}
	_, err = s.save(s.as(hofer), "", 0, c, true, "")
	s.want("no deadline", err, codes.InvalidArgument, "answer_until")
	c.Consent = &commv1.ConsentDetails{AnswerUntil: day(2026, 10, 2)}
	_, err = s.save(s.as(hofer), "", 0, c, true, "")
	s.want("no question", err, codes.InvalidArgument, "question")
	c.Consent = nil
	_, err = s.save(s.as(hofer), "", 0, c, true, "")
	s.want("no consent", err, codes.InvalidArgument, "kind")
	b := s.publish(hofer, letter("Brief", s.klasse("Basisstufe")))
	_, err = s.answer(marco, b.Id, ben, true)
	s.want("a letter", err, codes.FailedPrecondition, "no_consent")
}

// UJ-04.E55: what a family agreed to stays what it was. A change of the title, the text, the question or the files after the first answer is
// another version, after the author read how many answers it ends; another last day is not.
func TestConsentForm_changed(t *testing.T) {
	s := newSite(t)
	s.authority()
	mael := s.student("Mael", "Wyss")
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	s.mustAnswer(sandra, a.Id, mael, true)
	s.mustAnswer(reto, a.Id, mael, true)
	s.run()
	save := func(c *commv1.AnnouncementContent, again bool) (*commv1.SaveAnnouncementResponse, error) {
		return s.announcements.SaveAnnouncement(s.as(karin), &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: a.Id, Version: a.Version, Content: c, Publish: true, AskAgain: again})
	}
	c := s.theatreFor("3./4. Klasse")
	c.Consent.AnswerUntil = day(2026, 10, 2)
	out, err := save(c, false)
	if err != nil || out.Answered != 0 || out.Announcement.Changes[0].Fields[0].Field != "answer_until" || out.Announcement.Content.Consent.Version != 1 {
		t.Fatalf("another last day: %v %v", out, err)
	}
	a = out.Announcement
	s.eq("the answers stay", s.given(mael), "Theaterbesuch in Thun REGISTERED Reto Wyss yes Sandra Wyss yes")
	told, first := len(s.told(sandra)), len(s.told(mirjam))

	pdf := s.uploaded(karin, "Programm.pdf", "%PDF-1.4 Programm")
	for i, change := range []func(){
		func() { c.Title = "Theaterbesuch in Bern" },
		func() { c.Text = "Wir kommen erst um 22 Uhr zurück." },
		func() { c.Consent.Question = "Mein Kind darf allein nach Hause." },
		func() { c.AttachmentIds = []string{pdf} },
	} {
		change()
		if out, err = save(c, false); err != nil || out.Announcement != nil || out.Answered != 1 {
			t.Fatalf("change %d before she knows it: %v %v", i, out, err)
		}
	}
	if n := get[int](s, `SELECT count(*)::int FROM announcements WHERE title = 'Theaterbesuch in Thun' AND consent_version = 1`); n != 1 {
		t.Fatal("something was stored")
	}
	stale := &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael, Agrees: true, Version: 1}
	if out, err = save(c, true); err != nil || out.Announcement.Content.Consent.Version != 2 {
		t.Fatalf("%v %v", out, err)
	}
	a = out.Announcement
	s.run()
	s.eq("the old answers", s.given(mael), "Theaterbesuch in Bern OPEN Reto Wyss yes old Sandra Wyss yes old")
	s.last(sandra, "«Theaterbesuch in Bern» wurde geändert. Bitte antworte nochmals bis 02.10.2026: Die bisherige Antwort galt für die alte Fassung.")
	if len(s.told(sandra)) != told+1 {
		t.Error("one notice for one change")
	}
	if len(s.told(mirjam)) != first {
		t.Errorf("Mirjam has not answered yet and is asked again: %v", s.told(mirjam))
	}
	rows, err := s.announcements.ListRegistrations(s.as(karin), &commv1.ListRegistrationsRequest{AnnouncementId: a.Id})
	if err != nil || rows.Registered != 0 {
		t.Errorf("the author still counts on the old answers: %v %v", rows, err)
	}
	_, err = s.consents.AnswerConsent(s.as(sandra), stale)
	s.want("an answer to the old version", err, codes.Aborted, "stale")
	s.mustAnswer(sandra, a.Id, mael, true)
	s.eq("she answers the new one", s.given(mael), "Theaterbesuch in Bern REGISTERED Reto Wyss yes old Sandra Wyss yes")
}

// The no of one guardian is enough for a form too, a student never reads what her parents decided, and the author is told when a consent she
// counted on ends after the last day.
func TestConsentForm_oneNo(t *testing.T) {
	s := newSite(t)
	s.authority()
	mael, norah := s.student("Mael", "Wyss"), s.norah()
	b := s.publish(karin, s.theatreFor(get[string](s, `SELECT c.name FROM classes c JOIN student_enrollments e USING (class_id) WHERE e.student_id = $1::uuid`, norah)))
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	s.mustAnswer(sandra, a.Id, mael, true)
	s.last(reto, "Sandra Wyss hat für Mael eingewilligt: «Theaterbesuch in Thun».")
	s.wantTold(karin)
	s.clock.Set(time.Date(2026, 10, 1, 9, 0, 0, 0, clock.Zurich))
	s.mustAnswer(reto, a.Id, mael, false)
	s.eq("one no", s.given(mael), "Theaterbesuch in Thun NOT_COMING Reto Wyss no Sandra Wyss yes")
	s.last(sandra, "Reto Wyss hat für Mael nicht eingewilligt: «Theaterbesuch in Thun». Das gilt, bis Reto Wyss es ändert.")
	s.last(karin, "Mael Wyss: Die Einwilligung zu «Theaterbesuch in Thun» gilt nach der Frist nicht mehr.")

	s.mustAnswer(mirjam, b.Id, norah, false)
	got, err := s.read(nora, b.Id)
	if err != nil || len(got.Children) != 0 {
		t.Errorf("she reads what her mother decided: %v %v", got, err)
	}
	list, err := s.announcements.ListAnnouncements(s.as(nora), &commv1.ListAnnouncementsRequest{})
	if err != nil || len(list.ToDo) != 0 || len(list.Received[0].Children) != 0 {
		t.Errorf("her list: %v %v", list, err)
	}
}

// A form reaches a child who joins until its last day; whoever read it and did not answer is reminded; only those who can answer are asked;
// and the author can take it back.
func TestConsentForm_joinRemindWithdraw(t *testing.T) {
	s := newSite(t)
	s.authority()
	mael, ben := s.student("Mael", "Wyss"), s.student("Ben", "Aeschlimann")
	// Sandra has custody and may not consent; Reto may.
	s.exec(`UPDATE student_guardians SET consent_authority = false WHERE guardian_id = $1::uuid`, s.guardian(sandra))
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	s.run()
	s.last(reto, "Einwilligung nötig: «Theaterbesuch in Thun», Antwort bis 30.09.2026.")
	if told := s.told(sandra); len(told) != 1 || strings.Contains(told[0], "nötig") {
		t.Errorf("Sandra cannot answer and reads %v", told)
	}
	s.mustAnswer(mirjam, a.Id, s.student("Leo", "Keller"), true)
	if _, err := s.announcements.MarkAnnouncementRead(s.as(reto), &commv1.MarkAnnouncementReadRequest{AnnouncementId: a.Id}); err != nil {
		t.Fatal(err)
	}
	receipts := func() *commv1.ReadReceipts {
		t.Helper()
		out, err := s.announcements.GetReadReceipts(s.as(karin), &commv1.GetReadReceiptsRequest{AnnouncementId: a.Id})
		if err != nil {
			t.Fatal(err)
		}
		return out.Receipts
	}
	before := receipts().Unanswered
	out, err := s.announcements.RemindUnread(s.as(karin), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: a.Id})
	if err != nil || out.Reminded != before || before == 0 {
		t.Fatalf("%d without an answer, %v %v", before, out, err)
	}
	s.run()
	if n := len(s.told(reto)); n != 2 {
		t.Errorf("Reto read it, did not answer and was told %d times", n)
	}
	s.last(reto, "Erinnerung: Deine Antwort zu «Theaterbesuch in Thun» fehlt noch. Bitte antworte bis 30.09.2026.")
	if told := fmt.Sprint(s.told(mirjam)); strings.Contains(told, "Erinnerung") {
		t.Errorf("Mirjam answered and is reminded: %s", told)
	}
	if n := len(s.told(sandra)); n != 1 {
		t.Errorf("Sandra cannot answer and is told %d times", n)
	}

	// Ben joins the class: his father is asked; after the last day nobody is.
	s.exec(`UPDATE student_enrollments SET class_id = $1::uuid WHERE student_id = $2::uuid`, s.class("3./4. Klasse"), ben)
	s.morning(9, 22)
	s.last(marco, "Einwilligung nötig: «Theaterbesuch in Thun», Antwort bis 30.09.2026.")
	if n := receipts().Unanswered; n != before+1 {
		t.Errorf("%d without an answer", n)
	}
	s.mustAnswer(marco, a.Id, ben, true)

	// She takes it back: everybody it reached is told, and it takes no answer any more.
	got, err := s.announcements.GetAnnouncement(s.as(karin), &commv1.GetAnnouncementRequest{AnnouncementId: a.Id})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.announcements.CancelAnnouncement(s.as(karin), &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: a.Id, Version: got.Announcement.Version, Message: "Der Ausflug fällt aus."}); err != nil {
		t.Fatal(err)
	}
	s.run()
	for _, who := range []string{reto, sandra, marco, mirjam} {
		s.last(who, "«Theaterbesuch in Thun» ist zurückgezogen. Es braucht keine Antwort mehr. [Der Ausflug fällt aus.]")
	}
	_, err = s.answer(reto, a.Id, mael, true)
	s.want("too late", err, codes.FailedPrecondition, "no_consent")
	if c, _ := s.consents.ListConsents(s.as(andrea), &commv1.ListConsentsRequest{StudentId: ben}); !c.Child.Forms[0].Cancelled {
		t.Error("the page of the consents does not say so")
	}
}

// The right of whoever consented ends after the last day: the author, who planned with it, is told.
func TestConsentForm_lateWithTheRight(t *testing.T) {
	s := newSite(t)
	s.authority()
	mael := s.student("Mael", "Wyss")
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	s.mustAnswer(sandra, a.Id, mael, true)
	flags := func(consent bool) {
		t.Helper()
		if _, err := s.people.SetGuardianFlags(s.as(karin), &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(), StudentId: mael, GuardianId: s.guardian(sandra), RowVersion: s.linkVersion(mael, sandra),
			Flags: &corev1.GuardianFlags{Custody: true, AcademicView: true, ConsentAuthority: consent}}); err != nil {
			t.Fatal(err)
		}
	}
	flags(false)
	s.wantTold(karin)
	flags(true)
	s.clock.Set(time.Date(2026, 10, 1, 9, 0, 0, 0, clock.Zurich))
	flags(false)
	s.wantTold(karin, "Mael Wyss: Die Einwilligung zu «Theaterbesuch in Thun» gilt nach der Frist nicht mehr.")
}

// Answers for two children of one form at the same moment: what the one comes to never overwrites the other with what it was before.
func TestConsentForm_twoChildrenAtOnce(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	s.mustAnswer(mirjam, a.Id, leo, false)
	s.mustAnswer(sandra, a.Id, mael, true)
	leos, maels := s.as(mirjam), s.as(sandra)
	for round := range 40 {
		yes := round%2 == 0
		done := make(chan error, 2)
		go func() {
			_, err := s.consents.AnswerConsent(leos, &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: leo, Agrees: yes, Version: 1})
			done <- err
		}()
		go func() {
			_, err := s.consents.AnswerConsent(maels, &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael, Agrees: !yes, Version: 1})
			done <- err
		}()
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if wrong := get[int](s, `SELECT count(*)::int FROM announcement_responses r JOIN consent_answers c USING (announcement_id, student_id) WHERE r.coming <> c.agrees`); wrong != 0 {
			t.Fatalf("round %d: %d children stand with an answer they did not get", round, wrong)
		}
	}
}

// Reto says no, is unlinked and linked again: his no goes and comes back with his link, and with it what follows for the office and the author.
func TestConsents_linkedAgain(t *testing.T) {
	s := newSite(t)
	s.authority()
	mael := s.student("Mael", "Wyss")
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	s.mustAnswer(sandra, a.Id, mael, true)
	s.mustAnswer(reto, a.Id, mael, false)
	s.allows(reto, mael, inPublic, false)
	s.allows(sandra, mael, inPublic, true)
	s.clock.Set(time.Date(2026, 10, 1, 9, 0, 0, 0, clock.Zurich))
	if _, err := s.people.UnlinkGuardian(s.as(karin), &corev1.UnlinkGuardianRequest{IdempotencyKey: key(), StudentId: mael, GuardianId: s.guardian(reto)}); err != nil {
		t.Fatal(err)
	}
	s.eq("without him", s.given(mael), "Theaterbesuch in Thun REGISTERED Sandra Wyss yes")
	if _, err := s.people.LinkGuardian(s.as(karin), &corev1.LinkGuardianRequest{IdempotencyKey: key(), StudentId: mael, FirstName: "Reto", LastName: "Wyss", Email: reto,
		Flags: &corev1.GuardianFlags{Custody: true, AcademicView: true, ConsentAuthority: true}}); err != nil {
		t.Fatal(err)
	}
	s.eq("linked again", s.given(mael), "Theaterbesuch in Thun NOT_COMING Reto Wyss no Sandra Wyss yes")
	if get[bool](s, `SELECT photo_consent($1::uuid, 'PUBLIC', $2::date)`, mael, s.clock.Now().Format(time.DateOnly)) {
		t.Error("his no about the photos does not count again")
	}
	if coming := get[bool](s, `SELECT coming FROM announcement_responses WHERE student_id = $1::uuid`, mael); coming {
		t.Error("the author's list still says yes")
	}
	public := "Mael Wyss: «Öffentlich» widerrufen. Bitte prüfe Website, Flyer und Zeitung."
	s.wantTold(karin, "Für Mael Wyss gilt bei «Fotos und Videos: Öffentlich» jetzt: nicht erlaubt. Bitte nehmt schon veröffentlichte Fotos und Videos mit dem Kind weg.",
		"Mael Wyss: Die Einwilligung zu «Theaterbesuch in Thun» gilt nach der Frist nicht mehr.", public)
	waits := "Für Mael Wyss wartet eine Antwort zu «Fotos und Videos: Öffentlich». Sie gilt, sobald du sie übernimmst."
	s.wantTold(andrea, waits, waits, public)
}

// The right to consent ends at the moment a guardian decides: the decision is refused, or it is seen and ended with the right; never does a list or
// the task of the office keep a yes of somebody who may not give it.
func TestConsents_theRightEndsMeanwhile(t *testing.T) {
	s := newSite(t)
	s.authority()
	mael := s.student("Mael", "Wyss")
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	admin, mother, link := s.as(karin), s.as(sandra), s.guardian(sandra)
	flags := func(consent bool) error {
		_, err := s.people.SetGuardianFlags(admin, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(), StudentId: mael, GuardianId: link, RowVersion: s.linkVersion(mael, sandra),
			Flags: &corev1.GuardianFlags{Custody: true, AcademicView: true, ConsentAuthority: consent}})
		return err
	}
	for round := range 30 {
		if err := flags(true); err != nil {
			t.Fatal(err)
		}
		s.exec(`DELETE FROM consent_answers`)
		s.exec(`DELETE FROM announcement_responses`)
		s.exec(`DELETE FROM permission_answers`)
		s.exec(`DELETE FROM permission_requests`)
		s.exec(`DELETE FROM photo_takedowns`)
		photo := s.photoAnswer(mael, inPublic, true)
		done := make(chan error, 3)
		go func() { done <- flags(false) }()
		go func() { _, err := s.permissions.AnswerPermission(mother, photo); done <- allowed(err) }()
		go func() {
			_, err := s.consents.AnswerConsent(mother, &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael, Agrees: true, Version: 1})
			done <- allowed(err)
		}()
		for range 3 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if n := get[int](s, `SELECT (SELECT count(*) FROM announcement_responses) + (SELECT count(*) FROM photo_takedowns WHERE asked_at IS NULL)`); n != 0 {
			t.Fatalf("round %d: %d places keep a yes without the right", round, n)
		}
	}
}

// allowed lets the refusal of a guardian without the right pass, also of one who lost it while her answer waited.
func allowed(err error) error {
	if c := status.Code(err); c == codes.PermissionDenied || c == codes.InvalidArgument && status.Convert(err).Message() == "user_id" {
		return nil
	}
	return err
}

// Two guardians decide at the same moment, one yes and one no: whatever the order, no holds.
func TestConsents_twoAtOnce(t *testing.T) {
	s := newSite(t)
	s.authority()
	mael := s.student("Mael", "Wyss")
	a := s.publish(karin, s.theatreFor("3./4. Klasse"))
	done := make(chan error, 4)
	for who, yes := range map[string]bool{sandra: true, reto: false} {
		ctx, photo := s.as(who), s.photoAnswer(mael, inSchool, yes)
		go func() { _, err := s.permissions.AnswerPermission(ctx, photo); done <- err }()
		go func() {
			_, err := s.consents.AnswerConsent(ctx, &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael, Agrees: yes, Version: 1})
			done <- err
		}()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	s.takeOver()
	if get[bool](s, `SELECT photo_consent($1::uuid, 'SCHOOL', $2::date)`, mael, s.clock.Now().Format(time.DateOnly)) {
		t.Error("the photos are allowed against his no")
	}
	s.eq("no holds", s.given(mael), "Theaterbesuch in Thun NOT_COMING Reto Wyss no Sandra Wyss yes")
	if coming := get[bool](s, `SELECT coming FROM announcement_responses WHERE student_id = $1::uuid`, mael); coming {
		t.Error("the author's list says yes")
	}
}
