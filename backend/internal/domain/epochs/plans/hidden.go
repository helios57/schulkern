package plans

import "github.com/helios57/schulkern/backend/internal/core/people"

// Hidden are the coaching appointments of children whom a pickup restriction keeps from the reader (REQ-CUST-SAFE-012): the appointment itself
// names none of them, its note may. One with other children stays in the lists without her; to change it is refused, so nobody is lost.
var Hidden = []people.Hidden{{
	Table: "coaching_appointments",
	View: `EXISTS (SELECT 1 FROM public.coaching_appointment_students x WHERE x.appointment_id = {t}.appointment_id AND x.student_id = ANY({students}))
		AND NOT EXISTS (SELECT 1 FROM public.coaching_appointment_students x WHERE x.appointment_id = {t}.appointment_id AND x.student_id <> ALL({students}))`,
	Record: `EXISTS (SELECT 1 FROM public.coaching_appointment_students x WHERE x.appointment_id = {t}.appointment_id AND x.student_id = ANY({students}))`,
}}
