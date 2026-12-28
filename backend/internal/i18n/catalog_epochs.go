package i18n

// The texts of the epochs feature's notices (slice 2A.6; PROFILES §3, "Changes and who is informed"):
// a teacher added to or removed from an offering, and an offering cancelled. Each takes {module}, the
// module's title; the list names who made the change.
const (
	NoticeTopicOfferings Key = "notice.topic.offerings"
	NoticeTeacherAdded   Key = "notice.teacher_added"
	NoticeTeacherRemoved Key = "notice.teacher_removed"
	// The only teacher of an offering she was added to, and the two teachers who swap their places in a
	// hand-over (slice 2D.8).
	NoticeTeacherAddedSole  Key = "notice.teacher_added_sole"
	NoticeTeacherLead       Key = "notice.teacher_lead"
	NoticeTeacherSecond     Key = "notice.teacher_second"
	NoticeOfferingCancelled Key = "notice.offering_cancelled"
	// A personal offering is released (slice 2B.4): {module}.
	NoticePersonalOffering Key = "notice.personal_offering"
	// The office made offerings for a teacher (slice 2A.7): {n} offerings, for a copy from Epoch {epoch}.
	NoticeOfferingCreated  Key = "notice.offering_created"
	NoticeOfferingsCreated Key = "notice.offerings_created"
	NoticeOfferingCopied   Key = "notice.offering_copied"
	NoticeOfferingsCopied  Key = "notice.offerings_copied"
	// The children a copy takes along, the copy taken back, who prepares epochs (issue #559).
	NoticeTakenAlong      Key = "notice.taken_along"
	NoticeTakenDropped    Key = "notice.taken_dropped"
	NoticeEpochCopyUndone Key = "notice.epoch_copy_undone"
	NoticePreparerNamed   Key = "notice.preparer_named"
	NoticePreparerRemoved Key = "notice.preparer_removed"
	// A catalog import made drafts for a teacher (slice 2E.4): {n} offerings to check and release.
	NoticeOfferingImported  Key = "notice.offering_imported"
	NoticeOfferingsImported Key = "notice.offerings_imported"
	// A time window that offerings use got another start or end (slice 2C.4; UJ-17.S27): {changes} lists
	// each window with its old and new times.
	NoticeTopicPlanChanged Key = "notice.topic.plan_changed"
	NoticeWindowChanged    Key = "notice.window_changed"
	// A module counts no weekly hours any more (UJ-14.E36): {module}, {epochs} ("2, 3") and {old}, the hours before.
	NoticeModuleHoursGone Key = "notice.module_hours_gone"
	// A released offering got another time, room or teachers (slice 2D.2; UJ-14.E12, UJ-17.S47): {module}, {changes}
	// lists each change as one of the NoticeChange texts ({old}, {new}), {note} the message in guillemets or empty.
	NoticeOfferingChanged Key = "notice.offering_changed"
	NoticeChangeTime      Key = "notice.change_time"
	NoticeChangeRoom      Key = "notice.change_room"
	NoticeChangeTeachers  Key = "notice.change_teachers"
	NoticeChangeKind      Key = "notice.change_kind"
	NoticeChangeHours     Key = "notice.change_hours"
	NoticeChangePriority  Key = "notice.change_priority"
	NoticeNoPriority      Key = "notice.no_priority"
	// The built-in name of a grade on its own, without an article (wish #441); GradeNamePrimary and GradeNameOS take {n}.
	GradeNamePlaygroup    Key = "grade.name.playgroup"
	GradeNameKindergarten Key = "grade.name.kindergarten"
	GradeNamePrimary      Key = "grade.name.primary"
	GradeNameOS           Key = "grade.name.os"
	GradeNameTenth        Key = "grade.name.tenth"
	NoticeNoTime          Key = "notice.no_time"
	NoticeNoRoom          Key = "notice.no_room"
	// The dates, the enrolment window or the closing week of an epoch with released offerings changed (slice
	// 2D.2; UJ-17.S55): {n} the epoch's number, {changes} the changed groups as NoticeEpoch texts ({old},
	// {new}), {note} as above.
	NoticeEpochChanged Key = "notice.epoch_changed"
	NoticeEpochDates   Key = "notice.epoch_dates"
	NoticeEpochEnrol   Key = "notice.epoch_enrol"
	NoticeEpochClosing Key = "notice.epoch_closing"
	// The enrolment window of an epoch opens (slice 2B.1; UJ-15.S24): the topic of the neutral email and
	// the notice, which takes {epoch} and {until}.
	NoticeTopicEnrolmentOpen Key = "notice.topic.enrolment_open"
	NoticeEnrolmentOpen      Key = "notice.enrolment_open"
	// The enrolment for the whole school year opens (slice 2D.21; UJ-17.S82): the topic of the neutral email and the notice;
	// it names no child and no module.
	NoticeTopicYearPlanning Key = "notice.topic.year_planning"
	NoticeYearPlanningOpen  Key = "notice.year_planning_open"
	// The result of the draw (slice 2B.5; UJ-02.S16): the topic and the notices to the student herself
	// ("Own") and to her guardians, which take {student}, {module} and, when she was moved, {alt}; the
	// coach is told of a student without a place.
	NoticeTopicDraw         Key = "notice.topic.draw"
	NoticeDrawConfirmedOwn  Key = "notice.draw_confirmed_own"
	NoticeDrawConfirmed     Key = "notice.draw_confirmed"
	NoticeDrawWaitlistedOwn Key = "notice.draw_waitlisted_own"
	NoticeDrawWaitlisted    Key = "notice.draw_waitlisted"
	NoticeDrawMovedOwn      Key = "notice.draw_moved_own"
	NoticeDrawMoved         Key = "notice.draw_moved"
	NoticeDrawUnplaced      Key = "notice.draw_unplaced"
	// A waitlist behind the grades with priority (wish #441): the sentence about the places, with one grade or several ({grades}), and
	// the one about her place, to the student herself ("Own") and to the others.
	NoticeDrawFirst     Key = "notice.draw_first"
	NoticeDrawFirstMany Key = "notice.draw_first_many"
	NoticeDrawListOwn   Key = "notice.draw_list_own"
	NoticeDrawList      Key = "notice.draw_list"
	// The office put a student over the maximum of an offering or on its waitlist (slice 2B.6;
	// UJ-17.S38, S39): the topic and the notices to the student herself ("Own") and to the others, which
	// take {student} and {module}.
	NoticeTopicStaffEnrolment Key = "notice.topic.staff_enrolment"
	NoticeStaffOverOwn        Key = "notice.staff_over_own"
	NoticeStaffOver           Key = "notice.staff_over"
	NoticeStaffWaitlistOwn    Key = "notice.staff_waitlist_own"
	NoticeStaffWaitlist       Key = "notice.staff_waitlist"
	NoticeStaffBehalfOwn      Key = "notice.staff_behalf_own"
	NoticeStaffBehalf         Key = "notice.staff_behalf"
	NoticeStaffBehalfWaitOwn  Key = "notice.staff_behalf_wait_own"
	NoticeStaffBehalfWait     Key = "notice.staff_behalf_wait"
	// NoticeStaffBehalfRequested*: staff asked for a place in an offering with a maximum before its draw (slice 2D.20).
	NoticeStaffBehalfRequestedOwn Key = "notice.staff_behalf_requested_own"
	NoticeStaffBehalfRequested    Key = "notice.staff_behalf_requested"
	// NoticeStaffBehalfRequestedClash*: the same when the time overlaps a choice she holds: {other}.
	NoticeStaffBehalfRequestedClashOwn Key = "notice.staff_behalf_requested_clash_own"
	NoticeStaffBehalfRequestedClash    Key = "notice.staff_behalf_requested_clash"
	NoticeStaffRemovedOwn              Key = "notice.staff_removed_own"
	NoticeStaffSwapped                 Key = "notice.staff_swapped"
	NoticeStaffSwappedOwn              Key = "notice.staff_swapped_own"
	// NoticeStaffSwappedWait*: the module that came waits for a decision (issue 434).
	NoticeStaffSwappedWait    Key = "notice.staff_swapped_wait"
	NoticeStaffSwappedWaitOwn Key = "notice.staff_swapped_wait_own"
	NoticeStaffRemoved        Key = "notice.staff_removed"
	NoticeStaffSubmittedOwn   Key = "notice.staff_submitted_own"
	NoticeStaffSubmitted      Key = "notice.staff_submitted"
	// A freed place went to the first waitlisted student (slice 2B.6): {student} and {module}.
	NoticePromotedOwn Key = "notice.promoted_own"
	NoticePromoted    Key = "notice.promoted"
	// A plan was submitted, or is a draft again because the student or a guardian changed it (slice
	// 2B.7; UJ-15.E5, UJ-13.S2), told to the coach: {student} and {epoch}.
	NoticeTopicPlan     Key = "notice.topic.plan"
	NoticePlanSubmitted Key = "notice.plan_submitted"
	NoticePlanReopened  Key = "notice.plan_reopened"
	// The coach confirmed or returned a plan, or changed its target band (slice 2C.1; UJ-16.S3, S4, E4),
	// told to the student and her guardians (and the coach when the school admin did it): {student},
	// {epoch}, for a returned plan {note}, for a band {before} and {after}.
	NoticePlanConfirmed Key = "notice.plan_confirmed"
	NoticePlanReturned  Key = "notice.plan_returned"
	// A confirmed plan with the coach's note: {student}, {epoch}, {note}.
	NoticePlanConfirmedNote Key = "notice.plan_confirmed_note"
	NoticePlanBand          Key = "notice.plan_band"
	NoticePlanBandOwn       Key = "notice.plan_band_individual"
	// NoticePlanBandFrom stands in place of {student} in the two: from which {epoch} the target holds.
	NoticePlanBandFrom Key = "notice.plan_band_from"
	// A pending enrolment was accepted, put on the waitlist or rejected (slice 2C.2; UJ-16.S7, S8, E3), told
	// to the student, her guardians and the coach: {student}, {module} and {note} (the comment in « », or empty).
	NoticeTopicEnrolmentDecision Key = "notice.topic.enrolment_decision"
	NoticeEnrolmentAccepted      Key = "notice.enrolment_accepted"
	NoticeEnrolmentWaitlisted    Key = "notice.enrolment_waitlisted"
	NoticeEnrolmentRejected      Key = "notice.enrolment_rejected"
	// The admin's reminder of a missing or draft plan, told to the student and her guardians, and to a coach
	// that submitted plans wait for (slice 2C.5; UJ-02.S5): {student}, {epoch}; {n}.
	NoticeTopicPlanReminder Key = "notice.topic.plan_reminder"
	NoticePlanReminderOwn   Key = "notice.plan_reminder_own"
	NoticePlanReminder      Key = "notice.plan_reminder"
	NoticePlansWaiting      Key = "notice.plans_waiting"
	// The two reminders of the coach (slice 2F.8; UJ-16.S47, S49): the trials nobody decided after the first week ({epoch},
	// {list}), and the plans not confirmed a week before the epoch ({epoch}, {date}, {n}, {list}; the One text for one plan);
	// the notices of a trial that staff enrolled definitively or removed ({actor}, {module}, {student}).
	NoticeTrialUndecided      Key = "notice.trial_undecided"
	NoticePlansUnconfirmed    Key = "notice.plans_unconfirmed"
	NoticePlansUnconfirmedOne Key = "notice.plans_unconfirmed_one"
	NoticeTrialEnrolledOwn    Key = "notice.trial_enrolled_own"
	NoticeTrialEnrolled       Key = "notice.trial_enrolled"
	NoticeTrialRemovedOwn     Key = "notice.trial_removed_own"
	NoticeTrialRemoved        Key = "notice.trial_removed"
	NoticeTrialBackOwn        Key = "notice.trial_back_own"
	NoticeTrialBack           Key = "notice.trial_back"
	// A self module was proposed or resubmitted (told to the coach) and approved or sent back for a revision (told
	// to the student, her guardians and the coach when the school admin decided; slice 2D.1; UJ-02.S3,
	// UJ-15.S23): {student}, {module} and {note} (the comment in « », or empty).
	NoticeTopicSelfModule Key = "notice.topic.self_module"
	NoticeSelfProposed    Key = "notice.self_proposed"
	NoticeSelfResubmitted Key = "notice.self_resubmitted"
	NoticeSelfApproved    Key = "notice.self_approved"
	NoticeSelfRevision    Key = "notice.self_revision"
	// Staff proposed or resubmitted on the student's behalf: {actor}, {student}, {module}.
	NoticeSelfProposedStaff    Key = "notice.self_proposed_staff"
	NoticeSelfResubmittedStaff Key = "notice.self_resubmitted_staff"
	// An offering with enrolments was cancelled (slice 2D.3; UJ-17.S40), told to the families of the enrolled
	// students and their coaches: {module}, {time} (as NoticeChangeTime shows a time) and {note}.
	NoticeOfferingCancelledPlan Key = "notice.offering_cancelled_plan"
	// The school admin moved a student into another offering (slice 2D.3; UJ-17.S37), told to the student herself
	// ("Own"), her guardians, her coach and the teachers of both offerings: {student}, {module} (the one she left),
	// {alt} (the one she is in now) and {note}.
	NoticeMovedOwn Key = "notice.moved_own"
	NoticeMoved    Key = "notice.moved"
	// NoticeSeriesRemoved tells that staff removed a student from a whole-year series from an epoch on (slice 2D.23).
	NoticeSeriesRemoved Key = "notice.series_removed"
	// The places and the changes of a whole-year series (slice 2D.24): an offering of a later epoch joined it ({module}, {student},
	// {epoch}, {time} as NoticeChangeTime shows a time), staff removed a student from one epoch ({actor}, {student}, {epoch}, {module},
	// {reason}), the mark was cleared or the series dissolved ({module}, {student}, {epochs}), an offering left it ({module}, {student},
	// {epochs}), and the same told to a teacher of the series ({module}, {n}).
	NoticeSeriesAdded         Key = "notice.series_added"
	NoticeSeriesEpochRemoved  Key = "notice.series_epoch_removed"
	NoticeSeriesLoosened      Key = "notice.series_loosened"
	NoticeSeriesLeft          Key = "notice.series_left"
	NoticeSeriesLoosenedStaff Key = "notice.series_loosened_staff"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func epochsCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicOfferings:    "Module",
			NoticeTeacherAdded:      "Du unterrichtest jetzt auch «{module}».",
			NoticeTeacherRemoved:    "Du unterrichtest «{module}» nicht mehr.",
			NoticeTeacherAddedSole:  "Du unterrichtest jetzt «{module}».",
			NoticeTeacherLead:       "Du bist jetzt die Lehrperson von «{module}», nicht mehr die zweite.",
			NoticeTeacherSecond:     "Du bist jetzt die zweite Lehrperson von «{module}».",
			NoticeOfferingCancelled: "Das Angebot «{module}» ist abgesagt.",
			NoticePersonalOffering:  "Ein persönliches Angebot ist freigegeben: «{module}».",
			NoticeOfferingCreated:   "1 Angebot für dich erstellt.",
			NoticeOfferingsCreated:  "{n} Angebote für dich erstellt.",
			NoticeOfferingCopied:    "1 Angebot aus Epoche {epoch} für dich kopiert.",
			NoticeOfferingsCopied:   "{n} Angebote aus Epoche {epoch} für dich kopiert.",
			NoticeTakenAlong:        "Einschreibungen deiner Coachees in der Kopie für Epoche {epoch}: {n} übernommen, {not} nicht übernommen.",
			NoticeTakenDropped:      "Bei der Freigabe von «{module}» nicht übernommene Einschreibungen deiner Coachees: {n}.",
			NoticeEpochCopyUndone:   "Die Kopie von Epoche {source} nach Epoche {epoch} ist zurückgenommen, ihre Entwürfe sind gelöscht.",
			NoticePreparerNamed:     "Du bereitest ab jetzt Epochen vor: Daten eintragen und Angebote kopieren.",
			NoticePreparerRemoved:   "Du bereitest keine Epochen mehr vor.",
			NoticeOfferingImported:  "1 Angebot für dich importiert. Bitte prüfen und freigeben.",
			NoticeOfferingsImported: "{n} Angebote für dich importiert. Bitte prüfen und freigeben.",
			NoticeTopicPlanChanged:  "Plan geändert",
			NoticeWindowChanged:     "Zeiten geändert: {changes}",
			NoticeModuleHoursGone:   "«{module}» zählt in Epoche {epochs} keine Wochenstunden mehr (bisher {old} WS). Der bestätigte Plan bleibt gültig.",
			NoticeOfferingChanged:   "«{module}» wurde geändert: {changes}{note}",
			NoticeChangeTime:        "Zeit {old} → {new}",
			NoticeChangeRoom:        "Raum {old} → {new}",
			NoticeChangeKind:        "Modulform «{old}» → «{new}»", NoticeChangeHours: "Wochenstunden {old} → {new}",
			NoticeChangeTeachers:               "Lehrperson {old} → {new}",
			NoticeNoTime:                       "ohne feste Zeit",
			NoticeNoRoom:                       "kein Raum",
			NoticeEpochChanged:                 "Epoche {n}: {changes}{note}",
			NoticeEpochDates:                   "Daten {old} → {new}",
			NoticeEpochEnrol:                   "Einschreibung {old} → {new}",
			NoticeEpochClosing:                 "Abschlusswoche {old} → {new}",
			NoticeTopicEnrolmentOpen:           "Einschreibung offen",
			NoticeEnrolmentOpen:                "Die Einschreibung für Epoche {epoch} ist offen bis {until}.",
			NoticeTopicYearPlanning:            "Einschreibung offen",
			NoticeYearPlanningOpen:             "Einschreibung für das ganze Schuljahr offen",
			NoticeTopicDraw:                    "Ergebnis der Ziehung",
			NoticeDrawConfirmedOwn:             "Du hast bei der Ziehung einen Platz in «{module}» bekommen.",
			NoticeDrawConfirmed:                "{student} hat bei der Ziehung einen Platz in «{module}» bekommen.",
			NoticeDrawWaitlistedOwn:            "Du bist bei der Ziehung auf der Warteliste von «{module}».",
			NoticeDrawWaitlisted:               "{student} ist bei der Ziehung auf der Warteliste von «{module}».",
			NoticeDrawMovedOwn:                 "Du bist bei der Ziehung auf der Warteliste von «{module}» und stattdessen in «{alt}» eingeschrieben.",
			NoticeDrawMoved:                    "{student} ist bei der Ziehung auf der Warteliste von «{module}» und stattdessen in «{alt}» eingeschrieben.",
			NoticeDrawUnplaced:                 "{student} hat bei der Ziehung keinen Platz in «{module}» bekommen und keinen Ersatz.",
			NoticeDrawFirst:                    "Die Plätze gingen zuerst an die Klassenstufe {grades}.",
			NoticeDrawFirstMany:                "Die Plätze gingen zuerst an die Klassenstufen {grades}.",
			NoticeDrawListOwn:                  "Du bist auf der Warteliste.",
			NoticeDrawList:                     "{student} ist auf der Warteliste.",
			NoticeChangePriority:               "Vortritt für Klassenstufen: {old} → {new}",
			NoticeNoPriority:                   "niemand",
			GradeNamePlaygroup:                 "Spielgruppe",
			GradeNameKindergarten:              "Kindergarten",
			GradeNamePrimary:                   "{n}. Klasse",
			GradeNameOS:                        "OS {n}",
			GradeNameTenth:                     "10. Schuljahr",
			NoticeTopicStaffEnrolment:          "Einschreibung durch die Schule",
			NoticeStaffOverOwn:                 "Du bist über das Maximum in «{module}» eingeschrieben worden.",
			NoticeStaffOver:                    "{student} ist über das Maximum in «{module}» eingeschrieben worden.",
			NoticeStaffWaitlistOwn:             "Du bist auf die Warteliste von «{module}» gesetzt worden.",
			NoticeStaffWaitlist:                "{student} ist auf die Warteliste von «{module}» gesetzt worden.",
			NoticeStaffBehalfOwn:               "{actor} hat dich in «{module}» eingeschrieben.",
			NoticeStaffBehalf:                  "{actor} hat {student} in «{module}» eingeschrieben.",
			NoticeStaffBehalfWaitOwn:           "{actor} hat dich in «{module}» eingeschrieben. Die Einschreibung wartet auf Entscheid.",
			NoticeStaffBehalfWait:              "{actor} hat {student} in «{module}» eingeschrieben. Die Einschreibung wartet auf Entscheid.",
			NoticeStaffBehalfRequestedOwn:      "{actor} hat dich für einen Platz in «{module}» angemeldet. Die Plätze werden bei der Ziehung vergeben.",
			NoticeStaffBehalfRequested:         "{actor} hat {student} für einen Platz in «{module}» angemeldet. Die Plätze werden bei der Ziehung vergeben.",
			NoticeStaffBehalfRequestedClashOwn: "{actor} hat dich für einen Platz in «{module}» angemeldet. Die Plätze werden bei der Ziehung vergeben. Die Zeit überschneidet sich mit «{other}».",
			NoticeStaffBehalfRequestedClash:    "{actor} hat {student} für einen Platz in «{module}» angemeldet. Die Plätze werden bei der Ziehung vergeben. Die Zeit überschneidet sich mit «{other}».",
			NoticeStaffRemovedOwn:              "{actor} hat dich aus «{module}» abgemeldet.",
			NoticeStaffSwapped:                 "{actor} hat im bestätigten Plan von {student} «{other}» durch «{module}» ersetzt.",
			NoticeStaffSwappedOwn:              "{actor} hat in deinem bestätigten Plan «{other}» durch «{module}» ersetzt.",
			NoticeStaffSwappedWait:             "{actor} hat im bestätigten Plan von {student} «{other}» durch «{module}» ersetzt. «{module}» wartet noch auf Entscheid.",
			NoticeStaffSwappedWaitOwn:          "{actor} hat in deinem bestätigten Plan «{other}» durch «{module}» ersetzt. «{module}» wartet noch auf Entscheid.",
			NoticeStaffRemoved:                 "{actor} hat {student} aus «{module}» abgemeldet.",
			NoticeStaffSubmittedOwn:            "{actor} hat deinen Plan für Epoche {epoch} eingereicht.",
			NoticeStaffSubmitted:               "{actor} hat den Plan von {student} für Epoche {epoch} eingereicht.",
			NoticePromotedOwn:                  "Du bist von der Warteliste in «{module}» nachgerückt.",
			NoticePromoted:                     "{student} ist von der Warteliste in «{module}» nachgerückt.",
			NoticeTopicPlan:                    "Epochenplan",
			NoticePlanSubmitted:                "{student} hat den Plan für Epoche {epoch} eingereicht.",
			NoticePlanReopened:                 "Der Plan von {student} für Epoche {epoch} ist wieder ein Entwurf, weil er geändert wurde.",
			NoticePlanConfirmed:                "Plan bestätigt: {student}, Epoche {epoch}.",
			NoticePlanReturned:                 "Plan zurückgegeben: {student}, Epoche {epoch}. «{note}»",
			NoticePlanConfirmedNote:            "Plan bestätigt: {student}, Epoche {epoch}. «{note}»",
			NoticePlanBand:                     "Ziel von {student}: {before} → {after} WS.",
			NoticePlanBandOwn:                  "Ziel von {student}: {before} → {after} WS (eigene Vorgabe).",
			NoticePlanBandFrom:                 "{student} ab Epoche {epoch}",
			NoticeTopicPlanReminder:            "Erinnerung zum Epochenplan",
			NoticePlanReminderOwn:              "Dein Plan für Epoche {epoch} fehlt noch oder ist ein Entwurf. Bitte reiche ihn ein, damit der Coach ihn bestätigen kann.",
			NoticePlanReminder:                 "Der Plan von {student} für Epoche {epoch} fehlt noch oder ist ein Entwurf. Bitte reicht ihn ein, damit der Coach ihn bestätigen kann.",
			NoticePlansWaiting:                 "Pläne für Epoche {epoch} warten auf dich, zum Einschreiben oder Bestätigen: {n}.",
			NoticeTrialUndecided:               "Schnuppern ohne Entscheid nach der ersten Woche von Epoche {epoch}: {list}",
			NoticePlansUnconfirmed:             "Epoche {epoch} beginnt am {date}. Noch nicht bestätigt: {n} Pläne ({list}).",
			NoticePlansUnconfirmedOne:          "Epoche {epoch} beginnt am {date}. Noch nicht bestätigt: 1 Plan ({list}).",
			NoticeTrialEnrolledOwn:             "{actor} hat dich in «{module}» definitiv eingeschrieben.",
			NoticeTrialEnrolled:                "{actor} hat {student} in «{module}» definitiv eingeschrieben.",
			NoticeTrialRemovedOwn:              "{actor} hat dich aus «{module}» ausgeschrieben.",
			NoticeTrialRemoved:                 "{actor} hat {student} aus «{module}» ausgeschrieben.",
			NoticeTrialBackOwn:                 "{actor} hat dein Schnuppern in «{module}» wieder eingetragen.",
			NoticeTrialBack:                    "{actor} hat das Schnuppern von {student} in «{module}» wieder eingetragen.",
			NoticeTopicEnrolmentDecision:       "Einschreibung",
			NoticeEnrolmentAccepted:            "Einschreibung angenommen: {student} in «{module}».{note}",
			NoticeEnrolmentWaitlisted:          "Einschreibung angenommen, {student} ist auf der Warteliste von «{module}».{note}",
			NoticeEnrolmentRejected:            "Einschreibung zurückgewiesen: {student} in «{module}».{note}",
			NoticeTopicSelfModule:              "Selbstmodul",
			NoticeSelfProposed:                 "{student} schlägt das Selbstmodul «{module}» vor.",
			NoticeSelfResubmitted:              "{student} hat das Selbstmodul «{module}» überarbeitet und neu eingereicht.",
			NoticeSelfApproved:                 "Selbstmodul angenommen: {student}, «{module}».{note}",
			NoticeSelfRevision:                 "Überarbeitung verlangt: {student}, Selbstmodul «{module}».{note}",
			NoticeSelfProposedStaff:            "{actor} hat für {student} das Selbstmodul «{module}» vorgeschlagen.",
			NoticeSelfResubmittedStaff:         "{actor} hat für {student} das Selbstmodul «{module}» überarbeitet und neu eingereicht.",
			NoticeOfferingCancelledPlan:        "«{module}» ({time}) ist abgesagt. Das Zeitfenster ist im Plan wieder frei.{note}",
			NoticeMovedOwn:                     "Du bist von «{module}» nach «{alt}» verschoben worden.{note}",
			NoticeMoved:                        "{student} ist von «{module}» nach «{alt}» verschoben worden.{note}",
			NoticeSeriesRemoved:                "{actor} hat {student} ab Epoche {epoch} von «{module}» abgemeldet: {reason}",
			NoticeSeriesAdded:                  "«{module}» geht weiter: {student} ist auch in Epoche {epoch} eingeschrieben ({time}).",
			NoticeSeriesEpochRemoved:           "{actor} hat {student} für Epoche {epoch} von «{module}» abgemeldet: {reason}",
			NoticeSeriesLoosened:               "«{module}» gilt nicht mehr nur für alle Epochen: {student} bleibt in Epoche {epochs} eingeschrieben und kann einzelne Epochen entfernen.",
			NoticeSeriesLeft:                   "Epoche {epochs} gehört nicht mehr zur Reihe «{module}»: {student} bleibt eingeschrieben und kann sie entfernen.",
			NoticeSeriesLoosenedStaff:          "«{module}» gilt nicht mehr nur für alle Epochen: {n} eingeschriebene Personen bleiben eingeschrieben und können einzelne Epochen entfernen.",
		},
		FrCH: {
			NoticeTopicOfferings:    "Modules",
			NoticeTeacherAdded:      "Tu enseignes maintenant aussi « {module} ».",
			NoticeTeacherRemoved:    "Tu n'enseignes plus « {module} ».",
			NoticeTeacherAddedSole:  "Tu enseignes maintenant « {module} ».",
			NoticeTeacherLead:       "Tu es maintenant l'enseignant·e responsable de « {module} », plus le ou la deuxième.",
			NoticeTeacherSecond:     "Tu es maintenant le ou la deuxième enseignant·e de « {module} ».",
			NoticeOfferingCancelled: "L'offre « {module} » est annulée.",
			NoticePersonalOffering:  "Une offre personnelle est publiée : « {module} ».",
			NoticeOfferingCreated:   "1 offre créée pour toi.",
			NoticeOfferingsCreated:  "{n} offres créées pour toi.",
			NoticeOfferingCopied:    "1 offre copiée pour toi depuis l'époque {epoch}.",
			NoticeOfferingsCopied:   "{n} offres copiées pour toi depuis l'époque {epoch}.",
			NoticeTakenAlong:        "Inscriptions des élèves que tu accompagnes dans la copie pour l'époque {epoch} : {n} reprises, {not} non reprises.",
			NoticeTakenDropped:      "Inscriptions des élèves que tu accompagnes non reprises à la publication de « {module} » : {n}.",
			NoticeEpochCopyUndone:   "La copie de l'époque {source} vers l'époque {epoch} est annulée, ses brouillons sont supprimés.",
			NoticePreparerNamed:     "Tu prépares désormais des époques : saisir les dates et copier les offres.",
			NoticePreparerRemoved:   "Tu ne prépares plus d'époques.",
			NoticeOfferingImported:  "1 offre importée pour toi. Merci de la vérifier et de la publier.",
			NoticeOfferingsImported: "{n} offres importées pour toi. Merci de les vérifier et de les publier.",
			NoticeTopicPlanChanged:  "Plan modifié",
			NoticeWindowChanged:     "Horaires modifiés : {changes}",
			NoticeModuleHoursGone:   "« {module} » ne compte plus d'heures hebdomadaires dans l'époque {epochs} (jusqu'ici {old} HS). Le plan confirmé reste valable.",
			NoticeOfferingChanged:   "« {module} » a été modifiée : {changes}{note}",
			NoticeChangeTime:        "horaire {old} → {new}",
			NoticeChangeRoom:        "salle {old} → {new}",
			NoticeChangeKind:        "forme du module « {old} » → « {new} »", NoticeChangeHours: "heures hebdomadaires {old} → {new}",
			NoticeChangeTeachers:               "enseignant·e {old} → {new}",
			NoticeNoTime:                       "sans horaire fixe",
			NoticeNoRoom:                       "pas de salle",
			NoticeEpochChanged:                 "Époque {n} : {changes}{note}",
			NoticeEpochDates:                   "dates {old} → {new}",
			NoticeEpochEnrol:                   "inscription {old} → {new}",
			NoticeEpochClosing:                 "semaine de clôture {old} → {new}",
			NoticeTopicEnrolmentOpen:           "Inscription ouverte",
			NoticeEnrolmentOpen:                "L'inscription pour l'époque {epoch} est ouverte jusqu'au {until}.",
			NoticeTopicYearPlanning:            "Inscription ouverte",
			NoticeYearPlanningOpen:             "Inscription ouverte pour toute l'année scolaire",
			NoticeTopicDraw:                    "Résultat du tirage",
			NoticeDrawConfirmedOwn:             "Tu as obtenu une place dans « {module} » lors du tirage.",
			NoticeDrawConfirmed:                "{student} a obtenu une place dans « {module} » lors du tirage.",
			NoticeDrawWaitlistedOwn:            "Tu es sur la liste d'attente de « {module} » après le tirage.",
			NoticeDrawWaitlisted:               "{student} est sur la liste d'attente de « {module} » après le tirage.",
			NoticeDrawMovedOwn:                 "Tu es sur la liste d'attente de « {module} » et inscrit à « {alt} » à la place.",
			NoticeDrawMoved:                    "{student} est sur la liste d'attente de « {module} » et inscrit à « {alt} » à la place.",
			NoticeDrawUnplaced:                 "{student} n'a pas obtenu de place dans « {module} » lors du tirage et n'a pas de remplacement.",
			NoticeDrawFirst:                    "Les places sont allées d'abord au degré {grades}.",
			NoticeDrawFirstMany:                "Les places sont allées d'abord aux degrés {grades}.",
			NoticeDrawListOwn:                  "Tu es sur la liste d'attente.",
			NoticeDrawList:                     "{student} est sur la liste d'attente.",
			NoticeChangePriority:               "priorité par degré : {old} → {new}",
			NoticeNoPriority:                   "personne",
			GradeNamePlaygroup:                 "Groupe de jeu",
			GradeNameKindergarten:              "École enfantine",
			GradeNamePrimary:                   "{n}e classe",
			GradeNameOS:                        "CO {n}",
			GradeNameTenth:                     "10e année",
			NoticeTopicStaffEnrolment:          "Inscription par l'école",
			NoticeStaffOverOwn:                 "Tu as été inscrit à « {module} » au-delà du maximum.",
			NoticeStaffOver:                    "{student} a été inscrit à « {module} » au-delà du maximum.",
			NoticeStaffWaitlistOwn:             "Tu as été mis sur la liste d'attente de « {module} ».",
			NoticeStaffWaitlist:                "{student} a été mis sur la liste d'attente de « {module} ».",
			NoticeStaffBehalfOwn:               "{actor} t'a inscrit à « {module} ».",
			NoticeStaffBehalf:                  "{actor} a inscrit {student} à « {module} ».",
			NoticeStaffBehalfWaitOwn:           "{actor} t'a inscrit à « {module} ». L'inscription attend une décision.",
			NoticeStaffBehalfWait:              "{actor} a inscrit {student} à « {module} ». L'inscription attend une décision.",
			NoticeStaffBehalfRequestedOwn:      "{actor} a demandé une place pour toi à « {module} ». Les places sont attribuées au tirage.",
			NoticeStaffBehalfRequested:         "{actor} a demandé une place pour {student} à « {module} ». Les places sont attribuées au tirage.",
			NoticeStaffBehalfRequestedClashOwn: "{actor} a demandé une place pour toi à « {module} ». Les places sont attribuées au tirage. L'horaire chevauche « {other} ».",
			NoticeStaffBehalfRequestedClash:    "{actor} a demandé une place pour {student} à « {module} ». Les places sont attribuées au tirage. L'horaire chevauche « {other} ».",
			NoticeStaffRemovedOwn:              "{actor} t'a désinscrit de « {module} ».",
			NoticeStaffSwapped:                 "{actor} a remplacé « {other} » par « {module} » dans le plan confirmé de {student}.",
			NoticeStaffSwappedOwn:              "{actor} a remplacé « {other} » par « {module} » dans ton plan confirmé.",
			NoticeStaffSwappedWait:             "{actor} a remplacé « {other} » par « {module} » dans le plan confirmé de {student}. « {module} » attend encore une décision.",
			NoticeStaffSwappedWaitOwn:          "{actor} a remplacé « {other} » par « {module} » dans ton plan confirmé. « {module} » attend encore une décision.",
			NoticeStaffRemoved:                 "{actor} a désinscrit {student} de « {module} ».",
			NoticeStaffSubmittedOwn:            "{actor} a envoyé ton plan de l'époque {epoch}.",
			NoticeStaffSubmitted:               "{actor} a envoyé le plan de {student} pour l'époque {epoch}.",
			NoticePromotedOwn:                  "Tu as obtenu une place dans « {module} » depuis la liste d'attente.",
			NoticePromoted:                     "{student} a obtenu une place dans « {module} » depuis la liste d'attente.",
			NoticeTopicPlan:                    "Plan d'époque",
			NoticePlanSubmitted:                "{student} a soumis le plan pour l'époque {epoch}.",
			NoticePlanReopened:                 "Le plan de {student} pour l'époque {epoch} est de nouveau un brouillon, car il a été modifié.",
			NoticePlanConfirmed:                "Plan confirmé : {student}, époque {epoch}.",
			NoticePlanReturned:                 "Plan renvoyé : {student}, époque {epoch}. « {note} »",
			NoticePlanConfirmedNote:            "Plan confirmé : {student}, époque {epoch}. « {note} »",
			NoticePlanBand:                     "Objectif de {student} : {before} → {after} HS.",
			NoticePlanBandOwn:                  "Objectif de {student} : {before} → {after} HS (cible individuelle).",
			NoticePlanBandFrom:                 "{student} dès l'époque {epoch}",
			NoticeTopicPlanReminder:            "Rappel du plan d'époque",
			NoticePlanReminderOwn:              "Ton plan pour l'époque {epoch} manque encore ou n'est qu'un brouillon. Merci de le soumettre, afin que le coach puisse le confirmer.",
			NoticePlanReminder:                 "Le plan de {student} pour l'époque {epoch} manque encore ou n'est qu'un brouillon. Merci de le soumettre, afin que le coach puisse le confirmer.",
			NoticePlansWaiting:                 "Des plans pour l'époque {epoch} t'attendent, à remplir ou à confirmer : {n}.",
			NoticeTrialUndecided:               "Essai sans décision après la première semaine de l'époque {epoch} : {list}",
			NoticePlansUnconfirmed:             "L'époque {epoch} commence le {date}. Pas encore confirmés : {n} plans ({list}).",
			NoticePlansUnconfirmedOne:          "L'époque {epoch} commence le {date}. Pas encore confirmé : 1 plan ({list}).",
			NoticeTrialEnrolledOwn:             "{actor} t'a inscrit définitivement à « {module} ».",
			NoticeTrialEnrolled:                "{actor} a inscrit {student} définitivement à « {module} ».",
			NoticeTrialRemovedOwn:              "{actor} t'a désinscrit de « {module} ».",
			NoticeTrialRemoved:                 "{actor} a désinscrit {student} de « {module} ».",
			NoticeTrialBackOwn:                 "{actor} a rétabli ton essai dans « {module} ».",
			NoticeTrialBack:                    "{actor} a rétabli l'essai de {student} dans « {module} ».",
			NoticeTopicEnrolmentDecision:       "Inscription",
			NoticeEnrolmentAccepted:            "Inscription acceptée : {student} dans « {module} ».{note}",
			NoticeEnrolmentWaitlisted:          "Inscription acceptée, {student} est sur la liste d'attente de « {module} ».{note}",
			NoticeEnrolmentRejected:            "Inscription refusée : {student} dans « {module} ».{note}",
			NoticeTopicSelfModule:              "Module personnel",
			NoticeSelfProposed:                 "{student} propose le module personnel « {module} ».",
			NoticeSelfResubmitted:              "{student} a remanié et soumis à nouveau le module personnel « {module} ».",
			NoticeSelfApproved:                 "Module personnel accepté : {student}, « {module} ».{note}",
			NoticeSelfRevision:                 "Remaniement demandé : {student}, module personnel « {module} ».{note}",
			NoticeSelfProposedStaff:            "{actor} a proposé pour {student} le module personnel « {module} ».",
			NoticeSelfResubmittedStaff:         "{actor} a remanié pour {student} le module personnel « {module} » et l'a soumis à nouveau.",
			NoticeOfferingCancelledPlan:        "« {module} » ({time}) est annulé. La plage horaire est de nouveau libre dans le plan.{note}",
			NoticeMovedOwn:                     "Tu as été déplacé·e de « {module} » vers « {alt} ».{note}",
			NoticeMoved:                        "{student} a été déplacé·e de « {module} » vers « {alt} ».{note}",
			NoticeSeriesRemoved:                "{actor} a désinscrit {student} à partir de l'époque {epoch} de « {module} » : {reason}",
			NoticeSeriesAdded:                  "« {module} » continue : {student} est aussi inscrit(e) à l'époque {epoch} ({time}).",
			NoticeSeriesEpochRemoved:           "{actor} a désinscrit {student} de l'époque {epoch} de « {module} » : {reason}",
			NoticeSeriesLoosened:               "« {module} » n'est plus réservé à toutes les époques : {student} reste inscrit(e) à l'époque {epochs} et peut retirer des époques une à une.",
			NoticeSeriesLeft:                   "L'époque {epochs} ne fait plus partie de la série « {module} » : {student} reste inscrit(e) et peut la retirer.",
			NoticeSeriesLoosenedStaff:          "« {module} » n'est plus réservé à toutes les époques : {n} personnes inscrites restent inscrites et peuvent retirer des époques une à une.",
		},
		ItCH: {
			NoticeTopicOfferings:    "Moduli",
			NoticeTeacherAdded:      "Ora insegni anche «{module}».",
			NoticeTeacherRemoved:    "Non insegni più «{module}».",
			NoticeTeacherAddedSole:  "Ora insegni «{module}».",
			NoticeTeacherLead:       "Ora sei il o la docente responsabile di «{module}», non più il o la secondo/a.",
			NoticeTeacherSecond:     "Ora sei il o la secondo/a docente di «{module}».",
			NoticeOfferingCancelled: "L'offerta «{module}» è annullata.",
			NoticePersonalOffering:  "Un'offerta personale è pubblicata: «{module}».",
			NoticeOfferingCreated:   "1 offerta creata per te.",
			NoticeOfferingsCreated:  "{n} offerte create per te.",
			NoticeOfferingCopied:    "1 offerta copiata per te dall'epoca {epoch}.",
			NoticeOfferingsCopied:   "{n} offerte copiate per te dall'epoca {epoch}.",
			NoticeTakenAlong:        "Iscrizioni degli allievi che accompagni nella copia per l'epoca {epoch}: {n} riprese, {not} non riprese.",
			NoticeTakenDropped:      "Iscrizioni degli allievi che accompagni non riprese alla pubblicazione di «{module}»: {n}.",
			NoticeEpochCopyUndone:   "La copia dall'epoca {source} all'epoca {epoch} è annullata, le sue bozze sono eliminate.",
			NoticePreparerNamed:     "Da ora prepari le epoche: inserire le date e copiare le offerte.",
			NoticePreparerRemoved:   "Non prepari più le epoche.",
			NoticeOfferingImported:  "1 offerta importata per te. Controllala e pubblicala, per favore.",
			NoticeOfferingsImported: "{n} offerte importate per te. Controllale e pubblicale, per favore.",
			NoticeTopicPlanChanged:  "Piano modificato",
			NoticeWindowChanged:     "Orari modificati: {changes}",
			NoticeModuleHoursGone:   "«{module}» non conta più ore settimanali nell'epoca {epochs} (finora {old} OS). Il piano confermato resta valido.",
			NoticeOfferingChanged:   "«{module}» è stata modificata: {changes}{note}",
			NoticeChangeTime:        "orario {old} → {new}",
			NoticeChangeRoom:        "aula {old} → {new}",
			NoticeChangeKind:        "forma del modulo «{old}» → «{new}»", NoticeChangeHours: "ore settimanali {old} → {new}",
			NoticeChangeTeachers:               "docente {old} → {new}",
			NoticeNoTime:                       "senza orario fisso",
			NoticeNoRoom:                       "nessuna aula",
			NoticeEpochChanged:                 "Epoca {n}: {changes}{note}",
			NoticeEpochDates:                   "date {old} → {new}",
			NoticeEpochEnrol:                   "iscrizione {old} → {new}",
			NoticeEpochClosing:                 "settimana di chiusura {old} → {new}",
			NoticeTopicEnrolmentOpen:           "Iscrizione aperta",
			NoticeEnrolmentOpen:                "L'iscrizione all'epoca {epoch} è aperta fino al {until}.",
			NoticeTopicYearPlanning:            "Iscrizione aperta",
			NoticeYearPlanningOpen:             "Iscrizione aperta per l'intero anno scolastico",
			NoticeTopicDraw:                    "Risultato del sorteggio",
			NoticeDrawConfirmedOwn:             "Hai ottenuto un posto in «{module}» al sorteggio.",
			NoticeDrawConfirmed:                "{student} ha ottenuto un posto in «{module}» al sorteggio.",
			NoticeDrawWaitlistedOwn:            "Sei in lista d'attesa per «{module}» dopo il sorteggio.",
			NoticeDrawWaitlisted:               "{student} è in lista d'attesa per «{module}» dopo il sorteggio.",
			NoticeDrawMovedOwn:                 "Sei in lista d'attesa per «{module}» e iscritto a «{alt}» al suo posto.",
			NoticeDrawMoved:                    "{student} è in lista d'attesa per «{module}» e iscritto a «{alt}» al suo posto.",
			NoticeDrawUnplaced:                 "{student} non ha ottenuto un posto in «{module}» al sorteggio e non ha un sostituto.",
			NoticeDrawFirst:                    "I posti sono andati prima alla classe {grades}.",
			NoticeDrawFirstMany:                "I posti sono andati prima alle classi {grades}.",
			NoticeDrawListOwn:                  "Sei in lista d'attesa.",
			NoticeDrawList:                     "{student} è in lista d'attesa.",
			NoticeChangePriority:               "precedenza per classe: {old} → {new}",
			NoticeNoPriority:                   "nessuno",
			GradeNamePlaygroup:                 "Gruppo di gioco",
			GradeNameKindergarten:              "Scuola dell'infanzia",
			GradeNamePrimary:                   "{n}a classe",
			GradeNameOS:                        "SM {n}",
			GradeNameTenth:                     "10° anno",
			NoticeTopicStaffEnrolment:          "Iscrizione da parte della scuola",
			NoticeStaffOverOwn:                 "Sei stato iscritto a «{module}» oltre il massimo.",
			NoticeStaffOver:                    "{student} è stato iscritto a «{module}» oltre il massimo.",
			NoticeStaffWaitlistOwn:             "Sei stato messo in lista d'attesa per «{module}».",
			NoticeStaffWaitlist:                "{student} è stato messo in lista d'attesa per «{module}».",
			NoticeStaffBehalfOwn:               "{actor} ti ha iscritto a «{module}».",
			NoticeStaffBehalf:                  "{actor} ha iscritto {student} a «{module}».",
			NoticeStaffBehalfWaitOwn:           "{actor} ti ha iscritto a «{module}». L'iscrizione attende una decisione.",
			NoticeStaffBehalfWait:              "{actor} ha iscritto {student} a «{module}». L'iscrizione attende una decisione.",
			NoticeStaffBehalfRequestedOwn:      "{actor} ha richiesto un posto per te in «{module}». I posti vengono assegnati con il sorteggio.",
			NoticeStaffBehalfRequested:         "{actor} ha richiesto un posto per {student} in «{module}». I posti vengono assegnati con il sorteggio.",
			NoticeStaffBehalfRequestedClashOwn: "{actor} ha richiesto un posto per te in «{module}». I posti vengono assegnati con il sorteggio. L'orario si sovrappone a «{other}».",
			NoticeStaffBehalfRequestedClash:    "{actor} ha richiesto un posto per {student} in «{module}». I posti vengono assegnati con il sorteggio. L'orario si sovrappone a «{other}».",
			NoticeStaffRemovedOwn:              "{actor} ti ha cancellato da «{module}».",
			NoticeStaffSwapped:                 "{actor} ha sostituito «{other}» con «{module}» nel piano confermato di {student}.",
			NoticeStaffSwappedOwn:              "{actor} ha sostituito «{other}» con «{module}» nel tuo piano confermato.",
			NoticeStaffSwappedWait:             "{actor} ha sostituito «{other}» con «{module}» nel piano confermato di {student}. «{module}» attende ancora una decisione.",
			NoticeStaffSwappedWaitOwn:          "{actor} ha sostituito «{other}» con «{module}» nel tuo piano confermato. «{module}» attende ancora una decisione.",
			NoticeStaffRemoved:                 "{actor} ha cancellato {student} da «{module}».",
			NoticeStaffSubmittedOwn:            "{actor} ha inviato il tuo piano dell'epoca {epoch}.",
			NoticeStaffSubmitted:               "{actor} ha inviato il piano di {student} per l'epoca {epoch}.",
			NoticePromotedOwn:                  "Hai ottenuto un posto in «{module}» dalla lista d'attesa.",
			NoticePromoted:                     "{student} ha ottenuto un posto in «{module}» dalla lista d'attesa.",
			NoticeTopicPlan:                    "Piano dell'epoca",
			NoticePlanSubmitted:                "{student} ha inviato il piano per l'epoca {epoch}.",
			NoticePlanReopened:                 "Il piano di {student} per l'epoca {epoch} è di nuovo una bozza, perché è stato modificato.",
			NoticePlanConfirmed:                "Piano confermato: {student}, epoca {epoch}.",
			NoticePlanReturned:                 "Piano restituito: {student}, epoca {epoch}. «{note}»",
			NoticePlanConfirmedNote:            "Piano confermato: {student}, epoca {epoch}. «{note}»",
			NoticePlanBand:                     "Obiettivo di {student}: {before} → {after} OS.",
			NoticePlanBandOwn:                  "Obiettivo di {student}: {before} → {after} OS (obiettivo individuale).",
			NoticePlanBandFrom:                 "{student} dall’epoca {epoch}",
			NoticeTopicPlanReminder:            "Promemoria del piano dell'epoca",
			NoticePlanReminderOwn:              "Il tuo piano per l'epoca {epoch} manca ancora o è solo una bozza. Invialo perché il coach possa confermarlo.",
			NoticePlanReminder:                 "Il piano di {student} per l'epoca {epoch} manca ancora o è solo una bozza. Inviatelo perché il coach possa confermarlo.",
			NoticePlansWaiting:                 "Dei piani per l'epoca {epoch} ti aspettano, da compilare o confermare: {n}.",
			NoticeTrialUndecided:               "Prova senza decisione dopo la prima settimana dell'epoca {epoch}: {list}",
			NoticePlansUnconfirmed:             "L'epoca {epoch} inizia il {date}. Non ancora confermati: {n} piani ({list}).",
			NoticePlansUnconfirmedOne:          "L'epoca {epoch} inizia il {date}. Non ancora confermato: 1 piano ({list}).",
			NoticeTrialEnrolledOwn:             "{actor} ti ha iscritto definitivamente a «{module}».",
			NoticeTrialEnrolled:                "{actor} ha iscritto {student} definitivamente a «{module}».",
			NoticeTrialRemovedOwn:              "{actor} ti ha cancellato da «{module}».",
			NoticeTrialRemoved:                 "{actor} ha cancellato {student} da «{module}».",
			NoticeTrialBackOwn:                 "{actor} ha ripristinato la tua prova in «{module}».",
			NoticeTrialBack:                    "{actor} ha ripristinato la prova di {student} in «{module}».",
			NoticeTopicEnrolmentDecision:       "Iscrizione",
			NoticeEnrolmentAccepted:            "Iscrizione accettata: {student} in «{module}».{note}",
			NoticeEnrolmentWaitlisted:          "Iscrizione accettata, {student} è in lista d'attesa per «{module}».{note}",
			NoticeEnrolmentRejected:            "Iscrizione rifiutata: {student} in «{module}».{note}",
			NoticeTopicSelfModule:              "Modulo personale",
			NoticeSelfProposed:                 "{student} propone il modulo personale «{module}».",
			NoticeSelfResubmitted:              "{student} ha rielaborato e inviato di nuovo il modulo personale «{module}».",
			NoticeSelfApproved:                 "Modulo personale accettato: {student}, «{module}».{note}",
			NoticeSelfRevision:                 "Revisione richiesta: {student}, modulo personale «{module}».{note}",
			NoticeSelfProposedStaff:            "{actor} ha proposto per {student} il modulo personale «{module}».",
			NoticeSelfResubmittedStaff:         "{actor} ha rielaborato per {student} il modulo personale «{module}» e l'ha inviato di nuovo.",
			NoticeOfferingCancelledPlan:        "«{module}» ({time}) è annullato. La fascia oraria è di nuovo libera nel piano.{note}",
			NoticeMovedOwn:                     "Sei stato/a spostato/a da «{module}» a «{alt}».{note}",
			NoticeMoved:                        "{student} è stato/a spostato/a da «{module}» a «{alt}».{note}",
			NoticeSeriesRemoved:                "{actor} ha disiscritto {student} dall'epoca {epoch} di «{module}»: {reason}",
			NoticeSeriesAdded:                  "«{module}» continua: {student} è iscritto/a anche all'epoca {epoch} ({time}).",
			NoticeSeriesEpochRemoved:           "{actor} ha disiscritto {student} dall'epoca {epoch} di «{module}»: {reason}",
			NoticeSeriesLoosened:               "«{module}» non vale più solo per tutte le epoche: {student} resta iscritto/a all'epoca {epochs} e può togliere singole epoche.",
			NoticeSeriesLeft:                   "L'epoca {epochs} non fa più parte della serie «{module}»: {student} resta iscritto/a e può toglierla.",
			NoticeSeriesLoosenedStaff:          "«{module}» non vale più solo per tutte le epoche: {n} persone iscritte restano iscritte e possono togliere singole epoche.",
		},
		En: {
			NoticeTopicOfferings:    "Modules",
			NoticeTeacherAdded:      "You now also teach “{module}”.",
			NoticeTeacherRemoved:    "You no longer teach “{module}”.",
			NoticeTeacherAddedSole:  "You now teach “{module}”.",
			NoticeTeacherLead:       "You are now the teacher of “{module}”, no longer the second teacher.",
			NoticeTeacherSecond:     "You are now the second teacher of “{module}”.",
			NoticeOfferingCancelled: "The offering “{module}” is cancelled.",
			NoticePersonalOffering:  "A personal offering is released: “{module}”.",
			NoticeOfferingCreated:   "1 offering created for you.",
			NoticeOfferingsCreated:  "{n} offerings created for you.",
			NoticeOfferingCopied:    "1 offering copied for you from epoch {epoch}.",
			NoticeOfferingsCopied:   "{n} offerings copied for you from epoch {epoch}.",
			NoticeTakenAlong:        "Enrolments of your coachees in the copy for epoch {epoch}: {n} taken along, {not} not taken along.",
			NoticeTakenDropped:      "Enrolments of your coachees not taken along when «{module}» was released: {n}.",
			NoticeEpochCopyUndone:   "The copy from epoch {source} to epoch {epoch} was taken back, its drafts are deleted.",
			NoticePreparerNamed:     "You now prepare epochs: enter the dates and copy the offerings.",
			NoticePreparerRemoved:   "You no longer prepare epochs.",
			NoticeOfferingImported:  "1 offering imported for you. Please check and release it.",
			NoticeOfferingsImported: "{n} offerings imported for you. Please check and release them.",
			NoticeTopicPlanChanged:  "Plan changed",
			NoticeWindowChanged:     "Times changed: {changes}",
			NoticeModuleHoursGone:   "“{module}” counts no weekly hours any more in epoch {epochs} (so far {old} WH). The confirmed plan stays valid.",
			NoticeOfferingChanged:   "“{module}” was changed: {changes}{note}",
			NoticeChangeTime:        "time {old} → {new}",
			NoticeChangeRoom:        "room {old} → {new}",
			NoticeChangeKind:        "module form “{old}” → “{new}”", NoticeChangeHours: "weekly hours {old} → {new}",
			NoticeChangeTeachers:               "teacher {old} → {new}",
			NoticeNoTime:                       "no fixed time",
			NoticeNoRoom:                       "no room",
			NoticeEpochChanged:                 "Epoch {n}: {changes}{note}",
			NoticeEpochDates:                   "dates {old} → {new}",
			NoticeEpochEnrol:                   "enrolment {old} → {new}",
			NoticeEpochClosing:                 "closing week {old} → {new}",
			NoticeTopicEnrolmentOpen:           "Enrolment open",
			NoticeEnrolmentOpen:                "The enrolment for epoch {epoch} is open until {until}.",
			NoticeTopicYearPlanning:            "Enrolment open",
			NoticeYearPlanningOpen:             "Enrolment open for the whole school year",
			NoticeTopicDraw:                    "Draw result",
			NoticeDrawConfirmedOwn:             "You got a place in “{module}” in the draw.",
			NoticeDrawConfirmed:                "{student} got a place in “{module}” in the draw.",
			NoticeDrawWaitlistedOwn:            "You are on the waitlist of “{module}” after the draw.",
			NoticeDrawWaitlisted:               "{student} is on the waitlist of “{module}” after the draw.",
			NoticeDrawMovedOwn:                 "You are on the waitlist of “{module}” and enrolled in “{alt}” instead.",
			NoticeDrawMoved:                    "{student} is on the waitlist of “{module}” and enrolled in “{alt}” instead.",
			NoticeDrawUnplaced:                 "{student} got no place in “{module}” in the draw and has no alternative.",
			NoticeDrawFirst:                    "The places went first to the grade {grades}.",
			NoticeDrawFirstMany:                "The places went first to the grades {grades}.",
			NoticeDrawListOwn:                  "You are on the waitlist.",
			NoticeDrawList:                     "{student} is on the waitlist.",
			NoticeChangePriority:               "priority for grades: {old} → {new}",
			NoticeNoPriority:                   "nobody",
			GradeNamePlaygroup:                 "Playgroup",
			GradeNameKindergarten:              "Kindergarten",
			GradeNamePrimary:                   "Grade {n}",
			GradeNameOS:                        "OS {n}",
			GradeNameTenth:                     "Year 10 (voluntary)",
			NoticeTopicStaffEnrolment:          "Enrolment by the school",
			NoticeStaffOverOwn:                 "You were enrolled in “{module}” over its maximum.",
			NoticeStaffOver:                    "{student} was enrolled in “{module}” over its maximum.",
			NoticeStaffWaitlistOwn:             "You were put on the waitlist of “{module}”.",
			NoticeStaffWaitlist:                "{student} was put on the waitlist of “{module}”.",
			NoticeStaffBehalfOwn:               "{actor} enrolled you in “{module}”.",
			NoticeStaffBehalf:                  "{actor} enrolled {student} in “{module}”.",
			NoticeStaffBehalfWaitOwn:           "{actor} enrolled you in “{module}”. The enrolment waits for a decision.",
			NoticeStaffBehalfWait:              "{actor} enrolled {student} in “{module}”. The enrolment waits for a decision.",
			NoticeStaffBehalfRequestedOwn:      "{actor} asked for a place for you in “{module}”. The places are given by the draw.",
			NoticeStaffBehalfRequested:         "{actor} asked for a place for {student} in “{module}”. The places are given by the draw.",
			NoticeStaffBehalfRequestedClashOwn: "{actor} asked for a place for you in “{module}”. The places are given by the draw. The time overlaps “{other}”.",
			NoticeStaffBehalfRequestedClash:    "{actor} asked for a place for {student} in “{module}”. The places are given by the draw. The time overlaps “{other}”.",
			NoticeStaffRemovedOwn:              "{actor} removed you from “{module}”.",
			NoticeStaffSwapped:                 "{actor} replaced “{other}” with “{module}” in the confirmed plan of {student}.",
			NoticeStaffSwappedOwn:              "{actor} replaced “{other}” with “{module}” in your confirmed plan.",
			NoticeStaffSwappedWait:             "{actor} replaced “{other}” with “{module}” in the confirmed plan of {student}. “{module}” still waits for a decision.",
			NoticeStaffSwappedWaitOwn:          "{actor} replaced “{other}” with “{module}” in your confirmed plan. “{module}” still waits for a decision.",
			NoticeStaffRemoved:                 "{actor} removed {student} from “{module}”.",
			NoticeStaffSubmittedOwn:            "{actor} submitted your plan for epoch {epoch}.",
			NoticeStaffSubmitted:               "{actor} submitted the plan of {student} for epoch {epoch}.",
			NoticePromotedOwn:                  "You moved up from the waitlist into “{module}”.",
			NoticePromoted:                     "{student} moved up from the waitlist into “{module}”.",
			NoticeTopicPlan:                    "Epoch plan",
			NoticePlanSubmitted:                "{student} submitted the plan for epoch {epoch}.",
			NoticePlanReopened:                 "The plan of {student} for epoch {epoch} is a draft again because it was changed.",
			NoticePlanConfirmed:                "Plan confirmed: {student}, epoch {epoch}.",
			NoticePlanReturned:                 "Plan returned: {student}, epoch {epoch}. “{note}”",
			NoticePlanConfirmedNote:            "Plan confirmed: {student}, epoch {epoch}. “{note}”",
			NoticePlanBand:                     "Target of {student}: {before} → {after} WS.",
			NoticePlanBandOwn:                  "Target of {student}: {before} → {after} WS (individual target).",
			NoticePlanBandFrom:                 "{student} from epoch {epoch}",
			NoticeTopicPlanReminder:            "Epoch plan reminder",
			NoticePlanReminderOwn:              "Your plan for epoch {epoch} is still missing or a draft. Please submit it so that the coach can confirm it.",
			NoticePlanReminder:                 "The plan of {student} for epoch {epoch} is still missing or a draft. Please submit it so that the coach can confirm it.",
			NoticePlansWaiting:                 "Plans for epoch {epoch} are waiting for you to enrol or confirm: {n}.",
			NoticeTrialUndecided:               "Trial without a decision after the first week of epoch {epoch}: {list}",
			NoticePlansUnconfirmed:             "Epoch {epoch} starts on {date}. Not confirmed yet: {n} plans ({list}).",
			NoticePlansUnconfirmedOne:          "Epoch {epoch} starts on {date}. Not confirmed yet: 1 plan ({list}).",
			NoticeTrialEnrolledOwn:             "{actor} enrolled you in “{module}” definitively.",
			NoticeTrialEnrolled:                "{actor} enrolled {student} in “{module}” definitively.",
			NoticeTrialRemovedOwn:              "{actor} removed you from “{module}”.",
			NoticeTrialRemoved:                 "{actor} removed {student} from “{module}”.",
			NoticeTrialBackOwn:                 "{actor} put your trial in “{module}” back.",
			NoticeTrialBack:                    "{actor} put the trial of {student} in “{module}” back.",
			NoticeTopicEnrolmentDecision:       "Enrolment",
			NoticeEnrolmentAccepted:            "Enrolment accepted: {student} in “{module}”.{note}",
			NoticeEnrolmentWaitlisted:          "Enrolment accepted, {student} is on the waitlist of “{module}”.{note}",
			NoticeEnrolmentRejected:            "Enrolment rejected: {student} in “{module}”.{note}",
			NoticeTopicSelfModule:              "Self module",
			NoticeSelfProposed:                 "{student} proposes the self module “{module}”.",
			NoticeSelfResubmitted:              "{student} revised and resubmitted the self module “{module}”.",
			NoticeSelfApproved:                 "Self module approved: {student}, “{module}”.{note}",
			NoticeSelfRevision:                 "Revision requested: {student}, self module “{module}”.{note}",
			NoticeSelfProposedStaff:            "{actor} proposed the self module “{module}” for {student}.",
			NoticeSelfResubmittedStaff:         "{actor} revised the self module “{module}” for {student} and submitted it again.",
			NoticeOfferingCancelledPlan:        "“{module}” ({time}) is cancelled. The time slot is free again in the plan.{note}",
			NoticeMovedOwn:                     "You were moved from “{module}” to “{alt}”.{note}",
			NoticeMoved:                        "{student} was moved from “{module}” to “{alt}”.{note}",
			NoticeSeriesRemoved:                "{actor} removed {student} from “{module}” from epoch {epoch} on: {reason}",
			NoticeSeriesAdded:                  "“{module}” goes on: {student} is also enrolled in epoch {epoch} ({time}).",
			NoticeSeriesEpochRemoved:           "{actor} removed {student} from epoch {epoch} of “{module}”: {reason}",
			NoticeSeriesLoosened:               "“{module}” is no longer for all epochs only: {student} stays enrolled in epoch {epochs} and can remove single epochs.",
			NoticeSeriesLeft:                   "Epoch {epochs} is no longer part of the series “{module}”: {student} stays enrolled and can remove it.",
			NoticeSeriesLoosenedStaff:          "“{module}” is no longer for all epochs only: {n} enrolled people stay enrolled and can remove single epochs.",
		},
	}
}
