import { GrpcError } from 'nggorpc';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import {
  SpecialDay,
  SpecialDayFields,
  SpecialDayPlace,
  SpecialDayTime,
  SpecialEnrolmentState,
  SpecialEpoch,
  SpecialOffering,
  SpecialOfferingFields,
} from '../../../../gen/schulkern/epochs/v1/special_days';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { numericDate, parseDate } from '../../../core/people/labels';
import { zurichDay, zurichTime } from '../../../core/format/zurich-time';
import type { ChipTone } from '../../../ui/chip';
import type { IconName } from '../../../ui/icon';

/** "2027-03-08", which sorts as the days do. */
export const iso = (d: LocalDate | undefined): string =>
  d ? `${d.year}-${`${d.month}`.padStart(2, '0')}-${`${d.day}`.padStart(2, '0')}` : '';

const utc = (d: LocalDate) => Date.UTC(d.year, d.month - 1, d.day);

/** 1 for Monday to 7 for Sunday. */
export const weekday = (d: LocalDate): number => new Date(utc(d)).getUTCDay() || 7;

/** The days from the first to the last one, at most a year of them. */
export function daysOf(first: LocalDate | undefined, last: LocalDate | undefined): LocalDate[] {
  const out: LocalDate[] = [];
  if (!first || !last) return out;
  for (let t = utc(first); t <= utc(last) && out.length < 366; t += 86_400_000) {
    const d = new Date(t);
    out.push({ year: d.getUTCFullYear(), month: d.getUTCMonth() + 1, day: d.getUTCDate() });
  }
  return out;
}

/** "Mo, 08.03." in the page's language. */
export function shortDay(d: LocalDate, locale: string): string {
  const name = new Intl.DateTimeFormat(locale === 'en' ? 'en-CH' : locale, { weekday: 'short', timeZone: 'utc' });
  return `${name.format(utc(d)).replace('.', '')}, ${numericDate(d).slice(0, 6)}`;
}

/** "08.03.–12.03.2027", or the one day. */
export function spanText(first: LocalDate | undefined, last: LocalDate | undefined): string {
  const [a, b] = [numericDate(first), numericDate(last)];
  return a === b ? a : `${first?.year === last?.year ? a.slice(0, 6) : a}–${b}`;
}

/** The instant of a day and a time of day in Zurich, whatever zone the device is in. */
export function zurichInstant(day: LocalDate, time: string): Date {
  const [h, m] = time.split(':').map(Number);
  const wanted = utc(day) + (h * 60 + m) * 60_000;
  let at = wanted;
  // The clock of Zurich at a guess shows how far the guess is off; the second look sits right also on the day the clocks change.
  for (let i = 0; i < 2; i++) {
    const guess = new Date(at).toISOString();
    const shown = parseDate(zurichDay(guess));
    const [sh, sm] = zurichTime(guess).split(':').map(Number);
    if (shown) at += wanted - (utc(shown) + (sh * 60 + sm) * 60_000);
  }
  return new Date(at);
}

/** "08.02.2027, 18:00" in Zurich. */
export const momentText = (at: Date | undefined): string =>
  at ? `${zurichDay(at.toISOString())}, ${zurichTime(at.toISOString())}` : '';

/** The days of an offering: "Mo, 08.03. · Di, 09.03." */
export const offeringDays = (f: SpecialOfferingFields | undefined, locale: string): string =>
  (f?.days ?? []).map((d) => shortDay(d, locale)).join(' · ');

export const hours = (x: { startsAt: string; endsAt: string } | undefined): string =>
  x ? `${x.startsAt}–${x.endsAt}` : '';

/** A time of a special day with the number of its block. */
export const blockHours = (t: SpecialDayTime): string => `W${t.number} ${hours(t)}`;

/** Room and teachers, as far as they are known. */
export const placeText = (o: SpecialOffering): string =>
  [o.roomName, o.teacherNames.join(', ')].filter(Boolean).join(' · ');

/** For whom a special day holds, in words: a place without a site and a level is everybody. */
export const audienceText = (i18n: I18n, d: SpecialDay): string =>
  d.audience.map((name) => name || i18n.t('special.everybody')).join(', ');

export const childrenText = (i18n: I18n, n: number): string =>
  i18n.t(n === 1 ? 'special.children.one' : 'special.children', { n });

export interface StateLook {
  key: I18nKey;
  tone: ChipTone;
  icon: IconName;
}

/** How an enrolment is shown: never colour alone. */
export const STATE: Partial<Record<SpecialEnrolmentState, StateLook>> = {
  [SpecialEnrolmentState.SPECIAL_ENROLMENT_STATE_PENDING]: {
    key: 'special.state.pending',
    tone: 'accent',
    icon: 'clock',
  },
  [SpecialEnrolmentState.SPECIAL_ENROLMENT_STATE_REQUESTED]: {
    key: 'special.state.requested',
    tone: 'primary',
    icon: 'hourglass',
  },
  [SpecialEnrolmentState.SPECIAL_ENROLMENT_STATE_CONFIRMED]: {
    key: 'special.state.confirmed',
    tone: 'ok',
    icon: 'check',
  },
  [SpecialEnrolmentState.SPECIAL_ENROLMENT_STATE_WAITLISTED]: {
    key: 'special.state.waitlisted',
    tone: 'warn',
    icon: 'hourglass',
  },
};

/** What the form of a special day holds, as it is typed. */
export interface DayDraft {
  epochId: string;
  name: string;
  first: string;
  last: string;
  places: SpecialDayPlace[];
  classIds: string[];
  studentIds: string[];
  times: SpecialDayTime[];
  opens: string;
  opensAt: string;
  closes: string;
  closesAt: string;
  inYearReport: boolean;
}

export function dayDraft(day?: SpecialDay): DayDraft {
  const f = day?.fields;
  const [opens, closes] = [f?.windowOpens?.toISOString(), f?.windowCloses?.toISOString()];
  return {
    epochId: f?.epochId ?? '',
    name: f?.name ?? '',
    first: numericDate(f?.firstDay),
    last: numericDate(f?.lastDay),
    places: [...(f?.places ?? [])],
    classIds: [...(f?.classIds ?? [])],
    studentIds: [...(f?.studentIds ?? [])],
    times: f?.times.length ? [...f.times] : [{ weekday: 0, startsAt: '08:00', endsAt: '12:00', number: 0 }],
    opens: opens ? zurichDay(opens) : '',
    opensAt: opens ? zurichTime(opens) : '08:00',
    closes: closes ? zurichDay(closes) : '',
    closesAt: closes ? zurichTime(closes) : '18:00',
    inYearReport: f?.inYearReport ?? true,
  };
}

/** The field a form was refused for; the server names the same ones. */
export type DayError = 'name' | 'days' | 'audience' | 'times' | 'window';

/** What the form says, ready to send, or the first field that is not right. A new special day lies in the epoch of its first day. */
export function checkDay(
  d: DayDraft,
  epochs: readonly SpecialEpoch[],
): { fields?: SpecialDayFields; error?: DayError } {
  const [firstDay, lastDay, opens, closes] = [d.first, d.last, d.opens, d.closes].map(parseDate);
  if (!d.name.trim()) return { error: 'name' };
  if (!firstDay || !lastDay || iso(lastDay) < iso(firstDay)) return { error: 'days' };
  const epochId =
    d.epochId || epochs.find((e) => iso(e.firstDay) <= iso(firstDay) && iso(firstDay) <= iso(e.lastDay))?.id;
  if (!epochId) return { error: 'days' };
  if (d.places.length + d.classIds.length + d.studentIds.length === 0) return { error: 'audience' };
  if (d.times.length === 0 || d.times.some((t) => !t.startsAt || t.endsAt <= t.startsAt)) return { error: 'times' };
  if (!opens || !closes || !d.opensAt || !d.closesAt) return { error: 'window' };
  const [windowOpens, windowCloses] = [zurichInstant(opens, d.opensAt), zurichInstant(closes, d.closesAt)];
  if (windowCloses <= windowOpens) return { error: 'window' };
  const { places, classIds, studentIds, times, inYearReport } = d;
  return {
    fields: {
      epochId,
      name: d.name.trim(),
      firstDay,
      lastDay,
      places,
      classIds,
      studentIds,
      times,
      windowOpens,
      windowCloses,
      inYearReport,
    },
  };
}

/** The weekdays a time can hold on: every day first. */
export const WEEKDAY_KEYS: readonly I18nKey[] = [
  'special.weekday.0',
  'special.weekday.1',
  'special.weekday.2',
  'special.weekday.3',
  'special.weekday.4',
  'special.weekday.5',
];

/** The times of a grid to take over: one that every weekday of the grid has is a time of every day. */
export function gridTimes(times: readonly SpecialDayTime[]): SpecialDayTime[] {
  const all = new Set(times.map((t) => t.weekday)).size;
  const same = (t: SpecialDayTime) => times.filter((x) => x.startsAt === t.startsAt && x.endsAt === t.endsAt);
  return times
    .filter((t) => same(t).length < all || same(t)[0] === t)
    .map((t) => (same(t).length < all ? t : { ...t, weekday: 0 }));
}

/** The texts of the refusals: a field of the form, or a rule of the special days. */
const REFUSED: Record<string, I18nKey> = {
  name: 'special.error.name',
  days: 'special.error.days',
  audience: 'special.error.audience',
  times: 'special.error.times',
  window: 'special.error.window',
  title: 'special.error.title',
  max: 'special.error.max',
  room: 'special.error.gone',
  teachers: 'special.error.gone',
  offering_days: 'special.error.offeringDays',
  drawn: 'special.error.drawn',
  stale: 'special.error.stale',
  year_not_released: 'special.error.year',
  not_open: 'special.error.notOpen',
  closed: 'special.error.closed',
  full: 'special.error.full',
  over: 'special.error.over',
  substitute: 'special.error.substitute',
};

/** What a page says when a command did not go through. */
export function errorText(i18n: I18n, error: unknown): string {
  const known = error instanceof GrpcError ? REFUSED[error.message] : undefined;
  if (!known) console.warn('a special day was not saved', error);
  return i18n.t(known ?? 'special.error.save');
}
