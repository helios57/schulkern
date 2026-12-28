// Package authz decides who may do what: role bitmask + relationship facts +
// device scope, deny by default (AUTH-AND-SECURITY §3; the contract is
// PROFILES §3). Every RPC has exactly one rule in rpcRules (rpc.go); an RPC
// without one is refused, and the matrix test fails on it (matrix_test.go).
package authz

import (
	"slices"
	"strconv"
	"strings"
)

// Role is one bit of users.roles. A person may hold several. The bit values are
// stored and never change; a new role takes the next free bit.
type Role int32

// The roles of AUTH-AND-SECURITY §3, in its order.
const (
	RoleGuardian Role = 1 << iota
	RoleStudentOS
	RoleTeacher
	RoleSecretary
	RoleKitchenStaff
	RoleCareStaff
	RoleBusDriver
	RoleFinanceAdmin
	RoleSchoolAdmin
	RoleDPOAuditor

	allRoles = RoleDPOAuditor<<1 - 1
)

// roleNames are the names of the roles as AUTH-AND-SECURITY §3 writes them, in bit order. They
// travel in WebSocket tickets and match the Role enum of schulkern.core.v1 (ROLE_<name>).
var roleNames = [...]string{
	"GUARDIAN", "STUDENT_OS", "TEACHER", "SECRETARY", "KITCHEN_STAFF",
	"CARE_STAFF", "BUS_DRIVER", "FINANCE_ADMIN", "SCHOOL_ADMIN", "DPO_AUDITOR",
}

// staffRoles must use a second factor on personal sessions (AUTH-AND-SECURITY §1).
const staffRoles = RoleTeacher | RoleSecretary | RoleKitchenStaff | RoleCareStaff | RoleBusDriver |
	RoleFinanceAdmin | RoleSchoolAdmin | RoleDPOAuditor

// Valid reports whether r names at least one role and no unknown bit.
func (r Role) Valid() bool { return r > 0 && r&^allRoles == 0 }

// Has reports whether r holds every role of want.
func (r Role) Has(want Role) bool { return want != 0 && r&want == want }

// StaffRoles is the mask of the staff roles, for SQL that decides a session's state (the rule of Staff).
const StaffRoles = staffRoles

// Staff reports whether r holds a staff role.
func (r Role) Staff() bool { return r&staffRoles != 0 }

// Each returns the single roles r holds, in bit order.
func (r Role) Each() []Role {
	var out []Role
	for bit := RoleGuardian; bit <= RoleDPOAuditor; bit <<= 1 {
		if r&bit != 0 {
			out = append(out, bit)
		}
	}
	return out
}

// Names returns the names of the roles r holds, in bit order.
func (r Role) Names() []string {
	var out []string
	for _, single := range r.Each() {
		out = append(out, single.String())
	}
	return out
}

// String is the name of a single role ("TEACHER"); a mask of several is its names joined by "|".
func (r Role) String() string {
	for i := range roleNames {
		if r == 1<<i {
			return roleNames[i]
		}
	}
	if r.Valid() {
		return strings.Join(r.Names(), "|")
	}
	return "Role(" + strconv.Itoa(int(r)) + ")"
}

// ParseRoles is the inverse of Names. An unknown name or no name at all is no valid mask: it returns 0.
func ParseRoles(names []string) Role {
	var r Role
	for _, name := range names {
		found := false
		for i, known := range roleNames {
			if name == known {
				r |= 1 << i
				found = true
				break
			}
		}
		if !found {
			return 0
		}
	}
	return r
}

// Subject is who asks: a signed-in person. The zero value is nobody.
type Subject struct {
	UserID string
	Roles  Role
	// Device is the view of a paired device ("kitchen"), which has no person and no role; "" for a person.
	Device string
}

// deviceRPCs are the RPCs of a paired device, by its view (slice 3A.5; REQ-CUST-GOV-020; PROFILES §3, "Paired devices"): the calls that
// fill the view, its live stream and its own appearance. A new RPC is denied until it is named here.
var deviceRPCs = map[string]map[string]bool{
	"kitchen": {
		"/schulkern.core.v1.SessionService/WhoAmI":           true,
		"/schulkern.events.v1.EventService/Subscribe":        true,
		"/schulkern.account.v1.AccountService/SetAppearance": true,
		"/schulkern.meals.v1.MealService/GetKitchenDay":      true,
	},
}

// deviceFeatures are the views a device can be paired for, each with the feature that shows it.
var deviceFeatures = map[string]string{"kitchen": "meals"}

// DeviceViews are the views of the enabled features, in alphabetical order.
func DeviceViews(enabled []string) []string {
	out := []string{}
	for view, feature := range deviceFeatures {
		if slices.Contains(enabled, feature) {
			out = append(out, view)
		}
	}
	slices.Sort(out)
	return out
}

// Relations are a person's relationship facts to students today (AUTH-AND-SECURITY §3), read by
// internal/core/people. Scoped rules ("own children", "own coachees") decide with them.
type Relations struct {
	// Guardian holds the rights per student the person is a guardian of.
	Guardian map[string]GuardianRights
	// Coachees are the students the person acts as coach for today: those she coaches (the student's own assignment, else
	// the class teacher) and, as a coach's deputy, that coach's coachees on the days of her period (internal/core/people
	// reads them with the day of the injected clock, the SQL rule acts_as_coach_of).
	Coachees map[string]bool
	// ClassMembers are the students of the classes the person teaches as class teacher.
	ClassMembers map[string]bool
	// Withheld are the students of whom she learns nothing about where they are or will be, because a pickup restriction names her, today or
	// from a later day on (REQ-CUST-SAFE-012), also when she is not linked any more.
	Withheld map[string]bool
}

// GuardianRights are the flags of a guardian's link that decide what she may see and do.
type GuardianRights struct {
	Custody      bool
	AcademicView bool
	InfoOnly     bool
	// Restricted: a pickup restriction names her for the child, today or from a later day on: she learns nothing about where the child
	// is or will be (REQ-CUST-SAFE-012), in no role she has.
	Restricted bool
}

// SeesTimetable reports whether the link lets the guardian read the child's timetable (PROFILES §3, "View child schedule &
// calendar"): custody, academic view or information only; a link for bills or pickup alone does not, and never one whom a pickup
// restriction names.
func (g GuardianRights) SeesTimetable() bool {
	return !g.Restricted && (g.Custody || g.AcademicView || g.InfoOnly)
}

// WhereaboutsWithheld reports whether a pickup restriction keeps from the person where the student is or will be: her timetable, plan,
// appointments, bus, care, pickup and absences. It holds in every role the person has, also as staff, and the answer never says why.
func (r Relations) WhereaboutsWithheld(studentID string) bool { return r.Withheld[studentID] }

// GuardianOf reports whether the person is a guardian of the student, with any rights.
func (r Relations) GuardianOf(studentID string) bool {
	_, ok := r.Guardian[studentID]
	return ok
}

// ActsFor reports whether the person may act for the student as a guardian: custody or academic
// view, and not only information (PROFILES §3, "Info-only guardian").
func (r Relations) ActsFor(studentID string) bool {
	g, ok := r.Guardian[studentID]
	return ok && !g.InfoOnly && (g.Custody || g.AcademicView)
}

// SeesCalendarOf reports whether the person reads the days of the student, in the family calendar and on the page of the child (PROFILES §3, "View
// child schedule & calendar"): a guardian with custody or the academic view, and the one for information only (REQ-CUST-GOV-010). A link for
// bills or pickups alone shows nothing. Viewing is not acting, and `ActsFor` stays the narrower rule for commands.
// A pickup restriction takes the child out of it: a calendar tells where she will be.
func (r Relations) SeesCalendarOf(studentID string) bool {
	return r.Guardian[studentID].SeesTimetable()
}

// CoachOf reports whether the person acts as the student's coach today: her coach, or that coach's deputy of today.
func (r Relations) CoachOf(studentID string) bool { return r.Coachees[studentID] }

// ClassTeacherOf reports whether the student is in a class the person teaches as class teacher.
func (r Relations) ClassTeacherOf(studentID string) bool { return r.ClassMembers[studentID] }

// StudentSight are the facts that decide whether a person may still see a student today: her own
// account is the student's, she is linked to the student as a guardian (any rights), or the student
// is enrolled at the school today (in the summer between two school years: at the end of the past one).
type StudentSight struct {
	Own, Guardian, Enrolled bool
}

// SeesStudent reports whether the person may still see the student: the student herself, a guardian
// linked today (also info-only: "View child schedule & calendar" ◐), and the school's staff who work
// with students (teachers and coaches ◐, the office ✓) while the student is enrolled. A notice about
// a student is listed only while this holds (PROFILES §3, *Changes and who is informed*): a guardian
// whose link was removed no longer finds the earlier notices about the child (UJ-11.E14).
func SeesStudent(s Subject, f StudentSight) bool {
	if s.UserID == "" || !s.Roles.Valid() || s.Device != "" {
		return false
	}
	if f.Own || f.Guardian {
		return true
	}
	return f.Enrolled && s.Roles&(RoleTeacher|Office) != 0
}

// Action names what is asked for.
type Action string

// ActionOwnSession is reading and ending one's own session (GET /auth/session, POST /auth/logout,
// POST /auth/ws-ticket, SessionService.WhoAmI): the PROFILES §3 row "Own account and notifications".
const ActionOwnSession Action = "auth.session.own"

// ActionOwnFeedback is sending feedback on a test build and reading one's own items
// (FeedbackService): the PROFILES §3 row "Feedback on the test instance", ◐ own for every role.
// Where feedback is off (production) the service is not registered and answers UNIMPLEMENTED.
const ActionOwnFeedback Action = "feedback.own"

// ActionPeople is the office's work with people (MasterDataService: dashboard, list, person, adding a
// student by hand): the PROFILES §3 row "People list, manual entry, local corrections, coach
// assignment, invitation waves", secretary and school admin.
const ActionPeople Action = "people.office"

// ActionStaffAndLinks is adding staff with roles and linking guardians: the PROFILES §3 row "Roles,
// staff lifecycle, guardian links and flags, account locks", the school admin alone.
const ActionStaffAndLinks Action = "people.staff_and_links"

// ActionStaffRoles is giving and taking the roles of a staff member (MasterDataService.SetRoles, slice 9B.9): the PROFILES §3 row "Roles of a staff
// member", ✓ school admin, ◐ secretary; that AdminOnlyRoles, a new person's first role and hiring again are the school admin's is a rule of the service.
const ActionStaffRoles Action = "people.staff_roles"

// ActionStaffRecovery is reading what is under way for a staff member and opening her recovery (StaffService, slice
// 5C.2): the ◐ of the secretary in the row of ActionStaffAndLinks, secretary and school admin. Approving and declining
// ask for ActionStaffAndLinks; that opener and approver differ is a rule of the service.
const ActionStaffRecovery Action = "people.staff_recovery"

// ActionPickupRead is reading the pickup restrictions of the school (PickupService, slice 9B.2): the PROFILES §3 row "Pickup restriction
// (court or KESB): record, change, end", R secretary, ✓ school admin. Whoever is named reads nothing, the service decides. Recording,
// changing and ending is ActionPickupRestrict.
const ActionPickupRead Action = "pickup.restrictions.read"

// ActionPickupRestrict is recording, changing and ending a pickup restriction: the same row, the school admin alone.
const ActionPickupRestrict Action = "pickup.restrictions.write"

// ActionPickupList is the list of who may collect a child (PickupService.GetPickupList): the PROFILES §3 row "Pickup verification &
// restrictions", ✓ care staff, secretary and school admin.
const ActionPickupList Action = "pickup.list"

// ActionFamilyChanges is checking a contract after a change in a family (FamilyChangeService): the PROFILES §3 row "Changes in a family:
// check the contract", finance and the school admin.
const ActionFamilyChanges Action = "family.changes"

// ActionRosterSync is the roster import and sync (AdapterService): the PROFILES §3 row "Roster
// import/sync, exports, pupil lists", secretary and school admin.
const ActionRosterSync Action = "adapters.roster"

// ActionOthersCalendars is the calendar of another person as a file or a subscription link (OfficeCalendarService, slice 5A.4):
// the PROFILES §3 row "Calendar links of other people", secretary and school admin.
const ActionOthersCalendars Action = "calendars.others"

// ActionStaffPlan is keeping the staff plan of everybody (StaffPlanService, slice 7B.2): the PROFILES §3 row "Staff plan", ✓ secretary and
// school admin.
const ActionStaffPlan Action = "staff.plan"

// ActionStaffOwn is reading the own week and entering the own days and absences: the same row, ◐ every other role that works at the school.
const ActionStaffOwn Action = "staff.own"

// ActionAttendance is the attendance list (AttendanceService, slice 7B.3): the PROFILES §3 row "Attendance list", R teacher, care staff, secretary and
// school admin.
const ActionAttendance Action = "safety.attendance"

// ActionRollCall is the check-in of a half-day (RollCallService, slices 7A.1 to 7A.3): the PROFILES §3 row "Check-in of a half-day", ✓ secretary and school admin,
// ◐ teacher and care staff: they read every list, and tick and finish that of their own team, which the service decides. ActionRollCallCounts is the
// overview: the row "Attendance overview of a class", ◐ teacher, R secretary, ✓ school admin; ActionRollCallExport its file without names: the office.
const (
	ActionRollCall       Action = "safety.roll_call"
	ActionRollCallCounts Action = "safety.roll_call.counts"
	ActionRollCallExport Action = "safety.roll_call.export"
)

// ActionEvacuation is starting, counting and ending an alarm at the assembly point (AttendanceService, slice 7B.4): the PROFILES §3 row "Evacuation,
// assembly point", ✓ teacher, care staff, secretary and school admin; that somebody whom a pickup restriction names does not end it at the site of the
// child is a rule of the service. ActionEvacuationLog is its log: R secretary and school admin.
const (
	ActionEvacuation    Action = "safety.evacuation"
	ActionEvacuationLog Action = "safety.evacuation.log"
)

// ActionMissingCase is reading a case of a child missing after an alarm (MissingCaseService, slice 7B.5): the PROFILES §3 row "Case of a child missing after
// an alarm", ✓ secretary and school admin, ◐ teacher, care staff and guardian; whose case is hers is a rule of the service. ActionActOnMissing is saying
// that the police is informed and closing it: the staff alone. ActionTellParents is alerting the parents: the school admin, and for a child
// missing at the check-in the team of her level too, which the service decides. ActionAnswerMissing is the answer of a guardian.
const (
	ActionMissingCase   Action = "safety.missing"
	ActionActOnMissing  Action = "safety.missing.act"
	ActionTellParents   Action = "safety.missing.parents"
	ActionAnswerMissing Action = "safety.missing.answer"
)

// ActionVisits are the announced visits (VisitService, slice 7B.8): the PROFILES §3 row "Announced visits", ✓ teacher, care staff, secretary and school
// admin. ActionVisitSettings are their kinds and the time of the reminder: the row "School settings", ✓ school admin.
const (
	ActionVisits        Action = "visits"
	ActionVisitSettings Action = "visits.settings"
)

// ActionAuditRead is reading the administrative audit trail: the PROFILES §3 row "Administrative
// audit trail", school admin and DPO (read only).
const ActionAuditRead Action = "audit.read"

// ActionSettingsRead is reading the school's settings (SettingsService reads): every signed-in
// role, data the UI needs (PROTO-CONTRACTS §5).
const ActionSettingsRead Action = "settings.read"

// ActionSettings is changing the school's settings: the PROFILES §3 row "School settings, rooms,
// subjects, time windows, epochs of the year", the school admin alone.
const ActionSettings Action = "settings.write"

// ActionYearPrepare is preparing the next school year: the PROFILES §3 rows "School year in preparation: read" and "… classes, who goes and
// enters, …" (REQ-CUST-GOV-062, slice 11A.2a): the secretary and the school admin.
const ActionYearPrepare Action = "year.prepare"

// ActionYearDecide is resetting the preparation or removing the year: the PROFILES §3 row "School year: create, reset or remove the preparation,
// …" (slice 11A.2b): the school admin.
const ActionYearDecide Action = "year.decide"

// ActionChoresRead is reading chore lists: the PROFILES §3 row "Chore lists (Ämtli): keep chores, assign,
// check": R own children (guardian), R own (student), R every class (every teacher, ADR-27), R secretary, ✓ school
// admin. The service decides on the class and the family (internal/core/chores).
const ActionChoresRead Action = "chores.read"

// ActionChoresWrite is keeping, assigning and checking chores: the same row, the class teacher for her
// own class (the service checks the class) and the school admin.
const ActionChoresWrite Action = "chores.write"

// ActionChoresTeam is reading a chore list by the epoch or the day, with who is there and what is counted: the same row, for the staff alone. The service
// decides on the team of the level.
const ActionChoresTeam Action = "chores.team"

// ActionModulesRead is reading the module catalog (feature epochs, slice 2A.2): the PROFILES §3 row
// "Epochs: catalog and offerings", R others for a teacher, R secretary, ✓ school admin. The families
// read released offerings, never the catalog of modules.
const ActionModulesRead Action = "epochs.modules.read"

// ActionEpochsPrepare is preparing epochs (issue #559): the PROFILES §3 row "Epochs: prepare, copy, take the children along", ✓ school admin, ◐ the
// persons she named, who are of the team; the service checks the name, and what a teacher or a coach sees of the children taken along.
const ActionEpochsPrepare Action = "epochs.prepare"

// ActionModulesWrite is creating and editing modules: the same row, ◐ own for a teacher (the service
// checks the module's owner) and ✓ the school admin.
const ActionModulesWrite Action = "epochs.modules.write"

// ActionOfferingsRead is reading one offering (slice 2A.4): the same row, R released for guardians and
// students, R for teachers and the secretary, ✓ the school admin. The service answers NOT_FOUND for a
// draft to everyone but its teachers and the office.
const ActionOfferingsRead Action = "epochs.offerings.read"

// ActionPlanBuild is planning an epoch (PlanService, slice 2B.1): the PROFILES §3 row "Epoch plan: build
// and submit", ◐ guardians and ◐ own for the student; the service decides whose plan (the own one now).
// Staff act on a student's behalf (slice 2C.3): the service decides whose plan (the student's coach, the
// secretary, the school admin).
const ActionPlanBuild Action = "epochs.plan.build"

// ActionCoachPlans is the coach's work on her coachees' plans (CoachService, slice 2C.1): the PROFILES §3 row
// "Confirm an epoch plan, send it back, set the target band", ◐ own coachees for a teacher, ✓ school admin.
// The service checks that the student is the caller's coachee.
const ActionCoachPlans Action = "epochs.coach.plans"

// ActionDecideEnrolment is the deciders' work on pending enrolments and the teacher's week (PlanService
// ListPendingEnrolments and DecideEnrolment, TeacherService; slice 2C.2): the PROFILES §3 row "Decide a
// pending enrolment", ◐ own offerings or own coachees for a teacher, ✓ school admin. The service checks
// the offering or the student; the secretary never decides.
const ActionDecideEnrolment Action = "epochs.enrolments.decide"

// ActionStudentPlansRead is reading the epoch plan of any student, read-only (TeacherService FindStudents and
// GetStudentWeekPlan, slice 2D.9) and the participants of any offering (TeacherService GetTeacherOffering, slice
// 2D.12): the PROFILES §3 rows "Plan of any student, read-only, in any epoch" and "Participant lists", R every
// teacher, ✓ school admin (ADR-27, *Every teacher reads every student's school data*). Students, guardians and the
// secretary are denied.
const ActionStudentPlansRead Action = "epochs.plans.read"

// ActionPlanOverview is reading the week plans of many children at once and printing them as one file (PlanOverviewService, wish #457): the
// PROFILES §3 row "Week plans of the coachees: overview and one file", ◐ a teacher for the children of the sites and levels where she coaches
// somebody (the service decides), ✓ secretary and school admin. Students, guardians and the rest are denied.
const ActionPlanOverview Action = "epochs.plans.overview"

// ActionSchoolDataRead is the read of school data that every teacher and the office share (slice 2D.12; the rule
// *Every teacher reads every student's school data*, ADR-27): the enrolment overview of an epoch (PROFILES §3
// "Enrolment overview; reminder", R overview). It only reads: the writes of the same rows keep their own actions,
// and the service marks the answer read-only for everyone but the owner of the rule. Students, guardians and the
// rest are denied.
const ActionSchoolDataRead Action = "epochs.school.read"

// ActionParticipantLists is downloading the participant list of any released offering as CSV or PDF (ExportService
// ExportParticipants, slice 2E.1): the PROFILES §3 row "Participant lists", R every teacher (ADR-27), ✓ secretary and
// school admin. Students, guardians and the rest are denied.
const ActionParticipantLists Action = "epochs.exports.participants"

// ActionExports is the office's exports (ExportService GetExports and ExportEnrolments, slice 2E.1): the PROFILES §3 row
// "Roster import/sync, exports, pupil lists", ✓ secretary and school admin (both export despite a warning with a reason,
// the rule is the office's). Teachers, students, guardians and the rest are denied.
const ActionExports Action = "epochs.exports"

// ActionPersonRead is reading a student's person page (MasterDataService.GetPerson, slice 2D.16): the PROFILES §3 row
// "A student's person page, read-only", R every teacher (the service answers her for students only, without the AHV
// number, the external ID, the local corrections, the account and the guardians' rights), ✓ the office. Students,
// guardians and the rest are denied.
const ActionPersonRead Action = "people.person.read"

// ActionEnrolmentsRead is the office's enrolment overview and an offering's participants and waitlist
// (EnrolmentAdminService, slice 2B.6): the PROFILES §3 row "Enrolment overview; reminder", R secretary,
// ✓ school admin.
const ActionEnrolmentsRead Action = "epochs.enrolments.read"

// ActionEnrolmentsWrite is adding a student to a waitlist and enrolling over the maximum: the row "Move,
// add to the waitlist, enrol several students at once, …", the school admin alone.
const ActionEnrolmentsWrite Action = "epochs.enrolments.write"

// ActionStudentLevel is setting a student's level by hand and resetting it (MasterDataService.SetStudentLevel, slice
// 2D.15): the PROFILES §3 row "A student's level by hand from a day of the school year on", ◐ own coachees for a teacher (only with
// the feature epochs on, the service decides both), ✓ school admin. The secretary and everyone else are denied.
const ActionStudentLevel Action = "people.student_level"

// ActionSchoolStatistics is reading the statistics of the whole school and the students of a teacher in a school year (ReportService, slice
// 2G.6): the PROFILES §3 row "School statistics (whole school, per subject, grade filter); a teacher's students of the year".
const ActionSchoolStatistics Action = "epochs.statistics.school"

// ActionReportsRead is reading the epoch and year report of a student (ReportService, slice 2G.1): the PROFILES §3 row "Epoch and year
// reports", R own children for a guardian (custody or academic view), R own for the student, R every student for a teacher and the
// school admin. The service decides whose; the secretary has none.
const ActionReportsRead Action = "epochs.reports.read"

// ActionCompletionRecord is recording the completions of an offering (CompletionService.RecordCompletions, slice 2F.1): the PROFILES
// §3 row "Module completion", ◐ a teacher for the offerings she teaches (the service decides), ✓ school admin. Students, guardians,
// the secretary and the rest are denied.
const ActionCompletionRecord Action = "epochs.completions.record"

// ActionGridUnlock is showing the offerings of another time grid to one student and taking that back (PlanService.SetGridUnlock,
// slice 2D.13): the PROFILES §3 row "Offerings of another level for one student", ◐ own coachees for a teacher (the service
// decides), ✓ secretary and school admin. Students, guardians and the rest are denied.
const ActionGridUnlock Action = "epochs.grid.unlock"

// ActionCatalogImport is the one-time import of modules and offerings from two files (CatalogImportService, slice 2E.4): the
// PROFILES §3 row "Catalog import", the school admin alone. The secretary, teachers and everyone else are denied.
const ActionCatalogImport Action = "epochs.catalog.import"

// ActionOverrideRequests is a command that may become a request to the owner of a soft rule (slice 2D.4): the
// PROFILES §3 rows "Override a soft rule" and *Soft Rules and Their Owners*, ◐ own coachees, offerings, ✓ school admin. The
// RPC rule lets the teacher and the school admin in; the service decides whose request (PERMISSION_DENIED for a teacher who
// does not own the rule). The secretary, students, guardians and everyone else are denied.
const ActionOverrideRequests Action = "override.requests"

// ActionRuleOwner is listing and deciding the requests to the owner of a soft rule (OverrideService): as ActionOverrideRequests, and the
// secretary, who owns the deadline of an event she wrote (slice 8A.1; PROFILES §3, *Soft Rules and Their Owners*: "The event's author
// (teacher or office)"). The service decides whose request, so she reads and decides her own ones only.
const ActionRuleOwner Action = "override.decide"

// ActionDaySheet is reading the day sheet *Tagblatt* and the marks *nicht da* (DaySheetService GetDaySheet, ListNotThere and
// GetDaySheetPdf, slice 2E.6): the PROFILES §3 row "Day sheet *Tagblatt* (PDF)", R every teacher (ADR-27), ✓ secretary and school
// admin. Students, guardians and the rest are denied.
const ActionDaySheet Action = "epochs.daysheet.read"

// ActionTeamDay is the view *Team* of the day sheet (TeamDayService, #565): the PROFILES §3 row "Day sheet, view *Team*", R everybody of the staff but the
// data protection auditor. The service decides who enters: the office everything, everybody else the meetings she takes part in, *nicht da* at herself and her own note.
const ActionTeamDay Action = "epochs.teamday"

// ActionModuleCheckIn is the check-in of a module (DaySheetService ListModuleCheckIns, TickModule and FinishModule): the PROFILES §3 row "Check-in of a module",
// ✓ secretary and school admin, R every teacher and ◐ for the modules she holds on the day; everybody else of the staff but the data protection auditor ◐ only
// for the lesson in which she stands in, on that day (the service decides, REQ-CUST-GOV-102). It opens nothing else about a child.
const ActionModuleCheckIn Action = "epochs.daysheet.checkin"

// ActionCatalogScope is saving the level and site that *Alle Module der Schule* and the offerings of an epoch are narrowed to
// (CatalogService SetCatalogScope, slice 2E.8): the PROFILES §3 row "Narrow *Alle Module der Schule* and the offerings of an
// epoch to one level at one site", ✓ every teacher and the school admin, each for her own choice. The secretary has no
// filter; students, guardians and the rest are denied.
const ActionCatalogScope Action = "epochs.catalog.scope"

// ActionNotThere is marking a student *nicht da* and removing the mark (DaySheetService SetNotThere and ClearNotThere, slice 2E.6):
// the PROFILES §3 row "Marking *nicht da*", ✓ secretary and school admin for every student, ◐ a teacher for the students of her
// own site and level, the participants of her own offerings and her own coachees, whoever set the mark (MarksNotThere decides with the facts the service
// reads). Students, guardians and the rest are denied.
const ActionNotThere Action = "epochs.daysheet.mark"

// ActionScheduleRead is reading the half-days of a student (ScheduleService.GetSchedule, slice 5B.1): the PROFILES §3 row "View child
// schedule & calendar", ◐ own children for a guardian, ◐ own for a student, R every student for a teacher, ✓ the office. The service
// decides which student, and who sees the requests.
const ActionScheduleRead Action = "schedules.read"

// ActionScheduleRequest is asking for other half-days with the preview, and withdrawing the own request (slices 5B.1, 5B.2): the PROFILES
// §3 row "Request a schedule change", ◐ custody. The service checks the child and who sent the request.
const ActionScheduleRequest Action = "schedules.request"

// ActionScheduleDecide is listing and deciding the requests (slices 5B.1, 5B.2): the same row, the school admin alone.
const ActionScheduleDecide Action = "schedules.decide"

// ActionSurveys is planning, opening, moving and reminding the anonymous surveys of an epoch, their questions and the files of their
// results (SurveyService, slice 2H.1): the PROFILES §3 row "Surveys: open, remind, set the questions, read who has not answered", the
// school admin alone.
const ActionSurveys Action = "epochs.surveys"

// ActionSurveyAnswer is answering a survey (SurveyService ListMySurveys, GetSurveyForm and AnswerSurvey, slice 2H.1): the PROFILES §3 row
// "Surveys: answer an offering or coach survey", ◐ the student herself, ◐ a guardian for a child without a login; the service decides whose.
// Staff never answer.
const ActionSurveyAnswer Action = "epochs.surveys.answer"

// ActionSurveyResults is reading the results of a closed survey (SurveyService ListSurveyResults and GetSurveyResults, slice 2H.1): the
// PROFILES §3 row "Survey results after closing", ◐ own for a teacher (the service decides), ✓ school admin.
const ActionSurveyResults Action = "epochs.surveys.results"

// ActionAnnouncementsRead is reading the announcements of the school (feature comm, AnnouncementService, slice 8A.1): the PROFILES §3
// row "Announcements", R guardians (information-only ones included), students and the staff who send. Which ones a person reads is
// decided in the service from her relations. The kitchen, the bus, care, finance and the DPO are denied.
const ActionAnnouncementsRead Action = "comm.announcements.read"

// ActionAnnouncementsWrite is writing, changing and cancelling announcements and reading their registrations (slice 8A.1): the same row,
// ◐ send for a teacher (her class, her coachees), ✓ secretary and school admin; the service keeps to the author and the school admin.
const ActionAnnouncementsWrite Action = "comm.announcements.write"

// ActionEventRegister is registering a child for an event (slice 8A.1): the row "Register a child for an event, answer its options",
// ◐ own children with custody for a guardian (the service checks the child); everyone else is denied.
const ActionEventRegister Action = "comm.events.register"

// ActionConferenceBook is booking a conference with a teacher (feature comm, ConferenceService, slice 8A.6): the PROFILES §3 row
// "Conference booking", ◐ guardians for their own children (the service keeps out an information-only one).
const ActionConferenceBook Action = "comm.conferences.book"

// ActionConferenceKeep is offering slots, entering and cancelling them (slice 8A.6): the same row, ◐ a teacher her own ones, ✓ the
// secretary and the school admin.
const ActionConferenceKeep Action = "comm.conferences.keep"

// ActionConferenceCancel is cancelling a conference: a guardian signs herself off, the teacher and the office cancel it for her.
const ActionConferenceCancel Action = "comm.conferences.cancel"

// The rounds of conferences (ConferenceRoundService, slice 9B.40; REQ-CUST-COMM-025 to -027): the PROFILES §3 row "Rounds of conferences".
// ActionConferenceRounds is making and opening them, ✓ the office; ActionConferenceTeam reading the list of a round and blocking times of one's own, ◐ teachers
// and the care in a team; ActionConferenceManage the team, the exclusion and the slot of a child, ◐ her coach. The service decides which child.
const (
	ActionConferenceRounds Action = "comm.conferences.rounds"
	ActionConferenceTeam   Action = "comm.conferences.team"
	ActionConferenceManage Action = "comm.conferences.manage"
)

// The notes of the conferences and the short talks (ConferenceNoteService, slice 9B.45; REQ-CUST-COMM-028, -029): the PROFILES §3 row "Notes of a conference and
// short talks". ActionConferenceNotes is reading and writing them, ◐ teachers and the care in the team of the child's level or in the conference, ✓ school admin,
// ◐ the secretary, who sees that a conference took place; ActionConferenceNotesShared reading what was shared, ◐ guardians. The service decides which child.
const (
	ActionConferenceNotes       Action = "comm.conferences.notes"
	ActionConferenceNotesShared Action = "comm.conferences.notes.shared"
)

// ActionConsentsRead and ActionConsentsAnswer are the photo consent and the consent forms (feature comm, ConsentService, slice 8A.8): the
// PROFILES §3 row "Photo consent and consent forms", ◐ guardians for their own children (the service asks for consent authority), and the
// office, which reads them and enters what a guardian signed on paper. ActionTakedowns is the list of the photos the office takes down
// outside Schulkern.
const (
	ActionTakedowns      Action = "comm.consents.takedowns"
	ActionConsentsRead   Action = "comm.consents.read"
	ActionConsentsAnswer Action = "comm.consents.answer"
)

// ActionMessages is writing and reading messages between a family and the school (feature comm, MessageService, slice 8A.3): the PROFILES §3
// row "1:1 threads", ◐ guardians and students, teachers, the office, finance, and the care and the drivers on duty; the service decides which
// conversation. The kitchen and the DPO are denied. ActionQuietHours is a teacher's own quiet hours and absences (row "Quiet hours and out-of-office with a
// delegate").
const (
	ActionMessages   Action = "comm.messages"
	ActionQuietHours Action = "comm.quiet_hours"
)

// ActionChildCalendar is reading the calendar of a child (feature comm, ChildCalendarService, slice 8A.7): the PROFILES §3 row "View child
// schedule & calendar", ◐ guardians for the children they are linked to, also for information only, and a student her own; the staff read the
// timetable of a child, not this page.
const ActionChildCalendar Action = "comm.calendar"

// The phone list of the parents, *Telefonnummern zum Abmachen* (feature comm, PhoneListService, slices 8A.10 and 9B.8), the PROFILES §3 rows "Phone
// numbers of the parents": ActionPhoneList is reading the lists of one's own children, ◐ guardians, also with the information alone; ActionPhoneSchool
// reading every list, R teachers and the office; ActionPhoneRead the file of either; ActionPhoneEntries entering and withdrawing numbers, ◐ guardians
// with custody and ✓ the office. The service leaves out whomever a pickup restriction keeps from a child, whatever she is at the school.
const (
	ActionPhoneList    Action = "comm.phones"
	ActionPhoneSchool  Action = "comm.phones.school"
	ActionPhoneRead    Action = "comm.phones.read"
	ActionPhoneEntries Action = "comm.phones.entries"
)

// ActionMealsBook is keeping the lunch of the pupils (feature meals, MealService, slice 3A.1): the PROFILES §3 row "Meal / bus / care
// bookings", ◐ own children for a guardian (the service checks the child), ✓ finance, secretary and school admin. Students, teachers and
// the kitchen are denied.
const ActionMealsBook Action = "meals.book"

// ActionMealsOverview is the list of all subscriptions (MealService.ListMealSubscriptions, slice 3A.1): the same row, ✓ finance, secretary
// and school admin; a guardian sees her own children only.
const ActionMealsOverview Action = "meals.overview"

// ActionMealsWaive is waiving a cancelled meal and reducing a subscription (slice 3A.1): the PROFILES §3 row "Meals: percentage
// reduction, *Kulanz*", ✓ finance and school admin; the secretary and everyone else are denied.
const ActionMealsWaive Action = "meals.waive"

// ActionMealsSettings is the lunch settings and the one-time import of the subscriptions (slice 3A.2): the PROFILES §3 row "Meals: settings
// (prices, cutoff, periods, meal weekdays), one-time import", the school admin alone.
const ActionMealsSettings Action = "meals.settings"

// ActionMenuRead is reading a published weekly menu (MenuService.GetMenuWeek, slice 3A.4): the PROFILES §3 row "Meals: weekly menu", R every
// signed-in role; the service keeps a draft to those who write it.
const ActionMenuRead Action = "meals.menu.read"

// ActionMenuWrite is writing and publishing the weekly menu (MenuService.SaveMenuWeek): the same row, ✓ the kitchen and the school admin.
const ActionMenuWrite Action = "meals.menu.write"

// ActionStaffMeals is booking a meal for oneself and a guest (StaffMealService, slice 3A.4): the row "Own staff
// meal and the meal of a guest", ◐ own for every staff role but the DPO; always the caller's own bookings.
const ActionStaffMeals Action = "meals.staff"

// ActionLunchList is reading the lunch list of a week or a day (LunchListService, slice 7B.7): the row "Lunch list, week and day", R teacher, care staff,
// kitchen, secretary and school admin. ActionLunchHints are the menus and tags beside the names: the kitchen and the care staff alone.
const (
	ActionLunchList  Action = "meals.lunch_list"
	ActionLunchHints Action = "meals.lunch_list.hints"
)

// ActionStaffMealsKeep is keeping the lunch of every adult (StaffMealService with a person_id, slice 7B.6): the row "Lunch subscription of the staff", ✓
// secretary and school admin; everybody else her own alone, which the service checks.
const ActionStaffMealsKeep Action = "meals.staff.keep"

// ActionStaffMealsOverview is the overview of the staff and guest meals (StaffMealService.GetStaffMealOverview): the row "Meals: staff and
// guest overview", ✓ secretary, finance and school admin.
const ActionStaffMealsOverview Action = "meals.staff.overview"

// ActionBillingExport is the CSV of the billable lines for the school's own accounting (MealBillingService, slice 3A.6): the PROFILES §3
// row "Roster import/sync, exports, pupil lists", ◐ finance (the billing export), ✓ secretary and school admin.
const ActionBillingExport Action = "billing.export"

// ActionDevices is pairing, listing and revoking the shared tablets (DeviceService, slice 3A.5): the PROFILES §3 row "Shared devices: pair,
// list, revoke (step-up to pair)", ✓ school admin.
const ActionDevices Action = "devices"

// ActionKitchen is reading the kitchen list (MealService.GetKitchenDay, slice 3A.1): the row "Meal / bus / care bookings", R count for
// the kitchen, ✓ school admin. It holds names, menus and consented tags only.
const ActionKitchen Action = "meals.kitchen"

// ActionYearReportTemplates is putting together the templates of the year report (YearReportTemplateService, slice 6B.2): the PROFILES §3 row
// "Year report: templates, sentence lists, text suggestions, people, reading pairs, timeline, guide", the school admin alone.
const ActionYearReportTemplates Action = "learning.year_report.templates"

// ActionYearReportList is listing the reports of the school year (YearReportService.ListYearReports, slice 6B.2): the PROFILES §3 rows "Year
// report, a draft" and "Year report, finished"; the service lists for a teacher and care staff only what they may open.
const ActionYearReportList Action = "learning.year_report.list"

// ActionYearReportWrite is reading and writing a draft (slice 6B.2): the PROFILES §3 row "Year report, a draft", ◐ teacher (team, coach, own
// fields), ◐ care staff (team, own fields), ✓ school admin; the service decides which report and which field.
const ActionYearReportWrite Action = "learning.year_report.write"

// ActionYearReportFinish is the preview, finishing and correcting (slice 6B.3): the PROFILES §3 row "Year report: hand on for reading, finish,
// correct as a new version", ◐ own coachees for a teacher (the service decides), ✓ school admin.
const ActionYearReportFinish Action = "learning.year_report.finish"

// ActionYearReportRead is reading the PDF of a finished report (slice 6B.3): the PROFILES §3 row "Year report, finished", ◐ guardians and students
// from the day the school sets, R teacher, ◐ care staff (their team), ◐ secretary, ✓ school admin; the service decides which report.
const ActionYearReportRead Action = "learning.year_report.read"

// ActionYearReportFamily is reading the finished reports of the own children, or the own ones (slice 6B.3): the family's part of the same row.
const ActionYearReportFamily Action = "learning.year_report.family"

// ActionYearReportPrint is printing all finished reports of a site or class (slice 6B.3): the office's part of the same row.
const ActionYearReportPrint Action = "learning.year_report.print"

// ActionFirstNameForm is ticking *Im Bericht Vorname statt sie/er* in a report (slice 6B.2): the PROFILES §3 row of the tick, ◐ own coachees for
// a teacher (the service decides), ✓ the office.
const ActionFirstNameForm Action = "learning.year_report.first_name"

// ActionContactsRead is reading whom the school calls about a student (EmergencyContactService, slice 6A.1): the PROFILES §3 row "Emergency
// card", ◐ own children for a guardian, ◐ own for a student, ◐ class teacher and coach, ✓ the office. The service decides which student.
const ActionContactsRead Action = "contacts.read"

// ActionContactsWrite is keeping that list: the same row, ◐ own children with custody, a guardian alone.
const ActionContactsWrite Action = "contacts.write"

// ActionContactLists is the telephone list of the children and the class list (ContactListService, slices 9B.5 and 9B.6): the PROFILES §3 row
// "Telephone list and class list", R every student for a teacher and the office. The service narrows a teacher to her own sites when the
// school wants it, and shows whoever is a guardian of a child only what a guardian reads about her.
const ActionContactLists Action = "contacts.lists"

// ActionCoachList is the coach list (slice 9B.7): the PROFILES §3 row "Coach list", R for teachers, care staff and the office. A coach is changed with
// ActionPeople, the office's.
const ActionCoachList Action = "coaches.list"

// ActionDatesRead is reading the dates of the school year (SchoolDatesService, REQ-CUST-COMM-020): the PROFILES §3 row "Dates of the school year", R everyone
// signed in; the service gives the office all of them, the staff those of the places where they work, a family those of its children.
const ActionDatesRead Action = "dates.read"

// ActionDatesWrite is keeping the dates, their kinds and where the staff work: the same row, the school admin alone.
const ActionDatesWrite Action = "dates.write"

// ActionDateTeam is entering who of the team is there on a date (REQ-CUST-COMM-030): the PROFILES §3 row "Who of the team is there on a date", the staff; the
// service lets everybody enter herself and the office anybody.
const ActionDateTeam Action = "dates.team"

// ActionYearPartRead is reading, confirming and writing back about a part of the next school year (YearPartService, REQ-CUST-GOV-079, -080): the row "Parts of
// the next school year for the team", the staff; the service asks at every call whether she is in the audience.
const ActionYearPartRead Action = "year.part_read"

// ActionYearPartKeep is releasing a part, telling the team what changed and settling what came back: the same row, the school admin alone.
const ActionYearPartKeep Action = "year.part_keep"

// ActionHolidayFile is reading the holidays from a calendar file as drafts, which the school admin releases: the row "Holidays from a calendar file", the office.
const ActionHolidayFile Action = "dates.holiday_file"

// ActionDateLetters is reading and printing the letter with the dates, noting which family has received the letter with the dates and reading where somebody works: the row "Letter with the dates", the office.
const ActionDateLetters Action = "dates.letters"

// ActionContactRoles is keeping the roles of the contact persons and saying what a guardian is to a child: the row "Roles of the contact
// persons", ✓ secretary and school admin.
const ActionContactRoles Action = "contacts.roles"

// ActionHealthOwn is reading and keeping the health data of the own child or oneself with the consent (HealthService, slice 6A.1): the row "Full
// health profile", ◐ consent for a guardian with custody and ◐ own for a student. Staff, the school admin included, are denied here:
// each of them has a narrower read of her own.
const ActionHealthOwn Action = "health.own"

// ActionDietTags is reading the allergies or the safety flag on a student's page: the row "Diet/allergen tags", ◐ a teacher of the student
// (the service decides), ✓ the office. The kitchen and care read them in their own views.
const ActionDietTags Action = "health.tags"

// ActionEmergencyCard is opening the emergency card of a student: the row of that name, ◐ class teacher, coach and their substitute, and with
// *Notfall* every teacher on duty. The service decides.
const ActionEmergencyCard Action = "health.card"

// ActionParentsNote is reading the parents' note: the row "Full health profile", ◐ class teacher and coach.
const ActionParentsNote Action = "health.note"

// ActionHealthSingleCase is reading the health data in a single case with a reason: the same row, ◐ the school admin alone.
const ActionHealthSingleCase Action = "health.single_case"

// ActionSafetyFlags is the to-do after a revoked health consent: the row "Close the to-do after a revoked health consent", ✓ the school
// admin alone.
const ActionSafetyFlags Action = "health.flags"

// ActionHealthLog is reading and checking the access log: the row "Health-data access log", R + verify for the DPO alone, the school admin denied.
const ActionHealthLog Action = "health.log"

// The important information of a child (EmergencyListService, slice 9B.16; REQ-CUST-GOV-070), the row "Important information of a child":
// ActionImportantInfo is reading it on her page, ◐ a guardian with custody and the coach, ✓ the office; ActionImportantInfoWrite is changing it,
// ◐ the coach, ✓ the office; ActionImportantInfoReport is reporting a change and deciding about the list on the wall, ◐ a guardian with custody;
// ActionImportantInfoDecide is confirming a report and hearing of a list that is out of date, ✓ the office. The service decides which child.
const (
	ActionImportantInfo       Action = "health.important"
	ActionImportantInfoWrite  Action = "health.important.write"
	ActionImportantInfoReport Action = "health.important.report"
	ActionImportantInfoDecide Action = "health.important.decide"
)

// ActionEmergencyList is reading and printing the emergency list (slice 9B.16; REQ-CUST-GOV-071): the row "Emergency list", R + print for teachers,
// the care staff and the office.
const ActionEmergencyList Action = "health.list"

// The diagnoses of the children (DiagnosisService, slice 9B.17; REQ-CUST-GOV-072, -073), the rows "Diagnoses of a child" and "Documents about the
// diagnoses": ActionDiagnosis is reading about a child, ◐ a guardian with custody, the coach and the team of her level, ✓ the office; ActionDiagnoses is
// the list of the children with one, the same without the guardians; ActionDiagnosisWrite is changing the text and checking a document, ✓ the office;
// ActionDiagnosisAgree is deciding about the team, ◐ a guardian; ActionDiagnosisSend is sending a document and taking it back, ◐ a guardian, ✓ the
// office; ActionDiagnosisOpen is opening one, ◐ the coach, ✓ the office; ActionDiagnosesPrint is the paper, the school admin alone. The service decides
// which child.
const (
	ActionDiagnosis      Action = "health.diagnosis"
	ActionDiagnoses      Action = "health.diagnoses"
	ActionDiagnosisWrite Action = "health.diagnosis.write"
	ActionDiagnosisAgree Action = "health.diagnosis.agree"
	ActionDiagnosisSend  Action = "health.diagnosis.send"
	ActionDiagnosisOpen  Action = "health.diagnosis.open"
	ActionDiagnosesPrint Action = "health.diagnoses.print"
)

// The form of the families (FamilyFormService, slices 9B.18 and 9B.42; REQ-CUST-GOV-074 to -076, -081, -082), the rows "Form of the families": ActionFamilyFormOwn is
// the list of her own children, a guardian alone; ActionFamilyForm is
// filling it in, ◐ a guardian with custody, ◐ the office for one of them, from paper; ActionFamilyFormDecide is taking over or declining a change and reminding,
// ✓ the office, never for a child of its own; and "Data of a child from the form": ActionChildData, ◐ a teacher who coaches or teaches the child, ✓ the office. The service decides which child and which field.
const (
	ActionFamilyFormOwn    Action = "familyform.own"
	ActionFamilyForm       Action = "familyform.fill"
	ActionFamilyFormDecide Action = "familyform.decide"
	ActionChildData        Action = "childdata.read"
)

// The permissions of a child (PermissionService, slice 9B.20; REQ-CUST-GOV-083, -084), the rows "Permissions of a child": ActionPermissionAnswer is reading and
// answering them, ◐ a guardian with consent authority, ◐ a student for herself where her level is asked, ✓ the office from paper; ActionPermissionRead is the list
// of what is allowed, ✓ the team, without who said no; ActionPermissionDecide is taking over, ✓ the office, never for a child of its own.
const (
	ActionPermissionAnswer Action = "permission.answer"
	ActionPermissionRead   Action = "permission.read"
	ActionPermissionDecide Action = "permission.decide"
)

// The documents of the school (DocumentService, slices 9B.47 and 9B.48; REQ-CUST-GOV-086 to -089), the row "Documents of the school": ActionDocuments is reading and opening
// them, ◐ a guardian with custody, the coach and the team as a kind says, everybody of the staff her own, ✓ the office; ActionOwnDocuments is the page of a guardian
// and of a member of the staff, and the letters; ActionDocumentsRemove is deleting one, ◐ a guardian and a member of the staff her own until it is checked, ✓ the office; ActionDocumentsWork is the list, the checking and the letters,
// ✓ the office; ActionDocumentsCorrect is the bin and what was filed wrongly, the school admin alone. The service decides which person and which kind.
const (
	ActionDocuments        Action = "documents.read"
	ActionOwnDocuments     Action = "documents.own"
	ActionDocumentsRemove  Action = "documents.remove"
	ActionDocumentsWork    Action = "documents.work"
	ActionDocumentsCorrect Action = "documents.correct"
)

// The letters of the school (LetterService, slice 9B.49; REQ-CUST-COMM-031 to -034), the row "Letters of the school": ActionLetterSettings is the templates, who signs and how long a
// trial child is kept, the school admin alone; ActionOwnSignature is what somebody signs with, ✓ the school admin, ◐ a teacher who coaches a child, each her own; ActionLettersWork is writing, sending and deleting letters and the trial children, ✓ the office;
// ActionLetterOpen is the PDF, ✓ the office, ◐ a guardian to whom it was sent; ActionOwnLetters is her page. The service decides about which child.
const (
	ActionLetterSettings Action = "letters.settings"
	ActionOwnSignature   Action = "letters.signature"
	ActionLettersWork    Action = "letters.work"
	ActionLetterOpen     Action = "letters.open"
	ActionOwnLetters     Action = "letters.own"
)

// ActionChildLists is putting together, keeping and printing lists of children (ChildListService, slice 9B.21; REQ-CUST-GOV-090 to -092), the row "Lists of children put
// together": ✓ teachers, care staff and the office, each with the fields she reads of a child; a template is the office's to keep.
const ActionChildLists Action = "childlists.use"

// ActionDailySettings is keeping the lines of the bus, the groups of the care and the prepared broadcasts (slice 6C.0): the PROFILES §3
// row "Settings of absences, bus, care and roll call", the school admin alone.
const ActionDailySettings Action = "daily.settings"

// ActionBusRoutesRead is reading the lines of the bus (BusRouteService.ListBusRoutes, slice 6C.0): the secretary, who keeps the rides, and
// the school admin.
const ActionBusRoutesRead Action = "bus.routes.read"

// ActionBusRides is keeping which child rides when (slice 6C.0): the PROFILES §3 row "Meal / bus / care bookings", ✓ secretary and school
// admin. A guardian's ride exceptions are actions of their own (slice 6C.4).
const ActionBusRides Action = "bus.rides"

// ActionCareOffersRead is reading the groups of the care (slice 6C.0): the same row, ✓ secretary and school admin, ◐ care.
const ActionCareOffersRead Action = "care.offers.read"

// ActionAbsencesFamily is a guardian's reports for her children (AbsenceService GetFamilyAbsences, PreviewAbsence, ReportAbsence, TakeBackReport; slice
// 6C.1): the PROFILES §3 row "Report / cancel absence", ◐ own children with custody (the service decides). Students, info-only guardians
// and staff are denied; the office records a call with an RPC of its own (slice 7A.4).
const ActionAbsencesFamily Action = "absences.family"

// ActionAbsencesChange is shortening and withdrawing an absence (ChangeAbsence, CancelAbsence): the same row, ◐ own children, ✓ secretary
// and school admin; a teacher reads and never changes.
const ActionAbsencesChange Action = "absences.change"

// ActionAbsencesRead is the list of the absences of a day with category and note (ListAbsences, slice 6C.2): the same row, R every teacher,
// ✓ secretary and school admin. Guardians, students, kitchen, bus and care are denied.
const ActionAbsencesRead Action = "absences.read"

// NotThereFacts are the relationship facts that decide whether a teacher marks one student: she teaches an offering the student
// is confirmed in during the epoch of the date, she is the student's coach (also as her deputy) on the date, or the student is at a site and in a level where
// the teacher has a class, coachees or offerings or stands in for somebody (head of the partner school, 2026-12-28).
type NotThereFacts struct {
	Teaches, Coaches, OwnPlace bool
}

// MarksNotThere reports whether the person may mark the student *nicht da*: the office any student, a teacher only with a fact.
func MarksNotThere(s Subject, f NotThereFacts) bool {
	if !Allow(s, ActionNotThere) {
		return false
	}
	return s.Roles&Office != 0 || f.Teaches || f.Coaches || f.OwnPlace
}

// ActionLoginsRead is reading, uncovering and printing the logins of the children for external services (feature logins, LoginsService): the PROFILES
// §3 row "Logins of the children for external services", ◐ own children with custody for a guardian, ◐ own for a student, ◐ the children she teaches in the running
// epoch and her coachees for a teacher, ✓ the office. The service decides which child.
const ActionLoginsRead Action = "logins.read"

// ActionCoachDeputy is entering, changing and ending a coach's deputy (issue #519): the PROFILES §3 row "Appoint a deputy for a coach for a date range", a
// teacher for herself alone (the service decides), ✓ the office.
const ActionCoachDeputy Action = "coaches.deputy"

// ActionLoginsWrite is entering and changing them: the same row, ◐ own coachees for a teacher (the service decides), ✓ the office.
const ActionLoginsWrite Action = "logins.write"

// ActionLoginServices is keeping the school's list of services: the row "Logins: the services of the school", the school admin alone.
const ActionLoginServices Action = "logins.services"

// ActionLoginLog is reading who saw, changed or printed which login: the row "Logins: the log", R the school admin and the DPO.
const ActionLoginLog Action = "logins.log"

// ActionWeekPlansRead is reading the week plans of the children (feature weekplans, WeekPlanService): the PROFILES §3 row "Week plan", ◐ own children for a
// guardian, ◐ own for a student, ◐ the children of her sites and levels for a teacher and the care staff, ✓ school admin; the service decides about each child.
const ActionWeekPlansRead Action = "weekplans.read"

// ActionWeekPlansList is the overview of the staff: the same row without the families.
const ActionWeekPlansList Action = "weekplans.list"

// ActionWeekPlansWrite is making the plans: the same row, ◐ own coachees for a teacher (also as the deputy of today), ✓ school admin.
const ActionWeekPlansWrite Action = "weekplans.write"

// ActionWeekPlansTick is ticking off and writing the look back: the same row, ◐ own for a student too.
const ActionWeekPlansTick Action = "weekplans.tick"

// ActionWeekPlansOwn is adding a task of her own: the same row, the student alone.
const ActionWeekPlansOwn Action = "weekplans.own"

// ActionWeekPlanLevels is which levels work with week plans, and their template: the row "Week plan: levels and template", the school admin alone.
const ActionWeekPlanLevels Action = "weekplans.levels"

// Office is the roles of the office: they work with the people of the school.
const Office = RoleSecretary | RoleSchoolAdmin

// Allow decides. Everything that no rule below allows is denied: an unknown
// action, nobody, a subject without a valid role.
func Allow(s Subject, action Action) bool {
	if s.UserID == "" || !s.Roles.Valid() || s.Device != "" {
		return false
	}
	switch action {
	case ActionOwnSession, ActionOwnFeedback, ActionSettingsRead, ActionMenuRead, ActionDatesRead:
		return true // every signed-in person, whatever the role; the data is the caller's own
	case ActionDateTeam, ActionYearPartRead:
		return s.Roles&staffRoles != 0
	case ActionVisitSettings:
		return s.Roles.Has(RoleSchoolAdmin)
	case ActionTellParents:
		return s.Roles&(RoleTeacher|RoleCareStaff|RoleSchoolAdmin) != 0
	case ActionRollCallCounts:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionAttendance, ActionVisits, ActionEvacuation, ActionActOnMissing, ActionRollCall:
		return s.Roles&(RoleTeacher|RoleCareStaff|RoleSecretary|RoleSchoolAdmin) != 0
	case ActionStaffOwn, ActionTeamDay, ActionModuleCheckIn:
		return s.Roles&(staffRoles&^RoleDPOAuditor) != 0
	case ActionPeople, ActionEvacuationLog, ActionRollCallExport, ActionContactRoles, ActionRosterSync, ActionStaffPlan, ActionOthersCalendars, ActionStaffRecovery, ActionStaffRoles, ActionDateLetters, ActionHolidayFile, ActionPickupRead, ActionYearPrepare:
		return s.Roles&Office != 0
	case ActionPickupList:
		return s.Roles&(Office|RoleCareStaff) != 0
	case ActionFamilyChanges:
		return s.Roles&(RoleFinanceAdmin|RoleSchoolAdmin) != 0
	case ActionMissingCase:
		return s.Roles&(RoleGuardian|RoleTeacher|RoleCareStaff|Office) != 0
	case ActionAnswerMissing:
		return s.Roles.Has(RoleGuardian)
	case ActionYearDecide, ActionStaffAndLinks, ActionPickupRestrict, ActionSettings, ActionCatalogImport, ActionSurveys, ActionMealsSettings, ActionDevices, ActionYearReportTemplates, ActionLoginServices, ActionWeekPlanLevels, ActionDatesWrite, ActionYearPartKeep, ActionDailySettings:
		return s.Roles.Has(RoleSchoolAdmin)
	case ActionChoresRead:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|RoleCareStaff|Office) != 0
	case ActionChoresTeam:
		return s.Roles&(RoleTeacher|RoleCareStaff|Office) != 0
	case ActionChoresWrite:
		return s.Roles&(RoleTeacher|RoleSchoolAdmin) != 0
	case ActionAuditRead:
		return s.Roles&(RoleSchoolAdmin|RoleDPOAuditor) != 0
	case ActionModulesRead, ActionEpochsPrepare:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionModulesWrite:
		return s.Roles&(RoleTeacher|RoleSchoolAdmin) != 0
	case ActionPlanBuild:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|Office) != 0
	case ActionReportsRead:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|RoleSchoolAdmin) != 0
	case ActionCatalogScope:
		return s.Roles&(RoleTeacher|RoleSchoolAdmin) != 0
	case ActionSchoolStatistics, ActionCompletionRecord, ActionCoachPlans, ActionDecideEnrolment, ActionStudentPlansRead, ActionStudentLevel, ActionOverrideRequests:
		return s.Roles&(RoleTeacher|RoleSchoolAdmin) != 0
	case ActionSurveyAnswer:
		return s.Roles&(RoleGuardian|RoleStudentOS) != 0
	case ActionSurveyResults:
		return s.Roles&(RoleTeacher|RoleSchoolAdmin) != 0
	case ActionGridUnlock, ActionRuleOwner, ActionAbsencesRead:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionDaySheet, ActionNotThere:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionSchoolDataRead, ActionPlanOverview, ActionPersonRead, ActionContactLists, ActionParticipantLists:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionOfferingsRead:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|Office) != 0
	case ActionEnrolmentsRead, ActionExports:
		return s.Roles&Office != 0
	case ActionEnrolmentsWrite, ActionScheduleDecide:
		return s.Roles.Has(RoleSchoolAdmin)
	case ActionScheduleRead:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|Office) != 0
	case ActionCoachList:
		return s.Roles&(RoleTeacher|RoleCareStaff|Office) != 0
	case ActionYearReportList:
		return s.Roles&(RoleTeacher|RoleCareStaff|Office) != 0
	case ActionYearReportFinish:
		return s.Roles&(RoleTeacher|RoleSchoolAdmin) != 0
	case ActionYearReportRead:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|RoleCareStaff|Office) != 0
	case ActionYearReportFamily:
		return s.Roles&(RoleGuardian|RoleStudentOS) != 0
	case ActionYearReportPrint:
		return s.Roles&Office != 0
	case ActionYearReportWrite:
		return s.Roles&(RoleTeacher|RoleCareStaff|RoleSchoolAdmin) != 0
	case ActionFirstNameForm:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionAnnouncementsRead:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|Office) != 0
	case ActionConferenceCancel:
		return s.Roles&(RoleGuardian|RoleTeacher|Office) != 0
	case ActionConferenceRounds:
		return s.Roles&Office != 0
	case ActionConferenceTeam, ActionConferenceNotes:
		return s.Roles&(RoleTeacher|RoleCareStaff|Office) != 0
	case ActionAnnouncementsWrite, ActionConferenceKeep, ActionConferenceManage:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionConsentsRead, ActionConsentsAnswer:
		return s.Roles&(RoleGuardian|Office) != 0
	case ActionMessages:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|RoleFinanceAdmin|RoleCareStaff|RoleBusDriver|Office) != 0
	case ActionChildCalendar:
		return s.Roles&(RoleGuardian|RoleStudentOS) != 0
	case ActionQuietHours:
		return s.Roles.Has(RoleTeacher)
	case ActionTakedowns:
		return s.Roles&Office != 0
	case ActionEventRegister, ActionConferenceBook, ActionConferenceNotesShared, ActionPhoneList, ActionScheduleRequest:
		return s.Roles.Has(RoleGuardian)
	case ActionPhoneSchool:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionPhoneRead:
		return s.Roles&(RoleGuardian|RoleTeacher|Office) != 0
	case ActionPhoneEntries:
		return s.Roles&(RoleGuardian|Office) != 0
	case ActionMealsBook:
		return s.Roles&(RoleGuardian|RoleFinanceAdmin|Office) != 0
	case ActionStaffMeals:
		return s.Roles&(staffRoles&^RoleDPOAuditor) != 0
	case ActionLunchList:
		return s.Roles&(RoleTeacher|RoleCareStaff|RoleKitchenStaff|Office) != 0
	case ActionLunchHints:
		return s.Roles&(RoleCareStaff|RoleKitchenStaff) != 0
	case ActionStaffMealsKeep:
		return s.Roles&Office != 0
	case ActionMealsOverview, ActionStaffMealsOverview, ActionBillingExport:
		return s.Roles&(RoleFinanceAdmin|Office) != 0
	case ActionMealsWaive:
		return s.Roles&(RoleFinanceAdmin|RoleSchoolAdmin) != 0
	case ActionKitchen, ActionMenuWrite:
		return s.Roles&(RoleKitchenStaff|RoleSchoolAdmin) != 0
	case ActionContactsRead:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|Office) != 0
	case ActionContactsWrite:
		return s.Roles.Has(RoleGuardian)
	case ActionHealthOwn:
		return s.Roles&(RoleGuardian|RoleStudentOS) != 0
	case ActionDietTags:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionEmergencyCard, ActionParentsNote:
		return s.Roles.Has(RoleTeacher)
	case ActionHealthSingleCase, ActionSafetyFlags:
		return s.Roles.Has(RoleSchoolAdmin)
	case ActionImportantInfo:
		return s.Roles&(RoleGuardian|RoleTeacher|Office) != 0
	case ActionImportantInfoWrite:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionImportantInfoReport:
		return s.Roles.Has(RoleGuardian)
	case ActionImportantInfoDecide:
		return s.Roles&Office != 0
	case ActionEmergencyList:
		return s.Roles&(RoleTeacher|RoleCareStaff|Office) != 0
	case ActionFamilyFormOwn:
		return s.Roles.Has(RoleGuardian)
	case ActionPermissionAnswer:
		return s.Roles&(RoleGuardian|RoleStudentOS|Office) != 0
	case ActionPermissionRead, ActionChildLists:
		return s.Roles&(RoleTeacher|RoleCareStaff|Office) != 0
	case ActionPermissionDecide:
		return s.Roles&Office != 0
	case ActionFamilyForm:
		return s.Roles&(RoleGuardian|Office) != 0
	case ActionFamilyFormDecide:
		return s.Roles&Office != 0
	case ActionChildData:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionDocuments, ActionOwnDocuments, ActionDocumentsRemove:
		return s.Roles.Has(RoleGuardian) || s.Roles.Staff()
	case ActionLetterOpen:
		return s.Roles&(RoleGuardian|Office) != 0
	case ActionOwnLetters:
		return s.Roles.Has(RoleGuardian)
	case ActionOwnSignature:
		return s.Roles&(RoleTeacher|RoleSchoolAdmin) != 0
	case ActionDocumentsWork, ActionLettersWork:
		return s.Roles&Office != 0
	case ActionDocumentsCorrect, ActionLetterSettings:
		return s.Roles.Has(RoleSchoolAdmin)
	case ActionDiagnosis:
		return s.Roles&(RoleGuardian|RoleTeacher|RoleCareStaff|Office) != 0
	case ActionDiagnoses:
		return s.Roles&(RoleTeacher|RoleCareStaff|Office) != 0
	case ActionDiagnosisWrite:
		return s.Roles&Office != 0
	case ActionDiagnosisAgree:
		return s.Roles.Has(RoleGuardian)
	case ActionDiagnosisSend:
		return s.Roles&(RoleGuardian|Office) != 0
	case ActionDiagnosisOpen:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionDiagnosesPrint:
		return s.Roles.Has(RoleSchoolAdmin)
	case ActionHealthLog:
		return s.Roles.Has(RoleDPOAuditor)
	case ActionLoginsRead:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|Office) != 0
	case ActionLoginsWrite, ActionCoachDeputy:
		return s.Roles&(RoleTeacher|Office) != 0
	case ActionWeekPlansRead:
		return s.Roles&(RoleGuardian|RoleStudentOS|RoleTeacher|RoleCareStaff|RoleSchoolAdmin) != 0
	case ActionWeekPlansList:
		return s.Roles&(RoleTeacher|RoleCareStaff|RoleSchoolAdmin) != 0
	case ActionWeekPlansWrite:
		return s.Roles&(RoleTeacher|RoleSchoolAdmin) != 0
	case ActionWeekPlansTick:
		return s.Roles&(RoleStudentOS|RoleTeacher|RoleSchoolAdmin) != 0
	case ActionWeekPlansOwn:
		return s.Roles.Has(RoleStudentOS)
	case ActionLoginLog:
		return s.Roles&(RoleSchoolAdmin|RoleDPOAuditor) != 0
	case ActionBusRoutesRead, ActionBusRides:
		return s.Roles&Office != 0
	case ActionAbsencesFamily:
		return s.Roles.Has(RoleGuardian)
	case ActionAbsencesChange:
		return s.Roles&(RoleGuardian|Office) != 0
	case ActionCareOffersRead:
		return s.Roles&(RoleCareStaff|Office) != 0
	}
	return false
}
