package health

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/kitchen"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// GetHealthProfile reads the page of the family.
func (s *Service) GetHealthProfile(ctx context.Context, req *healthv1.GetHealthProfileRequest) (*healthv1.GetHealthProfileResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	id := req.GetStudentId()
	if id == "" {
		// A student with a login opens her own page.
		if err := s.pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&id); errors.Is(err, pgx.ErrNoRows) {
			return nil, invalid("student_id")
		} else if err != nil {
			return nil, s.done("reading the profile", err)
		}
	}
	if !isUUID(id) {
		return nil, invalid("student_id")
	}
	out := &healthv1.GetHealthProfileResponse{}
	err = s.access(ctx, func(tx pgx.Tx) error {
		role, err := familyOf(ctx, tx, now, p, id)
		if err != nil {
			return err
		}
		if role == "" {
			return errDenied
		}
		x, err := load(ctx, tx, duty.DayOf(now), id)
		if err != nil {
			return err
		}
		k, err := consent.Read(ctx, tx, id, consent.Health)
		if err != nil {
			return err
		}
		hint, note := s.open(x.hint, id, FieldHint), s.open(x.note, id, FieldNote)
		out.Student, out.ConsentGiven, out.RowVersion = x.student(), x.consent, x.version
		out.Allergies, out.EmergencyHint, out.ParentsNote = x.allergies(), hint.proto(), note.proto()
		out.ConsentAt, out.ConsentByName = stamp(&k.GivenAt), k.GivenBy
		if !k.RevokedAt.IsZero() {
			out.ConsentAt, out.ConsentByName = stamp(&k.RevokedAt), k.RevokedBy
		}
		out.SafetyFlagOpen = x.flag
		if !x.flag && !x.consent {
			out.SafetyFlagClosedAt = stamp(x.flagClosed)
		}
		out.CanChange = role == asGuardian
		alone, from, err := decidesAlone(ctx, tx, now, id)
		if err != nil {
			return err
		}
		out.DecidesAlone, out.DecidesFromGrade = alone, int32(from)
		if role == asStudent {
			out.CanChange = alone
		}
		var account string
		if out.RevokedByStudent, account, err = revokedByStudent(ctx, tx, now, id, alone); err != nil {
			return err
		}
		if out.StudentReachable, err = reachable(ctx, tx, account); err != nil {
			return err
		}
		if out.DpoNames, err = dpoNames(ctx, tx, s.clock.Now()); err != nil {
			return err
		}
		return s.entry(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: role, Action: accesslog.Read, Student: id, Purpose: purposeProfile},
			map[string]opened{FieldHint: hint, FieldNote: note})
	})
	if errors.Is(err, errDenied) {
		return nil, s.refuse(ctx, p, id, fieldProfile, err)
	}
	if err != nil {
		return nil, s.done("reading the profile", err)
	}
	return out, nil
}

// dpoNames are the names of the active data protection officers, who alone read the log.
func dpoNames(ctx context.Context, db people.Querier, now time.Time) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY 1`, int32(authz.RoleDPOAuditor), now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// hersSQL is the condition that the last decision about the consent to the health data of student s, giving or revoking, was her own.
const hersSQL = `coalesce((SELECT coalesce(c.revoked_by, c.given_by) = s.user_id FROM consents c WHERE c.student_id = s.student_id AND c.purpose = 'HEALTH'
	ORDER BY c.revoked_at IS NULL DESC, c.given_at DESC, c.consent_id DESC LIMIT 1), false)`

// gradeSQL is the grade of student s on the day $1; between two school years her last one counts, -1 for a child who never had one.
const gradeSQL = `coalesce((SELECT grade FROM student_enrollments WHERE student_id = s.student_id AND lower(active_period) <= $1::date ORDER BY active_period DESC LIMIT 1), -1)`

// decidesAlone reports whether the student decides about her health data herself (REQ-CUST-GOV-004): from the grade the school sets, and below it when the last
// decision was her own, because a decision she made stays hers when the school raises the grade. It returns that grade too.
func decidesAlone(ctx context.Context, db people.Querier, now time.Time, studentID string) (bool, int, error) {
	from, err := settings.CoDecideGrade(ctx, db)
	if err != nil {
		return false, 0, err
	}
	var ok bool
	err = db.QueryRow(ctx, `SELECT coalesce((SELECT `+hersSQL+` OR `+gradeSQL+` >= $2 FROM students s WHERE s.student_id = $3::uuid), false)`,
		duty.DayOf(now).Format(time.DateOnly), from, studentID).Scan(&ok)
	return ok, from, err
}

// revokedByStudent reports whether the student ended the consent herself and is old enough to decide: then nobody else gives it again (Art. 16 ZGB,
// REQ-CUST-GOV-004). What a guardian revoked, either of them may give anew. account is her own, "" for none.
func revokedByStudent(ctx context.Context, db consent.DB, now time.Time, studentID string, alone bool) (revoked bool, account string, err error) {
	if err := db.QueryRow(ctx, `SELECT coalesce(user_id::text, '') FROM students WHERE student_id = $1::uuid`, studentID).Scan(&account); err != nil {
		return false, "", err
	}
	k, err := consent.Read(ctx, db, studentID, consent.Health)
	if err != nil {
		return false, "", err
	}
	return alone && account != "" && !k.RevokedAt.IsZero() && k.RevokedByID == account, account, nil
}

// change runs a change of a student's health data by her family, once per key: the rights first, then the student's row, which every change of her
// data takes and an import holds. A student below the co-deciding grade is refused like anybody else. A refusal is logged.
func (s *Service) change(ctx context.Context, key, method, studentID string, out proto.Message, do func(tx pgx.Tx, now time.Time, p session.Principal, role string) error) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	if !isUUID(studentID) {
		return invalid("student_id")
	}
	var role string
	err = s.command(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) (err error) {
		if role, err = familyOf(ctx, tx, now, p, studentID); err != nil {
			return err
		}
		may := role == asGuardian
		if role == asStudent {
			if may, _, err = decidesAlone(ctx, tx, now, studentID); err != nil {
				return err
			}
		}
		if !may {
			return errDenied
		}
		return nil
	}, func(tx pgx.Tx, now time.Time) error {
		if err := people.LockStudents(ctx, tx, []string{studentID}); err != nil {
			return err
		}
		return kitchen.Watch(ctx, tx, now, []string{studentID}, func() error { return do(tx, now, p, role) })
	})
	if errors.Is(err, errDenied) {
		return s.refuse(ctx, p, studentID, fieldProfile, err)
	}
	return s.done(method, err)
}

// GiveHealthConsent gives the consent; an open to-do of an earlier revocation closes with it.
func (s *Service) GiveHealthConsent(ctx context.Context, req *healthv1.GiveHealthConsentRequest) (*healthv1.GiveHealthConsentResponse, error) {
	out := &healthv1.GiveHealthConsentResponse{}
	id := req.GetStudentId()
	err := s.change(ctx, req.GetIdempotencyKey(), "GiveHealthConsent", id, out, func(tx pgx.Tx, now time.Time, p session.Principal, role string) error {
		alone, _, err := decidesAlone(ctx, tx, now, id)
		if err != nil {
			return err
		}
		hers, account, err := revokedByStudent(ctx, tx, now, id, alone)
		if err != nil {
			return err
		}
		if hers && role != asStudent {
			return status.Error(codes.FailedPrecondition, "student_revoked")
		}
		if err := consent.Give(ctx, tx, now, id, consent.Health, p.UserID); errors.Is(err, consent.ErrGiven) {
			return status.Error(codes.FailedPrecondition, "given")
		} else if err != nil {
			return err
		}
		closed := diet.CloseFlag(ctx, tx, now, id, p.UserID, true)
		if closed != nil && !errors.Is(closed, diet.ErrNoFlag) {
			return closed
		}
		if role != asStudent {
			if err := tellStudent(ctx, tx, now, p.UserID, id, account, KindConsentGiven); err != nil {
				return err
			}
		}
		if err := changed(ctx, tx, now, id, 0); err != nil {
			return err
		}
		e := accesslog.Entry{At: now, Actor: p.UserID, Role: role, Action: accesslog.Create, Student: id, Fields: []string{fieldConsent}, Purpose: purposeConsent}
		if _, err := accesslog.Append(ctx, tx, e); err != nil || closed != nil {
			return err
		}
		e.Action, e.Fields, e.Purpose = accesslog.Delete, []string{fieldFlag}, purposeNew
		_, err = accesslog.Append(ctx, tx, e)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeHealthConsent revokes the consent and deletes what it covered in the same transaction. Of a life-threatening allergy only that there is one
// stays, and every school admin is told to talk to the parents.
func (s *Service) RevokeHealthConsent(ctx context.Context, req *healthv1.RevokeHealthConsentRequest) (*healthv1.RevokeHealthConsentResponse, error) {
	out := &healthv1.RevokeHealthConsentResponse{}
	id := req.GetStudentId()
	err := s.change(ctx, req.GetIdempotencyKey(), "RevokeHealthConsent", id, out, func(tx pgx.Tx, now time.Time, p session.Principal, role string) error {
		x, err := load(ctx, tx, duty.DayOf(now), id)
		if err != nil {
			return err
		}
		if err := consent.Revoke(ctx, tx, now, id, consent.Health, p.UserID); errors.Is(err, consent.ErrNotGiven) {
			return status.Error(codes.FailedPrecondition, "not_given")
		} else if err != nil {
			return err
		}
		version, err := empty(ctx, tx, now, id, p.UserID)
		if err != nil {
			return err
		}
		stays := x.lifeThreatening()
		if stays {
			if err := diet.OpenFlag(ctx, tx, now, id, p.UserID); err != nil {
				return err
			}
			if err := tellFlagOpened(ctx, tx, now, p.UserID, id); err != nil {
				return err
			}
		}
		if role != asStudent {
			_, account, err := revokedByStudent(ctx, tx, now, id, false)
			if err != nil {
				return err
			}
			if err := tellStudent(ctx, tx, now, p.UserID, id, account, KindConsentRevoked); err != nil {
				return err
			}
		}
		if err := changed(ctx, tx, now, id, version); err != nil {
			return err
		}
		e := accesslog.Entry{At: now, Actor: p.UserID, Role: role, Action: accesslog.Delete, Student: id, Fields: append([]string{fieldConsent}, x.stored()...),
			Purpose: purposeRevoked}
		if _, err := accesslog.Append(ctx, tx, e); err != nil || !stays {
			return err
		}
		e.Action, e.Fields, e.Purpose = accesslog.Create, []string{fieldFlag}, purposeVital
		_, err = accesslog.Append(ctx, tx, e)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Withdraw ends the consent for the family while the feature is off, when no page of hers can (`schulkern withdraw-health-consent`): what it covered is deleted, and of a
// life-threatening allergy only that there is one stays, as in RevokeHealthConsent. by is the operator's name for the access log. consent.ErrNotGiven when none stands.
func Withdraw(ctx context.Context, tx pgx.Tx, now time.Time, studentID, by string) (flagged bool, err error) {
	if err := people.LockStudents(ctx, tx, []string{studentID}); err != nil {
		return false, err
	}
	before, err := kitchen.See(ctx, tx, now, studentID)
	if err != nil {
		return false, err
	}
	x, err := load(ctx, tx, duty.DayOf(now), studentID)
	if err != nil {
		return false, err
	}
	if err := consent.Revoke(ctx, tx, now, studentID, consent.Health, ""); err != nil {
		return false, err
	}
	version, err := empty(ctx, tx, now, studentID, "")
	if err != nil {
		return false, err
	}
	e := accesslog.Entry{At: now, Role: "SYSTEM", Action: accesslog.Delete, Student: studentID, Fields: append([]string{fieldConsent}, x.stored()...), Purpose: purposeForFamily, Reason: by}
	if err := changed(ctx, tx, now, studentID, version); err != nil {
		return false, err
	}
	if _, err := accesslog.Append(ctx, tx, e); err != nil {
		return false, err
	}
	if !x.lifeThreatening() {
		return false, before.Tell(ctx, tx, now)
	}
	if err := diet.OpenFlag(ctx, tx, now, studentID, ""); err != nil {
		return false, err
	}
	if err := before.Tell(ctx, tx, now); err != nil {
		return false, err
	}
	e.Action, e.Fields, e.Purpose, e.Reason = accesslog.Create, []string{fieldFlag}, purposeVital, ""
	_, err = accesslog.Append(ctx, tx, e)
	return true, err
}

// reachable reports whether an account can sign in: a notice to any other one is read by nobody.
func reachable(ctx context.Context, tx pgx.Tx, account string) (ok bool, err error) {
	if account == "" {
		return false, nil
	}
	err = tx.QueryRow(ctx, `SELECT status = 'ACTIVE' FROM users WHERE user_id = $1::uuid`, account).Scan(&ok)
	return ok, err
}

// AskForHealthConsent asks the student for the consent she revoked herself: the way forward of a guardian who may not give it.
func (s *Service) AskForHealthConsent(ctx context.Context, req *healthv1.AskForHealthConsentRequest) (*healthv1.AskForHealthConsentResponse, error) {
	out := &healthv1.AskForHealthConsentResponse{}
	id := req.GetStudentId()
	err := s.change(ctx, req.GetIdempotencyKey(), "AskForHealthConsent", id, out, func(tx pgx.Tx, now time.Time, p session.Principal, role string) error {
		if role != asGuardian {
			return errDenied
		}
		alone, _, err := decidesAlone(ctx, tx, now, id)
		if err != nil {
			return err
		}
		hers, account, err := revokedByStudent(ctx, tx, now, id, alone)
		if err != nil {
			return err
		}
		if !hers {
			return status.Error(codes.FailedPrecondition, "not_revoked_by_student")
		}
		if ok, err := reachable(ctx, tx, account); err != nil {
			return err
		} else if !ok {
			return status.Error(codes.FailedPrecondition, "student_account")
		}
		var asked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND actor_user_id = $3::uuid AND created_at > $4)`,
			account, KindConsentAsked, p.UserID, now.Add(-24*time.Hour)).Scan(&asked); err != nil || asked {
			return err
		}
		return tellStudent(ctx, tx, now, p.UserID, id, account, KindConsentAsked)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// erase deletes the health data of a student: the sealed fields and the allergies.
func erase(ctx context.Context, tx pgx.Tx, studentID string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM student_health_profiles WHERE student_id = $1::uuid`, studentID); err != nil {
		return err
	}
	return diet.Clear(ctx, tx, studentID)
}

// empty deletes what the fields and the allergies held and keeps the row with its next version: a form that somebody opened before the revocation is
// stale also after a new consent. It returns the version, 0 for a student who never had a row.
func empty(ctx context.Context, tx pgx.Tx, now time.Time, studentID, userID string) (int64, error) {
	var version int64
	err := tx.QueryRow(ctx, `UPDATE student_health_profiles SET emergency_hint_sealed = NULL, parents_note_sealed = NULL, updated_by = NULLIF($2, '')::uuid, updated_at = $3,
		row_version = row_version + 1 WHERE student_id = $1::uuid RETURNING row_version`, studentID, userID, now).Scan(&version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	return version, diet.Clear(ctx, tx, studentID)
}

// stored names the fields that hold something.
func (x record) stored() []string {
	var out []string
	if len(x.tags) > 0 {
		out = append(out, fieldAllergies)
	}
	if x.hint != nil {
		out = append(out, FieldHint)
	}
	if x.note != nil {
		out = append(out, FieldNote)
	}
	return out
}

func parseAllergies(list []*healthv1.Allergy) ([]diet.Tag, bool) {
	seen := map[healthv1.Allergen]bool{}
	var out []diet.Tag
	for _, a := range list {
		if a.GetAllergen() < 1 || a.GetAllergen() > healthv1.Allergen(diet.Groups) || seen[a.GetAllergen()] {
			return nil, false
		}
		seen[a.GetAllergen()] = true
		out = append(out, diet.Tag{Allergen: diet.Allergen(a.GetAllergen()), LifeThreatening: a.GetLifeThreatening()})
	}
	slices.SortFunc(out, func(a, b diet.Tag) int { return int(a.Allergen) - int(b.Allergen) })
	return out, true
}

// seal returns the sealed value of a field, nil for an empty text.
func (s *Service) seal(studentID, field, text string) ([]byte, error) {
	if text == "" {
		return nil, nil
	}
	return s.keys.Seal([]byte(text), crypto.AAD(studentID, field))
}

// SaveHealthData saves the allergies, the hint and the note.
func (s *Service) SaveHealthData(ctx context.Context, req *healthv1.SaveHealthDataRequest) (*healthv1.SaveHealthDataResponse, error) {
	tags, ok := parseAllergies(req.GetAllergies())
	if !ok {
		return nil, invalid("allergies")
	}
	texts := map[string]string{FieldHint: strings.TrimSpace(req.GetEmergencyHint()), FieldNote: strings.TrimSpace(req.GetParentsNote())}
	if utf8.RuneCountInString(texts[FieldHint]) > MaxHint {
		return nil, invalid(FieldHint)
	}
	if utf8.RuneCountInString(texts[FieldNote]) > MaxNote {
		return nil, invalid(FieldNote)
	}
	out := &healthv1.SaveHealthDataResponse{}
	id := req.GetStudentId()
	err := s.change(ctx, req.GetIdempotencyKey(), "SaveHealthData", id, out, func(tx pgx.Tx, now time.Time, p session.Principal, role string) error {
		x, err := load(ctx, tx, duty.DayOf(now), id)
		if err != nil {
			return err
		}
		if !x.consent {
			return status.Error(codes.FailedPrecondition, "no_consent")
		}
		if x.version != req.GetRowVersion() {
			return status.Error(codes.Aborted, "stale")
		}
		before := map[string]opened{FieldHint: s.open(x.hint, id, FieldHint), FieldNote: s.open(x.note, id, FieldNote)}
		written := map[accesslog.Action][]string{}
		switch {
		case slices.Equal(x.tags, tags):
		case len(tags) == 0:
			written[accesslog.Delete] = append(written[accesslog.Delete], fieldAllergies)
		case len(x.tags) > 0:
			written[accesslog.Update] = append(written[accesslog.Update], fieldAllergies)
		default:
			written[accesslog.Create] = append(written[accesslog.Create], fieldAllergies)
		}
		for _, name := range []string{FieldHint, FieldNote} {
			switch b := before[name]; {
			case b.failure != nil && !b.givenUp():
				return status.Error(codes.FailedPrecondition, "unreadable")
			case b.text == texts[name] && !b.givenUp():
			case texts[name] == "":
				written[accesslog.Delete] = append(written[accesslog.Delete], name)
			case b.stored:
				written[accesslog.Update] = append(written[accesslog.Update], name)
			default:
				written[accesslog.Create] = append(written[accesslog.Create], name)
			}
		}
		hint, err := s.seal(id, FieldHint, texts[FieldHint])
		if err != nil {
			return err
		}
		note, err := s.seal(id, FieldNote, texts[FieldNote])
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO student_health_profiles (student_id, emergency_hint_sealed, parents_note_sealed, updated_by, updated_at)
			VALUES ($1::uuid, $2, $3, $4::uuid, $5)
			ON CONFLICT (student_id) DO UPDATE SET emergency_hint_sealed = EXCLUDED.emergency_hint_sealed, parents_note_sealed = EXCLUDED.parents_note_sealed,
			       updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at, row_version = student_health_profiles.row_version + 1
			RETURNING row_version`, id, hint, note, p.UserID, now).Scan(&out.RowVersion); err != nil {
			return err
		}
		out.SavedAt = timestamppb.New(now)
		if err := diet.Replace(ctx, tx, now, id, tags); err != nil {
			return err
		}
		if err := changed(ctx, tx, now, id, out.RowVersion); err != nil {
			return err
		}
		for _, action := range []accesslog.Action{accesslog.Create, accesslog.Update, accesslog.Delete} {
			if len(written[action]) == 0 {
				continue
			}
			if _, err := accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: role, Action: action, Student: id, Fields: written[action],
				Purpose: purposeProfile}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
