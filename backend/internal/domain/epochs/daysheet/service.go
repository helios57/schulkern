package daysheet

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func localDate(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// facts are the relations that let a teacher mark students, by the student: she teaches her in the epoch (taughtSQL), acts as her coach on
// the day, also as a coach's deputy (authz.Relations.CoachOf), or the staff plan that holds on the day has her at the student's site and level on
// any weekday (onsite.PlacesOf). That last one never holds for an own child, about whom she knows what a guardian does (people.OwnChildren).
func (s *Service) facts(ctx context.Context, db catalog.DB, now time.Time, day time.Time, user string) (map[string]authz.NotThereFacts, error) {
	r := &reader{ctx: ctx, db: db}
	teaches := map[string]bool{}
	for _, id := range rows(r, `
		SELECT DISTINCT x.student_id::text FROM (`+taughtSQL+`) x WHERE x.user_id = $2::uuid`,
		func(row pgx.CollectableRow) (id string, err error) { return id, row.Scan(&id) }, dateText(day), user) {
		teaches[id] = true
	}
	if r.err != nil {
		return nil, r.err
	}
	// Whoever stands in for a lesson of the day marks its children on that day (REQ-CUST-GOV-102).
	instead, err := s.duty.StandsInLesson(ctx, db, day, user)
	if err != nil {
		return nil, err
	}
	coaches, err := coached(ctx, db, day, user)
	if err != nil {
		return nil, err
	}
	here, _, err := people.WhoIsHere(ctx, db, duty.DayOf(now))
	if err != nil {
		return nil, err
	}
	places, err := onsite.PlacesOf(ctx, db, day, user)
	if err != nil {
		return nil, err
	}
	own, err := people.OwnChildren(ctx, db, duty.DayOf(now), user)
	if err != nil {
		return nil, err
	}
	out := map[string]authz.NotThereFacts{}
	for _, x := range here {
		out[x.ID] = authz.NotThereFacts{OwnPlace: !own[x.ID] && slices.ContainsFunc(places, func(at onsite.PlannedAt) bool {
			return at.SiteID == x.SiteID && (at.LevelID == "" || at.LevelID == x.LevelID)
		})}
	}
	for _, id := range instead {
		teaches[id] = true
	}
	for id := range teaches {
		f := out[id]
		f.Teaches = true
		out[id] = f
	}
	for id := range coaches {
		f := out[id]
		f.Coaches = true
		out[id] = f
	}
	return out, nil
}

// coached are the students she acts as coach for on the day.
func coached(ctx context.Context, db catalog.DB, day time.Time, user string) (map[string]bool, error) {
	rel, err := people.CoachRelations(ctx, db, day, user)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id := range rel.Coachees {
		if rel.CoachOf(id) {
			out[id] = true
		}
	}
	return out, nil
}

// GetDaySheet reads the screen *Tagblatt*. See the contract in daysheet.proto.
func (s *Service) GetDaySheet(ctx context.Context, req *epochsv1.GetDaySheetRequest) (*epochsv1.GetDaySheetResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := readers(p); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	v, found, err := s.resolve(ctx, s.db, now, req.GetEpochId(), req.GetDate(), req.GetWeekday(), req.GetGridId(), p.UserID)
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	out := &epochsv1.GetDaySheetResponse{}
	if !found {
		return out, nil
	}
	if err := v.load(ctx, s.db, now); err != nil {
		return nil, s.done("reading the sheet", err)
	}
	var known map[string]authz.NotThereFacts
	if p.Roles&authz.Office == 0 {
		if known, err = s.facts(ctx, s.db, now, v.refDay(now), p.UserID); err != nil {
			return nil, s.done("reading the relations", err)
		}
	}
	for _, e := range v.epochs {
		out.Epochs = append(out.Epochs, catalog.EpochProto(e, now))
	}
	out.Epoch, out.Weekday, out.GridId = catalog.EpochProto(v.epoch, now), int32(v.weekday), v.grid.ID
	if !v.date.IsZero() {
		out.Date = localDate(v.date)
	}
	if len(v.grids) > 1 {
		for _, g := range v.grids {
			out.Grids = append(out.Grids, &epochsv1.GridOption{Id: g.ID, Name: g.Name})
		}
	}
	for _, w := range v.windows {
		out.Windows = append(out.Windows, &epochsv1.DaySheetWindow{Id: w.ID, Position: int32(w.Position), Number: int32(w.Number), StartsAt: w.Start, EndsAt: w.End, Fixed: w.Fixed, Label: w.Label})
	}
	for _, person := range v.people {
		if person.Staff {
			continue
		}
		st := &epochsv1.DaySheetStudent{StudentId: person.ID, Name: person.Name, ClassName: person.Class,
			CanMark: authz.MarksNotThere(authz.Subject{UserID: p.UserID, Roles: p.Roles}, known[person.ID])}
		for _, w := range v.windows {
			for _, c := range person.Cells[w.ID] {
				st.Cells = append(st.Cells, &epochsv1.DaySheetCell{WindowId: w.ID, Title: c.Title, Times: c.Times, Trial: c.Trial, Colour: c.Colour})
			}
		}
		out.Students = append(out.Students, st)
	}
	if out.Absent, err = s.absent(ctx, v.date, out.Students); err != nil {
		return nil, s.done("reading the absences", err)
	}
	return out, nil
}

// absent are the students of the sheet who are reported absent on the date.
func (s *Service) absent(ctx context.Context, date time.Time, students []*epochsv1.DaySheetStudent) ([]*epochsv1.DaySheetAbsent, error) {
	if date.IsZero() {
		return nil, nil
	}
	ids := make([]string, 0, len(students))
	for _, st := range students {
		ids = append(ids, st.StudentId)
	}
	days, err := s.presence.On(ctx, s.db, date, ids)
	if err != nil {
		return nil, err
	}
	var out []*epochsv1.DaySheetAbsent
	for _, st := range students {
		d := days[st.StudentId]
		morning, afternoon := d.Morning.Why == presence.Absent, d.Afternoon.Why == presence.Absent
		if morning || afternoon {
			out = append(out, &epochsv1.DaySheetAbsent{StudentId: st.StudentId, Name: st.Name, ClassName: st.ClassName, Morning: morning, Afternoon: afternoon})
		}
	}
	return out, nil
}

// GetDaySheetPdf is the day sheet as an A4 PDF in the language of the reader. See the contract in daysheet.proto.
func (s *Service) GetDaySheetPdf(ctx context.Context, req *epochsv1.GetDaySheetPdfRequest) (*epochsv1.GetDaySheetPdfResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := readers(p); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	v, found, err := s.resolve(ctx, s.db, now, req.GetEpochId(), req.GetDate(), req.GetWeekday(), req.GetGridId(), p.UserID)
	if err == nil && !found {
		err = status.Error(codes.NotFound, "epoch")
	}
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	var m marks
	if !v.date.IsZero() {
		if m, err = marksOf(ctx, s.db, v.date); err != nil {
			return nil, s.done("reading the marks", err)
		}
	}
	if err := v.load(ctx, s.db, now); err != nil {
		return nil, s.done("reading the sheet", err)
	}
	pc, err := printouts.LoadContext(ctx, s.db, p.UserID, now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	data, err := printouts.DaySheet(pc, v.sheet(m))
	if err != nil {
		return nil, s.done("writing the PDF", err)
	}
	if len(data) > maxFile {
		return nil, status.Error(codes.FailedPrecondition, "too_large")
	}
	name := "tagblatt-epoche-" + strconv.Itoa(v.epoch.Number) + "-" + []string{"", "mo", "di", "mi", "do", "fr"}[v.weekday]
	if !v.date.IsZero() {
		name += "-" + dateText(v.date)
	}
	return &epochsv1.GetDaySheetPdfResponse{File: &epochsv1.ExportFile{FileName: name + ".pdf", ContentType: "application/pdf", Data: data, Rows: int32(len(v.people))}}, nil
}

// ListNotThere lists the marks of a date. See the contract in daysheet.proto.
func (s *Service) ListNotThere(ctx context.Context, req *epochsv1.ListNotThereRequest) (*epochsv1.ListNotThereResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := readers(p); err != nil {
		return nil, err
	}
	day, ok := dayOf(req.GetDate())
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "date")
	}
	if _, err := inEpoch(ctx, s.db, day); err != nil {
		return nil, s.done("checking the date", err)
	}
	list, err := marksList(ctx, s.db, day, "", "")
	if err != nil {
		return nil, s.done("listing the marks", err)
	}
	return &epochsv1.ListNotThereResponse{Marks: list}, nil
}

// inEpoch is the epoch of a day of a school week; FAILED_PRECONDITION "weekend" and "outside_epoch" otherwise.
func inEpoch(ctx context.Context, db catalog.DB, day time.Time) (catalog.Epoch, error) {
	if weekdayOf(day) > 5 {
		return catalog.Epoch{}, status.Error(codes.FailedPrecondition, "weekend")
	}
	e, ok, err := epochOnDay(ctx, db, day)
	if err == nil && !ok {
		err = status.Error(codes.FailedPrecondition, "outside_epoch")
	}
	return e, err
}

// marksList reads the marks of a day, of one student and window when named, by window position, class and name.
func marksList(ctx context.Context, db catalog.DB, day time.Time, student, window string) ([]*epochsv1.NotThereMark, error) {
	r := &reader{ctx: ctx, db: db}
	list := rows(r, `
		SELECT m.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''), m.window_id::text, w.position, window_number(w.grid_id, w.weekday, w.position),
		       coalesce(u.first_name || ' ' || u.last_name, ''), m.marked_at
		FROM not_there_marks m
		JOIN students st ON st.student_id = m.student_id
		JOIN time_windows w ON w.time_window_id = m.window_id
		LEFT JOIN student_enrollments se ON se.student_id = m.student_id AND se.active_period @> m.day
		LEFT JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN users u ON u.user_id = m.marked_by
		WHERE m.day = $1::date AND ($2 = '' OR m.student_id = $2::uuid) AND ($3 = '' OR m.window_id = $3::uuid)
		ORDER BY w.position, c.name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", m.student_id`,
		func(row pgx.CollectableRow) (*epochsv1.NotThereMark, error) {
			m := &epochsv1.NotThereMark{}
			var at time.Time
			err := row.Scan(&m.StudentId, &m.StudentName, &m.ClassName, &m.WindowId, &m.Position, &m.Number, &m.MarkedByName, &at)
			m.MarkedAt = timestamppb.New(at)
			return m, err
		}, dateText(day), student, window)
	return list, r.err
}

// command runs do once per idempotency key in one transaction and stores the answer.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message, do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	return catalog.Retried(func() error {
		proto.Reset(out)
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
				return err
			}
			var stored []byte
			var owner, storedMethod string
			err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
				Scan(&stored, &owner, &storedMethod)
			if err == nil {
				if owner != p.UserID || storedMethod != method {
					return status.Error(codes.InvalidArgument, "idempotency_key")
				}
				return proto.Unmarshal(stored, out)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err := do(tx, now); err != nil {
				return err
			}
			if err := people.AskAgain(ctx, tx); err != nil {
				return err
			}
			response, err := proto.Marshal(out)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5)`,
				key, p.UserID, method, response, now)
			return err
		})
	})
}

// target is what a mark names, checked: the date inside an epoch, the student enrolled that day and the caller's right to mark her.
func (s *Service) target(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, studentID string, date *commonv1.LocalDate, windowID string) (day time.Time, epochID string, err error) {
	if !isUUID(studentID) {
		return day, "", status.Error(codes.InvalidArgument, "student_id")
	}
	if !isUUID(windowID) {
		return day, "", status.Error(codes.InvalidArgument, "window_id")
	}
	day, ok := dayOf(date)
	if !ok {
		return day, "", status.Error(codes.InvalidArgument, "date")
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionNotThere) {
		return day, "", status.Error(codes.PermissionDenied, "daysheet")
	}
	e, err := inEpoch(ctx, tx, day)
	if err != nil {
		return day, "", err
	}
	// The relationship comes before anything that tells whether the student exists or is enrolled: a teacher without one learns nothing.
	var known map[string]authz.NotThereFacts
	if p.Roles&authz.Office == 0 {
		if known, err = s.facts(ctx, tx, now, day, p.UserID); err != nil {
			return day, "", err
		}
	}
	if !authz.MarksNotThere(authz.Subject{UserID: p.UserID, Roles: p.Roles}, known[strings.ToLower(studentID)]) {
		return day, "", status.Error(codes.PermissionDenied, "student")
	}
	var enrolled bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date)`,
		studentID, dateText(day)).Scan(&enrolled); err != nil {
		return day, "", err
	}
	if !enrolled {
		return day, "", status.Error(codes.NotFound, "student")
	}
	var weekday int
	var fixed, ownGrid bool
	err = tx.QueryRow(ctx, `
		SELECT weekday, kind = 'FIXED', grid_id = student_week_grid_id($2::uuid, $3::date) FROM time_windows WHERE time_window_id = $1::uuid`,
		windowID, studentID, dateText(day)).Scan(&weekday, &fixed, &ownGrid)
	if errors.Is(err, pgx.ErrNoRows) {
		return day, "", status.Error(codes.NotFound, "window")
	}
	if err != nil {
		return day, "", err
	}
	if weekday != weekdayOf(day) {
		return day, "", status.Error(codes.FailedPrecondition, "window_day")
	}
	if fixed {
		return day, "", status.Error(codes.FailedPrecondition, "fixed_block")
	}
	// The window is one of the student's own time grid.
	if !ownGrid {
		return day, "", status.Error(codes.FailedPrecondition, "window_grid")
	}
	return day, e.ID, nil
}

// changed tells the open screens of the office and the teachers that the marks of a day changed: the date only.
func changed(ctx context.Context, tx pgx.Tx, now, day time.Time, epoch string) error {
	payload, err := proto.Marshal(&epochsv1.NotThereChanged{Date: dateText(day)})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeTeachers}, Type: EventType,
		EntityID: epoch, RowVersion: now.UnixMicro(), Payload: payload})
}

// SetNotThere marks a student *nicht da*. See the contract in daysheet.proto.
func (s *Service) SetNotThere(ctx context.Context, req *epochsv1.SetNotThereRequest) (*epochsv1.SetNotThereResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SetNotThereResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetNotThere", out, func(tx pgx.Tx, now time.Time) error {
		day, epoch, err := s.target(ctx, tx, now, p, req.GetStudentId(), req.GetDate(), req.GetWindowId())
		if err != nil {
			return err
		}
		// DO UPDATE takes the row's lock whether it is new or there already, so a removal at the same moment waits for this
		// transaction and the mark read back below exists.
		var inserted bool
		err = tx.QueryRow(ctx, `
			INSERT INTO not_there_marks (student_id, day, window_id, marked_by, marked_at) VALUES ($1::uuid, $2::date, $3::uuid, $4::uuid, $5)
			ON CONFLICT (student_id, day, window_id) DO UPDATE SET student_id = not_there_marks.student_id
			RETURNING xmax = 0`, req.GetStudentId(), dateText(day), req.GetWindowId(), p.UserID, now).Scan(&inserted)
		if err != nil {
			return err
		}
		if inserted {
			if err := changed(ctx, tx, now, day, epoch); err != nil {
				return err
			}
		}
		list, err := marksList(ctx, tx, day, req.GetStudentId(), req.GetWindowId())
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return status.Error(codes.Aborted, "mark_gone")
		}
		out.Mark = list[0]
		return nil
	})
	if err != nil {
		return nil, s.done("marking the student", err)
	}
	return out, nil
}

// ClearNotThere removes a mark. See the contract in daysheet.proto.
func (s *Service) ClearNotThere(ctx context.Context, req *epochsv1.ClearNotThereRequest) (*epochsv1.ClearNotThereResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ClearNotThereResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ClearNotThere", out, func(tx pgx.Tx, now time.Time) error {
		day, epoch, err := s.target(ctx, tx, now, p, req.GetStudentId(), req.GetDate(), req.GetWindowId())
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM not_there_marks WHERE student_id = $1::uuid AND day = $2::date AND window_id = $3::uuid`,
			req.GetStudentId(), dateText(day), req.GetWindowId())
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return changed(ctx, tx, now, day, epoch)
	})
	if err != nil {
		return nil, s.done("removing the mark", err)
	}
	return out, nil
}
