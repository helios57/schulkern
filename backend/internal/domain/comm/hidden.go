package comm

import "github.com/helios57/schulkern/backend/internal/core/people"

// keptAway are the announcements and conferences for children whom a pickup restriction keeps from the reader alone (REQ-CUST-SAFE-012): a title, a
// day and a place for one child say where she is. One for others too stays in the lists; one that names the child in its group is refused to a
// command, so whoever edits it without seeing her never loses her.
var keptAway = []people.Hidden{{
	Table: "announcements",
	View: `EXISTS (SELECT 1 FROM public.announcement_students x WHERE x.announcement_id = {t}.announcement_id AND x.student_id = ANY({students}))
		AND NOT EXISTS (SELECT 1 FROM public.announcement_students x WHERE x.announcement_id = {t}.announcement_id AND x.student_id <> ALL({students}))`,
	Record: `EXISTS (SELECT 1 FROM public.announcement_audiences x WHERE x.announcement_id = {t}.announcement_id AND x.student_id = ANY({students}))`,
}, {
	Table: "conference_series",
	View: `EXISTS (SELECT 1 FROM public.conference_series_students x WHERE x.series_id = {t}.series_id AND x.student_id = ANY({students}))
		AND NOT EXISTS (SELECT 1 FROM public.conference_series_students x WHERE x.series_id = {t}.series_id AND x.student_id <> ALL({students}))`,
	Record: `{t}.audience_ids && {students}`,
}}
