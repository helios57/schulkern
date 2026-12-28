// Package audit is the administrative audit trail (REQ-CUST-GOV-015, REQ-TECH-DB-010): every change
// the office makes to people, rights, settings and the year appends one row to admin_audit_log in
// the change's own transaction (who in which role, when, what, before and after, the reason). Rows
// are only ever inserted; a trigger refuses every change but the retention purge of the values. The trail stores IDs, field names and values; the names it shows are read when it is
// listed. The dashboard lists the newest rows (UJ-17.S1); the full trail with filters and the CSV
// export are slice 1B.3 (List, Actors; the RPC is package auditrpc).
package audit

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Kind is what kind of record an entry is about.
type Kind string

// The kinds of subjects.
const (
	KindStudent  Kind = "STUDENT"
	KindGuardian Kind = "GUARDIAN"
	KindStaff    Kind = "STAFF"
	// KindSchool is the school's settings (slice 1B.1); its subject is SchoolID.
	KindSchool Kind = "SCHOOL"
)

// SchoolID is the subject of an entry about the school's settings: there is one school.
const SchoolID = "00000000-0000-0000-0000-000000000000"

// Action names what was done. The UI renders it in the reader's language.
type Action string

// The actions of slice 1A.1.
const (
	// PersonCreated: a person added by hand (after_value: the staff roles, for staff).
	PersonCreated Action = "PERSON_CREATED"
	// GuardianLinked: a guardian linked to a student (related_id), with the granted flags as after_value.
	GuardianLinked Action = "GUARDIAN_LINKED"

	// The actions of slice 1A.2.

	// PersonUpdated: a field of a record without a source changed (field, before, after).
	PersonUpdated Action = "PERSON_UPDATED"
	// FieldCorrected: an imported field corrected locally (field, before, after, reason; override).
	FieldCorrected Action = "FIELD_CORRECTED"
	// CorrectionRemoved: a local correction removed, the field has the source value again (before:
	// the local value, after: the source value).
	CorrectionRemoved Action = "CORRECTION_REMOVED"
	// GuardianFlagsChanged: a guardian's rights for a student (related_id), before and after as the
	// names of the granted flags.
	GuardianFlagsChanged Action = "GUARDIAN_FLAGS_CHANGED"
	// GuardianUnlinked: a guardian's link to a student (related_id) ended (before: the flags).
	GuardianUnlinked Action = "GUARDIAN_UNLINKED"
	// AccountLocked and AccountUnlocked: a person's account (before and after: the status).
	AccountLocked   Action = "ACCOUNT_LOCKED"
	AccountUnlocked Action = "ACCOUNT_UNLOCKED"

	// SettingsChanged: a section of the school settings saved (slice 1B.1); field is the section
	// (school, calendar, sign_in), before and after its values as JSON.
	SettingsChanged Action = "SETTINGS_CHANGED"

	// The actions of slice 1A.3.

	// RolesChanged: a staff member's roles (field "roles", before and after as the role names joined
	// by ",").
	RolesChanged Action = "ROLES_CHANGED"

	// The actions of slice 1A.6.

	// InvitationSent: a person's invitation sent (field "status", before NOT_INVITED or INVITED, after
	// INVITED; before is empty for a student whose account the invitation created).
	InvitationSent Action = "INVITATION_SENT"

	// The actions of slice 1A.8.

	// CoachRoleSet: the role coach given to a teacher or taken away (field "coach_role", "coach" before or after).
	CoachRoleSet Action = "COACH_ROLE_SET"
	// CoachChanged: a student's coach (field "coach", before and after the coaches' names as they
	// were then).
	CoachChanged Action = "COACH_CHANGED"

	// StudentLevelSet: a student's level set by hand for the school year or reset (slice 2D.15; field "level", before
	// and after the level names as they were then).
	StudentLevelSet Action = "STUDENT_LEVEL_SET"

	// StudentEnters: a child enters the school (slice 11A.2a; field "first_day", after the day): enrolled at once, or waiting for a school
	// year that is in preparation or not created yet.
	StudentEnters Action = "STUDENT_ENTERS"

	// What the office sets in a school year in preparation (slice 11A.2b; related the year). YearStudentSet: for a child, field "year_choice" with
	// what stands by hand ("grade:4|class:3./4. Klasse", empty: the proposal). YearGroupMoved: where the children of a class who reach a grade go
	// ("OS 7/8|11|OS 9"). YearClassSet: a class of the year ("OS 9|Schulhaus|Simon Hunziker|12", empty before it was added and after it was
	// removed). YearReset: everything by hand taken back, field "year_reset", or the empty year removed, field "year_removed".
	YearStudentSet Action = "YEAR_STUDENT_SET"
	YearGroupMoved Action = "YEAR_GROUP_MOVED"
	YearClassSet   Action = "YEAR_CLASS_SET"
	YearReset      Action = "YEAR_RESET"

	// CoachDeputySet: a coach's deputy appointed, changed or removed (slice 2D.19; subject the coach (KindStaff), related
	// the deputy, field "deputy", before and after "Petra Lang · 2026-11-02|2026-11-13", empty for none).
	CoachDeputySet Action = "COACH_DEPUTY_SET"

	// StudentGridUnlocked and StudentGridUnlockRemoved: the offerings of another time grid were shown to one student for a
	// school year, or that was taken back (slice 2D.13; subject the student, related the grid, field "grid", after or
	// before the grid's name and the school year, "Oberstufe Spielhausen · 2026/27").
	StudentGridUnlocked      Action = "STUDENT_GRID_UNLOCKED"
	StudentGridUnlockRemoved Action = "STUDENT_GRID_UNLOCK_REMOVED"

	// The actions of slice 1A.7.

	// EmailCorrected: an address the mail server refused, corrected (field "email", before and after
	// the addresses; UJ-17.S16).
	EmailCorrected Action = "EMAIL_CORRECTED"

	// The actions of slice 1A.10.

	// StatisticsChanged: a student's data for the official statistics (field "statistics"; before and
	// after the changed fields as "key=value" joined by "; ", the AHV number only as
	// "ahv_number=CHANGED": its value is never in the trail).
	StatisticsChanged Action = "STATISTICS_CHANGED"
	// ContactChanged: a guardian's household address and phone numbers (field "contact", before and
	// after in one line each).
	ContactChanged Action = "CONTACT_CHANGED"
	// ClassListExported: the office exported a class list (subject the school, field "class_list",
	// after the filter and the number of rows as JSON).
	ClassListExported Action = "CLASS_LIST_EXPORTED"

	// The actions of slices 9B.5 and 9B.6.

	// PhoneListExported: the telephone list as a PDF (subject the school, field "phone_list", after the site, the level and the number of
	// children as JSON; never a name or a number).
	PhoneListExported Action = "PHONE_LIST_EXPORTED"
	// AttendanceWeekPrinted: the week of a site for the emergency folder as a PDF (slice 7B.3; subject the school, field "attendance_week", after the
	// site and the Monday as JSON).
	AttendanceWeekPrinted Action = "ATTENDANCE_WEEK_PRINTED"
	// ClassListPrinted: the class list as a PDF (subject the school, field "class_list_pdf", after the site, the level, the school year, the number
	// of children and whether the coach is on it as JSON).
	ClassListPrinted Action = "CLASS_LIST_PRINTED"
	// CoachListPrinted: the coach list as a PDF (subject the school, field "coach_list_pdf", after the site, the level, the school year and the number of
	// children as JSON).
	CoachListPrinted Action = "COACH_LIST_PRINTED"
	// NumberListPrinted: the phone list of the parents as a PDF for the staff (feature comm; subject the school, field "number_list_pdf", after the site, the
	// level and the number of children as JSON).
	NumberListPrinted Action = "NUMBER_LIST_PRINTED"
	// EmergencyListPrinted: the emergency list as a PDF (feature health; subject the school, field "emergency_list_pdf", after the site, the level, the
	// class, whether it held only the children with important information and the number of children as JSON).
	EmergencyListPrinted Action = "EMERGENCY_LIST_PRINTED"
	// EmergencyListSettingsChanged: the foot of that list (subject the school, field "emergency_list_foot", before and after as text).
	EmergencyListSettingsChanged Action = "EMERGENCY_LIST_SETTINGS_CHANGED"
	// DiagnosesPrinted: the list of the diagnoses as a PDF (feature health; subject the school, field "diagnoses_pdf", after the site, the level and the
	// number of children as JSON).
	DiagnosesPrinted Action = "DIAGNOSES_PRINTED"
	// DocumentKindChanged: a kind of documents was added, changed or removed (slice 9B.47; subject the school, field "document_kind", before and after what is set).
	DocumentKindChanged Action = "DOCUMENT_KIND_CHANGED"
	// ChildListSeen: somebody opened or printed a list of children with fields that only the office reads (slice 9B.21; subject the school, field "child_list_seen" or
	// "child_list_printed", after "<how many children>|<the names of the fields>"); the health tier has its own log.
	ChildListSeen Action = "CHILD_LIST_SEEN"
	// ChildListTemplate: a list for the whole team was saved or, with nothing after, removed (subject the school, field "child_list_template", after its title).
	ChildListTemplate Action = "CHILD_LIST_TEMPLATE"
	// StaffDocuments: somebody saw, opened, sent, checked, noted, deleted or corrected documents of a member of the team (slice 9B.48; subject the member (KindStaff),
	// field "document", after what was done, without the kind and the file). Of a child it stands in the access log.
	StaffDocuments Action = "STAFF_DOCUMENTS"
	// LetterChanged: a letter about a child was written, sent or removed (slice 9B.49; REQ-CUST-COMM-032; subject the child, of a trial child the school and related her record;
	// field "letter_written", "letter_sent" or "letter_removed", after the name of the template, never the text or the title; "letter_over", when the night deleted letters after
	// the period, with nothing after). LetterSettingsChanged: a template, who signs, how
	// long a trial child and the letters of a child who has left are kept, or the window of the envelopes (subject the school, field "letter_template", "letter_signers",
	// "letter_trial_months", "letter_years", "letter_window": "left" or "right") or the own signature (subject the person, field
	// "letter_signature", after "set" or empty). TrialChildChanged: a child who comes for a trial was added, changed, removed, deleted after the period or enrolled (subject the
	// school, enrolled the child; related her record; field "trial_added", "trial_changed", "trial_removed", "trial_over", "trial_enrolled"), without her name.
	LetterChanged         Action = "LETTER_CHANGED"
	LetterSettingsChanged Action = "LETTER_SETTINGS_CHANGED"
	TrialChildChanged     Action = "TRIAL_CHILD_CHANGED"
	// CommunesChanged: the communes and the confirmations for them (slice 9B.50; REQ-CUST-COMM-035 to -039). Subject the school: field "commune" (before and after its name),
	// "commune_day" (the rules), "confirmations_prepared" (after the school year), "confirmations_opened" (after the
	// commune). Subject the child: "child_commune" (before and after its name), "confirmation_finished", "confirmation_sent", "confirmation_opened" (after the commune),
	// "confirmation_discarded", "confirmation_restored". Never what a confirmation says.
	CommunesChanged Action = "COMMUNES_CHANGED"
	// DiagnosisSettingsChanged: how many years the diagnoses stay after a child left (subject the school, field "diagnosis_retention_years", 0 for ever).
	DiagnosisSettingsChanged Action = "DIAGNOSIS_SETTINGS_CHANGED"
	// FamilyFormChanged: the form of the families was put together otherwise (subject the school, field "family_form", before and after a level with its blocks or
	// the title of a block).
	FamilyFormChanged Action = "FAMILY_FORM_CHANGED"
	// FamilyFormAnswerTaken: the office took over the answer to a field that the form keeps (subject the student, field its key), never the answer.
	FamilyFormAnswerTaken Action = "FAMILY_FORM_ANSWER_TAKEN"
	// PermissionAnswerTaken: the office took over an answer about a permission (subject the student, related_id the guardian who gave it, none for the child
	// herself, field the name of the permission), never the answer.
	PermissionAnswerTaken Action = "PERMISSION_ANSWER_TAKEN"
	// FamilyFormEntered: the office entered the form of a guardian (related_id) from paper (subject the student, field "family_form"), never what it says.
	FamilyFormEntered Action = "FAMILY_FORM_ENTERED"
	// ContactRoleSet: what a guardian is to a student (related_id), field "contact_role", before and after the names of the roles.
	ContactRoleSet Action = "CONTACT_ROLE_SET"

	// The actions of slice 1C.3.

	// AdminRecovered: the operator recovered a school admin with `schulkern recover-admin` (no actor;
	// field "status", before the status, after ACTIVE): her sessions and second factor were revoked
	// and a recovery link was mailed (UJ-11.S16).
	AdminRecovered Action = "ADMIN_RECOVERED"

	// The actions of slice 5C.2 (subject the staff member).

	// RecoveryOpened: a recovery was opened after a check in person (reason the opener's).
	RecoveryOpened Action = "RECOVERY_OPENED"
	// RecoveryApproved: another school admin approved it, and every way into the account was revoked (field
	// "opened_by", before the opener's name as it was then, reason the opener's).
	RecoveryApproved Action = "RECOVERY_APPROVED"
	// RecoveryDeclined: it was declined (field "opened_by" as above, reason the decider's).
	RecoveryDeclined Action = "RECOVERY_DECLINED"
	// RecoveryWithdrawn: its opener took it back.
	RecoveryWithdrawn Action = "RECOVERY_WITHDRAWN"
	// RecoveryEnded: it ended without a decision (no actor, field "state", after "EXPIRED": nobody decided within 24
	// hours, or "CLOSED": the opener or the person was locked or lost the role).
	RecoveryEnded Action = "RECOVERY_ENDED"

	// The actions of slice 5C.3 (subject the staff member who leaves, related the successor).

	// ExitPlanned: an exit was planned or changed (field "exit", before and after "2027-01-15 · Sarah Kunz"); with a
	// reason it was planned over the warning that the successor has no teacher role.
	ExitPlanned Action = "EXIT_PLANNED"
	// ExitLifted: a planned exit was lifted (field "exit", before as above).
	ExitLifted Action = "EXIT_LIFTED"
	// ExitDone: the access ended (field "access"), and what she held went to somebody (field "handover", related and before
	// who took it over, after "coachees=10;offerings=6").
	ExitDone Action = "EXIT_DONE"

	// The actions of slice 2A.6.

	// OfferingReleased: an offering released over the soft rule TEACHER_BUSY or ROOM_BUSY with the
	// teacher's reason (subject the school, related the offering, field "offering", after the module's
	// title; override).
	OfferingReleased Action = "OFFERING_RELEASED"

	// The actions of slice 2A.8.

	// OfferingCancelled: an offering cancelled (subject the school, related the offering, field
	// "offering", before RELEASED, after the module's title).
	OfferingCancelled Action = "OFFERING_CANCELLED"

	// The actions of slice 2D.2.

	// OfferingChanged: a released offering got another time, room, teachers or maximum (subject the school,
	// related the offering, field the module's title; before and after the changed values as "key=value"
	// joined by "; ", keys time ("2 13:30 15:45": weekday, start, end; empty without a fixed time), room,
	// teachers and max; override with the reason when the maximum went below the confirmed students).
	OfferingChanged Action = "OFFERING_CHANGED"

	// The actions of slice 2A.9 (subject the school, related the module, field "module", after the
	// module's code and title).

	// ModuleDeleted: a module never offered, deleted.
	ModuleDeleted Action = "MODULE_DELETED"
	// ModuleArchived: an offered module archived.
	ModuleArchived Action = "MODULE_ARCHIVED"
	// ModuleRestored: an archived module brought back.
	ModuleRestored Action = "MODULE_RESTORED"
	// ModuleNotCounted and ModuleCounted: a module marked *Zählt nicht in der Auswertung*, and the mark taken away (slice 2G.6).
	ModuleNotCounted Action = "MODULE_NOT_COUNTED"
	ModuleCounted    Action = "MODULE_COUNTED"

	// The actions of slice 2B.6.

	// DrawRun: the draw of a limited offering at window close (no actor; subject the school, related the
	// offering, field "draw", after {"offering":"Robotik-Labor · G1","requests":11,"confirmed":8,"waitlisted":3}).
	DrawRun Action = "DRAW_RUN"
	// EnrolledOverMaximum: a student enrolled over the offering's maximum with the school admin's reason
	// (subject the student, related the offering, field "offering", after the offering's title and the
	// count, "Robotik-Labor · G1 (9 / 8)"; override).
	EnrolledOverMaximum Action = "ENROLLED_OVER_MAXIMUM"

	// PlanConfirmedOverride: the coach confirmed a plan below the school's minimum with a reason (slice 2C.1;
	// subject the student, related the plan, field "WORKLOAD_LOW", before the plan's total in WS, after the
	// minimum, "14.5" and "16"; override).
	PlanConfirmedOverride Action = "PLAN_CONFIRMED_OVERRIDE"

	// The actions of slice 2C.3 (subject the student, related the offering, field "offering").

	// EnrolledOnBehalf: staff enrolled a student (after the offering's title; before REJECTED when the entry
	// replaced a rejected one, then the rules set aside as a comma list: "REJECTED CLASH,WINDOW_CLOSED"; reason the decider's comment and override when she accepted a warning).
	EnrolledOnBehalf Action = "ENROLLED_ON_BEHALF"
	// RemovedOnBehalf: staff removed a student's enrolment (before the offering's title).
	RemovedOnBehalf Action = "REMOVED_ON_BEHALF"
	// SubmittedOnBehalf: staff submitted a student's plan (field "epoch", after the epoch's number, "2").
	SubmittedOnBehalf Action = "SUBMITTED_ON_BEHALF"

	// The enrolment decisions: subject the student, related the offering, field "offering", after the
	// offering's title, reason the decider's comment.

	// EnrolmentAccepted: the offering's teacher, the coach or the school admin accepted a pending enrolment
	// (confirmed, requested for the draw or put on the waitlist).
	EnrolmentAccepted Action = "ENROLMENT_ACCEPTED"
	// EnrolmentRejected: a pending enrolment was rejected (the comment is required).
	EnrolmentRejected Action = "ENROLMENT_REJECTED"

	// CompletionRecordedLate: a teacher or the school admin recorded or changed the completion of a participant after the closing
	// week of the epoch, with the required reason (slice 2F.1, UJ-16.E6; subject the student, related the offering, field
	// "CLOSING_WEEK_PASSED", after the offering's title, reason the reason; override).
	CompletionRecordedLate Action = "COMPLETION_RECORDED_LATE"

	// EnrolmentMoved: the school admin moved a confirmed student into another offering (slice 2D.3, UJ-17.S37;
	// subject the student, related the offering she is in now, field "offering", before the title of the one she
	// left, after the title of the new one, reason the required reason).
	EnrolmentMoved Action = "ENROLMENT_MOVED"

	// RegisteredLate: the author of an event or the school admin accepted an answer after the deadline of the registration (slice 8A.1,
	// UJ-04.E8; subject the student, related the event, field its title, before and after "open", "registered" or "not_coming", reason the
	// required reason; override).
	RegisteredLate Action = "REGISTERED_LATE"

	// ConsentChanged: a guardian decided about the photo consent of her child or answered a consent form (slice 8A.8, UJ-04.S5, E3, E10;
	// subject the student, related the form, field the audience or the title of the form, before and after "given" or "refused"; when the
	// office entered it from a paper, she is the actor and the reason is her note).
	ConsentChanged Action = "CONSENT_CHANGED"

	// PhotosTakenDown: the office looked after the public photos of a child whose consent was revoked (slice 8A.8, UJ-04.S55; subject the
	// student, field "photos", before "open", after "done").
	PhotosTakenDown Action = "PHOTOS_TAKEN_DOWN"

	// OverrideDeclined: the owner of a soft rule or the school admin declined a request (slice 2D.4, UJ-17.S46; subject
	// the student, related the record the request names, field "request", before the kind of request, after the
	// record's title, reason the required reason). An approved request writes the row of the command it replays.
	OverrideDeclined Action = "OVERRIDE_DECLINED"

	// CalendarExported, CalendarLinkCreated and CalendarLinkRenewed: the office took the calendar of another person as a file,
	// or made or renewed her subscription link (slice 5A.4; subject the teacher or the student; never the link).
	CalendarExported    Action = "CALENDAR_EXPORTED"
	CalendarLinkCreated Action = "CALENDAR_LINK_CREATED"
	CalendarLinkRenewed Action = "CALENDAR_LINK_RENEWED"
	// EnrolmentsExported: the school admin exported the enrolments of an epoch although students in the file have no
	// external ID (slice 2E.1, UJ-17.E19; subject the school, related the epoch, field "enrolments", after "epoch=2; rows=671;
	// missing=2", the required reason; an export without that warning writes no row, the history of the exports holds it).
	EnrolmentsExported Action = "ENROLMENTS_EXPORTED"

	// CoachingChanged: a coaching appointment entered, changed or removed for one student (slice 2F.9d, REQ-CUST-ACAD-054; subject
	// the student, related the appointment, field "coaching", before and after "<weekday> <start>-<end> <repeat> <first>..<last>
	// <note>", empty for none; reason and override when it was saved over warnings).
	CoachingChanged Action = "COACHING_CHANGED"

	// ScheduleChanged: the school admin approved a change of a student's half-days (slice 5B.1; subject the student, field
	// "half_days", before the week "1111001010", after the new week and its first day "1111000000 2027-02-01"; behind the ten
	// half-days "+10000" for the middays that were added, Monday to Friday, "-10000" when the school had no midday then and nobody saw them, and
	// nothing when there are none; reason and override when a rule of the school warned).
	ScheduleChanged Action = "SCHEDULE_CHANGED"

	// ReportExported: the school admin downloaded the report of a student as a PDF, for example for a guardian who is only informed (slice
	// 2G.2, REQ-CUST-ACAD-019, UJ-02.E12; subject the student, related the epoch or the school year, field "report", after "epoch=2" or
	// "year=2026-27"). A download by the family or a teacher writes no row.
	ReportExported Action = "REPORT_EXPORTED"

	// DevicePaired and DeviceRevoked: a shared tablet (slice 3A.5, UJ-11.S6; subject the school, field "device", after or before
	// "<name>; <view>"); DeviceExpired: it was not used for the school's days (no actor, before like a revocation). DeviceDaysChanged: after
	// how many days without use a pairing ends, or minutes a person's session on a tablet (fields "device_days", "device_person_minutes").
	DevicePaired      Action = "DEVICE_PAIRED"
	DeviceRevoked     Action = "DEVICE_REVOKED"
	DeviceExpired     Action = "DEVICE_EXPIRED"
	DeviceDaysChanged Action = "DEVICE_DAYS_CHANGED"

	// MealDayCancelled and MealDayAdded: staff took a child out of the lunch of one day, or signed her in (UJ-03.S16; subject the student,
	// field "meal", after the day); the office did it for a member of the staff (UJ-03.S90; subject the person).
	MealDayCancelled Action = "MEAL_DAY_CANCELLED"
	MealDayAdded     Action = "MEAL_DAY_ADDED"
	// MealGuestCancelled: the office cancelled the meal of a guest of a member of the staff (subject the person, field "guest_meal", after the day).
	MealGuestCancelled Action = "MEAL_GUEST_CANCELLED"

	// MealLinesExported: the new lunch lines of a month went into a CSV for the accounting (slice 3A.6, UJ-03.E11; subject the school,
	// field "meal_lines", after "month=2026-11; rows=5; missing=0"; reason and override when lines had no external ID).
	MealLinesExported Action = "MEAL_LINES_EXPORTED"

	// MealWaived: finance or the school admin waived a cancelled meal, *Kulanz* (slice 3A.1; subject the student, field "meal", before
	// the day "2026-11-12", after the credit in Rappen "-950", reason the required reason; override).
	MealWaived Action = "MEAL_WAIVED"
	// MealSubscribed: staff subscribed a student to lunch (slice 3A.1; subject the student, field "meals", after
	// "days=2,4; menu=VEGETARIAN; period=MONTH; from=2026-11-17").
	MealSubscribed Action = "MEAL_SUBSCRIBED"
	// MealSubscriptionChanged: staff changed a subscription (slice 3A.2; subject the student, field "meals", before and after as in
	// MealSubscribed, from the first day of the change).
	MealSubscriptionChanged Action = "MEAL_SUBSCRIPTION_CHANGED"

	// MealSubscriptionEnded: staff ended a subscription (slice 3A.3; subject the student, field "meals", before the subscription as in
	// MealSubscribed, after the last day; empty for a planned one that was taken back, "open" for an end that was).
	MealSubscriptionEnded Action = "MEAL_SUBSCRIPTION_ENDED"
	// LunchWeekPrinted: somebody took the week of the lunch list as a file (slice 7B.7; subject the school, field "lunch_week", after its site and Monday).
	LunchWeekPrinted Action = "LUNCH_WEEK_PRINTED"
	// StaffLunchSaved: the office entered the weekly lunch of an adult (slice 7B.6; subject the account or the member of the staff plan, field "meals", before
	// the weekdays "2,4", after "days=2,4; from=2027-02-01", without weekdays for an end).
	StaffLunchSaved Action = "STAFF_LUNCH_SAVED"
	// MealReductionSet: finance or the school admin set, changed or removed the reduction of a subscription (slice 3A.3; subject the
	// student, field "meals", before and after the percentage, "0" for none; reason the required reason; override).
	MealReductionSet Action = "MEAL_REDUCTION_SET"

	// YearReportFinished: the year report of a student was finished as a version that nothing changes any more (slice 6B.3, REQ-CUST-ACAD-075;
	// subject the student, related the school year, field "year_report", after the year and the number "2026/27=1"; reason and override when
	// something was empty). YearReportCorrection: a correction of that version was begun.
	YearReportFinished   Action = "YEAR_REPORT_FINISHED"
	YearReportCorrection Action = "YEAR_REPORT_CORRECTION"
	// YearReportWithdrawn: finishing a correction took this version back from the family.
	YearReportWithdrawn Action = "YEAR_REPORT_WITHDRAWN"

	// LoginServiceChanged: the school admin added, changed or removed a service of the children's logins (feature logins, issue #398; subject the
	// school, field "login_service", before and after "<name> · <address> · <fields, a secret one with *>", empty for none). Whether uncovering and
	// printing are logged is SettingsChanged, field "login_log_reads". Who changed the login of a child stands in the feature's own log, never here.
	LoginServiceChanged Action = "LOGIN_SERVICE_CHANGED"

	// ChoreOverlap: a chore given to a student for weeks of which she has it in one already (REQ-CUST-OPS-019; subject the student, field "chore", after the
	// chore with the first and the last Monday "Tafel putzen|2026-09-28|2026-10-05"; reason the required reason; override).
	ChoreOverlap Action = "CHORE_OVERLAP"

	// SchoolDateChanged: the school admin added, changed or removed a date of the school year or a kind of dates, copied the dates into the next year or
	// released drafts (REQ-CUST-COMM-020 to -022; subject the school, field "date", "kind", "copy" or "release", before and after in words). A holiday is a
	// change of the calendar, SettingsChanged. StaffPlacesChanged: where a member of the staff works (subject her account, field "places").
	SchoolDateChanged  Action = "SCHOOL_DATE_CHANGED"
	StaffPlacesChanged Action = "STAFF_PLACES_CHANGED"
	// YearPartChanged: a school admin released a part of the next school year for the team, changed for whom or by when, or took it back
	// (REQ-CUST-GOV-079; subject the school, field the part, before and after "2027/28|PLACES|2|30.04.2027": the year, the audience, how many places or
	// persons, the deadline; empty for none).
	YearPartChanged Action = "YEAR_PART_CHANGED"

	// BusRidesSet: the office set which bus a child takes (slice 6C.0, UJ-03.S71; subject the student, field "rides", before and after
	// "2026-11-02: 1O Dorfplatz (Route Nord), 1H …"; reason and override when a trip has more children than seats).
	BusRidesSet Action = "BUS_RIDES_SET"

	// AbsenceConfirmed: the office confirmed a report about days that were over, or one that waited for a call (slice 6C.1, UJ-03.E8; subject
	// the student, field "absence", after the days "2026-11-16|2026-11-16|PM"; reason the required reason; override). AbsenceChanged: the office
	// changed or withdrew an absence (before and after the days; a reason for days that were over). Never the category or the note.
	AbsenceConfirmed Action = "ABSENCE_CONFIRMED"
	AbsenceChanged   Action = "ABSENCE_CHANGED"

	// The actions of slice 9B.2 (subject the student, related the guardian it names, none for somebody without an account; field
	// "pickup_restriction", before and after "KESB 2027-014 · 2027-01-11|2027-07-31", the last day empty without an end, with " · <name>"
	// for somebody without an account). Whoever is named never reads the entry (Filter.Reader).
	PickupRestrictionRecorded Action = "PICKUP_RESTRICTION_RECORDED"
	PickupRestrictionChanged  Action = "PICKUP_RESTRICTION_CHANGED"
	PickupRestrictionEnded    Action = "PICKUP_RESTRICTION_ENDED"
	// FamilyCheckDone: finance has checked the contract after a change of a debtor's rights (subject the guardian, related the student, field
	// "contract", before the day of the change).
	FamilyCheckDone Action = "FAMILY_CHECK_DONE"

	// APICall: a command made with a personal API key whose service wrote no row of its own (slice 1D.20,
	// REQ-TECH-SEC-014; subject the school, field the method, after the result code such as "OK" or
	// "INVALID_ARGUMENT"; never a body, a name or a reason). The row's via_api_key names the key.
	APICall Action = "API_CALL"
)

// Trace is what the transport of a call made with a personal API key hands down to Append (slice 1D.20): the
// key's name, which every row of the call carries (*über API: <name>*), and whether the call wrote a row.
type Trace struct {
	Via      string
	appended atomic.Bool
}

// Appended reports whether a row was appended in the call.
func (t *Trace) Appended() bool { return t.appended.Load() }

type traceKey struct{}

// WithTrace returns ctx carrying t: Append marks the rows with t.Via and records that it wrote one.
func WithTrace(ctx context.Context, t *Trace) context.Context {
	return context.WithValue(ctx, traceKey{}, t)
}

// Entry is one row to append.
type Entry struct {
	ActorUserID string
	// ActorRoles are the roles of the actor's session (0 for the operator's CLI and an import).
	ActorRoles  authz.Role
	Action      Action
	SubjectKind Kind
	SubjectID   string
	RelatedID   string // "" without one
	// NamedID is the account a pickup restriction names, also one of nobody's guardian: it never reads the entry (readable). "" without one.
	NamedID  string
	Field    string
	Before   string
	After    string
	Reason   string
	Override bool
}

// DB is what Append needs: the transaction of the change.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Append writes an entry in the caller's transaction. now is the instant of the injected clock.
func Append(ctx context.Context, db DB, now time.Time, e Entry) error {
	if e.Action == "" || e.SubjectKind == "" || e.SubjectID == "" {
		return errors.New("audit: an entry needs an action and a subject")
	}
	t, _ := ctx.Value(traceKey{}).(*Trace)
	via := ""
	if t != nil {
		via = t.Via
	}
	_, err := db.Exec(ctx, `
		INSERT INTO admin_audit_log (at, actor_user_id, actor_roles, action, subject_kind, subject_id, related_id, field,
		                             before_value, after_value, reason, override, via_api_key, named_id)
		VALUES ($1, NULLIF($2, '')::uuid, $12, $3, $4, $5::uuid, NULLIF($6, '')::uuid, NULLIF($7, ''),
		        NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''), $11, NULLIF($13, ''), NULLIF($14, '')::uuid)`,
		now, e.ActorUserID, string(e.Action), string(e.SubjectKind), e.SubjectID, e.RelatedID, e.Field,
		e.Before, e.After, e.Reason, e.Override, int32(e.ActorRoles), via, e.NamedID)
	if err != nil {
		return fmt.Errorf("audit: appending %s: %w", e.Action, err)
	}
	if t != nil {
		t.appended.Store(true)
	}
	return nil
}

// Row is an entry as the dashboard shows it, with the names read now. A name is "" when its record
// no longer exists.
type Row struct {
	ID          string
	At          time.Time
	ActorName   string
	ActorRoles  authz.Role
	Action      Action
	SubjectKind Kind
	SubjectName string
	RelatedName string
	Field       string
	Before      string
	After       string
	Reason      string
	Override    bool
	// ViaAPIKey is the name of the personal API key the change was made with; "" in the browser.
	ViaAPIKey string
}

// Querier is what Recent needs: a pool or a transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Reader is what List needs: a transaction, so the count and the page are one snapshot.
type Reader interface {
	Querier
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// named is the select list and the joins that read the names of an entry now; the entries are a.
const named = `
		SELECT a.entry_id::text, a.at, coalesce(actor.first_name || ' ' || actor.last_name, ''), a.actor_roles, a.action, a.subject_kind,
		       coalesce(CASE a.subject_kind
		           WHEN 'STUDENT' THEN st.first_name || ' ' || st.last_name
		           WHEN 'GUARDIAN' THEN gu.first_name || ' ' || gu.last_name
		           ELSE su.first_name || ' ' || su.last_name END, ''),
		       coalesce(rel.first_name || ' ' || rel.last_name, ru.first_name || ' ' || ru.last_name, ''),
		       coalesce(a.field, ''), coalesce(a.before_value, ''), coalesce(a.after_value, ''), coalesce(a.reason, ''), a.override, coalesce(a.via_api_key, '')
		FROM admin_audit_log a
		LEFT JOIN users actor ON actor.user_id = a.actor_user_id
		LEFT JOIN students st ON a.subject_kind = 'STUDENT' AND st.student_id = a.subject_id
		LEFT JOIN guardians g ON a.subject_kind = 'GUARDIAN' AND g.guardian_id = a.subject_id
		LEFT JOIN users gu ON gu.user_id = g.user_id
		LEFT JOIN users su ON a.subject_kind = 'STAFF' AND su.user_id = a.subject_id
		LEFT JOIN students rel ON rel.student_id = a.related_id
		LEFT JOIN guardians rg ON a.action LIKE 'PICKUP_RESTRICTION_%' AND rg.guardian_id = a.related_id
		LEFT JOIN users ru ON ru.user_id = rg.user_id`

// readable keeps from the reader $%d the entries about the pickup restrictions of a child for whom one ever named her, as a guardian or by her
// account: the named person never learns of it, also not as a school admin or DPO and not after its end (REQ-CUST-SAFE-012).
const readable = `(a.action NOT LIKE 'PICKUP_RESTRICTION_%%' OR NOT EXISTS (
	SELECT 1 FROM admin_audit_log n WHERE n.action LIKE 'PICKUP_RESTRICTION_%%' AND n.subject_id = a.subject_id AND (n.named_id = NULLIF($%[1]d, '')::uuid
	    OR n.related_id IN (SELECT guardian_id FROM guardians WHERE user_id = NULLIF($%[1]d, '')::uuid))))`

// Recent returns the newest limit entries, newest first.
func Recent(ctx context.Context, db Querier, limit int) ([]Row, error) {
	return RecentFor(ctx, db, "", limit)
}

// RecentFor returns the newest limit entries the reader may see, newest first.
func RecentFor(ctx context.Context, db Querier, reader string, limit int) ([]Row, error) {
	rows, err := db.Query(ctx, named+`
		WHERE `+fmt.Sprintf(readable, 1)+`
		ORDER BY a.at DESC, a.entry_id DESC
		LIMIT $2`, reader, limit)
	if err != nil {
		return nil, fmt.Errorf("audit: listing: %w", err)
	}
	return collect(rows)
}

// Cursor is the position after the last entry of a page: the trail is ordered by (at, entry_id),
// newest first, so a page that follows starts behind it whatever was appended meanwhile.
type Cursor struct {
	At time.Time
	ID string
}

// Filter selects entries for the full trail (UJ-17.S25). Zero values do not filter.
type Filter struct {
	// Reader is the account that reads: an entry about a pickup restriction that names her is not in the trail she sees.
	Reader string
	// From and To bound the instant: From <= at < To.
	From, To time.Time
	// ActorUserID is the person who acted.
	ActorUserID string
	// Actions are the actions to show; empty for all.
	Actions []Action
	// OverridesOnly keeps the entries of an override (a rule set aside with a reason).
	OverridesOnly bool
	// After continues behind the last entry of the page before; nil for the first page.
	After *Cursor
}

// where returns the conditions of a filter (without the cursor) and their arguments, from $1.
func (f Filter) where() (string, []any) {
	conds := []string{"true"}
	var args []any
	add := func(cond string, arg any) {
		args = append(args, arg)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.Reader != "" {
		add(readable, f.Reader)
	}
	if !f.From.IsZero() {
		add("a.at >= $%d", f.From)
	}
	if !f.To.IsZero() {
		add("a.at < $%d", f.To)
	}
	if f.ActorUserID != "" {
		add("a.actor_user_id = $%d::uuid", f.ActorUserID)
	}
	if len(f.Actions) > 0 {
		names := make([]string, len(f.Actions))
		for i, a := range f.Actions {
			names[i] = string(a)
		}
		add("a.action = ANY($%d::text[])", names)
	}
	if f.OverridesOnly {
		conds = append(conds, "a.override")
	}
	out := conds[0]
	for _, c := range conds[1:] {
		out += " AND " + c
	}
	return out, args
}

// List returns up to limit entries of the filter, newest first, behind f.After, and how many
// entries the filter matches in all. Both are read in one snapshot.
func List(ctx context.Context, db Reader, f Filter, limit int) (rows []Row, total int, err error) {
	where, args := f.where()
	if err := db.QueryRow(ctx, `SELECT count(*) FROM admin_audit_log a WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("audit: counting: %w", err)
	}
	page := where
	if f.After != nil {
		args = append(args, f.After.At, f.After.ID)
		page += fmt.Sprintf(" AND (a.at, a.entry_id) < ($%d, $%d::uuid)", len(args)-1, len(args))
	}
	args = append(args, limit)
	q, err := db.Query(ctx, named+`
		WHERE `+page+`
		ORDER BY a.at DESC, a.entry_id DESC
		LIMIT $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("audit: listing: %w", err)
	}
	rows, err = collect(q)
	return rows, total, err
}

// Actor is a person who has acted in the trail, with the name read now.
type Actor struct {
	UserID string
	Name   string
}

// Actors lists the people with at least one entry, by name (the person filter of the trail). An
// entry of the operator or an import has no actor; a person whose account is gone is left out.
func Actors(ctx context.Context, db Querier) ([]Actor, error) {
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name
		FROM users u
		WHERE EXISTS (SELECT 1 FROM admin_audit_log a WHERE a.actor_user_id = u.user_id)
		ORDER BY u.first_name, u.last_name, u.user_id`)
	if err != nil {
		return nil, fmt.Errorf("audit: listing the actors: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Actor])
	if err != nil {
		return nil, fmt.Errorf("audit: listing the actors: %w", err)
	}
	return out, nil
}

func collect(rows pgx.Rows) ([]Row, error) {
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Row, error) {
		var r Row
		var action, kind string
		var roles int32
		err := row.Scan(&r.ID, &r.At, &r.ActorName, &roles, &action, &kind, &r.SubjectName, &r.RelatedName,
			&r.Field, &r.Before, &r.After, &r.Reason, &r.Override, &r.ViaAPIKey)
		r.Action, r.SubjectKind, r.ActorRoles = Action(action), Kind(kind), authz.Role(roles)
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("audit: listing: %w", err)
	}
	return out, nil
}
