package comm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

const (
	scopeOffice   = events.ScopeOffice
	scopeFinance  = events.ScopeFinance
	scopeTeachers = events.ScopeTeachers
)

// The limits of what an author writes.
const (
	maxTitle     = 120
	maxText      = 5000
	maxPlace     = 120
	maxQuestions = 5
	maxQuestion  = 200
	maxFiles     = 10
	maxConsent   = 300
)

// input is what an author wrote, checked and cleaned.
type input struct {
	kind, title, body string
	audience          audience
	day, until        *time.Time
	from, to, place   string
	registration      bool
	questions         []string
	files             []string
	photos            []photo
	question          string
	answerUntil       *time.Time
}

// parseContent checks what an author wrote; a published announcement keeps its audience, so a change does not read it.
func parseContent(c *commv1.AnnouncementContent, withAudience bool) (in input, err error) {
	in = input{kind: kindNames[c.GetKind()], title: line(c.GetTitle()), body: paragraphs(c.GetText()), questions: []string{}}
	switch {
	case in.kind == "" || in.kind == request || (in.kind == event) != (c.GetEvent() != nil) || (in.kind == consent) != (c.GetConsent() != nil):
		return in, invalid("kind")
	case in.title == "" || tooLong(in.title, maxTitle):
		return in, invalid("title")
	case tooLong(in.body, maxText):
		return in, invalid("text")
	}
	if withAudience {
		if in.audience, err = parseAudience(c.GetAudience()); err != nil {
			return in, err
		}
	}
	for _, id := range c.GetAttachmentIds() {
		if !isUUID(id) || slices.Contains(in.files, id) || len(in.files) == maxFiles {
			return in, invalid("attachments")
		}
		in.files = append(in.files, id)
	}
	if in.photos, err = parsePhotos(c.GetPhotos(), in.files); err != nil {
		return in, err
	}
	switch in.kind {
	case event:
		err = in.parseEvent(c.GetEvent())
	case consent:
		in.question = line(c.GetConsent().GetQuestion())
		day, ok := parseDay(c.GetConsent().GetAnswerUntil())
		in.answerUntil = &day
		switch {
		case in.question == "" || tooLong(in.question, maxConsent):
			err = invalid("question")
		case !ok:
			err = invalid("answer_until")
		}
	}
	return in, err
}

func (in *input) parseEvent(e *commv1.EventDetails) error {
	day, ok := parseDay(e.GetDay())
	if !ok {
		return invalid("day")
	}
	in.day, in.from, in.to, in.place, in.registration = &day, e.GetStartsAt(), e.GetEndsAt(), line(e.GetPlace()), e.GetRegistration()
	if !isClock(in.from) || !isClock(in.to) || in.from >= in.to {
		return invalid("times")
	}
	if tooLong(in.place, maxPlace) {
		return invalid("place")
	}
	if !in.registration {
		return nil
	}
	until, ok := parseDay(e.GetRegisterUntil())
	if !ok || until.After(day) {
		return invalid("register_until")
	}
	in.until = &until
	for _, q := range e.GetQuestions() {
		if q = line(q); q == "" || tooLong(q, maxQuestion) || len(in.questions) == maxQuestions {
			return invalid("questions")
		}
		in.questions = append(in.questions, q)
	}
	return nil
}

func dayText(d *time.Time) string {
	if d == nil {
		return ""
	}
	return iso(*d)
}

// differences lists what a change of a published announcement alters.
func (in input) differences(a record, files []string, photos []photo) []*commv1.FieldChange {
	var out []*commv1.FieldChange
	add := func(field, before, after string, values bool) {
		if before == after {
			return
		}
		f := &commv1.FieldChange{Field: field}
		if values {
			f.Before, f.After = before, after
		}
		out = append(out, f)
	}
	yes := map[bool]string{true: "1", false: "0"}
	add("title", a.title, in.title, true)
	add("day", dayText(a.day), dayText(in.day), true)
	add("starts_at", a.from, in.from, true)
	add("ends_at", a.to, in.to, true)
	add("place", a.place, in.place, true)
	add("registration", yes[a.registration], yes[in.registration], false)
	add("register_until", dayText(a.until), dayText(in.until), a.registration && in.registration)
	add("text", a.body, in.body, false)
	if !slices.Equal(a.questions, in.questions) {
		out = append(out, &commv1.FieldChange{Field: "questions"})
	}
	if !slices.Equal(files, in.files) {
		out = append(out, &commv1.FieldChange{Field: "attachments"})
	}
	if photosText(photos) != photosText(in.photos) {
		out = append(out, &commv1.FieldChange{Field: "photos"})
	}
	add("answer_until", dayText(a.answerUntil), dayText(in.answerUntil), true)
	return out
}

// photosText is the photos with their children in one comparable text.
func photosText(list []photo) string {
	var out strings.Builder
	for _, x := range list {
		out.WriteString(x.id + ":" + strings.Join(x.students, ","))
		if x.nobody {
			out.WriteString("-")
		}
		out.WriteString(";")
	}
	return out.String()
}

// SaveAnnouncement creates, changes or publishes an announcement.
func (s AnnouncementService) SaveAnnouncement(ctx context.Context, req *commv1.SaveAnnouncementRequest) (*commv1.SaveAnnouncementResponse, error) {
	out := &commv1.SaveAnnouncementResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SaveAnnouncement", out, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		defer func() {
			var stop stopped
			if errors.As(err, &stop) {
				out.Announcement, out.Missing, out.Answered = nil, stop.missing, stop.answered
			}
		}()
		text, err := message(req.GetMessage())
		if err != nil {
			return err
		}
		id, version := req.GetAnnouncementId(), req.GetVersion()
		fresh := id == ""
		again := false // the page saved it before and does not know
		if !fresh && version == 0 {
			// A new one whose page gave it its ID. When the first answer was lost it exists already, and what she sends now is a change of
			// it, never a second letter.
			if fresh, version, err = unsaved(ctx, tx, p, id); err != nil {
				return err
			}
			again = !fresh
		}
		if fresh {
			if id, err = s.write(ctx, tx, p, now, req, record{id: id, state: draft, author: p.UserID}); err != nil {
				return err
			}
		} else {
			a, err := manage(ctx, tx, p, id, version)
			if err != nil {
				return err
			}
			switch a.state {
			case cancelled:
				return refused("cancelled")
			case draft:
				_, err = s.write(ctx, tx, p, now, req, a)
			default:
				if again && !a.reaches(req.GetContent().GetAudience()) {
					// It went out to the first audience, and that does not change any more: she reads so instead of believing the second.
					return errStale()
				}
				err = s.change(ctx, tx, p, now, req, a, text)
			}
			if err != nil {
				return err
			}
		}
		out.Announcement, err = s.show(ctx, tx, p, now, id)
		return err
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Announcement, err = s.show(ctx, tx, p, now, out.GetAnnouncement().GetId())
		return err
	})
}

// reaches reports whether the audience is the one of the announcement.
func (a record) reaches(x *commv1.Audience) bool {
	to, err := parseAudience(x)
	if err != nil {
		return false
	}
	ids, own := slices.Sorted(slices.Values(to.ids)), slices.Sorted(slices.Values(a.ids))
	return audienceNames[to.kind] == a.audience && (to.kind != toGroup || to.group == a.group) && slices.Equal(ids, own)
}

// unsaved tells whether an announcement its author's page named has not been saved yet; else version is the one to change, which is hers
// alone: once somebody else changed it, the save is stale as any other.
func unsaved(ctx context.Context, tx pgx.Tx, p session.Principal, id string) (fresh bool, version int64, err error) {
	if !isUUID(id) {
		return false, 0, invalid("announcement_id")
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('comm.new:' || $1))`, id); err != nil {
		return false, 0, err
	}
	err = tx.QueryRow(ctx, `
		SELECT CASE WHEN a.author_user_id = $2::uuid AND NOT EXISTS (SELECT 1 FROM announcement_changes c WHERE c.announcement_id = a.announcement_id AND c.changed_by IS DISTINCT FROM $2::uuid)
		            THEN row_version ELSE 0 END FROM announcements a WHERE announcement_id = $1::uuid`, id, p.UserID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, 0, nil
	}
	return false, version, err
}

// manage loads an announcement for a change by the caller and locks it: hers or, for the school admin, any, at the version she read.
func manage(ctx context.Context, tx pgx.Tx, p session.Principal, id string, version int64) (record, error) {
	a, err := load(ctx, tx, id, " FOR UPDATE OF a")
	return managedAt(a, err, p, version)
}

func manageAny(ctx context.Context, tx pgx.Tx, p session.Principal, id string, version int64) (record, error) {
	a, err := loadAny(ctx, tx, id, " FOR UPDATE OF a")
	return managedAt(a, err, p, version)
}

func managedAt(a record, err error, p session.Principal, version int64) (record, error) {
	if err != nil {
		return a, err
	}
	if !a.managedBy(p) {
		return a, denied("announcement")
	}
	if a.version != version {
		return a, errStale()
	}
	return a, nil
}

// show is an announcement after a change, as the caller reads it.
func (s *Service) show(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id string) (*commv1.Announcement, error) {
	r, err := s.readerOf(ctx, tx, p, now)
	if err != nil {
		return nil, err
	}
	a, err := loadAny(ctx, tx, id, "")
	if err != nil {
		return nil, err
	}
	return r.wire(ctx, tx, a)
}

// write stores a draft, new or changed, and publishes it when asked.
func (s *Service) write(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req *commv1.SaveAnnouncementRequest, old record) (string, error) {
	in, err := parseContent(req.GetContent(), true)
	if err != nil {
		return "", err
	}
	students, err := s.reach(ctx, tx, p, now, &in.audience, old.author)
	if err != nil {
		return "", err
	}
	today := dayOf(now)
	if req.GetPublish() {
		if in.day != nil && in.day.Before(today) {
			return "", invalid("day")
		}
		if in.until != nil && in.until.Before(today) {
			return "", invalid("register_until")
		}
		if in.answerUntil != nil && in.answerUntil.Before(today) {
			return "", invalid("answer_until")
		}
	}
	id := old.id
	if old.version == 0 {
		if id == "" {
			id = uuid.New().String()
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO announcements (announcement_id, kind, title, author_user_id, audience_kind, group_name, event_day, starts_at, ends_at, created_at, updated_at, row_version, consent_question, answer_until)
			VALUES ($10::uuid, $1, $2, $3::uuid, $4, NULLIF($5, ''), $6, NULLIF($7, '')::time, NULLIF($8, '')::time, $9, $9, 0, NULLIF($11, ''), $12) RETURNING announcement_id::text`,
			in.kind, in.title, p.UserID, audienceNames[in.audience.kind], in.audience.group, in.day, in.from, in.to, now, id, in.question, in.answerUntil).Scan(&id)
		if err != nil {
			return "", err
		}
	}
	if err := in.store(ctx, tx, now, id); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE announcements SET kind = $2, audience_kind = $3, group_name = NULLIF($4, '') WHERE announcement_id = $1::uuid`,
		id, in.kind, audienceNames[in.audience.kind], in.audience.group); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM announcement_audiences WHERE announcement_id = $1::uuid`, id); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO announcement_audiences (announcement_id, level_id, class_id, student_id, offering_id)
		SELECT $1::uuid, CASE WHEN $3 = 'LEVELS' THEN x END, CASE WHEN $3 = 'CLASSES' THEN x END, CASE WHEN $3 = 'GROUP' THEN x END, CASE WHEN $3 = 'OFFERING' THEN x END FROM unnest($2::uuid[]) x`,
		id, in.audience.ids, audienceNames[in.audience.kind]); err != nil {
		return "", err
	}
	if err := s.attachTo(ctx, tx, now, p, in, id); err != nil {
		return "", err
	}
	if req.GetPublish() {
		if err := s.publish(ctx, tx, p, now, id, students); err != nil {
			return "", err
		}
	}
	a, err := load(ctx, tx, id, "")
	if err != nil {
		return "", err
	}
	return id, s.changed(ctx, tx, now, a)
}

// stopped ends a save that asks the author first: its photos show children without consent, and she reads who it is, or it would end the
// answers for so many children. Nothing is stored.
type stopped struct {
	missing  []*commv1.MissingConsent
	answered int32
}

func (stopped) Error() string { return errAsk.Error() }
func (stopped) Unwrap() error { return errAsk }

func orStop(err error, missing []*commv1.MissingConsent) error {
	if err != nil {
		return err
	}
	return stopped{missing: missing}
}

// attachTo makes the files and then the photos those of the announcement.
func (s *Service) attachTo(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, in input, id string) error {
	ids := slices.Clone(in.files)
	for _, x := range in.photos {
		ids = append(ids, x.id)
	}
	// A picture is a photo wherever it is added, and never stops being one: the author says who is on it. Only one that stood among the files
	// before there were photos stays there.
	var pictures bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM announcement_attachments WHERE attachment_id = ANY($1::uuid[]) AND content_type LIKE 'image/%'
		AND (photo OR announcement_id IS DISTINCT FROM $2::uuid))`, append([]string{}, in.files...), id).Scan(&pictures); err != nil {
		return err
	}
	if pictures {
		return invalid("pictures")
	}
	if err := attach(ctx, tx, now, p, id, ids); err != nil {
		return err
	}
	return s.keepPhotos(ctx, tx, p, now, id, in.photos)
}

// store writes the fields a draft and a published announcement may both change.
func (in input) store(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	_, err := tx.Exec(ctx, `
		UPDATE announcements SET kind = $2, title = $3, body = $4, event_day = $5, starts_at = NULLIF($6, '')::time, ends_at = NULLIF($7, '')::time, place = NULLIF($8, ''),
		       registration = $9, register_until = $10, questions = $11, updated_at = $12, consent_question = NULLIF($13, ''), answer_until = $14, row_version = row_version + 1
		WHERE announcement_id = $1::uuid`, id, in.kind, in.title, in.body, in.day, in.from, in.to, in.place, in.registration, in.until, in.questions, now, in.question, in.answerUntil)
	return err
}

// publish fixes the children the announcement reaches and tells their families: once per person, with the first of her children it
// reached, because the notice names no child.
func (s *Service) publish(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id string, students []string) error {
	if _, err := tx.Exec(ctx, `UPDATE announcements SET state = 'PUBLISHED', published_at = $2 WHERE announcement_id = $1::uuid`, id, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO announcement_students (announcement_id, student_id) SELECT $1::uuid, unnest($2::uuid[])`, id, students); err != nil {
		return err
	}
	if missing, err := checkPhotos(ctx, tx, now, id, nil); err != nil || len(missing) > 0 {
		return orStop(err, missing)
	}
	to, err := familyOf(ctx, tx, dayOf(now), students)
	if err != nil {
		return err
	}
	a, err := load(ctx, tx, id, "")
	if err != nil {
		return err
	}
	if err := followLater(ctx, tx, now, a); err != nil {
		return err
	}
	return a.tellNew(ctx, tx, now, p.UserID, to)
}

// change saves a published announcement: its page lists what changed, and the families of an event are told.
func (s *Service) change(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req *commv1.SaveAnnouncementRequest, a record, text string) error {
	in, err := parseContent(req.GetContent(), false)
	if err != nil {
		return err
	}
	if in.kind != a.kind {
		return invalid("kind")
	}
	today := dayOf(now)
	if in.day != nil && !in.day.Equal(*a.day) && in.day.Before(today) {
		return invalid("day")
	}
	if in.until != nil && dayText(in.until) != dayText(a.until) && in.until.Before(today) {
		return invalid("register_until")
	}
	if in.answerUntil != nil && dayText(in.answerUntil) != dayText(a.answerUntil) && in.answerUntil.Before(today) {
		return invalid("answer_until")
	}
	if in.registration != a.registration || !slices.Equal(in.questions, a.questions) {
		if fixed, err := answered(ctx, tx, a.id); err != nil || fixed {
			if err == nil {
				err = refused("answered")
			}
			return err
		}
	}
	old, err := attachments(ctx, tx, today, a.id)
	if err != nil {
		return err
	}
	files := make([]string, len(old))
	for i, f := range old {
		files[i] = f.id
	}
	shown, err := photosOf(ctx, tx, today, a.id, true)
	if err != nil {
		return err
	}
	before, err := parsePhotos(shown, nil)
	if err != nil {
		return err
	}
	if err := keepsHidden(ctx, tx, today, a.id, in.photos); err != nil {
		return err
	}
	fields := in.differences(a, files, before)
	if in.question != a.question {
		fields = append(fields, &commv1.FieldChange{Field: "consent_question"})
	}
	if len(fields) == 0 {
		return nil
	}
	if err := s.follow(ctx, tx, now, a, false); err != nil {
		return err
	}
	// What the families agreed to is another thing now: whatever they answered was for the old version.
	renewed := a.kind == consent && slices.ContainsFunc(fields, func(f *commv1.FieldChange) bool { return f.GetField() != "answer_until" })
	if renewed && !req.GetAskAgain() {
		var n int32
		if err := tx.QueryRow(ctx, `SELECT count(DISTINCT student_id) FROM consent_answers WHERE announcement_id = $1::uuid AND version = $2`, a.id, a.edition).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return stopped{answered: n}
		}
	}
	if err := in.store(ctx, tx, now, a.id); err != nil {
		return err
	}
	if err := s.attachTo(ctx, tx, now, p, in, a.id); err != nil {
		return err
	}
	if missing, err := checkPhotos(ctx, tx, now, a.id, before); err != nil || len(missing) > 0 {
		return orStop(err, missing)
	}
	payload, err := proto.Marshal(&commv1.AnnouncementChange{Fields: fields, Message: text})
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO announcement_changes (announcement_id, changed_at, changed_by, payload) VALUES ($1::uuid, $2, $3::uuid, $4)`,
		a.id, now, p.UserID, payload); err != nil {
		return err
	}
	if renewed {
		if err := s.renew(ctx, tx, p, now, a, in); err != nil {
			return err
		}
	}
	if a.kind == event && !in.day.Before(today) {
		// An event that had passed and gets a new day is a new one for everybody it was sent to.
		to, err := concerned(ctx, tx, today, a, a.overOn(today))
		if err != nil {
			return err
		}
		if err := send(ctx, tx, now, p.UserID, KindChanged, a.id, notify.Params{Subject: in.title, After: changeText(fields), Message: text}, to); err != nil {
			return err
		}
		// Whoever joined the group meanwhile gets the event as it is now.
		if a, err = load(ctx, tx, a.id, ""); err != nil {
			return err
		}
		if err := s.follow(ctx, tx, now, a, true); err != nil {
			return err
		}
		if err := followLater(ctx, tx, now, a); err != nil {
			return err
		}
	}
	if a.kind == consent {
		// A new last day may open the form again to the children who joined meanwhile.
		if a, err = load(ctx, tx, a.id, ""); err != nil {
			return err
		}
		if err := s.follow(ctx, tx, now, a, true); err != nil {
			return err
		}
		if err := followLater(ctx, tx, now, a); err != nil {
			return err
		}
	}
	return s.changed(ctx, tx, now, a)
}

// renew makes a consent form a new version: the answers so far decide nothing any more, and every guardian who may consent for a child with one is
// asked again.
func (s *Service) renew(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, a record, in input) error {
	had, err := column(ctx, tx, `SELECT DISTINCT student_id::text FROM consent_answers WHERE announcement_id = $1::uuid AND version = $2`, a.id, a.edition)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE announcements SET consent_version = consent_version + 1 WHERE announcement_id = $1::uuid`, a.id); err != nil {
		return err
	}
	if err := settleForm(ctx, tx, now, a, false); err != nil {
		return err
	}
	to, err := unanswered(ctx, tx, now, a.id)
	if err != nil {
		return err
	}
	// Where nobody answered yet, the first notice still stands.
	to = slices.DeleteFunc(to, func(r recipient) bool { return !slices.Contains(had, r.student) })
	return send(ctx, tx, now, p.UserID, KindFormAgain, a.id, notify.Params{Subject: in.title, From: dayText(in.answerUntil)}, oncePerPerson(to))
}

// concerned are the people told about a change or the cancellation of an event, once per child: the families of the registered
// children and of those with an open request, or of every child when the event takes no registration or everybody is told. A child who
// left is no longer concerned.
func concerned(ctx context.Context, tx pgx.Tx, today time.Time, a record, everybody bool) ([]recipient, error) {
	students, err := column(ctx, tx, `
		SELECT s.student_id::text FROM announcement_students s LEFT JOIN announcement_responses r USING (announcement_id, student_id)
		WHERE s.announcement_id = $1::uuid AND s.left_on IS NULL AND (NOT $2 OR r.coming OR EXISTS (
			SELECT 1 FROM override_requests q WHERE q.kind = $3 AND q.status = 'PENDING' AND q.target_id = s.announcement_id AND q.student_id = s.student_id))`,
		a.id, a.registration && !everybody, KindLate)
	if err != nil {
		return nil, err
	}
	return familyOf(ctx, tx, today, students)
}

// CancelAnnouncement cancels a published event or takes a consent form back.
func (s AnnouncementService) CancelAnnouncement(ctx context.Context, req *commv1.CancelAnnouncementRequest) (*commv1.CancelAnnouncementResponse, error) {
	out := &commv1.CancelAnnouncementResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "CancelAnnouncement", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text, err := message(req.GetMessage())
		if err != nil {
			return err
		}
		a, err := manageAny(ctx, tx, p, req.GetAnnouncementId(), req.GetVersion())
		if err != nil {
			return err
		}
		if a.kind == request && p.ViaAPIKey() {
			return denied("browser_only") // like ListRequestService
		}
		switch {
		case a.state == cancelled:
			return refused("cancelled")
		case a.state == draft || a.kind == letter:
			return refused("not_published")
		}
		if err := s.cancel(ctx, tx, p, now, a, text); err != nil {
			return err
		}
		out.Announcement, err = s.show(ctx, tx, p, now, a.id)
		return err
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Announcement, err = s.show(ctx, tx, p, now, out.GetAnnouncement().GetId())
		return err
	})
}

// cancel takes an event, a consent form or a request back and tells everybody it is about. After the last day of a request there is nothing to answer any more, so
// nobody hears that it is closed.
func (s *Service) cancel(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, a record, text string) error {
	if err := s.follow(ctx, tx, now, a, false); err != nil {
		return err
	}
	to, err := concerned(ctx, tx, dayOf(now), a, false)
	if a.kind == request && a.answerUntil.Before(dayOf(now)) {
		to = nil
	} else if a.kind == request {
		var all []*childlists.Unit
		if all, err = askedFamilies(ctx, tx, now, a.id, nil); err == nil {
			to = reachable(all)
		}
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE announcements SET state = 'CANCELLED', cancelled_at = $2, cancelled_by = $3::uuid, cancel_message = NULLIF($4, ''), updated_at = $2, row_version = row_version + 1
		WHERE announcement_id = $1::uuid`, a.id, now, p.UserID, text); err != nil {
		return err
	}
	// Whoever waits for a decision after the deadline is told of the cancellation instead.
	if s.overrides() != nil {
		by := ""
		if isAdmin(p) {
			by = p.UserID
		}
		if err := s.overrides().Supersede(ctx, tx, now, by, KindLate, a.id); err != nil {
			return err
		}
	}
	if err := send(ctx, tx, now, p.UserID, KindCancelled, a.id, notify.Params{Subject: a.title, Message: text, Before: a.kind}, to); err != nil {
		return err
	}
	return s.changed(ctx, tx, now, a)
}

// DeleteAnnouncement deletes a draft.
func (s AnnouncementService) DeleteAnnouncement(ctx context.Context, req *commv1.DeleteAnnouncementRequest) (*commv1.DeleteAnnouncementResponse, error) {
	out := &commv1.DeleteAnnouncementResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "DeleteAnnouncement", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		a, err := manage(ctx, tx, p, req.GetAnnouncementId(), req.GetVersion())
		if err != nil {
			return err
		}
		if a.state != draft {
			return refused("published")
		}
		if err := attach(ctx, tx, now, p, a.id, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM announcements WHERE announcement_id = $1::uuid`, a.id); err != nil {
			return err
		}
		return s.changed(ctx, tx, now, a)
	})
}
