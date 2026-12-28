package plans

import "github.com/helios57/schulkern/backend/internal/core/people"

// Hidden are the coaching appointments of children whom a pickup restriction keeps from the reader (REQ-CUST-SAFE-012): the appointment itself
// names none of them, its note may. One with other children stays in the lists without her; to change it is refused, so nobody is lost.
var Hidden = []people.Hidden{{
	Table: "coaching_appointments",
	View: `EXISTS (SELECT 1 FROM public.coaching_appointment_students x WHERE x.appointment_id = {t}.appointment_id AND x.student_id = ANY({students}))
		AND NOT EXISTS (SELECT 1 FROM public.coaching_appointment_students x WHERE x.appointment_id = {t}.appointment_id AND x.student_id <> ALL({students}))`,
	Record: `EXISTS (SELECT 1 FROM public.coaching_appointment_students x WHERE x.appointment_id = {t}.appointment_id AND x.student_id = ANY({students}))`,
}, {
	// An enrolment that came with a copy does not exist for the family before the coach confirms the plan (REQ-CUST-ACAD-104): not in a list, a warning, a
	// sum or an error. What an offering has left for others is asked of places_taken, which counts everybody.
	Table:  "enrolments",
	Unseen: `{t}.quiet AND EXISTS (SELECT 1 FROM public.epoch_plans x WHERE x.plan_id = {t}.plan_id AND student_family(x.student_id, {reader}, {day}))`,
}}
