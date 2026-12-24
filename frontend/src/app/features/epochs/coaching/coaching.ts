import { signal, effect, untracked, Signal } from '@angular/core';
import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { CoachingAppointment, CoachingRepeat, CoachingWarning } from '../../../../gen/schulkern/epochs/v1/coaching';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { DAYS } from '../teacher/offering-labels';
import { CoachingAppointmentsApi } from './coaching.api';

/** The longest note of an appointment (the server refuses more). */
export const NOTE_MAX = 120;
/** The longest reason (the server refuses more). */
export const REASON_MAX = 500;

/** The appointments that stand in a time span of a weekday: real times overlap, touching ends do not (DATA-MODEL §4). */
export function placedIn(
  list: readonly CoachingAppointment[],
  weekday: number,
  startsAt: string,
  endsAt: string,
): CoachingAppointment[] {
  return list.filter((a) => !a.inHolidays && a.weekday === weekday && a.startsAt < endsAt && startsAt < a.endsAt);
}

/** The offerings that an appointment overlaps in the list, for the mark on their cards. */
export function overlappedOfferings(list: readonly CoachingAppointment[]): ReadonlySet<string> {
  return new Set(list.flatMap((a) => a.overlapOfferingIds));
}

/** "2026-10-21" of a date; empty without one. */
export function isoDay(d: LocalDate | undefined): string {
  if (!d || !d.year) return '';
  return `${d.year}-${String(d.month).padStart(2, '0')}-${String(d.day).padStart(2, '0')}`;
}

/** The date of "2026-10-21"; undefined for anything else, also for a day that does not exist. */
export function parseIso(text: string): LocalDate | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text.trim());
  if (!m) return undefined;
  const [year, month, day] = [Number(m[1]), Number(m[2]), Number(m[3])];
  const probe = new Date(Date.UTC(year, month - 1, day));
  if (probe.getUTCFullYear() !== year || probe.getUTCMonth() !== month - 1 || probe.getUTCDate() !== day)
    return undefined;
  return { year, month, day };
}

/** The weekday of a date, 1 Monday to 7 Sunday. */
export function weekdayOfDate(d: LocalDate): number {
  const w = new Date(Date.UTC(d.year, d.month - 1, d.day)).getUTCDay();
  return w === 0 ? 7 : w;
}

/** "21.10." (or "21.10.2026" with the year). */
export function shortDay(d: LocalDate | undefined, withYear = false): string {
  if (!d) return '';
  const base = `${String(d.day).padStart(2, '0')}.${String(d.month).padStart(2, '0')}.`;
  return withYear ? `${base}${d.year}` : base;
}

/** The label key of a repetition's words; a weekly appointment needs none on a card. */
export function repeatKey(r: CoachingRepeat): I18nKey | undefined {
  if (r === CoachingRepeat.COACHING_REPEAT_BIWEEKLY) return 'plan.coaching.repeat.biweekly';
  return undefined;
}

/** The kinds of a card: the family's week, the coach's plan, the coach's own week. */
export type CardMode = 'family' | 'coach' | 'start';

/**
 * The line of a card. Family: "Coaching · Lukas Meier · Gruppenraum" (the time only for an own time, which the window
 * above does not tell). Coach: "Coaching · Lukas Meier · Mi 13:30–14:00 · Zimmer 4". Start: "Coaching · Mael · 13:30–14:00 · ab 21.10.".
 * A repetition other than weekly is added: "alle zwei Wochen", "einmal am 21.10.".
 */
export function cardLine(i18n: I18n, a: CoachingAppointment, mode: CardMode, timed = false): string {
  const time = `${a.startsAt}–${a.endsAt}`;
  const parts: string[] = [i18n.t('plan.coaching.card')];
  if (mode === 'start') {
    parts.push(a.studentNames.join(', '), time);
  } else if (mode === 'coach') {
    parts.push(a.coachName, `${i18n.t(DAYS[a.weekday - 1])} ${time}`);
  } else {
    parts.push(a.coachName);
    if (!a.windowId || timed) parts.push(time);
  }
  if (a.repeat === CoachingRepeat.COACHING_REPEAT_ONCE) {
    parts.push(i18n.t('plan.coaching.repeat.once', { day: shortDay(a.firstDay) }));
  } else {
    const key = repeatKey(a.repeat);
    if (key) parts.push(i18n.t(key));
    // The days of an appointment that does not hold the whole epoch: from a day on and until a day.
    if (mode === 'start' || a.startsInEpoch) parts.push(i18n.t('plan.coaching.from', { day: shortDay(a.firstDay) }));
    if (a.endsInEpoch) parts.push(i18n.t('plan.coaching.until', { day: shortDay(a.lastDay) }));
  }
  if (a.note) parts.push(a.note);
  return parts.join(' · ');
}

const WHY: Readonly<Record<string, I18nKey>> = {
  COACHING_WINDOW_NOT_ALLOWED: 'plan.coaching.why.window',
  COACHING_MAX_REACHED: 'plan.coaching.why.max',
  COACHING_OVERLAP: 'plan.coaching.why.overlap',
  COACHING_NO_DAY: 'plan.coaching.why.noday',
};

/**
 * The marks *Ausnahme* of an appointment with their causes, and the reason beside each: "Ausnahme: Überschneidung". The coach's own week shows
 * a whole group, so there the child is named. One from before the causes were kept has none.
 */
export function exceptionsOf(i18n: I18n, a: CoachingAppointment, mode: CardMode): { text: string; reason: string }[] {
  const named = mode === 'start' && a.studentIds.length > 1;
  return a.exceptions.map((x) => {
    const why = x.codes
      .map((c) => WHY[c])
      .filter((k) => !!k)
      .map((k) => i18n.t(k!))
      .join(', ');
    const params = { name: x.studentName, why };
    const text = named
      ? i18n.t(why ? 'plan.coaching.exception.of' : 'plan.coaching.exception.plain.of', params)
      : i18n.t(why ? 'plan.coaching.exception' : 'plan.coaching.badge.override', params);
    return { text, reason: x.reason ? i18n.t('plan.coaching.exception.reason', { reason: x.reason }) : '' };
  });
}

/** What the appointment overlaps in other epochs: "Epoche 4: Überschneidung mit Prozentrechnen". The week shows one epoch, so it is said in words. */
export function elsewhereLines(i18n: I18n, a: CoachingAppointment): string[] {
  return a.elsewhere.map((o) => i18n.t('plan.coaching.elsewhere', { n: o.epochNumber, title: o.title }));
}

/** One warning or hint of a save as the sheet says it. */
export function warningLine(i18n: I18n, w: CoachingWarning): string {
  switch (w.code) {
    case 'COACHING_WINDOW_NOT_ALLOWED':
      return i18n.t('plan.coaching.warn.window');
    case 'COACHING_NO_DAY':
      return i18n.t('plan.coaching.warn.noday');
    case 'COACHING_MAX_REACHED':
      return i18n.t('plan.coaching.warn.max', {
        name: w.studentName,
        week: shortDay(w.week, true),
        count: String(w.count),
        max: String(w.max),
      });
    default: {
      const weekday = i18n.t(DAYS[w.weekday - 1] ?? DAYS[0]);
      const day = w.epochNumber ? i18n.t('plan.coaching.warn.epochDay', { n: w.epochNumber, day: weekday }) : weekday;
      const when = { title: w.title, day, from: w.startsAt, to: w.endsAt };
      if (w.code === 'COACHING_NOT_PRESENT')
        return i18n.t('plan.coaching.warn.absent', { ...when, name: w.studentName, day: longDay(i18n, w.weekday) });
      if (w.hint) return i18n.t('plan.coaching.warn.coach', when);
      return w.studentName
        ? i18n.t('plan.coaching.warn.overlap', { name: w.studentName, ...when })
        : i18n.t('plan.coaching.warn.overlap.anon', when);
    }
  }
}

const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/** "Dienstag" of 1 (Monday) to 5 (Friday). */
export function longDay(i18n: I18n, weekday: number): string {
  return i18n.t(LONG_DAYS[weekday - 1] ?? LONG_DAYS[0]!);
}

/** What the form edits. */
export interface CoachingDraft {
  id: string;
  weekday: number;
  /** The window of the grid, or empty for an own time. */
  windowId: string;
  start: string;
  end: string;
  repeat: CoachingRepeat;
  /** "2026-10-21". */
  first: string;
  /** "2026-12-16" or empty for the end of the school year. */
  last: string;
  note: string;
  /** "2026-11-03": the day a change of a stored appointment begins (*ab*); unused for a new one. */
  from: string;
}

/** An empty form. */
export function emptyDraft(): CoachingDraft {
  return {
    id: '',
    weekday: 0,
    windowId: '',
    start: '',
    end: '',
    repeat: CoachingRepeat.COACHING_REPEAT_WEEKLY,
    first: '',
    last: '',
    note: '',
    from: '',
  };
}

/** The form of a stored appointment (a one-off has no last day of its own: turned into a weekly one it is open). */
export function draftOf(a: CoachingAppointment): CoachingDraft {
  return {
    id: a.id,
    weekday: a.weekday,
    windowId: a.windowId,
    start: a.windowId ? '' : a.startsAt,
    end: a.windowId ? '' : a.endsAt,
    repeat: a.repeat,
    first: isoDay(a.firstDay),
    last: a.repeat === CoachingRepeat.COACHING_REPEAT_ONCE ? '' : isoDay(a.lastDay),
    note: a.note,
    from: '',
  };
}

/**
 * The form with a window its time grid has: a child who uses another grid since keeps the ID of a window of the old one. The window of
 * the new grid at the same time stands in, else the time as an own one.
 */
export function withKnownWindow(
  d: CoachingDraft,
  stored: CoachingAppointment,
  windows: readonly { id: string; weekday: number; startsAt: string; endsAt: string }[],
): CoachingDraft {
  if (!d.windowId || d.windowId !== stored.windowId || windows.some((w) => w.id === d.windowId)) return d;
  const same = windows.find(
    (w) => w.weekday === d.weekday && w.startsAt === stored.startsAt && w.endsAt === stored.endsAt,
  );
  return same ? { ...d, windowId: same.id } : { ...d, windowId: '', start: stored.startsAt, end: stored.endsAt };
}

/**
 * The first day of a changed appointment, as the server works it out: the first day of the weekday on or after *ab*, not before the
 * first week of an appointment that has not begun; every second week keeps its rhythm when weekday and repetition stay. Undefined for
 * a one-off (it names its own date) and while the form has no day.
 */
export function firstAfterChange(stored: CoachingAppointment, d: CoachingDraft): LocalDate | undefined {
  const from = parseIso(d.from);
  if (!from || !stored.firstDay || d.weekday < 1 || d.repeat === CoachingRepeat.COACHING_REPEAT_ONCE) return undefined;
  const DAY = 86_400_000;
  const at = (x: LocalDate) => Date.UTC(x.year, x.month - 1, x.day);
  const first = at(stored.firstDay);
  const lower = Math.max(at(from), first - (weekdayOfDate(stored.firstDay) - 1) * DAY);
  const biweekly = CoachingRepeat.COACHING_REPEAT_BIWEEKLY;
  let day = lower + ((d.weekday - new Date(lower).getUTCDay() + 7) % 7) * DAY;
  if (stored.repeat === biweekly && d.repeat === biweekly && stored.weekday === d.weekday) {
    day = first + Math.max(0, Math.ceil((lower - first) / (14 * DAY))) * 14 * DAY;
  }
  const out = new Date(day);
  return { year: out.getUTCFullYear(), month: out.getUTCMonth() + 1, day: out.getUTCDate() };
}

/** The field a form refuses, or undefined when it can be sent. */
export type DraftError = 'weekday' | 'window' | 'time' | 'first' | 'last' | 'note' | 'from';

const TIME = /^([01]\d|2[0-3]):[0-5]\d$/;

/** The first field of the form that is not valid. */
export function checkDraft(d: CoachingDraft): DraftError | undefined {
  if (d.weekday < 1 || d.weekday > 5) return 'weekday';
  if (!d.windowId && !(TIME.test(d.start) && TIME.test(d.end) && d.start < d.end)) return 'time';
  // A stored appointment changes from a day on (*ab*); its first day follows from that day on the server.
  const changing = d.id !== '';
  const once = d.repeat === CoachingRepeat.COACHING_REPEAT_ONCE;
  const first = parseIso(changing ? d.from : d.first);
  if (changing && !first) return 'from';
  // A one-off names its own date, also when it is changed (it may move).
  const date = parseIso(d.first);
  if ((!changing || once) && (!date || weekdayOfDate(date) !== d.weekday)) return 'first';
  if (d.repeat !== CoachingRepeat.COACHING_REPEAT_ONCE && d.last) {
    const last = parseIso(d.last);
    if (!last || d.last < (changing ? d.from : d.first)) return 'last';
  }
  if (d.note.length > NOTE_MAX) return 'note';
  return undefined;
}

/** The appointment a valid form sends for the students (a one-off ends on its first day). */
export function appointmentOf(d: CoachingDraft, studentIds: readonly string[]): CoachingAppointment {
  const once = d.repeat === CoachingRepeat.COACHING_REPEAT_ONCE;
  return {
    id: d.id,
    coachUserId: '',
    coachName: '',
    gridId: '',
    weekday: d.weekday,
    windowId: d.windowId,
    startsAt: d.windowId ? '' : d.start,
    endsAt: d.windowId ? '' : d.end,
    repeat: d.repeat,
    firstDay: parseIso(d.first),
    lastDay: once ? parseIso(d.first) : d.last ? parseIso(d.last) : undefined,
    note: d.note.trim(),
    overrideReason: '',
    studentIds: [...studentIds],
    studentNames: [],
    rowVersion: 0n,
    overlap: false,
    overlapOfferingIds: [],
    inHolidays: false,
    startsInEpoch: false,
    endsInEpoch: false,
    colour: 0,
    exceptions: [],
    elsewhere: [],
  };
}

/** The error key of a field. */
export const DRAFT_ERROR_KEY: Readonly<Record<DraftError, I18nKey>> = {
  weekday: 'plan.coaching.error.weekday',
  window: 'plan.coaching.error.window',
  time: 'plan.coaching.error.time',
  first: 'plan.coaching.error.first',
  last: 'plan.coaching.error.last',
  note: 'plan.coaching.error.note',
  from: 'plan.coaching.error.from',
};

/** The refusals of the server that name a field of the form (INVALID_ARGUMENT): the field they stand next to and their text. */
export const FIELD_REFUSALS: Readonly<Record<string, { field: DraftError; key: I18nKey }>> = {
  window_id: { field: 'window', key: 'plan.coaching.error.window' },
  from_day: { field: 'from', key: 'plan.coaching.error.fromDay' },
  first_day: { field: 'first', key: 'plan.coaching.error.firstDay' },
  last_day: { field: 'last', key: 'plan.coaching.error.last' },
};

/** The appointments a view shows, loaded again whenever the key changes or an appointment event arrives. */
export interface CoachingFeed {
  readonly list: Signal<readonly CoachingAppointment[]>;
  /** The grid takes appointments (the button *Coaching eintragen* is offered); false for a coach's list. */
  readonly enabled: Signal<boolean>;
}

/**
 * Loads the appointments of what `by` names (a student or a coach, and an epoch; null: nothing to load) and again with every
 * change. Must run in an injection context. A failed load leaves the cards out, never the page.
 */
export function coachingFeed(
  api: CoachingAppointmentsApi,
  by: () => { studentId?: string; coachUserId?: string; epochId?: string } | null,
): CoachingFeed {
  const list = signal<readonly CoachingAppointment[]>([]);
  const enabled = signal(false);
  let ask = 0;
  effect(() => {
    api.changes();
    const wanted = by();
    untracked(() => {
      const mine = ++ask;
      if (!wanted) {
        list.set([]);
        enabled.set(false);
        return;
      }
      api.list(wanted).then(
        (answer) => {
          if (mine !== ask) return;
          list.set(answer.appointments);
          enabled.set(answer.enabled);
        },
        (error: unknown) => {
          console.warn('the coaching appointments did not load', error);
          if (mine !== ask) return;
          list.set([]);
          enabled.set(false);
        },
      );
    });
  });
  return { list, enabled };
}
