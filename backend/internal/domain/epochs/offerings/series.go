package offerings

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/series"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The series (*Reihe*) of offerings (slice 2D.22; REQ-CUST-ACAD-046; UJ-14.S28, E26; ADR-27): the offerings of one module in
// several epochs of one school year, at most one per epoch. Linking, changing and dissolving are live only: nobody is notified
// (PROFILES §3), the audit has one row, and every offering that gained or lost its series reaches open clients (OfferingChanged).

func seriesInvalid() error { return status.Error(codes.InvalidArgument, "series_invalid") }

// seriesHasEnrolments refuses a change that would bind or free people already enrolled (slice 2D.23; REQ-CUST-ACAD-047):
// nobody is bound to a whole year she did not enrol for, and a whole-year series with enrolments is changed only by 2D.24's rules.
func seriesHasEnrolments() error {
	return status.Error(codes.FailedPrecondition, "series_has_enrolments")
}

// hasEnrolments tells whether any of the offerings holds an active enrolment (anything but cancelled).
func hasEnrolments(ctx context.Context, tx pgx.Tx, ids []string) (bool, error) {
	if len(ids) == 0 {
		return false, nil
	}
	var any bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM enrolments WHERE offering_id = ANY($1::uuid[]) AND status <> 'CANCELLED')`, ids).Scan(&any)
	return any, err
}

// seriesChoices lists what the form of an offering can link it with: per other epoch of its school year one offering of the
// same module that the caller may change and that is in no other series, the one of its own series first, else the first by
// group and creation (a second offering of one epoch is never offered).
func seriesChoices(ctx context.Context, db querier, p session.Principal, o *epochsv1.Offering) ([]*epochsv1.SeriesChoice, error) {
	seriesID := ""
	if o.Series != nil {
		seriesID = o.Series.Id
	}
	rows, err := db.Query(ctx, `
		SELECT DISTINCT ON (e.number) c.offering_id::text, e.number::integer, coalesce(c.group_label, ''),
		       c.series_id IS NOT NULL AND c.series_id = NULLIF($4, '')::uuid
		FROM module_offerings c JOIN epochs e ON e.epoch_id = c.epoch_id
		WHERE c.module_id = $2::uuid AND c.epoch_id <> $3::uuid AND c.status <> 'CANCELLED' AND c.personal_for_student_id IS NULL
		  AND e.academic_year_id = (SELECT academic_year_id FROM epochs WHERE epoch_id = $3::uuid)
		  AND (c.series_id IS NULL OR c.series_id = NULLIF($4, '')::uuid)
		  AND ($5 OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = c.offering_id AND t.user_id = $1::uuid))
		ORDER BY e.number, (c.series_id IS NOT NULL AND c.series_id = NULLIF($4, '')::uuid) DESC, coalesce(c.group_label, ''), c.offering_id`,
		p.UserID, o.ModuleId, o.Fields.EpochId, seriesID, p.Roles.Has(authz.RoleSchoolAdmin))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.SeriesChoice, error) {
		var c epochsv1.SeriesChoice
		return &c, r.Scan(&c.OfferingId, &c.EpochNumber, &c.GroupLabel, &c.Linked)
	})
}

// member is an offering of a series change: what decides whether it can be linked.
type member struct {
	id, module, year, epoch, status, series string
	number, max                             int32
	personal                                bool
	editable                                bool
}

// readMembers reads offerings under a lock, in ID order (the same order everywhere, so two changes never wait for each other).
func readMembers(ctx context.Context, tx pgx.Tx, p session.Principal, ids []string) (map[string]member, error) {
	rows, err := tx.Query(ctx, `
		SELECT o.offering_id::text, o.module_id::text, e.academic_year_id::text, o.epoch_id::text, e.number::integer, o.status,
		       coalesce(o.series_id::text, ''), o.personal_for_student_id IS NOT NULL, coalesce(o.max_participants, 0)::integer,
		       $2 OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $3::uuid)
		FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE o.offering_id = ANY($1::uuid[]) ORDER BY o.offering_id FOR UPDATE OF o`, ids, p.Roles.Has(authz.RoleSchoolAdmin), p.UserID)
	if err != nil {
		return nil, err
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m member, err error) {
		err = r.Scan(&m.id, &m.module, &m.year, &m.epoch, &m.number, &m.status, &m.series, &m.personal, &m.max, &m.editable)
		return m, err
	})
	out := make(map[string]member, len(got))
	for _, m := range got {
		out[m.id] = m
	}
	return out, err
}

// SaveOfferingSeries links an offering with others of its module as a series, or changes its series.
func (s *Service) SaveOfferingSeries(ctx context.Context, req *epochsv1.SaveOfferingSeriesRequest) (*epochsv1.SaveOfferingSeriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	for _, id := range req.GetLinkedOfferingIds() {
		if !isUUID(id) {
			return nil, status.Error(codes.InvalidArgument, "linked_offering_ids")
		}
	}
	out := &epochsv1.SaveOfferingSeriesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveOfferingSeries", out, func(tx pgx.Tx, now time.Time) (err error) {
		out.Offering, err = s.changeSeries(ctx, tx, now, p, req.GetOfferingId(), req.GetLinkedOfferingIds(), false, req.GetWholeYear())
		return err
	})
	if err != nil {
		return nil, s.done("saving a series", err)
	}
	return out, nil
}

// DissolveOfferingSeries unlinks every offering of the series of an offering.
func (s *Service) DissolveOfferingSeries(ctx context.Context, req *epochsv1.DissolveOfferingSeriesRequest) (*epochsv1.DissolveOfferingSeriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	out := &epochsv1.DissolveOfferingSeriesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "DissolveOfferingSeries", out, func(tx pgx.Tx, now time.Time) (err error) {
		out.Offering, err = s.changeSeries(ctx, tx, now, p, req.GetOfferingId(), nil, true, false)
		return err
	})
	if err != nil {
		return nil, s.done("dissolving a series", err)
	}
	return out, nil
}

// changeSeries makes the series of the anchor offering the anchor and linked, or none (dissolve), in the transaction of its
// command. One series change per module runs at a time.
func (s *Service) changeSeries(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, anchorID string, linked []string, dissolve, whole bool) (*epochsv1.Offering, error) {
	var moduleID string
	if err := tx.QueryRow(ctx, `SELECT module_id::text FROM module_offerings WHERE offering_id = $1::uuid`, anchorID).Scan(&moduleID); errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "offering")
	} else if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('series:' || $1))`, moduleID); err != nil {
		return nil, err
	}
	r, err := lockFor(ctx, tx, p, anchorID)
	if err != nil {
		return nil, err
	}
	if _, err := s.seriesWrite(ctx, tx, now, p, r, linked, dissolve, whole); err != nil {
		return nil, err
	}
	back, err := one(ctx, tx, p, anchorID)
	return back.offering, err
}

// seriesWrite checks and writes a series change; it returns the offerings that gained or lost their series.
func (s *Service) seriesWrite(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r row, linked []string, dissolve, whole bool) ([]string, error) {
	anchorID := r.offering.Id
	// IDs are compared as the database writes them.
	linked = slices.Clone(linked)
	for i, id := range linked {
		linked[i] = strings.ToLower(id)
	}
	own := r.offering.Series
	members := []string{}
	if own != nil {
		rows, err := tx.Query(ctx, `SELECT offering_id::text FROM module_offerings WHERE series_id = $1::uuid ORDER BY offering_id FOR UPDATE`, own.Id)
		if err != nil {
			return nil, err
		}
		if members, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return nil, err
		}
	}
	if dissolve && own == nil {
		return nil, seriesInvalid()
	}
	// The new set: the anchor and what it is linked with (a dissolve leaves none).
	next := []string{}
	if !dissolve {
		if len(linked) == 0 || slices.Contains(linked, anchorID) {
			return nil, seriesInvalid()
		}
		next = append([]string{anchorID}, linked...)
		if len(slices.Compact(slices.Sorted(slices.Values(next)))) != len(next) {
			return nil, seriesInvalid()
		}
	}
	// What the caller changes: she must be able to change every offering she links.
	rest, err := readMembers(ctx, tx, p, linked)
	if err != nil {
		return nil, err
	}
	anchor, err := readMembers(ctx, tx, p, []string{anchorID})
	if err != nil {
		return nil, err
	}
	a := anchor[anchorID]
	seen := map[string]bool{a.epoch: true}
	for _, id := range linked {
		m, ok := rest[id]
		if !ok {
			return nil, seriesInvalid()
		}
		if !m.editable {
			return nil, status.Error(codes.PermissionDenied, "not_teacher")
		}
		switch {
		case m.module != a.module, m.year != a.year, m.status == Cancelled, m.personal, seen[m.epoch]:
			return nil, seriesInvalid()
		case m.series != "" && (own == nil || m.series != own.Id):
			return nil, seriesInvalid()
		}
		seen[m.epoch] = true
	}
	if a.personal {
		return nil, seriesInvalid()
	}
	before := slices.Clone(members)
	slices.Sort(next)
	ownWhole := own != nil && own.WholeYear
	if slices.Equal(before, next) && whole == ownWhole {
		return nil, nil
	}
	// A whole-year series holds only released offerings without a maximum (a draft is never seen by the families, a maximum
	// needs the one draw of 2D.24).
	if whole {
		if a.status != Released || a.max > 0 {
			return nil, seriesInvalid()
		}
		for _, id := range linked {
			if m := rest[id]; m.status != Released || m.max > 0 {
				return nil, seriesInvalid()
			}
		}
	}
	// Marking, clearing, changing or dissolving a whole-year series holds while someone is enrolled in it (2D.24 lifts this).
	if (whole || ownWhole) && (whole != ownWhole || !slices.Equal(before, next)) {
		held, err := hasEnrolments(ctx, tx, slices.Concat(before, next))
		if err != nil {
			return nil, err
		}
		if held {
			return nil, seriesHasEnrolments()
		}
	}
	// What the caller unlinks she must be able to change too (a dissolve unlinks every member).
	if gone := sliceDiff(before, next); len(gone) > 0 {
		left, err := readMembers(ctx, tx, p, gone)
		if err != nil {
			return nil, err
		}
		for _, m := range left {
			if !m.editable {
				return nil, status.Error(codes.PermissionDenied, "not_teacher")
			}
		}
	}
	// The epochs before and after, for the audit.
	numbers := func(ids []string) ([]int32, error) {
		rows, err := tx.Query(ctx, `SELECT e.number::integer FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
			WHERE o.offering_id = ANY($1::uuid[]) ORDER BY e.number`, ids)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[int32])
	}
	beforeNumbers, err := numbers(before)
	if err != nil {
		return nil, err
	}
	afterNumbers, err := numbers(next)
	if err != nil {
		return nil, err
	}
	seriesID := ""
	if own != nil {
		seriesID = own.Id
	}
	if len(next) > 0 && seriesID == "" {
		if err := tx.QueryRow(ctx, `
			INSERT INTO offering_series (module_id, academic_year_id, whole_year, created_at, updated_at) VALUES ($1::uuid, $2::uuid, $4, $3, $3)
			RETURNING series_id::text`, a.module, a.year, now, whole).Scan(&seriesID); err != nil {
			return nil, err
		}
	}
	// Unlink first, so a series that swaps an offering of an epoch never holds two of it.
	touched := []string{}
	for _, tag := range []struct {
		sql  string
		ids  []string
		args []any
	}{
		{`UPDATE module_offerings SET series_id = NULL, updated_at = $2, row_version = row_version + 1
		  WHERE offering_id = ANY($1::uuid[]) RETURNING offering_id::text`, sliceDiff(before, next), nil},
		{`UPDATE module_offerings SET series_id = $3::uuid, updated_at = $2, row_version = row_version + 1
		  WHERE offering_id = ANY($1::uuid[]) AND series_id IS DISTINCT FROM $3::uuid RETURNING offering_id::text`, next, []any{seriesID}},
	} {
		if len(tag.ids) == 0 {
			continue
		}
		rows, err := tx.Query(ctx, tag.sql, append([]any{tag.ids, now}, tag.args...)...)
		if err != nil {
			return nil, err
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		touched = append(touched, got...)
	}
	if dissolve {
		if _, err := tx.Exec(ctx, `DELETE FROM offering_series WHERE series_id = $1::uuid`, seriesID); err != nil {
			return nil, err
		}
	} else if _, err := tx.Exec(ctx, `UPDATE offering_series SET whole_year = $3, updated_at = $2 WHERE series_id = $1::uuid`, seriesID, now, whole); err != nil {
		return nil, err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{
		ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, RelatedID: seriesID, Field: series.AuditField, Before: series.Describe(beforeNumbers, ownWhole), After: series.Describe(afterNumbers, whole),
	}); err != nil {
		return nil, err
	}
	// The members that stay read another span too: they follow live like the others.
	var stay []string
	for _, id := range append(slices.Clone(before), next...) {
		if !slices.Contains(touched, id) && !slices.Contains(stay, id) {
			stay = append(stay, id)
		}
	}
	if len(stay) > 0 {
		rows, err := tx.Query(ctx, `UPDATE module_offerings SET updated_at = $2, row_version = row_version + 1
			WHERE offering_id = ANY($1::uuid[]) RETURNING offering_id::text`, stay, now)
		if err != nil {
			return nil, err
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		touched = append(touched, got...)
	}
	// Every offering that gained or lost its series reaches open clients; the school admin's view reads drafts too.
	view := p
	view.Roles |= authz.RoleSchoolAdmin
	for _, id := range touched {
		o, err := one(ctx, tx, view, id)
		if err != nil {
			return nil, err
		}
		if err := changed(ctx, tx, now, o.offering); err != nil {
			return nil, err
		}
	}
	return touched, nil
}

// sliceDiff is the IDs of a that are not in b.
func sliceDiff(a, b []string) []string {
	var out []string
	for _, id := range a {
		if !slices.Contains(b, id) {
			out = append(out, id)
		}
	}
	return out
}

// leaveSeries takes a cancelled offering out of its series (slice 2D.23; REQ-CUST-ACAD-047): the others read the shorter series
// and follow live; a series that is left with one offering is dissolved. Nobody's enrolment changes here; the cancel ends the
// enrolments of the cancelled offering.
func leaveSeries(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, o *epochsv1.Offering) error {
	if o.Series == nil {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT offering_id::text FROM module_offerings WHERE series_id = $1::uuid ORDER BY offering_id FOR UPDATE`, o.Series.Id)
	if err != nil {
		return err
	}
	members, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	rest := sliceDiff(members, []string{o.Id})
	last := len(rest) <= 1
	// The cancelled offering and, for a series of one, the last one are unlinked; the others only read the shorter span.
	unlink := []string{o.Id}
	if last {
		unlink = members
	}
	if _, err := tx.Exec(ctx, `UPDATE module_offerings SET series_id = NULL, updated_at = $2, row_version = row_version + 1 WHERE offering_id = ANY($1::uuid[])`, unlink, now); err != nil {
		return err
	}
	if last {
		if _, err := tx.Exec(ctx, `DELETE FROM offering_series WHERE series_id = $1::uuid`, o.Series.Id); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE offering_series SET updated_at = $2 WHERE series_id = $1::uuid`, o.Series.Id, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE module_offerings SET updated_at = $2, row_version = row_version + 1 WHERE offering_id = ANY($1::uuid[])`, rest, now); err != nil {
			return err
		}
	}
	// Every member whose reading changed reaches open clients; the school admin's view reads drafts too.
	view := p
	view.Roles |= authz.RoleSchoolAdmin
	for _, id := range members {
		if id == o.Id {
			continue // the cancel announces it
		}
		m, err := one(ctx, tx, view, id)
		if err != nil {
			return err
		}
		if err := changed(ctx, tx, now, m.offering); err != nil {
			return err
		}
	}
	return nil
}
