package modules

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The follow-up of a changed Modulform or Art in the module's offerings (UJ-14.S33, E33, E36; REQ-CUST-ACAD-007, -039). An epoch
// that has ended stays as it was lived: its offerings keep their Modulform (module_offerings.kind), their weekly hours and the Art
// they showed. A change of the Modulform that takes weekly hours from confirmed plans is the soft rule WORKLOAD_LOSS (ADR-23).

// LivedKind is the SQL expression of the Modulform of an offering o of the module m: its own when one was chosen at the offering
// (kind_chosen) or its epoch ended and the module changed since, else the module's. Every query over offerings reads the kind through it.
const LivedKind = `coalesce(o.kind, m.kind)`

// NamesArt is the SQL condition that the Art t is the one the module m names: by its label, or the one with the built-in label.
const NamesArt = `(m.type_builtin AND t.label IS NULL OR coalesce(lower(t.label) = lower(m.type_label), false))`

// TakesOver is the SQL condition that the offering o takes the Art t over from its module m; an offering with a Modulform of its own
// (LivedKind) names its own and takes over none.
const TakesOver = `(o.kind IS NULL AND ` + NamesArt + `)`

// WarningWorkloadLoss is the soft rule of a Modulform without weekly hours while confirmed plans of an epoch that has not ended
// count the module's.
const WarningWorkloadLoss = "WORKLOAD_LOSS"

// KindHoursGone is the notice of that change to the students of these plans, their guardians and coaches: subject the reader's own
// account, related the module, Params.Before the title, Params.After "epochs<US>hours" ("2,3<US>1.5,2.0").
const KindHoursGone = "epochs.module_hours_gone"

const unit = "\x1f"

// keepThePast writes into the offerings of ended epochs what they showed before the module changes: the Modulform, and the Art they
// took over from the module (type_from_module: nobody chose it).
func keepThePast(ctx context.Context, tx pgx.Tx, today time.Time, moduleID string) error {
	_, err := tx.Exec(ctx, `
		UPDATE module_offerings o
		SET kind = `+LivedKind+`,
		    type_id = coalesce(o.type_id, (SELECT t.type_id FROM offering_types t WHERE t.grid_id = o.grid_id AND t.kind = `+LivedKind+` AND `+TakesOver+` LIMIT 1)),
		    type_from_module = o.type_from_module OR (o.kind IS NULL AND o.type_id IS NULL)
		FROM modules m, epochs e
		WHERE m.module_id = o.module_id AND e.epoch_id = o.epoch_id AND o.module_id = $1::uuid AND upper(e.active_period) <= $2::date`,
		moduleID, today.Format(time.DateOnly))
	return err
}

// loss is what confirmed plans lose when the module counts no weekly hours any more.
type loss struct {
	students      []string
	epochs, hours []string
}

// hoursLost finds the students whose confirmed plan of an epoch that has not ended counts weekly hours of the module: none for one that does
// not count in the evaluation, because its hours are in no total, and none in an offering with a Modulform of its own. The plans
// with an enrolment in it are held, so a coach who confirms one at the same moment comes before or after this change.
func hoursLost(ctx context.Context, tx pgx.Tx, today time.Time, moduleID string) (loss, error) {
	day := today.Format(time.DateOnly)
	if _, err := tx.Exec(ctx, `
		SELECT 1 FROM epoch_plans pl WHERE pl.plan_id IN (
		    SELECT en.plan_id FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
		    WHERE o.module_id = $1::uuid AND upper(e.active_period) > $2::date)
		ORDER BY pl.plan_id FOR SHARE`, moduleID, day); err != nil {
		return loss{}, err
	}
	var l loss
	err := tx.QueryRow(ctx, `
		SELECT coalesce(array_agg(DISTINCT pl.student_id::text), '{}'), coalesce(array_agg(DISTINCT e.number::text), '{}'),
		       coalesce(array_agg(DISTINCT o.workload_ws::text), '{}')
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
		JOIN modules m ON m.module_id = o.module_id AND NOT m.excluded_from_evaluation
		WHERE o.module_id = $1::uuid AND o.kind IS NULL AND upper(e.active_period) > $2::date AND pl.state = 'CONFIRMED'
		  AND en.status IN ('REQUESTED', 'CONFIRMED') AND NOT en.trial AND o.workload_ws IS NOT NULL`, moduleID, day).Scan(&l.students, &l.epochs, &l.hours)
	sort.Strings(l.students)
	slices.Sort(l.epochs)
	slices.Sort(l.hours)
	return l, err
}

// tell writes the audit row with the reason and tells each student of the loss, her guardians and her coach once.
func (l loss) tell(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, moduleID, title, reason string) error {
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.OfferingChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, RelatedID: moduleID, Field: title,
		Before: "hours=" + strings.Join(l.hours, ", "), After: "hours=", Reason: reason, Override: true}); err != nil {
		return err
	}
	told := map[string]bool{}
	for _, st := range l.students {
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), st)
		if err != nil {
			return err
		}
		for _, u := range circle {
			told[u] = true
		}
	}
	people := make([]string, 0, len(told))
	for u := range told {
		people = append(people, u)
	}
	sort.Strings(people)
	b := notify.NewBatch(p.UserID, now)
	for _, u := range people {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindHoursGone, SubjectKind: notify.SubjectAccount, SubjectID: u, RelatedID: moduleID,
			Params: notify.Params{Before: title, After: strings.Join(l.epochs, ",") + unit + strings.Join(l.hours, ",")}}, u); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// RegisterTopics names the topic of the neutral email of the notice (*Plan geändert*).
func RegisterTopics() { notify.RegisterTopic(KindHoursGone, i18n.NoticeTopicPlanChanged) }

// Renderers are the texts of the package's notices in the notification list.
func Renderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{KindHoursGone: {Render: func(l i18n.Locale, v notify.View) notify.Text {
		epochs, hours, _ := strings.Cut(v.Params.After, unit)
		hours = strings.ReplaceAll(strings.ReplaceAll(hours, ".0", ""), ",", " / ")
		if l != i18n.En {
			hours = strings.ReplaceAll(hours, ".", ",")
		}
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil), Link: "/",
			What: i18n.T(l, i18n.NoticeModuleHoursGone, map[string]string{"module": v.Params.Before, "epochs": strings.ReplaceAll(epochs, ",", ", "), "old": hours})}
	}}}
}
