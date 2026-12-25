package people

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The RPCs of slice 1A.10: a family's address and phone numbers and the class list (UJ-17.S59,
// S60, E30); the statistics travel with UpdateStudent (UJ-17.S58).

// WithFieldKeys gives the service the field keys that seal the students' AHV numbers
// (SCHULKERN_FIELD_KEYS). Without them no AHV number can be stored or shown.
func (s *Service) WithFieldKeys(keys *crypto.Keys) *Service {
	s.keys = keys
	return s
}

// changedPerson announces a change of a person to the office's pages (changed, for code where a
// local variable has that name).
func changedPerson(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	return changed(ctx, tx, now, id)
}

func statisticsOf(st *corev1.StudentStatistics) Statistics {
	return Statistics{Sex: st.GetSex(), Nationality: st.GetNationality(), FirstLanguage: st.GetFirstLanguage(),
		CurriculumStatus: st.GetCurriculumStatus(), AHV: st.GetAhvNumber()}
}

func statisticsProto(st Statistics) *corev1.StudentStatistics {
	return &corev1.StudentStatistics{Sex: st.Sex, Nationality: st.Nationality, FirstLanguage: st.FirstLanguage,
		CurriculumStatus: st.CurriculumStatus, AhvNumber: FormatAHV(st.AHV)}
}

func addressProto(a Address) *corev1.Address {
	if a.Empty() {
		return nil
	}
	return &corev1.Address{Street: a.Street, BuildingNumber: a.BuildingNumber, PostalCode: a.PostalCode, Town: a.Town, CountryCode: a.CountryCode}
}

func phonesProto(phones []Phone) []*corev1.Phone {
	var out []*corev1.Phone
	for _, p := range phones {
		out = append(out, &corev1.Phone{Kind: corev1.PhoneKind(corev1.PhoneKind_value["PHONE_KIND_"+p.Kind]), Number: p.Number})
	}
	return out
}

func contactOfProto(a *corev1.Address, phones []*corev1.Phone) (Contact, error) {
	var c Contact
	if a != nil {
		c.Address = Address{Street: a.GetStreet(), BuildingNumber: a.GetBuildingNumber(), PostalCode: a.GetPostalCode(), Town: a.GetTown(),
			CountryCode: a.GetCountryCode()}
	}
	for _, p := range phones {
		kind := strings.TrimPrefix(p.GetKind().String(), "PHONE_KIND_")
		if p.GetKind() == corev1.PhoneKind_PHONE_KIND_UNSPECIFIED {
			return Contact{}, invalid("phone_kind")
		}
		c.Phones = append(c.Phones, Phone{Kind: kind, Number: p.GetNumber()})
	}
	return c, nil
}

// UpdateGuardianContact sets a guardian's household address and phone numbers: one audit row with
// before and after; nobody is notified (an office correction tells nobody, PROFILES §3).
func (s *Service) UpdateGuardianContact(ctx context.Context, req *corev1.UpdateGuardianContactRequest) (*corev1.UpdateGuardianContactResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	next, err := contactOfProto(req.GetAddress(), req.GetPhones())
	if err != nil {
		return nil, s.commandError(err, "changing a contact")
	}
	out := &corev1.UpdateGuardianContactResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "UpdateGuardianContact", out, func(tx pgx.Tx, now time.Time) error {
		before, after, did, err := SetGuardianContact(ctx, tx, req.GetId(), next)
		if err != nil || !did {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ContactChanged,
			SubjectKind: audit.KindGuardian, SubjectID: req.GetId(), Field: "contact", Before: before.String(), After: after.String()}); err != nil {
			return err
		}
		if err := s.hooks.phonesChanged(ctx, tx, now, req.GetId()); err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetId())
	})
	if err != nil {
		return nil, s.commandError(err, "changing a contact")
	}
	return out, nil
}

// classListLimit is more students than a school has: the class list holds every match.
const classListLimit = 100000

// ClassListFilter is what an export of the class list records in the audit trail: the filters as
// the office chose them (names, not IDs) and the number of rows.
type ClassListFilter struct {
	Class string `json:"class,omitempty"`
	Site  string `json:"site,omitempty"`
	// Searched: the page was searched. For what stands nowhere (REQ-CUST-GOV-078).
	Searched bool   `json:"searched,omitempty"`
	Status   string `json:"status,omitempty"`
	Rows     int    `json:"rows"`
}

// ExportClassList returns the class list of the filtered students and audits the export. It holds
// no AHV number and no statistics data.
func (s *Service) ExportClassList(ctx context.Context, req *corev1.ExportClassListRequest) (*corev1.ExportClassListResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetClassId() != "" && !isUUID(req.GetClassId()) {
		return nil, status.Error(codes.InvalidArgument, "class_id")
	}
	if req.GetSiteId() != "" && !isUUID(req.GetSiteId()) {
		return nil, status.Error(codes.InvalidArgument, "site_id")
	}
	today := s.today()
	out := &corev1.ExportClassListResponse{}
	now := s.clock.Now()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, _, err := listStudents(ctx, tx, today, Filter{Kind: KindStudent, Query: req.GetQuery(), ClassID: req.GetClassId(),
			SiteID: req.GetSiteId(), Status: statusOf(req.GetStatus()), Limit: classListLimit})
		if err != nil {
			return err
		}
		if out.Rows, err = classList(ctx, tx, today, rows); err != nil {
			return err
		}
		filter := ClassListFilter{Searched: strings.TrimSpace(req.GetQuery()) != "", Status: string(statusOf(req.GetStatus())), Rows: len(out.Rows)}
		if err := tx.QueryRow(ctx, `
			SELECT coalesce((SELECT name FROM classes WHERE class_id = NULLIF($1, '')::uuid), ''),
			       coalesce((SELECT name FROM sites WHERE site_id = NULLIF($2, '')::uuid), '')`,
			req.GetClassId(), req.GetSiteId()).Scan(&filter.Class, &filter.Site); err != nil {
			return fmt.Errorf("people: naming the filter: %w", err)
		}
		after, err := json.Marshal(filter)
		if err != nil {
			return err
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ClassListExported,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "class_list", After: string(after)})
	})
	if err != nil {
		return nil, s.internal("the class list", err)
	}
	return out, nil
}

// classList reads the class list rows of the students in their order: birth date and each current
// guardian with rights, address, phone numbers and email, the guardians by last name.
func classList(ctx context.Context, db Querier, today time.Time, students []Row) ([]*corev1.ClassListRow, error) {
	if len(students) == 0 {
		return nil, nil
	}
	ids := make([]string, len(students))
	for i, r := range students {
		ids[i] = r.ID
	}
	births := map[string]*time.Time{}
	rows, err := db.Query(ctx, `SELECT student_id::text, birth_date FROM students WHERE student_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, fmt.Errorf("people: reading birth dates: %w", err)
	}
	var id string
	var birth *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &birth}, func() error {
		births[id] = birth
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading birth dates: %w", err)
	}
	rows, err = db.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, u.first_name || ' ' || u.last_name, u.email::text,
		       sg.custody, sg.academic_view, sg.billing, sg.pickup, sg.consent_authority, sg.info_only
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date
		ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", g.guardian_id`, ids, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading guardians: %w", err)
	}
	type link struct {
		guardianID string
		g          *corev1.ClassListGuardian
	}
	links := map[string][]link{}
	var guardianIDs []string
	var guardianID, name, email string
	var f Flags
	if _, err := pgx.ForEachRow(rows, []any{&id, &guardianID, &name, &email, &f.Custody, &f.AcademicView, &f.Billing, &f.Pickup,
		&f.ConsentAuthority, &f.InfoOnly}, func() error {
		links[id] = append(links[id], link{guardianID, &corev1.ClassListGuardian{Name: name, Email: email, Flags: flagsProto(f)}})
		guardianIDs = append(guardianIDs, guardianID)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading guardians: %w", err)
	}
	contacts, err := contactOf(ctx, db, guardianIDs)
	if err != nil {
		return nil, err
	}
	out := make([]*corev1.ClassListRow, 0, len(students))
	for _, r := range students {
		row := &corev1.ClassListRow{FirstName: r.FirstName, LastName: r.LastName, BirthDate: dateProto(births[r.ID]), Grade: int32(r.Grade),
			ClassName: r.ClassName, CoachName: r.CoachName}
		for _, l := range links[r.ID] {
			c := contacts[l.guardianID]
			l.g.Address, l.g.Phones = addressProto(c.Address), phonesProto(c.Phones)
			row.Guardians = append(row.Guardians, l.g)
		}
		out = append(out, row)
	}
	return out, nil
}
