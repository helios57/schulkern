package papers

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The frequencies and what the secretariat does, as the table spells them; the numbers are those of the contract.
var (
	frequencies = []string{"", "ONCE", yearly, everyYears, untilDay}
	offices     = []string{"", officeNone, "READS", officeChecks}
)

const (
	yearly       = "YEARLY"
	everyYears   = "YEARS"
	untilDay     = "UNTIL"
	officeNone   = "NONE"
	officeChecks = "CHECKS"
)

// letter is what the school writes about a kind.
type letter struct {
	text, name, kind, file string
	sendOn, dueOn          time.Time
	remindDays             int
	hintedOn, sentAt       time.Time
	remindedOn, overdueOn  time.Time
}

// kind is a kind of documents.
type kind struct {
	side                                        *side
	id, name                                    string
	required, paper, archive, bin               bool
	internal, coachReads, teamReads, onlyPeople bool
	stopped                                     bool
	frequency, office                           string
	years, warnDays                             int
	// kept is how many years after somebody has left, nil for ever.
	kept          *int
	letter        letter
	version       int64
	documents     int
	sites, levels []string
	grades        []int32
	classes       []string
	students      []string
	// roles and users are for whom a kind of the team is.
	roles authz.Role
	users []string
}

// fits says whether the kind is for the person: whoever is not at the school and does not come to the team needs nothing, and a child without a class fits no class. Of the
// team fits who has one of the functions and works at one of the sites.
func (k kind) fits(x person) bool {
	if !x.here && !x.coming() {
		return false
	}
	if k.onlyPeople {
		return slices.Contains(k.students, x.ID) || slices.Contains(k.users, x.ID)
	}
	if k.side == team {
		return (k.roles == 0 || k.roles&x.roles != 0) &&
			(len(k.sites) == 0 || len(x.sites) == 0 || slices.ContainsFunc(x.sites, func(id string) bool { return slices.Contains(k.sites, id) }))
	}
	if len(k.sites) > 0 && !slices.Contains(k.sites, x.SiteID) {
		return false
	}
	return len(k.levels)+len(k.grades)+len(k.classes) == 0 || slices.Contains(k.levels, x.LevelID) || slices.Contains(k.grades, int32(x.grade)) ||
		x.ClassName != "" && slices.Contains(k.classes, x.ClassName)
}

func day(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// none is NULL for the zero time.
func none(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// readKinds reads the kinds by name: of whom, "" for both, and one of them, "" for all.
func readKinds(ctx context.Context, tx pgx.Tx, about, id string) ([]kind, error) {
	rows, err := tx.Query(ctx, `
		SELECT k.about, k.kind_id::text, k.name, k.required, k.paper_ok, k.archive, k.bin, k.internal, k.coach_reads, k.team_reads, k.only_people, k.stopped, k.frequency, k.office,
		       coalesce(k.every_years, 0), k.warn_days, k.kept_years, k.notice_text, k.notice_name, k.notice_type, coalesce(k.notice_sha256, ''), k.send_on, k.due_on, coalesce(k.remind_days, 0),
		       k.hinted_on, k.sent_at, k.reminded_on, k.overdue_on, k.row_version, 
		       (SELECT count(*) FROM student_documents d WHERE d.kind_id = k.kind_id) + (SELECT count(*) FROM staff_documents d WHERE d.kind_id = k.kind_id),
		       ARRAY(SELECT s.site_id::text FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.site_id IS NOT NULL ORDER BY 1),
		       ARRAY(SELECT s.level_id::text FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.level_id IS NOT NULL ORDER BY 1),
		       ARRAY(SELECT s.grade::integer FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.grade IS NOT NULL ORDER BY 1),
		       ARRAY(SELECT s.class_name FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.class_name IS NOT NULL ORDER BY 1),
		       ARRAY(SELECT s.student_id::text FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.student_id IS NOT NULL ORDER BY 1),
		       coalesce((SELECT bit_or(s.role) FROM document_kind_scopes s WHERE s.kind_id = k.kind_id), 0),
		       ARRAY(SELECT s.user_id::text FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.user_id IS NOT NULL ORDER BY 1)
		FROM document_kinds k WHERE ($1 = '' OR k.about = $1) AND ($2 = '' OR k.kind_id::text = $2) ORDER BY lower(k.name), k.kind_id`, about, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (k kind, err error) {
		var send, due, hinted, sent, reminded, overdue *time.Time
		var roles int32
		l := &k.letter
		err = r.Scan(&about, &k.id, &k.name, &k.required, &k.paper, &k.archive, &k.bin, &k.internal, &k.coachReads, &k.teamReads, &k.onlyPeople, &k.stopped, &k.frequency, &k.office,
			&k.years, &k.warnDays, &k.kept, &l.text, &l.name, &l.kind, &l.file, &send, &due, &l.remindDays, &hinted, &sent, &reminded, &overdue, &k.version, &k.documents,
			&k.sites, &k.levels, &k.grades, &k.classes, &k.students, &roles, &k.users)
		l.sendOn, l.dueOn, l.hintedOn, l.sentAt, l.remindedOn, l.overdueOn = day(send), day(due), day(hinted), day(sent), day(reminded), day(overdue)
		if k.roles, k.side = authz.Role(roles), children; about == team.about {
			k.side = team
		}
		return k, err
	})
}

func stampOf(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func (k kind) proto() *corev1.DocumentKind {
	out := &corev1.DocumentKind{KindId: k.id, Name: k.name, Required: k.required, Frequency: corev1.DocumentFrequency(slices.Index(frequencies, k.frequency)), EveryYears: int32(k.years),
		WarnDays: int32(k.warnDays), PaperOk: k.paper, Archive: k.archive, Bin: k.bin, Internal: k.internal, CoachReads: k.coachReads, TeamReads: k.teamReads,
		Office: corev1.DocumentOffice(slices.Index(offices, k.office)), Stopped: k.stopped, RowVersion: k.version, Documents: int32(k.documents),
		Scope: &corev1.DocumentScope{SiteIds: k.sites, LevelIds: k.levels, Grades: k.grades, ClassNames: k.classes, OnlyPeople: k.onlyPeople, StudentIds: k.students,
			Roles: session.Roles(k.roles), UserIds: k.users}, Team: k.side == team,
		Letter: &corev1.DocumentLetter{Text: k.letter.text, FileName: k.letter.name, SendOn: command.WireDay(k.letter.sendOn), DueOn: command.WireDay(k.letter.dueOn),
			RemindDays: int32(k.letter.remindDays), SentAt: stampOf(k.letter.sentAt)}}
	if k.kept != nil {
		years := int32(*k.kept)
		out.KeptYears = &years
	}
	return out
}

// text is the kind as the audit trail keeps it: what is set, without the people it is for and without the letter.
func (k kind) text() string {
	if k.id == "" {
		return ""
	}
	b, _ := json.Marshal(map[string]any{"about": k.side.about, "name": k.name, "required": k.required, "frequency": k.frequency, "years": k.years, "warn_days": k.warnDays, "paper": k.paper, "archive": k.archive, "bin": k.bin,
		"internal": k.internal, "coach": k.coachReads, "team": k.teamReads, "office": k.office, "kept_years": k.kept, "stopped": k.stopped, "sites": len(k.sites), "levels": len(k.levels),
		"grades": k.grades, "classes": k.classes, "only_people": k.onlyPeople, "people": len(k.students) + len(k.users), "roles": k.roles.Names(), "send_on": k.letter.sendOn.Format(time.DateOnly), "due_on": k.letter.dueOn.Format(time.DateOnly),
		"remind_days": k.letter.remindDays})
	return string(b)
}

// GetDocumentSettings reads the kinds. See the contract in documents.proto.
func (s *Service) GetDocumentSettings(ctx context.Context, _ *corev1.GetDocumentSettingsRequest) (*corev1.GetDocumentSettingsResponse, error) {
	out := &corev1.GetDocumentSettingsResponse{}
	return out, s.run.Read(ctx, "reading the kinds", func(tx pgx.Tx, now time.Time) error {
		c, err := s.read(ctx, tx, now, children, nil)
		if err != nil {
			return err
		}
		staff, err := s.read(ctx, tx, now, team, nil)
		if err != nil {
			return err
		}
		for _, k := range slices.Concat(c.kinds, staff.kinds) {
			out.Kinds = append(out.Kinds, k.proto())
		}
		for _, x := range staff.people {
			out.Team = append(out.Team, &corev1.ListPlace{Id: x.ID, Name: x.LastName + " " + x.FirstName})
		}
		slices.SortFunc(out.Team, func(a, b *corev1.ListPlace) int { return people.Naturally(a.Name+a.Id, b.Name+b.Id) })
		for _, x := range c.people {
			if x.ClassName != "" && !slices.Contains(out.ClassNames, x.ClassName) {
				out.ClassNames = append(out.ClassNames, x.ClassName)
			}
		}
		slices.Sort(out.ClassNames)
		for _, x := range []struct {
			sql string
			to  *[]*corev1.ListPlace
		}{{`SELECT site_id::text, name FROM sites ORDER BY lower(name)`, &out.Sites}, {`SELECT level_id::text, name FROM school_levels ORDER BY grade_from, lower(name)`, &out.Levels}} {
			rows, err := tx.Query(ctx, x.sql)
			if err != nil {
				return err
			}
			if *x.to, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ListPlace, error) {
				p := &corev1.ListPlace{}
				return p, r.Scan(&p.Id, &p.Name)
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

const maxScope = 200

// wanted reads and checks the kind of a request.
func wanted(in *corev1.DocumentKind) (kind, error) {
	k := kind{side: children, id: in.GetKindId(), required: in.GetRequired(), paper: in.GetPaperOk(), archive: in.GetArchive(), bin: in.GetBin(), internal: in.GetInternal(), coachReads: in.GetCoachReads(),
		teamReads: in.GetTeamReads(), stopped: in.GetStopped(), warnDays: int(in.GetWarnDays()), years: int(in.GetEveryYears()), version: in.GetRowVersion(),
		onlyPeople: in.GetScope().GetOnlyPeople(), grades: in.GetScope().GetGrades(), classes: in.GetScope().GetClassNames()}
	var err error
	if in.GetTeam() {
		k.side = team
	}
	if k.name, err = command.Name("name", in.GetName(), 80); err != nil {
		return k, err
	}
	if k.id != "" {
		if k.id, err = canonical(k.id, "kind_id"); err != nil {
			return k, err
		}
	}
	f, o := int(in.GetFrequency()), int(in.GetOffice())
	if f < 1 || f >= len(frequencies) {
		return k, command.Invalid("frequency")
	}
	if o < 1 || o >= len(offices) {
		return k, command.Invalid("office")
	}
	k.frequency, k.office = frequencies[f], offices[o]
	if k.frequency != everyYears {
		k.years = 0
	} else if k.years < 1 || k.years > 20 {
		return k, command.Invalid("every_years")
	}
	if k.warnDays < 1 || k.warnDays > 365 {
		return k, command.Invalid("warn_days")
	}
	if k.archive && k.bin {
		return k, command.Invalid("bin")
	}
	if in.KeptYears != nil {
		years := int(in.GetKeptYears())
		if years < 0 || years > 50 {
			return k, command.Invalid("kept_years")
		}
		k.kept = &years
	}
	sc := in.GetScope()
	for _, x := range []struct {
		from []string
		to   *[]string
	}{{sc.GetSiteIds(), &k.sites}, {sc.GetLevelIds(), &k.levels}, {sc.GetStudentIds(), &k.students}, {sc.GetUserIds(), &k.users}} {
		for _, id := range x.from {
			if id, err = canonical(id, "scope"); err != nil {
				return k, err
			}
			*x.to = append(*x.to, id)
		}
	}
	var known bool
	if k.roles, known = rolesOf(sc.GetRoles()); !known {
		return k, command.Invalid("scope")
	}
	// What a kind of the other sort of people has is none of it.
	if k.side == team {
		k.coachReads, k.teamReads, k.levels, k.grades, k.classes, k.students = false, false, nil, nil, nil, nil
	} else {
		k.roles, k.users = 0, nil
	}
	if len(k.sites)+len(k.users)+len(k.levels)+len(k.grades)+len(k.classes)+len(k.students) > maxScope || k.onlyPeople && len(k.students)+len(k.users) == 0 ||
		slices.ContainsFunc(k.grades, func(g int32) bool { return g < 0 || g > 12 }) || slices.ContainsFunc(k.classes, func(c string) bool { return c == "" || len(c) > 60 }) {
		return k, command.Invalid("scope")
	}
	if !k.onlyPeople {
		k.students, k.users = nil, nil
	}
	l := in.GetLetter()
	if k.letter.text, err = command.Text("notice_text", l.GetText(), 2000); err != nil {
		return k, err
	}
	var ok bool
	if l.GetSendOn() != nil {
		if k.letter.sendOn, ok = command.Day(l.GetSendOn()); !ok {
			return k, command.Invalid("send_on")
		}
	}
	if l.GetDueOn() != nil {
		if k.letter.dueOn, ok = command.Day(l.GetDueOn()); !ok {
			return k, command.Invalid("due_on")
		}
	}
	if !k.letter.dueOn.IsZero() && (k.letter.sendOn.IsZero() || k.letter.dueOn.Before(k.letter.sendOn)) {
		return k, command.Invalid("due_on")
	}
	if k.letter.remindDays = int(l.GetRemindDays()); k.letter.remindDays < 0 || k.letter.remindDays > 90 || k.letter.remindDays > 0 && k.letter.dueOn.IsZero() {
		return k, command.Invalid("remind_days")
	}
	return k, nil
}

// SaveDocumentKind adds or changes a kind. See the contract in documents.proto.
func (s *Service) SaveDocumentKind(ctx context.Context, req *corev1.SaveDocumentKindRequest) (*corev1.SaveDocumentKindResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	k, err := wanted(req.GetKind())
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveDocumentKindResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveDocumentKind", out, func(tx pgx.Tx, now time.Time) error {
		if err := fresh(ctx, tx, now, p, sight{role: asAdmin}); err != nil {
			return err
		}
		var was kind
		if k.id == "" {
			k.id = uuid.New().String()
		} else {
			if was, err = hold(ctx, tx, k.id); err != nil {
				return err
			}
			if was.side != k.side {
				return command.Invalid("team")
			}
			if was.version != k.version {
				return command.Stale()
			}
			// What was promised to stay does: with documents a kind stops archiving only when none of them could go by it.
			if was.archive && !k.archive && was.documents > 0 {
				return command.Refused("archived")
			}
			// Keeping it shorter, or for years in the place of ever, deletes for good what is over by then: she hears first how much that is.
			if k.kept != nil && (was.kept == nil || *k.kept < *was.kept) {
				n, err := was.ending(ctx, tx, now, *k.kept)
				if err != nil {
					return err
				}
				if n > req.GetConfirmedDeletions() {
					out.Deletes = n
					return command.ErrNothing
				}
			}
		}
		if err := s.write(ctx, tx, now, k, was, req.GetRemoveLetterFile()); err != nil {
			return err
		}
		is, err := readKinds(ctx, tx, "", k.id)
		if err != nil {
			return err
		}
		out.Kind = is[0].proto()
		if err := audited(ctx, tx, now, p, was.text(), is[0].text()); err != nil {
			return err
		}
		return announce(ctx, tx, now)
	})
}

// ending is how many documents the next night deletes for good when the kind keeps them for so many years after somebody has left.
func (k kind) ending(ctx context.Context, tx pgx.Tx, now time.Time, years int) (n int32, err error) {
	left, err := k.side.gone(ctx, tx, now)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `SELECT count(*) FROM `+k.side.store.Sealed.Table+` WHERE kind_id = $1::uuid AND `+k.side.id()+` = ANY($2::uuid[])`,
		k.id, over(left, years, command.Today(now).AddDate(0, 0, 1))).Scan(&n)
	return n, err
}

// hold locks a kind and reads it; NOT_FOUND "kind" for none.
func hold(ctx context.Context, tx pgx.Tx, id string) (kind, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM document_kinds WHERE kind_id = $1::uuid FOR UPDATE`, id); err != nil {
		return kind{}, err
	}
	list, err := readKinds(ctx, tx, "", id)
	if err != nil {
		return kind{}, err
	}
	if len(list) == 0 {
		return kind{}, command.Missing("kind")
	}
	return list[0], nil
}

func (s *Service) write(ctx context.Context, tx pgx.Tx, now time.Time, k, was kind, dropFile bool) error {
	l := k.letter
	// Another day begins the letter anew: the office is reminded again, and it can go out again.
	anew := !l.sendOn.Equal(was.letter.sendOn)
	var remind, every *int
	if l.remindDays > 0 {
		remind = &l.remindDays
	}
	if k.years > 0 {
		every = &k.years
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO document_kinds (kind_id, name, required, frequency, every_years, warn_days, paper_ok, archive, bin, internal, coach_reads, team_reads, office, kept_years, only_people,
		                            stopped, notice_text, send_on, due_on, remind_days, about)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $22)
		ON CONFLICT (kind_id) DO UPDATE SET name = $2, required = $3, frequency = $4, every_years = $5, warn_days = $6, paper_ok = $7, archive = $8, bin = $9, internal = $10, coach_reads = $11,
		    team_reads = $12, office = $13, kept_years = $14, only_people = $15, stopped = $16, notice_text = $17, send_on = $18, due_on = $19, remind_days = $20,
		    hinted_on = CASE WHEN $21 THEN NULL ELSE document_kinds.hinted_on END, sent_at = CASE WHEN $21 THEN NULL ELSE document_kinds.sent_at END,
		    reminded_on = CASE WHEN $21 THEN NULL ELSE document_kinds.reminded_on END,
		    overdue_on = CASE WHEN document_kinds.due_on IS DISTINCT FROM $19 THEN NULL ELSE document_kinds.overdue_on END,
		    row_version = document_kinds.row_version + 1`,
		k.id, k.name, k.required, k.frequency, every, k.warnDays, k.paper, k.archive, k.bin, k.internal, k.coachReads, k.teamReads, k.office, k.kept, k.onlyPeople, k.stopped,
		l.text, none(l.sendOn), none(l.dueOn), remind, anew, k.side.about)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return status.Error(codes.AlreadyExists, "name")
	}
	if err != nil {
		return err
	}
	if dropFile && was.letter.file != "" {
		if err := dropLetterFile(ctx, tx, now, was); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM document_kind_scopes WHERE kind_id = $1::uuid`, k.id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO document_kind_scopes (kind_id, site_id, level_id, grade, class_name, student_id, role, user_id)
		SELECT DISTINCT $1::uuid, x.* FROM (
		    SELECT unnest($2::uuid[]), NULL::uuid, NULL::smallint, NULL, NULL::uuid, NULL::integer, NULL::uuid
		    UNION ALL SELECT NULL, unnest($3::uuid[]), NULL, NULL, NULL, NULL, NULL
		    UNION ALL SELECT NULL, NULL, unnest($4::smallint[]), NULL, NULL, NULL, NULL
		    UNION ALL SELECT NULL, NULL, NULL, unnest($5::text[]), NULL, NULL, NULL
		    UNION ALL SELECT NULL, NULL, NULL, NULL, unnest($6::uuid[]), NULL, NULL
		    UNION ALL SELECT NULL, NULL, NULL, NULL, NULL, unnest($7::integer[]), NULL
		    UNION ALL SELECT NULL, NULL, NULL, NULL, NULL, NULL, unnest($8::uuid[])) x`, k.id, k.sites, k.levels, k.grades, k.classes, k.students, k.roles.Each(), k.users)
	if errors.As(err, &pg) && pg.Code == "23503" {
		return command.Invalid("scope")
	}
	return err
}

// dropLetterFile takes the file from behind the letter.
func dropLetterFile(ctx context.Context, tx pgx.Tx, now time.Time, k kind) error {
	if _, err := tx.Exec(ctx, `UPDATE document_kinds SET notice_name = '', notice_type = '', notice_sha256 = NULL, row_version = row_version + 1 WHERE kind_id = $1::uuid`, k.id); err != nil {
		return err
	}
	return k.fileUnused(ctx, tx, now)
}

// fileUnused leaves the file that lay behind the letter to the clean-up.
func (k kind) fileUnused(ctx context.Context, tx pgx.Tx, now time.Time) error {
	if k.letter.file == "" {
		return nil
	}
	return blob.MarkUnused(ctx, tx, now, []string{k.letter.file})
}

func audited(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, before, after string) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.DocumentKindChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: "document_kind", Before: before, After: after})
}

// RemoveDocumentKind removes a kind without documents. See the contract in documents.proto.
func (s *Service) RemoveDocumentKind(ctx context.Context, req *corev1.RemoveDocumentKindRequest) (*corev1.RemoveDocumentKindResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := canonical(req.GetKindId(), "kind_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.RemoveDocumentKindResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveDocumentKind", out, func(tx pgx.Tx, now time.Time) error {
		if err := fresh(ctx, tx, now, p, sight{role: asAdmin}); err != nil {
			return err
		}
		k, err := hold(ctx, tx, id)
		if err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_document_marks WHERE kind_id = $1::uuid) OR EXISTS (SELECT 1 FROM staff_document_marks WHERE kind_id = $1::uuid)`, id).Scan(&used); err != nil {
			return err
		}
		if used || k.documents > 0 {
			return command.Refused("in_use")
		}
		if k.letter.file != "" {
			if err := dropLetterFile(ctx, tx, now, k); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM document_kinds WHERE kind_id = $1::uuid`, id); err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, k.text(), ""); err != nil {
			return err
		}
		return announce(ctx, tx, now)
	})
}

// Uses says which sites and levels the kinds name, so the settings keep them (settings.Usage).
type Uses struct{}

// ListUses implements settings.Usage.
func (Uses) ListUses(ctx context.Context, db settings.Querier, _ time.Time) (settings.Uses, error) {
	out := settings.Uses{Sites: map[string]int{}, Levels: map[string]int{}}
	rows, err := db.Query(ctx, `SELECT coalesce(site_id::text, ''), coalesce(level_id::text, ''), count(*) FROM document_kind_scopes WHERE num_nonnulls(site_id, level_id) = 1 GROUP BY site_id, level_id`)
	if err != nil {
		return out, err
	}
	var site, level string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&site, &level, &n}, func() error {
		if site != "" {
			out.Sites[site] += n
		} else {
			out.Levels[level] += n
		}
		return nil
	})
	return out, err
}
