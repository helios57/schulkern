package comm

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The photos of an announcement (REQ-CUST-COMM-013): each with the children one recognises. A letter with a photo of a child whose family did not
// consent to its audience is not published, and only the author reads which child it is.

const (
	maxPhotos = 20
	maxTags   = 60
)

// photo is a photo as the author sent it; nobody: she looked, and one recognises no child.
type photo struct {
	id       string
	students []string
	nobody   bool
}

func parsePhotos(list []*commv1.Photo, files []string) ([]photo, error) {
	var out []photo
	for _, x := range list {
		p := photo{id: x.GetAttachmentId(), students: slices.Compact(slices.Sorted(slices.Values(x.GetStudentIds()))), nobody: x.GetNobody()}
		twice := slices.Contains(files, p.id) || slices.ContainsFunc(out, func(o photo) bool { return o.id == p.id })
		if !isUUID(p.id) || twice || (p.nobody && len(p.students) > 0) || len(p.students) > maxTags || slices.ContainsFunc(p.students, func(id string) bool { return !isUUID(id) }) {
			return nil, invalid("photos")
		}
		out = append(out, p)
	}
	if len(out) > maxPhotos {
		return nil, invalid("photos")
	}
	return out, nil
}

// keepPhotos stores the photos of an announcement with their children. A teacher tags the children she writes to, the office any; a child
// that was tagged already stays taggable, also when she writes to it no more.
func keepPhotos(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id string, list []photo) error {
	ids, tagged, empty := []string{}, []string{}, []string{}
	for _, x := range list {
		ids, tagged = append(ids, x.id), append(tagged, x.students...)
		if x.nobody {
			empty = append(empty, x.id)
		}
	}
	var images int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM announcement_attachments WHERE announcement_id = $1::uuid AND attachment_id = ANY($2::uuid[]) AND content_type LIKE 'image/%'`, id, ids).Scan(&images); err != nil {
		return err
	}
	if images != len(ids) {
		return invalid("photos")
	}
	if !isOffice(p) && len(tagged) > 0 {
		day, err := schoolDay(ctx, tx, dayOf(now))
		if err != nil {
			return err
		}
		mine, err := ownStudents(ctx, tx, day, p.UserID)
		if err != nil {
			return err
		}
		known, err := column(ctx, tx, `SELECT t.student_id::text FROM photo_tags t JOIN announcement_attachments f USING (attachment_id) WHERE f.announcement_id = $1::uuid AND t.student_id IS NOT NULL`, id)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(tagged, func(s string) bool { return !slices.Contains(mine, s) && !slices.Contains(known, s) }) {
			return denied("photos")
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE announcement_attachments SET photo = attachment_id = ANY($2::uuid[]), nobody = attachment_id = ANY($3::uuid[]) WHERE announcement_id = $1::uuid`, id, ids, empty); err != nil {
		return err
	}
	// The tag of a child who was deleted stays: her photo never comes back.
	if _, err := tx.Exec(ctx, `DELETE FROM photo_tags WHERE student_id IS NOT NULL AND attachment_id IN (SELECT attachment_id FROM announcement_attachments WHERE announcement_id = $1::uuid)`, id); err != nil {
		return err
	}
	for _, x := range list {
		tag, err := tx.Exec(ctx, `INSERT INTO photo_tags (attachment_id, student_id) SELECT $1::uuid, student_id FROM students WHERE student_id = ANY($2::uuid[])`, x.id, append([]string{}, x.students...))
		if err != nil {
			return err
		}
		if int(tag.RowsAffected()) != len(x.students) {
			return invalid("photos")
		}
	}
	return nil
}

// checkPhotos returns the children on photos without consent for whoever reads the announcement (photo_reach).
//
// A photo without a word about who is on it is refused. What was published before with the same children is not asked again: such a photo
// is hidden, and a change of the text need not name anybody.
func checkPhotos(ctx context.Context, tx pgx.Tx, now time.Time, id string, before []photo) ([]*commv1.MissingConsent, error) {
	var open bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM announcement_attachments f WHERE f.announcement_id = $1::uuid AND f.photo AND NOT f.nobody
		AND NOT EXISTS (SELECT 1 FROM photo_tags t WHERE t.attachment_id = f.attachment_id))`, id).Scan(&open); err != nil {
		return nil, err
	}
	if open {
		return nil, invalid("photo_children")
	}
	var known, whom []string
	for _, x := range before {
		for _, student := range x.students {
			known, whom = append(known, x.id), append(whom, student)
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT f.attachment_id::text, (SELECT count(*) FROM announcement_attachments x WHERE x.announcement_id = f.announcement_id AND x.photo AND x.position <= f.position), s.first_name || ' ' || s.last_name, p.name
		FROM announcements a JOIN announcement_attachments f USING (announcement_id) JOIN photo_tags t USING (attachment_id) JOIN students s USING (student_id)
		JOIN photo_audiences p ON p.reach = photo_reach(a.announcement_id, t.student_id, $2::date)
		WHERE a.announcement_id = $1::uuid AND photo_consent(t.student_id, p.reach, $2::date) IS NOT TRUE
		  AND NOT EXISTS (SELECT 1 FROM unnest($3::uuid[], $4::uuid[]) k(photo, student) WHERE k.photo = t.attachment_id AND k.student = t.student_id)
		ORDER BY f.position, s.last_name, s.first_name`, id, iso(dayOf(now)), known, whom)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.MissingConsent, error) {
		x := &commv1.MissingConsent{}
		return x, r.Scan(&x.AttachmentId, &x.Position, &x.StudentName, &x.AudienceName)
	})
}

// photosOf reads the photos of an announcement: everybody who reads it gets those that are shown; its author also reads who is on them,
// which are hidden and why (since when a consent is revoked, or that somebody of another class reads them now), never because of whom.
func photosOf(ctx context.Context, tx pgx.Tx, today time.Time, id string, manages bool) ([]*commv1.Photo, error) {
	rows, err := tx.Query(ctx, `
		SELECT f.attachment_id::text, photo_hidden(f.attachment_id, $2::date), x.since, coalesce(x.wider, false), coalesce(x.ids, '{}'), coalesce(x.names, '{}'), f.nobody
		FROM announcement_attachments f LEFT JOIN LATERAL (
			SELECT array_agg(s.student_id::text ORDER BY s.last_name, s.first_name) AS ids, array_agg(s.first_name || ' ' || s.last_name ORDER BY s.last_name, s.first_name) AS names,
			       bool_or(t.reach = 'SCHOOL' AND photo_consent(t.student_id, 'SCHOOL', $2::date) IS NULL AND photo_consent(t.student_id, 'CLASS', $2::date)) AS wider,
			       max((SELECT max(c.decided_at) FROM photo_consents c WHERE c.student_id = t.student_id AND c.reach = t.reach AND NOT c.granted)) AS since
			FROM (SELECT student_id, photo_reach(f.announcement_id, student_id, $2::date) AS reach FROM photo_tags WHERE attachment_id = f.attachment_id) t
			JOIN students s USING (student_id)) x ON true
		WHERE f.announcement_id = $1::uuid AND f.photo ORDER BY f.position, f.attachment_id`, id, iso(today))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.Photo, error) {
		x := &commv1.Photo{}
		var since *time.Time
		err := r.Scan(&x.AttachmentId, &x.Hidden, &since, &x.HiddenWider, &x.StudentIds, &x.StudentNames, &x.Nobody)
		x.HiddenWider = x.Hidden && x.HiddenWider
		if x.Hidden && since != nil {
			x.HiddenSince = timestamppb.New(*since)
		}
		return x, err
	})
	if err != nil || manages {
		return list, err
	}
	list = slices.DeleteFunc(list, func(x *commv1.Photo) bool { return x.Hidden })
	for _, x := range list {
		x.StudentIds, x.StudentNames, x.Nobody = nil, nil, false
	}
	return list, nil
}

// photosLive tells the open pages of the announcements whose photos show one of the students that something may be hidden or shown now.
func (s *Service) photosLive(ctx context.Context, tx pgx.Tx, now time.Time, students []string) error {
	rows, err := tx.Query(ctx, selectRecord+` WHERE a.state = 'PUBLISHED' AND EXISTS (
		SELECT 1 FROM announcement_attachments f JOIN photo_tags t USING (attachment_id) WHERE f.announcement_id = a.announcement_id AND t.student_id = ANY($1::uuid[]))`, students)
	if err != nil {
		return err
	}
	shown, err := pgx.CollectRows(rows, scanRecord)
	if err != nil {
		return err
	}
	for _, a := range shown {
		if err := s.changed(ctx, tx, now, a); err != nil {
			return err
		}
	}
	return nil
}
