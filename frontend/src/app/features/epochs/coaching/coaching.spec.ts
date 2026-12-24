import { CoachingAppointment, CoachingRepeat, CoachingWarning } from '../../../../gen/schulkern/epochs/v1/coaching';
import { I18n } from '../../../core/i18n/i18n';
import {
  appointmentOf,
  cardLine,
  checkDraft,
  draftOf,
  elsewhereLines,
  emptyDraft,
  exceptionsOf,
  firstAfterChange,
  isoDay,
  overlappedOfferings,
  parseIso,
  placedIn,
  warningLine,
  weekdayOfDate,
} from './coaching';

const appointment = (extra: Partial<CoachingAppointment> = {}): CoachingAppointment => ({
  id: 'a1',
  coachUserId: 'c1',
  coachName: 'Lukas Meier',
  gridId: 'g1',
  weekday: 3,
  windowId: '',
  startsAt: '13:30',
  endsAt: '14:00',
  repeat: CoachingRepeat.COACHING_REPEAT_WEEKLY,
  firstDay: { year: 2026, month: 10, day: 21 },
  lastDay: undefined,
  note: 'Zimmer 4',
  overrideReason: '',
  studentIds: ['s1'],
  studentNames: ['Mael'],
  rowVersion: 1n,
  overlap: false,
  overlapOfferingIds: [],
  inHolidays: false,
  startsInEpoch: false,
  endsInEpoch: false,
  colour: 0,
  exceptions: [],
  elsewhere: [],
  ...extra,
});

/** A translator that returns the keys with their parameters, so a spec reads what the card builds. */
const i18n = {
  t: (key: string, params?: Record<string, unknown>) => (params ? `${key}(${Object.values(params).join(',')})` : key),
} as unknown as I18n;

describe('the coaching appointments of a week (slice 2F.9d)', () => {
  it('places an appointment in every window its real times overlap, touching ends not', () => {
    const list = [appointment({ weekday: 3, startsAt: '13:30', endsAt: '14:00' })];
    expect(placedIn(list, 3, '13:30', '15:45')).toHaveLength(1);
    expect(placedIn(list, 3, '11:00', '13:30')).toHaveLength(0);
    expect(placedIn(list, 3, '14:00', '15:00')).toHaveLength(0);
    expect(placedIn(list, 2, '13:30', '15:45')).toHaveLength(0);
  });

  it('names the time of an appointment in a window of a grid only where an extra window does not tell it', () => {
    const inWindow = appointment({ windowId: 'w', startsAt: '12:15', endsAt: '12:45' });
    expect(cardLine(i18n, inWindow, 'family')).not.toContain('12:15–12:45');
    expect(cardLine(i18n, inWindow, 'family', true)).toContain('12:15–12:45');
  });

  it('collects the offerings an appointment overlaps', () => {
    const list = [appointment({ overlapOfferingIds: ['o1'] }), appointment({ overlapOfferingIds: ['o2', 'o1'] })];
    expect([...overlappedOfferings(list)].sort()).toEqual(['o1', 'o2']);
  });

  it('reads and writes dates and finds their weekday', () => {
    expect(parseIso('2026-10-21')).toEqual({ year: 2026, month: 10, day: 21 });
    expect(parseIso('2026-02-30')).toBeUndefined();
    expect(parseIso('21.10.2026')).toBeUndefined();
    expect(isoDay({ year: 2026, month: 10, day: 7 })).toBe('2026-10-07');
    expect(weekdayOfDate({ year: 2026, month: 10, day: 21 })).toBe(3);
    expect(weekdayOfDate({ year: 2026, month: 10, day: 25 })).toBe(7);
  });

  it('says a card for the family, the coach and the start page', () => {
    const own = appointment();
    expect(cardLine(i18n, own, 'coach')).toBe(
      'plan.coaching.card · Lukas Meier · modules.day.3 13:30–14:00 · Zimmer 4',
    );
    expect(cardLine(i18n, own, 'family')).toBe('plan.coaching.card · Lukas Meier · 13:30–14:00 · Zimmer 4');
    // An appointment in a window needs no time: the cell above says it.
    expect(cardLine(i18n, appointment({ windowId: 'w1', note: 'Gruppenraum' }), 'family')).toBe(
      'plan.coaching.card · Lukas Meier · Gruppenraum',
    );
    expect(cardLine(i18n, own, 'start')).toBe(
      'plan.coaching.card · Mael · 13:30–14:00 · plan.coaching.from(21.10.) · Zimmer 4',
    );
    expect(
      cardLine(i18n, appointment({ repeat: CoachingRepeat.COACHING_REPEAT_BIWEEKLY, note: '' }), 'coach'),
    ).toContain('plan.coaching.repeat.biweekly');
    expect(cardLine(i18n, appointment({ repeat: CoachingRepeat.COACHING_REPEAT_ONCE, note: '' }), 'family')).toContain(
      'plan.coaching.repeat.once(21.10.)',
    );
  });

  it('says for whom it is an exception and why (issue 469), and what it overlaps in another epoch (issue 466)', () => {
    const x = {
      studentId: 's1',
      studentName: 'Tim Aebi',
      codes: ['COACHING_OVERLAP', 'COACHING_MAX_REACHED'],
      reason: 'Abgesprochen',
    };
    const one = appointment({ exceptions: [x] });
    expect(exceptionsOf(i18n, one, 'coach')).toEqual([
      {
        text: 'plan.coaching.exception(Tim Aebi,plan.coaching.why.overlap, plan.coaching.why.max)',
        reason: 'plan.coaching.exception.reason(Abgesprochen)',
      },
    ]);
    const group = appointment({ studentIds: ['s1', 's2'], exceptions: [{ ...x, codes: [] }] });
    expect(exceptionsOf(i18n, group, 'start')[0]!.text).toContain('plan.coaching.exception.plain.of(Tim Aebi');
    expect(exceptionsOf(i18n, group, 'coach')[0]!.text).toContain('plan.coaching.badge.override');
    expect(exceptionsOf(i18n, appointment(), 'coach')).toEqual([]);
    expect(elsewhereLines(i18n, appointment({ elsewhere: [{ epochNumber: 4, title: 'Prozentrechnen' }] }))).toEqual([
      'plan.coaching.elsewhere(4,Prozentrechnen)',
    ]);
  });

  it('says the warnings of a save', () => {
    const w = (extra: Partial<CoachingWarning>): CoachingWarning => ({
      code: 'COACHING_OVERLAP',
      studentId: 's1',
      studentName: 'Nora Keller',
      title: 'Handarbeit',
      weekday: 2,
      startsAt: '11:00',
      endsAt: '12:00',
      week: undefined,
      count: 0,
      max: 0,
      hint: false,
      epochNumber: 0,
      ...extra,
    });
    expect(warningLine(i18n, w({}))).toBe(
      'plan.coaching.warn.overlap(Nora Keller,Handarbeit,modules.day.2,11:00,12:00)',
    );
    // An offering the coach teaches names no student: no name and no colon.
    expect(warningLine(i18n, w({ studentName: '', title: 'Lernzeit' }))).toBe(
      'plan.coaching.warn.overlap.anon(Lernzeit,modules.day.2,11:00,12:00)',
    );
    expect(warningLine(i18n, w({ code: 'COACHING_NO_DAY' }))).toBe('plan.coaching.warn.noday');
    expect(warningLine(i18n, w({ code: 'COACHING_WINDOW_NOT_ALLOWED' }))).toBe('plan.coaching.warn.window');
    expect(
      warningLine(i18n, w({ code: 'COACHING_MAX_REACHED', week: { year: 2026, month: 11, day: 2 }, count: 3, max: 2 })),
    ).toBe('plan.coaching.warn.max(Nora Keller,02.11.2026,3,2)');
  });

  it('works out the first day of a change as the server does', () => {
    const first = (stored: Partial<CoachingAppointment>, weekday: number, from: string, repeat = stored.repeat!) =>
      isoDay(firstAfterChange(appointment(stored), { ...emptyDraft(), weekday, from, repeat }));
    const weekly = {
      repeat: CoachingRepeat.COACHING_REPEAT_WEEKLY,
      weekday: 4,
      firstDay: { year: 2026, month: 11, day: 12 },
    };
    // Not begun: its first week stays, also on an earlier weekday, but never before the day of the change.
    expect(first(weekly, 4, '2026-11-02')).toBe('2026-11-12');
    expect(first(weekly, 2, '2026-11-02')).toBe('2026-11-10');
    expect(first(weekly, 1, '2026-11-10')).toBe('2026-11-16');
    // Every second week: its rhythm (27.10., 10.11., …) on the same weekday, else from the day on.
    const second = {
      repeat: CoachingRepeat.COACHING_REPEAT_BIWEEKLY,
      weekday: 2,
      firstDay: { year: 2026, month: 10, day: 27 },
    };
    expect(first(second, 2, '2026-11-02')).toBe('2026-11-10');
    expect(first(second, 2, '2026-11-10')).toBe('2026-11-10');
    expect(first(second, 4, '2026-11-02')).toBe('2026-11-05');
    expect(first(second, 2, '2026-11-02', CoachingRepeat.COACHING_REPEAT_WEEKLY)).toBe('2026-11-03');
    expect(first(second, 2, '2026-11-02', CoachingRepeat.COACHING_REPEAT_ONCE)).toBe('');
    expect(first(second, 2, '')).toBe('');
  });

  describe('the form', () => {
    const ok = () => ({
      ...emptyDraft(),
      weekday: 3,
      start: '13:30',
      end: '14:00',
      first: '2026-10-21',
    });

    it('accepts an own time on the weekday of the first day', () => {
      expect(checkDraft(ok())).toBeUndefined();
    });

    it('names the first field that is not valid', () => {
      expect(checkDraft({ ...ok(), weekday: 0 })).toBe('weekday');
      expect(checkDraft({ ...ok(), start: '14:00' })).toBe('time');
      expect(checkDraft({ ...ok(), end: '' })).toBe('time');
      expect(checkDraft({ ...ok(), first: '2026-10-20' })).toBe('first');
      expect(checkDraft({ ...ok(), last: '2026-10-14' })).toBe('last');
      expect(checkDraft({ ...ok(), note: 'x'.repeat(121) })).toBe('note');
    });

    it('needs no times for a window and no last day for a one-off', () => {
      expect(checkDraft({ ...ok(), windowId: 'w1', start: '', end: '' })).toBeUndefined();
      expect(checkDraft({ ...ok(), repeat: CoachingRepeat.COACHING_REPEAT_ONCE, last: 'garbage' })).toBeUndefined();
    });

    it('sends a one-off ending on its first day and no last day as unset', () => {
      const once = appointmentOf({ ...ok(), repeat: CoachingRepeat.COACHING_REPEAT_ONCE }, ['s1']);
      expect(once.lastDay).toEqual(once.firstDay);
      const open = appointmentOf(ok(), ['s1']);
      expect(open.lastDay).toBeUndefined();
      expect(open.studentIds).toEqual(['s1']);
      const window = appointmentOf({ ...ok(), windowId: 'w1' }, ['s1']);
      expect([window.windowId, window.startsAt, window.endsAt]).toEqual(['w1', '', '']);
    });

    it('opens on a stored appointment and gives back what it has', () => {
      const draft = draftOf(appointment({ lastDay: { year: 2026, month: 12, day: 16 } }));
      expect(draft).toMatchObject({
        weekday: 3,
        start: '13:30',
        end: '14:00',
        first: '2026-10-21',
        last: '2026-12-16',
      });
      // A stored appointment changes from a day on: the *Ab* field, not the first day.
      expect(checkDraft(draft)).toBe('from');
      expect(checkDraft({ ...draft, from: '2026-11-03' })).toBeUndefined();
      expect(checkDraft({ ...draft, from: '2026-11-03', last: '2026-11-01' })).toBe('last');
      // A one-off that is changed names its own date, on its weekday.
      const once = { ...draft, from: '2026-11-03', repeat: CoachingRepeat.COACHING_REPEAT_ONCE };
      expect(checkDraft({ ...once, first: '2026-11-17' })).toBe('first');
      expect(checkDraft({ ...once, first: '2026-11-18' })).toBeUndefined();
    });
  });
});
