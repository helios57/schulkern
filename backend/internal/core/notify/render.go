package notify

import (
	"maps"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The renderers of the notification list (slice 1A.9; ADR-08, OVERVIEW: "each feature registers a
// renderer, so the shell's notification list loads no feature code"). A row holds only the kind, its
// subject and the kind's parameters; the text is made when the list is read, in the reader's
// language, by the renderer of the kind. The core registers its own kinds (NewRegistry); an enabled
// feature registers its kinds at start. A kind without a renderer is not listed (a feature that is
// off keeps its rows, ADR-24).

// Student is the student an entry names (its subject, or the related record of a guardian's link),
// with what decides whether the reader may still see her.
type Student struct {
	ID, FirstName, LastName string
	Sight                   authz.StudentSight
	// Keeps: the reader is a guardian who acts for the student (custody or academic view), not one who only pays or picks her up.
	Keeps bool
}

// Name is the student's full name.
func (s Student) Name() string { return s.FirstName + " " + s.LastName }

// View is what a renderer knows of one entry.
type View struct {
	Kind        string
	SubjectKind string
	SubjectID   string
	RelatedID   string
	Params      Params
	// Student is the student the entry names; nil when it names none or she was deleted.
	Student *Student
	// Visitor is the name of the visit the entry is about ("Sara W."), "" once it is over.
	Visitor string
	// Reader is who reads the list.
	Reader authz.Subject
	// By is who made the change, with the role ("Karin Tobler (Schulleitung)"), as the entry names her.
	By string
	// RoleNames are the school's own names of the roles.
	RoleNames i18n.RoleNames
}

// Text is an entry as its page shows it: the topic, what changed, the app's path of its subject, and the text of the button that leads there. A renderer leaves
// Button empty: the list fills it (leads.go).
type Text struct {
	Topic, What, Link, Button string
}

// Renderer renders the entries of one kind.
type Renderer struct {
	// AboutStudent: the entry is about the student it names, and it is listed only while the reader
	// may still see her (authz.SeesStudent; PROFILES §3). An entry that is not is about the reader's
	// own account alone (the notice that a link was removed stays when the child is gone).
	AboutStudent bool
	// MessageInText: the text says what Params.Message holds in words of its own, or it is a name, so the list never shows it as the message of the
	// person who made the change. A message that stands in the text as it is needs no mark (Registry.Message).
	MessageInText bool
	// Own: the entry is also written to a guardian about a matter of her own (her rights, her conference), with her account as the subject and the
	// student as the other record. Nothing else about a student is listed for a reader whom a pickup restriction names for her, in no role, also
	// when the restriction begins later (REQ-CUST-SAFE-012): a new kind is closed to her.
	Own bool
	// Whereabouts: the entry tells when or where a student is without naming her (an offering of her plan moved). It disappears for a guardian
	// whom a pickup restriction names for any student.
	Whereabouts bool
	// Children: the text holds the names of several students, for a member of the staff. It disappears for a reader whom a pickup restriction names
	// for any student, in every role.
	Children bool
	// Care: it is also for the care staff, about a child at the school whose matter they share with a teacher (a conference with her parents). Every other
	// entry about a student is closed to them.
	Care bool
	// AfterLeaving: the office finds it also when the child has left the school, because it still has something to do or to know then (a permission that ends,
	// photos outside Schulkern). Every other entry about her leaves the lists of the staff with her.
	AfterLeaving bool
	Render       func(l i18n.Locale, v View) Text
	// View is the role the notice is for, when it is for one alone (the coach's notice of a submitted plan), or the roles of the office: a
	// reader with several roles opens it in that view, the first of them she has. Without it an entry about a child of hers opens in her view as a guardian.
	View authz.Role
}

// Registry holds the renderer of every kind. It is filled at start, before the server serves.
type Registry struct {
	renderers map[string]Renderer
	// week: the start page of a family shows the week of a child.
	week bool
}

// FamilyWeek is called by the feature that puts the week of a child on the start page of the family, so its notices say so.
func (r *Registry) FamilyWeek() { r.week = true }

// NewRegistry returns the registry with the core's kinds.
func NewRegistry() *Registry {
	r := &Registry{renderers: map[string]Renderer{}}
	r.Register(KindCoachChanged, Renderer{AboutStudent: true, Render: renderCoach})
	r.Register(KindContactRoleGone, Renderer{AboutStudent: true, Render: renderContactRole})
	r.Register(KindGuardianLinked, Renderer{AboutStudent: true, Own: true, Render: renderGuardian(i18n.NoticeGuardianLinked)})
	r.Register(KindGuardianFlags, Renderer{AboutStudent: true, Own: true, Render: renderGuardian(i18n.NoticeGuardianFlags)})
	r.Register(KindGuardianUnlinked, Renderer{Own: true, Render: renderGuardian(i18n.NoticeGuardianUnlinked)})
	r.Register(KindRolesChanged, Renderer{Render: renderRoles})
	r.Register(KindChoreAssigned, Renderer{AboutStudent: true, Render: renderChore(i18n.NoticeChoreAssigned, i18n.NoticeChoreAssignedOwn)})
	r.Register(KindChoreRemoved, Renderer{AboutStudent: true, Render: renderChore(i18n.NoticeChoreRemoved, i18n.NoticeChoreRemovedOwn)})
	r.Register(KindClassTeacherChanged, Renderer{Render: renderClassTeacher, View: authz.RoleTeacher})
	r.Register(KindStudentLevel, Renderer{AboutStudent: true, Render: renderLevel})
	r.Register(KindStudentClass, Renderer{AboutStudent: true, Render: renderStudentClass})
	r.Register(KindAPIKeyRevoked, Renderer{Render: renderAPIKeyRevoked})
	r.Register(KindAPIAccessNarrowed, Renderer{Render: renderAPIAccess})
	r.Register(KindCoachDeputy, Renderer{MessageInText: true, Render: renderDeputy, View: authz.RoleTeacher})
	r.Register(KindCoachDeputyOffice, Renderer{MessageInText: true, Render: renderDeputy, View: authz.RoleSchoolAdmin})
	r.Register(KindCoachDeputyFamily, Renderer{MessageInText: true, AboutStudent: true, Render: renderDeputy})
	r.Register(KindLanguageOff, Renderer{Render: renderLanguageOff})
	r.Register(KindProviderOff, Renderer{Render: renderProviderOff})
	r.Register(KindCalendarRenewed, Renderer{Render: renderCalendar})
	r.Register(KindStudentCalendarRenewed, Renderer{AboutStudent: true, Render: renderCalendar})
	r.Register(KindRecoveryOpened, Renderer{Render: renderRecovery})
	r.Register(KindRecoveryDecided, Renderer{Render: renderRecovery})
	r.Register(KindRecoveryOwn, Renderer{Render: renderOwnRecovery})
	r.Register(KindStaffExit, Renderer{Render: renderExit})
	r.Register(KindRoleDays, Renderer{Render: renderRoleDays, View: authz.RoleSchoolAdmin})
	r.Register(KindStaffHandover, Renderer{Render: renderHandover})
	r.Register(KindStaffPlan, Renderer{Render: renderStaff})
	r.Register(KindStaffDay, Renderer{MessageInText: true, Render: renderStaff})
	r.Register(KindStaffAway, Renderer{Render: renderStaff})
	r.Register(KindVisit, Renderer{Render: renderVisit})
	return r
}

// renderOwnRecovery tells the person that somebody opened a recovery of her account, or that it ended.
func renderOwnRecovery(l i18n.Locale, v View) Text {
	key := i18n.NoticeRecoveryOwn
	if v.Params.After != "" {
		key = i18n.NoticeRecoveryOwnEnded
	}
	what := i18n.T(l, key, nil)
	if v.Params.After == "ENDED" {
		what += " " + i18n.T(l, i18n.MailRecoveryUnchanged, nil)
	}
	return Text{Topic: i18n.T(l, i18n.NoticeTopicRecovery, nil), Link: "/account", What: what}
}

// renderRecovery: "Für Lukas Meier eröffnet, wartet auf deine Bewilligung" to a school admin, and what became of it to
// the opener; both lead to the staff member's page.
func renderRecovery(l i18n.Locale, v View) Text {
	key := i18n.NoticeRecoveryOpened
	switch v.Params.After {
	case "APPROVED":
		key = i18n.NoticeRecoveryApproved
	case "DECLINED":
		key = i18n.NoticeRecoveryDeclined
	case "REPLACED":
		key = i18n.NoticeRecoveryReplaced
	case "EXPIRED":
		key = i18n.NoticeRecoveryExpired
	case "CLOSED":
		key = i18n.NoticeRecoveryClosed
	}
	return Text{Topic: i18n.T(l, i18n.NoticeTopicRecovery, nil), Link: "/people/" + v.RelatedID,
		What: i18n.T(l, key, map[string]string{"name": v.Params.Subject})}
}

// renderDeputy: "Petra Lang vertritt Lukas Meier im Coaching vom 02.11. bis 13.11.2026." to the deputy and the coach; the
// family reads "Vom 02.11. bis 13.11.2026 vertritt Petra Lang Lukas Meier als Coach von Nora.", the coachee "… als deinen
// Coach." A change names the old dates, a removal says the coach is the only one again (slice 2D.19).
func renderDeputy(l i18n.Locale, v View) Text {
	p := v.Params
	t := Text{Topic: i18n.T(l, i18n.NoticeTopicDeputy, nil), Link: "/"}
	switch v.Kind {
	case KindCoachDeputyFamily:
		t.Link = v.studentLink()
	case KindCoachDeputyOffice:
		t.Link = "/people/classes"
	}
	from, to := DeputyDays(p.After)
	args := map[string]string{"deputy": p.Subject, "coach": p.Message, "from": from, "to": to}
	set, changed := i18n.NoticeDeputySet, i18n.NoticeDeputyChanged
	if v.Kind == KindCoachDeputyFamily && v.Student != nil {
		args["student"] = v.Student.FirstName
		set, changed = i18n.NoticeDeputySetFamily, i18n.NoticeDeputyChangedFamily
		if v.Student.Sight.Own {
			set, changed = i18n.NoticeDeputySetOwn, i18n.NoticeDeputyChangedOwn
		}
	}
	switch {
	case p.After == "" && p.Before != "":
		args["from"], args["to"] = DeputyDays(p.Before)
		t.What = i18n.T(l, i18n.NoticeDeputyOff, args)
	case p.After == "":
		t.What = i18n.T(l, i18n.NoticeDeputyRemoved, args)
	case p.Before == "":
		t.What = i18n.T(l, set, args)
	default:
		was := deputyWas(l, p.Before, p.After)
		args["before"] = was
		t.What = i18n.T(l, changed, args)
	}
	if n := p.From; n != "" {
		key := i18n.NoticeDeputySome
		if n == "1" {
			key = i18n.NoticeDeputyOne
		}
		t.What += " " + i18n.T(l, key, map[string]string{"n": n})
	}
	return t
}

// DeputyDays formats a deputy's period "2026-11-02|2026-11-13" as "02.11." and "13.11.2026" (the first day with its year
// when the two years differ).
func DeputyDays(period string) (string, string) {
	a, b, _ := strings.Cut(period, "|")
	first, err1 := time.Parse(time.DateOnly, a)
	last, err2 := time.Parse(time.DateOnly, b)
	if err1 != nil || err2 != nil {
		return a, b
	}
	from := first.Format("02.01.")
	if first.Year() != last.Year() {
		from = first.Format("02.01.2006")
	}
	return from, last.Format("02.01.2006")
}

// deputyWas is "bisher bis 13.11.2026" when only the last day changed, "bisher ab 02.11.2026" when only the first, else both.
func deputyWas(l i18n.Locale, before, after string) string {
	ba, bb, _ := strings.Cut(before, "|")
	aa, ab, _ := strings.Cut(after, "|")
	from, to := DeputyDays(before)
	switch {
	case ba == aa:
		return i18n.T(l, i18n.NoticeDeputyWasUntil, map[string]string{"to": to})
	case bb == ab:
		first, _ := time.Parse(time.DateOnly, ba)
		return i18n.T(l, i18n.NoticeDeputyWasFrom, map[string]string{"from": first.Format("02.01.2006")})
	}
	return i18n.T(l, i18n.NoticeDeputyWas, map[string]string{"from": from, "to": to})
}

// renderAPIKeyRevoked: "Dein API-Schlüssel «Unterrichtsplanung» wurde von Karin Tobler (Schulleitung) widerrufen."
func renderAPIKeyRevoked(l i18n.Locale, v View) Text {
	return Text{Topic: i18n.T(l, i18n.NoticeTopicAPI, nil), Link: APIKeysPath,
		What: i18n.T(l, i18n.NoticeAPIKeyRevoked, map[string]string{"name": v.Params.Subject, "by": v.By})}
}

// renderAPIAccess: "Die Schule hat den API-Zugang ausgeschaltet. Deine API-Schlüssel wirken nicht mehr."
func renderAPIAccess(l i18n.Locale, v View) Text {
	key := i18n.NoticeAPIAccessOff
	if v.Params.After == "staff" {
		key = i18n.NoticeAPIAccessStaff
	}
	return Text{Topic: i18n.T(l, i18n.NoticeTopicAPI, nil), Link: APIKeysPath, What: i18n.T(l, key, nil)}
}

// APIKeysPath is the app's page of the own API keys (Konto › API-Zugang).
const APIKeysPath = "/account/api"

// renderLevel: "Timo hat jetzt die Stufe Mittelstufe (bis Ende Schuljahr 2026/27)." or, after a reset, "Timo hat wieder die Stufe
// Unterstufe.". The student reads "Du hast", everyone else the child's first name.
func renderLevel(l i18n.Locale, v View) Text {
	t := Text{Topic: i18n.T(l, i18n.NoticeTopicLevel, nil), Link: v.studentLink()}
	if v.Student == nil {
		return t
	}
	own := v.Student.Sight.Own
	name := v.Student.FirstName // a level is told by the first name to everyone, as the journeys read it
	key := i18n.NoticeLevel
	switch {
	case v.Params.Subject == "" && v.Params.After == "" && own:
		key = i18n.NoticeLevelNoneOwn
	case v.Params.Subject == "" && v.Params.After == "":
		key = i18n.NoticeLevelNone
	case v.Params.Subject == "" && own:
		key = i18n.NoticeLevelResetOwn
	case v.Params.Subject == "":
		key = i18n.NoticeLevelReset
	case own:
		key = i18n.NoticeLevelOwn
	}
	if v.Params.From != "" { // a notice written before issue #361 has no first day
		key += i18n.NoticeLevelFrom
	}
	t.What = i18n.T(l, key, map[string]string{"student": name, "level": v.Params.After, "year": v.Params.Subject, "from": v.Params.From})
	return t
}

// renderStudentClass: "Neue Klasse von Leo: 3. Klasse · 3./4. Klasse (bisher 2. Klasse · Basisstufe)"; the staff read the full name.
func renderStudentClass(l i18n.Locale, v View) Text {
	t := Text{Topic: i18n.T(l, i18n.NoticeTopicClass, nil), Link: v.studentLink()}
	if v.Student == nil {
		return t
	}
	key, name := i18n.NoticeClass, v.Student.Name()
	if v.Student.Sight.Own {
		key = i18n.NoticeClassOwn
	} else if v.family() {
		name = v.Student.FirstName
	}
	p := v.Params
	t.What = i18n.T(l, key, map[string]string{"student": name, "grade": i18n.GradeName(l, p.From), "class": p.After, "old_grade": i18n.GradeName(l, p.Subject), "old_class": p.Before})
	return t
}

// renderClassTeacher: "Klassenlehrperson von «OS 8/9»: Simon Hunziker → Petra Lang", the class in the subject.
func renderClassTeacher(l i18n.Locale, v View) Text {
	p := v.Params
	key := i18n.NoticeClassTeacherChanged
	switch {
	case p.Before == "":
		key = i18n.NoticeClassTeacherSet
	case p.After == "":
		key = i18n.NoticeClassTeacherCleared
	}
	return Text{Topic: i18n.T(l, i18n.NoticeTopicClassTeacher, nil), Link: "/",
		What: i18n.T(l, key, map[string]string{"class": p.Subject, "before": p.Before, "after": p.After})}
}

// renderChore: "Leo hat ein Ämtli: Tafel putzen (Wochen 39–40)", "Mael: Ämtli Znüni-Tisch abräumen entfernt". The family reads the child's first
// name, the student "Du hast", the staff the full name.
func renderChore(key, own i18n.Key) func(i18n.Locale, View) Text {
	return func(l i18n.Locale, v View) Text {
		t := Text{Topic: i18n.T(l, i18n.NoticeTopicChores, nil), Link: "/chores/mine"}
		if v.Student == nil {
			return t
		}
		text := key
		what := map[string]string{"chore": v.Params.After, "weeks": choreTime(l, v.Params), "student": v.Student.Name()}
		if v.Student.Sight.Own {
			text = own
		} else if v.family() {
			what["student"] = v.Student.FirstName
		} else {
			t.Link = "/chores"
		}
		t.What = i18n.T(l, text, what)
		if v.Params.From != "" {
			t.What += i18n.T(l, i18n.NoticeChoreBefore, map[string]string{"chore": v.Params.From})
		}
		return t
	}
}

// choreTime says for how long a chore is given: "Wochen 39–40", "Epoche 2", "12.01.2027".
func choreTime(l i18n.Locale, p Params) string {
	switch p.Subject {
	case ChoreEpoch:
		return i18n.T(l, i18n.ReportEpoch, map[string]string{"n": p.Before})
	case ChoreDay:
		if d, err := time.Parse(time.DateOnly, p.Before); err == nil {
			return d.Format("02.01.2006")
		}
		return p.Before
	}
	first, last, _ := strings.Cut(p.Before, "-")
	if last != "" && last != first {
		return i18n.T(l, i18n.ChoreWeeks, map[string]string{"first": first, "last": last})
	}
	return i18n.T(l, i18n.ChoreWeek, map[string]string{"week": first})
}

// Register adds the renderer of a kind; a second one for the same kind replaces the first.
func (r *Registry) Register(kind string, renderer Renderer) {
	r.renderers[kind] = renderer
}

// Kinds are the registered renderers by kind, for a test that judges every one of them.
func (r *Registry) Kinds() map[string]Renderer { return maps.Clone(r.renderers) }

func (r *Registry) lookup(kind string) (Renderer, bool) {
	renderer, ok := r.renderers[kind]
	return renderer, ok && renderer.Render != nil
}

// family reports whether the reader is the student herself or one of her guardians.
func (v View) family() bool {
	return v.Student != nil && (v.Student.Sight.Own || v.Student.Sight.Guardian)
}

// studentLink is the path of a student for the reader: the office opens her person page, everyone
// else her own start page, where a guardian finds her children.
func (v View) studentLink() string {
	if v.Student != nil && v.Reader.Roles&authz.Office != 0 && !v.family() {
		return "/people/" + v.Student.ID
	}
	return "/"
}

// orNobody is a name, or "nobody" for a coach that is not there.
func orNobody(l i18n.Locale, name string) string {
	if name == "" {
		return i18n.T(l, i18n.NoticeNobody, nil)
	}
	return name
}

// names turns a stored list of names ("custody,academic_view") into the reader's words.
func names(l i18n.Locale, stored string, key func(string) i18n.Key) string {
	if stored == "" {
		return i18n.T(l, i18n.NoticeNone, nil)
	}
	parts := strings.Split(stored, ",")
	for i, p := range parts {
		parts[i] = i18n.T(l, key(p), nil)
	}
	return strings.Join(parts, ", ")
}

// renderCoach: "Coach von Nora: Lukas Meier → Petra Lang". The family reads the child's first name,
// the student "Dein Coach", the staff the full name.
func renderCoach(l i18n.Locale, v View) Text {
	before, after := orNobody(l, v.Params.Before), orNobody(l, v.Params.After)
	t := Text{Topic: i18n.T(l, i18n.NoticeTopicCoach, nil), Link: v.studentLink()}
	switch {
	case v.Student != nil && v.Student.Sight.Own:
		t.What = i18n.T(l, i18n.NoticeCoachOwn, map[string]string{"before": before, "after": after})
	case v.Student != nil:
		name := v.Student.Name()
		if v.family() {
			name = v.Student.FirstName
		}
		t.What = i18n.T(l, i18n.NoticeCoach, map[string]string{"student": name, "before": before, "after": after})
	}
	if v.Params.Subject == CoachLeaves && t.What != "" {
		t.What += ". " + i18n.T(l, i18n.NoticeCoachLeaves, map[string]string{"before": before, "after": after})
	}
	return t
}

// renderContactRole: an emergency contact of a child has no role any more; it names the role, never the contact.
func renderContactRole(l i18n.Locale, v View) Text {
	t := Text{Topic: i18n.T(l, i18n.NoticeTopicContactRole, nil), Link: v.studentLink()}
	if v.Student != nil {
		t.What = i18n.T(l, i18n.NoticeContactRole, map[string]string{"student": v.Student.FirstName, "role": v.Params.Before})
	}
	return t
}

// renderGuardian: a guardian's own link to a child, with her rights before and after.
func renderGuardian(key i18n.Key) func(l i18n.Locale, v View) Text {
	return func(l i18n.Locale, v View) Text {
		student := ""
		if v.Student != nil {
			student = v.Student.Name()
		}
		t := Text{Topic: i18n.T(l, i18n.NoticeTopicGuardian, nil), Link: "/",
			What: i18n.T(l, key, map[string]string{
				"student": student, "before": names(l, v.Params.Before, i18n.FlagKey), "after": names(l, v.Params.After, i18n.FlagKey),
			})}
		if v.Params.From != "" {
			t.What += " " + i18n.T(l, i18n.NoticeGuardianFrom, map[string]string{"date": v.Params.From})
		}
		if v.Params.Until != "" {
			t.What += " " + i18n.T(l, i18n.NoticeGuardianUntil, map[string]string{"date": v.Params.Until})
		}
		return t
	}
}

// renderRoles: a staff member's own roles before and after.
func renderRoles(l i18n.Locale, v View) Text {
	return Text{Topic: i18n.T(l, i18n.NoticeTopicRoles, nil), Link: "/",
		What: i18n.T(l, i18n.NoticeRoles, map[string]string{
			"before": RolesText(l, v.RoleNames, v.Params.Before), "after": RolesText(l, v.RoleNames, v.Params.After),
		})}
}

// rolePriority orders the roles by the one a person is named with ("Karin Tobler (Schulleitung)").
var rolePriority = []authz.Role{
	authz.RoleSchoolAdmin, authz.RoleSecretary, authz.RoleFinanceAdmin, authz.RoleDPOAuditor, authz.RoleTeacher,
	authz.RoleCareStaff, authz.RoleKitchenStaff, authz.RoleBusDriver, authz.RoleStudentOS, authz.RoleGuardian,
}

// By is who made a change, with the role she is named with ("Karin Tobler (Schulleitung)"); the school for none.
func By(l i18n.Locale, own i18n.RoleNames, firstName, lastName string, roles authz.Role) string {
	return by(l, own, firstName, lastName, roles)
}

// by is who made a change, with the role she is named with; the school for none.
func by(l i18n.Locale, own i18n.RoleNames, firstName, lastName string, roles authz.Role) string {
	if firstName == "" && lastName == "" {
		return i18n.T(l, i18n.NoticeBySchool, nil)
	}
	name := strings.TrimSpace(firstName + " " + lastName)
	for _, r := range rolePriority {
		if roles.Has(r) {
			return i18n.T(l, i18n.NoticeBy, map[string]string{"name": name, "role": own.Of(l, r.String())})
		}
	}
	return name
}
