package special

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// writes lets the teachers and the school admin make offerings.
func writes(p session.Principal) error {
	if p.Roles&(authz.RoleTeacher|authz.RoleSchoolAdmin) == 0 {
		return command.Denied("offering")
	}
	return nil
}

// checkOffering reads what a form says of an offering.
func checkOffering(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, d day, f *epochsv1.SpecialOfferingFields) (o offering, err error) {
	if o.title, err = command.Name("title", f.GetTitle(), 100); err != nil {
		return o, err
	}
	if o.description, err = command.Text("description", f.GetDescription(), 1000); err != nil {
		return o, err
	}
	if len(f.GetDays()) == 0 || len(f.GetDays()) > 366 {
		return o, command.Invalid("days")
	}
	for _, x := range f.GetDays() {
		t, err := wireDate("days", x)
		if err != nil {
			return o, err
		}
		if t.Before(d.first) || t.After(d.last) {
			return o, command.Invalid("days")
		}
		o.days = append(o.days, t)
	}
	slices.SortFunc(o.days, time.Time.Compare)
	o.days = slices.CompactFunc(o.days, time.Time.Equal)
	if o.starts, err = command.Clock("times", f.GetStartsAt()); err != nil {
		return o, err
	}
	if o.ends, err = command.Clock("times", f.GetEndsAt()); err != nil {
		return o, err
	}
	if o.starts == "" || o.ends <= o.starts {
		return o, command.Invalid("times")
	}
	if o.max = int(f.GetMaxParticipants()); o.max < 0 || o.max > 500 {
		return o, command.Invalid("max")
	}
	if f.GetRoomId() != "" {
		if o.room = command.Canonical(f.GetRoomId()); o.room == "" {
			return o, command.Invalid("room")
		}
		found, err := ids(ctx, tx, `SELECT name FROM rooms WHERE room_id = $1::uuid`, o.room)
		if err != nil {
			return o, err
		}
		if len(found) == 0 {
			return o, command.Invalid("room")
		}
		o.roomName = found[0]
	}
	for _, id := range f.GetTeacherIds() {
		if !command.IsUUID(id) {
			return o, command.Invalid("teachers")
		}
	}
	o.teachers = unique(f.GetTeacherIds())
	if len(o.teachers) == 0 && p.Roles.Has(authz.RoleTeacher) {
		o.teachers = []string{p.UserID}
	}
	found, err := ids(ctx, tx, `SELECT user_id::text FROM users WHERE user_id = ANY($1::uuid[]) AND roles_at(user_id, roles, $3) & $2 <> 0`, o.teachers, int32(authz.RoleTeacher), now)
	if err != nil {
		return o, err
	}
	if len(o.teachers) == 0 || len(found) != len(o.teachers) {
		return o, command.Invalid("teachers")
	}
	return o, nil
}

// when is the days, the time and the room of an offering as a notice writes them.
func (o offering) when() string {
	whole := int(o.days[len(o.days)-1].Sub(o.days[0]).Hours()/24)+1 == len(o.days)
	days := spanOf(o.days)
	if !whole {
		var each []string
		for _, d := range o.days {
			each = append(each, swiss(d))
		}
		days = strings.Join(each, ", ")
	}
	out := days + ", " + o.starts + "–" + o.ends
	if o.roomName != "" {
		out += ", " + o.roomName
	}
	return out
}

// SaveSpecialOffering implements the RPC. See the contract in special_days.proto.
func (s *Service) SaveSpecialOffering(ctx context.Context, req *epochsv1.SaveSpecialOfferingRequest) (*epochsv1.SaveSpecialOfferingResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := writes(p); err != nil {
		return nil, err
	}
	out := &epochsv1.SaveSpecialOfferingResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveSpecialOffering", out, func(tx pgx.Tx, now time.Time) error {
		d, err := lockDay(ctx, tx, req.GetSpecialDayId())
		if err != nil {
			return err
		}
		var old offering
		if req.GetOfferingId() != "" {
			if old, err = findOffering(ctx, tx, req.GetOfferingId()); err != nil {
				return err
			}
			switch {
			case old.day != d.id, !old.released && !old.changes(p) && p.Roles&authz.Office == 0:
				return command.Missing("offering")
			case !old.changes(p):
				return command.Denied("offering")
			case old.version != req.GetRowVersion():
				return command.Stale()
			}
		}
		o, err := checkOffering(ctx, tx, now, p, d, req.GetFields())
		if err != nil {
			return err
		}
		if old.id == "" {
			if err := tx.QueryRow(ctx, `INSERT INTO special_offerings (special_day_id, title, description, starts_at, ends_at, room_id, max_participants)
				VALUES ($1::uuid, $2, $3, $4::time, $5::time, $6::uuid, NULLIF($7::integer, 0)) RETURNING offering_id::text`,
				d.id, o.title, o.description, o.starts, o.ends, orNull(o.room), o.max).Scan(&o.id); err != nil {
				return err
			}
		} else {
			o.id = old.id
			if _, err := tx.Exec(ctx, `UPDATE special_offerings SET title = $2, description = $3, starts_at = $4::time, ends_at = $5::time, room_id = $6::uuid,
				max_participants = NULLIF($7::integer, 0), row_version = row_version + 1 WHERE offering_id = $1::uuid`,
				o.id, o.title, o.description, o.starts, o.ends, orNull(o.room), o.max); err != nil {
				return err
			}
			for _, table := range []string{"special_offering_days", "special_offering_teachers"} {
				if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE offering_id = $1::uuid`, o.id); err != nil {
					return err
				}
			}
		}
		days := make([]string, len(o.days))
		for i, x := range o.days {
			days[i] = command.ISO(x)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO special_offering_days (offering_id, day) SELECT $1::uuid, x::date FROM unnest($2::text[]) x`, o.id, days); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO special_offering_teachers (offering_id, user_id) SELECT $1::uuid, x FROM unnest($2::uuid[]) x`, o.id, o.teachers); err != nil {
			return err
		}
		if err := s.followOffering(ctx, tx, now, p, d, old, o); err != nil {
			return err
		}
		saved, err := findOffering(ctx, tx, o.id)
		if err != nil {
			return err
		}
		out.Offering = saved.wire(p)
		if out.Busy, err = busy(ctx, tx, d, o); err != nil {
			return err
		}
		return changed(ctx, tx, now, d)
	})
	return out, s.seen(ctx, err, func(tx pgx.Tx, now time.Time) error {
		o, err := findOffering(ctx, tx, out.GetOffering().GetId())
		if err != nil {
			return err
		}
		out.Offering = o.wire(p)
		return nil
	})
}

// followOffering is what comes after an offering was saved: its teachers, its children and the decisions about what clashes with it.
func (s *Service) followOffering(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, d day, old, o offering) error {
	b := notify.NewBatch(p.UserID, now)
	for _, x := range []struct {
		list, not []string
		after     string
	}{{o.teachers, old.teachers, ""}, {old.teachers, o.teachers, gone}} {
		for _, t := range x.list {
			if slices.Contains(x.not, t) {
				continue
			}
			if err := tellTeacher(ctx, tx, b, d, o, x.after, t); err != nil {
				return err
			}
		}
	}
	if old.id != "" {
		o.released = old.released
		if o.when() != old.when() || o.title != old.title {
			if err := tellOffering(ctx, tx, now, b, d, old, o.title+", "+o.when()); err != nil {
				return err
			}
			for _, t := range o.teachers {
				if slices.Contains(old.teachers, t) {
					if err := tellTeacher(ctx, tx, b, d, o, "", t); err != nil {
						return err
					}
				}
			}
		}
		fresh, err := findOffering(ctx, tx, o.id)
		if err != nil {
			return err
		}
		if err := promote(ctx, tx, now, b, d, fresh); err != nil {
			return err
		}
	}
	if _, err := covers.Settle(ctx, tx, now, b, d.covers()); err != nil {
		return err
	}
	return b.Close(ctx, tx)
}

// tellTeacher tells a teacher of an offering that is hers, changed, or not hers any more.
func tellTeacher(ctx context.Context, tx pgx.Tx, b *notify.Batch, d day, o offering, after, user string) error {
	_, err := b.Add(ctx, tx, notify.Notice{Kind: KindTeacher, SubjectKind: notify.SubjectAccount, SubjectID: user, RelatedID: d.id,
		Params: notify.Params{Subject: o.title, Before: d.name + ", " + o.when(), After: after}}, user)
	return err
}

// tellOffering tells the children of an offering and their parents that it changed or is gone, once both the special day and the offering are released.
func tellOffering(ctx context.Context, tx pgx.Tx, now time.Time, b *notify.Batch, d day, o offering, after string) error {
	if !d.released || !o.released {
		return nil
	}
	students, err := ids(ctx, tx, `SELECT student_id::text FROM special_enrolments WHERE offering_id = $1::uuid ORDER BY 1`, o.id)
	if err != nil {
		return err
	}
	for _, id := range students {
		users, err := family(ctx, tx, now, id)
		if err != nil {
			return err
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindOfferingChanged, SubjectKind: notify.SubjectStudent, SubjectID: id, RelatedID: d.id,
			Params: notify.Params{Subject: o.title, Before: o.title + ", " + o.when(), After: after}}, users...); err != nil {
			return err
		}
	}
	return nil
}

// busy is what else takes place in the room of an offering, or with one of its teachers, at its time.
func busy(ctx context.Context, tx pgx.Tx, d day, o offering) ([]*epochsv1.SpecialBusy, error) {
	return all(ctx, tx, func(r pgx.CollectableRow) (*epochsv1.SpecialBusy, error) {
		var b epochsv1.SpecialBusy
		var on time.Time
		err := r.Scan(&b.Title, &on, &b.Room)
		b.Date = command.WireDay(on)
		return &b, err
	}, `
		WITH mine AS (SELECT day FROM special_offering_days WHERE offering_id = $1::uuid),
		used AS (
		    SELECT x.offering_id AS id, m.day, x.room_id, ARRAY(SELECT user_id FROM special_offering_teachers t WHERE t.offering_id = x.offering_id) AS teachers
		    FROM mine m JOIN special_offering_days a ON a.day = m.day JOIN special_offerings x ON x.offering_id = a.offering_id AND x.offering_id <> $1::uuid
		    UNION ALL
		    SELECT x.offering_id, m.day, x.room_id, ARRAY(SELECT user_id FROM module_offering_teachers t WHERE t.offering_id = x.offering_id)
		    FROM mine m JOIN module_offerings x ON x.epoch_id = $2::uuid AND x.status = 'RELEASED' AND x.weekday = extract(isodow FROM m.day) AND offering_held(x.offering_id, m.day)
		    WHERE x.room_id = $5::uuid OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = x.offering_id AND t.user_id = ANY($6::uuid[])))
		SELECT l.title, u.day, coalesce(u.room_id = $5::uuid, false) FROM used u JOIN LATERAL lesson_details(ARRAY[u.id]) l ON l.starts_at < $4::time AND $3::time < l.ends_at
		WHERE u.room_id = $5::uuid OR u.teachers && $6::uuid[] ORDER BY u.day, l.starts_at, l.title COLLATE "und-x-icu"`,
		o.id, d.epoch, o.starts, o.ends, orNull(o.room), o.teachers)
}

// mayChange finds an offering for a change by its teachers or the school admin, with its special day locked.
func mayChange(ctx context.Context, tx pgx.Tx, p session.Principal, id string, version int64) (offering, day, error) {
	o, d, err := lockOffering(ctx, tx, id)
	switch {
	case err != nil:
	case !o.released && !o.changes(p) && p.Roles&authz.Office == 0:
		err = command.Missing("offering")
	case !o.changes(p):
		err = command.Denied("offering")
	case o.version != version:
		err = command.Stale()
	}
	return o, d, err
}

// ReleaseSpecialOffering implements the RPC. See the contract in special_days.proto.
func (s *Service) ReleaseSpecialOffering(ctx context.Context, req *epochsv1.ReleaseSpecialOfferingRequest) (*epochsv1.ReleaseSpecialOfferingResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := writes(p); err != nil {
		return nil, err
	}
	out := &epochsv1.ReleaseSpecialOfferingResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "ReleaseSpecialOffering", out, func(tx pgx.Tx, now time.Time) error {
		o, d, err := mayChange(ctx, tx, p, req.GetOfferingId(), req.GetRowVersion())
		if err != nil {
			return err
		}
		if !o.released {
			if _, err := tx.Exec(ctx, `UPDATE special_offerings SET released = true, row_version = row_version + 1 WHERE offering_id = $1::uuid`, o.id); err != nil {
				return err
			}
			if o, err = findOffering(ctx, tx, o.id); err != nil {
				return err
			}
			// Whom a teacher enrolled while it was a draft reads it from now on.
			b := notify.NewBatch(p.UserID, now)
			if d.released {
				students, err := ids(ctx, tx, `SELECT student_id::text FROM special_enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' ORDER BY 1`, o.id)
				if err != nil {
					return err
				}
				for _, id := range students {
					if err := tellPlace(ctx, tx, now, b, d, o, id, placeConfirmed, false); err != nil {
						return err
					}
				}
			}
			if err := b.Close(ctx, tx); err != nil {
				return err
			}
		}
		out.Offering = o.wire(p)
		return changed(ctx, tx, now, d)
	})
	return out, s.seen(ctx, err, func(tx pgx.Tx, now time.Time) error {
		o, err := findOffering(ctx, tx, out.GetOffering().GetId())
		if err != nil {
			return err
		}
		out.Offering = o.wire(p)
		return nil
	})
}

// DeleteSpecialOffering implements the RPC. See the contract in special_days.proto.
func (s *Service) DeleteSpecialOffering(ctx context.Context, req *epochsv1.DeleteSpecialOfferingRequest) (*epochsv1.DeleteSpecialOfferingResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := writes(p); err != nil {
		return nil, err
	}
	out := &epochsv1.DeleteSpecialOfferingResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "DeleteSpecialOffering", out, func(tx pgx.Tx, now time.Time) error {
		o, d, err := mayChange(ctx, tx, p, req.GetOfferingId(), req.GetRowVersion())
		if err != nil {
			return err
		}
		b := notify.NewBatch(p.UserID, now)
		if err := tellOffering(ctx, tx, now, b, d, o, gone); err != nil {
			return err
		}
		for _, t := range o.teachers {
			if err := tellTeacher(ctx, tx, b, d, o, gone, t); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM special_offerings WHERE offering_id = $1::uuid`, o.id); err != nil {
			return fmt.Errorf("special: deleting an offering: %w", err)
		}
		if _, err := covers.Settle(ctx, tx, now, b, d.covers()); err != nil {
			return err
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		return changed(ctx, tx, now, d)
	})
}
