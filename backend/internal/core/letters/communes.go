package letters

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Communes implements CommuneService: the communes, the commune of a child and the confirmations that go to them (REQ-CUST-COMM-035 to -039; slice 9B.50).
type Communes struct {
	corev1.UnimplementedCommuneServiceServer
	*Service
}

// errSending: an email about it is on its way, so nothing changes now.
var errSending = command.Refused("sending")

// commune is a row of communes.
type commune struct {
	id, name, email string
	address         people.Address
	children        int32
	version         int64
}

func readCommunes(ctx context.Context, tx pgx.Tx) ([]commune, error) {
	rows, err := tx.Query(ctx, `SELECT c.commune_id::text, c.name, c.email, c.street, c.building_number, c.postal_code, c.town, c.country_code, c.row_version,
		(SELECT count(*) FROM student_communes s WHERE s.commune_id = c.commune_id)
		FROM communes c ORDER BY c.name COLLATE "und-x-icu", c.commune_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (c commune, err error) {
		a := &c.address
		return c, r.Scan(&c.id, &c.name, &c.email, &a.Street, &a.BuildingNumber, &a.PostalCode, &a.Town, &a.CountryCode, &c.version, &c.children)
	})
}

// logCommunes writes an entry about a commune, the rules or a sending in the audit trail: names of communes, never a child.
func logCommunes(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, field, before, after string) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.CommunesChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: field, Before: before, After: after})
}

// logConfirmation writes an entry about a child: what was done, and which commune.
func logConfirmation(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student, field, before, after string) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.CommunesChanged, SubjectKind: audit.KindStudent, SubjectID: student,
		Field: field, Before: before, After: after})
}

// ListCommunes lists the communes and the rules.
func (s *Communes) ListCommunes(ctx context.Context, _ *corev1.ListCommunesRequest) (*corev1.ListCommunesResponse, error) {
	out := &corev1.ListCommunesResponse{MailOn: s.mail != nil}
	return out, s.run.Read(ctx, "listing the communes", func(tx pgx.Tx, _ time.Time) error {
		list, err := readCommunes(ctx, tx)
		if err != nil {
			return err
		}
		for _, c := range list {
			out.Communes = append(out.Communes, &corev1.Commune{Id: c.id, Name: c.name, Email: c.email, Address: people.AddressProto(c.address), Children: c.children, Version: c.version})
		}
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Rules, out.Version = r.proto(), r.version
		school, err := schoolyear.ReadSettings(ctx, tx)
		if err != nil {
			return err
		}
		out.LastGrade = int32(school.LastGrade)
		templates, err := readTemplates(ctx, tx)
		for _, t := range templates {
			out.Templates = append(out.Templates, &corev1.CommuneTemplate{Id: t.Id, Name: t.Name, FitsSchool: fits(t.Texts, kindSchool) == nil, FitsExit: fits(t.Texts, kindExit) == nil})
		}
		return err
	})
}

// SaveCommune adds or changes a commune.
func (s *Communes) SaveCommune(ctx context.Context, req *corev1.SaveCommuneRequest) (*corev1.SaveCommuneResponse, error) {
	c := req.GetCommune()
	name, err := command.Name("name", c.GetName(), 80)
	if err != nil || strings.ContainsAny(name, "\r\n") {
		return nil, command.Invalid("name")
	}
	email := strings.TrimSpace(c.GetEmail())
	if email != "" {
		if email, err = auth.NormalizeEmail(email); err != nil {
			return nil, command.Invalid("email")
		}
	}
	x := c.GetAddress()
	a, err := people.CheckAddress(people.Address{Street: x.GetStreet(), BuildingNumber: x.GetBuildingNumber(), PostalCode: x.GetPostalCode(), Town: x.GetTown(), CountryCode: x.GetCountryCode()})
	if err != nil {
		return nil, command.Invalid("address")
	}
	out := &corev1.SaveCommuneResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveCommune", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		before, values := "", []any{name, email, a.Street, a.BuildingNumber, a.PostalCode, a.Town, a.CountryCode}
		if c.GetId() == "" {
			err = tx.QueryRow(ctx, `INSERT INTO communes (name, email, street, building_number, postal_code, town, country_code) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING commune_id::text`, values...).
				Scan(&out.Id)
		} else {
			out.Id = command.Canonical(c.GetId())
			if before, err = holdCommune(ctx, tx, out.Id, c.GetVersion()); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE communes SET name = $1, email = $2, street = $3, building_number = $4, postal_code = $5, town = $6, country_code = $7, row_version = row_version + 1
				WHERE commune_id = $8::uuid`, append(values, out.Id)...)
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return status.Error(codes.AlreadyExists, "name")
		}
		if err != nil {
			return err
		}
		if err := logCommunes(ctx, tx, now, p, "commune", before, name); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// holdCommune locks a commune as the caller saw it and returns its name.
func holdCommune(ctx context.Context, tx pgx.Tx, id string, seen int64) (name string, err error) {
	var version int64
	err = tx.QueryRow(ctx, `SELECT name, row_version FROM communes WHERE commune_id = nullif($1, '')::uuid FOR UPDATE`, id).Scan(&name, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", command.Missing("commune")
	}
	if err == nil && version != seen {
		return "", command.Stale()
	}
	return name, err
}

// RemoveCommune removes a commune, with children only once the caller said how many.
func (s *Communes) RemoveCommune(ctx context.Context, req *corev1.RemoveCommuneRequest) (*corev1.RemoveCommuneResponse, error) {
	out := &corev1.RemoveCommuneResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "RemoveCommune", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		if _, err := readRules(ctx, tx, true); err != nil {
			return err
		}
		id := command.Canonical(req.GetId())
		name, err := holdCommune(ctx, tx, id, req.GetVersion())
		if err != nil {
			return err
		}
		// The number leaves out a child whom a pickup restriction keeps from the caller, like the list she read it in.
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM student_communes WHERE commune_id = $1::uuid AND student_id <> ALL($2::uuid[])`, id, append([]string{}, people.KeptBack(ctx)...)).Scan(&out.Children); err != nil {
			return err
		}
		if out.Children != 0 && out.Children != req.GetConfirmedChildren() {
			return command.ErrNothing
		}
		out.Children = 0
		if err := takeBack(ctx, tx, now, `d.commune_id = $1::uuid`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM communes WHERE commune_id = $1::uuid`, id); err != nil {
			return err
		}
		if err := logCommunes(ctx, tx, now, p, "commune", name, ""); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// communeOf is the commune of a child, "" for none.
func communeOf(ctx context.Context, tx pgx.Tx, student string) (id, name string, err error) {
	err = tx.QueryRow(ctx, `SELECT c.commune_id::text, c.name FROM student_communes s JOIN communes c USING (commune_id) WHERE s.student_id = $1::uuid`, student).Scan(&id, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return id, name, err
}

// GetStudentCommune reads the commune of a child.
func (s *Communes) GetStudentCommune(ctx context.Context, req *corev1.GetStudentCommuneRequest) (*corev1.GetStudentCommuneResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	a := about{student: command.Canonical(req.GetStudentId())}
	if a.student == "" {
		return nil, command.Missing("student")
	}
	out := &corev1.GetStudentCommuneResponse{}
	return out, s.run.Read(ctx, "reading the commune of a child", func(tx pgx.Tx, now time.Time) error {
		if _, _, err := nameOf(ctx, tx, a); err != nil {
			return err
		}
		if err := keeps(ctx, tx, now, p, a); err != nil {
			return err
		}
		if out.CommuneId, out.Name, err = communeOf(ctx, tx, a.student); err != nil {
			return err
		}
		list, err := readCommunes(ctx, tx)
		for _, c := range list {
			out.Communes = append(out.Communes, &corev1.Commune{Id: c.id, Name: c.name})
		}
		return err
	})
}

// SetStudentCommune sets the commune of a child.
func (s *Communes) SetStudentCommune(ctx context.Context, req *corev1.SetStudentCommuneRequest) (*corev1.SetStudentCommuneResponse, error) {
	a := about{student: command.Canonical(req.GetStudentId())}
	id, seen := command.Canonical(req.GetCommuneId()), command.Canonical(req.GetSeenCommuneId())
	switch {
	case a.student == "":
		return nil, command.Missing("student")
	case id == "" && req.GetCommuneId() != "":
		return nil, command.Missing("commune")
	}
	out := &corev1.SetStudentCommuneResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SetStudentCommune", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		if _, _, err := nameOf(ctx, tx, a); err != nil {
			return err
		}
		if err := keeps(ctx, tx, now, p, a); err != nil {
			return err
		}
		return setCommune(ctx, tx, now, p, a.student, id, &seen)
	})
}

// setCommune gives a child a commune, "" for none: the one way, for the office and for what a family changes in the form. seen is the one the caller saw, nil when that was checked.
// Her confirmations that are not out wait again, so none goes to the commune she does not live in.
func setCommune(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student, id string, seen *string) error {
	if _, err := readRules(ctx, tx, true); err != nil {
		return err
	}
	was, before, err := communeOf(ctx, tx, student)
	if err != nil {
		return err
	}
	if seen != nil && *seen != was {
		return command.Stale()
	}
	if was == id {
		return nil
	}
	after := ""
	if id == "" {
		_, err = tx.Exec(ctx, `DELETE FROM student_communes WHERE student_id = $1::uuid`, student)
	} else {
		if err := tx.QueryRow(ctx, `SELECT name FROM communes WHERE commune_id = $1::uuid FOR SHARE`, id).Scan(&after); errors.Is(err, pgx.ErrNoRows) {
			return command.Missing("commune")
		} else if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO student_communes (student_id, commune_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT (student_id) DO UPDATE SET commune_id = $2::uuid`, student, id)
	}
	if err != nil {
		return err
	}
	if err := takeBack(ctx, tx, now, `c.student_id = $1::uuid`, student); err != nil {
		return err
	}
	if err := logConfirmation(ctx, tx, now, p, student, "child_commune", before, after); err != nil {
		return err
	}
	return changed(ctx, tx, now)
}

// KeyCommune is the commune of a child in the directory of her data.
const KeyCommune = "core.commune"

// communeField is the commune of a child in the directory of her data (childdata.Source), once the school has communes: the form of the families and the lists have it from there.
func communeField(ctx context.Context, tx pgx.Tx) ([]childdata.Field, error) {
	rows, err := tx.Query(ctx, `SELECT commune_id::text, name FROM communes ORDER BY name COLLATE "und-x-icu", commune_id`)
	if err != nil {
		return nil, err
	}
	options, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ChildFieldOption, error) {
		o := &corev1.ChildFieldOption{}
		return o, r.Scan(&o.Id, &o.Name)
	})
	if err != nil || len(options) == 0 {
		return nil, err
	}
	r, err := readRules(ctx, tx, false)
	if err != nil {
		return nil, err
	}
	f := childdata.Field{Key: KeyCommune, Block: childdata.BlockPersonal, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, Options: options, Shared: true,
		Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_OFFICE, ReadBy: childdata.ByOffice,
		Read: func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
			id, _, err := communeOf(ctx, tx, student)
			return childdata.Text(id), err
		},
		ReadEach: func(ctx context.Context, tx pgx.Tx, _ time.Time, students []string) (map[string]childdata.Got, error) {
			out := map[string]childdata.Got{}
			rows, err := tx.Query(ctx, `SELECT student_id::text, commune_id::text FROM student_communes WHERE student_id = ANY($1::uuid[])`, students)
			if err != nil {
				return nil, err
			}
			var student, id string
			_, err = pgx.ForEachRow(rows, []any{&student, &id}, func() error { out[student] = childdata.Got{Value: childdata.Text(id)}; return nil })
			return out, err
		},
		Take: func(ctx context.Context, tx pgx.Tx, t childdata.Taking) error {
			return setCommune(ctx, tx, t.Now, t.Actor, t.Student, t.After.GetText(), nil)
		}}
	if r.on() {
		f.Note = "COMMUNE_YEARLY"
	}
	return []childdata.Field{f}, nil
}

// rules are the row of commune_settings.
type rules struct {
	month, day   int32
	since        time.Time
	school, exit string // the templates
	version      int64
}

// on reports whether the school sends confirmations to communes.
func (r rules) on() bool { return r.month != 0 }

func (r rules) proto() *corev1.CommuneRules {
	return &corev1.CommuneRules{Month: r.month, Day: r.day, SchoolTemplateId: r.school, ExitTemplateId: r.exit}
}

// template is the one of a kind.
func (r rules) template(kind string) string {
	if kind == kindExit {
		return r.exit
	}
	return r.school
}

// readRules reads the rules; with lock nobody else finishes, discards, sends or moves a confirmation until the transaction ends.
func readRules(ctx context.Context, tx pgx.Tx, lock bool) (r rules, err error) {
	sql := `SELECT coalesce(prepare_month, 0), coalesce(prepare_day, 0), coalesce(since, '0001-01-01'), coalesce(school_template_id::text, ''), coalesce(exit_template_id::text, ''), row_version
		FROM commune_settings`
	if lock {
		sql += ` FOR UPDATE`
	}
	return r, tx.QueryRow(ctx, sql).Scan(&r.month, &r.day, &r.since, &r.school, &r.exit, &r.version)
}

// closed are the words a commune gets to read, beside those about the school and who signs (REQ-CUST-COMM-037); the last school day only when she leaves.
var closed = []string{wordFirst, wordLast, wordBirth, wordSchool, wordYear, wordLeader, wordFunction, wordDate}

// fits refuses a template that says more than a commune gets: FAILED_PRECONDITION "placeholder:<word>".
func fits(texts []*corev1.LetterText, kind string) error {
	for _, x := range texts {
		words, err := used(x.Title, x.Body)
		if err != nil {
			return err
		}
		for _, w := range words {
			if !slices.Contains(closed, w) && (kind != kindExit || w != wordLastDay) {
				return command.Refused("placeholder:" + w)
			}
		}
	}
	return nil
}

// SaveCommuneRules saves the rules. A day that is today prepares at once.
func (s *Communes) SaveCommuneRules(ctx context.Context, req *corev1.SaveCommuneRulesRequest) (*corev1.SaveCommuneRulesResponse, error) {
	x := req.GetRules()
	on := x.GetMonth() != 0 || x.GetDay() != 0
	if on && (x.GetMonth() < 1 || x.GetMonth() > 12 || x.GetDay() < 1 || x.GetDay() > int32(time.Date(2028, time.Month(x.GetMonth())+1, 0, 0, 0, 0, 0, time.UTC).Day())) {
		return nil, command.Invalid("day")
	}
	out := &corev1.SaveCommuneRulesResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveCommuneRules", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		old, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		if old.version != req.GetVersion() {
			return command.Stale()
		}
		next := rules{month: x.GetMonth(), day: x.GetDay(), since: old.since, school: command.Canonical(x.GetSchoolTemplateId()), exit: command.Canonical(x.GetExitTemplateId())}
		templates, err := readTemplates(ctx, tx)
		if err != nil {
			return err
		}
		for _, t := range []struct{ id, kind, field string }{{next.school, kindSchool, "school_template_id"}, {next.exit, kindExit, "exit_template_id"}} {
			if t.id == "" && !on {
				continue
			}
			at := slices.IndexFunc(templates, func(l *corev1.LetterTemplate) bool { return l.Id == t.id })
			if at < 0 {
				return command.Invalid(t.field)
			}
			if err := fits(templates[at].Texts, t.kind); err != nil {
				return err
			}
		}
		if on && !old.on() {
			next.since = command.Today(now)
		}
		if _, err := tx.Exec(ctx, `UPDATE commune_settings SET prepare_month = nullif($1, 0), prepare_day = nullif($2, 0), since = CASE WHEN $1 = 0 THEN NULL ELSE $3::date END,
			school_template_id = nullif($4, '')::uuid, exit_template_id = nullif($5, '')::uuid, row_version = row_version + 1`,
			next.month, next.day, command.ISO(next.since), next.school, next.exit); err != nil {
			return err
		}
		if err := logCommunes(ctx, tx, now, p, "commune_day", old.dayText(), next.dayText()); err != nil {
			return err
		}
		if err := s.prepare(ctx, tx, now, next); err != nil {
			return err
		}
		if err := nextMorning(ctx, tx, now, next); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// dayText is the day of the preparation as the audit trail keeps it: "1.9.", "" for none.
func (r rules) dayText() string {
	if !r.on() {
		return ""
	}
	return strconv.Itoa(int(r.day)) + "." + strconv.Itoa(int(r.month)) + "."
}
