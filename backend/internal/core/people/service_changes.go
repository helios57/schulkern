package people

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/kitchen"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The RPCs of slice 1A.2: corrections, guardian links and rights, account locks (UJ-17.S5, S6, S8,
// S49, S10, E1). Each runs once per idempotency key, audits in its own transaction and announces
// the change live: to the office's pages (scope office) and, for a guardian's link or a child's
// master data, to the start pages of the guardians concerned (ChildrenChanged, their own scope).

// ChildrenEventType is the type of the live event of a change to a guardian's children.
var ChildrenEventType = string((&corev1.ChildrenChanged{}).ProtoReflect().Descriptor().FullName())

// errLinked: the guardian is linked to the student already.
var errLinked = errors.New("people: linked already")

func actorOf(p session.Principal) Actor { return Actor{UserID: p.UserID, Roles: p.Roles} }

func flagsOf(f *corev1.GuardianFlags) Flags {
	return Flags{Custody: f.GetCustody(), AcademicView: f.GetAcademicView(), Billing: f.GetBilling(), Pickup: f.GetPickup(),
		ConsentAuthority: f.GetConsentAuthority(), InfoOnly: f.GetInfoOnly()}
}

// childrenChanged tells the guardians' open start pages that something about their children
// changed (each guardian's own scope; no content).
func childrenChanged(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, guardianUserIDs ...string) error {
	if len(guardianUserIDs) == 0 {
		return nil
	}
	payload, err := proto.Marshal(&corev1.ChildrenChanged{})
	if err != nil {
		return err
	}
	scopes := make([]string, len(guardianUserIDs))
	for i, id := range guardianUserIDs {
		scopes[i] = events.UserScope(id)
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: ChildrenEventType, EntityID: studentID, RowVersion: 1, Payload: payload})
}

// requireAdmin refuses a command of the row "guardian links and flags, account locks" for anyone
// but the school admin (the RPC rule says the same; this guards a call from inside the package).
func requireAdmin(p session.Principal) error {
	if !authz.Allow(subject(p), authz.ActionStaffAndLinks) {
		return status.Error(codes.PermissionDenied, "only the school admin")
	}
	return nil
}

// UpdateStudent changes a student's master data; a changed imported field is a local correction
// with a reason. The open pages follow live; nobody is told personally (PROFILES §3).
func (s *Service) UpdateStudent(ctx context.Context, req *corev1.UpdateStudentRequest) (*corev1.UpdateStudentResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.checkDomain(req.GetEmail()); err != nil {
		return nil, err
	}
	var birth *time.Time
	if d := req.GetBirthDate(); d != nil {
		t, ok := localDate(d)
		if !ok {
			return nil, status.Error(codes.InvalidArgument, "birth_date")
		}
		birth = &t
	}
	facts := ReportFactsChange{}
	if f := req.GetReportFacts(); f != nil {
		facts.FirstName = f.FirstName
		if none := ""; f.GetNoEnteredOn() {
			facts.EnteredOn = &none
		}
	}
	if d := req.GetReportFacts().GetEnteredOn(); d != nil {
		t, ok := localDate(d)
		if !ok {
			return nil, status.Error(codes.InvalidArgument, FieldEnteredOn)
		}
		day := t.Format(time.DateOnly)
		facts.EnteredOn = &day
	}
	out := &corev1.UpdateStudentResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "UpdateStudent", out, func(tx pgx.Tx, now time.Time) error {
		texts, err := ReportTexts(ctx, tx, req.GetId())
		if err != nil {
			return err
		}
		seen, err := kitchen.See(ctx, tx, now, req.GetId())
		if err != nil {
			return err
		}
		changed, err := UpdateStudent(ctx, tx, now, actorOf(p), req.GetId(), StudentChange{
			FirstName: req.GetFirstName(), LastName: req.GetLastName(), BirthDate: birth, Email: req.GetEmail(),
			Locale: i18n.Locale(req.GetLocale()), Reasons: req.GetReasons(),
		})
		if err != nil {
			return err
		}
		// The statistics are the school's own (slice 1A.10): no reason, one audit row naming the
		// changed fields, the AHV number only as changed. Only the office sees them.
		statsChanged := false
		if st := req.GetStatistics(); st != nil {
			next := statisticsOf(st)
			next.KeepAHV = p.ViaAPIKey()
			before, after, did, err := SetStatistics(ctx, tx, s.keys, req.GetId(), next)
			if err != nil {
				return err
			}
			if did {
				statsChanged = true
				if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.StatisticsChanged,
					SubjectKind: audit.KindStudent, SubjectID: req.GetId(), Field: "statistics", Before: before, After: after}); err != nil {
					return err
				}
			}
		}
		if req.GetReportFacts() != nil {
			did, err := SetReportFacts(ctx, tx, now, s.today(), actorOf(p), req.GetId(), facts)
			if err != nil {
				return err
			}
			statsChanged = statsChanged || did
		}
		if req.Mobile != nil {
			did, err := SetMobile(ctx, tx, now, actorOf(p), req.GetId(), req.GetMobile())
			if err != nil {
				return err
			}
			statsChanged = statsChanged || did
		}
		if err := s.hooks.ReportTextsChanged(ctx, tx, now, texts); err != nil {
			return err
		}
		if err := seen.Tell(ctx, tx, now); err != nil {
			return err
		}
		switch {
		case changed:
			return s.studentChanged(ctx, tx, now, req.GetId())
		case statsChanged:
			if err := touchStudent(ctx, tx, now, req.GetId()); err != nil {
				return err
			}
			return changedPerson(ctx, tx, now, req.GetId())
		}
		return nil
	})
	if err != nil {
		return nil, s.commandError(err, "changing a student")
	}
	return out, nil
}

// RemoveCorrection gives a corrected field the source's value again.
func (s *Service) RemoveCorrection(ctx context.Context, req *corev1.RemoveCorrectionRequest) (*corev1.RemoveCorrectionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.RemoveCorrectionResponse{}
	var facts []string
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemoveCorrection", out, func(tx pgx.Tx, now time.Time) error {
		if f := req.GetField(); f == FieldGrade || f == FieldClass {
			c, same, err := uncorrected(ctx, tx, s.today(), req.GetId(), f)
			if err != nil {
				return err
			}
			if same {
				// The source has caught up with the office: only the correction goes, her enrolment stays and nobody is told.
				if err := dropCorrection(ctx, tx, now, actorOf(p), req.GetId(), f); err != nil {
					return err
				}
				return s.studentChanged(ctx, tx, now, req.GetId())
			}
			facts, _, err = s.changeClass(ctx, tx, now, actorOf(p), req.GetId(), c)
			return err
		}
		texts, err := ReportTexts(ctx, tx, req.GetId())
		if err != nil {
			return err
		}
		seen, err := kitchen.See(ctx, tx, now, req.GetId())
		if err != nil {
			return err
		}
		if err := RemoveCorrection(ctx, tx, now, actorOf(p), req.GetId(), req.GetField()); err != nil {
			return err
		}
		if err := s.hooks.ReportTextsChanged(ctx, tx, now, texts); err != nil {
			return err
		}
		if err := seen.Tell(ctx, tx, now); err != nil {
			return err
		}
		return s.studentChanged(ctx, tx, now, req.GetId())
	})
	if err != nil {
		return nil, s.commandError(err, "removing a correction")
	}
	if len(facts) > 0 {
		s.facts(facts...)
		s.wake()
	}
	return out, nil
}

// studentChanged announces a change of a student's record to the office and her guardians.
func (s *Service) studentChanged(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	guardians, err := guardianUsers(ctx, tx, s.today(), id)
	if err != nil {
		return err
	}
	if err := childrenChanged(ctx, tx, now, id, guardians...); err != nil {
		return err
	}
	if err := s.hooks.PeopleChanged(ctx, tx, now, id); err != nil {
		return err
	}
	return changed(ctx, tx, now, id)
}

// LinkGuardian links a guardian with the given rights; a known email is linked, not duplicated.
func (s *Service) LinkGuardian(ctx context.Context, req *corev1.LinkGuardianRequest) (*corev1.LinkGuardianResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	if err := s.checkDomain(req.GetEmail()); err != nil {
		return nil, err
	}
	span, err := spanOf(req.GetValidFrom(), req.GetValidUntil())
	if err != nil {
		return nil, err
	}
	var linkedUser string
	out := &corev1.LinkGuardianResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "LinkGuardian", out, func(tx pgx.Tx, now time.Time) error {
		var locale string
		if !isUUID(req.GetStudentId()) || tx.QueryRow(ctx, `SELECT preferred_locale FROM students WHERE student_id = $1::uuid`,
			req.GetStudentId()).Scan(&locale) != nil {
			return ErrNotFound
		}
		if !req.GetRestrictedPersonConfirmed() {
			if may, err := mayBeRestricted(ctx, tx, s.today(), p.UserID, req.GetFirstName(), req.GetLastName(), req.GetEmail()); err != nil {
				return err
			} else if may {
				return errRestrictedPerson
			}
		}
		flags := flagsOf(req.GetFlags())
		guardianID, created, linked, err := LinkGuardian(ctx, tx, now, s.today(), req.GetStudentId(), NewGuardian{
			FirstName: req.GetFirstName(), LastName: req.GetLastName(), Email: req.GetEmail(), Locale: i18n.Locale(locale),
			Flags: flags, CreatedBy: p.UserID, Span: span,
		})
		if err != nil {
			return err
		}
		if !linked {
			return errLinked
		}
		if created {
			if err := auditCreated(ctx, tx, now, p.UserID, p.Roles, audit.KindGuardian, guardianID, ""); err != nil {
				return err
			}
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{
			ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.GuardianLinked, SubjectKind: audit.KindGuardian, SubjectID: guardianID,
			RelatedID: req.GetStudentId(), Field: "flags", After: rightsText(link{flags: flags, from: span.From, until: span.Until}, s.today()),
		}); err != nil {
			return err
		}
		var userID string
		if err := tx.QueryRow(ctx, `SELECT user_id::text FROM guardians WHERE guardian_id = $1::uuid`, guardianID).Scan(&userID); err != nil {
			return err
		}
		out.GuardianId = guardianID
		linkedUser = userID
		// She alone is told, about her own access; an account not yet invited is not.
		if err := s.tellGuardian(ctx, tx, now, p, notify.KindGuardianLinked, userID, req.GetStudentId(), notify.Params{
			After: strings.Join(flags.Names(), ","), From: s.later(span.From), Until: lastDayOf(span.Until),
		}); err != nil {
			return err
		}
		if err := childrenChanged(ctx, tx, now, req.GetStudentId(), userID); err != nil {
			return err
		}
		if err := s.hooks.PeopleChanged(ctx, tx, now, req.GetStudentId(), guardianID); err != nil {
			return err
		}
		if req.GetInvite() {
			// An account that is in use already is left as it is.
			wave, _, err := Invite(ctx, tx, now, s.today(), actorOf(p), []string{guardianID})
			if err != nil {
				return err
			}
			out.Invited = wave.Sent > 0
		}
		if err := pickupChanged(ctx, tx, now); err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetStudentId())
	})
	if err != nil {
		return nil, s.commandError(err, "linking a guardian")
	}
	s.facts(linkedUser)
	s.wake()
	return out, nil
}

// SetGuardianFlags sets a guardian's rights for a student. The guardian's open pages follow live.
func (s *Service) SetGuardianFlags(ctx context.Context, req *corev1.SetGuardianFlagsRequest) (*corev1.SetGuardianFlagsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	span, err := spanOf(req.GetValidFrom(), req.GetValidUntil())
	if err != nil {
		return nil, err
	}
	span.Reason = req.GetReason()
	var affected string
	out := &corev1.SetGuardianFlagsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetGuardianFlags", out, func(tx pgx.Tx, now time.Time) error {
		c, err := SetRights(ctx, tx, now, s.today(), actorOf(p), req.GetStudentId(), req.GetGuardianId(), Rights{
			Flags: flagsOf(req.GetFlags()), Informed: req.GetInformed(), Span: span, Version: req.GetRowVersion(),
		})
		if err != nil || c == nil {
			return err
		}
		affected = c.UserID
		// UJ-17.S8, UJ-10.S3: the guardian alone is told, with her rights before and after, never the reason; the child's other
		// guardians are not.
		if c.Told() {
			if err := s.tellGuardian(ctx, tx, now, p, notify.KindGuardianFlags, c.UserID, c.StudentID, notify.Params{
				Before: strings.Join(c.Before.Names(), ","), After: strings.Join(c.After.Names(), ","), From: s.later(c.From), Until: lastDayOf(c.Until),
			}); err != nil {
				return err
			}
			if err := s.followRights(ctx, tx, now, *c); err != nil {
				return err
			}
		}
		if err := childrenChanged(ctx, tx, now, c.StudentID, c.UserID); err != nil {
			return err
		}
		if err := s.hooks.PeopleChanged(ctx, tx, now, c.StudentID, c.GuardianID); err != nil {
			return err
		}
		if err := pickupChanged(ctx, tx, now); err != nil {
			return err
		}
		return changed(ctx, tx, now, c.StudentID)
	})
	if err != nil {
		return nil, s.commandError(err, "changing a guardian's rights")
	}
	s.facts(affected)
	s.wake()
	return out, nil
}

// UnlinkGuardian ends a guardian's link to a student. The guardian's open pages follow live.
func (s *Service) UnlinkGuardian(ctx context.Context, req *corev1.UnlinkGuardianRequest) (*corev1.UnlinkGuardianResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	var unlinked string
	out := &corev1.UnlinkGuardianResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "UnlinkGuardian", out, func(tx pgx.Tx, now time.Time) error {
		userID, before, err := unlink(ctx, tx, now, s.today(), actorOf(p), req.GetStudentId(), req.GetGuardianId())
		if err != nil {
			return err
		}
		unlinked = userID
		// UJ-17.S49: she is told the link was removed; the child's other guardians are not.
		if err := s.tellGuardian(ctx, tx, now, p, notify.KindGuardianUnlinked, userID, req.GetStudentId(), notify.Params{
			Before: strings.Join(before.Names(), ","),
		}); err != nil {
			return err
		}
		if err := s.followRights(ctx, tx, now, RightsChange{StudentID: req.GetStudentId(), GuardianID: req.GetGuardianId(), UserID: userID,
			Before: before, From: s.today()}); err != nil {
			return err
		}
		if err := childrenChanged(ctx, tx, now, req.GetStudentId(), userID); err != nil {
			return err
		}
		if err := s.hooks.PeopleChanged(ctx, tx, now, req.GetStudentId(), req.GetGuardianId()); err != nil {
			return err
		}
		if err := pickupChanged(ctx, tx, now); err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetStudentId())
	})
	if err != nil {
		return nil, s.commandError(err, "removing a guardian link")
	}
	s.facts(unlinked)
	s.wake()
	return out, nil
}

// LockAccount locks a person's account and ends its sessions; the person gets the neutral email.
func (s *Service) LockAccount(ctx context.Context, req *corev1.LockAccountRequest) (*corev1.LockAccountResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	var ended []string
	out := &corev1.LockAccountResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "LockAccount", out, func(tx pgx.Tx, now time.Time) error {
		sessions, done, err := Lock(ctx, tx, now, actorOf(p), req.GetId())
		if err != nil || !done {
			return err
		}
		ended = sessions
		if err := s.hooks.PeopleChanged(ctx, tx, now, req.GetId()); err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetId())
	})
	if err != nil {
		return nil, s.commandError(err, "locking an account")
	}
	s.endSessions(ended)
	s.wake()
	return out, nil
}

// UnlockAccount unlocks a person's account; the person gets the neutral email.
func (s *Service) UnlockAccount(ctx context.Context, req *corev1.UnlockAccountRequest) (*corev1.UnlockAccountResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	out := &corev1.UnlockAccountResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "UnlockAccount", out, func(tx pgx.Tx, now time.Time) error {
		done, err := Unlock(ctx, tx, now, actorOf(p), req.GetId())
		if err != nil || !done {
			return err
		}
		if err := s.hooks.PeopleChanged(ctx, tx, now, req.GetId()); err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetId())
	})
	if err != nil {
		return nil, s.commandError(err, "unlocking an account")
	}
	s.wake()
	return out, nil
}

// staffRole is a role of the staff on the wire; 0 for any other.
func staffRole(r corev1.Role) authz.Role {
	return authz.ParseRoles([]string{strings.TrimPrefix(r.String(), "ROLE_")}) & authz.StaffRoles
}

// termsProto are roles with their days on the wire.
func termsProto(terms []authz.RoleTerm) []*corev1.RoleTerm {
	out := make([]*corev1.RoleTerm, 0, len(terms))
	for _, t := range terms {
		x := &corev1.RoleTerm{Role: session.Roles(t.Role)[0]}
		if !t.From.IsZero() {
			x.From = isoDate(t.From.Format(time.DateOnly))
		}
		if !t.Until.IsZero() {
			x.Until = isoDate(t.Until.Format(time.DateOnly))
		}
		out = append(out, x)
	}
	return out
}

// SetRoles sets a staff member's roles, each from and until its day (UJ-01.S11, UJ-11.S61). When her roles of today change, her sessions end in the
// transaction; once it committed, her sockets close with 1008 and her live streams revise their facts. She is told in any case.
func (s *Service) SetRoles(ctx context.Context, req *corev1.SetRolesRequest) (*corev1.SetRolesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(subject(p), authz.ActionStaffRoles) {
		return nil, status.Error(codes.PermissionDenied, "only the office")
	}
	var want []authz.RoleTerm
	for _, r := range req.GetRoles() {
		want = append(want, authz.RoleTerm{Role: staffRole(r)})
	}
	for _, t := range req.GetTerms() {
		x := authz.RoleTerm{Role: staffRole(t.GetRole())}
		var ok bool
		if t.GetFrom() != nil {
			if x.From, ok = localDate(t.GetFrom()); !ok {
				return nil, status.Error(codes.InvalidArgument, "from")
			}
		}
		if t.GetUntil() != nil {
			if x.Until, ok = localDate(t.GetUntil()); !ok {
				return nil, status.Error(codes.InvalidArgument, "until")
			}
		}
		want = append(want, x)
	}
	// Every change of roles, a removal too, is a sensitive action (REQ-TECH-SEC-010, UJ-11.S2): with a second factor older than
	// 10 minutes nothing is written, and the page sends the same command again after the code.
	if err := s.stepUp(ctx, p); err != nil {
		return nil, err
	}
	var change *RoleChange
	out := &corev1.SetRolesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetRoles", out, func(tx pgx.Tx, now time.Time) error {
		c, err := SetRoles(ctx, tx, now, actorOf(p), req.GetId(), want, req.GetSeen())
		if err != nil || c == nil {
			return err
		}
		// The accounts are locked: her session must still be there, within the step-up, or nothing is written.
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return err
		}
		change = c
		// UJ-01.S11: a notice besides the email of the role change, which she gets in any case.
		batch := notify.NewBatch(p.UserID, now)
		if err := tellRoles(ctx, tx, batch, c); err != nil {
			return err
		}
		if err := s.hooks.PeopleChanged(ctx, tx, now, c.UserID); err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetId())
	})
	if err != nil {
		return nil, s.commandError(err, "changing roles")
	}
	if change != nil {
		s.endSessions(change.Sessions)
		s.facts(append(change.Coaches, change.UserID)...)
		s.wake()
	}
	return out, nil
}

// stepUp refuses a sensitive action of a session whose second factor is older than
// auth.StepUpWindow: FAILED_PRECONDITION "STEP_UP_REQUIRED", before anything is written.
func (s *Service) stepUp(ctx context.Context, p session.Principal) error {
	err := auth.StepUp(ctx, s.pool, p.SessionID, s.clock.Now())
	switch {
	case errors.Is(err, auth.ErrStepUpRequired):
		return status.Error(codes.FailedPrecondition, auth.StepUpRequired)
	case errors.Is(err, auth.ErrNoSession):
		return status.Error(codes.Unauthenticated, "no session")
	case err != nil:
		return s.internal("checking the step-up", err)
	}
	return nil
}

// tellGuardian writes the notice of a change to a guardian's own link to a child, for her alone,
// and queues its neutral email (PROFILES §3: also an info-only guardian is told, it is her access).
func (s *Service) tellGuardian(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, kind, userID, studentID string,
	params notify.Params) error {
	batch := notify.NewBatch(p.UserID, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: userID, RelatedID: studentID,
		Params: params}, userID); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// spanOf reads the days of a request; the last day of the wire is inclusive.
func spanOf(first, last *commonv1.LocalDate) (Span, error) {
	var s Span
	if first != nil {
		day, ok := localDate(first)
		if !ok {
			return s, status.Error(codes.InvalidArgument, "period")
		}
		s.From = day
	}
	if last != nil {
		day, ok := localDate(last)
		if !ok {
			return s, status.Error(codes.InvalidArgument, "period")
		}
		s.Until = day.AddDate(0, 0, 1)
	}
	return s, nil
}

// later is a first day as a notice writes it, "" for today.
func (s *Service) later(from time.Time) string {
	if !from.After(s.today()) {
		return ""
	}
	return from.Format("02.01.2006")
}

// lastDayOf is the last day of rights that end before the given day, as the notice names it; empty without an end.
func lastDayOf(until time.Time) string {
	if until.IsZero() {
		return ""
	}
	return until.AddDate(0, 0, -1).Format("02.01.2006")
}

// followRights lets the features follow a change of a guardian's rights and gives finance the contract to check, when she pays for the child
// and a feature turns the billable lines into invoices (PROFILES §3; UJ-10.S3). Finance reads whom and since when, never why.
func (s *Service) followRights(ctx context.Context, tx pgx.Tx, now time.Time, c RightsChange) error {
	if err := s.hooks.rightsChanged(ctx, tx, now, c); err != nil {
		return err
	}
	if !s.invoiced() || !c.Before.Billing && !c.After.Billing {
		return nil
	}
	return openFamilyCheck(ctx, tx, now, c)
}

// facts tells the live streams of the accounts that their authorization facts changed (after a
// commit; an account of "" is none, as after a repeated command).
func (s *Service) facts(userIDs ...string) {
	ids := slices.DeleteFunc(slices.Clone(userIDs), func(id string) bool { return id == "" })
	if len(ids) > 0 {
		s.factsChanged(ids)
	}
}

// Family implements FamilyService: a guardian's own children for the start page.
type Family struct {
	corev1.UnimplementedFamilyServiceServer
	people *Service
}

// Family returns the FamilyService of the same installation.
func (s *Service) Family() *Family { return &Family{people: s} }

// ListMyChildren lists the caller's children of today; empty for anyone who is no guardian.
func (f *Family) ListMyChildren(ctx context.Context, _ *corev1.ListMyChildrenRequest) (*corev1.ListMyChildrenResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	children, err := MyChildren(ctx, f.people.pool, f.people.today(), p.UserID)
	if err != nil {
		return nil, f.people.internal("the children", err)
	}
	out := &corev1.ListMyChildrenResponse{}
	if out.Holidays, err = nextHolidays(ctx, f.people.pool, f.people.today()); err != nil {
		return nil, f.people.internal("the next holidays", err)
	}
	for _, c := range children {
		child := &corev1.MyChild{
			StudentId: c.StudentID, FirstName: c.FirstName, LastName: c.LastName, ClassName: c.ClassName,
			ClassTeacherName: c.ClassTeacherName, CoachName: c.CoachName, InfoOnly: c.InfoOnly, HasLogin: c.HasLogin,
			SeesTimetable: c.SeesTimetable, Custody: c.Custody,
			CoachSince: dateProto(c.CoachSince), DeputyName: c.DeputyName, DeputyUntil: dateProto(c.DeputyUntil),
			AskSchool: c.AskSchool, Rights: flagsProto(c.Rights),
		}
		if c.RightsBefore != nil {
			child.RightsBefore, child.RightsSince = flagsProto(flagsOfMask(*c.RightsBefore)), dateProto(c.RightsSince)
		}
		if c.Rights.Pickup && !c.SeesTimetable && !c.AskSchool {
			if child.Days, err = f.people.collectDays(ctx, c.StudentID); err != nil {
				return nil, f.people.internal("the school days", err)
			}
		}
		out.Children = append(out.Children, child)
	}
	return out, nil
}
