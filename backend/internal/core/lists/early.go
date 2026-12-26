package lists

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The class list and the coach list of the school year in preparation (REQ-CUST-GOV-062, -079, -080; UJ-07.S23, S41 to S44, E33, E40). The office reads
// them whole; whoever of the team has the part (yearparts.Readers) reads the children of the sites and levels where she works, and never one of her own.
// The same two lists are the content of the parts, so what the team is told of is what the pages show.

// has reports whether the viewer reads a part of the year in preparation.
func (r Reader) has(ctx context.Context, db people.Querier, v Viewer, part yearparts.Part, yearID string) (bool, error) {
	if v.Roles&authz.Office != 0 {
		return true, nil
	}
	if v.Roles&yearparts.ReadBy(part) == 0 {
		return false, nil
	}
	years, err := yearparts.Years(ctx, db, r.Now, part, v.UserID)
	return slices.Contains(years, yearID), err
}

// hides reports whether a list of the year leaves out what belongs to a part that the viewer does not have.
func (r Reader) hides(ctx context.Context, db people.Querier, v Viewer, y Year, part yearparts.Part) (bool, error) {
	if !y.Prepared {
		return false, nil
	}
	has, err := r.has(ctx, db, v, part, y.ID)
	return !has, err
}

// prepared are the children of the year in preparation whom the viewer reads on the list of the action: with their class for whoever has the classes and
// with their coach for whoever has the coaches. Nothing else of a child who only comes then is in it.
func (r Reader) prepared(ctx context.Context, db people.Querier, y Year, v Viewer, action authz.Action) (Seen, error) {
	part, other := yearparts.Classes, yearparts.Coaches
	if action == authz.ActionCoachList {
		part, other = other, part
	}
	if has, err := r.has(ctx, db, v, part, y.ID); err != nil || !has {
		return Seen{}, err
	}
	list, err := inYear(ctx, db, y.ID)
	if err != nil {
		return Seen{}, err
	}
	sees, err := seesOf(ctx, db, r.Now, part, list, []string{v.UserID})
	if err != nil {
		return Seen{}, err
	}
	hidden, err := r.hides(ctx, db, v, y, other)
	if err != nil {
		return Seen{}, err
	}
	out := Seen{List: []people.ListedStudent{}}
	for i, c := range list {
		if !sees[i][v.UserID] {
			continue
		}
		switch {
		case hidden && other == yearparts.Coaches:
			c.CoachID, c.CoachName = "", ""
		case hidden:
			c.ClassID, c.ClassName = "", ""
		}
		out.List = append(out.List, c)
	}
	return out, nil
}

// firstSite is the site of a class without one, as for the lists of a year that runs; "" while the school has none.
func firstSite(ctx context.Context, db people.Querier) (id string, err error) {
	if err := db.QueryRow(ctx, `SELECT coalesce((SELECT site_id::text FROM sites ORDER BY site_id LIMIT 1), '')`).Scan(&id); err != nil {
		return "", fmt.Errorf("lists: reading the first site: %w", err)
	}
	return id, nil
}

// classesOf are the site and the teacher of the classes of a year, by class.
func classesOf(ctx context.Context, db people.Querier, yearID string) (map[string]schoolyear.Class, error) {
	classes, err := schoolyear.Classes(ctx, db, yearID)
	if err != nil {
		return nil, err
	}
	first, err := firstSite(ctx, db)
	if err != nil {
		return nil, err
	}
	out := map[string]schoolyear.Class{}
	for _, c := range classes {
		if c.SiteID == "" {
			c.SiteID = first
		}
		out[c.ID] = c
	}
	return out, nil
}

// inYear are the children who are in the year in preparation, by last name.
func inYear(ctx context.Context, db people.Querier, yearID string) ([]people.ListedStudent, error) {
	all, err := schoolyear.Students(ctx, db, yearID, "")
	if err != nil {
		return nil, err
	}
	classes, err := classesOf(ctx, db, yearID)
	if err != nil {
		return nil, err
	}
	var out []people.ListedStudent
	for _, s := range all {
		if s.Present() {
			out = append(out, people.ListedStudent{ID: s.StudentID, FirstName: s.FirstName, LastName: s.LastName, ClassID: s.ClassID, ClassName: s.ClassName,
				SiteID: classes[s.ClassID].SiteID, LevelID: s.LevelID, CoachID: s.CoachID, CoachName: s.CoachName})
		}
	}
	return out, nil
}

// coachesOf are the coaches of a list of the year; those of the year in preparation are the ones its children have there.
func (r Reader) coachesOf(ctx context.Context, db people.Querier, y Year, list []people.ListedStudent, choice bool) ([]people.CoachPlaces, error) {
	if !y.Prepared {
		return people.CoachesOn(ctx, db, y.Day, r.today(), choice)
	}
	classes, err := classesOf(ctx, db, y.ID)
	if err != nil {
		return nil, err
	}
	ids, sites := []string{}, []string{}
	for _, c := range list {
		if c.CoachID != "" {
			ids, sites = append(ids, c.CoachID), append(sites, c.SiteID)
		}
	}
	shown := len(ids)
	for _, c := range classes {
		if c.TeacherID != "" {
			ids, sites = append(ids, c.TeacherID), append(sites, c.SiteID)
		}
	}
	rows, err := db.Query(ctx, `
		WITH known AS (SELECT coach::uuid AS coach, NULLIF(site, '') AS site, n <= $3 AS shown FROM unnest($1::text[], $2::text[]) WITH ORDINALITY AS k (coach, site, n))
		SELECT u.user_id::text, u.first_name, u.last_name, coalesce(array_agg(DISTINCT k.site) FILTER (WHERE k.site IS NOT NULL), '{}'), may_coach(u.user_id)
		FROM users u LEFT JOIN known k ON k.coach = u.user_id
		GROUP BY u.user_id, u.first_name, u.last_name HAVING bool_or(k.shown) OR $4 AND may_coach(u.user_id)
		ORDER BY u.first_name COLLATE "und-x-icu", u.last_name COLLATE "und-x-icu", u.user_id`, ids, sites, shown, choice)
	if err != nil {
		return nil, fmt.Errorf("lists: reading the coaches: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[people.CoachPlaces])
}

// where is a site and a level; "" is every one of them.
type where struct{ site, level string }

func (w where) meets(o where) bool {
	return (w.site == "" || o.site == "" || w.site == o.site) && (w.level == "" || o.level == "" || w.level == o.level)
}

// seesOf returns for each child who of the accounts reads her on the list of a part:
//   - the office every child, her own too; whoever else is linked to a child as a guardian does not read her here;
//   - the children she coaches herself, or on the class list those of the class she leads;
//   - the others where she works (staff_places), and without such a place those of the sites and levels where she has a child, today or next year; whoever has
//     none there either reads all of them, unless the school shows the teachers only the children of their own site;
//   - nobody a child whom a pickup restriction keeps from her.
func seesOf(ctx context.Context, db people.Querier, now time.Time, part yearparts.Part, list []people.ListedStudent, users []string) ([]map[string]bool, error) {
	out := make([]map[string]bool, len(list))
	students := make([]string, len(list))
	for i, c := range list {
		out[i], students[i] = map[string]bool{}, c.ID
	}
	users = append([]string{}, users...)
	today := duty.DayOf(now)
	works, leads, err := workOf(ctx, db, today, users)
	if err != nil {
		return nil, err
	}
	own, err := people.KeptFrom(ctx, db, today, students)
	if err != nil {
		return nil, err
	}
	s, err := ReadSettings(ctx, db, false)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, r.bits & $3 <> 0, r.bits & $4 <> 0,
		       ARRAY(SELECT x::text FROM unnest($5::uuid[]) AS x WHERE pickup_restricted(x, u.user_id, daterange($6::date, NULL)))
		FROM users u CROSS JOIN LATERAL (SELECT roles_at(u.user_id, u.roles, $2) AS bits) r WHERE u.user_id = ANY($1::uuid[])`,
		users, now, int32(authz.Office), int32(authz.RoleTeacher), students, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("lists: reading who reads the children: %w", err)
	}
	var id string
	var office, teacher bool
	var banned []string
	if _, err := pgx.ForEachRow(rows, []any{&id, &office, &teacher, &banned}, func() error {
		everywhere := len(works[id]) == 0 && !(teacher && s.TeachersOwnSite)
		for i, c := range list {
			hers := part == yearparts.Coaches && c.CoachID == id || part == yearparts.Classes && c.ClassID != "" && leads[c.ClassID] == id
			at := where{c.SiteID, c.LevelID}
			out[i][id] = !slices.Contains(banned, c.ID) && (office || !own[c.ID][id] && (hers || everywhere || slices.ContainsFunc(works[id], at.meets)))
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("lists: reading who reads the children: %w", err)
	}
	return out, nil
}

// workOf says for each of the accounts where she works, and who leads which class of the year in preparation.
func workOf(ctx context.Context, db people.Querier, today time.Time, users []string) (works map[string][]where, leads map[string]string, err error) {
	works, leads = map[string][]where{}, map[string]string{}
	set := map[string]bool{}
	var id string
	var at where
	rows, err := db.Query(ctx, `SELECT user_id::text, coalesce(site_id::text, ''), coalesce(level_id::text, '') FROM staff_places WHERE user_id = ANY($1::uuid[])`, users)
	if err != nil {
		return nil, nil, fmt.Errorf("lists: reading where the staff work: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&id, &at.site, &at.level}, func() error {
		works[id], set[id] = append(works[id], at), true
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("lists: reading where the staff work: %w", err)
	}
	add := func(id string, at where) {
		if id != "" && !set[id] && slices.Contains(users, id) && !slices.Contains(works[id], at) {
			works[id] = append(works[id], at)
		}
	}
	list, err := people.EnrolledStudents(ctx, db, today)
	if err != nil {
		return nil, nil, err
	}
	teachers := map[string]string{}
	rows, err = db.Query(ctx, `SELECT class_id::text, class_teacher_user_id::text FROM classes WHERE class_teacher_user_id = ANY($1::uuid[]) AND archived_at IS NULL`, users)
	if err != nil {
		return nil, nil, fmt.Errorf("lists: reading the class teachers: %w", err)
	}
	var class string
	if _, err := pgx.ForEachRow(rows, []any{&class, &id}, func() error { teachers[class] = id; return nil }); err != nil {
		return nil, nil, fmt.Errorf("lists: reading the class teachers: %w", err)
	}
	y, ok, err := schoolyear.InPreparation(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	if ok {
		classes, err := classesOf(ctx, db, y.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, c := range classes {
			leads[c.ID] = c.TeacherID
		}
		next, err := inYear(ctx, db, y.ID)
		if err != nil {
			return nil, nil, err
		}
		list = append(list, next...)
	}
	for _, c := range list {
		add(c.CoachID, where{c.SiteID, c.LevelID})
		if c.ClassID != "" {
			add(teachers[c.ClassID], where{c.SiteID, c.LevelID})
		}
	}
	return works, leads, nil
}

// EarlyCoaches is which coach has which child of the next school year, as a part that the team reads before its release.
func EarlyCoaches() yearparts.Content { return early{yearparts.Coaches} }

// EarlyClasses is the classes of the next school year with their children, as such a part.
func EarlyClasses() yearparts.Content { return early{yearparts.Classes} }

type early struct{ part yearparts.Part }

// The categories of the notices about the two parts.
const (
	CategoryCoaches = "year_coaches"
	CategoryClasses = "year_classes"
)

func (e early) Category() string {
	if e.part == yearparts.Coaches {
		return CategoryCoaches
	}
	return CategoryClasses
}

func (early) New() proto.Message { return &corev1.YearPartChild{} }

// Entries are the children of the year with what the part says about each and nothing of the other part. Nothing of it is a draft: what is still open is a
// matter of the preparation (schoolyear.Open), which prevents nothing.
func (e early) Entries(ctx context.Context, tx pgx.Tx, yearID string) (out []yearparts.Entry, drafts, finishable int, err error) {
	list, err := inYear(ctx, tx, yearID)
	if err != nil {
		return nil, 0, 0, err
	}
	sites, levels, err := places(ctx, tx, list)
	if err != nil {
		return nil, 0, 0, err
	}
	names := map[string]string{}
	for _, x := range sites {
		names[x.ID] = x.Name
	}
	for _, x := range levels {
		names[x.ID] = x.Name
	}
	short := people.ShortNames(list)
	for _, c := range list {
		x := &corev1.YearPartChild{LevelId: c.LevelID, LevelName: names[c.LevelID], SiteId: c.SiteID, SiteName: names[c.SiteID]}
		if e.part == yearparts.Coaches {
			x.Name, x.CoachUserId, x.CoachName = short[c.ID], c.CoachID, c.CoachName
		} else {
			x.Name, x.ClassId, x.ClassName = c.FirstName+" "+c.LastName, c.ClassID, c.ClassName
		}
		out = append(out, yearparts.Entry{ID: c.ID, Student: c.ID, State: x})
	}
	return out, 0, 0, nil
}

// Sees is the same answer as that of the page.
func (e early) Sees(ctx context.Context, tx pgx.Tx, now time.Time, list []yearparts.Entry, users []string) ([]map[string]bool, error) {
	children := make([]people.ListedStudent, len(list))
	for i, x := range list {
		c := x.State.(*corev1.YearPartChild)
		children[i] = people.ListedStudent{ID: x.ID, ClassID: c.GetClassId(), SiteID: c.GetSiteId(), LevelID: c.GetLevelId(), CoachID: c.GetCoachUserId()}
	}
	return seesOf(ctx, tx, now, e.part, children, users)
}

// Same: another coach is a change of the coaches, another class or level one of the classes. Another name of a child, a class or a person is none.
func (e early) Same(a, b proto.Message) bool {
	x, y := a.(*corev1.YearPartChild), b.(*corev1.YearPartChild)
	if e.part == yearparts.Coaches {
		return x.GetCoachUserId() == y.GetCoachUserId()
	}
	return x.GetClassId() == y.GetClassId() && x.GetLevelId() == y.GetLevelId()
}

func (early) About(state proto.Message) string { return state.(*corev1.YearPartChild).GetName() }

func (early) Put(change *corev1.YearPartChange, before, after proto.Message) {
	change.ChildBefore, _ = before.(*corev1.YearPartChild)
	change.ChildAfter, _ = after.(*corev1.YearPartChild)
}

func (early) Finish(context.Context, pgx.Tx, session.Principal, time.Time, string) (int32, error) {
	return 0, nil
}

func (early) Opened(context.Context, pgx.Tx, *notify.Batch, time.Time, string) error { return nil }

// Register registers the texts of the notices about the two parts. They go to the team; what names children disappears for a reader whom a pickup restriction
// names for one of them (notify.Renderer.Children).
func Register(notices *notify.Registry) {
	for _, e := range []early{{yearparts.Coaches}, {yearparts.Classes}} {
		what, page, part := i18n.PartCoaches, "/lists/coaches", "coaches"
		if e.part == yearparts.Classes {
			what, page, part = i18n.PartClasses, "/lists/classes", "classes"
		}
		for kind, key := range map[string]i18n.Key{yearparts.KindOpen: i18n.NoticePartOpen, yearparts.KindWithdrawn: i18n.NoticePartWithdrawn,
			yearparts.KindDeadline: i18n.NoticePartDeadline, yearparts.KindNews: i18n.NoticePartNews, yearparts.KindTold: i18n.NoticePartTold,
			yearparts.KindReminder: i18n.NoticePartReminder, yearparts.KindFeedback: i18n.NoticePartFeedback} {
			notify.RegisterTopic(e.Category()+kind, i18n.NoticeTopicNextYear)
			names := kind == yearparts.KindNews || kind == yearparts.KindTold || kind == yearparts.KindFeedback
			r := notify.Renderer{View: authz.StaffRoles, Children: names, Render: func(l i18n.Locale, v notify.View) notify.Text {
				args := map[string]string{"part": i18n.T(l, what, map[string]string{"year": v.Params.Subject}), "by": v.By, "after": v.Params.After, "about": v.Params.Before}
				k, link := key, page+"?year="+v.RelatedID
				switch {
				case kind == yearparts.KindOpen && v.Params.After != "":
					k = i18n.NoticePartOpenUntil
				case kind == yearparts.KindWithdrawn:
					link = page
				case kind == yearparts.KindFeedback:
					link = "/school-year/team/" + part + "?year=" + v.RelatedID
					if v.Params.Before != "" {
						k = i18n.NoticePartFeedbackOn
					}
				}
				return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicNextYear, nil), What: i18n.T(l, k, args), Link: link}
			}}
			if kind == yearparts.KindFeedback {
				r.View = authz.RoleSchoolAdmin
			}
			notices.Register(e.Category()+kind, r)
		}
	}
}
