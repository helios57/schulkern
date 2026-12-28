package seed_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// What visitors and testers did in one part of the school is gone after a reset. The parts share two of them, because one takes many seconds: each of the
// first four finds the demo as the first reset left it, changes its part and returns what it checks after the second reset; the exits come between the
// second one and the third, a week later.
func TestReset_whatVisitorsDidGoes(t *testing.T) {
	t.Parallel()
	pool, ctx := demoPool(t), context.Background()
	blobs, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer blobs.Close()
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	type part struct {
		name string
		gone func(t *testing.T)
	}
	reset := func(at time.Time, testers seed.Testers, parts []part) {
		t.Helper()
		if err := seed.Reset(ctx, conn, blobs, at, testers, ""); err != nil {
			t.Fatal(err)
		}
		for _, p := range parts {
			t.Run(p.name, p.gone)
		}
	}
	communication, files := visitCommunication(t, pool, blobs)
	parts := []part{{"the dates", visitDates(t, pool)}, {"the year reports", visitYearReports(t, pool)}, {"two roles", checkTwoRoles(t, pool)}, {"the communication", communication}}
	reset(townsDay.Add(time.Hour), nil, parts)
	parts = []part{{"the recoveries and exits", visitExits(t, pool)}, {"the files", files}}
	reset(townsDay.Add(time.Hour+blob.Grace), seed.Testers{"UP-04": "tester@example.ch"}, parts)
}

// visitorSettings are what a visitor of the demo changes in each table of settings, in this order.
var visitorSettings = [][2]string{
	{"school_settings", `UPDATE school_settings SET name = 'Schule der Besucher', short_name = 'Besucher', login_grade = 12, sign_in_google = true, sign_in_microsoft = true,
		privacy_url = 'https://example.ch', phone = '+41440123456', noon = '11:30', midday_from = NULL, midday_until = NULL, day_from = '08:00', day_until = '15:00', overlap_minutes = 10, co_decide_grade = 11, start_cutoff_month = 4, start_cutoff_day = 30, start_age = 5, device_days = 7, device_person_minutes = 60, new_guardian_flags = 4, workload_bands = '{1,2,3,4,5,6}',
		theme = '\x0801', logo = '\x89', languages = '{fr-CH}', default_language = 'fr-CH',
		last_grade = 8, coach_on_level_change = 'KEEP', preparation_readers = 'STAFF', check_weeks = false, release_wait_minutes = 0`},
	{"academic_years", `UPDATE academic_years SET name = name || ' neu'`},
	{"year_class_moves", `UPDATE year_class_moves SET to_class_id = NULL, set_at = now()`},
	{"year_student_choices", `INSERT INTO year_student_choices (academic_year_id, student_id, goes, seen, set_at)
		SELECT y.academic_year_id, e.student_id, true, '', now() FROM academic_years y, student_enrollments e WHERE NOT year_released(y.academic_year_id) AND e.active_period @> year_base_day(y.academic_year_id)
		ON CONFLICT (academic_year_id, student_id) DO UPDATE SET goes = true, class_set = false, class_id = NULL`},
	{"school_holidays", `UPDATE school_holidays SET name = 'Freier Tag'`},
	{"date_kinds", `INSERT INTO date_kinds (name) VALUES ('Neue Terminart')`},
	{"school_dates", `INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day) SELECT academic_year_id, kind_id, 'Termin der Besucher', '2026-11-02', '2026-11-02'
		FROM academic_years, date_kinds WHERE NOT day_off LIMIT 1`},
	{"school_date_years", `UPDATE school_date_years SET letter_text = 'Text der Besucher', dates_released = true`},
	{"school_date_imports", `INSERT INTO school_date_imports (academic_year_id, entry, date_id, title, first_day, last_day) SELECT academic_year_id, 'x', uuidv7(), 'x', '2026-11-02', '2026-11-02' FROM academic_years`},
	{"school_date_places", `DELETE FROM school_date_places`},
	{"year_parts", `UPDATE year_parts SET audience = 'PERSONS', deadline = NULL, reminded = true, round = 5`},
	{"year_part_places", `INSERT INTO year_part_places (academic_year_id, part, site_id) SELECT academic_year_id, part, site_id FROM year_parts, sites`},
	{"staff_places", `DELETE FROM staff_places`},
	{"date_letter_receipts", `DELETE FROM date_letter_receipts`},
	{"sites", `INSERT INTO sites (name) VALUES ('Neuer Standort')`},
	{"site_travel", `UPDATE site_travel SET minutes = 599`},
	{"rooms", `INSERT INTO rooms (name) VALUES ('Neues Zimmer')`},
	{"subjects", `INSERT INTO subjects (name, prefix) VALUES ('Neues Fach', 'XYZ')`},
	{"school_levels", `UPDATE school_levels SET name = 'Neue Stufe' WHERE name = 'Mittelstufe'`},
	{"level_workload_bands", `INSERT INTO level_workload_bands (level_id, position, from_ws, to_ws) SELECT level_id, 1, 5, 6 FROM school_levels WHERE name = 'Oberstufe'`},
	{"grade_labels", `INSERT INTO grade_labels (grade, label) VALUES (2, 'Neue Klasse')`},
	{"role_names", `INSERT INTO role_names (role, name) VALUES ('CARE_STAFF', 'Hort-Team')`},
	{"role_terms", `INSERT INTO role_terms (user_id, role, valid_until, given_at) SELECT user_id, 4, '2027-06-30', now() FROM demo_personas LIMIT 1`},
	{"time_grids", `UPDATE time_grids SET name = 'Neues Raster' WHERE is_default`},
	{"time_windows", `UPDATE time_windows SET ends_at = ends_at - interval '5 minutes'`},
	{"grid_grade_rules", `INSERT INTO grid_grade_rules (grid_id, grade) SELECT time_grid_id, 0 FROM time_grids WHERE NOT is_default ORDER BY name LIMIT 1`},
	{"offering_types", `INSERT INTO offering_types (grid_id, label, kind, colour, position) SELECT time_grid_id, 'Eigene Art', 'GUIDED', 1, 9 FROM time_grids WHERE is_default`},
	{"coaching_grid_settings", `INSERT INTO coaching_grid_settings (grid_id, enabled, updated_at) SELECT time_grid_id, true, now() FROM time_grids WHERE is_default`},
	{"coaching_windows", `INSERT INTO coaching_windows (window_id) SELECT time_window_id FROM time_windows WHERE kind = 'MODULE' ON CONFLICT DO NOTHING`},
	{"coaching_own_windows", `INSERT INTO coaching_own_windows (grid_id, weekday, starts_at, ends_at) SELECT time_grid_id, 1, '07:00', '07:30' FROM time_grids WHERE is_default`},
	{"epoch_year_settings", `INSERT INTO epoch_year_settings (academic_year_id, year_planning_from, updated_at) SELECT academic_year_id, '2000-01-01', now() FROM academic_years
		ON CONFLICT (academic_year_id) DO UPDATE SET year_planning_from = excluded.year_planning_from`},
	{"special_days", `INSERT INTO special_days (epoch_id, name, first_day, last_day, window_opens, window_closes, in_year_report, draw_seed)
		SELECT epoch_id, 'Tag der Besucher', lower(active_period), lower(active_period), now(), now() + interval '1 day', true, 1 FROM epochs`},
	{"special_day_places", `INSERT INTO special_day_places (special_day_id, site_id) SELECT special_day_id, site_id FROM special_days, sites`},
	{"special_day_classes", `INSERT INTO special_day_classes (special_day_id, class_id) SELECT special_day_id, class_id FROM special_days, classes`},
	{"special_day_times", `INSERT INTO special_day_times (special_day_id, weekday, starts_at, ends_at) SELECT special_day_id, 0, '08:00', '12:00' FROM special_days`},
	{"special_offering_days", `WITH o AS (INSERT INTO special_offerings (special_day_id, title, starts_at, ends_at) SELECT special_day_id, 'Hütte', '08:00', '12:00' FROM special_days RETURNING offering_id, special_day_id)
		INSERT INTO special_offering_days (offering_id, day) SELECT o.offering_id, d.first_day FROM o JOIN special_days d USING (special_day_id)`},
	{"epoch_timetable_settings", `INSERT INTO epoch_timetable_settings (families) VALUES (false)`},
	{"epoch_priority_settings", `INSERT INTO epoch_priority_settings (rule) VALUES ('LAST_OF_LEVEL')`},
	{"level_enrolment_rules", `UPDATE level_enrolment_rules SET student = NOT student, guardians = NOT guardians, copy_enrolments = NOT copy_enrolments`},
	{"epoch_copy_offerings", `WITH o AS (SELECT offering_id, epoch_id FROM module_offerings LIMIT 1),
		c AS (INSERT INTO epoch_copies (epoch_id, source_epoch_id, with_enrolments, copied_at) SELECT o.epoch_id, e.epoch_id, false, now() FROM o JOIN epochs e ON e.epoch_id <> o.epoch_id LIMIT 1)
		INSERT INTO epoch_copy_offerings (offering_id, epoch_id, row_version) SELECT offering_id, epoch_id, 1 FROM o`},
	{"plan_overview_levels", `UPDATE plan_overview_levels SET enabled = NOT enabled`},
	{"plan_overview_choices", `INSERT INTO plan_overview_choices (user_id, updated_at) SELECT user_id, now() FROM demo_personas LIMIT 1`},
	{"report_choices", `INSERT INTO report_choices (user_id, updated_at) SELECT user_id, now() FROM demo_personas LIMIT 1`},
	{"report_print_settings", `INSERT INTO report_print_settings (student_id, print_target, updated_at) SELECT student_id, false, now() FROM students LIMIT 1`},
	{"reflection_catalogs", `INSERT INTO reflection_catalogs (version, payload, created_at) VALUES (1, '\x00', now())`},
	{"completion_reminder_settings", `INSERT INTO completion_reminder_settings (count, first_days, second_days, third_days, updated_at) VALUES (1, 2, 3, 4, now())`},
	{"overview_settings", `INSERT INTO overview_settings (title, body, pass_percent, updated_at) VALUES ('Titel der Besucher', 'Text der Besucher', 70, now())`},
	{"level_evaluations", `UPDATE level_evaluations SET mode = 'COMPLETION_SHEET'`},
	{"coach_deputies", `INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) SELECT min(user_id::text)::uuid, max(user_id::text)::uuid, '[2026-10-01,2026-11-01)', now()
		FROM demo_personas`},
	{"survey_settings", `INSERT INTO survey_settings (payload, row_version, updated_at) VALUES ('\x00', 1, now())`},
	{"surveys", `INSERT INTO surveys (kind, epoch_id, opens_on, closes_on, created_at) SELECT 'OFFERING', epoch_id, '2026-12-14', '2026-12-18', now() FROM epochs WHERE year_released(academic_year_id) AND number = 2`},
	{"survey_offerings", `INSERT INTO survey_offerings (survey_id, offering_id) SELECT s.survey_id, o.offering_id FROM surveys s JOIN module_offerings o ON o.epoch_id = s.epoch_id LIMIT 1`},
	{"absence_categories", `INSERT INTO absence_categories (label, position) VALUES ('Zahnarzt', 9)`},
	{"visits", `INSERT INTO visits (day, parts, first_name, last_name, eats, updated_at) VALUES ('2027-01-14', B'100', 'Sara', 'Wenger', false, '2027-01-11')`},
	{"visit_kinds", `UPDATE visit_kinds SET name = name || ' neu'`},
	{"visit_settings", `UPDATE visit_settings SET remind_at = '07:00'`},
	{"staff_members", `INSERT INTO staff_members (first_name, last_name, site_id, last_day, updated_at) SELECT 'Nina', 'Baumgartner', site_id, '2027-01-29', now() FROM sites LIMIT 1`},
	{"care_offers", `INSERT INTO care_offers (name, kind, weekdays, starts_at, ends_at, places, price_rappen) VALUES ('Hort', 'TERM', 31, '15:30', '17:30', 12, 2800)`},
	{"safety_settings", `UPDATE safety_settings SET evacuation_tells_office = false, evacuation_parents_wait = true, take_over_minutes = 60`},
	{"roll_call_settings", `UPDATE roll_call_settings SET window_minutes = 30, tells_info_only = true, late_count = 1`},
	{"roll_call_rules", `INSERT INTO roll_call_rules (level_id, morning_due) SELECT level_id, '06:00' FROM school_levels LIMIT 1`},
	{"broadcast_templates", `UPDATE broadcast_templates SET name = 'Von einem Besucher'`},
	{"broadcast_template_texts", `UPDATE broadcast_template_texts SET title = 'Von einem Besucher'`},
	{"bus_stops", `WITH r AS (INSERT INTO bus_routes (name) VALUES ('Linie') RETURNING route_id) INSERT INTO bus_stops (route_id, name) SELECT route_id, 'Halt' FROM r`},
	{"bus_timetables", `INSERT INTO bus_timetables (route_id, direction, valid_period, weekdays, school_time, created_at) SELECT route_id, 'OUT', '[2026-10-05,)', 1, '07:50', '2026-10-05' FROM bus_routes`},
	{"bus_timetable_stops", `INSERT INTO bus_timetable_stops (timetable_id, stop_id, position, name, stops_at) SELECT timetable_id, stop_id, 0, 'Halt', '07:30' FROM bus_timetables JOIN bus_stops USING (route_id)`},
	{"bus_routes", `UPDATE bus_routes SET name = 'Besucherlinie'`},
	{"bus_subscriptions", `INSERT INTO bus_subscriptions (student_id, weekday, direction, stop_id, valid_period, created_at)
		SELECT (SELECT student_id FROM students ORDER BY student_id LIMIT 1), 1, 'OUT', stop_id, '[2026-10-05,)', '2026-10-05' FROM bus_stops`},
	{"catalog_scopes", `INSERT INTO catalog_scopes (user_id, updated_at) SELECT user_id, now() FROM demo_personas LIMIT 1`},
	{"contact_roles", `INSERT INTO contact_roles (name, place) VALUES ('Neue Rolle', 9)`},
	{"contact_list_settings", `UPDATE contact_list_settings SET teachers_own_site = true`},
	{"contact_list_scopes", `INSERT INTO contact_list_scopes (user_id, list, updated_at) SELECT user_id, 'PHONES', now() FROM demo_personas LIMIT 1`},
	{"coach_settings", `UPDATE coach_settings SET role_required = true`},
	{"coach_roles", `INSERT INTO coach_roles (user_id, given_at) SELECT user_id, now() FROM demo_personas LIMIT 1`},
	{"meal_settings", `UPDATE meal_settings SET cutoff = '07:00', cost_centre = 'x'`},
	{"meal_prices", `INSERT INTO meal_prices VALUES ('2026-12-01', 1200, 600)`},
	{"meal_flat_rates", `WITH b AS (INSERT INTO meal_billing VALUES ('2027-09-01', 'FLAT') RETURNING valid_from) INSERT INTO meal_flat_rates SELECT valid_from, 1, 5, 5 FROM b`},
	{"meal_billing", `INSERT INTO meal_billing VALUES ('2027-10-01', 'NONE')`},
	{"staff_subscriptions", `INSERT INTO staff_subscriptions (user_id, weekdays, menu, first_day, created_at) SELECT user_id, 1, 'VEGAN', '2028-01-01', now() FROM users WHERE roles & 8 <> 0 LIMIT 1`},
	{"meal_weekdays", `INSERT INTO meal_weekdays (weekdays) VALUES (1)`},
	{"menu_dishes", `WITH m AS (INSERT INTO menus (week_start, updated_at) VALUES ('2026-11-02', now()) RETURNING week_start)
		INSERT INTO menu_dishes (week_start, meal_date, menu, dish) SELECT week_start, week_start, 'VEGAN', 'x' FROM m`},
	{"schedule_settings", `UPDATE schedule_settings SET min_halfdays = 3, notice_days = 28, epoch_start_only = true, row_version = row_version + 1`},
	{"year_report_templates", `UPDATE year_report_templates SET title = 'Bericht der Besucher', guide = ''`},
	{"year_report_sections", `UPDATE year_report_sections SET title = 'Neuer Abschnitt'`},
	{"year_report_blocks", `INSERT INTO year_report_blocks (section_id, position, kind, name, modules_of, subject_id, opening_one, opening_many, responsible, updated_at)
		SELECT s.section_id, 9, 'MODULES', 'Neues Fach', 'SUBJECT', (SELECT subject_id FROM subjects ORDER BY name LIMIT 1), '', '', 'TEACHERS', now() FROM year_report_sections s LIMIT 1`},
	{"year_report_stages", `UPDATE year_report_stages SET name = 'Etappe der Besucher', due_on = NULL`},
	{"year_report_readers", `DELETE FROM year_report_readers`},
	{"year_report_notes", `UPDATE year_report_notes SET text = 'Bemerkung der Besucher'`},
	{"year_report_suggestions", `UPDATE year_report_suggestions SET title = 'Vorschlag der Besucher', draft = true`},
	{"year_report_sentences", `UPDATE year_report_sentences SET text = 'x' || md5(sentence_id::text)`},
	{"emergency_list_settings", `UPDATE emergency_list_settings SET phone = '+41440003399', numbers = 'x', sentence = 'y'`},
	{"emergency_list_prints", `INSERT INTO emergency_list_prints (only_important, content, printed_at) VALUES (true, decode(repeat('01', 32), 'hex'), now())`},
	{"diagnosis_settings", `UPDATE diagnosis_settings SET retention_years = 3, row_version = row_version + 1`},
	{"permission_topics", `INSERT INTO permission_topics (name, description, options, position) VALUES ('Frage der Besucher', '', '{Nein,Ja}', 99)`},
	{"permission_levels", `INSERT INTO permission_levels (topic_id, level_id, asked, child_answers) SELECT topic_id, level_id, false, false FROM permission_topics, school_levels WHERE reach = 'CLASS'`},
	{"permission_settings", `UPDATE permission_settings SET withdraw_at_once = true`},
	{"family_form_blocks", `INSERT INTO family_form_blocks (title, place) VALUES ('Block der Besucher', 99)`},
	{"family_form_fields", `INSERT INTO family_form_fields (block_id, name, kind, place) SELECT block_id, 'Frage', 'CHOICE', 1 FROM family_form_blocks WHERE title = 'Block der Besucher'`},
	{"family_form_options", `INSERT INTO family_form_options (field_id, name, place) SELECT field_id, 'Antwort', 1 FROM family_form_fields WHERE name = 'Frage'`},
	{"family_form_levels", `INSERT INTO family_form_levels (level_id) SELECT level_id FROM school_levels LIMIT 1`},
	{"family_form_level_blocks", `INSERT INTO family_form_level_blocks (level_id, block_id, place) SELECT level_id, block_id, 1 FROM family_form_levels, family_form_blocks WHERE title = 'Block der Besucher'`},
	{"family_form_checks", `INSERT INTO family_form_checks (deadline, remind_days, entry_days, started_at) VALUES ('2027-01-29', '{3}', 30, now())`},
	{"student_documents", `INSERT INTO student_documents (document_id, student_id, shelf, info_sealed, file_sha256, content_type, size_bytes, by_family, uploaded_at)
		SELECT uuidv7(), student_id, 'DIAGNOSES', decode(repeat('01', 40), 'hex'), repeat('0', 64), 'application/pdf', 1, true, now() FROM students LIMIT 1`},
	{"letter_settings", `UPDATE letter_settings SET trial_months = 12, row_version = row_version + 1`},
	{"letter_templates", `INSERT INTO letter_templates (name) VALUES ('Brief der Besucher')`},
	{"letter_template_texts", `UPDATE letter_template_texts SET title = 'Titel der Besucher'`},
	{"letter_signers", `INSERT INTO letter_signers (site_id, user_id) SELECT site_id, user_id FROM sites, demo_personas WHERE persona = 'UP-09'`},
	{"letter_signatures", `INSERT INTO letter_signatures (user_id, function, set_at) SELECT user_id, 'Besuch', now() FROM demo_personas LIMIT 1`},
	{"commune_settings", `UPDATE commune_settings SET prepare_month = 5, prepare_day = 5, since = '2026-01-01'`},
	{"communes", `INSERT INTO communes (name) VALUES ('Gemeinde der Besucher')`},
	{"student_communes", `INSERT INTO student_communes (student_id, commune_id) SELECT student_id, commune_id FROM students, communes WHERE communes.name = 'Gemeinde der Besucher' LIMIT 1`},
	{"commune_preparations", `INSERT INTO commune_preparations (academic_year_id, prepared_on) SELECT academic_year_id, '2026-10-05' FROM academic_years LIMIT 1`},
	{"commune_sendings", `INSERT INTO commune_sendings (commune_name, finished_at) VALUES ('Gemeinde der Besucher', now())`},
	{"commune_confirmations", `INSERT INTO commune_confirmations (student_id, kind, academic_year_id, sending_id, says, decided_at) SELECT student_id, 'SCHOOL', academic_year_id, sending_id, '', now()
		FROM students, academic_years, commune_sendings WHERE commune_name = 'Gemeinde der Besucher' LIMIT 1`},
	{"trial_children", `INSERT INTO trial_children (first_name, last_name, first_day, last_day, entered_at) VALUES ('Lina', 'Besuch', '2026-12-01', '2026-12-02', now())`},
	{"child_lists", `INSERT INTO child_lists (title) VALUES ('Liste der Besucher')`},
	{"child_list_columns", `INSERT INTO child_list_columns (list_id, place, heading) SELECT list_id, 0, 'Da' FROM child_lists WHERE title = 'Liste der Besucher'`},
	{"document_kinds", `INSERT INTO document_kinds (name, required) VALUES ('Dokument der Besucher', true)`},
	{"document_kind_scopes", `INSERT INTO document_kind_scopes (kind_id, site_id) SELECT kind_id, site_id FROM document_kinds, sites`},
	{"student_document_marks", `INSERT INTO student_document_marks (mark_id, student_id, kind_id, mark, dated_on, set_at) SELECT uuidv7(), student_id, kind_id, 'PAPER', '2026-10-05', now() FROM students, document_kinds LIMIT 1`},
	{"staff_documents", `INSERT INTO staff_documents (document_id, user_id, shelf, kind_id, dated_on, info_sealed, file_sha256, content_type, size_bytes, by_family, uploaded_at)
		SELECT uuidv7(), user_id, 'SCHOOL', kind_id, '2026-10-05', decode(repeat('01', 40), 'hex'), repeat('0', 64), 'application/pdf', 1, true, now() FROM demo_personas, document_kinds LIMIT 1`},
	{"staff_document_marks", `INSERT INTO staff_document_marks (mark_id, user_id, kind_id, mark, dated_on, set_at) SELECT uuidv7(), user_id, kind_id, 'PAPER', '2026-10-05', now() FROM demo_personas, document_kinds LIMIT 1`},
	{"week_plan_levels", `INSERT INTO week_plan_levels (level_id, enabled, areas) SELECT level_id, true, '{Turnen}' FROM school_levels
		ON CONFLICT (level_id) DO UPDATE SET enabled = true, areas = excluded.areas`},
	{"week_plans", `INSERT INTO week_plans (student_id, first_day, last_day, created_at) SELECT student_id, '2020-01-06', '2020-01-10', now() FROM students LIMIT 1`},
	{"week_plan_areas", `INSERT INTO week_plan_areas (plan_id, name, place) SELECT plan_id, 'Turnen', 1 FROM week_plans WHERE first_day = '2020-01-06'`},
	{"week_plan_tasks", `INSERT INTO week_plan_tasks (plan_id, area_id, place, text) SELECT plan_id, area_id, 1, 'Seilspringen' FROM week_plan_areas WHERE name = 'Turnen'`},
	{"week_plan_steps", `INSERT INTO week_plan_steps (task_id, place, text) SELECT task_id, 1, 'Seil holen' FROM week_plan_tasks WHERE text = 'Seilspringen'`},
	{"week_plan_reflections", `INSERT INTO week_plan_reflections (plan_id, student_id, value_sealed) SELECT plan_id, student_id, sha256('x') FROM week_plans WHERE first_day = '2020-01-06'`},
	{"week_plan_pictures", `INSERT INTO week_plan_pictures (name, school, file_sha256, width, height, uploaded_at) VALUES ('Ball', true, repeat('0', 64), 1, 1, now())`},
	{"week_plan_cells", `WITH t AS (UPDATE week_plan_tasks SET table_columns = '{x}', table_rows = 1 WHERE text = 'Seilspringen' RETURNING task_id) INSERT INTO week_plan_cells SELECT task_id, 1, 1, 'x' FROM t`},
	{"week_plan_settings", `UPDATE week_plan_settings SET keep_years = 5, row_version = row_version + 1`},
	{"chore_rules", `INSERT INTO chore_rules (level_id, by_level) SELECT level_id, true FROM school_levels`},
	{"chores", `INSERT INTO chores (level_id, name, created_at) SELECT level_id, 'Turnhalle', now() FROM school_levels LIMIT 1`},
	{"chore_assignments", `INSERT INTO chore_assignments (chore_id, student_id, day, created_at) SELECT chore_id, student_id, '2020-01-06', now() FROM chores, students LIMIT 1`},
	{"week_plan_choices", `INSERT INTO week_plan_choices (user_id, updated_at) SELECT user_id, now() FROM demo_personas LIMIT 1`},
	{"login_services", `INSERT INTO login_services (name, all_levels) VALUES ('Dienst der Besucher', false)`},
	{"login_service_levels", `INSERT INTO login_service_levels (service_id, level_id) SELECT service_id, level_id FROM login_services, school_levels LIMIT 1`},
	{"login_fields", `INSERT INTO login_fields (service_id, name, secret, place) SELECT service_id, 'Passwort', true, 1 FROM login_services`},
	{"student_logins", `INSERT INTO student_logins (student_id, service_id, updated_at) SELECT student_id, service_id, now() FROM login_services, students LIMIT 1`},
	{"student_login_values", `INSERT INTO student_login_values (student_id, service_id, field_id, value_sealed) SELECT l.student_id, l.service_id, f.field_id, sha256('x') FROM student_logins l JOIN login_fields f USING (service_id)`},
	{"login_log", `INSERT INTO login_log (at, actor_role, action, reason, student_id, services) SELECT now(), 'TEACHER', 'VIEWED', 'COACH', student_id, '{x}' FROM students LIMIT 1`},
	{"login_settings", `INSERT INTO login_settings (log_reads) VALUES (true) ON CONFLICT (only_row) DO UPDATE SET log_reads = true`},
	{"login_list_scopes", `INSERT INTO login_list_scopes (user_id, updated_at) SELECT user_id, now() FROM demo_personas LIMIT 1`},
	{"schedule_level_halfdays", `INSERT INTO schedule_level_halfdays (level_id, mandatory_mask) SELECT level_id, B'1000000000' FROM school_levels LIMIT 1`},
	{"quiet_hours", `UPDATE quiet_hours SET starts_at = '20:00', weekend = false`},
	{"auto_replies", `UPDATE auto_replies SET body = body || ' x'`},
	{"photo_audiences", `UPDATE photo_audiences SET name = name || ' neu', offered = false`},
	{"conference_plans", `INSERT INTO conference_plans (name) VALUES ('Runde der Besucher')`},
	{"conference_plan_groups", `INSERT INTO conference_plan_groups (plan_id, minutes, starts, for_all, deadline_days, remind, remind_days, assign) SELECT plan_id, 7, '{08:00}', true, 1, true, 1, true FROM conference_plans WHERE name = 'Runde der Besucher'`},
	{"comm_settings", `UPDATE comm_settings SET attachment_types = '{image/png}', attachment_max_mb = 1, separate_conferences = false, phone_list = false, phone_list_per = 'CLASS', phone_list_entries = 5, care_notes = true, row_version = row_version + 1`},
}

// keptSettings are what the reset leaves as it is, with the reason: what sets each one, and the count that is 1 while it is there.
var keptSettings = []struct{ name, reason, set, there string }{
	{"school_settings.api_access", "testers may use the API on the demo", `UPDATE school_settings SET api_access = 'all'`,
		`SELECT count(*) FROM school_settings WHERE api_access = 'all'`},
	{"api_keys", "testers may use the API on the demo", `INSERT INTO api_keys (user_id, name, key_hash, mode, roles, created_at, expires_at)
		SELECT user_id, 'Testschlüssel', sha256('test'), 'READ', 1, '2026-10-05', '2027-10-05' FROM demo_personas LIMIT 1`,
		`SELECT count(*) FROM api_keys WHERE name = 'Testschlüssel' AND revoked_at IS NULL`},
}

// noSettings are the tables that look like settings and are none.
var noSettings = []string{
	"backup_runs", "demo_personas", "demo_seed", "demo_seed_stamp", "field_keys_in_use", "outbox_cursor", "push_keys", "schema_migrations", "unused_files", // the installation's own bookkeeping
	"module_code_numbers", "module_rules", // they belong to the modules of the catalog
	"epoch_preparers_version", // the version of a list the reset writes anew: it only grows
}

// REQ-TECH-QA-012: the reset puts back every setting of the school that a visitor changed, but for keptSettings. A new table of settings (without
// personal data, or named like one) needs a line above, so the reset cannot forget it.
//
// visit changes them all, and lets a child plan on every grid and answer a question of the visitor's reflection. What it returns checks,
// after the next reset, that nothing of it is left (run by TestReset_theDemoHoldsASchoolYear, between its two resets).
func visit(t *testing.T, pool *pgxpool.Pool) (gone func()) {
	t.Helper()
	ctx := context.Background()
	named := append([]string{}, noSettings...)
	before := map[string]string{}
	for _, v := range visitorSettings {
		named = append(named, v[0])
		before[v[0]] = content(t, pool, v[0])
	}
	rows, err := pool.Query(ctx, `
		SELECT c.relname::text FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace AND NOT c.relname = ANY($1::text[])
		  AND (obj_description(c.oid, 'pg_class') LIKE 'retention: NONE%' OR c.relname ~ '_(settings|types|rules|labels|bands|scopes|catalogs)$') ORDER BY 1`, named)
	if err != nil {
		t.Fatal(err)
	}
	missing, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) > 0 {
		t.Errorf("settings the test does not know (visitorSettings, and the clean-up of Reset): %v", missing)
	}
	student, epoch := planOnEveryGrid(t, pool)
	for _, v := range visitorSettings {
		was := content(t, pool, v[0])
		if _, err := pool.Exec(ctx, v[1]); err != nil {
			t.Fatalf("%s: %v", v[0], err)
		}
		if content(t, pool, v[0]) == was {
			t.Errorf("%s: the visitor changed nothing", v[0])
		}
		if v[0] == "school_settings" {
			// Every column, so the reset cannot forget a new one: what the visitor does not change, the comparison after it cannot see.
			if same := unchanged(t, was, content(t, pool, v[0])); len(same) > 0 {
				t.Errorf("school_settings: columns the visitor does not change (visitorSettings, and the clean-up of Reset): %v", same)
			}
		}
	}
	for _, k := range keptSettings {
		if _, err := pool.Exec(ctx, k.set); err != nil {
			t.Fatalf("%s: %v", k.name, err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO plan_reflections (student_id, epoch_id, payload, updated_at, catalog_id)
		SELECT $1::uuid, $2::uuid, '\x00', now(), catalog_id FROM reflection_catalogs`, student, epoch); err != nil {
		t.Fatal(err)
	}
	return func() {
		for _, k := range keptSettings {
			if n := scalar[int](t, pool, k.there); n != 1 {
				t.Errorf("%s did not survive the reset, but %s", k.name, k.reason)
			}
		}
		for _, v := range visitorSettings {
			if got := content(t, pool, v[0]); got != before[v[0]] {
				t.Errorf("%s after the reset:\n%s\nwant\n%s", v[0], got, before[v[0]])
			}
		}
		if n := scalar[int](t, pool, `SELECT (SELECT count(*) FROM self_modules WHERE title = 'Eigenes Projekt') + (SELECT count(*) FROM plan_reflections)`); n != 0 {
			t.Errorf("%d self modules and answers of a visitor survived the reset", n)
		}
	}
}

// unchanged are the columns with the same value in two rows of content, but for the key and the time of the save.
func unchanged(t *testing.T, before, after string) (same []string) {
	t.Helper()
	var a, b map[string]json.RawMessage
	if err := errors.Join(json.Unmarshal([]byte(before), &a), json.Unmarshal([]byte(after), &b)); err != nil {
		t.Fatal(err)
	}
	for _, column := range slices.Sorted(maps.Keys(a)) {
		if column != "id" && column != "updated_at" && string(a[column]) == string(b[column]) {
			same = append(same, column)
		}
	}
	return same
}

// content is what a table says: its rows without the IDs, the counters of the saves (settings, theme), the fingerprints made of IDs and the API access (keptSettings).
func content(t *testing.T, pool *pgxpool.Pool, table string) string {
	t.Helper()
	return scalar[string](t, pool, `SELECT coalesce(string_agg(x.r, E'\n' ORDER BY x.r), '') FROM (
		SELECT regexp_replace((to_jsonb(t) - 'version' - 'row_version' - 'theme_version' - 'api_access' - 'seen')::text, '"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f-]{22}"', '"ID"', 'g') AS r FROM `+pgx.Identifier{table}.Sanitize()+` t) x`)
}
