//go:build e2e

package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The walk of the commands of somebody a pickup restriction names (UJ-10.E90, REQ-CUST-SAFE-012). A read runs in a school without the child, a command and
// a job run on the real tables and must leave her out themselves. So the same commands run in two schools in which the restriction is the same and only the
// child is somewhere else: another class, level and site, other modules, another ride, absent today or there. What he is answered, also as an error, what
// he reads afterwards and what reaches him by notice and mail is the same in both; and nothing that is about her is changed or lost by him.
//
// A new command is walked without a word here: the commands come from the descriptors, and their requests are filled with the records there are. One that is
// never carried out has to stand in neverCarriedOut with the reason.

// The two schools of this walk, beside the kinds of walkSchools.
const (
	keptSchool ban = iota + 100 // what the others are made of
	keptHere                    // the child is where the walk put her
	keptMoved                   // the child is somewhere else
	keptAway                    // the same without another class: a guardian knows the class of her child
)

// keptPlace is a place of the school with somebody who is there: the requests are sent for each, because a leak shows where the child is.
type keptPlace struct{ site, class, level, student string }

// keptSchools are the two schools as templates, and what they have in common.
type keptSchools struct {
	*walkSchools
	places [2]keptPlace
	// known are the IDs both schools have from the beginning; every other one was made by a command and differs.
	known map[string]bool
	// hers are the IDs of the child and of every record about her.
	hers []string
	// keys are the tables by the name of their key, with the column of the version of a row.
	keys map[string]keyed
}

type keyed struct{ table, version string }

func newKeptSchools(t *testing.T) *keptSchools {
	t.Helper()
	s := &keptSchools{walkSchools: &walkSchools{templates: map[ban]string{}, built: map[ban]*walkWorld{}}, known: map[string]bool{}, keys: map[string]keyed{}}
	admin, err := testfx.AdminConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []ban{noBan, keptSchool, keptHere, keptMoved, keptAway} {
		s.templates[kind] = testfx.SessionTemplatePrefix + strings.ReplaceAll(uuid.New().String(), "-", "")[:24]
	}
	t.Cleanup(func() {
		for _, name := range s.templates {
			_ = testfx.DropSessionTemplate(context.Background(), admin, name)
		}
	})
	s.keep(noBan, buildWalkWorld(t, s.server(t, zurich(2026, 10, 6, 9), "", s.templates[noBan])))

	w := s.built[noBan].on(s.server(t, zurich(2026, 10, 7, 4), s.templates[noBan], s.templates[keptSchool]))
	s.furnish(w)
	var restriction corev1.SavePickupRestrictionResponse
	unary(t, w.again(seed.Karin), pickupService+"SavePickupRestriction", &corev1.SavePickupRestrictionRequest{IdempotencyKey: uuid.New().String(), StudentId: w.mael,
		GuardianId: w.retoGuardian, Reference: markRestriction}, &restriction)
	w.ids["restriction_id"] = []string{restriction.RestrictionId}
	w.setClock(zurich(2026, 11, 16, 7))
	w.quiesce()
	s.read(w)
	s.keep(keptSchool, w)
	for _, kind := range []ban{keptHere, keptMoved, keptAway} {
		w := s.built[keptSchool].on(s.server(t, zurich(2026, 11, 16, 7), s.templates[keptSchool], s.templates[kind]))
		if kind != keptHere {
			s.move(w, kind == keptMoved)
		}
		s.keep(kind, w)
	}
	return s
}

// furnish gives the school two sites with different levels, and writes down every change of a row from now on.
func (s *keptSchools) furnish(w *walkWorld) {
	w.exec(`INSERT INTO sites (name) VALUES ('Nord'), ('Süd')`)
	w.exec(`UPDATE classes SET site_id = (SELECT site_id FROM sites WHERE name = CASE WHEN classes.name LIKE 'OS%' THEN 'Süd' ELSE 'Nord' END)`)
	for i, class := range []string{"3./4. Klasse", "OS 7/8"} {
		s.places[i] = keptPlace{class: w.text(`SELECT class_id::text FROM classes WHERE name = $1`, class), site: w.text(`SELECT site_id::text FROM classes WHERE name = $1`, class)}
	}
	s.places[0].student = w.neutral["student_id"]
	s.places[1].student = w.text(`SELECT student_id::text FROM students WHERE first_name = 'Noah' AND last_name = 'Stucki'`)
	for i := range s.places {
		s.places[i].level = w.text(`SELECT student_level_id($1::uuid, '2026-11-16', '2026-11-16')::text`, s.places[i].student)
	}
	if s.places[0].level == s.places[1].level || s.places[0].site == s.places[1].site {
		w.t.Fatalf("the places are one: %v", s.places)
	}
	w.exec(`UPDATE chores SET site_id = $1::uuid WHERE level_id = $2::uuid`, s.places[0].site, s.places[0].level) // the chores of her level, which now has a site
	// The module she goes to where she is elsewhere, on another day.
	w.exec(`WITH o AS (INSERT INTO module_offerings (module_id, epoch_id, weekday, first_window, last_window, status, released_at, created_at, updated_at, group_label)
			SELECT m.module_id, now.epoch_id, 3, 2, 2, 'RELEASED', now.released_at, now.created_at, now.updated_at, 'Woanders' FROM module_offerings now, modules m
			WHERE now.offering_id = $1::uuid AND m.module_id <> now.module_id AND m.kind = 'GUIDED' AND m.archived_at IS NULL ORDER BY m.title LIMIT 1 RETURNING offering_id)
		INSERT INTO module_offering_teachers (offering_id, user_id, lead) SELECT offering_id, $2::uuid, true FROM o`, w.ids["offering_id"][0], w.userID(seed.Lukas))
	// One of somebody else at the time of her personal offering, in which its teacher can stand in.
	w.exec(`WITH o AS (INSERT INTO module_offerings (module_id, epoch_id, weekday, first_window, last_window, status, released_at, created_at, updated_at, group_label)
			SELECT module_id, epoch_id, 1, 4, 4, 'RELEASED', released_at, created_at, updated_at, 'Gleichzeitig' FROM module_offerings WHERE offering_id = $1::uuid RETURNING offering_id)
		INSERT INTO module_offering_teachers (offering_id, user_id, lead) SELECT offering_id, $2::uuid, true FROM o`, w.ids["offering_id"][0], w.neutral["successor_user_id"])
	// Both children go to the module she goes to here, and there is a grid of another site.
	for _, p := range s.places {
		w.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at) SELECT $1::uuid, epoch_id, target_min_ws, target_max_ws, created_at, updated_at FROM epoch_plans
			WHERE plan_id = (SELECT plan_id FROM enrolments WHERE enrolment_id = $2::uuid) ON CONFLICT DO NOTHING`, p.student, w.ids["enrolment_id"][0])
		w.exec(`INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) SELECT p.plan_id, en.offering_id, en.status, en.created_at, en.updated_at FROM enrolments en
			JOIN epoch_plans hers ON hers.plan_id = en.plan_id JOIN epoch_plans p ON p.epoch_id = hers.epoch_id AND p.student_id = $1::uuid WHERE en.enrolment_id = $2::uuid`, p.student, w.ids["enrolment_id"][0])
	}
	w.exec(`WITH s AS (INSERT INTO sites (name) VALUES ('Rundgang') RETURNING site_id) INSERT INTO time_grids (name, site_id) SELECT 'Rundgang', site_id FROM s`)
	// Whatever the walk keeps about her, there is about the children of both places too, so that the commands about one record have one that is not hers. What
	// is sealed belongs to one child and is left out, and so is what a rule of the database keeps to one.
	for _, p := range s.places {
		w.exec(`DO $do$ DECLARE t text; k text; BEGIN
			FOR t, k IN SELECT c.relname, a.attname FROM pg_class c JOIN pg_constraint p ON p.conrelid = c.oid AND p.contype = 'p' AND cardinality(p.conkey) = 1
					JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = p.conkey[1] AND a.atttypid = 'uuid'::regtype AND a.attname <> 'student_id'
				WHERE c.relnamespace = 'public'::regnamespace AND c.relname <> 'student_enrollments'
				AND EXISTS (SELECT 1 FROM pg_attribute x WHERE x.attrelid = c.oid AND x.attname = 'student_id' AND NOT x.attisdropped)
				AND NOT EXISTS (SELECT 1 FROM pg_attribute x WHERE x.attrelid = c.oid AND x.attname LIKE '%sealed' AND NOT x.attisdropped) ORDER BY 1 LOOP
			BEGIN
				EXECUTE format('INSERT INTO public.%1$I SELECT (jsonb_populate_record(x, jsonb_build_object(%2$L, gen_random_uuid(), ''student_id'', ''` + p.student + `''::text))).* FROM public.%1$I x
					WHERE x.student_id = ''` + w.mael + `''::uuid AND NOT EXISTS (SELECT 1 FROM public.%1$I y WHERE y.student_id = ''` + p.student + `''::uuid)', t, k);
			EXCEPTION WHEN integrity_constraint_violation OR raise_exception OR generated_always THEN NULL;
			END; END LOOP; END $do$`)
	}
	// What she alone has in the windows of a grid, and what somebody named may not remove: a self module in a grid of its own, her coaching appointment
	// in a window, a class and an Art without anybody. And a draft and a request that somebody decides.
	w.exec(`WITH s AS (INSERT INTO sites (name) VALUES ('Nur hier'), ('Nur dort'), ('Gitter') RETURNING site_id, name),
			g AS (INSERT INTO time_grids (name, site_id) SELECT name, site_id FROM s WHERE name <> 'Gitter' RETURNING time_grid_id)
		INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) SELECT time_grid_id, 1, 1, '08:00', '09:00', 'MODULE' FROM g`)
	w.exec(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, weekday, window_position, grid_id, submitted_at, created_at, updated_at)
		SELECT $1::uuid, epoch_id, 'Vogel', 1, 1, 1, (SELECT time_grid_id FROM time_grids WHERE name = 'Nur hier'), created_at, created_at, updated_at FROM epoch_plans
		WHERE plan_id = (SELECT plan_id FROM enrolments WHERE enrolment_id = $2::uuid)`, w.mael, w.ids["enrolment_id"][0])
	// A proposal of each child of the places waits for its coach: the ones staff record after the enrolment window are approved at once.
	for _, p := range s.places {
		w.exec(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, submitted_at, created_at, updated_at)
			SELECT $1::uuid, epoch_id, 'Nest', 1, created_at, created_at, updated_at FROM epoch_plans WHERE plan_id = (SELECT plan_id FROM enrolments WHERE enrolment_id = $2::uuid)`, p.student, w.ids["enrolment_id"][0])
	}
	w.exec(`UPDATE coaching_appointments SET starts_at = NULL, ends_at = NULL, window_id = (SELECT time_window_id FROM time_windows WHERE grid_id = coaching_appointments.grid_id AND weekday = 2 AND position = 1)
		WHERE appointment_id = $1::uuid`, w.ids["appointment_id"][0])
	for i, name := range []string{"Nur hier", "Nur dort"} { // a chore she alone has, and the one she has where she is elsewhere
		w.exec(`INSERT INTO chores (level_id, site_id, name, created_at) VALUES ($1::uuid, $2::uuid, $3, '2026-11-13')`, s.places[i].level, s.places[i].site, name)
	}
	w.exec(`INSERT INTO chore_assignments (chore_id, student_id, day, skipped, created_at) SELECT chore_id, $1::uuid, '2026-12-03', false, created_at FROM chores WHERE name = 'Nur hier'`, w.mael)
	w.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Leer' FROM classes WHERE class_id = $1::uuid`, w.neutral["class_id"])
	w.exec(`INSERT INTO offering_types (grid_id, label, kind, position) SELECT time_grid_id, 'Unbenutzt', 'TASKS', 99 FROM time_grids WHERE is_default`)
	unary(w.t, w.again(seed.Lukas), postService+"SaveAnnouncement", func() *commv1.SaveAnnouncementRequest {
		draft := letterToTheClass(w)
		draft.Publish = false
		return draft
	}(), &commv1.SaveAnnouncementResponse{})
	unary(w.t, w.again(seed.Lukas), catalogService+"CancelOffering", &epochsv1.CancelOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: w.ids["offering_id"][0], OverrideReason: "x"}, &epochsv1.CancelOfferingResponse{})
	unary(w.t, w.again(seed.Karin), "/schulkern.account.v1.AccountService/GetPush", &accountv1.GetPushRequest{}, &accountv1.GetPushResponse{}) // the key of the installation
	w.exec(`CREATE SCHEMA walk`)
	w.exec(`CREATE TABLE walk.log (seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, tbl text, op text, before jsonb, after jsonb)`)
	w.exec(`CREATE TABLE walk.made (seq bigint GENERATED ALWAYS AS IDENTITY, id text PRIMARY KEY)`) // the order in which the records came, which no ID tells
	w.exec(`CREATE FUNCTION walk.note() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$ BEGIN
		INSERT INTO walk.log (tbl, op, before, after) VALUES (TG_TABLE_NAME, TG_OP, CASE WHEN TG_OP <> 'INSERT' THEN to_jsonb(OLD) END, CASE WHEN TG_OP <> 'DELETE' THEN to_jsonb(NEW) END);
		IF TG_OP = 'INSERT' AND TG_ARGV[0] <> '' THEN INSERT INTO walk.made (id) VALUES (to_jsonb(NEW)->>TG_ARGV[0]) ON CONFLICT DO NOTHING; END IF;
		RETURN NULL; END $$`)
	w.exec(`DO $$ DECLARE t text; k text; BEGIN FOR t, k IN SELECT c.relname, coalesce((SELECT a.attname FROM pg_constraint p JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = p.conkey[1]
			WHERE p.conrelid = c.oid AND p.contype = 'p' AND cardinality(p.conkey) = 1 AND a.atttypid = 'uuid'::regtype), '')
		FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' LOOP
		EXECUTE format('CREATE TRIGGER zz_walk AFTER INSERT OR UPDATE OR DELETE ON public.%I FOR EACH ROW EXECUTE FUNCTION walk.note(%L)', t, k); END LOOP; END $$`)
}

// move puts the child somewhere else, with everything that says where she is; no record of hers appears or goes.
func (s *keptSchools) move(w *walkWorld, class bool) {
	w.exec(`TRUNCATE walk.log`)
	if class {
		w.exec(`UPDATE student_enrollments SET class_id = $2::uuid, grade = (SELECT grade FROM student_enrollments WHERE student_id = $3::uuid) WHERE student_id = $1::uuid`, w.mael, s.places[1].class, s.places[1].student)
	}
	w.exec(`UPDATE enrolments SET offering_id = (SELECT offering_id FROM module_offerings WHERE group_label = 'Woanders' ORDER BY offering_id LIMIT 1) WHERE enrolment_id = $1::uuid`, w.ids["enrolment_id"][0])
	w.exec(`UPDATE absences SET first_day = first_day + 7, last_day = last_day + 7, sent_first_day = sent_first_day + 7, sent_last_day = sent_last_day + 7 WHERE student_id = $1::uuid`, w.mael)
	w.exec(`UPDATE bus_subscriptions SET weekday = 3 WHERE student_id = $1::uuid`, w.mael)
	w.exec(`UPDATE self_modules SET grid_id = (SELECT time_grid_id FROM time_grids WHERE name = 'Nur dort') WHERE student_id = $1::uuid AND title = 'Vogel'`, w.mael)
	w.exec(`UPDATE coaching_appointments SET weekday = 4, first_day = first_day + 2, window_id = (SELECT time_window_id FROM time_windows WHERE grid_id = coaching_appointments.grid_id AND weekday = 4 AND position = 1)
		WHERE appointment_id = $1::uuid`, w.ids["appointment_id"][0])
	w.exec(`UPDATE module_offerings SET weekday = 5 WHERE personal_for_student_id = $1::uuid`, w.mael)
	w.exec(`UPDATE chore_assignments SET chore_id = (SELECT chore_id FROM chores WHERE name = 'Nur dort') WHERE chore_id = (SELECT chore_id FROM chores WHERE name = 'Nur hier')`)
	if n := w.count(`SELECT count(DISTINCT tbl) FROM walk.log WHERE op = 'UPDATE' AND before <> after AND tbl IN ('enrolments', 'absences', 'bus_subscriptions', 'self_modules', 'coaching_appointments', 'module_offerings', 'chore_assignments')`); n < 7 {
		w.t.Fatalf("only %d kinds of things of hers moved", n)
	}
	w.exec(`TRUNCATE walk.log`)
}

// read takes down what both schools have in common, before the child moves.
func (s *keptSchools) read(w *walkWorld) {
	w.exec(`TRUNCATE walk.log`)
	type row struct{ table, key, text string }
	var rows []row
	if err := w.onClone(func(ctx context.Context, conn *pgx.Conn) error {
		tables, err := conn.Query(ctx, `SELECT c.relname, coalesce((SELECT a.attname FROM pg_constraint p JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = p.conkey[1]
				WHERE p.conrelid = c.oid AND p.contype = 'p' AND cardinality(p.conkey) = 1 AND a.atttypid = 'uuid'::regtype), ''),
				coalesce((SELECT a.attname FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname IN ('row_version', 'version') AND NOT a.attisdropped ORDER BY 1 LIMIT 1), '')
			FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' ORDER BY 1`)
		if err != nil {
			return err
		}
		type table struct{ name, key, version string }
		all, err := pgx.CollectRows(tables, func(r pgx.CollectableRow) (x table, err error) { err = r.Scan(&x.name, &x.key, &x.version); return })
		if err != nil {
			return err
		}
		for _, x := range all {
			key := `''`
			if x.key != "" {
				key = pgx.Identifier{x.key}.Sanitize() + `::text`
				if _, taken := s.keys[x.key]; !taken || strings.HasPrefix(x.name, strings.TrimSuffix(x.key, "_id")) {
					s.keys[x.key] = keyed{x.name, x.version}
				}
			}
			list, err := conn.Query(ctx, `SELECT `+key+`, t::text FROM public.`+pgx.Identifier{x.name}.Sanitize()+` t`)
			if err != nil {
				return err
			}
			found, err := pgx.CollectRows(list, func(r pgx.CollectableRow) (out row, err error) {
				out.table = x.name
				err = r.Scan(&out.key, &out.text)
				return
			})
			if err != nil {
				return err
			}
			rows = append(rows, found...)
		}
		return nil
	}); err != nil {
		w.t.Fatal(err)
	}
	about := map[string][]string{} // by an ID, the keys of the rows that hold it
	for _, r := range rows {
		eachID(r.text, func(id string) string {
			s.known[id] = true
			if r.key != "" && id != r.key {
				about[id] = append(about[id], r.key)
			}
			return id
		})
	}
	hers := map[string]bool{w.mael: true}
	for todo := []string{w.mael}; len(todo) > 0; {
		id := todo[0]
		todo = todo[1:]
		for _, key := range about[id] {
			if !hers[key] {
				hers[key] = true
				todo = append(todo, key)
			}
		}
	}
	for _, of := range []string{"announcement_id", "round_id", "evacuation_id"} { // these are about others too
		for _, id := range w.ids[of] {
			delete(hers, id)
		}
	}
	s.hers = slices.Sorted(maps.Keys(hers))
	w.t.Logf("%d rows, %d IDs, %d of hers", len(rows), len(s.known), len(s.hers))
}

// keptWorld is one of the two schools while he works in it.
type keptWorld struct {
	*walkWorld
	schools *keptSchools
	who     *testfx.RPC
	names   map[string]string // the IDs that were made here, by the order in which they appear
	since   int64             // the last line of the log that was looked at
}

// anyWord is what the walk makes up itself, so that no name is there twice.
var anyWord = regexp.MustCompile(`\b(Rundgang |neu\.)[0-9a-f]{8}\b`)

// fingerprint is the fingerprint of a confirmation about a child; that of a child who was added here is made from her ID.
var fingerprint = regexp.MustCompile(`("studentId":"([0-9a-f-]{36})"[^{}]*"fingerprint":")[^"]*"`)

// contentSum is the checksum of a report, whose content holds the IDs of what was made here; the report itself stands beside it.
var contentSum = regexp.MustCompile(`"contentSha256":"[^"]*"`)

var pageToken = regexp.MustCompile(`"([A-Za-z0-9_-]{40,})"`)

// said is a text with the IDs that were made here numbered: the one place where the schools may differ, because each of them makes its own.
func (w *keptWorld) said(text string) string {
	// A regular expression takes longer over an answer than the call, so it reads only the answers that hold its words.
	if strings.Contains(text, `"fingerprint"`) {
		text = fingerprint.ReplaceAllStringFunc(text, func(entry string) string {
			if m := fingerprint.FindStringSubmatch(entry); !w.schools.known[m[2]] {
				return m[1] + `"`
			}
			return entry
		})
	}
	text = pageToken.ReplaceAllStringFunc(text, func(token string) string { // where the next page begins: a time and an ID
		if raw, err := base64.RawURLEncoding.DecodeString(pageToken.FindStringSubmatch(token)[1]); err == nil {
			return strconv.Quote(string(raw))
		}
		return token
	})
	if strings.Contains(text, `"contentSha256"`) {
		text = contentSum.ReplaceAllString(text, `"contentSha256":""`)
	}
	if strings.Contains(text, "Rundgang ") || strings.Contains(text, "neu.") {
		text = anyWord.ReplaceAllString(text, "$1")
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, w.ready.URL, ""), w.ready.Database, "")
	return eachID(text, func(id string) string {
		if w.schools.known[id] {
			return id
		}
		if w.names[id] == "" {
			w.names[id] = fmt.Sprintf("#%d", len(w.names))
		}
		return w.names[id]
	})
}

// at makes the requests of the walk about one of the places: what was about the children, the class and the level of the walk is about those there.
func (w *keptWorld) at(place int) *walkWorld {
	out, p := *w.walkWorld, w.schools.places[place]
	out.neutral = maps.Clone(w.neutral)
	for _, names := range []struct{ field, id string }{{"student", p.student}, {"class", p.class}, {"level", p.level}, {"site", p.site}} {
		out.neutral[names.field+"_id"], out.neutral[names.field+"_ids"] = names.id, names.id
	}
	out.neutral["missing_ids"], out.neutral["unit_id"], out.neutral["person_id"] = p.student, p.student, p.student
	return &out
}

// verb is how the name of a command begins; what follows says of what it takes the ID.
var verb = regexp.MustCompile(`^[A-Z][a-z]+`)

// noun is the name of the key of what a command is about: RemoveCommune takes a commune_id.
func noun(method string) string {
	var out strings.Builder
	for i, c := range verb.ReplaceAllString(method[strings.LastIndex(method, "/")+1:], "") {
		if unicode.IsUpper(c) && i > 0 {
			out.WriteByte('_')
		}
		out.WriteRune(unicode.ToLower(c))
	}
	return out.String() + "_id"
}

// newest are the last records of a table that are not hers, by the name of their key.
func (w *keptWorld) newest(key string) []string {
	k, ok := w.schools.keys[key]
	if !ok {
		return nil
	}
	column := pgx.Identifier{key}.Sanitize()
	not := `true`
	if key == "user_id" || key == "session_id" {
		not = `x.user_id::text <> '` + w.reto + `'` // he ends his own sign-in nowhere
	}
	list := w.text(`SELECT coalesce(string_agg(id, ',' ORDER BY n), '') FROM (SELECT `+column+`::text AS id, row_number() OVER (ORDER BY m.seq DESC NULLS LAST, `+column+` DESC) AS n
		FROM public.`+pgx.Identifier{k.table}.Sanitize()+` x LEFT JOIN walk.made m ON m.id = `+column+`::text WHERE `+column+`::text <> ALL($1) AND `+not+` ORDER BY n LIMIT 3) x`, w.schools.hers)
	if list == "" {
		return nil
	}
	return strings.Split(list, ",")
}

// idField is whether a field holds an ID, and the name of the key it holds.
func idField(fd protoreflect.FieldDescriptor) (key string, ok bool) {
	name := string(fd.Name())
	if fd.Kind() != protoreflect.StringKind || name != "id" && name != "ids" && !strings.HasSuffix(name, "_id") && !strings.HasSuffix(name, "_ids") {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimSuffix(name, "s"), "_"), true
}

// complete puts into a request what the walk has no record of: the n-th newest one there is, and the version the row has.
func (w *keptWorld) complete(name string, req proto.Message, n int) {
	m, version := req.ProtoReflect(), ""
	var walk func(protoreflect.Message)
	walk = func(m protoreflect.Message) {
		if !m.IsValid() {
			return
		}
		if _, day := m.Interface().(*commonv1.LocalDate); day {
			return
		}
		fields := m.Descriptor().Fields()
		for i := range fields.Len() {
			fd := fields.Get(i)
			if fd.Kind() == protoreflect.MessageKind && !fd.IsMap() && m.Has(fd) {
				if fd.IsList() {
					for j := range m.Get(fd).List().Len() {
						walk(m.Get(fd).List().Get(j).Message())
					}
				} else {
					walk(m.Get(fd).Message())
				}
			}
			key, isID := idField(fd)
			if !isID {
				continue
			}
			if key == "id" {
				key = noun(name)
			}
			id := ""
			if fd.IsList() {
				if m.Get(fd).List().Len() > 0 {
					id = m.Get(fd).List().Get(0).String()
				}
			} else {
				id = m.Get(fd).String()
			}
			if id == "" && !(fd.HasPresence() && n > 0) {
				if list := w.newest(key); len(list) > 0 {
					id = list[n%len(list)]
					if fd.IsList() {
						m.Mutable(fd).List().Append(protoreflect.ValueOfString(id))
					} else {
						m.Set(fd, protoreflect.ValueOfString(id))
					}
				}
			}
			if k := w.schools.keys[key]; version == "" && id != "" && k.version != "" {
				version = w.text(`SELECT coalesce((SELECT `+k.version+`::text FROM public.`+pgx.Identifier{k.table}.Sanitize()+` WHERE `+pgx.Identifier{key}.Sanitize()+`::text = $1), '')`, id)
			}
		}
	}
	walk(m)
	if version == "" {
		version = w.text(`SELECT version::text FROM school_settings`)
	}
	number, _ := strconv.ParseInt(version, 10, 64)
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		if fd := fields.Get(i); fd.Kind() == protoreflect.Int64Kind && !fd.IsList() && strings.HasSuffix(string(fd.Name()), "version") {
			m.Set(fd, protoreflect.ValueOfInt64(number))
		}
	}
}

// plainRequest is a request with its IDs and texts, without the messages and the choices nobody has to make.
func plainRequest(req proto.Message, yes bool) proto.Message {
	out := proto.Clone(req).ProtoReflect()
	fields := out.Descriptor().Fields()
	for i := range fields.Len() {
		switch fd := fields.Get(i); {
		case yes && fd.Kind() == protoreflect.BoolKind && !fd.IsList():
			out.Set(fd, protoreflect.ValueOfBool(true))
		case !yes && (fd.HasPresence() || fd.IsList() && fd.Kind() != protoreflect.StringKind):
			out.Clear(fd)
		}
	}
	return out.Interface()
}

// asks are the requests of a command: those that name her, those written by hand, and filled ones for each of the places.
func (w *keptWorld) asks(name string, input protoreflect.MessageType) []proto.Message {
	var out []proto.Message
	all, _ := w.requests(input, w.roles())
	for _, req := range all {
		if w.namesHer(name, req) && len(out) < 3 {
			out = append(out, req)
		}
	}
	for place := range w.schools.places {
		at := w.at(place)
		if real := realRequests[name]; real != nil {
			out = append(out, real(at, w.who)...)
			w.call("POST", "/clock", `{"advance":"1s"}`) // what it made for this place is older than what it makes for the next
		}
		for _, text := range keptRequests[name[strings.LastIndex(name, "/")+1:]] {
			out = append(out, w.written(text, at, input))
		}
		full := at.full(input, 1)
		for n, req := range []proto.Message{full, plainRequest(full, false), plainRequest(full, true)} {
			w.complete(name, req, n)
			if fd := req.ProtoReflect().Descriptor().Fields().ByName("idempotency_key"); fd != nil {
				req.ProtoReflect().Set(fd, protoreflect.ValueOfString(uuid.New().String()))
			}
			out = append(out, req)
		}
	}
	return out
}

func (w *keptWorld) roles() authz.Role {
	n, _ := strconv.Atoi(w.text(`SELECT roles::text FROM users WHERE user_id = $1::uuid`, w.reto))
	return authz.Role(n)
}

// answer is what he is told: the code and the words of a refusal, or the answer with its files as text.
func (w *keptWorld) answer(name string, req proto.Message, output protoreflect.MessageType) (int, string) {
	code, msg, res := ask(w.who, name, req, output)
	var out strings.Builder
	fmt.Fprintf(&out, "%d %s", code, w.said(msg))
	for _, m := range res {
		files(m.ProtoReflect(), &out)
		out.WriteString(" " + protoText(m))
	}
	return code, noNumber.ReplaceAllString(w.said(out.String()), "")
}

// noNumber is what stands in the place of the numbers and the all-clear for the site of the child's class, on any day: a list that leaves her out must
// never look complete (REQ-CUST-SAFE-012).
var noNumber = regexp.MustCompile(`"noNumbers":true,?|"askName":"[^"]*",?|"mayFinish":true,?`)

// askLine and numbers are the same in the paper of the week: the sentence that stands there instead of the rows with the numbers.
var (
	askLine = regexp.MustCompile(`"\(Ohne Zahlen, [^"]*\) Tj" ?`)
	numbers = regexp.MustCompile(`"\([^"]*\) Tj" (?:"\(\d+\) Tj" ?){3,}`)
)

// withoutNumbers takes the numbers out of both papers when only one of them has them; two with numbers are compared with them.
func withoutNumbers(said [2]string) [2]string {
	if askLine.MatchString(said[0]) != askLine.MatchString(said[1]) {
		for i := range said {
			said[i] = numbers.ReplaceAllString(askLine.ReplaceAllString(said[i], ""), "")
		}
	}
	return said
}

var pdfWords = regexp.MustCompile(`\((?:\\.|[^\\)])*\) Tj`)

// files writes the files of an answer as text and takes them out.
func files(m protoreflect.Message, out *strings.Builder) {
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsMap():
		case fd.Kind() == protoreflect.BytesKind && !fd.IsList():
			if data := v.Bytes(); bytes.HasPrefix(data, []byte("%PDF")) { // the words alone: their places follow from them
				fmt.Fprintf(out, " «%s: %q»", fd.Name(), pdfWords.FindAllString(plain(data), -1))
				m.Clear(fd)
				break
			}
			fmt.Fprintf(out, " «%s: %s»", fd.Name(), strings.ToValidUTF8(plain(v.Bytes()), "?"))
			m.Clear(fd)
		case fd.Kind() == protoreflect.MessageKind && fd.IsList():
			for i := range v.List().Len() {
				files(v.List().Get(i).Message(), out)
			}
		case fd.Kind() == protoreflect.MessageKind:
			files(v.Message(), out)
		}
		return true
	})
}

// change is a line of the log.
type change struct {
	table, op string
	fields    []string // the columns that are new, of an update
	hers      bool
	told      string // a notice to him
}

// changes are what the last command and the jobs after it did: to what is hers, and what he is told.
func (w *keptWorld) changes() []change {
	var out []change
	if err := w.onClone(func(ctx context.Context, conn *pgx.Conn) error {
		rows, err := conn.Query(ctx, `
			SELECT seq, tbl, op, coalesce(ARRAY(SELECT n.key FROM jsonb_each_text(before) o JOIN jsonb_each_text(after) n ON n.key = o.key AND n.value IS DISTINCT FROM o.value ORDER BY 1), '{}'),
			       EXISTS (SELECT 1 FROM (SELECT coalesce(before, after)::text AS line OFFSET 0) x, unnest($2::text[]) h WHERE strpos(x.line, h) > 0)
			       AND NOT (op = 'INSERT' AND EXISTS (SELECT 1 FROM walk.log l WHERE l.seq > $1 AND l.seq < log.seq AND l.tbl = log.tbl AND l.op = 'DELETE' AND l.before = log.after))
			       AND NOT (op = 'DELETE' AND EXISTS (SELECT 1 FROM walk.log l WHERE l.seq > log.seq AND l.tbl = log.tbl AND l.op = 'INSERT' AND l.after = log.before)), -- a list that is written anew with her
			       CASE WHEN tbl = 'notifications' AND op = 'INSERT' AND after ->> 'user_id' = $3 THEN (after - 'notification_id' - 'created_at')::text ELSE '' END
			FROM walk.log WHERE seq > $1 ORDER BY seq`, w.since, w.schools.hers, w.reto)
		if err != nil {
			return err
		}
		var c change
		_, err = pgx.ForEachRow(rows, []any{&w.since, &c.table, &c.op, &c.fields, &c.hers, &c.told}, func() error {
			out = append(out, c)
			c.fields = nil
			return nil
		})
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return out
}

// payload are the bytes of a column as the log writes them.
var payload = regexp.MustCompile(`"\\\\x([0-9a-f]*)"`)

// protoText is a message as text, always the same for the same message.
func protoText(m proto.Message) string {
	var out bytes.Buffer
	if err := json.Compact(&out, []byte(protojson.MarshalOptions{}.Format(m))); err != nil {
		panic(err)
	}
	return out.String()
}

// notice is a notice to him as text.
func (w *keptWorld) notice(row string) string {
	return w.said(payload.ReplaceAllStringFunc(row, func(x string) string {
		data, _ := hex.DecodeString(payload.FindStringSubmatch(x)[1])
		return strconv.Quote(strings.ToValidUTF8(string(data), "?"))
	}))
}

// noIDAsMessage looks through every notice of the walk, to anybody: the message is what a person wrote and is shown as it is
// (notify.Registry.Message), so an ID never stands in it.
func (w *keptWorld) noIDAsMessage(k *keptWalk) {
	if err := w.onClone(func(ctx context.Context, conn *pgx.Conn) error {
		rows, err := conn.Query(ctx, `SELECT kind, payload FROM notifications ORDER BY kind`)
		if err != nil {
			return err
		}
		var kind string
		var data []byte
		_, err = pgx.ForEachRow(rows, []any{&kind, &data}, func() error {
			p, err := notify.ParseParams(data)
			if _, bad := uuid.Parse(p.Message); err == nil && p.Message != "" && bad == nil {
				k.find("the notice %s has an ID as its message", kind)
			}
			return err
		})
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
}

// mails are the subjects and texts of the mails to him since the walk began.
func (w *keptWorld) mails() []string {
	local, domain, _ := strings.Cut(reto.Email, "@")
	base := os.Getenv(testfx.EnvMailpitURL) + "/api/v1/"
	var found struct {
		Messages []struct{ ID, Subject string }
	}
	getJSON(w.t, base+"search?limit=500&query="+url.QueryEscape(`to:"`+local+"+"+w.ready.Database+"@"+domain+`"`), &found)
	var out []string
	for _, m := range found.Messages {
		var mail struct{ Text string }
		getJSON(w.t, base+"message/"+m.ID, &mail)
		if linkToken.MatchString(mail.Text) {
			continue // a sign-in of the walk
		}
		out = append(out, w.said(m.Subject+": "+mail.Text))
	}
	slices.Sort(out)
	return out
}

// order says when a command comes: what is made comes before what is changed, and what ends something comes last.
func order(name string) int {
	switch v := verb.FindString(name[strings.LastIndex(name, "/")+1:]); v {
	case "Create", "Add", "Save", "Start", "Report", "Publish", "Propose", "Write", "Upload", "Book", "Request", "Order":
		return 0
	case "Remove", "Delete", "Archive", "Cancel", "Withdraw", "End", "Close", "Reset", "Revoke", "Clear", "Undo", "Discard":
		return 2
	}
	return 1
}

// keptRole is somebody whom the restriction names, with what ties her to the child in both schools.
type keptRole struct {
	who   string
	roles authz.Role
	// other is the school beside keptHere.
	other ban
	ties  func(w *walkWorld)
	// standsIn: she stands in for whoever is responsible for the child.
	standsIn bool
}

// The walks side by side, as many as CI has threads, each list one after the other: of parallel tests nobody knows which comes last, and the longest one
// would then run alone.
var keptRoles = [][]keptRole{
	{
		{who: "the school admin", roles: authz.RoleSchoolAdmin},
	},
	{
		{who: "the secretary", roles: authz.RoleSecretary},
		{who: "finance, kitchen, driver and data protection", roles: authz.RoleFinanceAdmin | authz.RoleKitchenStaff | authz.RoleBusDriver | authz.RoleDPOAuditor},
	},
	{
		{who: "a teacher who coaches her, has her in a module and stands in", roles: authz.RoleTeacher, standsIn: true, ties: func(w *walkWorld) {
			w.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid AND coach_user_id IS DISTINCT FROM $2::uuid`, w.mael, w.reto)
			w.exec(`INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) SELECT plan_id, $2::uuid, 'CONFIRMED', '2026-10-07', '2026-10-07' FROM enrolments WHERE enrolment_id = $1::uuid
				AND NOT EXISTS (SELECT 1 FROM enrolments x WHERE x.offering_id = $2::uuid)`, w.ids["enrolment_id"][0], w.ids["offering_id"][1])
		}},
		{who: "the care staff", roles: authz.RoleCareStaff},
	},
	{
		{who: "a class teacher", roles: authz.RoleTeacher, ties: func(w *walkWorld) {
			w.exec(`UPDATE classes SET class_teacher_user_id = $2::uuid WHERE class_id = $1::uuid AND class_teacher_user_id IS DISTINCT FROM $2::uuid`, w.neutral["class_id"], w.reto)
			w.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id IN ($1::uuid, (SELECT student_id FROM students WHERE first_name = 'Noah' AND last_name = 'Stucki'))
				AND coach_user_id IS DISTINCT FROM $2::uuid`, w.neutral["student_id"], w.reto)
			w.exec(`INSERT INTO module_offering_teachers (offering_id, user_id, lead) SELECT offering_id, $1::uuid, false FROM module_offerings WHERE personal_for_student_id IS NULL ON CONFLICT DO NOTHING`, w.reto)
		}},
		{who: "a guardian", roles: authz.RoleGuardian, other: keptAway},
	},
}

// KeptCommands is the walk.
func KeptCommands(t *testing.T) {
	schools, methods := newKeptSchools(t), walkedMethods(t)
	var mu sync.Mutex
	executed, refused := map[string]bool{}, map[string]map[string]bool{}
	t.Run("in both schools", func(t *testing.T) {
		for i, roles := range keptRoles {
			t.Run(strconv.Itoa(i+1), func(t *testing.T) {
				t.Parallel()
				for _, role := range roles {
					t.Run(role.who, func(t *testing.T) {
						w := &keptWalk{t: t, who: role.who, carried: map[string]bool{}, methods: methods, role: role, done: func(name, how string, ok bool) {
							mu.Lock()
							defer mu.Unlock()
							if executed[name] = executed[name] || ok; !ok {
								if refused[name] == nil {
									refused[name] = map[string]bool{}
								}
								refused[name][how] = true
							}
						}}
						w.start(schools)
						w.all()
					})
				}
			})
		}
	})
	walked, carried := 0, 0
	for _, name := range slices.Sorted(maps.Keys(methods)) {
		if authz.Reads(name) || notWalked[name] != "" {
			continue
		}
		walked++
		why, hows := neverCarriedOut[name], slices.Sorted(maps.Keys(refused[name]))
		switch {
		case executed[name] && why != "":
			t.Errorf("%s is carried out: take it out of neverCarriedOut", name)
		case !executed[name] && why == "":
			t.Errorf("%s is never carried out: %q", name, hows)
		}
		if executed[name] {
			carried++
		}
	}
	for name := range neverCarriedOut {
		if _, ok := methods[name]; !ok || authz.Reads(name) {
			t.Errorf("%s in neverCarriedOut is no command", name)
		}
	}
	t.Logf("%d commands, %d of them carried out in both schools, %d in neverCarriedOut", walked, carried, len(neverCarriedOut))
}

// keptWalk is the walk of one role.
type keptWalk struct {
	t        *testing.T
	who      string
	carried  map[string]bool // the commands that were carried out
	methods  map[string]walkedMethod
	role     keptRole
	schools  [2]*keptWorld
	done     func(name, how string, ok bool)
	findings map[string]bool
	calls    int
	// told are the answers since something last happened in the schools: until then the same request gets the same answer and is not sent again.
	told map[string]heard
}

// heard is what he was told.
type heard struct {
	code int
	said string
}

// same is what two requests have in common that ask the same: everything but the key of the command.
func same(name string, req [2]proto.Message) string {
	out := name
	for _, m := range req {
		if fd := m.ProtoReflect().Descriptor().Fields().ByName("idempotency_key"); fd != nil {
			m = proto.Clone(m)
			m.ProtoReflect().Clear(fd)
		}
		data, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		if err != nil {
			panic(err)
		}
		out += "\x00" + string(data)
	}
	return out
}

func (k *keptWalk) find(format string, args ...any) {
	k.t.Helper()
	text := fmt.Sprintf(format, args...)
	first, _, _ := strings.Cut(text, "\n")
	text = k.who + ": " + text
	if k.findings[first] {
		return
	}
	k.findings[first] = true
	if len(k.findings) <= 25 {
		k.t.Error(text)
	}
}

// both does the same in the two schools at the same time.
func (k *keptWalk) both(do func(i int, w *keptWorld)) {
	var wait sync.WaitGroup
	for i, w := range k.schools {
		wait.Go(func() { do(i, w) })
	}
	wait.Wait()
}

func (k *keptWalk) start(s *keptSchools) {
	k.findings, k.told = map[string]bool{}, map[string]heard{}
	for i, kind := range []ban{keptHere, cmp.Or(k.role.other, keptMoved)} {
		env := map[string]string{}
		if k.role.standsIn {
			env["SCHULKERN_E2E_STANDS_IN"] = s.built[kind].reto + " " + s.built[kind].mael
		}
		h := s.serverWith(k.t, zurich(2026, 11, 16, 8), s.templates[kind], "", env)
		k.t.Cleanup(h.stop)
		k.schools[i] = &keptWorld{walkWorld: s.built[kind].on(h), schools: s, names: map[string]string{}}
	}
	k.both(func(_ int, w *keptWorld) {
		w.exec(`SET jit = off`) // the database takes the log, which it has never counted, for a large table, and would compile the query of changes every time
		if k.role.ties != nil {
			k.role.ties(w.walkWorld)
		}
	})
	k.signIn()
	k.both(func(_ int, w *keptWorld) { w.quiesce(); w.changes() })
}

func (k *keptWalk) signIn() {
	for _, w := range k.schools { // one after the other: the app of a person is set up once
		w.who = w.as(k.role.roles)
	}
}

// noFiles are the RPCs that read a file of the store: a school of this walk is a copy of a database and has none.
var noFiles = map[string]bool{weekPlanService + "GetWeekPlanPicture": true, weekPlanService + "ExportWeekPlans": true}

// ask sends the requests of an RPC in both schools and compares the answers.
func (k *keptWalk) ask(name string, reqs [2][]proto.Message, command bool) {
	if len(reqs[0]) != len(reqs[1]) {
		k.find("%s: %d requests, %d where she is elsewhere", name, len(reqs[0]), len(reqs[1]))
		return
	}
	for i := range reqs[0] {
		k.send(name, [2]proto.Message{reqs[0][i], reqs[1][i]}, command)
	}
}

// send sends a request in both schools and compares the answers and, of a command, what it did.
func (k *keptWalk) send(name string, req [2]proto.Message, command bool) (int, string) {
	key := same(name, req)
	if before, ok := k.told[key]; ok {
		return before.code, before.said
	}
	code := [2]int{-1, -1}
	var said [2]string
	where := fmt.Sprintf("%s(%s)", name, shortRequest(req[0]))
	send := func() {
		k.both(func(j int, w *keptWorld) { code[j], said[j] = w.answer(name, req[j], k.methods[name].output) })
		k.calls++
	}
	if send(); code[0] == codeUnauthenticated || code[1] == codeUnauthenticated {
		k.signIn()
		send()
	}
	if code[0] == -1 || code[1] == -1 {
		k.t.Fatalf("%s: %s ended his sign-in", k.who, where)
	}
	said = withoutNumbers(said)
	// The whole list a child stands on is closed to him, so these say where she is in the class he may not read (UJ-04.E61).
	if said[0] != said[1] && (!authz.JudgesEverybody(name) || k.role.other == keptAway) {
		k.find("%s answers\n%s", where, apart(said[0], said[1]))
	}
	if (code[0] == codeInternal || code[1] == codeInternal) && !noFiles[name] {
		k.find("%s ends in an internal error", where)
	}
	k.told[key] = heard{code[0], said[0]}
	if !command {
		return code[0], said[0]
	}
	carried := code[0] == 0 && code[1] == 0
	k.carried[name] = k.carried[name] || carried
	k.done(name, fmt.Sprintf("%.60s", said[0]), carried)
	if code[0] != 0 && code[1] != 0 {
		return code[0], said[0]
	}
	clear(k.told)
	var told [2]string
	var changed [2][]change
	k.both(func(j int, w *keptWorld) {
		w.quiesce()
		w.call("POST", "/clock", `{"advance":"1s"}`) // so that what comes next is later in every list
		changed[j] = w.changes()
		var list []string
		for _, c := range changed[j] {
			if c.told != "" {
				list = append(list, w.notice(c.told))
			}
		}
		told[j] = strings.Join(list, " ")
	})
	if told[0] != told[1] {
		k.find("%s tells him\n%s", where, apart(told[0], told[1]))
	}
	for _, list := range changed {
		for _, c := range list {
			method := name[strings.LastIndex(name, "/")+1:]
			if what := c.table + " " + c.op; c.hers && (c.op != "UPDATE" || len(c.fields) > 0) && hersMayChange[c.table] == "" && hersMayChange[method+" "+c.table] == "" &&
				(c.op != "INSERT" || hersMayCome[c.table] == "" && hersMayCome[method+" "+c.table] == "") {
				k.find("%s: %s of hers %v", name, what, c.fields)
			}
		}
	}
	return 0, said[0]
}

// seek looks for a request that is carried out: a refusal names the field it is about, and the field gets another value until the answer is another one.
func (k *keptWalk) seek(name string, req [2]proto.Message) {
	seen := map[string]bool{}
	try := func(change func(proto.Message) bool) (better, done bool) {
		next := [2]proto.Message{proto.Clone(req[0]), proto.Clone(req[1])}
		if a, b := change(next[0]), change(next[1]); !a || !b {
			return false, false
		}
		for _, m := range next {
			if fd := m.ProtoReflect().Descriptor().Fields().ByName("idempotency_key"); fd != nil {
				m.ProtoReflect().Set(fd, protoreflect.ValueOfString(uuid.New().String()))
			}
		}
		code, said := k.send(name, next, true)
		if code != 0 && seen[said] {
			return false, false
		}
		seen[said], req = true, next
		return true, code == 0
	}
	try(func(proto.Message) bool { return true })
	for range 12 {
		better, done := false, false
		for said := range seen {
			if done {
				return
			}
			code, field, _ := strings.Cut(said, " ")
			field, _, _ = strings.Cut(field, ":")
			field = field[strings.LastIndex(field, ".")+1:]
			switch code {
			case "10":
				for v := range int64(30) {
					if better, done = try(func(m proto.Message) bool { return setVersions(m, v) }); better {
						break
					}
				}
			case "3":
				for n := range 40 {
					if better, done = try(func(m proto.Message) bool { return setField(m.ProtoReflect(), field, n) }); better {
						break
					}
				}
			}
			if better {
				break
			}
		}
		if done || !better {
			return
		}
	}
}

// setVersions sets the versions of a request.
func setVersions(m proto.Message, v int64) (ok bool) {
	fields := m.ProtoReflect().Descriptor().Fields()
	for i := range fields.Len() {
		switch fd := fields.Get(i); {
		case fd.Kind() == protoreflect.Int64Kind && !fd.IsList() && strings.HasSuffix(string(fd.Name()), "version"):
			m.ProtoReflect().Set(fd, protoreflect.ValueOfInt64(v))
			ok = true
		case fd.Kind() == protoreflect.MessageKind && !fd.IsMap() && !fd.IsList() && m.ProtoReflect().Has(fd):
			ok = setVersions(m.ProtoReflect().Mutable(fd).Message().Interface(), v) || ok
		case fd.Kind() == protoreflect.MessageKind && fd.IsList():
			for j := range m.ProtoReflect().Get(fd).List().Len() {
				ok = setVersions(m.ProtoReflect().Get(fd).List().Get(j).Message().Interface(), v) || ok
			}
		}
	}
	return ok
}

// What a field is tried with.
var (
	triedTexts   = []string{"08:00", "10:00", "17:00", "Rundgang", "", "#336699", "de", "de-CH", "/plan", "10", "light", "08:30"}
	triedDays    = []*commonv1.LocalDate{{Year: 2026, Month: 11, Day: 16}, {Year: 2026, Month: 11, Day: 17}, {Year: 2026, Month: 11, Day: 23}, {Year: 2026, Month: 11, Day: 9}, {Year: 2027, Month: 1, Day: 11}, {Year: 2027, Month: 7, Day: 1}, {Year: 2027, Month: 8, Day: 1}, {Year: 2025, Month: 1, Day: 1}}
	triedNumbers = []int64{0, 1, 2, 3, 5, 10, 15, 20, 30, 50, 60, 100, 200, 500}
)

// setField gives every field of that name the n-th value it is tried with; false when there is none.
func setField(m protoreflect.Message, name string, n int) (ok bool) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if fd.IsMap() {
			continue
		}
		if own := string(fd.Name()); own != name && own+"s" != name && own != name+"s" {
			if fd.Kind() == protoreflect.MessageKind && m.Has(fd) {
				if !fd.IsList() {
					ok = setField(m.Mutable(fd).Message(), name, n) || ok
					continue
				}
				for j := range m.Get(fd).List().Len() {
					ok = setField(m.Mutable(fd).List().Get(j).Message(), name, n) || ok
				}
			}
			continue
		}
		var v protoreflect.Value
		switch fd.Kind() {
		case protoreflect.StringKind:
			if _, isID := idField(fd); isID || n >= len(triedTexts) {
				continue
			}
			v = protoreflect.ValueOfString(triedTexts[n])
		case protoreflect.Int32Kind, protoreflect.Int64Kind:
			if n >= len(triedNumbers) {
				continue
			}
			if v = protoreflect.ValueOfInt64(triedNumbers[n]); fd.Kind() == protoreflect.Int32Kind {
				v = protoreflect.ValueOfInt32(int32(triedNumbers[n]))
			}
		case protoreflect.BoolKind:
			if n > 1 {
				continue
			}
			v = protoreflect.ValueOfBool(n == 1)
		case protoreflect.EnumKind:
			if n >= fd.Enum().Values().Len() {
				continue
			}
			v = protoreflect.ValueOfEnum(fd.Enum().Values().Get(n).Number())
		case protoreflect.MessageKind:
			if _, day := m.NewField(fd).Interface().(protoreflect.Message); day && fd.Message().Name() == "LocalDate" && n < len(triedDays) {
				v = protoreflect.ValueOfMessage(proto.Clone(triedDays[n]).ProtoReflect())
				break
			}
			if n > 0 || !m.Has(fd) {
				continue
			}
			m.Clear(fd)
			ok = true
			continue
		default:
			continue
		}
		if ok = true; fd.IsList() {
			m.Clear(fd)
			m.Mutable(fd).List().Append(v)
		} else {
			m.Set(fd, v)
		}
	}
	return ok
}

// apart is where two texts begin to differ.
func apart(a, b string) string {
	at := 0
	for at < min(len(a), len(b)) && a[at] == b[at] {
		at++
	}
	from := max(0, at-160)
	return fmt.Sprintf(" here      … %.420s\n elsewhere … %.420s", a[from:], b[from:])
}

// reads asks every read of the packages, "" for all.
func (k *keptWalk) reads(of string) {
	for _, name := range slices.Sorted(maps.Keys(k.methods)) {
		if !authz.Reads(name) || notWalked[name] != "" || !strings.HasPrefix(name, of) || !authz.AllowRPC(authz.Subject{UserID: k.schools[0].reto, Roles: k.role.roles}, name) {
			continue
		}
		var reqs [2][]proto.Message
		k.both(func(j int, w *keptWorld) {
			for place := range w.schools.places {
				full := w.at(place).full(k.methods[name].input, 1)
				for n, req := range []proto.Message{full, plainRequest(full, false)} {
					w.complete(name, req, n)
					reqs[j] = append(reqs[j], req)
				}
			}
			reqs[j] = append(reqs[j], k.methods[name].input.New().Interface())
		})
		k.ask(name, reqs, false)
	}
}

func (k *keptWalk) all() {
	k.reads("")
	names := slices.SortedFunc(maps.Keys(k.methods), func(a, b string) int {
		if x := strings.Compare(service(a), service(b)); x != 0 {
			return x
		}
		if x := order(a) - order(b); x != 0 {
			return x
		}
		return strings.Compare(a, b)
	})
	last := ""
	for _, name := range names {
		if authz.Reads(name) || notWalked[name] != "" || neverCarriedOut[name] == noAllClear || !authz.AllowRPC(authz.Subject{UserID: k.schools[0].reto, Roles: k.role.roles}, name) {
			continue
		}
		if s := service(name); s != last {
			if last != "" {
				k.reads(last)
			}
			last = s
		}
		var reqs [2][]proto.Message
		var happened [2]bool
		k.both(func(j int, w *keptWorld) {
			reqs[j] = w.asks(name, k.methods[name].input)
			if k.role.ties != nil {
				k.role.ties(w.walkWorld)
			}
			// Most requests are only written down, and what holds already is not tied again: then no job has anything to do.
			if happened[j] = len(w.changes()) > 0 || realRequests[name] != nil; happened[j] {
				w.quiesce()
				w.changes()
			}
		})
		if happened[0] || happened[1] {
			clear(k.told)
		}
		k.ask(name, reqs, true)
		if n := len(reqs[0]); !k.carried[name] && n == len(reqs[1]) {
			from := []int{n - 3, n - 2, n/2 - 3}
			if own := len(keptRequests[name[strings.LastIndex(name, "/")+1:]]); own > 0 {
				from = append([]int{n - 3 - own}, from...)
			}
			for _, i := range from { // the written one, and the filled ones for the second place
				if !k.carried[name] && i >= 0 {
					k.seek(name, [2]proto.Message{reqs[0][i], reqs[1][i]})
				}
			}
		}
	}
	k.reads("")
	// The night after, and what it sent him.
	var mails [2]string
	k.both(func(j int, w *keptWorld) {
		w.setClock(zurich(2026, 11, 18, 6))
		w.quiesce()
		mails[j] = strings.Join(w.mails(), "\n")
	})
	if mails[0] != mails[1] {
		k.find("his mails\n%s", apart(mails[0], mails[1]))
	}
	for _, w := range k.schools {
		w.noIDAsMessage(k)
	}
	k.t.Logf("%d calls in each school, %d findings", k.calls, len(k.findings))
}

// service is the prefix of the RPCs of a service.
func service(name string) string { return name[:strings.LastIndex(name, "/")+1] }

// hersMayChange is what a command of his may change of hers, by the table alone or after the name of the command, with the reason.
var hersMayChange = map[string]string{
	"domain_events":                                      "the number an event gets when it goes out",
	"comm_sending_recipients":                            "that a letter to a whole class went out to her family too",
	"SetDiagnosisConsent consents":                       "his own consent as her guardian",
	"SetEmergencyListConsent consents":                   "his own consent as her guardian",
	"RevokeHealthConsent consents":                       "his own consent as her guardian",
	"ReportImportantInfo student_important_info_reports": "his own report as her guardian, which waits for the office",
	"SaveMealSettings meal_day_overrides":                "a setting of the site, for everybody who eats there",
	"SaveMealSettings meal_subscriptions":                "a setting of the site, for everybody who eats there",
	"DeleteSpecialOffering special_enrolments":           "the offering goes as a whole, for everybody",
	"DeleteSpecialDay special_enrolments":                "the day goes as a whole, for everybody",
	"DeleteSpecialDay special_day_students":              "the day goes as a whole, for everybody",
	"CancelOffering enrolments":                          "the school admin ends an offering as a whole, for everybody",
	"RemoveConferenceRound conference_round_students":    "the round goes as a whole, for everybody",
	"RemoveConferenceRound conference_round_team":        "the round goes as a whole, for everybody",
}

// hersMayCome is what a command of his may add about her, by the table alone or after the name of the command, with the reason: what goes to everybody
// goes to her and her family too, and his answer does not say it.
var hersMayCome = map[string]string{
	"notifications":                                 "whoever is concerned is told as usual; what he is told himself is compared",
	"announcement_students":                         "a letter to a whole class or a whole list is one to her family too",
	"evacuation_people":                             "an evacuation counts everybody, also her",
	"conference_round_students":                     "a round is for a whole class, also for her",
	"conference_round_team":                         "a round is for a whole class, also for her",
	"conference_series":                             "a round is for a whole class, also for her",
	"conference_series_students":                    "a round is for a whole class, also for her",
	"GiveHealthConsent consents":                    "his own consent as her guardian",
	"SaveClass admin_audit_log":                     "another class teacher is another coach of every child of the class",
	"CopyEpochOfferings module_offerings":           "an epoch is copied as a whole",
	"SaveMealSettings billable_lines":               "a setting of the site, for everybody who eats there",
	"SaveTimeWindows coaching_appointment_students": "the days of her appointment that are over keep the time they had",
}

// written reads a request of keptRequests about a place: {student} is the ID the requests of the place take for student_id, {{SELECT …}} what a query answers
// for that child.
func (w *keptWorld) written(text string, at *walkWorld, input protoreflect.MessageType) proto.Message {
	text = placeholder.ReplaceAllStringFunc(text, func(x string) string {
		if strings.HasPrefix(x, "{{") {
			sql := strings.Trim(x, "{}")
			if !strings.Contains(sql, "$1") {
				return w.text(`SELECT coalesce((` + sql + `)::text, '')`)
			}
			return w.text(`SELECT coalesce((`+sql+`)::text, '')`, at.neutral["student_id"])
		}
		id := at.neutral[strings.Trim(x, "{}")+"_id"]
		if id == "" {
			w.t.Errorf("a written request asks for %s, which the place does not have", x)
		}
		return id
	})
	req := input.New().Interface()
	if err := protojson.Unmarshal([]byte(text), req); err != nil {
		w.t.Errorf("%s: %v", text, err)
	}
	if fd := input.Descriptor().Fields().ByName("idempotency_key"); fd != nil {
		req.ProtoReflect().Set(fd, protoreflect.ValueOfString(uuid.New().String()))
	}
	return req
}

var placeholder = regexp.MustCompile(`\{\{[^{}]*\}\}|\{[a-z_]+\}`)

// day is a day in a request.
const (
	monday = `{"year":2026,"month":11,"day":16}`
	friday = `{"year":2026,"month":11,"day":20}`
	next   = `{"year":2026,"month":11,"day":23}`
)

// keptRequests are requests written for this walk, for the commands that a filled one does not reach: by the name of the command, about each place.
var keptRequests = map[string][]string{
	"TickModule":                {`{"offering_id":"{offering}","student_id":"{student}","here":true}`},
	"SetNotThere":               {`{"student_id":"{student}","date":` + monday + `,"window_id":"{{SELECT time_window_id FROM time_windows WHERE grid_id = (SELECT time_grid_id FROM time_grids WHERE is_default) AND weekday = 1 AND position = 3}}"}`},
	"ClearNotThere":             {`{"student_id":"{student}","date":` + monday + `,"window_id":"{{SELECT time_window_id FROM time_windows WHERE grid_id = (SELECT time_grid_id FROM time_grids WHERE is_default) AND weekday = 1 AND position = 3}}"}`},
	"FinishModule":              {`{"offering_id":"{offering}"}`},
	"RecordCompletions":         {`{"offering_id":"{offering}","entries":[{"student_id":"{student}","status":1,"assessed_on":` + monday + `}]}`},
	"SaveOfferingFeedback":      {`{"offering_id":"{offering}","general_text":"Gut","entries":[{"student_id":"{student}","text":"Gut"}]}`},
	"MoveEnrolment":             {`{"offering_id":"{offering}","student_id":"{student}","target_offering_id":"{{SELECT offering_id FROM module_offerings WHERE group_label = 'Woanders' ORDER BY offering_id LIMIT 1}}","reason":"x"}`},
	"UnlockGridForStudents":     {`{"student_ids":["{student}"],"epoch_id":"{epoch}","grid_id":"{{SELECT time_grid_id FROM time_grids WHERE site_id = (SELECT site_id FROM sites WHERE name = 'Rundgang')}}"}`},
	"EnrolOverMaximum":          {`{"offering_id":"{{SELECT offering_id FROM module_offerings WHERE group_label = 'Woanders' ORDER BY offering_id LIMIT 1}}","student_id":"{student}","reason":"x"}`},
	"AddToWaitlist":             {`{"offering_id":"{{SELECT offering_id FROM module_offerings WHERE group_label = 'Woanders' ORDER BY offering_id LIMIT 1}}","student_id":"{student}"}`},
	"Enrol":                     {`{"offering_id":"{{SELECT offering_id FROM module_offerings WHERE group_label = 'Woanders' ORDER BY offering_id LIMIT 1}}","student_id":"{student}"}`},
	"SaveStaffAbsence":          {`{"person_id":"{coach_user}","first_day":` + friday + `,"last_day":` + friday + `,"parts":[1]}`},
	"SetGridUnlock":             {`{"student_id":"{student}","epoch_id":"{epoch}","unlock":true,"grid_id":"{{SELECT time_grid_id FROM time_grids WHERE site_id = (SELECT site_id FROM sites WHERE name = 'Rundgang')}}"}`},
	"SetTargetBand":             {`{"student_id":"{student}","epoch_id":"{epoch}","target":{"from_tenths":10,"to_tenths":100}}`, `{"student_id":"{student}","epoch_id":"{epoch}","band":2}`},
	"DecideEnrolment":           {`{"enrolment_id":"{{SELECT en.enrolment_id FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND en.status = 'PENDING' LIMIT 1}}","accept":true}`},
	"ProposeSelfModule":         {`{"student_id":"{student}","epoch_id":"{epoch}","fields":{"title":"Vogel","goals":"Ein Vogel","commitments":"Jede Woche","workload_tenths":10,"weekday":2,"window":1}}`},
	"DecideSelfModule":          {`{"id":"{{SELECT self_module_id FROM self_modules WHERE student_id = $1::uuid AND state = 'PROPOSED' ORDER BY title LIMIT 1}}","approve":true}`},
	"SavePlanText":              {`{"enrolment_id":"{{SELECT en.enrolment_id FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid LIMIT 1}}","text":"Lesen"}`},
	"CopyEpochOfferings":        {`{"source_epoch_id":"{epoch}","target_epoch_id":"{{SELECT epoch_id FROM epochs WHERE number = 3 ORDER BY epoch_id LIMIT 1}}","with_enrolments":true}`},
	"MarkRollCall":              {`{"part":1,"day":` + monday + `,"marks":[{"id":"{{SELECT gen_random_uuid()}}","student_id":"{student}","state":2}]}`},
	"MarkEvacuation":            {`{"evacuation_id":"{evacuation}","marks":[{"id":"{{SELECT gen_random_uuid()}}","person_id":"{student}","state":1}]}`},
	"EndEvacuation":             {`{"evacuation_id":"{evacuation}","told":"alle","missing_ids":["{student}"]}`},
	"ReportAbsence":             {`{"student_id":"{student}","days":{"first_day":` + next + `,"last_day":` + next + `,"half":1},"category_id":"{category}","note":"Krank"}`},
	"ChangeAbsence":             {`{"absence_id":"{{SELECT absence_id FROM absences WHERE student_id = $1::uuid ORDER BY first_day DESC LIMIT 1}}","back_day":` + friday + `}`},
	"CancelAbsence":             {`{"absence_id":"{{SELECT absence_id FROM absences WHERE student_id = $1::uuid ORDER BY first_day DESC LIMIT 1}}"}`},
	"RequestScheduleChange":     {`{"student_id":"{student}","half_days":"1111111110","effective_from":{"year":2027,"month":1,"day":11},"reason":"x"}`},
	"SaveLogins":                {`{"service_id":"{service}","rows":[{"student_id":"{student}","values":[{"field_id":"{field}","text":"konto"}]}]}`},
	"RevealLogin":               {`{"service_id":"{service}","student_id":"{student}"}`},
	"PrintLogins":               {`{"student_id":"{student}"}`, `{"class_id":"{class}"}`},
	"SetRoles":                  {`{"id":"{coach_user}","roles":[4]}`, `{"id":"{coach_user}","roles":[5]}`},
	"CreateStaff":               {`{"first_name":"Neu","last_name":"Rundgang","email":"neu.staff@example.ch","locale":"de-CH","roles":[4]}`},
	"InvitePeople":              {`{"ids":["{coach_user}"]}`, `{"ids":["{guardian}"]}`},
	"SaveVisit":                 {`{"visit":{"day":` + friday + `,"site_id":"{site}","level_id":"{level}","parts":[1],"first_name":"Karl","last_name":"Rundgang"}}`},
	"SaveStaffDay":              {`{"person_id":"{coach_user}","day":` + friday + `,"part":1,"place":{"site_id":"{site}","level_id":"{level}"}}`},
	"SaveStaffPlan":             {`{"person_id":"{coach_user}","from":` + next + `,"slots":[{"weekday":1,"part":1,"site_id":"{site}","level_id":"{level}"}]}`},
	"StartThread":               {`{"student_id":"{student}","recipient":{"kind":1,"user_id":"{coach_user}"},"topic":"Lesen","text":"Guten Tag"}`, `{"student_id":"{student}","recipient":{"kind":5,"user_id":"{{SELECT g.user_id FROM student_guardians x JOIN guardians g USING (guardian_id) WHERE x.student_id = $1::uuid AND g.user_id IS NOT NULL ORDER BY 1 LIMIT 1}}"},"topic":"Lesen","text":"Guten Tag"}`},
	"SendMessage":               {`{"thread_id":"{{SELECT thread_id FROM threads ORDER BY 1 DESC LIMIT 1}}","text":"Danke"}`},
	"SavePermissionTopic":       {`{"topic":{"name":"Baden","options":["Nein","Ja"],"offered":true,"levels":[{"level_id":"{level}","asked":true}]}}`},
	"SaveLetterTemplate":        {`{"template":{"name":"Rundgang {{SELECT count(*) FROM letter_templates}}","texts":[{"locale":"de-CH","title":"Lesen","body":"Guten Tag"}]}}`},
	"SaveBroadcastTemplate":     {`{"template":{"name":"Rundgang {{SELECT count(*) FROM broadcast_templates}}","texts":[{"locale":"de-CH","title":"a","body":"b"},{"locale":"fr-CH","title":"a","body":"b"},{"locale":"it-CH","title":"a","body":"b"},{"locale":"en","title":"a","body":"b"}]}}`},
	"SaveMenuWeek":              {`{"monday":` + next + `,"publish":true,"dishes":[{"day":` + next + `,"menu":1,"dish":"Suppe","declared":true}]}`},
	"BookStaffMeals":            {`{"day":` + friday + `,"site_id":"{site}","own_menu":1}`},
	"CancelStaffMeal":           {`{"day":` + friday + `}`},
	"SaveStaffSubscription":     {`{"weekdays":[1],"menu":1,"site_id":"{site}","first_day":` + next + `}`},
	"WaiveMeal":                 {`{"student_id":"{student}","day":` + monday + `,"reason":"x"}`},
	"CreateYearReportTemplate":  {`{"level_id":"{level}","site_id":"{site}","start":1,"language":"de-CH"}`},
	"SaveEmergencyContact":      {`{"student_id":"{student}","name":"Oma Muster","relationship":"Oma","phones":["+41790001122"],"phone_kinds":[1]}`},
	"SaveDiagnosis":             {`{"student_id":"{student}","text":"Asthma"}`},
	"SaveImportantInfo":         {`{"student_id":"{student}","text":"Asthma"}`},
	"AddYearStudent":            {`{"year_id":"{{SELECT academic_year_id FROM academic_years WHERE NOT year_released(academic_year_id)}}","first_name":"Neu","last_name":"Rundgang","grade":3,"first_day":{"year":2027,"month":8,"day":16},"birth_date":{"year":2019,"month":1,"day":1},"locale":"de-CH","guardian_first_name":"Eva","guardian_last_name":"Rundgang","guardian_email":"eva.rundgang@example.ch"}`},
	"SaveYearPart":              {`{"year_id":"{{SELECT academic_year_id FROM academic_years WHERE NOT year_released(academic_year_id)}}","part":1,"audience":1}`},
	"AnswerPermission":          {`{"student_id":"{student}","topic_id":"{{SELECT topic_id FROM permission_topics WHERE name = 'Dorf'}}","choice":1,"text_version":1}`},
	"CreatePersonCalendarFeed":  {`{"group":1,"person_id":"{student}"}`, `{"group":2,"person_id":"{coach_user}"}`},
	"PlanStaffExit":             {`{"user_id":"{coach_user}","last_day":{"year":2027,"month":1,"day":29},"successor_user_id":"{successor_user}","override_reason":"x"}`},
	"SetNotificationPreference": {`{"topic":"absences","choice":1}`, `{"topic":"news","choice":1}`},
	"SaveEpochPreparers":        {`{"user_ids":["{coach_user}"]}`},
	"ChangeDateTeam":            {`{"date_id":"{date}","add_user_ids":["{coach_user}"]}`},
	"SaveTimeGrid":              {`{"expected_version":"{{SELECT version FROM school_settings}}","name":"Gitter","site_id":"{{SELECT site_id FROM sites WHERE name = 'Gitter'}}"}`},
	"DeleteTimeGrid":            {`{"expected_version":"{{SELECT version FROM school_settings}}","grid_id":"{{SELECT time_grid_id FROM time_grids WHERE name = 'Nur hier'}}"}`},
	"ArchiveClass":              {`{"class_id":"{class}"}`, `{"class_id":"{{SELECT class_id FROM classes WHERE name = 'Leer'}}"}`},
	"SaveSubstitute":            {substitute(false), substitute(true)},
	"SaveTeamMeeting":           {meeting(false), meeting(true)},
	"CreateOffering":            {`{"module_id":"{module}","fields":{"epoch_id":"{epoch}","grid_id":"{grid}","weekday":4,"first_window":1,"last_window":1}}`},
	"DeleteOfferingType":        {`{"id":"{{SELECT type_id FROM offering_types WHERE label = 'Unbenutzt'}}"}`},
	"MoveYearReportPart":        {`{"template_id":"{{SELECT template_id FROM year_report_templates ORDER BY 1 LIMIT 1}}","part":1,"id":"{{SELECT section_id FROM year_report_sections WHERE template_id = (SELECT template_id FROM year_report_templates ORDER BY 1 LIMIT 1) ORDER BY position LIMIT 1}}","order_version":"{{SELECT order_version FROM year_report_templates ORDER BY template_id LIMIT 1}}"}`},
	"SaveYearReportTeam":        {`{"template_id":"{{SELECT template_id FROM year_report_templates ORDER BY 1 LIMIT 1}}","row_version":"{{SELECT row_version FROM year_report_templates ORDER BY template_id LIMIT 1}}","teachers":true,"care":true}`},
	"DeleteAnnouncement":        {`{"announcement_id":"{{SELECT announcement_id FROM announcements WHERE published_at IS NULL ORDER BY 1 LIMIT 1}}","version":"{{SELECT row_version FROM announcements WHERE published_at IS NULL ORDER BY announcement_id LIMIT 1}}"}`},
	"DecideOverrideRequest":     {`{"request_id":"{{SELECT request_id FROM override_requests WHERE status = 'PENDING' ORDER BY 1 LIMIT 1}}","approve":false,"reason":"x"}`},
	"SetCoachRole":              {`{"id":"{coach_user}","coach":true}`},
	"RemoveSchoolDate":          {`{"id":"{date}","row_version":"{{SELECT row_version FROM school_dates ORDER BY first_day DESC LIMIT 1}}"}`},
	"SetIndividualGoals":        {`{"enrolment_id":"{{SELECT en.enrolment_id FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND en.status = 'CONFIRMED' LIMIT 1}}","goals":["Lesen"]}`},
	"RemoveBroadcastTemplate":   {`{"template_id":"{{SELECT template_id FROM broadcast_templates WHERE name LIKE 'Rundgang%' LIMIT 1}}","version":1}`},
	"SetTeamAway":               {`{"date":` + friday + `,"person_id":"{coach_user}","whole_day":true}`},
	"AddChore":                  {`{"name":"Tafel","site_id":"{site}","level_id":"{level}","weekdays":[1,2,3,4,5],"parts":[1],"seats":2}`},
	"RemoveChore":               {`{"chore_id":"{{SELECT chore_id FROM chores WHERE name = 'Nur hier'}}"}`},
	"AssignChore":               {`{"chore_id":"{chore}","student_id":"{student}","day":{"year":2026,"month":11,"day":13},"site_id":"{site}","level_id":"{level}"}`, `{"chore_id":"{chore}","student_id":"{student}","day":` + friday + `,"site_id":"{site}","level_id":"{level}"}`},
	"UpdateGuardianContact":     {`{"id":"{guardian}","address":{"street":"Weg","building_number":"1","postal_code":"3000","town":"Bern","country_code":"CH"},"phones":[{"kind":1,"number":"+41790001122"}]}`},
}

// substitute is the teacher of her personal offering for somebody else at its time, meeting a meeting then.
func substitute(anyway bool) string {
	return `{"date":` + next + `,"duty_id":"{{SELECT offering_id FROM module_offerings WHERE group_label = 'Gleichzeitig' LIMIT 1}}","replaced_id":"{successor_user}","person_id":"{coach_user}","anyway":` + strconv.FormatBool(anyway) + `}`
}

func meeting(anyway bool) string {
	return `{"date":` + next + `,"title":"Rundgang","starts_at":"{{SELECT to_char(starts_at, 'HH24:MI') FROM time_windows WHERE grid_id = default_time_grid_id() AND weekday = 1 AND position = 4}}","user_ids":["{coach_user}"],"anyway":` + strconv.FormatBool(anyway) + `}`
}

// neverCarriedOut are the commands no request of this walk succeeds with, with the reason.
var neverCarriedOut = map[string]string{
	"/schulkern.core.v1.ChoreService/MarkChore":                                     aboutOne,
	"/schulkern.core.v1.ChoreService/WaiveChore":                                    aboutOne,
	"/schulkern.epochs.v1.SpecialDayService/SetOfferingCover":                       aState,
	"/schulkern.health.v1.HealthService/ReadHealthInSingleCase":                     aboutOne,
	"/schulkern.safety.v1.RollCallService/FinishRollCall":                           noAllClear,
	"/schulkern.absences.v1.AbsenceService/ReportAbsence":                           aboutOne,
	"/schulkern.absences.v1.AbsenceService/TakeBackReport":                          aState,
	"/schulkern.account.v1.AccountService/CreateApiKey":                             aboutThem,
	"/schulkern.account.v1.AccountService/EndSession":                               aboutOne,
	"/schulkern.account.v1.AccountService/RemovePasskey":                            aboutThem,
	"/schulkern.account.v1.AccountService/RevokeApiKey":                             aboutThem,
	"/schulkern.account.v1.AccountService/SetAppearance":                            aboutThem,
	"/schulkern.account.v1.CalendarService/CreateCalendarFeed":                      aboutThem,
	"/schulkern.account.v1.CalendarService/RenewCalendarFeed":                       aboutThem,
	"/schulkern.account.v1.DeviceService/PairDevice":                                aboutThem,
	"/schulkern.account.v1.DeviceService/RevokeDevice":                              aboutOne,
	"/schulkern.bus.v1.BusRouteService/RemoveBusRoute":                              aClosedList,
	"/schulkern.bus.v1.BusRouteService/SaveBusRoute":                                aClosedList,
	"/schulkern.bus.v1.BusRouteService/SetStudentRides":                             aClosedList,
	"/schulkern.comm.v1.AnnouncementService/RegisterChild":                          aboutOne,
	"/schulkern.comm.v1.AnnouncementService/WithdrawRequest":                        aboutOne,
	"/schulkern.comm.v1.CommSettingsService/SaveCommSettings":                       aSetting,
	"/schulkern.comm.v1.ConferenceRoundService/BlockConferenceTime":                 aboutOne,
	"/schulkern.comm.v1.ConferenceRoundService/DeclineOtherDate":                    aboutOne,
	"/schulkern.comm.v1.ConferenceRoundService/UnblockConferenceTime":               aState,
	"/schulkern.comm.v1.ConferenceService/AnswerConference":                         aboutOne,
	"/schulkern.comm.v1.ConferenceService/BookConference":                           aboutOne,
	"/schulkern.comm.v1.ConferenceService/CancelConference":                         aboutOne,
	"/schulkern.comm.v1.ConferenceService/CancelConferenceDay":                      aState,
	"/schulkern.comm.v1.ConferenceService/EnterConference":                          aboutOne,
	"/schulkern.comm.v1.ConferenceService/JoinConference":                           aboutOne,
	"/schulkern.comm.v1.ConferenceService/MoveConference":                           aboutOne,
	"/schulkern.comm.v1.ConsentService/AnswerConsent":                               aboutOne,
	"/schulkern.comm.v1.ConsentService/SetPhotoConsent":                             aboutOne,
	"/schulkern.comm.v1.ConsentService/SettleTakedown":                              aState,
	"/schulkern.comm.v1.ListRequestService/AnswerListQuestions":                     aboutOne,
	"/schulkern.comm.v1.PhoneListService/RemovePhoneEntry":                          aClosedList,
	"/schulkern.comm.v1.PhoneListService/SavePhoneEntry":                            aClosedList,
	"/schulkern.core.v1.AdapterService/ApplyRoster":                                 aFile,
	"/schulkern.core.v1.ChoreService/SetChoreCheck":                                 aState,
	"/schulkern.core.v1.CommuneService/SettleConfirmation":                          aState,
	"/schulkern.core.v1.ContactListService/ClearContactRole":                        aboutOne,
	"/schulkern.core.v1.DocumentService/CheckDocument":                              aboutOne,
	"/schulkern.core.v1.DocumentService/CorrectDocument":                            aboutOne,
	"/schulkern.core.v1.DocumentService/DeleteDocument":                             aboutOne,
	"/schulkern.core.v1.DocumentService/OpenDocument":                               aboutOne,
	"/schulkern.core.v1.DocumentService/OpenDocumentLetter":                         aSetting,
	"/schulkern.core.v1.DocumentService/RemoveDocumentKind":                         aSetting,
	"/schulkern.core.v1.DocumentService/ReturnDocument":                             aboutOne,
	"/schulkern.core.v1.DocumentService/SendDocumentLetter":                         aState,
	"/schulkern.core.v1.DocumentService/SetDocumentMark":                            aboutOne,
	"/schulkern.core.v1.DocumentService/SettleDeletedDocument":                      aboutOne,
	"/schulkern.core.v1.EmergencyContactService/MoveEmergencyContact":               aboutOne,
	"/schulkern.core.v1.EmergencyContactService/RemoveEmergencyContact":             aboutOne,
	"/schulkern.core.v1.EmergencyContactService/SaveEmergencyContact":               aboutOne,
	"/schulkern.core.v1.FamilyChangeService/CompleteContractCheck":                  aState,
	"/schulkern.core.v1.FamilyFormService/ConfirmFamilyForm":                        aboutOne,
	"/schulkern.core.v1.FamilyFormService/DecideFamilyFormChange":                   aboutOne,
	"/schulkern.core.v1.FamilyFormService/PrintFamilyForm":                          aboutOne,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormAnswer":                     aboutOne,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormCheck":                      aState,
	"/schulkern.core.v1.FeedbackService/Send":                                       aboutThem,
	"/schulkern.core.v1.GovernanceService/RevokeSchoolApiKey":                       aboutThem,
	"/schulkern.core.v1.MasterDataService/ArchiveClass":                             nothingGoes,
	"/schulkern.core.v1.MasterDataService/CorrectEmail":                             aboutOne,
	"/schulkern.core.v1.MasterDataService/LockAccount":                              aboutOne,
	"/schulkern.core.v1.MasterDataService/RemoveCorrection":                         aboutOne,
	"/schulkern.core.v1.MasterDataService/ResendInvitations":                        aState,
	"/schulkern.core.v1.MasterDataService/RestoreClass":                             aState,
	"/schulkern.core.v1.MasterDataService/SetRoles":                                 aboutOne,
	"/schulkern.core.v1.MasterDataService/UndoCoachMove":                            aboutOne,
	"/schulkern.core.v1.MasterDataService/UnlockAccount":                            aboutOne,
	"/schulkern.core.v1.OfficeCalendarService/CreatePersonCalendarFeed":             aboutOne,
	"/schulkern.core.v1.OfficeCalendarService/RenewPersonCalendarFeed":              aboutOne,
	"/schulkern.core.v1.PermissionService/AnswerPermission":                         aboutOne,
	"/schulkern.core.v1.PermissionService/TakeOverPermissions":                      aState,
	"/schulkern.core.v1.SchoolDatesService/RemoveDateKind":                          aState,
	"/schulkern.core.v1.SchoolYearService/RemoveSchoolYear":                         aYear,
	"/schulkern.core.v1.SchoolYearService/RemoveYearClass":                          aYear,
	"/schulkern.core.v1.SchoolYearService/ResetYearPreparation":                     aYear,
	"/schulkern.core.v1.SchoolYearService/SaveYearSettings":                         aYear,
	"/schulkern.core.v1.SettingsService/DeleteTimeGrid":                             nothingGoes,
	"/schulkern.core.v1.StaffPlanService/RemoveStaffAbsence":                        aboutOne,
	"/schulkern.core.v1.StaffPlanService/SaveStaffMember":                           aState,
	"/schulkern.core.v1.StaffService/ApproveStaffRecovery":                          aboutThem,
	"/schulkern.core.v1.StaffService/CompleteStaffHandover":                         aboutOne,
	"/schulkern.core.v1.StaffService/DeclineStaffRecovery":                          aboutThem,
	"/schulkern.core.v1.StaffService/LiftStaffExit":                                 aboutOne,
	"/schulkern.core.v1.YearPartService/AddYearPartFeedback":                        aYear,
	"/schulkern.core.v1.YearPartService/SendYearPartNews":                           aYear,
	"/schulkern.core.v1.YearPartService/SettleYearPartFeedback":                     aYear,
	"/schulkern.core.v1.YearPartService/WithdrawYearPart":                           aYear,
	"/schulkern.epochs.v1.CatalogImportService/ApplyCatalogImport":                  aFile,
	"/schulkern.epochs.v1.CatalogImportService/DryRunCatalogImport":                 aFile,
	"/schulkern.epochs.v1.CoachService/ConfirmPlan":                                 aboutOne,
	"/schulkern.epochs.v1.CoachService/ReturnPlan":                                  aboutOne,
	"/schulkern.epochs.v1.CompletionService/DeleteTimeEntry":                        aState,
	"/schulkern.epochs.v1.CompletionService/RecordSelfModuleCompletion":             aState,
	"/schulkern.epochs.v1.CompletionService/SaveMyGoal":                             aboutOne,
	"/schulkern.epochs.v1.CompletionService/SavePlanReflection":                     aboutOne,
	"/schulkern.epochs.v1.CompletionService/SaveSelfReflection":                     aboutOne,
	"/schulkern.epochs.v1.CompletionService/SaveTimeEntry":                          aState,
	"/schulkern.epochs.v1.CompletionService/SetIndividualGoals":                     aboutOne,
	"/schulkern.epochs.v1.EnrolmentAdminService/AddToWaitlist":                      aPlace,
	"/schulkern.epochs.v1.EnrolmentAdminService/EnrolOverMaximum":                   aPlace,
	"/schulkern.epochs.v1.EnrolmentAdminService/MoveEnrolment":                      aboutOne,
	"/schulkern.epochs.v1.EpochCopyService/ChangeTakenAlong":                        aboutOne,
	"/schulkern.epochs.v1.EpochCopyService/UndoEpochCopy":                           aState,
	"/schulkern.epochs.v1.EvaluationService/NotifyParents":                          aboutOne,
	"/schulkern.epochs.v1.EvaluationService/SaveYearSummary":                        aboutOne,
	"/schulkern.epochs.v1.ModuleService/DeleteModule":                               aState,
	"/schulkern.epochs.v1.PlanService/ConvertTrial":                                 aboutOne,
	"/schulkern.epochs.v1.PlanService/DecideEnrolment":                              aboutOne,
	"/schulkern.epochs.v1.PlanService/SetAlternative":                               aboutOne,
	"/schulkern.epochs.v1.PlanService/SetGridUnlock":                                aboutOne,
	"/schulkern.epochs.v1.PlanTextService/SavePlanText":                             aboutOne,
	"/schulkern.epochs.v1.ReflectionCatalogService/SaveReflectionCatalog":           aSetting,
	"/schulkern.epochs.v1.SelfModuleService/ResubmitSelfModule":                     aboutOne,
	"/schulkern.epochs.v1.SurveyService/AnswerSurvey":                               aState,
	"/schulkern.epochs.v1.SurveyService/SaveSurveySettings":                         aSetting,
	"/schulkern.epochs.v1.SurveyService/SendSurveyReminder":                         aState,
	"/schulkern.health.v1.DiagnosisService/CheckDiagnosisDocument":                  aboutOne,
	"/schulkern.health.v1.DiagnosisService/DeleteDiagnosisDocument":                 aboutOne,
	"/schulkern.health.v1.DiagnosisService/OpenDiagnosisDocument":                   aboutOne,
	"/schulkern.health.v1.DiagnosisService/PrintDiagnoses":                          aClosedList,
	"/schulkern.health.v1.EmergencyListService/PrintEmergencyList":                  aClosedList,
	"/schulkern.health.v1.HealthService/AskForHealthConsent":                        aboutOne,
	"/schulkern.health.v1.HealthService/CloseSafetyFlag":                            aState,
	"/schulkern.health.v1.HealthService/OpenEmergencyCardInEmergency":               aboutOne,
	"/schulkern.health.v1.HealthService/SaveHealthData":                             aboutOne,
	"/schulkern.learning.v1.YearReportService/CloseYearReportReading":               aboutOne,
	"/schulkern.learning.v1.YearReportService/CorrectYearReport":                    aboutOne,
	"/schulkern.learning.v1.YearReportService/FinishYearReport":                     aboutOne,
	"/schulkern.learning.v1.YearReportService/HandOnYearReport":                     aboutOne,
	"/schulkern.learning.v1.YearReportService/MarkYearReportFeedback":               aboutOne,
	"/schulkern.learning.v1.YearReportService/RemindYearReportField":                aboutOne,
	"/schulkern.learning.v1.YearReportService/RemoveYearReportExtraField":           aboutOne,
	"/schulkern.learning.v1.YearReportService/ReopenYearReportReading":              aboutOne,
	"/schulkern.learning.v1.YearReportService/RequestYearReportPrint":               aState,
	"/schulkern.learning.v1.YearReportService/SaveYearReportExtraField":             aboutOne,
	"/schulkern.learning.v1.YearReportService/SaveYearReportField":                  aboutOne,
	"/schulkern.learning.v1.YearReportService/SaveYearReportNote":                   aboutOne,
	"/schulkern.learning.v1.YearReportService/SeeYearReportFacts":                   aboutOne,
	"/schulkern.learning.v1.YearReportService/SetYearReportWithdrawal":              aboutOne,
	"/schulkern.learning.v1.YearReportService/SwitchYearReportTemplate":             aboutOne,
	"/schulkern.learning.v1.YearReportService/TickYearReportNote":                   aboutOne,
	"/schulkern.learning.v1.YearReportTemplateService/AddYearReportSentences":       aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/ArchiveYearReportPart":        aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/DeleteYearReportTemplate":     aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/RestoreYearReportPart":        aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportBlock":          aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportReader":         aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportSection":        aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTemplate":       aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTextSuggestion": aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTimeline":       aSetting,
	"/schulkern.logins.v1.LoginServicesService/DeleteLoginService":                  aSetting,
	"/schulkern.logins.v1.LoginsService/RevealLogin":                                aboutOne,
	"/schulkern.meals.v1.MealImportService/ApplyMealImport":                         aFile,
	"/schulkern.meals.v1.MealImportService/DryRunMealImport":                        aFile,
	"/schulkern.meals.v1.MealService/ChangeMeals":                                   aboutOne,
	"/schulkern.meals.v1.MealService/ConfirmWeekdays":                               aboutOne,
	"/schulkern.meals.v1.MealService/SubscribeMeals":                                aboutOne,
	"/schulkern.meals.v1.StaffMealService/CancelStaffMeal":                          aboutOne,
	"/schulkern.safety.v1.AttendanceService/AnswerOpenPerson":                       theOffice,
	"/schulkern.safety.v1.AttendanceService/EndEvacuation":                          theOffice,
	"/schulkern.safety.v1.AttendanceService/TurnIntoEmergency":                      theOffice,
	"/schulkern.safety.v1.MissingCaseService/AnswerMissingCase":                     aboutOne,
	"/schulkern.schedules.v1.ScheduleService/ApproveScheduleChange":                 aboutOne,
	"/schulkern.schedules.v1.ScheduleService/RejectScheduleChange":                  aboutOne,
	"/schulkern.schedules.v1.ScheduleService/RequestScheduleChange":                 aboutOne,
	"/schulkern.schedules.v1.ScheduleService/WithdrawScheduleChange":                aboutOne,
	"/schulkern.weekplans.v1.WeekPlanService/RemoveOwnWeekPlanTask":                 aboutOne,
	"/schulkern.weekplans.v1.WeekPlanService/SaveOwnWeekPlanTask":                   aState,
	"/schulkern.weekplans.v1.WeekPlanService/SaveWeekPlanCell":                      aboutOne,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/RemoveWeekPlanPicture":         aSetting,
}

// The reasons of neverCarriedOut beside those of notCarriedOut. All but the first are sent, and their refusals are compared like answers.
const (
	noAllClear  = "it is not sent: nobody gets an all-clear for the site of a child kept from her, so the answer differs there by design (REQ-CUST-SAFE-012)"
	theOffice   = "only the office ends an alarm at a site where somebody kept from the caller may be, so it is refused to every role here"
	nothingGoes = "whoever a restriction names removes no entry he reads no use of, the same for every one (settings.ErrSomeoneElse)"
	aClosedList = "it is closed to whoever a restriction names, for every child (authz.JudgesEverybody)"
	aFile       = "it takes a file or a run of an import, which this school has none of"
	aYear       = "it prepares or takes back a school year that is not released, in a state this school does not have"
	aState      = "it needs a record in a state this school has none of"
	aPlace      = "no offering of this school is full: the places of an offering count everybody, a child kept from the caller too (places_taken)"
)
