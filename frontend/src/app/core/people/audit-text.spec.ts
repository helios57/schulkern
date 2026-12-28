import { TestBed } from '@angular/core/testing';
import { AuditEntry, PersonKind } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { ACTION_GROUPS, AuditText, BOM, auditCsv } from './audit-text';
import { peopleDictionary } from './people.i18n';

/** The key and its parameters, so a test sees which text an entry gets. */
const keys = {
  t: (key: string, params?: Readonly<Record<string, string | number>>) =>
    params ? `${key}${JSON.stringify(params)}` : key,
};

const entry = (extra: Partial<AuditEntry>): AuditEntry => ({
  id: 'e1',
  at: new Date('2026-10-26T14:12:00Z'),
  actorName: 'Karin Tobler',
  actorRoles: [Role.ROLE_SCHOOL_ADMIN],
  action: 'FIELD_CORRECTED',
  subjectKind: PersonKind.PERSON_KIND_STUDENT,
  subjectName: 'Elin Bucher',
  relatedName: '',
  field: 'last_name',
  before: 'Bucher',
  after: 'Bucher-Frei',
  reason: 'Heirat',
  override: true,
  viaApiKey: '',
  ...extra,
});

describe('the texts of the audit trail', () => {
  const text = new AuditText(keys);

  it('says how the half-days of a student and the rules for them changed (milestone 5B)', () => {
    const half = entry({
      action: 'SCHEDULE_CHANGED',
      field: 'half_days',
      before: '1111001010',
      after: '1111000000 2026-10-19',
    });
    expect(text.change(half)).toBe('people.trail.change.schedule{"before":6,"after":4,"date":"19.10.2026"}');
    // A midday that was added stands behind "+" and counts apart from the half-days (slice 7B.1).
    const midday = entry({ ...half, before: '1111001010', after: '1111001010+10100 2026-10-19' });
    expect(text.change(midday)).toBe(
      'people.trail.change.schedule{"before":6,"after":6,"date":"19.10.2026"}, people.trail.change.middays{"before":0,"after":2}',
    );
    expect(text.change(entry({ ...midday, before: '1111001010+10100' }))).toBe(
      'people.trail.change.schedule{"before":6,"after":6,"date":"19.10.2026"}',
    );
    // In a school that had no midday then, nobody saw them: the row holds them, the trail does not show them.
    expect(text.change(entry({ ...midday, before: '1111001010-10000', after: '0111001010 2026-10-19' }))).toBe(
      'people.trail.change.schedule{"before":6,"after":5,"date":"19.10.2026"}',
    );
    expect(text.change(entry({ ...midday, before: '1111001010', after: '1111101010-10000 2026-10-19' }))).toBe(
      'people.trail.change.schedule{"before":6,"after":7,"date":"19.10.2026"}',
    );
    const rules = entry({
      action: 'SETTINGS_CHANGED',
      field: 'half_days',
      before: '{"minimum":5,"notice_days":0,"epoch_start":false,"levels":[]}',
      after:
        '{"minimum":4,"notice_days":28,"epoch_start":true,"levels":[{"name":"Primarschule","mandatory":"0000000010"}]}',
    });
    const shown = text.change(rules);
    expect(shown).toContain('people.audit.halfDays.min{\\"n\\":5}');
    expect(shown).toContain('people.audit.halfDays.min{\\"n\\":4}');
    expect(shown).toContain('people.audit.halfDays.notice{\\"n\\":28}');
    expect(shown).toContain('people.audit.halfDays.epoch');
    expect(shown).toContain('\\"level\\":\\"Primarschule\\",\\"n\\":1');
    expect(text.halfDayRules('not readable')).toBe('not readable');
  });

  it('names the grades that also see a time grid (slice 2D.17)', () => {
    const change = entry({
      action: 'SETTINGS_CHANGED',
      override: false,
      field: 'grid_grade_rules',
      before: '{"grid":"Oberstufe Spielhausen","rules":[]}',
      after: '{"grid":"Oberstufe Spielhausen","rules":["6 · Spielhausen","7"]}',
    });
    expect(text.change(change)).toBe(
      'people.audit.gridRules{"grid":"Oberstufe Spielhausen","before":"people.none","after":"6 · Spielhausen, 7"}',
    );
    expect(text.change({ ...change, before: 'x', after: '' })).toContain('"before":"people.none"');
  });

  it('names the coaching settings of a grid before and after (slice 2F.9c)', () => {
    const change = entry({
      action: 'SETTINGS_CHANGED',
      override: false,
      field: 'coaching_settings',
      before: '{"grid":"Standardraster","enabled":false,"windows":0,"max":0,"notify":true}',
      after: '{"grid":"Standardraster","enabled":true,"windows":2,"max":2,"notify":false}',
    });
    const t = text.change(change);
    expect(t).toContain('people.audit.coaching{"grid":"Standardraster","before":"people.audit.coaching.off"');
    expect(t).toContain('people.audit.coaching.on');
    expect(t).toContain('people.audit.coaching.windows');
    expect(t).toContain('people.audit.coaching.max');
    expect(t).toContain('people.audit.coaching.childOnly');
    const bare = text.change({ ...change, before: 'x', after: '{"grid":"G","enabled":true,"windows":0,"max":0}' });
    expect(bare).toContain('people.audit.coaching.allTimes');
    expect(bare).toContain('people.audit.coaching.noMax');
    expect(bare).toContain('people.audit.coaching.told');
  });

  it('names the reminders of open completions before and after (slice 2F.10)', () => {
    const change = entry({
      action: 'SETTINGS_CHANGED',
      override: false,
      field: 'completion_reminders',
      before: '{"count":2,"first":7,"second":14,"third":7}',
      after: '{"count":0,"first":7,"second":14,"third":7}',
    });
    const t = text.change(change);
    expect(t).toContain('people.audit.reminders.1{');
    expect(t).toContain('people.audit.reminders.2{');
    expect(t).not.toContain('people.audit.reminders.3');
    expect(t).toContain('"after":"people.audit.reminders.none"');
    expect(text.change({ ...change, before: 'x' })).toContain('"before":"people.audit.reminders.none"');
  });

  it('shows the explanation of the module overview and what a report encloses (slice 9B.52)', () => {
    const change = entry({
      action: 'SETTINGS_CHANGED',
      override: false,
      field: 'overview_explanation',
      before: '{"standard":true,"percent":60}',
      after: '{"title":"Titel","body":"Text","percent":70}',
    });
    expect(text.change(change)).toContain(
      '"before":"people.audit.overview.standard, 60 %","after":"«Titel: Text», 70 %"',
    );
    expect(text.change({ ...change, after: '{"percent":65}' })).toContain('people.audit.overview.none, 65 %');
    expect(text.change({ ...change, before: 'x' })).toContain('"before":"people.none"');
    const enclosed = { ...change, field: 'year_report:enclosure:Mittelstufe', before: 'true', after: 'year' };
    expect(text.change(enclosed)).toContain('"before":"people.audit.yearReport.enclosure.overview"');
    expect(text.change({ ...enclosed, after: 'false' })).toContain('"after":"people.audit.reminders.none"');
  });

  it('names the changed evaluations of the levels in words (slice 2F.12)', () => {
    const change = entry({
      action: 'SETTINGS_CHANGED',
      override: false,
      field: 'level_evaluations',
      before: '[{"level":"Mittelstufe","mode":"COMPLETION_SHEET"}]',
      after: '[{"level":"Mittelstufe","mode":"FEEDBACK_YEAR_REPORT"}]',
    });
    expect(text.change(change)).toBe(
      'people.audit.evaluation{"before":"Mittelstufe: people.audit.evaluation.sheet","after":"Mittelstufe: people.audit.evaluation.year"}',
    );
    expect(text.change({ ...change, before: 'x' })).toContain('"before":""');
    // Slice 2G.6: a row that only says whether the reports list the modules that do not count, and one that says both.
    expect(
      text.change({
        ...change,
        before: '[{"level":"Oberstufe","shows_excluded_modules":false}]',
        after: '[{"level":"Oberstufe","mode":"FEEDBACK","shows_excluded_modules":true}]',
      }),
    ).toBe(
      'people.audit.evaluation{"before":"Oberstufe: people.audit.evaluation.excludedNot","after":"Oberstufe: people.audit.evaluation.feedback, people.audit.evaluation.excluded"}',
    );
  });

  it('names the epochs of a series before and after, none as people.none (slice 2D.22)', () => {
    const change = entry({
      action: 'SETTINGS_CHANGED',
      override: false,
      field: 'offering_series',
      before: '',
      after: '2–5',
    });
    expect(text.change(change)).toBe('people.audit.offeringSeries{"before":"people.none","after":"2–5"}');
    expect(text.change({ ...change, before: '2–5', after: '' })).toBe(
      'people.audit.offeringSeries{"before":"2–5","after":"people.none"}',
    );
  });

  it('names the date of the year planning before and after, none as people.none (slice 2D.21)', () => {
    const change = entry({
      action: 'SETTINGS_CHANGED',
      override: false,
      field: 'year_planning',
      before: '',
      after: '2026-08-17',
    });
    expect(text.change(change)).toBe('people.audit.yearPlanning{"before":"people.none","after":"17.08.2026"}');
    expect(text.change({ ...change, before: '2026-08-17', after: '' })).toBe(
      'people.audit.yearPlanning{"before":"17.08.2026","after":"people.none"}',
    );
  });

  it('names the API key of a change, the API access and a call without a row of its own (slice 1D.20)', () => {
    expect(text.via(entry({}))).toBe('');
    expect(text.via(entry({ viaApiKey: 'Claude Datenübernahme' }))).toBe(
      'people.audit.viaApi{"name":"Claude Datenübernahme"}',
    );
    expect(
      text.change(
        entry({ action: 'SETTINGS_CHANGED', override: false, field: 'api_access', before: 'off', after: 'staff' }),
      ),
    ).toBe('people.audit.apiAccess{"before":"people.audit.apiAccess.off","after":"people.audit.apiAccess.staff"}');
    expect(text.apiAccess('later')).toBe('later');
    const call = entry({
      action: 'API_CALL',
      override: false,
      field: '/schulkern.core.v1.ChoreService/AddChore',
      after: 'OK',
    });
    expect(text.action(call)).toBe('people.trail.action.API_CALL');
    expect(text.change(call)).toBe(
      'people.trail.change.apiCall{"method":"/schulkern.core.v1.ChoreService/AddChore","code":"OK"}',
    );
  });

  it('names who answers the surveys, the numbers and the new texts (UJ-19.S40)', () => {
    const e = entry({
      action: 'SETTINGS_CHANGED',
      field: 'surveys',
      before:
        '{"students":true,"guardians":true,"weeks":1,"reminder_days":0,"show_missing":true,"texts":["Wie war es?","gut"]}',
      after:
        '{"students":false,"guardians":true,"weeks":2,"reminder_days":3,"show_missing":false,"texts":["Was war gut?","gut"]}',
    });
    expect(text.change(e)).toContain('people.audit.surveys{');
    expect(text.change(e).split('people.audit.surveys.names')).toHaveLength(2);
    expect(text.change(e).split('people.audit.surveys.counts')).toHaveLength(2);
    expect(text.change(e)).toMatch(/people\.audit\.reflection\.new\{"texts":"«Was war gut\?»"\}$/);
  });

  it('names a subject colour change by the palette, 0 being none and a broken value too (UJ-17.S63)', () => {
    const e = entry({
      action: 'SETTINGS_CHANGED',
      field: 'subject_colour',
      before: '{"name":"Werken","colour":0}',
      after: '{"name":"Werken","colour":2}',
    });
    expect(text.change(e)).toBe(
      'people.audit.subjectColour{"name":"Werken","before":"people.palette.0","after":"people.palette.2"}',
    );
    expect(text.change(entry({ action: 'SETTINGS_CHANGED', field: 'subject_colour', before: 'x', after: '' }))).toBe(
      'people.audit.subjectColour{"name":"","before":"people.palette.0","after":"people.palette.0"}',
    );
  });

  it('names the changes of the classes of the school (UJ-17.S72, S73, E47, E48)', () => {
    const settings = (field: string, before: string, after: string) =>
      text.change(entry({ action: 'SETTINGS_CHANGED', field, before, after, override: false }));
    expect(settings('class', '', 'Basisstufe B')).toBe('people.audit.class.added{"name":"Basisstufe B"}');
    expect(settings('class', 'OS 8/9', 'Oberstufe 2')).toBe(
      'people.audit.class.renamed{"before":"OS 8/9","after":"Oberstufe 2"}',
    );
    expect(settings('class_archived', 'Werkgruppe', '')).toBe('people.audit.classArchived{"name":"Werkgruppe"}');
    expect(settings('class_restored', '', 'Werkgruppe')).toBe('people.audit.classRestored{"name":"Werkgruppe"}');
    expect(
      settings(
        'class_teacher',
        '{"name":"Oberstufe 2","teacher":"Simon Hunziker"}',
        '{"name":"Oberstufe 2","teacher":""}',
      ),
    ).toBe('people.audit.classTeacher{"name":"Oberstufe 2","before":"Simon Hunziker","after":"people.none"}');
    expect(settings('class_teacher', 'broken', '')).toBe(
      'people.audit.classTeacher{"name":"","before":"broken","after":"people.none"}',
    );
  });

  it('shows an override as Ausnahme with before and after', () => {
    const e = entry({});
    expect(text.action(e)).toBe('people.audit.override');
    expect(text.when(e)).toBe('26.10.2026, 15:12');
    expect(text.roles(e)).toBe('shell.role.SCHOOL_ADMIN');
    expect(text.change(e)).toBe(
      'people.trail.change.field{"field":"people.field.lastName","before":"Bucher","after":"Bucher-Frei"}',
    );
    expect(text.reason(e)).toBe('Heirat');
  });

  it('says when no reason was needed, who acted without an account and what the school settings are', () => {
    const e = entry({
      override: false,
      reason: '',
      action: 'SETTINGS_CHANGED',
      subjectKind: PersonKind.PERSON_KIND_UNSPECIFIED,
      subjectName: '',
      actorName: '',
      actorRoles: [],
      field: 'room',
      before: '',
      after: 'Atelier',
    });
    expect(text.reason(e)).toBe('people.trail.noReason');
    expect(text.actor(e)).toBe('people.trail.system');
    expect(text.subject(e)).toBe('people.trail.school');
    expect(text.action(e)).toBe('people.trail.action.SETTINGS_CHANGED');
    expect(text.change(e)).toBe('people.audit.room.added{"name":"Atelier"}');
    expect(text.actor(entry({ actorName: '' }))).toBe('people.audit.gone');
  });

  it('names roles, rights and the other kinds of change', () => {
    expect(text.change(entry({ action: 'COACH_CHANGED', before: 'Lukas Meier', after: 'Petra Lang' }))).toBe(
      'people.trail.change.coach{"before":"Lukas Meier","after":"Petra Lang"}',
    );
    expect(text.change(entry({ action: 'STUDENT_LEVEL_SET', before: 'Unterstufe', after: 'Mittelstufe' }))).toBe(
      'people.trail.change.level{"before":"Unterstufe","after":"Mittelstufe"}',
    );
    expect(text.change(entry({ action: 'STUDENT_GRID_UNLOCKED', after: 'Oberstufe Spielhausen · 2026/27' }))).toBe(
      'people.trail.change.gridUnlocked{"grid":"Oberstufe Spielhausen · 2026/27"}',
    );
    expect(
      text.change(entry({ action: 'STUDENT_GRID_UNLOCK_REMOVED', before: 'Oberstufe Spielhausen · 2026/27' })),
    ).toBe('people.trail.change.gridUnlockRemoved{"grid":"Oberstufe Spielhausen · 2026/27"}');
    expect(
      text.change(
        entry({
          action: 'COACH_DEPUTY_SET',
          before: 'Petra Lang · 2026-11-02|2026-11-13',
          after: 'Petra Lang · 2026-11-02|2026-11-06',
        }),
      ),
    ).toBe(
      'people.trail.change.deputy{"before":"Petra Lang · 02.11.–13.11.2026","after":"Petra Lang · 02.11.–06.11.2026"}',
    );
    expect(
      text.change(entry({ action: 'COACH_DEPUTY_SET', before: 'Petra Lang · 2026-11-02|2026-11-13', after: '' })),
    ).toBe('people.trail.change.deputy{"before":"Petra Lang · 02.11.–13.11.2026","after":"people.none"}');
    expect(text.change(entry({ action: 'ROLES_CHANGED', before: 'TEACHER', after: 'TEACHER,SECRETARY' }))).toBe(
      'people.trail.change.roles{"before":"shell.role.TEACHER","after":"shell.role.TEACHER, shell.role.SECRETARY"}',
    );
    const days = 'TEACHER@/2027-01-31,SECRETARY@2027-02-01/,CARE_STAFF@2027-02-01/2027-03-31,NOBODY';
    const roles = text.change(entry({ action: 'ROLES_CHANGED', before: '', after: days }));
    expect(roles).toContain('"before":"people.none"');
    expect(roles).toContain('shell.role.TEACHER (people.role.until');
    expect(roles).toContain('shell.role.SECRETARY (people.role.from');
    expect(roles).toContain('shell.role.CARE_STAFF (people.role.span');
    expect(
      text.change(entry({ action: 'GUARDIAN_FLAGS_CHANGED', relatedName: 'Nora', before: 'custody', after: '' })),
    ).toBe('people.trail.change.flags{"child":"Nora","before":"people.flag.custody","after":"people.none"}');
    expect(text.change(entry({ action: 'GUARDIAN_UNLINKED', relatedName: '' }))).toBe(
      'people.trail.change.unlinked{"child":"people.audit.gone"}',
    );
    expect(text.change(entry({ action: 'PERSON_CREATED', after: '' }))).toBe('people.trail.change.created');
    const invited = entry({ action: 'INVITATION_SENT', override: false, field: 'status', after: 'INVITED' });
    expect(text.change(invited)).toBe('people.trail.change.invited');
    expect(text.action(invited)).toBe('people.trail.action.INVITATION_SENT');
    const cancelled = entry({
      action: 'OFFERING_CANCELLED',
      override: false,
      before: 'RELEASED',
      after: 'Holzwerkstatt I',
    });
    expect(text.change(cancelled)).toBe('people.trail.change.offeringCancelled{"module":"Holzwerkstatt I"}');
    expect(text.action(cancelled)).toBe('people.trail.action.OFFERING_CANCELLED');
    const changed = entry({
      action: 'OFFERING_CHANGED',
      override: false,
      field: 'Holzwerkstatt II',
      before: 'time=2 13:30 15:45; room=',
      after: 'time=4 13:30 15:45; room=Werkraum',
    });
    expect(text.change(changed)).toBe(
      'people.trail.change.offeringChanged{"module":"Holzwerkstatt II","before":"people.trail.offering.time people.trail.offering.day.2 13:30–15:45, people.trail.offering.room people.trail.offering.none","after":"people.trail.offering.time people.trail.offering.day.4 13:30–15:45, people.trail.offering.room Werkraum"}',
    );
    expect(text.action(changed)).toBe('people.trail.action.OFFERING_CHANGED');
    expect(text.offeringValues('max=6')).toBe('people.trail.offering.max 6');
    expect(text.offeringValues('kind=STUDY_TIME; hours=')).toBe(
      'people.trail.offering.kind people.trail.kind.studyTime, people.trail.offering.hours people.trail.offering.none',
    );
    const draw = entry({
      action: 'DRAW_RUN',
      override: false,
      after: '{"offering":"Robotik-Labor · G1","requests":11,"confirmed":8,"waitlisted":3}',
    });
    expect(text.change(draw)).toBe(
      'people.trail.change.drawRun{"offering":"Robotik-Labor · G1","requests":11,"confirmed":8,"waitlisted":3}',
    );
    expect(text.action(draw)).toBe('people.trail.action.DRAW_RUN');
    expect(text.change(entry({ action: 'DRAW_RUN', after: 'no json' }))).toBe(
      'people.trail.change.drawRun{"offering":"no json","requests":0,"confirmed":0,"waitlisted":0}',
    );
    expect(text.change(entry({ action: 'ENROLLED_OVER_MAXIMUM', after: 'Robotik-Labor · G1 (9 / 8)' }))).toBe(
      'people.trail.change.enrolledOverMaximum{"offering":"Robotik-Labor · G1 (9 / 8)"}',
    );
    expect(text.change(entry({ action: 'PLAN_CONFIRMED_OVERRIDE', before: '14.5', after: '16' }))).toBe(
      'people.trail.change.planConfirmedOverride{"total":"14,5","min":"16"}',
    );
    expect(text.change(entry({ action: 'COMPLETION_RECORDED_LATE', after: 'Holzwerkstatt II' }))).toBe(
      'people.trail.change.completionLate{"offering":"Holzwerkstatt II"}',
    );
    expect(text.change(entry({ action: 'ENROLLED_ON_BEHALF', after: 'Chor' }))).toBe(
      'people.trail.change.enrolledOnBehalf{"offering":"Chor"}',
    );
    expect(text.change(entry({ action: 'ENROLLED_ON_BEHALF', before: 'REJECTED', after: 'Chor' }))).toBe(
      'people.trail.change.enrolledOnBehalfRejected{"offering":"Chor"}',
    );
    // The rules set aside follow the state: "CLASH" alone, or "REJECTED CLASH,WINDOW_CLOSED" for a revived entry.
    expect(text.change(entry({ action: 'ENROLLED_ON_BEHALF', before: 'CLASH', after: 'Chor' }))).toBe(
      'people.trail.change.enrolledOnBehalf{"offering":"Chor"}',
    );
    expect(text.change(entry({ action: 'ENROLLED_ON_BEHALF', before: 'REJECTED CLASH', after: 'Chor' }))).toBe(
      'people.trail.change.enrolledOnBehalfRejected{"offering":"Chor"}',
    );
    expect(text.change(entry({ action: 'REMOVED_ON_BEHALF', before: 'Chor' }))).toBe(
      'people.trail.change.removedOnBehalf{"offering":"Chor"}',
    );
    expect(text.change(entry({ action: 'SUBMITTED_ON_BEHALF', after: '2' }))).toBe(
      'people.trail.change.submittedOnBehalf{"epoch":"2"}',
    );
    expect(text.change(entry({ action: 'ENROLMENT_ACCEPTED', after: 'Chor' }))).toBe(
      'people.trail.change.enrolmentAccepted{"offering":"Chor"}',
    );
    expect(text.change(entry({ action: 'ENROLMENT_REJECTED', after: 'Chor' }))).toBe(
      'people.trail.change.enrolmentRejected{"offering":"Chor"}',
    );
    expect(text.change(entry({ action: 'OVERRIDE_DECLINED', after: 'Chor' }))).toBe(
      'people.trail.change.overrideDeclined{"offering":"Chor"}',
    );
    expect(text.change(entry({ action: 'ENROLMENTS_EXPORTED', after: 'epoch=2; rows=671; missing=2' }))).toBe(
      'people.trail.change.enrolmentsExported{"epoch":"2","rows":"671","missing":"2"}',
    );
    expect(text.enrolmentsExport('not readable')).toEqual({ epoch: '0', rows: '0', missing: '0' });
    expect(text.change(entry({ action: 'UNKNOWN_LATER' }))).toBe('UNKNOWN_LATER');
  });

  it('groups the actions of the filter and has the overrides first', () => {
    expect(ACTION_GROUPS[0]).toMatchObject({ id: 'override', overrides: true, actions: [] });
    const all = ACTION_GROUPS.flatMap((g) => g.actions);
    expect(new Set(all).size).toBe(all.length);
  });

  it('writes the CSV quoted, with the formula characters of a cell neutralised', () => {
    const csv = auditCsv(text, keys, [entry({ reason: '=HYPERLINK("x")' })]);
    expect(csv.startsWith(BOM)).toBe(true);
    const lines = csv.slice(BOM.length).split('\r\n');
    expect(lines).toHaveLength(3);
    expect(lines[0]).toBe(
      '"people.trail.col.time";"people.trail.col.person";"people.trail.col.role";"people.trail.col.action";"people.trail.col.subject";"people.trail.col.change";"people.trail.col.reason"',
    );
    expect(lines[1]).toContain('"\'=HYPERLINK(""x"")"');
    expect(lines[2]).toBe('');
  });
});

// Slice 9B.5, REQ-CUST-GOV-049 to -051; UJ-17.S122, S123, S124, E123.
describe('the entries about the telephone list', () => {
  it('say in words what was exported, set and saved, never whom the list held', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    const text = new AuditText(i18n);
    const cases: [object, string][] = [
      [
        { action: 'PHONE_LIST_EXPORTED', after: '{"site":"Spielhausen","level":"Mittelstufe","children":9,"of":9}' },
        'Telefonliste als PDF: Spielhausen · Mittelstufe · 9 Kinder',
      ],
      [
        { action: 'ATTENDANCE_WEEK_PRINTED', after: '{"site":"Spielhausen","week":"2027-01-11"}' },
        'Spielhausen · Woche vom 11.01.2027',
      ],
      [{ action: 'LUNCH_WEEK_PRINTED', after: '{"site":"","week":"2027-01-11"}' }, 'Woche vom 11.01.2027'],
      [
        { action: 'LUNCH_WEEK_PRINTED', after: '{"site":"","week":"2027-01-11","searched":true}' },
        'Woche vom 11.01.2027 · mit Suche',
      ],
      [
        { action: 'DIAGNOSES_PRINTED', after: '{"children":1,"searched":true}' },
        'Diagnosen gedruckt · 1 Kind · mit Suche',
      ],
      [
        { action: 'PHONE_LIST_EXPORTED', after: '{"children":1,"of":55}' },
        'Telefonliste als PDF: ganze Schule · 1 von 55 Kindern',
      ],
      [
        { action: 'PHONE_LIST_EXPORTED', after: '{"level":"Oberstufe","children":1,"of":1}' },
        'Telefonliste als PDF: Oberstufe · 1 Kind',
      ],
      [
        { action: 'CONTACT_ROLE_SET', subjectName: 'Reto Wyss', relatedName: 'Mael Wyss', after: 'Vater' },
        'Reto Wyss ist für Mael Wyss: Vater',
      ],
      [
        {
          action: 'CONTACT_ROLE_SET',
          subjectName: 'Reto Wyss',
          relatedName: 'Mael Wyss',
          before: 'Vater',
          after: 'Beistand',
        },
        'Reto Wyss ist für Mael Wyss: Beistand (vorher Vater)',
      ],
      [
        { action: 'CONTACT_ROLE_SET', subjectName: 'Reto Wyss', relatedName: 'Mael Wyss', before: 'Vater' },
        'Reto Wyss hat für Mael Wyss keine Rolle mehr (vorher Vater)',
      ],
      [
        { action: 'SETTINGS_CHANGED', field: 'contact_role', after: 'Gotte' },
        'Rolle der Bezugspersonen: Gotte hinzugefügt',
      ],
      [
        { action: 'SETTINGS_CHANGED', field: 'contact_role', before: 'Gotte' },
        'Rolle der Bezugspersonen: Gotte entfernt',
      ],
      [
        { action: 'SETTINGS_CHANGED', field: 'contact_role', before: 'Mutter', after: 'Mama' },
        'Rolle der Bezugspersonen: Mutter → Mama',
      ],
      [
        { action: 'SETTINGS_CHANGED', field: 'contact_role_order', after: 'Vater, Mutter' },
        'Reihenfolge der Rollen: Vater, Mutter',
      ],
      [
        { action: 'SETTINGS_CHANGED', field: 'contact_list_children', after: 'own_site' },
        'Listen: Lehrpersonen sehen nur die Kinder ihrer Standorte',
      ],
      [
        { action: 'SETTINGS_CHANGED', field: 'contact_list_children', after: 'all' },
        'Listen: Lehrpersonen sehen alle Kinder der Schule',
      ],
    ];
    for (const [o, want] of cases) expect(text.change(AuditEntry.fromPartial(o))).toBe(want);
  });
});
