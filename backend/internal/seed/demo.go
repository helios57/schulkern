package seed

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/feedback"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
)

// The demo seed of a test instance (slice K10, REQ-TECH-QA-011, REQ-TECH-QA-012): the school and one
// persona per role, all active. `schulkern demo-reset` writes it every night; later slices add their
// data here as their features land (classes and coaches in 1A, epochs in Phase 2).

// ErrNotDemo is the refusal of a reset on a database that `schulkern init` initialised: a school's
// real data, which the reset would wipe. It names no school and no person.
var ErrNotDemo = errors.New("demo-reset: this database was initialised with `schulkern init` and holds a school's data; " +
	"demo-reset runs only on a test instance's own database and changed nothing")

// demoLock is the advisory lock of a reset: two resets at once run one after the other.
const demoLock = 0x5c4b_de30

// Testers binds real mailboxes to personas (SCHULKERN_TESTERS): persona ID → address.
type Testers map[string]string

// ParseTesters reads SCHULKERN_TESTERS, "address:UP-09,address:UP-01" (one address per persona, a
// persona once). An empty text binds nobody. Errors name the entry by position, never the address.
func ParseTesters(raw string) (Testers, error) {
	out := Testers{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	addresses := map[string]bool{}
	for i, entry := range strings.Split(raw, ",") {
		address, persona, ok := cut(strings.TrimSpace(entry))
		if !ok {
			return nil, fmt.Errorf("SCHULKERN_TESTERS: entry %d is not address:persona", i+1)
		}
		email, err := auth.NormalizeEmail(address)
		if err != nil {
			return nil, fmt.Errorf("SCHULKERN_TESTERS: entry %d has no email address", i+1)
		}
		if _, known := ByPersona(persona); !known {
			return nil, fmt.Errorf("SCHULKERN_TESTERS: entry %d names no persona of the seed", i+1)
		}
		if _, taken := out[persona]; taken || addresses[email] {
			return nil, fmt.Errorf("SCHULKERN_TESTERS: entry %d binds a persona or an address a second time", i+1)
		}
		out[persona], addresses[email] = email, true
	}
	return out, nil
}

// cut splits "address:persona" at the last colon.
func cut(entry string) (string, string, bool) {
	i := strings.LastIndexByte(entry, ':')
	if i <= 0 || i == len(entry)-1 {
		return "", "", false
	}
	return strings.TrimSpace(entry[:i]), strings.TrimSpace(entry[i+1:]), true
}

// Reset restores the demo seed in one transaction (UJ-13.S6). With a mail domain (the public demo,
// SCHULKERN_DEMO_MAIL_DOMAIN) every persona has its role address there and the roster's addresses
// move to it; testers are refused then, so no tester's address is ever on the public demo. It
// restores the school's settings and theme, every persona of the seed active with its seed values (a persona bound to a tester takes the tester's
// address), no other account, and no session, sign-in link or second factor except the testers'.
// Kept: feedback_items with their images (their senders are personas, whose accounts stay: a
// persona's account is the one demo_personas names, also after its tester left or changed her
// address), the testers' sessions and second factors, and the API access with the API keys of the personas (testers may use them). The demo visitors' items older than 7 days
// go, and their image files some days later (blob.Grace), unless another record shows the same file.
// A second run changes nothing more. It refuses a database that `schulkern init` initialised
// (ErrNotDemo). now is the instant of the clock.
func Reset(ctx context.Context, conn *pgx.Conn, blobs *blob.Store, now time.Time, testers Testers, domain notify.MailDomain) error {
	if domain != "" && len(testers) > 0 {
		return errors.New("demo-reset: testers and a demo mail domain exclude each other")
	}
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(demoLock)); err != nil {
			return err
		}
		var school, seeded bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM school_settings), EXISTS (SELECT 1 FROM demo_seed)`).Scan(&school, &seeded); err != nil {
			return err
		}
		if school && !seeded {
			return ErrNotDemo
		}
		// The lock order of the auth tables starts with the attempts rows: they go first, before any
		// account, credential or session row of the reset.
		if _, err := tx.Exec(ctx, `DELETE FROM auth_password_attempts`); err != nil {
			return err
		}
		// Marked as a demo instance's database first: the audit trail refuses TRUNCATE on any other
		// (migration 0029), also on the first run on an empty database.
		if _, err := tx.Exec(ctx, `
			INSERT INTO demo_seed (seeded_at) VALUES ($1)
			ON CONFLICT (id) DO UPDATE SET seeded_at = EXCLUDED.seeded_at`, now); err != nil {
			return err
		}
		if err := settings.SetSchool(ctx, tx, now, settings.School{Name: SchoolName, ShortName: SchoolShortName}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE school_settings SET theme = NULL, logo = NULL, theme_version = theme_version + 1, privacy_url = NULL, phone = NULL, noon = '12:00', midday_from = DEFAULT, midday_until = DEFAULT, day_from = DEFAULT, day_until = DEFAULT, overlap_minutes = DEFAULT, languages = DEFAULT, default_language = DEFAULT, sign_in_microsoft = false, sign_in_google = false,
			       login_grade = $1, workload_bands = DEFAULT, co_decide_grade = DEFAULT, start_cutoff_month = DEFAULT, start_cutoff_day = DEFAULT, start_age = DEFAULT, device_days = DEFAULT, device_person_minutes = DEFAULT, version = version + 1`, settings.DefaultLoginGrade); err != nil {
			return err
		}
		// A persona keeps its account (and so its sender's feedback): found in demo_personas, else,
		// before the first reset that filled it, by the bound or the persona's own address.
		people := People()
		found, claimed := map[string]string{}, map[string]bool{}
		rows, err := tx.Query(ctx, `SELECT persona, user_id::text FROM demo_personas`)
		if err != nil {
			return err
		}
		known, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Persona, ID string }])
		if err != nil {
			return err
		}
		for _, k := range known {
			if _, ok := ByPersona(k.Persona); ok {
				found[k.Persona], claimed[k.ID] = k.ID, true
			}
		}
		for _, p := range people {
			if _, ok := found[p.Persona]; ok {
				continue
			}
			for _, email := range []string{testers[p.Persona], p.DemoEmail(domain), p.Email} {
				if email == "" {
					continue
				}
				var id string
				err := tx.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, email).Scan(&id)
				if errors.Is(err, pgx.ErrNoRows) || claimed[id] {
					continue
				}
				if err != nil {
					return err
				}
				found[p.Persona], claimed[id] = id, true
				break
			}
		}
		// Never nil: ANY(NULL) would match nothing, and NOT of it would delete nothing.
		kept := []string{}
		for id := range claimed {
			kept = append(kept, id)
		}
		// The communication (feature comm): what visitors wrote, booked and set goes, with the files; the personas keep their accounts, so
		// nothing of it would go with them.
		files, err := commFiles(ctx, tx)
		if err != nil {
			return err
		}
		if err := blob.MarkUnused(ctx, tx, now, files); err != nil {
			return err
		}
		for _, table := range []string{"announcements", "announcement_attachments", "comm_sendings", "conference_talks", "conference_series", "conference_rounds", "conference_plans", "conference_list_views", "conference_busy", "phone_list_consents", "photo_consents", "photo_takedowns",
			"threads", "message_attachments", "out_of_office"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		// The lunch of the visitors goes before the students and accounts it names, and its settings are the ones of a new school (feature
		// meals: the tables exist whether it is on or not).
		for _, table := range []string{"staff_meals", "staff_subscriptions", "meal_day_overrides", "meal_subscriptions", "billable_lines", "menus", "meal_prices", "meal_weekdays", "meal_billing",
			// What visitors imported and exported.
			"export_runs", "sync_issues", "sync_runs"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE comm_settings SET attachment_types = DEFAULT, attachment_max_mb = DEFAULT, separate_conferences = DEFAULT, phone_list = DEFAULT, phone_list_per = DEFAULT, phone_list_entries = DEFAULT, care_notes = DEFAULT, row_version = row_version + 1`); err != nil {
			return err
		}
		for _, sql := range []string{`DELETE FROM quiet_hours WHERE user_id IS NOT NULL`, defaultReplies, `UPDATE quiet_hours SET starts_at = '17:30', ends_at = '07:30', weekend = true`} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO meal_prices (valid_from, price_rappen, staff_price_rappen) VALUES ('0001-01-01', 950, 475)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO meal_billing (valid_from, mode) VALUES ('0001-01-01', 'PER_MEAL')`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE meal_settings SET cutoff = '08:00', periods = ARRAY['YEAR', 'UNTIL_CHRISTMAS', 'UNTIL_EASTER'], cost_centre = 'Verpflegung', weekdays_by = 'FAMILY', row_version = row_version + 1`); err != nil {
			return err
		}
		if err := clearWeekPlans(ctx, tx, now); err != nil {
			return err
		}
		if err := clearLogins(ctx, tx); err != nil {
			return err
		}
		if err := clearEmergencyList(ctx, tx); err != nil {
			return err
		}
		if err := clearDiagnoses(ctx, tx, now); err != nil {
			return err
		}
		if err := clearDocuments(ctx, tx, now); err != nil {
			return err
		}
		if err := clearFamilyForm(ctx, tx); err != nil {
			return err
		}
		if err := clearPermissions(ctx, tx); err != nil {
			return err
		}
		if err := clearLetters(ctx, tx); err != nil {
			return err
		}
		if err := clearChildLists(ctx, tx); err != nil {
			return err
		}
		// A tablet paired by a visitor is paired no more.
		for _, sql := range []string{`DELETE FROM device_codes`, `DELETE FROM device_pairings`, `UPDATE school_settings SET device_days = 90, device_person_minutes = 15, new_guardian_flags = 0`,
			// The rules of the next school year (slice 11A.2a); its preparation goes with the classes and the students, and writeNextYear makes it anew.
			`UPDATE school_settings SET last_grade = DEFAULT, coach_on_level_change = DEFAULT, preparation_readers = DEFAULT, check_weeks = DEFAULT, release_wait_minutes = DEFAULT`} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE photo_audiences a SET name = d.name, description = d.description, offered = true, text_version = 1
			FROM (VALUES ('CLASS', 'Klasse', 'Familien und Lehrpersonen der eigenen Klasse'), ('SCHOOL', 'Schule', 'Alle Familien und Mitarbeitenden'),
			             ('PUBLIC', 'Öffentlich', 'Website, Flyer und Zeitung')) d (reach, name, description) WHERE a.reach = d.reach`); err != nil {
			return err
		}
		if err := clearReports(ctx, tx, now); err != nil {
			return err
		}
		// What visitors entered in the staff plan, on the day sheet of the team and as visits; it names sites and levels, and the personas keep their accounts.
		for _, sql := range []string{`DELETE FROM chore_assignments`, `DELETE FROM chores`, `DELETE FROM chore_rules`, `DELETE FROM staff_members`, `DELETE FROM team_day_notes`, `DELETE FROM team_person_notes`, `DELETE FROM visits`, `DELETE FROM visit_kinds`,
			`INSERT INTO visit_kinds (name, position) VALUES ('Schnuppern', 1), ('Handwerk', 2), ('Elternbesuch', 3)`, `UPDATE visit_settings SET remind_at = DEFAULT, row_version = row_version + 1`} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		// The module catalog (it names subjects and teachers) and the roster go first (classes name
		// their teachers, whose accounts go next); they are written
		// again below, around the personas' accounts.
		for _, table := range []string{"modules", "module_code_numbers", "field_overrides", "guardian_link_history", "student_enrollments", "student_guardians", "students",
			"guardians", "classes", "academic_years", "households"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		// The towns' time grids (demo_towns.go) go with their windows, after everything that names a grid (the offerings, and the self
		// modules with the students and school years that hold them); the default grid stays. Only then the sites can go.
		// A visitor's saved level and site (the personas keep their accounts, so the rows would outlive the reset).
		// The lines of the bus with their riders, the groups of the care and the prepared messages of the visitors (features bus, care and
		// safety: the tables exist whether they are on or not); a new school has one message.
		for _, sql := range []string{`DELETE FROM absences`, `DELETE FROM absence_categories WHERE builtin IS NULL`,
			`UPDATE absence_categories SET label = NULL, archived_at = NULL, position = array_position(ARRAY['ILLNESS', 'APPOINTMENT', 'FAMILY'], builtin)`,
			`DELETE FROM bus_subscriptions`, `DELETE FROM bus_riders`, `DELETE FROM bus_routes`, `DELETE FROM care_offers`,
			`DELETE FROM missing_child_cases`, `DELETE FROM missing_child_words`, `DELETE FROM evacuation_events`, `DELETE FROM roll_calls`, `DELETE FROM roll_call_marks`, `DELETE FROM roll_call_results`,
			`DELETE FROM roll_call_rules WHERE NOT school`, `UPDATE roll_call_rules SET ticking = DEFAULT, parents_wait = DEFAULT, morning_due = DEFAULT, afternoon_due = DEFAULT`,
			`UPDATE roll_call_settings SET window_minutes = DEFAULT, tells_info_only = DEFAULT, late_count = DEFAULT, late_weeks = DEFAULT, row_version = row_version + 1`,
			`UPDATE safety_settings SET evacuation_tells_office = DEFAULT, evacuation_tells_coach = DEFAULT, evacuation_parents_wait = DEFAULT, take_over_minutes = DEFAULT, row_version = row_version + 1`,
			`DELETE FROM broadcast_templates`, `SELECT broadcast_first_template()`} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM catalog_scopes`); err != nil {
			return err
		}
		if err := resetContactLists(ctx, tx); err != nil {
			return err
		}
		if err := resetDates(ctx, tx); err != nil {
			return err
		}
		// What a visitor set for the time after an epoch: the reminders and the evaluation of the levels (slices 2F.10, 2F.12).
		for _, table := range []string{"completion_reminder_settings", "level_evaluations", "overview_settings"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		// The rules for half-days a visitor changed (feature schedules); the timetables and requests went with the students.
		if _, err := tx.Exec(ctx, `UPDATE schedule_settings SET min_halfdays = DEFAULT, notice_days = DEFAULT, epoch_start_only = DEFAULT, row_version = row_version + 1`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM schedule_level_halfdays`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM self_modules`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM module_offerings`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM time_windows WHERE grid_id NOT IN (SELECT time_grid_id FROM time_grids WHERE is_default)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM time_grids WHERE NOT is_default`); err != nil {
			return err
		}
		// The default grid stays, but not what a visitor made of it: its name, its Arten and its coaching settings. The questions of the
		// reflection a visitor wrote go too (their answers went with the students): without a row the built-in set holds again. So do the
		// names of the grades, whether families see the timetable and the weekly hours of a level (a level the demo keeps by name keeps
		// its row). A coach's deputy a visitor set goes as well: the personas keep their accounts, and the next visitor would see it.
		if _, err := tx.Exec(ctx, `UPDATE time_grids SET name = $1 WHERE is_default`, DefaultGridName); err != nil {
			return err
		}
		for _, table := range []string{"offering_types", "coaching_grid_settings", "coaching_own_windows", "report_choices", "report_print_settings", "reflection_catalogs", "survey_settings", "grade_labels", "role_names", "role_terms", "epoch_timetable_settings", "level_enrolment_rules", "epoch_preparers", "epoch_copies", "epoch_priority_settings", "plan_overview_levels", "plan_overview_choices", "special_days",
			"level_workload_bands", "coach_deputies"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM background_jobs WHERE kind = $1`, special.JobDraw); err != nil {
			return err
		}
		// An open page names the version of the list it shows: the list of the seed is another one.
		if _, err := tx.Exec(ctx, `UPDATE epoch_preparers_version SET row_version = row_version + 1`); err != nil {
			return err
		}
		for _, table := range []string{"time_windows", "subjects", "rooms", "sites", "invitation_waves", "email_delivery_status"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		// The audit trail refuses every row change (append-only) and TRUNCATE outside a demo instance's
		// database; the demo starts it afresh. The app role, the table's owner, gave up TRUNCATE on a
		// database that was no demo yet when migration 0033 ran (an empty one): it takes it back here.
		if _, err := tx.Exec(ctx, `GRANT TRUNCATE ON admin_audit_log TO CURRENT_USER`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `TRUNCATE admin_audit_log`); err != nil {
			return err
		}
		// Accounts outside the seed go, with everything that hangs on them; the personas' accounts
		// give up their addresses for a moment, so the bindings can move between them.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users ORDER BY user_id FOR UPDATE`); err != nil { // key order (the lock order); FOR UPDATE: the reset deletes rows and rewrites unique emails
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM users WHERE NOT (user_id = ANY($1::uuid[]))`, kept); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE users SET email = 'demo-reset+' || user_id::text || '@demo.schulkern.test' WHERE user_id = ANY($1::uuid[])`, kept); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM demo_personas`); err != nil {
			return err
		}
		bound := []string{}
		accounts := map[string]string{}
		for _, p := range people {
			email, tester := testers[p.Persona]
			if !tester {
				email = p.DemoEmail(domain)
			}
			id, err := restore(ctx, tx, now, p, found[p.Persona], email)
			if err != nil {
				return fmt.Errorf("%s: %w", p.Persona, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO demo_personas (persona, user_id) VALUES ($1, $2::uuid)`, p.Persona, id); err != nil {
				return err
			}
			accounts[p.Persona] = id
			if tester {
				bound = append(bound, id)
			}
		}
		if err := writeRoster(ctx, tx, now, accounts, domain); err != nil {
			return fmt.Errorf("roster: %w", err)
		}
		// With the roster, so the school year below is hers too.
		if err := writeTwoRoles(ctx, tx, now, accounts); err != nil {
			return fmt.Errorf("two roles: %w", err)
		}
		if err := writeContacts(ctx, tx, now); err != nil {
			return fmt.Errorf("contacts: %w", err)
		}
		if err := writeLists(ctx, tx); err != nil {
			return err
		}
		if err := writeEpochs(ctx, tx, now); err != nil {
			return err
		}
		if err := writeModules(ctx, tx, now); err != nil {
			return err
		}
		if err := writeDemoYear(ctx, tx, now, accounts); err != nil {
			return fmt.Errorf("school year: %w", err)
		}
		if err := writeDemoReports(ctx, tx, blobs, now, accounts); err != nil {
			return fmt.Errorf("year reports: %w", err)
		}
		if err := writeDemoDates(ctx, tx, now); err != nil {
			return fmt.Errorf("dates: %w", err)
		}
		if err := writeNextYear(ctx, tx, now, accounts); err != nil {
			return fmt.Errorf("the next school year: %w", err)
		}
		// The trail was emptied above, so every row now is the seed's own.
		if _, err := tx.Exec(ctx, `TRUNCATE admin_audit_log`); err != nil {
			return err
		}
		// The epochs are new ones: the reminders of open completions and the notice after each (slice 2F.10). The backfill of the
		// feature ran once, for the epochs before the reset.
		if err := catalog.ScheduleCompletionJobs(ctx, tx, now, ""); err != nil {
			return err
		}
		// So do the coach's reminders of undecided trials and unconfirmed plans (slice 2F.8).
		if err := catalog.ScheduleAllReminders(ctx, tx, now); err != nil {
			return err
		}
		// Recoveries and exits go for everybody, a tester too: a plan somebody made on the demo never runs on the day after the reset.
		for _, table := range []string{"recovery_requests", "staff_exits"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		// The anonymous demo visitors' feedback goes after a week; the testers' stays.
		_, images, err := feedback.DeleteOldDemoItems(ctx, tx, now.Add(-feedback.DemoRetention))
		if err != nil {
			return err
		}
		if err := blob.MarkUnused(ctx, tx, now, images); err != nil {
			return err
		}
		// Everyone but the testers starts signed out, without a second factor and without a password.
		// The visitors' notices go too (slice 1A.8).
		for _, table := range []string{"auth_sessions", "auth_email_tokens", "auth_totp", "auth_recovery_codes", "auth_passkeys", "auth_passwords", "notifications"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE NOT (user_id = ANY($1::uuid[]))`, bound); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, ErrNotDemo) {
		return err
	}
	if err != nil {
		return fmt.Errorf("demo-reset: %w", err)
	}
	// The images and files that nothing shows any more go some days later, by a later reset (blob.Grace).
	if _, err := blobs.RemoveUnused(ctx, conn, now); err != nil {
		return fmt.Errorf("demo-reset: %w", err)
	}
	return nil
}

// restore gives the persona its seed values under the address email and returns its user ID: the
// account id if there is one (it keeps its ID, so the feedback of its sender survives), else a new one.
func restore(ctx context.Context, tx pgx.Tx, now time.Time, p Person, id, email string) (string, error) {
	if id == "" {
		return auth.AddUser(ctx, tx, now, auth.NewUser{
			Email: email, FirstName: p.FirstName, LastName: p.LastName, Roles: p.Roles, Status: auth.StatusActive, Locale: p.Locale,
		})
	}
	_, err := tx.Exec(ctx, `
		UPDATE users SET email = $2, first_name = $3, last_name = $4, roles = $5, status = 'ACTIVE', preferred_locale = $6, updated_at = $7,
		       external_source = NULL, external_id = NULL, external_synced_at = NULL, created_by = NULL,
		       last_sign_in_at = NULL, status_before_lock = NULL, recovering_since = NULL
		WHERE user_id = $1::uuid`, id, email, p.FirstName, p.LastName, int32(p.Roles), string(p.Locale), now)
	return id, err
}

// defaultReplies are the automatic answers of a new school (migration 0302).
const defaultReplies = `UPDATE auto_replies SET body = CASE locale
	WHEN 'de-CH' THEN 'Ich bin bis {Datum} abwesend. {Vertretung} vertritt mich, liest mit und antwortet dir.'
	WHEN 'fr-CH' THEN 'Je suis absent·e jusqu''au {Datum}. {Vertretung} me remplace, lit tes messages et te répond.'
	WHEN 'it-CH' THEN 'Sono assente fino al {Datum}. {Vertretung} mi sostituisce, legge i messaggi e ti risponde.'
	ELSE 'I am away until {Datum}. {Vertretung} stands in for me, reads along and answers you.' END`

// commFiles are the names of the files of the announcements and messages, saved or still waiting.
func commFiles(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT sha256 FROM announcement_attachments UNION SELECT sha256 FROM message_attachments`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
